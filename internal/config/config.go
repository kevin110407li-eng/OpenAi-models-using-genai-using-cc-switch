package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	APIChatCompletions = "chat_completions"
	APIResponses       = "responses"
	DefaultPort        = "8318"
	appDirName         = "genai-openai-proxy"
	configFileName     = "config.json"
)

// Config holds the persisted proxy and desktop application settings.
type Config struct {
	Port                        string   `json:"port"`
	UpstreamBaseURL             string   `json:"upstreamBaseUrl"`
	UpstreamAPI                 string   `json:"upstreamApi"`
	OpenAIAPIKey                string   `json:"openaiApiKey"`
	ProxyAPIKey                 string   `json:"proxyApiKey"`
	AutoStart                   bool     `json:"autoStart"`
	MinimizeToTray              bool     `json:"minimizeToTray"`
	EffortAliasesEnabled        bool     `json:"effortAliasesEnabled"`
	EffortAliasModels           []string `json:"effortAliasModels"`
	AutoRepairAntigravityImages bool     `json:"autoRepairAntigravityImages"`
}

// DefaultConfig returns the default proxy configuration.
func DefaultConfig() Config {
	return Config{
		Port:           DefaultPort,
		UpstreamAPI:    APIChatCompletions,
		AutoStart:      false,
		MinimizeToTray: true,
	}
}

// Normalize trims whitespace/trailing slashes and fills empty required defaults.
func Normalize(cfg Config) Config {
	cfg.Port = strings.TrimSpace(cfg.Port)
	if cfg.Port == "" {
		cfg.Port = DefaultPort
	}
	cfg.UpstreamBaseURL = strings.TrimRight(strings.TrimSpace(cfg.UpstreamBaseURL), "/")
	if cfg.UpstreamAPI == "" {
		cfg.UpstreamAPI = APIChatCompletions
	}
	cfg.OpenAIAPIKey = strings.TrimSpace(cfg.OpenAIAPIKey)
	cfg.ProxyAPIKey = strings.TrimSpace(cfg.ProxyAPIKey)
	models := make([]string, 0, len(cfg.EffortAliasModels))
	seen := make(map[string]bool)
	for _, model := range cfg.EffortAliasModels {
		model = strings.TrimSpace(model)
		if model != "" && !seen[model] {
			models = append(models, model)
			seen[model] = true
		}
	}
	cfg.EffortAliasModels = models
	return cfg
}

// Validate checks opt-in alias configuration without guessing provider capabilities.
func Validate(cfg Config) error {
	if cfg.UpstreamAPI != "" && cfg.UpstreamAPI != APIChatCompletions && cfg.UpstreamAPI != APIResponses {
		return errors.New("select Chat Completions or OpenAI Responses as the upstream API")
	}
	if cfg.EffortAliasesEnabled && len(cfg.EffortAliasModels) == 0 {
		return errors.New("add at least one upstream model before enabling effort aliases")
	}
	for _, model := range cfg.EffortAliasModels {
		if strings.Contains(model, "-ccs-effort-") || strings.HasPrefix(model, "models/") {
			return errors.New("effort aliases require original upstream model IDs, not alias IDs or models/ paths")
		}
	}
	return nil
}

// ConfigPath returns the path to the JSON config file:
// %APPDATA%\genai-openai-proxy\config.json on Windows, falling back to os.UserConfigDir().
func ConfigPath() (string, error) {
	if runtime.GOOS == "windows" {
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, appDirName, configFileName), nil
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, appDirName, configFileName), nil
}

// Load reads the JSON configuration from ConfigPath() and falls back to environment
// variables and a local .env file for any missing fields.
func Load() (Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return loadWithFallbacks("", ".env")
	}
	return LoadFromPath(path, ".env")
}

// LoadFromPath reads configuration from the given JSON path and falls back to
// environment variables and the given dotEnvPath for missing fields.
func LoadFromPath(path, dotEnvPath string) (Config, error) {
	return loadWithFallbacks(path, dotEnvPath)
}

func loadWithFallbacks(path, dotEnvPath string) (Config, error) {
	cfg := DefaultConfig()
	fileLoaded := false

	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			// Unmarshal into a struct with defaults already set so omitted booleans
			// (like MinimizeToTray) keep their defaults while explicit false is preserved.
			// Clear default strings first so we can distinguish omitted/empty strings.
			cfg.Port = ""
			cfg.UpstreamBaseURL = ""
			if uErr := json.Unmarshal(data, &cfg); uErr != nil {
				return DefaultConfig(), uErr
			}
			fileLoaded = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), err
		}
	}

	dotEnv := parseDotEnv(dotEnvPath)
	lookup := func(key string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		return strings.TrimSpace(dotEnv[key])
	}

	if !fileLoaded {
		if v := lookup("PORT"); v != "" {
			cfg.Port = v
		}
		if v := lookup("UPSTREAM_BASE_URL"); v != "" {
			cfg.UpstreamBaseURL = v
		}
	} else {
		if strings.TrimSpace(cfg.Port) == "" {
			if v := lookup("PORT"); v != "" {
				cfg.Port = v
			}
		}
		if strings.TrimSpace(cfg.UpstreamBaseURL) == "" {
			if v := lookup("UPSTREAM_BASE_URL"); v != "" {
				cfg.UpstreamBaseURL = v
			}
		}
	}

	if strings.TrimSpace(cfg.OpenAIAPIKey) == "" {
		if v := lookup("OPENAI_API_KEY"); v != "" {
			cfg.OpenAIAPIKey = v
		}
	}
	if strings.TrimSpace(cfg.ProxyAPIKey) == "" {
		if v := lookup("PROXY_API_KEY"); v != "" {
			cfg.ProxyAPIKey = v
		}
	}

	return Normalize(cfg), nil
}

// Save normalizes and atomically writes cfg to ConfigPath().
func Save(cfg Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	return SaveToPath(path, cfg)
}

// SaveToPath normalizes and atomically writes cfg to the specified path,
// creating parent directories as needed.
func SaveToPath(path string, cfg Config) error {
	cfg = Normalize(cfg)
	if err := Validate(cfg); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func parseDotEnv(path string) map[string]string {
	out := make(map[string]string)
	if path == "" {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		out[key] = val
	}
	return out
}
