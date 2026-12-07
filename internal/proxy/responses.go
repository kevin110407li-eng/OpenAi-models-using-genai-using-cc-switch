package proxy

import (
	"encoding/json"
	"errors"

	"proxy-configuration-translation/internal/config"
)

func generationPayload(api string, req *OpenAIRequest, stream bool) (string, []byte, error) {
	if api == config.APIResponses {
		payload, err := buildResponsesPayload(req, stream)
		return "/responses", payload, err
	}
	req.Stream = stream
	if stream {
		req.StreamOptions = &OpenAIStreamOptions{IncludeUsage: true}
	}
	payload, err := json.Marshal(req)
	return "/chat/completions", payload, err
}

var errResponsesStopSequences = errors.New("OpenAI Responses does not support stop sequences")

func buildResponsesPayload(req *OpenAIRequest, stream bool) ([]byte, error) {
	if len(req.Stop) != 0 {
		return nil, errResponsesStopSequences
	}
	input := make([]map[string]any, 0, len(req.Messages))
	for _, msg := range req.Messages {
		if msg.Role == "tool" {
			input = append(input, map[string]any{
				"type": "function_call_output", "call_id": msg.ToolCallID, "output": msg.Content,
			})
			continue
		}
		var content any = msg.Content
		if parts, ok := msg.Content.([]OpenAIContentPart); ok {
			converted := make([]map[string]any, 0, len(parts))
			for _, part := range parts {
				if part.ImageURL != nil {
					converted = append(converted, map[string]any{"type": "input_image", "image_url": part.ImageURL.URL, "detail": "auto"})
				} else {
					kind := "input_text"
					if msg.Role == "assistant" {
						kind = "output_text"
					}
					converted = append(converted, map[string]any{"type": kind, "text": part.Text})
				}
			}
			content = converted
		}
		if content != nil {
			input = append(input, map[string]any{"role": msg.Role, "content": content})
		}
		for _, call := range msg.ToolCalls {
			input = append(input, map[string]any{
				"type": "function_call", "call_id": call.ID, "name": call.Function.Name, "arguments": call.Function.Arguments,
			})
		}
	}
	payload := map[string]any{"model": req.Model, "input": input, "stream": stream, "store": false}
	if len(req.Tools) != 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			fn := tool.Function
			tools = append(tools, map[string]any{
				"type": "function", "name": fn.Name, "description": fn.Description, "parameters": fn.Parameters, "strict": false,
			})
		}
		payload["tools"] = tools
	}
	switch choice := req.ToolChoice.(type) {
	case string:
		payload["tool_choice"] = choice
	case map[string]any:
		if function, ok := choice["function"].(map[string]string); ok {
			payload["tool_choice"] = map[string]string{"type": "function", "name": function["name"]}
		}
	}
	if req.Temperature != nil {
		payload["temperature"] = req.Temperature
	}
	if req.TopP != nil {
		payload["top_p"] = req.TopP
	}
	if req.MaxTokens != nil {
		payload["max_output_tokens"] = req.MaxTokens
	}
	if req.ReasoningEffort != "" {
		payload["reasoning"] = map[string]string{"effort": req.ReasoningEffort}
	}
	if format := req.ResponseFormat; format != nil {
		textFormat := map[string]any{"type": format.Type}
		if schema := format.JSONSchema; schema != nil {
			textFormat["name"], textFormat["schema"], textFormat["strict"] = schema.Name, schema.Schema, schema.Strict
		}
		payload["text"] = map[string]any{"format": textFormat}
	}
	return json.Marshal(payload)
}

type responsesText struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Refusal string `json:"refusal"`
}

type responsesOutput struct {
	Type      string          `json:"type"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Content   []responsesText `json:"content"`
	Summary   []responsesText `json:"summary"`
}

type responsesReply struct {
	ID                string            `json:"id"`
	Model             string            `json:"model"`
	Status            string            `json:"status"`
	Output            []responsesOutput `json:"output"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage *struct {
		InputTokens         int `json:"input_tokens"`
		OutputTokens        int `json:"output_tokens"`
		TotalTokens         int `json:"total_tokens"`
		OutputTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	} `json:"usage"`
}

type responsesPartPosition struct {
	output, content int
}

