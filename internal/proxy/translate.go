package proxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// TranslateRequest converts a Gemini Native GenerateContentRequest into a marshaled
// OpenAI Chat Completions JSON request body.
func TranslateRequest(model string, req *GenerateContentRequest) ([]byte, error) {
	return translateRequest(model, req, "")
}

func translateRequest(model string, req *GenerateContentRequest, effortOverride string) ([]byte, error) {
	out, err := buildRequest(model, req, effortOverride)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// buildRequest keeps the translated request typed until the HTTP boundary, so
// streaming flags and diagnostics do not require a JSON encode/decode round trip.
func buildRequest(model string, req *GenerateContentRequest, effortOverride string) (*OpenAIRequest, error) {
	if req == nil {
		return nil, errors.New("nil request")
	}

	messages := make([]OpenAIMessage, 0, len(req.Contents)+1)

	if req.SystemInstruction != nil {
		if sysText := joinTextParts(req.SystemInstruction.Parts); sysText != "" {
			messages = append(messages, OpenAIMessage{
				Role:    "system",
				Content: sysText,
			})
		}
	}

	// Deterministic tool_call_id tracking across turns.
	pendingByName := make(map[string][]string)
	pendingAll := make([]string, 0, 4)
	callSeq := 0
	respSeq := 0

	for _, c := range req.Contents {
		role := mapGenAIRole(c.Role)

		var textParts []string
		var contentParts []OpenAIContentPart
		hasMedia := false
		var toolCalls []OpenAIToolCall
		var toolResponses []OpenAIMessage
		var toolImages []OpenAIContentPart

		for _, p := range c.Parts {
			if p.Thought {
				// Skip model internal thought parts when forwarding history to OpenAI.
				continue
			}
			if p.FunctionCall != nil {
				callSeq++
				id := p.FunctionCall.ID
				if id == "" {
					id = fmt.Sprintf("call_%s_%d", p.FunctionCall.Name, callSeq)
				}
				pendingByName[p.FunctionCall.Name] = append(pendingByName[p.FunctionCall.Name], id)
				pendingAll = append(pendingAll, id)

				argsJSON := marshalMapJSON(p.FunctionCall.Args)
				toolCalls = append(toolCalls, OpenAIToolCall{
					ID:   id,
					Type: "function",
					Function: OpenAIFunctionCall{
						Name:      p.FunctionCall.Name,
						Arguments: argsJSON,
					},
				})
				continue
			}
			if p.FunctionResponse != nil {
				respSeq++
				id := p.FunctionResponse.ID
				if id != "" {
					removePendingID(pendingByName, &pendingAll, p.FunctionResponse.Name, id)
				} else if q := pendingByName[p.FunctionResponse.Name]; len(q) > 0 {
					id = q[0]
					pendingByName[p.FunctionResponse.Name] = q[1:]
					removePendingFromSlice(&pendingAll, id)
				} else if len(pendingAll) > 0 {
					id = pendingAll[0]
					pendingAll = pendingAll[1:]
				} else {
					id = fmt.Sprintf("call_%s_%d", p.FunctionResponse.Name, respSeq)
				}

				respJSON := marshalMapJSON(p.FunctionResponse.Response)
				toolResponses = append(toolResponses, OpenAIMessage{
					Role:       "tool",
					ToolCallID: id,
					Name:       p.FunctionResponse.Name,
					Content:    respJSON,
				})
				for _, part := range p.FunctionResponse.Parts {
					if part.InlineData != nil && strings.HasPrefix(part.InlineData.MimeType, "image/") && part.InlineData.Data != "" {
						toolImages = append(toolImages, imageContentPart(part.InlineData))
					}
				}
				continue
			}
			if p.InlineData != nil {
				if !hasMedia {
					hasMedia = true
					for _, t := range textParts {
						contentParts = append(contentParts, OpenAIContentPart{
							Type: "text",
							Text: t,
						})
					}
				}
				contentParts = append(contentParts, imageContentPart(p.InlineData))
				continue
			}
			if p.Text != "" {
				if hasMedia {
					contentParts = append(contentParts, OpenAIContentPart{
						Type: "text",
						Text: p.Text,
					})
				} else {
					textParts = append(textParts, p.Text)
				}
			}
		}

		if len(toolResponses) > 0 {
			messages = append(messages, toolResponses...)
		}
		if len(toolImages) > 0 {
			// Chat Completions accepts image parts in user messages. Keep the
			// assistant's tool calls and their tool responses contiguous.
			messages = append(messages, OpenAIMessage{Role: "user", Content: toolImages})
		}

		if hasMedia || len(textParts) > 0 || len(toolCalls) > 0 {
			msg := OpenAIMessage{
				Role:      role,
				ToolCalls: toolCalls,
			}
			if hasMedia {
				msg.Content = contentParts
			} else if len(textParts) > 0 {
				msg.Content = strings.Join(textParts, "\n")
			}
			messages = append(messages, msg)
		}
	}

	out := OpenAIRequest{
		Model:    model,
		Messages: messages,
	}

	if len(req.Tools) > 0 {
		for _, t := range req.Tools {
			for _, fd := range t.FunctionDeclarations {
				out.Tools = append(out.Tools, OpenAITool{
					Type: "function",
					Function: OpenAIFunction{
						Name:        fd.Name,
						Description: fd.Description,
						Parameters:  sanitizeSchema(fd.Parameters),
					},
				})
			}
		}
	}

	if req.ToolConfig != nil && req.ToolConfig.FunctionCallingConfig != nil {
		fcc := req.ToolConfig.FunctionCallingConfig
		switch strings.ToUpper(fcc.Mode) {
		case "AUTO":
			out.ToolChoice = "auto"
		case "NONE":
			out.ToolChoice = "none"
		case "ANY":
			if len(fcc.AllowedFunctionNames) == 1 {
				out.ToolChoice = map[string]any{
					"type": "function",
					"function": map[string]string{
						"name": fcc.AllowedFunctionNames[0],
					},
				}
			} else {
				out.ToolChoice = "required"
			}
		}
	}

	if gc := req.GenerationConfig; gc != nil {
		out.Temperature = gc.Temperature
		out.TopP = gc.TopP
		out.MaxTokens = gc.MaxOutputTokens
		if len(gc.StopSequences) > 0 {
			out.Stop = gc.StopSequences
		}
		if gc.ResponseMimeType == "application/json" {
			if len(gc.ResponseSchema) > 0 {
				out.ResponseFormat = &OpenAIResponseFormat{
					Type: "json_schema",
					JSONSchema: &OpenAIJSONSchema{
						Name:   "response",
						Schema: sanitizeSchema(gc.ResponseSchema),
					},
				}
			} else {
				out.ResponseFormat = &OpenAIResponseFormat{
					Type: "json_object",
				}
			}
		}
		if gc.ThinkingConfig != nil && effortOverride == "" {
			if strings.TrimSpace(gc.ThinkingConfig.ThinkingLevel) != "" {
				level := strings.ToLower(strings.TrimSpace(gc.ThinkingConfig.ThinkingLevel))
				switch level {
				case "extra":
					level = "xhigh"
				case "ultra":
					level = "max"
				}
				switch level {
				case "low", "medium", "high", "xhigh", "max":
					out.ReasoningEffort = level
				default:
					return nil, fmt.Errorf("unsupported thinking level %q", gc.ThinkingConfig.ThinkingLevel)
				}
			} else if isReasoningModel(model) {
				out.ReasoningEffort = mapThinkingToEffort(gc.ThinkingConfig)
			}
		}
	}
	if effortOverride != "" {
		out.ReasoningEffort = effortOverride
	}

	return &out, nil
}

// TranslateResponse converts a non-streaming OpenAI Chat Completions JSON response
// into a Gemini Native GenerateContentResponse JSON.
func TranslateResponse(openAIBody []byte) ([]byte, error) {
	out, _, _, err := translateResponseWithUsage(openAIBody)
	return out, err
}

func translateResponseWithUsage(openAIBody []byte) ([]byte, int, int, error) {
	var resp OpenAIResponse
	if err := json.Unmarshal(openAIBody, &resp); err != nil {
		return nil, 0, 0, err
	}

	out := GenerateContentResponse{
		ModelVersion: resp.Model,
		ResponseID:   resp.ID,
	}

	if len(resp.Choices) > 0 {
		out.Candidates = make([]Candidate, 0, len(resp.Choices))
		for _, ch := range resp.Choices {
			var parts []Part
			if ch.Message != nil {
				if ch.Message.ReasoningContent != nil && *ch.Message.ReasoningContent != "" {
					parts = append(parts, Part{
						Text:    *ch.Message.ReasoningContent,
						Thought: true,
					})
				}
				if ch.Message.Content != nil && *ch.Message.Content != "" {
					parts = append(parts, Part{
						Text: *ch.Message.Content,
					})
				}
				for _, tc := range ch.Message.ToolCalls {
					parts = append(parts, Part{
						FunctionCall: &FunctionCall{
							ID:   tc.ID,
							Name: tc.Function.Name,
							Args: parseArgumentsMap(tc.Function.Arguments),
						},
					})
				}
			}

			out.Candidates = append(out.Candidates, Candidate{
				Index:        ch.Index,
				FinishReason: mapFinishReason(ch.FinishReason),
				Content: &Content{
					Role:  "model",
					Parts: parts,
				},
			})
		}
	}

	var promptTokens, completionTokens int
	if resp.Usage != nil {
		out.UsageMetadata = mapUsage(resp.Usage)
		promptTokens = resp.Usage.PromptTokens
		completionTokens = resp.Usage.CompletionTokens
	}

	b, err := json.Marshal(out)
	return b, promptTokens, completionTokens, err
}

// SSETranslator translates OpenAI Chat Completions SSE chunks into Gemini Native
// GenerateContentResponse JSON events with zero full-body buffering.
type SSETranslator struct {
	toolCalls        map[int]*accumulatedToolCall
	model            string
	respID           string
	promptTokens     int
	completionTokens int
}

type accumulatedToolCall struct {
	id   string
	name string
	args strings.Builder
}

// NewSSETranslator creates a new stateful streaming SSE translator.
func NewSSETranslator() *SSETranslator {
	return &SSETranslator{}
}

// Usage returns the prompt and completion token counts observed during the stream.
func (s *SSETranslator) Usage() (promptTokens, completionTokens int) {
	return s.promptTokens, s.completionTokens
}

// TranslateChunk translates a single OpenAI SSE data payload (with or without a "data: " prefix)
// into zero or more marshaled Gemini GenerateContentResponse JSON payloads.
func (s *SSETranslator) TranslateChunk(data []byte) ([][]byte, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if bytes.HasPrefix(trimmed, []byte("data:")) {
		trimmed = bytes.TrimSpace(trimmed[5:])
	}
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("[DONE]")) {
		return nil, nil
	}

	var chunk OpenAIResponse
	if err := json.Unmarshal(trimmed, &chunk); err != nil {
		return nil, err
	}

	if chunk.Model != "" {
		s.model = chunk.Model
	}
	if chunk.ID != "" {
		s.respID = chunk.ID
	}

	var out [][]byte
	var usageMeta *UsageMetadata
	if chunk.Usage != nil {
		usageMeta = mapUsage(chunk.Usage)
		s.promptTokens = chunk.Usage.PromptTokens
		s.completionTokens = chunk.Usage.CompletionTokens
	}

	if len(chunk.Choices) == 0 {
		if usageMeta != nil {
			event, err := json.Marshal(GenerateContentResponse{
				UsageMetadata: usageMeta,
				ModelVersion:  s.model,
				ResponseID:    s.respID,
			})
			if err != nil {
				return nil, err
			}
			out = append(out, event)
		}
		return out, nil
	}

	ch := chunk.Choices[0]
	var parts []Part

	if ch.Delta != nil {
		if ch.Delta.ReasoningContent != nil && *ch.Delta.ReasoningContent != "" {
			parts = append(parts, Part{
				Text:    *ch.Delta.ReasoningContent,
				Thought: true,
			})
		}
		if ch.Delta.Content != nil && *ch.Delta.Content != "" {
			parts = append(parts, Part{
				Text: *ch.Delta.Content,
			})
		}
		for _, tc := range ch.Delta.ToolCalls {
			idx := 0
			if tc.Index != nil {
				idx = *tc.Index
			}
			if s.toolCalls == nil {
				s.toolCalls = make(map[int]*accumulatedToolCall)
			}
			acc, ok := s.toolCalls[idx]
			if !ok {
				acc = &accumulatedToolCall{}
				s.toolCalls[idx] = acc
			}
			if tc.ID != "" {
				acc.id = tc.ID
			}
			if tc.Function.Name != "" {
				acc.name = tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				acc.args.WriteString(tc.Function.Arguments)
			}
		}
	}

	finishReason := mapFinishReason(ch.FinishReason)
	if finishReason != "" && len(s.toolCalls) > 0 {
		parts = append(parts, s.drainToolCalls()...)
	}

	if len(parts) > 0 || finishReason != "" || usageMeta != nil {
		resp := GenerateContentResponse{
			UsageMetadata: usageMeta,
			ModelVersion:  s.model,
			ResponseID:    s.respID,
		}
		if len(parts) > 0 || finishReason != "" {
			resp.Candidates = []Candidate{
				{
					Index:        ch.Index,
					FinishReason: finishReason,
					Content: &Content{
						Role:  "model",
						Parts: parts,
					},
				},
			}
		}
		event, err := json.Marshal(resp)
		if err != nil {
			return nil, err
		}
		out = append(out, event)
	}

	return out, nil
}

