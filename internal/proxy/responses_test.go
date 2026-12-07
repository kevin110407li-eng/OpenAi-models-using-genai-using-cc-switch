package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"proxy-configuration-translation/internal/config"
)

func TestResponsesUpstreamThroughProxyAndTester(t *testing.T) {
	const reply = `{"id":"resp_1","model":"gpt-test","status":"completed","output":[
		{"type":"message","content":[{"type":"output_text","text":"OK"}]},
		{"type":"function_call","call_id":"call_new","name":"look","arguments":"{\"number\":1}"}
	],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15,"output_tokens_details":{"reasoning_tokens":2}}}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Errorf("unexpected upstream route or authorization: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var request struct {
			Model      string            `json:"model"`
			Stream     bool              `json:"stream"`
			Store      *bool             `json:"store"`
			Input      []json.RawMessage `json:"input"`
			ToolChoice map[string]string `json:"tool_choice"`
			Reasoning  map[string]string `json:"reasoning"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid test payload", http.StatusBadRequest)
			return
		}
		if request.Model != "gpt-test" || request.Store == nil || *request.Store || request.Reasoning["effort"] != "xhigh" {
			t.Error("model, storage, or reasoning effort was not translated")
		}
		if request.ToolChoice != nil {
			input, _ := json.Marshal(request.Input)
			for _, expected := range []string{`"type":"input_image"`, `"image_url":"data:image/png;base64,AQID"`, `"type":"function_call"`, `"type":"function_call_output"`, `"call_id":"call_old"`} {
				if !strings.Contains(string(input), expected) {
					t.Errorf("translated input is missing %s", expected)
				}
			}
			if request.ToolChoice["name"] != "look" {
				t.Error("named tool choice was lost")
			}
		}
		if request.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"delta\":\"OK\"}\n\n")
			fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", strings.ReplaceAll(reply, "\n", ""))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, reply)
	}))
	defer upstream.Close()

	cfg := config.Config{
		UpstreamBaseURL: upstream.URL + "/v1", UpstreamAPI: config.APIResponses, OpenAIAPIKey: "fixture",
		EffortAliasesEnabled: true, EffortAliasModels: []string{"gpt-test"},
	}
	const alias = "gpt-test-ccs-effort-xhigh"
	const body = `{"contents":[
		{"role":"model","parts":[{"functionCall":{"id":"call_old","name":"look","args":{}}}]},
		{"role":"user","parts":[{"functionResponse":{"id":"call_old","name":"look","response":{"ok":true},"parts":[{"inlineData":{"mimeType":"image/png","data":"AQID"}}]}}]}
	],"tools":[{"functionDeclarations":[{"name":"look"}]}],"toolConfig":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["look"]}}}`
	server := NewProxyServer(cfg)
	for _, endpoint := range []string{"generateContent", "streamGenerateContent?alt=sse"} {
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1beta/models/"+alias+":"+endpoint, strings.NewReader(body)))
		output := recorder.Body.String()
		if recorder.Code != http.StatusOK || strings.Count(output, `"text":"OK"`) != 1 || !strings.Contains(output, `"id":"call_new"`) || !strings.Contains(output, `"thoughtsTokenCount":2`) {
			t.Fatalf("unexpected %s response: %d %s", endpoint, recorder.Code, output)
		}
		log := server.Metrics().GetLogs()[0]
		if log.Error != "" || log.PromptTokens != 10 || log.CompletionTokens != 5 || log.Images.Forwarded != 1 {
			t.Fatalf("unexpected %s log: %+v", endpoint, log)
		}
	}
	manager := NewManager()
	manager.SetConfig(cfg)
	result, err := manager.TestModel(t.Context(), alias)
	if err != nil || !result.OK || result.Reply != "OK" || result.ReasoningEffort != "xhigh" {
		t.Fatalf("unexpected model test result: %+v, %v", result, err)
	}
}

func TestResponsesStreamReportsFailureAndTruncation(t *testing.T) {
	stream := newGenerationStream(config.APIResponses)
	if err := checkGenerationStreamEnd(stream); err == nil {
		t.Fatal("an unterminated stream was reported as complete")
	}
	if _, err := stream.TranslateChunk([]byte(`{"type":"response.failed","response":{"status":"failed"}}`)); err == nil {
		t.Fatal("upstream failure was reported as success")
	}
}
