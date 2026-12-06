package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"proxy-configuration-translation/internal/config"
)

func aliasConfig() config.Config {
	return config.Config{EffortAliasesEnabled: true, EffortAliasModels: []string{"gpt-6.1-sol"}}
}

func TestEffortAliasCatalog(t *testing.T) {
	cfg := aliasConfig()
	aliases := EffortAliases(cfg)
	if len(aliases) != 5 || aliases[3].DisplayName != "gpt-6.1-sol (XHigh)" || aliases[4].DisplayName != "gpt-6.1-sol (Max)" || aliases[4].Label != "Ultra" {
		t.Fatalf("unexpected catalog: %+v", aliases)
	}
	models := PublishedModels([]string{"gpt-6.1-sol", "gpt-4o", "gpt-6.1-sol"}, cfg)
	if len(models) != 6 || models[5].Name != "models/gpt-4o" {
		t.Fatalf("unexpected published models: %+v", models)
	}
	if len(PublishedModels(nil, cfg)) != 5 {
		t.Fatal("explicit private models should be published even if upstream omits them")
	}
	if len(EffortAliases(config.Config{})) != 0 {
		t.Fatal("aliases must be opt-in")
	}
}

func TestConfiguredTranslationKeepsSameModelAndOverridesHostEffort(t *testing.T) {
	for _, alias := range EffortAliases(aliasConfig()) {
		t.Run(alias.Effort, func(t *testing.T) {
			budget := 1
			req := &GenerateContentRequest{
				Contents: []Content{{Role: "user", Parts: []Part{{Text: "hello"}}}},
				GenerationConfig: &GenerationConfig{ThinkingConfig: &ThinkingConfig{
					ThinkingLevel: "LOW", ThinkingBudget: &budget,
				}},
			}
			data, err := TranslateConfiguredRequest(aliasConfig(), alias.ID, req)
			if err != nil {
				t.Fatal(err)
			}
			var out OpenAIRequest
			if err := json.Unmarshal(data, &out); err != nil {
				t.Fatal(err)
			}
			if out.Model != "gpt-6.1-sol" || out.ReasoningEffort != alias.Effort {
				t.Fatalf("wrong model or effort: %+v", out)
			}
			if req.GenerationConfig.ThinkingConfig.ThinkingLevel != "LOW" {
				t.Fatal("translation mutated the incoming request")
			}
		})
	}
	// Opt-in overrides deliberately do not rely on a model-name heuristic.
	cfg := config.Config{EffortAliasesEnabled: true, EffortAliasModels: []string{"vendor/private-model"}}
	data, err := TranslateConfiguredRequest(cfg, "vendor/private-model"+EffortAliasMarker+"max", &GenerateContentRequest{})
	if err != nil || !bytes.Contains(data, []byte(`"model":"vendor/private-model"`)) || !bytes.Contains(data, []byte(`"reasoning_effort":"max"`)) {
		t.Fatalf("private model alias failed: %s, %v", data, err)
	}
}

func TestAliasRejectionAndOrdinaryModelCompatibility(t *testing.T) {
	for _, model := range []string{
		"gpt-6.1-sol" + EffortAliasMarker + "ultra",
		"other" + EffortAliasMarker + "max",
		"gpt-6.1-sol" + EffortAliasMarker + "max@high",
	} {
		if _, err := TranslateConfiguredRequest(aliasConfig(), model, &GenerateContentRequest{}); err == nil {
			t.Errorf("unregistered alias accepted: %s", model)
		}
	}
	if _, err := TranslateConfiguredRequest(config.Config{}, "gpt-6.1-sol"+EffortAliasMarker+"max", &GenerateContentRequest{}); err == nil {
		t.Fatal("disabled alias accepted")
	}
	a, _ := TranslateConfiguredRequest(aliasConfig(), "ordinary-model", &GenerateContentRequest{})
	b, _ := TranslateRequest("ordinary-model", &GenerateContentRequest{})
	if !bytes.Equal(a, b) {
		t.Fatalf("ordinary model changed: %s != %s", a, b)
	}
}

func TestExplicitThinkingLevelMapping(t *testing.T) {
	for in, want := range map[string]string{"LOW": "low", " Medium ": "medium", "high": "high", "Extra": "xhigh", "xhigh": "xhigh", "Ultra": "max", "max": "max"} {
		data, err := TranslateRequest("vendor/private", &GenerateContentRequest{GenerationConfig: &GenerationConfig{ThinkingConfig: &ThinkingConfig{ThinkingLevel: in}}})
		if err != nil {
			t.Fatal(err)
		}
		var out OpenAIRequest
		_ = json.Unmarshal(data, &out)
		if out.ReasoningEffort != want {
			t.Errorf("%q: got %q, want %q", in, out.ReasoningEffort, want)
		}
	}
	if _, err := TranslateRequest("gpt-6.1-sol", &GenerateContentRequest{GenerationConfig: &GenerationConfig{ThinkingConfig: &ThinkingConfig{ThinkingLevel: "imaginary"}}}); err == nil {
		t.Fatal("invalid effort must return an error")
	}
}

