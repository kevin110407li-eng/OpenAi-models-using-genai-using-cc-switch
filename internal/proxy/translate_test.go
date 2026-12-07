package proxy

import (
	"encoding/json"
	"reflect"
	"testing"
)

func float64Ptr(v float64) *float64 { return &v }
func intPtr(v int) *int             { return &v }
func boolPtr(v bool) *bool          { return &v }
func strPtr(v string) *string       { return &v }

func TestTranslateRequest_SystemInstructionAndConfig(t *testing.T) {
	req := &GenerateContentRequest{
		SystemInstruction: &Content{
			Parts: []Part{
				{Text: "You are concise."},
				{Text: "ignored thought", Thought: true},
				{Text: "Always verify facts."},
			},
		},
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "Hi"}}},
			{Role: "model", Parts: []Part{{Text: "Hello!"}}},
		},
		GenerationConfig: &GenerationConfig{
			Temperature:      float64Ptr(0.2),
			TopP:             float64Ptr(0.9),
			MaxOutputTokens:  intPtr(512),
			StopSequences:    []string{"END"},
			ResponseMimeType: "application/json",
			ResponseSchema: map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"answer": map[string]any{"type": "STRING"},
				},
			},
			ThinkingConfig: &ThinkingConfig{
				ThinkingBudget: intPtr(4096),
			},
		},
	}

	body, err := TranslateRequest("o3-mini", req)
	if err != nil {
		t.Fatalf("TranslateRequest failed: %v", err)
	}

	var got OpenAIRequest
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("unmarshal OpenAIRequest: %v", err)
	}

	if got.Model != "o3-mini" {
		t.Fatalf("expected model o3-mini, got %q", got.Model)
	}
	if len(got.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(got.Messages))
	}
	if got.Messages[0].Role != "system" || got.Messages[0].Content != "You are concise.\nAlways verify facts." {
		t.Fatalf("unexpected system message: %+v", got.Messages[0])
	}
	if got.Messages[1].Role != "user" || got.Messages[2].Role != "assistant" {
		t.Fatalf("unexpected roles: %q, %q", got.Messages[1].Role, got.Messages[2].Role)
	}
	if got.ReasoningEffort != "medium" {
		t.Fatalf("expected reasoning_effort=medium, got %q", got.ReasoningEffort)
	}
	if got.ResponseFormat == nil || got.ResponseFormat.Type != "json_schema" || got.ResponseFormat.JSONSchema == nil {
		t.Fatalf("expected json_schema response_format, got %+v", got.ResponseFormat)
	}
	if got.ResponseFormat.JSONSchema.Schema["type"] != "object" {
		t.Fatalf("expected lowercased schema type object, got %v", got.ResponseFormat.JSONSchema.Schema["type"])
	}

	// Non-reasoning model should omit reasoning_effort.
	bodyNonReason, err := TranslateRequest("gpt-4o", req)
	if err != nil {
		t.Fatalf("TranslateRequest(gpt-4o) failed: %v", err)
	}
	var gotNonReason OpenAIRequest
	if err := json.Unmarshal(bodyNonReason, &gotNonReason); err != nil {
		t.Fatalf("unmarshal non-reasoning OpenAIRequest: %v", err)
	}
	if gotNonReason.ReasoningEffort != "" {
		t.Fatalf("expected empty reasoning_effort for gpt-4o, got %q", gotNonReason.ReasoningEffort)
	}
}

func TestTranslateRequest_MultimodalInlineData(t *testing.T) {
	req := &GenerateContentRequest{
		Contents: []Content{
			{
				Role: "user",
				Parts: []Part{
					{Text: "Describe this image:"},
					{InlineData: &InlineData{MimeType: "image/png", Data: "aGVsbG8="}},
					{Text: "Be brief."},
				},
			},
		},
	}

	body, err := TranslateRequest("gpt-4o", req)
	if err != nil {
		t.Fatalf("TranslateRequest failed: %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal raw: %v", err)
	}
	msgs := raw["messages"].([]any)
	msg := msgs[0].(map[string]any)
	parts, ok := msg["content"].([]any)
	if !ok || len(parts) != 3 {
		t.Fatalf("expected 3 multimodal content parts, got %#v", msg["content"])
	}
	imgPart := parts[1].(map[string]any)
	if imgPart["type"] != "image_url" {
		t.Fatalf("expected image_url part, got %#v", imgPart)
	}
	imgURL := imgPart["image_url"].(map[string]any)["url"].(string)
	if imgURL != "data:image/png;base64,aGVsbG8=" {
		t.Fatalf("unexpected data URI: %q", imgURL)
	}
}

