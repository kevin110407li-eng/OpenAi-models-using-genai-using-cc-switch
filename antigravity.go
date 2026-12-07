package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"proxy-configuration-translation/internal/proxy"
)

type AntigravityImageStatus struct {
	ModelCount int    `json:"modelCount"`
	AliasCount int    `json:"aliasCount"`
	Ready      bool   `json:"ready"`
	Applied    bool   `json:"applied"`
	BackupPath string `json:"backupPath,omitempty"`
}

func (a *App) CheckAntigravityImages() (AntigravityImageStatus, error) {
	return a.antigravityImages(false)
}

func (a *App) ConfigureAntigravityImages() (AntigravityImageStatus, error) {
	return a.antigravityImages(true)
}

func (a *App) antigravityImageRepairLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if a.GetConfig().AutoRepairAntigravityImages && a.manager.Status().Running {
			status, err := a.antigravityImages(true)
			if err == nil && status.Applied {
				a.emitEvent("antigravity:images-repaired", status)
			}
		}
		select {
		case <-a.stopStatusCh:
			return
		case <-ticker.C:
		}
	}
}

func (a *App) antigravityImages(apply bool) (AntigravityImageStatus, error) {
	a.antigravityMu.Lock()
	defer a.antigravityMu.Unlock()
	home, err := os.UserHomeDir()
	if err != nil {
		return AntigravityImageStatus{}, err
	}
	return configureAntigravityImages(filepath.Join(home, ".gemini", "config", "config.json"), proxy.EffortAliases(a.GetConfig()), apply)
}

