package proxy

import (
	"fmt"
	"strings"

	"proxy-configuration-translation/internal/config"
)

// The marker deliberately differs from CC Switch's @effort marker, which its
// GenAI adapter otherwise removes and clamps to HIGH before reaching us.
const EffortAliasMarker = "-ccs-effort-"

type EffortAlias struct {
	ID          string `json:"id"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Label       string `json:"label"`
	DisplayName string `json:"displayName"`
}

// EffortAliases returns only explicitly opted-in models, never inferred support.
func EffortAliases(cfg config.Config) []EffortAlias {
	aliases := make([]EffortAlias, 0)
	if !cfg.EffortAliasesEnabled {
		return aliases
	}
	levels := []struct{ value, label, native string }{
		{"low", "Low", "Low"}, {"medium", "Medium", "Medium"},
		{"high", "High", "High"}, {"xhigh", "Extra", "XHigh"}, {"max", "Ultra", "Max"},
	}
	for _, model := range cfg.EffortAliasModels {
		for _, level := range levels {
			aliases = append(aliases, EffortAlias{
				ID: model + EffortAliasMarker + level.value, Model: model,
				Effort: level.value, Label: level.label,
				// Antigravity's native parser recognizes XHigh and Max, not Ultra.
				DisplayName: model + " (" + level.native + ")",
			})
		}
	}
	return aliases
}

func resolveEffortAlias(cfg config.Config, id string) (model, effort string, err error) {
	if !strings.Contains(id, EffortAliasMarker) {
		return id, "", nil
	}
	for _, alias := range EffortAliases(cfg) {
		if alias.ID == id {
			return alias.Model, alias.Effort, nil
		}
	}
	return "", "", fmt.Errorf("effort alias %q is not enabled; enable its original model in Settings or select the original model", id)
}

// TranslateConfiguredRequest applies local routing aliases before translation.
// The alias effort wins over host-supplied thinking budgets/levels, and the
// original upstream model ID is preserved exactly (including provider prefixes).
func TranslateConfiguredRequest(cfg config.Config, model string, req *GenerateContentRequest) ([]byte, error) {
	upstream, effort, err := resolveEffortAlias(cfg, model)
	if err != nil {
		return nil, err
	}
	return translateRequest(upstream, req, effort)
}

func buildConfiguredRequest(cfg config.Config, model string, req *GenerateContentRequest) (*OpenAIRequest, error) {
	upstream, effort, err := resolveEffortAlias(cfg, model)
	if err != nil {
		return nil, err
	}
	return buildRequest(upstream, req, effort)
}

type PublishedModel struct {
	Name                       string   `json:"name"`
	DisplayName                string   `json:"displayName"`
	SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
}

// PublishedModels replaces opted-in bases with five grouped display variants.
// Original IDs remain callable for conversations created before opting in.
func PublishedModels(models []string, cfg config.Config) []PublishedModel {
	aliases := EffortAliases(cfg)
	byModel := make(map[string][]EffortAlias)
	for _, alias := range aliases {
		byModel[alias.Model] = append(byModel[alias.Model], alias)
	}
	out := make([]PublishedModel, 0, len(models)+len(aliases))
	seen := make(map[string]bool)
	appendModel := func(id, label string) {
		if seen[id] {
			return
		}
		seen[id] = true
		out = append(out, PublishedModel{"models/" + id, label, []string{"generateContent", "streamGenerateContent"}})
	}
	for _, id := range models {
		if variants := byModel[id]; len(variants) > 0 {
			for _, alias := range variants {
				appendModel(alias.ID, alias.DisplayName)
			}
		} else {
			appendModel(id, id)
		}
	}
	// Explicit configuration also supports private models absent from /models.
	for _, alias := range aliases {
		appendModel(alias.ID, alias.DisplayName)
	}
	return out
}