func TestEffortAliasesHTTPStreamingAndUnary(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, alias := range EffortAliases(aliasConfig()) {
			t.Run(fmt.Sprintf("%s/stream=%v", alias.Effort, stream), func(t *testing.T) {
				var captured OpenAIRequest
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer upstream-secret" {
						t.Error("wrong upstream route or credentials")
					}
					_ = json.NewDecoder(r.Body).Decode(&captured)
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprint(w, "data: {\"model\":\"gpt-6.1-sol\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"OK\"}}]}\n\ndata: [DONE]\n\n")
					} else {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, `{"model":"gpt-6.1-sol","choices":[{"index":0,"message":{"role":"assistant","content":"OK"}}]}`)
					}
				}))
				defer upstream.Close()
				cfg := aliasConfig()
				cfg.UpstreamBaseURL, cfg.OpenAIAPIKey, cfg.ProxyAPIKey = upstream.URL, "upstream-secret", "local-secret"
				srv := NewProxyServer(cfg)
				method := "generateContent"
				if stream {
					method = "streamGenerateContent"
				}
				req := httptest.NewRequest(http.MethodPost, "/v1beta/models/"+alias.ID+":"+method, strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"LOW","thinkingBudget":1}}}`))
				req.Header.Set("x-goog-api-key", "local-secret")
				rec := httptest.NewRecorder()
				srv.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "OK") {
					t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
				}
				if captured.Model != alias.Model || captured.ReasoningEffort != alias.Effort || captured.Stream != stream {
					t.Fatalf("alias leaked or effort changed: %+v", captured)
				}
				logs := srv.Metrics().GetLogs()
				if len(logs) != 1 || logs[0].UpstreamModel != alias.Model || logs[0].ReasoningEffort != alias.Effort {
					t.Fatalf("missing effective request diagnostics: %+v", logs)
				}
			})
		}
	}
}

func TestUnsupportedEffortUpstreamErrorIsNotDowngraded(t *testing.T) {
	for _, stream := range []bool{false, true} {
		calls := 0
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"max is unsupported"}}`)
		}))
		cfg := aliasConfig()
		cfg.UpstreamBaseURL = upstream.URL
		srv := NewProxyServer(cfg)
		method := "generateContent"
		if stream {
			method = "streamGenerateContent"
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1beta/models/gpt-6.1-sol"+EffortAliasMarker+"max:"+method, strings.NewReader(`{}`)))
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "max is unsupported") || calls != 1 {
			t.Fatalf("upstream rejection was hidden or retried: %d %s (%d calls)", rec.Code, rec.Body.String(), calls)
		}
		upstream.Close()
	}
}

func TestAliasDiscoveryAndModelTester(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"gpt-6.1-sol"}]}`)
			return
		}
		var got OpenAIRequest
		_ = json.NewDecoder(r.Body).Decode(&got)
		if got.Model != "gpt-6.1-sol" || got.ReasoningEffort != "max" {
			t.Errorf("tester bypassed alias handling: %+v", got)
		}
		fmt.Fprint(w, `{"model":"gpt-6.1-sol","choices":[{"index":0,"message":{"role":"assistant","content":"OK"}}]}`)
	}))
	defer upstream.Close()
	cfg := aliasConfig()
	cfg.UpstreamBaseURL = upstream.URL
	rec := httptest.NewRecorder()
	NewProxyServer(cfg).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1beta/models", nil))
	var catalog struct {
		Models []PublishedModel `json:"models"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &catalog)
	if !reflect.DeepEqual(catalog.Models, PublishedModels([]string{"gpt-6.1-sol"}, cfg)) {
		t.Fatalf("wrong discovery catalog: %s", rec.Body.String())
	}
	m := NewManager()
	m.SetConfig(cfg)
	result, err := m.TestModel(context.Background(), "gpt-6.1-sol"+EffortAliasMarker+"max")
	if err != nil || !result.OK || result.UpstreamModel != "gpt-6.1-sol" || result.ReasoningEffort != "max" {
		t.Fatalf("unexpected test result: %+v, %v", result, err)
	}
}