func configureAntigravityImages(path string, aliases []proxy.EffortAlias, apply bool) (AntigravityImageStatus, error) {
	var status AntigravityImageStatus
	if len(aliases) == 0 {
		return status, errors.New("enable GPT effort aliases in Bridge Settings first")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return status, fmt.Errorf("read the regular Antigravity configuration: %w", err)
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimPrefix(original, []byte("\xef\xbb\xbf")), &config); err != nil {
		return status, errors.New("the regular Antigravity configuration contains invalid JSON")
	}
	var gateway struct {
		Enabled      bool   `json:"enabled"`
		URL          string `json:"url"`
		WireProtocol string `json:"wireProtocol"`
	}
	if err := json.Unmarshal(config["gateway"], &gateway); err != nil || !gateway.Enabled || gateway.WireProtocol != "genai" {
		return status, errors.New("enable the CC Switch GenAI gateway for regular Antigravity first")
	}
	endpoint, err := url.Parse(gateway.URL)
	if err != nil || endpoint.Scheme != "http" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || strings.TrimRight(endpoint.Path, "/") != "/agy" {
		return status, errors.New("the regular Antigravity gateway must point to the local CC Switch /agy route")
	}
	switch endpoint.Hostname() {
	case "127.0.0.1", "::1", "localhost":
	default:
		return status, errors.New("the regular Antigravity gateway must point to the local CC Switch /agy route")
	}
	endpoint.Path, endpoint.RawPath = "/agy/v1beta/models", ""
	client := &http.Client{
		Timeout:       6 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Get(endpoint.String())
	if err != nil {
		return status, errors.New("could not reach the CC Switch model catalog. Check that CC Switch and its local proxy are running")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return status, fmt.Errorf("CC Switch model catalog returned HTTP %d", response.StatusCode)
	}
	var catalog struct {
		Models []struct {
			Name             string `json:"name"`
			DisplayName      string `json:"displayName"`
			InputTokenLimit  int    `json:"inputTokenLimit"`
			OutputTokenLimit int    `json:"outputTokenLimit"`
			Thinking         bool   `json:"thinking"`
			SupportsImages   bool   `json:"supportsImages"`
		} `json:"models"`
		NextPageToken string `json:"nextPageToken"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&catalog); err != nil || len(catalog.Models) == 0 || catalog.NextPageToken != "" {
		return status, errors.New("CC Switch did not return a complete model catalog")
	}

	var models map[string]json.RawMessage
	var existing []map[string]json.RawMessage
	if current := config["models"]; len(current) > 0 {
		if err := json.Unmarshal(current, &models); err != nil {
			return status, errors.New("the existing Antigravity model settings could not be read")
		}
		if list := models["list"]; len(list) > 0 {
			if err := json.Unmarshal(list, &existing); err != nil {
				return status, errors.New("the existing Antigravity model list could not be read")
			}
		}
	}
	if models == nil {
		models = make(map[string]json.RawMessage)
	}
	byID := make(map[string]map[string]json.RawMessage, len(existing))
	for _, entry := range existing {
		var id string
		if json.Unmarshal(entry["modelId"], &id) != nil || id == "" || byID[id] != nil {
			return status, errors.New("the existing Antigravity model list contains a missing or duplicate model ID")
		}
		byID[id] = entry
	}
	aliasIDs := make(map[string]bool, len(aliases))
	for _, alias := range aliases {
		aliasIDs[alias.ID] = true
	}
	seen := make(map[string]bool, len(catalog.Models))
	entries := make([]map[string]json.RawMessage, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		id, ok := strings.CutPrefix(model.Name, "models/")
		if !ok || id == "" || seen[id] {
			return status, errors.New("CC Switch returned an invalid or duplicate model ID")
		}
		seen[id] = true
		entry := maps.Clone(byID[id])
		if entry == nil {
			entry = map[string]json.RawMessage{"modelId": jsonValue(id)}
		}
		entry["displayName"] = jsonValue(model.DisplayName)
		if model.DisplayName == "" {
			entry["displayName"] = jsonValue(id)
		}
		if model.InputTokenLimit > 0 {
			entry["maxTokens"] = jsonValue(model.InputTokenLimit)
			if model.OutputTokenLimit > 0 {
				entry["maxOutputTokens"] = jsonValue(model.OutputTokenLimit)
			}
		}
		if model.Thinking {
			entry["supportsThinking"] = json.RawMessage("true")
		}
		_, memberID, aggregated := strings.Cut(id, "--")
		isAlias := aliasIDs[id] || (aggregated && strings.HasPrefix(id, "ccs-") && aliasIDs[memberID])
		if isAlias {
			status.AliasCount++
		}
		if isAlias || model.SupportsImages {
			entry["supportsImages"] = json.RawMessage("true")
		}
		entries = append(entries, entry)
	}
	status.ModelCount = len(entries)
	if status.AliasCount == 0 {
		return status, errors.New("publish the enabled GPT effort aliases in CC Switch before configuring Antigravity")
	}
	var defaultID string
	if json.Unmarshal(models["defaultModelId"], &defaultID) != nil || !seen[defaultID] {
		defaultID = strings.TrimPrefix(catalog.Models[0].Name, "models/")
	}
	var currentDefault string
	_ = json.Unmarshal(models["defaultModelId"], &currentDefault)
	status.Ready = defaultID == currentDefault && bytes.Equal(jsonValue(existing), jsonValue(entries))
	if status.Ready || !apply {
		return status, nil
	}
	models["defaultModelId"] = jsonValue(defaultID)
	models["list"] = jsonValue(entries)
	config["models"] = jsonValue(models)
	updated, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return status, errors.New("could not encode the updated Antigravity configuration")
	}
	status.BackupPath, err = replaceAntigravityConfig(path, original, append(updated, '\n'))
	if err != nil {
		return status, err
	}
	status.Ready, status.Applied = true, true
	return status, nil
}

// Values are primitives or collections of RawMessages already parsed from JSON.
func jsonValue(value any) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}

func replaceAntigravityConfig(path string, original, updated []byte) (string, error) {
	writeTemp := func(pattern string, data []byte) (string, error) {
		file, err := os.CreateTemp(filepath.Dir(path), pattern)
		if err != nil {
			return "", err
		}
		_, writeErr := file.Write(data)
		if writeErr == nil {
			writeErr = file.Sync()
		}
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = os.Remove(file.Name())
			return "", err
		}
		return file.Name(), nil
	}
	temporary, err := writeTemp(".antigravity-config-*.tmp", updated)
	if err != nil {
		return "", fmt.Errorf("stage the Antigravity configuration: %w", err)
	}
	defer os.Remove(temporary)
	backup, err := writeTemp("antigravity-config-before-image-input-*.json", original)
	if err != nil {
		return "", fmt.Errorf("back up the Antigravity configuration: %w", err)
	}
	latest, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(latest, original) {
		_ = os.Remove(backup)
		return "", errors.New("Antigravity configuration changed during the check. Try again")
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(backup)
		return "", fmt.Errorf("replace the Antigravity configuration: %w", err)
	}
	return backup, nil
}
