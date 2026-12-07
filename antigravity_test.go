package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"proxy-configuration-translation/internal/proxy"
)

func TestConfigureAntigravityImages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/agy/v1beta/models" || r.Header.Get("X-Goog-Api-Key") != "" {
			t.Error("unexpected catalog request")
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"models":[
			{"name":"models/gemini","inputTokenLimit":128000,"thinking":true},
			{"name":"models/ccs-gpt--gpt-6-ccs-effort-low","displayName":"GPT 6 (Low)"},
			{"name":"models/ccs-gpt--gpt-6-ccs-effort-max","displayName":"GPT 6 (Max)"}
		]}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	const aliasID = "ccs-gpt--gpt-6-ccs-effort-low"
	const gatewayKey = "fixture"
	config := map[string]any{
		"gateway":      map[string]any{"enabled": true, "url": server.URL + "/agy", "wireProtocol": "genai", "apiKey": gatewayKey},
		"userSettings": map[string]any{"theme": "dark"},
		"models": map[string]any{
			"defaultModelId": aliasID,
			"list":           []map[string]any{{"modelId": aliasID, "custom": true}},
		},
	}
	original := jsonValue(config)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	aliases := []proxy.EffortAlias{{ID: "gpt-6-ccs-effort-low"}, {ID: "gpt-6-ccs-effort-max"}}
	status, err := configureAntigravityImages(path, aliases, false)
	if err != nil || status.Ready || status.AliasCount != 2 || status.ModelCount != 3 {
		t.Fatalf("unexpected initial check: %+v, %v", status, err)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, original) {
		t.Fatal("status check modified the config")
	}
	status, err = configureAntigravityImages(path, aliases, true)
	if err != nil || !status.Ready || !status.Applied {
		t.Fatalf("unexpected apply result: %+v, %v", status, err)
	}
	backup, err := os.ReadFile(status.BackupPath)
	if err != nil || !bytes.Equal(backup, original) {
		t.Fatal("backup did not preserve the original config")
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Gateway      json.RawMessage   `json:"gateway"`
		UserSettings map[string]string `json:"userSettings"`
		Models       struct {
			Default string           `json:"defaultModelId"`
			List    []map[string]any `json:"list"`
		} `json:"models"`
	}
	if err := json.Unmarshal(updated, &saved); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(jsonValue(saved.Gateway), jsonValue(config["gateway"])) || saved.UserSettings["theme"] != "dark" || saved.Models.Default != aliasID {
		t.Fatal("apply changed the gateway, user settings, or selected default")
	}
	list := saved.Models.List
	if len(list) != 3 || list[0]["supportsThinking"] != true || list[0]["supportsImages"] != nil || list[1]["custom"] != true || list[1]["supportsImages"] != true || list[2]["displayName"] != "GPT 6 (Max)" || list[2]["supportsImages"] != true {
		t.Fatal("apply did not preserve the mixed catalog or configure its aliases")
	}
	status, err = configureAntigravityImages(path, aliases, true)
	if err != nil || !status.Ready || status.Applied || status.BackupPath != "" {
		t.Fatalf("reapplying should be a no-op: %+v, %v", status, err)
	}
}

func TestAntigravityImageRepairSkipsGoogleAccountMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := []byte(`{"userSettings":{"theme":"dark"}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	status, err := configureAntigravityImages(path, []proxy.EffortAlias{{ID: "gpt-6-ccs-effort-low"}}, true)
	if err == nil || status.Applied || status.BackupPath != "" {
		t.Fatalf("unexpected account-mode result: %+v, %v", status, err)
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, current) {
		t.Fatal("repair modified the account-mode configuration")
	}
}
