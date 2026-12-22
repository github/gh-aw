package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func fallbackModelProvider(model string, primary LLMProvider) LLMProvider {
	if prefix, _, ok := strings.Cut(model, "/"); ok {
		if strings.EqualFold(prefix, "gemini") || strings.EqualFold(prefix, "google") {
			return "gemini"
		}
		if provider, known := llmProviderAliases[strings.ToLower(prefix)]; known {
			return provider
		}
	}
	return primary
}

func automaticFallbackModelProvider(model string, primary LLMProvider) (LLMProvider, bool) {
	base, _, _ := strings.Cut(strings.TrimSpace(model), "?")
	switch strings.ToLower(base) {
	case "auto":
		return primary, true
	case "copilot/auto", "github-copilot/auto":
		return LLMProviderGitHub, true
	default:
		return "", false
	}
}

func isUnshadowedBuiltinChain(name string, mappings map[string][]string) bool {
	if len(mappings) == 0 || isBuiltinOnlyAliasMap(mappings) {
		return true
	}
	builtins := getBuiltinOnlyAliasMap()
	visited := make(map[string]struct{})
	var check func(alias string) bool
	check = func(alias string) bool {
		if _, seen := visited[alias]; seen {
			return true
		}
		visited[alias] = struct{}{}
		entries, exists := mappings[alias]
		if !exists {
			return alias == name
		}
		if !slices.Equal(entries, builtins[alias]) {
			return false
		}
		for _, entry := range entries {
			base, _, _ := strings.Cut(strings.TrimSpace(entry), "?")
			if _, refExists := mappings[base]; refExists {
				if !check(base) {
					return false
				}
			}
		}
		return true
	}
	return check(name)
}

func fallbackModelProviders(input engineInput) []LLMProvider {
	data := engineSettings(input)
	if data == nil || data.EngineConfig() == nil || len(data.EngineConfig().FallbackModels) == 0 {
		return nil
	}
	engine := data.ResolvedRuntime()
	if engine == nil {
		return nil
	}
	resolver, ok := engine.(InferenceProviderResolver)
	var primary LLMProvider
	if engine.GetID() == "gemini" {
		primary = "gemini"
	} else if ok {
		primary = resolver.ResolveLLMProvider(data)
		if primary == "google" {
			primary = "gemini"
		}
	} else {
		return nil
	}
	providers := []LLMProvider{primary}
	aliases := data.ModelPolicy().Aliases
	appendProviders := func(model string) {
		entries := expandModelPatterns(model, aliases, string(primary))
		if len(entries) == 0 {
			entries = []string{model}
		}
		for _, entry := range entries {
			provider := fallbackModelProvider(entry, primary)
			if !slices.Contains(providers, provider) {
				providers = append(providers, provider)
			}
		}
	}
	// Built-in sizes resolve within the current provider's catalogue. Their
	// other vendor patterns are not cross-provider retry targets.
	base, _, _ := strings.Cut(data.Model(), "?")
	if provider, isAuto := automaticFallbackModelProvider(data.Model(), primary); isAuto && isUnshadowedBuiltinChain("auto", aliases) {
		if !slices.Contains(providers, provider) {
			providers = append(providers, provider)
		}
	} else if sizeAliasMode(base) == "" || !isUnshadowedBuiltinChain(base, aliases) {
		appendProviders(data.Model())
	}
	for _, model := range data.EngineConfig().FallbackModels {
		appendProviders(model)
	}
	return providers
}

func fallbackProviderSecretNames(input engineInput) []string {
	data := engineSettings(input)
	var names []string
	for _, provider := range fallbackModelProviders(data) {
		if provider == LLMProviderAnthropic && (isAnthropicWIF(data) || isDatabricksOIDC(data)) ||
			provider == LLMProviderOpenAI && usesOIDCForOpenAI(data) {
			continue
		}
		names = append(names, llmProviderSecretNames(provider)...)
	}
	return names
}