func TestTranslateRequest_SchemaLowercasingAndNullable(t *testing.T) {
	req := &GenerateContentRequest{
		Contents: []Content{{Role: "user", Parts: []Part{{Text: "call tool"}}}},
		Tools: []Tool{
			{
				FunctionDeclarations: []FunctionDeclaration{
					{
						Name:        "search",
						Description: "Search items",
						Parameters: map[string]any{
							"type": "OBJECT",
							"properties": map[string]any{
								"query":    map[string]any{"type": "STRING", "nullable": true},
								"limit":    map[string]any{"type": "INTEGER"},
								"score":    map[string]any{"type": "NUMBER"},
								"active":   map[string]any{"type": "BOOLEAN"},
								"tags":     map[string]any{"type": "ARRAY", "items": map[string]any{"type": "STRING"}},
								"metadata": map[string]any{"type": "OBJECT", "additionalProperties": map[string]any{"type": "STRING"}},
								"filter": map[string]any{
									"anyOf": []any{
										map[string]any{"type": "STRING"},
										map[string]any{"type": "INTEGER"},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	body, err := TranslateRequest("gpt-4o", req)
	if err != nil {
		t.Fatalf("TranslateRequest failed: %v", err)
	}

	var got OpenAIRequest
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("unmarshal OpenAIRequest: %v", err)
	}
	if len(got.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got.Tools))
	}
	params := got.Tools[0].Function.Parameters
	if params["type"] != "object" {
		t.Fatalf("expected root type=object, got %v", params["type"])
	}
	props := params["properties"].(map[string]any)

	queryProp := props["query"].(map[string]any)
	if _, hasNullable := queryProp["nullable"]; hasNullable {
		t.Fatalf("expected nullable key to be stripped, got %#v", queryProp)
	}
	if !reflect.DeepEqual(queryProp["type"], []any{"string", "null"}) {
		t.Fatalf("expected nullable string type [string null], got %#v", queryProp["type"])
	}
	if props["limit"].(map[string]any)["type"] != "integer" {
		t.Fatalf("expected integer, got %v", props["limit"])
	}
	if props["score"].(map[string]any)["type"] != "number" {
		t.Fatalf("expected number, got %v", props["score"])
	}
	if props["active"].(map[string]any)["type"] != "boolean" {
		t.Fatalf("expected boolean, got %v", props["active"])
	}
	tagsProp := props["tags"].(map[string]any)
	if tagsProp["type"] != "array" || tagsProp["items"].(map[string]any)["type"] != "string" {
		t.Fatalf("unexpected tags array schema: %#v", tagsProp)
	}
	metaProp := props["metadata"].(map[string]any)
	if metaProp["additionalProperties"].(map[string]any)["type"] != "string" {
		t.Fatalf("unexpected additionalProperties schema: %#v", metaProp)
	}
	anyOf := props["filter"].(map[string]any)["anyOf"].([]any)
	if anyOf[0].(map[string]any)["type"] != "string" || anyOf[1].(map[string]any)["type"] != "integer" {
		t.Fatalf("unexpected anyOf schema: %#v", anyOf)
	}
}

func TestTranslateRequest_DeterministicToolCallIDRoundTrip(t *testing.T) {
	req := &GenerateContentRequest{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "Weather in NYC and LA?"}}},
			{
				Role: "model",
				Parts: []Part{
					{FunctionCall: &FunctionCall{Name: "get_weather", Args: map[string]any{"city": "NYC"}}},
					{FunctionCall: &FunctionCall{ID: "explicit_la", Name: "get_weather", Args: map[string]any{"city": "LA"}}},
				},
			},
			{
				Role: "user",
				Parts: []Part{
					{FunctionResponse: &FunctionResponse{Name: "get_weather", Response: map[string]any{"temp": 70}}},
					{FunctionResponse: &FunctionResponse{ID: "explicit_la", Name: "get_weather", Response: map[string]any{"temp": 80}}},
				},
			},
		},
	}

	body1, err := TranslateRequest("gpt-4o", req)
	if err != nil {
		t.Fatalf("TranslateRequest failed: %v", err)
	}
	body2, err := TranslateRequest("gpt-4o", req)
	if err != nil {
		t.Fatalf("TranslateRequest second call failed: %v", err)
	}
	if string(body1) != string(body2) {
		t.Fatalf("expected deterministic output across calls")
	}

	var got OpenAIRequest
	if err := json.Unmarshal(body1, &got); err != nil {
		t.Fatalf("unmarshal OpenAIRequest: %v", err)
	}
	if len(got.Messages) != 4 {
		t.Fatalf("expected 4 messages (user, assistant, tool, tool), got %d", len(got.Messages))
	}
	assistantMsg := got.Messages[1]
	if len(assistantMsg.ToolCalls) != 2 {
		t.Fatalf("expected 2 tool calls, got %d", len(assistantMsg.ToolCalls))
	}
	id1 := assistantMsg.ToolCalls[0].ID
	id2 := assistantMsg.ToolCalls[1].ID
	if id1 != "call_get_weather_1" || id2 != "explicit_la" {
		t.Fatalf("unexpected tool call IDs: %q, %q", id1, id2)
	}
	if got.Messages[2].Role != "tool" || got.Messages[2].ToolCallID != id1 {
		t.Fatalf("expected first tool response to match %q, got %+v", id1, got.Messages[2])
	}
	if got.Messages[3].Role != "tool" || got.Messages[3].ToolCallID != id2 {
		t.Fatalf("expected second tool response to match %q, got %+v", id2, got.Messages[3])
	}
}

func TestTranslateRequest_FunctionResponseInlineImage(t *testing.T) {
	var req GenerateContentRequest
	if err := json.Unmarshal([]byte(`{"contents":[
		{"role":"model","parts":[{"functionCall":{"id":"first","name":"read_file"}},
			{"functionCall":{"id":"second","name":"read_file"}}]},
		{"role":"user","parts":[{"functionResponse":{"id":"first","name":"read_file",
			"response":{"filename":"test.png"},"parts":[{"inlineData":{"mimeType":"image/png","data":"aGVsbG8="}}]}},
			{"functionResponse":{"id":"second","name":"read_file","response":{"text":"done"}}}]}
	]}`), &req); err != nil {
		t.Fatal(err)
	}
	got, err := buildRequest("gpt-6.1-sol", &req, "low")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 4 {
		t.Fatalf("expected an assistant message, two tool replies and an image message, got %d messages", len(got.Messages))
	}
	for i, id := range []string{"first", "second"} {
		msg := got.Messages[i+1]
		if msg.Role != "tool" || msg.ToolCallID != id {
			t.Fatalf("expected tool reply for %q, got %+v", id, msg)
		}
	}
	if got.Messages[1].Content != `{"filename":"test.png"}` {
		t.Fatalf("unexpected tool response content: %v", got.Messages[1].Content)
	}
	msg := got.Messages[3]
	parts, ok := msg.Content.([]OpenAIContentPart)
	if msg.Role != "user" || !ok || len(parts) != 1 || parts[0].Type != "image_url" ||
		parts[0].ImageURL == nil || parts[0].ImageURL.URL != "data:image/png;base64,aGVsbG8=" {
		t.Fatalf("expected PNG in a user message after the tool responses, got %+v", msg)
	}
}

func TestTranslateResponse_NonStreaming(t *testing.T) {
	oai := OpenAIResponse{
		ID:    "chatcmpl-123",
		Model: "gpt-4o",
		Choices: []OpenAIChoice{
			{
				Index: 0,
				Message: &OpenAIResponseMessage{
					Role:             "assistant",
					ReasoningContent: strPtr("thinking step"),
					Content:          strPtr("Calling tool now."),
					ToolCalls: []OpenAIToolCall{
						{
							ID:   "call_1",
							Type: "function",
							Function: OpenAIFunctionCall{
								Name:      "get_weather",
								Arguments: `{"city":"NYC"}`,
							},
						},
					},
				},
				FinishReason: strPtr("tool_calls"),
			},
		},
		Usage: &OpenAIUsage{
			PromptTokens:     10,
			CompletionTokens: 25,
			TotalTokens:      35,
			CompletionTokensDetails: &OpenAICompletionTokensDetails{
				ReasoningTokens: 7,
			},
		},
	}
	raw, _ := json.Marshal(oai)

	out, err := TranslateResponse(raw)
	if err != nil {
		t.Fatalf("TranslateResponse failed: %v", err)
	}

	var resp GenerateContentResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("unmarshal GenerateContentResponse: %v", err)
	}
	if resp.ResponseID != "chatcmpl-123" || resp.ModelVersion != "gpt-4o" {
		t.Fatalf("unexpected metadata: id=%q model=%q", resp.ResponseID, resp.ModelVersion)
	}
	if len(resp.Candidates) != 1 || resp.Candidates[0].FinishReason != "STOP" {
		t.Fatalf("unexpected candidates: %+v", resp.Candidates)
	}
	parts := resp.Candidates[0].Content.Parts
	if len(parts) != 3 {
		t.Fatalf("expected 3 parts (thought, text, functionCall), got %d", len(parts))
	}
	if !parts[0].Thought || parts[0].Text != "thinking step" {
		t.Fatalf("unexpected thought part: %+v", parts[0])
	}
	if parts[1].Text != "Calling tool now." {
		t.Fatalf("unexpected text part: %+v", parts[1])
	}
	if parts[2].FunctionCall == nil || parts[2].FunctionCall.Name != "get_weather" || parts[2].FunctionCall.Args["city"] != "NYC" {
		t.Fatalf("unexpected functionCall part: %+v", parts[2])
	}
	if resp.UsageMetadata == nil || resp.UsageMetadata.ThoughtsTokenCount != 7 || resp.UsageMetadata.TotalTokenCount != 35 {
		t.Fatalf("unexpected usageMetadata: %+v", resp.UsageMetadata)
	}
}

func TestSSETranslator_ChunksAndFlush(t *testing.T) {
	tr := NewSSETranslator()

	// 1. Reasoning chunk
	evs, err := tr.TranslateChunk([]byte(`data: {"id":"c1","model":"o3-mini","choices":[{"index":0,"delta":{"reasoning_content":"step 1"}}]}`))
	if err != nil || len(evs) != 1 {
		t.Fatalf("reasoning chunk failed: err=%v len=%d", err, len(evs))
	}
	var r1 GenerateContentResponse
	_ = json.Unmarshal(evs[0], &r1)
	if !r1.Candidates[0].Content.Parts[0].Thought || r1.Candidates[0].Content.Parts[0].Text != "step 1" {
		t.Fatalf("unexpected reasoning event: %+v", r1)
	}

	// 2. Text chunk
	evs, err = tr.TranslateChunk([]byte(`{"id":"c1","model":"o3-mini","choices":[{"index":0,"delta":{"content":"Hello"}}]}`))
	if err != nil || len(evs) != 1 {
		t.Fatalf("text chunk failed: err=%v len=%d", err, len(evs))
	}
	var r2 GenerateContentResponse
	_ = json.Unmarshal(evs[0], &r2)
	if r2.Candidates[0].Content.Parts[0].Text != "Hello" {
		t.Fatalf("unexpected text event: %+v", r2)
	}

	// 3. Split tool call chunks (no finish_reason yet -> buffered)
	evs, err = tr.TranslateChunk([]byte(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_99","type":"function","function":{"name":"lookup","arguments":"{\"k\":"}}]}}]}`))
	if err != nil || len(evs) != 0 {
		t.Fatalf("expected 0 events while accumulating tool_call, got err=%v len=%d", err, len(evs))
	}
	evs, err = tr.TranslateChunk([]byte(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"v\"}"}}]}}]}`))
	if err != nil || len(evs) != 0 {
		t.Fatalf("expected 0 events on second tool_call fragment, got err=%v len=%d", err, len(evs))
	}

	// 4. Finish reason drains tool calls
	evs, err = tr.TranslateChunk([]byte(`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`))
	if err != nil || len(evs) != 1 {
		t.Fatalf("finish_reason chunk failed: err=%v len=%d", err, len(evs))
	}
	var r4 GenerateContentResponse
	_ = json.Unmarshal(evs[0], &r4)
	if r4.Candidates[0].FinishReason != "STOP" {
		t.Fatalf("expected STOP finishReason, got %q", r4.Candidates[0].FinishReason)
	}
	if len(r4.Candidates[0].Content.Parts) != 1 || r4.Candidates[0].Content.Parts[0].FunctionCall == nil {
		t.Fatalf("expected drained functionCall, got %+v", r4.Candidates[0].Content.Parts)
	}
	fc := r4.Candidates[0].Content.Parts[0].FunctionCall
	if fc.ID != "call_99" || fc.Name != "lookup" || fc.Args["k"] != "v" {
		t.Fatalf("unexpected functionCall: %+v", fc)
	}

	// 5. Usage-only chunk
	evs, err = tr.TranslateChunk([]byte(`{"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":8,"total_tokens":13}}`))
	if err != nil || len(evs) != 1 {
		t.Fatalf("usage chunk failed: err=%v len=%d", err, len(evs))
	}
	var r5 GenerateContentResponse
	_ = json.Unmarshal(evs[0], &r5)
	if r5.UsageMetadata == nil || r5.UsageMetadata.TotalTokenCount != 13 {
		t.Fatalf("unexpected usage metadata: %+v", r5.UsageMetadata)
	}
	if pt, ct := tr.Usage(); pt != 5 || ct != 8 {
		t.Fatalf("expected translator usage (5, 8), got (%d, %d)", pt, ct)
	}

	// 6. [DONE] emits nothing
	evs, err = tr.TranslateChunk([]byte(`data: [DONE]`))
	if err != nil || len(evs) != 0 {
		t.Fatalf("expected no events for [DONE], got err=%v len=%d", err, len(evs))
	}

	// 7. Flush when stream ends without finish_reason
	tr2 := NewSSETranslator()
	_, _ = tr2.TranslateChunk([]byte(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_flush","type":"function","function":{"name":"ping","arguments":"{}"}}]}}]} `))
	flushed := tr2.Flush()
	if len(flushed) != 1 {
		t.Fatalf("expected 1 flushed event, got %d", len(flushed))
	}
	var rf GenerateContentResponse
	_ = json.Unmarshal(flushed[0], &rf)
	if rf.Candidates[0].Content.Parts[0].FunctionCall.ID != "call_flush" {
		t.Fatalf("unexpected flushed functionCall: %+v", rf)
	}
}

func TestSanitizeSchemaNumericStrings(t *testing.T) {
	in := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"steps": map[string]any{
				"type":     "ARRAY",
				"maxItems": "12",
				"minItems": "1",
			},
		},
	}
	out := sanitizeSchema(in)
	props := out["properties"].(map[string]any)
	steps := props["steps"].(map[string]any)
	if v, ok := steps["maxItems"].(int); !ok || v != 12 {
		t.Fatalf("expected maxItems to be int 12, got %T (%v)", steps["maxItems"], steps["maxItems"])
	}
	if v, ok := steps["minItems"].(int); !ok || v != 1 {
		t.Fatalf("expected minItems to be int 1, got %T (%v)", steps["minItems"], steps["minItems"])
	}
}
