package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"proxy-configuration-translation/internal/config"
	"proxy-configuration-translation/internal/proxy"
)

func TestAppLifecycleAndCCSwitchInfo(t *testing.T) {
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list",
				"data": []map[string]any{
					{"id": "gpt-4o"},
					{"id": "gpt-5"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockUpstream.Close()

	app := NewApp()
	cfg := config.DefaultConfig()
	cfg.Port = "0" // Let OS pick an ephemeral free port for testing
	cfg.UpstreamBaseURL = mockUpstream.URL + "/v1"
	cfg.OpenAIAPIKey = "test-key"
	cfg.MinimizeToTray = true

	app.mu.Lock()
	app.cfg = cfg
	app.mu.Unlock()
	app.manager.SetConfig(cfg)

	// Start proxy
	stats, err := app.StartProxy()
	if err != nil {
		t.Fatalf("StartProxy failed: %v", err)
	}
	defer func() { _, _ = app.StopProxy() }()

	if !stats.Running {
		t.Fatalf("expected proxy to be running")
	}

	// Default CC Switch info before FetchModels
	info := app.GetCCSwitchInfo()
	if info.Protocol != "Gemini Native (genai)" {
		t.Fatalf("unexpected protocol: %q", info.Protocol)
	}
	if info.APIKey != "local-proxy" {
		t.Fatalf("expected default local-proxy APIKey, got %q", info.APIKey)
	}
	if len(info.Models) == 0 {
		t.Fatalf("expected default models list")
	}

	// FetchModels populates cache and updates CC Switch info
	models, err := app.FetchModels()
	if err != nil {
		t.Fatalf("FetchModels failed: %v", err)
	}
	if len(models) != 2 || models[0] != "gpt-4o" || models[1] != "gpt-5" {
		t.Fatalf("unexpected models: %#v", models)
	}
	info = app.GetCCSwitchInfo()
	if len(info.Models) != 2 || info.Models[1] != "gpt-5" {
		t.Fatalf("expected cached models in CCSwitchInfo, got %#v", info.Models)
	}

	// Minimize-to-tray close interception
	if !app.beforeClose(context.Background()) {
		t.Fatalf("expected beforeClose to return true when MinimizeToTray is enabled and not quitting")
	}
	app.quitting.Store(true)
	if app.beforeClose(context.Background()) {
		t.Fatalf("expected beforeClose to return false when quitting")
	}

	// Empty logs returns non-nil slice
	logs := app.GetLogs()
	if logs == nil {
		t.Fatalf("expected non-nil empty logs slice")
	}
	app.ClearLogs()

	// Stop proxy
	stats, err = app.StopProxy()
	if err != nil {
		t.Fatalf("StopProxy failed: %v", err)
	}
	if stats.Running {
		t.Fatalf("expected proxy to be stopped")
	}
}

func TestCCSwitchFiveEffortGatewayExport(t *testing.T) {
	app := NewApp()
	app.cfg.EffortAliasesEnabled = true
	app.cfg.EffortAliasModels = []string{"gpt-6.1-sol"}
	app.cachedModels = []string{"gpt-6.1-sol", "unrelated-model"}
	info := app.GetCCSwitchInfo()
	if len(info.EffortAliases) != 5 {
		t.Fatalf("missing aliases: %+v", info)
	}
	var gateway struct {
		WireProtocol string                    `json:"wireProtocol"`
		Models       []string                  `json:"models"`
		DefaultModel string                    `json:"defaultModel"`
		ModelOptions map[string]map[string]any `json:"modelOptions"`
	}
	if err := json.Unmarshal([]byte(info.GatewayJSON), &gateway); err != nil {
		t.Fatal(err)
	}
	if len(gateway.Models) != 5 || gateway.WireProtocol != "genai" || gateway.DefaultModel != "gpt-6.1-sol"+proxy.EffortAliasMarker+"medium" {
		t.Fatalf("invalid grouped gateway: %+v", gateway)
	}
	for i, alias := range info.EffortAliases {
		if gateway.Models[i] != alias.ID || gateway.ModelOptions[alias.ID]["displayName"] != alias.DisplayName {
			t.Fatalf("missing grouped display name: %+v", gateway)
		}
		if _, exists := gateway.ModelOptions[alias.ID]["effortVariants"]; exists {
			t.Fatal("CC Switch would clamp effortVariants; do not export them")
		}
	}
}
