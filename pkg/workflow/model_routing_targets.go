// This file validates the provider and effective inference target of
// engine.model-routing. Routing runs on GitHub Copilot, or on the native provider of
// an engine that has one (Claude on Anthropic, Codex on OpenAI). AWF routes natively
// only over the matching provider's native HTTPS endpoint: it does not switch
// credentials, translate between providers, or route through custom gateways.

package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// modelRoutingNativeTarget describes the native endpoint used by native routing and
// the frontmatter that can move inference away from it.
type modelRoutingNativeTarget struct {
	host       string
	baseURLEnv string
	keyName    string
}

var modelRoutingNativeTargets = map[LLMProvider]modelRoutingNativeTarget{
	LLMProviderAnthropic: {host: "api.anthropic.com", baseURLEnv: "ANTHROPIC_BASE_URL", keyName: "ANTHROPIC_API_KEY"},
	LLMProviderOpenAI:    {host: "api.openai.com", baseURLEnv: "OPENAI_BASE_URL", keyName: "CODEX_API_KEY or OPENAI_API_KEY"},
}

// validateModelRoutingProviderTarget checks that routing runs on GitHub Copilot or on
// the engine's native provider, that the engine's credentials resolve to the same
// provider, and that native routing is not redirected to a custom target.
func validateModelRoutingProviderTarget(data *EngineRun, engineName string) error {
	engineName = strings.ToLower(engineName)
	provider := modelRoutingProvider(engineName, data)
	native := builtinEnginePolicies[engineName].routing.nativeProvider()
	if provider != LLMProviderGitHub && provider != native {
		if native == "" {
			return NewValidationError("engine.model-provider", string(provider),
				fmt.Sprintf("task-level model routing requires GitHub Copilot inference, but the %s engine resolves to the %q provider", engineName, provider),
				"Set engine.model-provider: github, or remove engine.model-routing.")
		}
		return NewValidationError("engine.model-provider", string(provider),
			fmt.Sprintf("task-level model routing for the %s engine runs only on GitHub Copilot or the engine's native %q provider, but the %s engine resolves to the %q provider; AWF native routing does not cross providers", engineName, native, engineName, provider),
			fmt.Sprintf("Set engine.model-provider: %s (native, with %s) or github, or remove engine.model-routing.", native, modelRoutingNativeTargets[native].keyName))
	}
	if native == "" {
		return nil
	}
	if engineProvider := modelRoutingEngineCredentialProvider(engineName, data); engineProvider != provider {
		return NewValidationError("engine.model-provider", string(provider),
			fmt.Sprintf("task-level model routing for the %s engine resolves to the %q provider, but the engine's credentials resolve to the %q provider from model %q, which routing ignores", engineName, provider, engineProvider, data.Model()),
			fmt.Sprintf("Set engine.model-provider: %s or engine.model-provider: %s explicitly, or remove engine.model-routing.", engineProvider, provider))
	}
	if provider != native {
		return nil
	}
	if source, value := modelRoutingCustomNativeTarget(data, native); source != "" {
		target := modelRoutingNativeTargets[native]
		return NewValidationError(source, value,
			fmt.Sprintf("task-level model routing on the native %q provider requires its native HTTPS endpoint (https://%s), but %s sets a custom target; AWF native routing does not support custom targets, BYOK gateways, or Azure OpenAI", native, target.host, source),
			fmt.Sprintf("Remove %s so the %s engine uses https://%s, use GitHub Copilot inference (engine.model-provider: github), or remove engine.model-routing.", source, engineName, target.host))
	}
	return nil
}

// A fixed model can select GitHub credentials even when routing ignores it.
func modelRoutingEngineCredentialProvider(engineName string, input *EngineRun) LLMProvider {
	if native := builtinEnginePolicies[engineName].routing.nativeProvider(); native != "" {
		return resolveEngineLLMProviderFromModel(input, native)
	}
	return modelRoutingProvider(engineName, input)
}