func (r responsesReply) translate(emitted map[responsesPartPosition]bool) (GenerateContentResponse, error) {
	response := GenerateContentResponse{ModelVersion: r.Model, ResponseID: r.ID}
	finish := "STOP"
	switch r.Status {
	case "completed":
	case "incomplete":
		if r.IncompleteDetails.Reason == "content_filter" {
			finish = "SAFETY"
		} else {
			finish = "MAX_TOKENS"
		}
	default:
		return response, errors.New("upstream OpenAI response did not complete")
	}
	var parts []Part
	for outputIndex, item := range r.Output {
		switch item.Type {
		case "message":
			for index, content := range item.Content {
				if emitted[responsesPartPosition{outputIndex, index}] {
					continue
				}
				text := content.Text
				if content.Type == "refusal" {
					text = content.Refusal
				}
				if text != "" {
					parts = append(parts, Part{Text: text})
				}
			}
		case "reasoning":
			for index, content := range item.Summary {
				if content.Text != "" && !emitted[responsesPartPosition{outputIndex, index}] {
					parts = append(parts, Part{Text: content.Text, Thought: true})
				}
			}
		case "function_call":
			if r.Status == "completed" {
				parts = append(parts, Part{FunctionCall: &FunctionCall{
					ID: item.CallID, Name: item.Name, Args: parseArgumentsMap(item.Arguments),
				}})
			}
		}
	}
	response.Candidates = []Candidate{{FinishReason: finish, Content: &Content{Role: "model", Parts: parts}}}
	if r.Usage != nil {
		response.UsageMetadata = &UsageMetadata{
			PromptTokenCount: r.Usage.InputTokens, CandidatesTokenCount: r.Usage.OutputTokens,
			TotalTokenCount: r.Usage.TotalTokens, ThoughtsTokenCount: r.Usage.OutputTokensDetails.ReasoningTokens,
		}
	}
	return response, nil
}

func translateGenerationResponse(api string, body []byte) ([]byte, int, int, error) {
	if api != config.APIResponses {
		return translateResponseWithUsage(body)
	}
	var reply responsesReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, 0, 0, err
	}
	response, err := reply.translate(nil)
	if err != nil {
		return nil, 0, 0, err
	}
	payload, err := json.Marshal(response)
	var input, output int
	if usage := response.UsageMetadata; usage != nil {
		input, output = usage.PromptTokenCount, usage.CandidatesTokenCount
	}
	return payload, input, output, err
}

type generationStream interface {
	TranslateChunk([]byte) ([][]byte, error)
	Flush() [][]byte
	Usage() (int, int)
}

func checkGenerationStreamEnd(translator generationStream) error {
	if stream, ok := translator.(*responsesStream); ok && !stream.finished {
		return errors.New("upstream OpenAI Responses stream ended before a terminal event")
	}
	return nil
}

func newGenerationStream(api string) generationStream {
	if api == config.APIResponses {
		return &responsesStream{emitted: make(map[responsesPartPosition]bool)}
	}
	return NewSSETranslator()
}

type responsesStream struct {
	model, id     string
	emitted       map[responsesPartPosition]bool
	input, output int
	finished      bool
}

func (s *responsesStream) Usage() (int, int) { return s.input, s.output }
func (s *responsesStream) Flush() [][]byte   { return nil }

func (s *responsesStream) TranslateChunk(data []byte) ([][]byte, error) {
	var event struct {
		Type         string          `json:"type"`
		Delta        json.RawMessage `json:"delta"`
		Response     responsesReply  `json:"response"`
		OutputIndex  int             `json:"output_index"`
		ContentIndex int             `json:"content_index"`
		SummaryIndex int             `json:"summary_index"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, err
	}
	var response GenerateContentResponse
	switch event.Type {
	case "response.created", "response.in_progress":
		s.model, s.id = event.Response.Model, event.Response.ID
		return nil, nil
	case "response.output_text.delta", "response.refusal.delta", "response.reasoning_summary_text.delta":
		var delta string
		if err := json.Unmarshal(event.Delta, &delta); err != nil || delta == "" {
			return nil, err
		}
		thought := event.Type == "response.reasoning_summary_text.delta"
		index := event.ContentIndex
		if thought {
			index = event.SummaryIndex
		}
		s.emitted[responsesPartPosition{event.OutputIndex, index}] = true
		response = GenerateContentResponse{ModelVersion: s.model, ResponseID: s.id, Candidates: []Candidate{{
			Content: &Content{Role: "model", Parts: []Part{{Text: delta, Thought: thought}}},
		}}}
	case "response.completed", "response.incomplete":
		if s.finished {
			return nil, nil
		}
		var err error
		response, err = event.Response.translate(s.emitted)
		if err != nil {
			return nil, err
		}
		s.finished = true
		if usage := response.UsageMetadata; usage != nil {
			s.input, s.output = usage.PromptTokenCount, usage.CandidatesTokenCount
		}
	case "error", "response.failed":
		return nil, errors.New("upstream OpenAI Responses stream reported a failure")
	default:
		return nil, nil
	}
	payload, err := json.Marshal(response)
	return [][]byte{payload}, err
}
