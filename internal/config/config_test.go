package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Port != "8318" {
		t.Fatalf("expected default port 8318, got %q", cfg.Port)
	}
	if cfg.UpstreamBaseURL != "" {
		t.Fatalf("expected empty default upstream, got %q", cfg.UpstreamBaseURL)
	}
	if !cfg.MinimizeToTray {
		t.Fatalf("expected MinimizeToTray default true")
	}
	if cfg.AutoStart {
		t.Fatalf("expected AutoStart default false")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "nested", "config.json")

	in := Config{
		Port:                 " 9001 ",
		UpstreamBaseURL:      " https://example.com/v1/// ",
		OpenAIAPIKey:         " sk-test-123 ",
		ProxyAPIKey:          " my-proxy-key ",
		AutoStart:            true,
		MinimizeToTray:       false,
		EffortAliasesEnabled: true,
		EffortAliasModels:    []string{" gpt-6.1-sol ", "", "gpt-6.1-sol", "vendor/private"},
	}

	if err := SaveToPath(cfgPath, in); err != nil {
		t.Fatalf("SaveToPath failed: %v", err)
	}

	got, err := LoadFromPath(cfgPath, "")
	if err != nil {
		t.Fatalf("LoadFromPath failed: %v", err)
	}

	if got.Port != "9001" {
		t.Fatalf("expected trimmed port 9001, got %q", got.Port)
	}
	if got.UpstreamBaseURL != "https://example.com/v1" {
		t.Fatalf("expected trimmed upstream URL, got %q", got.UpstreamBaseURL)
	}
	if got.OpenAIAPIKey != "sk-test-123" {
		t.Fatalf("expected trimmed OpenAIAPIKey, got %q", got.OpenAIAPIKey)
	}
	if got.ProxyAPIKey != "my-proxy-key" {
		t.Fatalf("expected trimmed ProxyAPIKey, got %q", got.ProxyAPIKey)
	}
	if !got.AutoStart {
		t.Fatalf("expected AutoStart true")
	}
	if got.MinimizeToTray {
		t.Fatalf("expected MinimizeToTray false")
	}
	if !got.EffortAliasesEnabled || len(got.EffortAliasModels) != 2 || got.EffortAliasModels[0] != "gpt-6.1-sol" {
		t.Fatalf("alias settings not normalized/persisted: %+v", got)
	}
}

func TestInvalidAliasSettings(t *testing.T) {
	for _, cfg := range []Config{
		{EffortAliasesEnabled: true},
		{EffortAliasModels: []string{"x-ccs-effort-max"}},
		{EffortAliasModels: []string{"models/gpt-6.1-sol"}},
	} {
		if err := SaveToPath(filepath.Join(t.TempDir(), "config.json"), cfg); err == nil {
			t.Fatalf("invalid settings accepted: %+v", cfg)
		}
	}
}

func TestLoadFallbackToEnvAndDotEnv(t *testing.T) {
	tmpDir := t.TempDir()
	dotEnvPath := filepath.Join(tmpDir, ".env")
	dotEnvContent := "# comment\nPORT=8400\nUPSTREAM_BASE_URL=https://dotenv.example/v1/\nOPENAI_API_KEY='sk-dotenv'\nPROXY_API_KEY=\"proxy-dotenv\"\n"
	if err := os.WriteFile(dotEnvPath, []byte(dotEnvContent), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// Env var should override .env when JSON does not exist.
	t.Setenv("PORT", "8500")
	t.Setenv("UPSTREAM_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("PROXY_API_KEY", "")

	missingJSON := filepath.Join(tmpDir, "nonexistent.json")
	got, err := LoadFromPath(missingJSON, dotEnvPath)
	if err != nil {
		t.Fatalf("LoadFromPath failed: %v", err)
	}
	if got.Port != "8500" {
		t.Fatalf("expected env PORT 8500, got %q", got.Port)
	}
	if got.UpstreamBaseURL != "https://dotenv.example/v1" {
		t.Fatalf("expected .env upstream, got %q", got.UpstreamBaseURL)
	}
	if got.OpenAIAPIKey != "sk-dotenv" {
		t.Fatalf("expected .env OpenAIAPIKey, got %q", got.OpenAIAPIKey)
	}
	if got.ProxyAPIKey != "proxy-dotenv" {
		t.Fatalf("expected .env ProxyAPIKey, got %q", got.ProxyAPIKey)
	}
	if !got.MinimizeToTray {
		t.Fatalf("expected MinimizeToTray default true")
	}

	// Partial JSON should keep JSON values and fall back only for missing fields.
	partialJSON := filepath.Join(tmpDir, "partial.json")
	if err := os.WriteFile(partialJSON, []byte(`{"port":"8600","minimizeToTray":false}`), 0o644); err != nil {
		t.Fatalf("write partial.json: %v", err)
	}
	got2, err := LoadFromPath(partialJSON, dotEnvPath)
	if err != nil {
		t.Fatalf("LoadFromPath partial failed: %v", err)
	}
	if got2.Port != "8600" {
		t.Fatalf("expected JSON port 8600, got %q", got2.Port)
	}
	if got2.OpenAIAPIKey != "sk-dotenv" {
		t.Fatalf("expected fallback OpenAIAPIKey from .env, got %q", got2.OpenAIAPIKey)
	}
	if got2.MinimizeToTray {
		t.Fatalf("expected MinimizeToTray false from JSON")
	}
}

func TestConfigPath(t *testing.T) {
	p, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath failed: %v", err)
	}
	if filepath.Base(p) != "config.json" {
		t.Fatalf("expected config.json basename, got %q", p)
	}
}