func validateDeclarativeModelRoutingTarget(data *WorkflowData, workflowEnv map[string]any) error {
	run := workflowEngineSettings(data)
	if !isModelRoutingEnabled(run) {
		return nil
	}
	engineName := declarativeTaskRoutingEngines[data.Engine.ID]
	if engineName == "" {
		return nil
	}
	const providerEnv = "GH_AW_LLM_PROVIDER"
	agent := data.Sandbox.Agent
	effectiveEnv := func(key string) (string, bool) {
		if agent != nil {
			if value, ok := agent.Env[key]; ok {
				return value, true
			}
		}
		if value, ok := data.Engine.Env[key]; ok {
			return value, true
		}
		if value := workflowEnv[key]; value != nil {
			return fmt.Sprint(value), true
		}
		return "", false
	}
	if override, present := effectiveEnv(providerEnv); present && override != string(LLMProviderGitHub) {
		return NewValidationError(providerEnv, override, engineName+" task-level routing requires GitHub Copilot inference",
			"Remove the provider environment override or choose a non-routed "+engineName+" model.")
	}
	target, _ := effectiveEnv("COPILOT_API_TARGET")
	providerURL, _ := effectiveEnv(constants.CopilotProviderBaseURL)
	basePath, _ := effectiveEnv("COPILOT_API_BASE_PATH")
	hasTargetArg := slices.ContainsFunc(customAWFArgs(data.Sandbox, data.Network), func(arg string) bool {
		flag, _, _ := strings.Cut(arg, "=")
		return flag == "--copilot-api-target"
	})
	hasCustomRoute := (data.Engine.ID == "aider" || data.Engine.ID == "crush") && (hasTargetArg || strings.TrimSpace(basePath) != "")
	if isCopilotCustomConfig(run) || hasCustomRoute || strings.TrimSpace(target) != "" ||
		strings.TrimSpace(providerURL) != "" || (agent != nil && agent.Targets["copilot"] != nil) {
		return NewValidationError("model", data.Engine.ModelRouting.Requested, engineName+" task-level routing does not support custom Copilot inference targets",
			"Remove the custom target or choose a non-routed "+engineName+" model.")
	}
	return nil
}

// modelRoutingCustomNativeTarget returns the frontmatter field (and its value) that
// moves native inference away from the provider's native HTTPS endpoint, or "".
func modelRoutingCustomNativeTarget(data *EngineRun, provider LLMProvider) (string, string) {
	if data == nil || data.EngineConfig() == nil {
		return "", ""
	}
	target := modelRoutingNativeTargets[provider]
	if apiTarget := strings.TrimSpace(data.EngineConfig().APITarget); apiTarget != "" && !strings.EqualFold(apiTarget, target.host) {
		return "engine.api-target", apiTarget
	}
	if engineEnvHasNonEmptyValue(data, target.baseURLEnv) {
		baseURL := strings.TrimSpace(data.EngineConfig().Env[target.baseURLEnv])
		if !isModelRoutingNativeBaseURL(baseURL, target.host) {
			return "engine.env." + target.baseURLEnv, baseURL
		}
	}
	if data.Sandbox().Agent != nil && data.Sandbox().Agent.Targets[string(provider)] != nil {
		return "sandbox.agent.targets." + string(provider), ""
	}
	// engine.auth for another cloud (Azure OpenAI or GCP) routes inference to that
	// cloud's endpoint rather than the native provider's.
	if auth := data.EngineConfig().Auth; auth != nil && auth.Provider != "" && !strings.EqualFold(auth.Provider, string(provider)) {
		return "engine.auth", auth.Provider
	}
	return "", ""
}

// isModelRoutingNativeBaseURL reports whether baseURL is the provider's native HTTPS
// endpoint (optionally with its /v1 path).
func isModelRoutingNativeBaseURL(baseURL, host string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimRight(baseURL, "/")), "https://")
	if !ok {
		return false
	}
	pathPart, hasVersion := strings.CutPrefix(rest, host)
	return hasVersion && (pathPart == "" || pathPart == "/v1")
}