func applyFallbackProviderEnv(env map[string]string, data *EngineRun) {
	for _, provider := range fallbackModelProviders(data) {
		if provider == LLMProviderAnthropic && (isAnthropicWIF(data) || isDatabricksOIDC(data)) ||
			provider == LLMProviderOpenAI && usesOIDCForOpenAI(data) {
			continue
		}
		for _, name := range llmProviderSecretNames(provider) {
			env[name] = llmProviderSecretExpression(provider, data)
		}
	}
	if len(fallbackModelProviders(data)) > 1 {
		env[constants.CopilotBYOKDummyAPIKeyEnvVar] = constants.CopilotBYOKDummyAPIKey
	}
}

func usesOIDCForOpenAI(data *EngineRun) bool {
	if data == nil || data.EngineConfig() == nil {
		return false
	}
	switch data.EngineConfig().ID {
	case "codex":
		return isCodexAzureOIDC(data) || isCodexOpenAIWIF(data)
	case "pi":
		return isPiAzureOIDC(data)
	default:
		return false
	}
}

func fallbackProviderValidationStepID(provider LLMProvider) string {
	return "validate-fallback-" + string(provider)
}

type fallbackValidationStep struct {
	id    string
	lines GitHubActionStep
}

func buildFallbackProviderValidationSteps(data *WorkflowData) []fallbackValidationStep {
	providers := fallbackModelProviders(data)
	if len(providers) < 2 || data.Engine.Command != "" || strings.TrimSpace(data.Environment) != "" {
		return nil
	}
	var steps []fallbackValidationStep
	for _, provider := range providers[1:] {
		if provider == LLMProviderGitHub && hasCopilotRequestsWritePermission(data) ||
			provider == LLMProviderAnthropic && (isAnthropicWIF(data) || isDatabricksOIDC(data)) {
			continue
		}
		id := fallbackProviderValidationStepID(provider)
		lines := GenerateMultiSecretValidationStepWithID(
			llmProviderSecretNames(provider), "fallback "+string(provider), llmProviderDocsURL(provider),
			getEngineEnvOverrides(data), id)
		steps = append(steps, fallbackValidationStep{id: id, lines: lines})
	}
	return steps
}

// isAutomaticFallbackRetryModel reports whether a fallback-models retry entry
// names an automatic selector ("auto" or "<prefix>/auto", with optional query
// parameters).
func isAutomaticFallbackRetryModel(model string) bool {
	base, _, _ := strings.Cut(strings.TrimSpace(model), "?")
	if _, name, qualified := strings.Cut(base, "/"); qualified {
		base = name
	}
	return strings.EqualFold(base, "auto")
}

func validateEngineFallbackModels(data *WorkflowData) error {
	return validateEngineFallbackModelsWithPins(data, actionPinServices{})
}

func (c *Compiler) validateEngineFallbackModels(data *WorkflowData) error {
	return validateEngineFallbackModelsWithPins(data, c.pinServices())
}

func validateEngineFallbackModelsWithPins(input engineInput, pins actionPinServices) error {
	data := pins.settings(input)
	if data == nil || data.EngineConfig() == nil || len(data.EngineConfig().FallbackModels) == 0 {
		return nil
	}
	cfg := data.EngineConfig()
	if cfg.ModelRouting != nil {
		return errors.New("engine.fallback-models cannot be combined with engine.model-routing; use fixed models for fallback")
	}
	for _, model := range cfg.FallbackModels {
		if conditions.ContainsExpression(model) || strings.TrimSpace(model) == "" || strings.Contains(model, "*") {
			return fmt.Errorf("engine.fallback-models must contain non-empty literal model identifiers, got %q", model)
		}
		if isAutomaticFallbackRetryModel(model) {
			return fmt.Errorf("engine.fallback-models requires concrete model identifiers, got automatic selector %q; replace it with a concrete model ID supported by the configured provider", model)
		}
		if errs := validateModelIdentifierStrings([]string{model}, "engine.fallback-models"); len(errs) > 0 {
			return fmt.Errorf("%s", errs[0])
		}
	}
	return validateAWFFallbackModelsWithPins(data, pins)
}