// Flush emits any remaining buffered tool calls when the stream ends without a finish_reason.
func (s *SSETranslator) Flush() [][]byte {
	if len(s.toolCalls) == 0 {
		return nil
	}
	parts := s.drainToolCalls()
	event, err := json.Marshal(GenerateContentResponse{
		ModelVersion: s.model,
		ResponseID:   s.respID,
		Candidates: []Candidate{
			{
				Index:        0,
				FinishReason: "STOP",
				Content: &Content{
					Role:  "model",
					Parts: parts,
				},
			},
		},
	})
	if err != nil {
		return nil
	}
	return [][]byte{event}
}

func (s *SSETranslator) drainToolCalls() []Part {
	indices := make([]int, 0, len(s.toolCalls))
	for idx := range s.toolCalls {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	parts := make([]Part, 0, len(indices))
	for _, idx := range indices {
		acc := s.toolCalls[idx]
		parts = append(parts, Part{
			FunctionCall: &FunctionCall{
				ID:   acc.id,
				Name: acc.name,
				Args: parseArgumentsMap(acc.args.String()),
			},
		})
	}
	clear(s.toolCalls)
	return parts
}

// --- Helpers ---

func imageContentPart(data *InlineData) OpenAIContentPart {
	mime := data.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	return OpenAIContentPart{
		Type:     "image_url",
		ImageURL: &OpenAIImageURL{URL: "data:" + mime + ";base64," + data.Data},
	}
}

func joinTextParts(parts []Part) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Text == "" || p.Thought {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

func mapGenAIRole(role string) string {
	switch strings.ToLower(role) {
	case "model", "assistant":
		return "assistant"
	case "system":
		return "system"
	case "tool":
		return "tool"
	default:
		return "user"
	}
}

func mapFinishReason(reason *string) string {
	if reason == nil {
		return ""
	}
	switch *reason {
	case "stop", "tool_calls", "function_call":
		return "STOP"
	case "length":
		return "MAX_TOKENS"
	case "content_filter":
		return "SAFETY"
	default:
		return "STOP"
	}
}

func mapUsage(u *OpenAIUsage) *UsageMetadata {
	if u == nil {
		return nil
	}
	meta := &UsageMetadata{
		PromptTokenCount:     u.PromptTokens,
		CandidatesTokenCount: u.CompletionTokens,
		TotalTokenCount:      u.TotalTokens,
	}
	if u.CompletionTokensDetails != nil {
		meta.ThoughtsTokenCount = u.CompletionTokensDetails.ReasoningTokens
	}
	return meta
}

func marshalMapJSON(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func parseArgumentsMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}

func removePendingID(byName map[string][]string, all *[]string, name, id string) {
	if q, ok := byName[name]; ok {
		removePendingFromSlice(&q, id)
		byName[name] = q
	}
	removePendingFromSlice(all, id)
}

func removePendingFromSlice(s *[]string, id string) {
	slice := *s
	for i, v := range slice {
		if v == id {
			*s = append(slice[:i], slice[i+1:]...)
			return
		}
	}
}

func sanitizeSchema(schema map[string]any) map[string]any {
	if schema == nil {
		return nil
	}
	out := make(map[string]any, len(schema))
	for k, v := range schema {
		switch k {
		case "nullable":
			// Handled below via type array if true; always strip Gemini's nullable key.
			continue
		case "type":
			if s, ok := v.(string); ok {
				out[k] = strings.ToLower(s)
			} else {
				out[k] = v
			}
		case "properties":
			if props, ok := v.(map[string]any); ok {
				cloned := make(map[string]any, len(props))
				for pk, pv := range props {
					if pm, ok := pv.(map[string]any); ok {
						cloned[pk] = sanitizeSchema(pm)
					} else {
						cloned[pk] = pv
					}
				}
				out[k] = cloned
			} else {
				out[k] = v
			}
		case "items", "additionalProperties":
			if sub, ok := v.(map[string]any); ok {
				out[k] = sanitizeSchema(sub)
			} else {
				out[k] = sanitizeSlice(v)
			}
		case "anyOf", "oneOf", "allOf":
			out[k] = sanitizeSlice(v)
		case "maxItems", "minItems", "maxLength", "minLength", "maxProperties", "minProperties":
			if s, ok := v.(string); ok {
				if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
					out[k] = n
				} else {
					out[k] = v
				}
			} else {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}

	if nullable, ok := schema["nullable"].(bool); ok && nullable {
		if t, ok := out["type"].(string); ok && t != "" && t != "null" {
			out["type"] = []string{t, "null"}
		}
	}

	return out
}

func sanitizeSlice(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(arr))
	for i, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out[i] = sanitizeSchema(m)
		} else {
			out[i] = item
		}
	}
	return out
}

func isReasoningModel(model string) bool {
	m := strings.ToLower(model)
	if strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") || strings.HasPrefix(m, "gpt-5") {
		return true
	}
	return strings.Contains(m, "reason") ||
		strings.Contains(m, "thinking") ||
		strings.Contains(m, "r1") ||
		strings.Contains(m, "qwq") ||
		strings.Contains(m, "gemini-2.5") ||
		strings.Contains(m, "gemini-3")
}

func mapThinkingToEffort(tc *ThinkingConfig) string {
	if tc == nil {
		return ""
	}
	if tc.ThinkingLevel != "" {
		return strings.ToLower(tc.ThinkingLevel)
	}
	if tc.ThinkingBudget != nil {
		b := *tc.ThinkingBudget
		switch {
		case b <= 0:
			return ""
		case b <= 2048:
			return "low"
		case b <= 8192:
			return "medium"
		default:
			return "high"
		}
	}
	if tc.IncludeThoughts != nil && *tc.IncludeThoughts {
		return "medium"
	}
	return ""
}
