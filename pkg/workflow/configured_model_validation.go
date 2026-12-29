package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
)

func (c *resolver) warnCopilotIntegrationModelAvailability(data *EngineRun, markdownPath string) {
	if data == nil || data.EngineConfig() == nil || data.EngineConfig().ID != "copilot" ||
		NewCopilotEngine().ResolveLLMProvider(data) != LLMProviderGitHub ||
		data.EngineConfig().Env[constants.CopilotProviderBaseURL] != "" {
		return
	}
	model := strings.ToLower(strings.TrimSpace(data.Model()))
	if strings.Contains(model, "${{") {
		return
	}
	model, _, _ = strings.Cut(model, "?")
	model = strings.TrimPrefix(strings.TrimPrefix(model, "github-copilot/"), "copilot/")
	if !strings.HasPrefix(model, "gemini-") {
		return
	}
	message := fmt.Sprintf("Copilot model %q may not be available to the agentic-workflows integration, even when enabled by organization policy and available in the standalone Copilot CLI. Select a model in the workflow's live catalog; enabling missing Gemini models for agentic-workflows requires Copilot API support", data.Model())
	c.report.Warning(console.FormatWarningMessage(
		formatCompilerMessage(markdownPath, "warning", message)))
}

func (c *resolver) warnCodexCopilotModelCompatibility(data *EngineRun, markdownPath string) {
	if data == nil || data.EngineConfig() == nil ||
		data.EngineConfig().ID != string(constants.CodexEngine) {
		return
	}

	model := strings.TrimSpace(data.Model())
	if model == "" || strings.Contains(model, "${{") {
		return
	}
	model = strings.ToLower(model)
	baseModel, _, _ := strings.Cut(model, "?")
	usesGitHubInference := strings.HasPrefix(baseModel, "copilot/") ||
		NewCodexEngine().ResolveLLMProvider(data) == LLMProviderGitHub
	if !usesGitHubInference || codexModelID(baseModel) == "auto" || isCodexCompatibleModel(baseModel) {
		return
	}
	// An alias is resolved at runtime by the Codex harness; its result cannot be judged here.
	if configuredModelAliasKey(data.Model(), data.ModelPolicy().Aliases) != "" {
		return
	}

	message := fmt.Sprintf(
		"Codex with model %q may fail because Codex relies on capabilities that general-purpose Copilot models do not provide. Select a supported Codex model such as copilot/gpt-6.1-sol",
		data.Model(),
	)
	c.report.Warning(console.FormatWarningMessage(
		formatCompilerMessage(markdownPath, "warning", message)))
}

// configuredModelAliasKey returns the gh-aw alias key used by a configured model (after
// removing an optional provider/ prefix and ?parameters), or "" when the model is an
// exact id or a GitHub Actions expression.
func configuredModelAliasKey(model string, aliases map[string][]string) string {
	model = strings.TrimSpace(model)
	if model == "" || strings.Contains(model, "${{") {
		return ""
	}
	base, _, _ := strings.Cut(model, "?")
	if _, after, found := strings.Cut(base, "/"); found {
		base = after
	}
	if _, ok := aliases[base]; ok && base != "" {
		return base
	}
	return ""
}

// engineHandlesDeclarativeAutoSelector reports whether data uses an opted-in
// declarative engine's unshadowed automatic tier selector on an enabled provider.
func engineHandlesDeclarativeAutoSelector(data *EngineRun, engineID string) bool {
	cap, ok := getModelRoutingEngineCapability(engineID)
	if !ok || len(cap.SelectorProviders) == 0 || data == nil || data.EngineConfig() == nil || data.EngineConfig().ModelCatalogDisabled {
		return false
	}
	if data.Sandbox().AgentDisabled() || !apiProxySupportsModelSelector(data) {
		return false
	}
	if overrides := workflowModelAliasOverrides(data.ModelPolicy().Aliases); overrides != nil {
		if _, shadowed := overrides["auto"]; shadowed {
			return false
		}
	}
	base, _, _ := strings.Cut(strings.TrimSpace(data.Model()), "?")
	prefix, _, hasPrefix := strings.Cut(base, "/")
	if !hasPrefix {
		return false
	}
	provider := strings.ToLower(strings.TrimSpace(prefix))
	switch provider {
	case "github", "github-copilot":
		provider = "copilot"
	}
	return slices.Contains(cap.SelectorProviders, provider)
}

// warnEngineCannotResolveModelAlias warns when an engine that does not run the shared
// "resolve configured model" step (Gemini and declarative engines) is given a gh-aw
// alias: the alias would reach the engine's CLI unchanged.
func (c *resolver) warnEngineCannotResolveModelAlias(data *EngineRun, markdownPath string) {
	if data == nil || data.EngineConfig() == nil {
		return
	}
	engineID := engineConfigID(data.EngineConfig())
	if engineID == "" || engineRunsSharedModelResolution(engineID) {
		return
	}
	alias := configuredModelAliasKey(data.Model(), data.ModelPolicy().Aliases)
	if alias == "" {
		return
	}
	if alias == "auto" && engineHandlesDeclarativeAutoSelector(data, engineID) {
		return
	}
	message := fmt.Sprintf("engine %q does not resolve gh-aw model aliases yet: model %q uses alias %q, which is passed to the engine unchanged. Use an exact model id with this engine", engineID, data.Model(), alias)
	c.report.Warning(console.FormatWarningMessage(
		formatCompilerMessage(markdownPath, "warning", message)))
}

func isCodexCompatibleModel(model string) bool {
	if strings.Contains(model, "codex") {
		return true
	}
	switch codexModelID(model) {
	case "gpt-6.1-sol", "gpt-6-sol", "gpt-6-luna", "gpt-6-astra",
		"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna":
		return true
	default:
		return false
	}
}

func (c *resolver) warnUnknownConfiguredModels(data *WorkflowData, markdownPath string) {
	if c.configuredModelValidator == nil {
		return
	}
	for _, warning := range c.configuredModelValidator(data) {
		c.report.Warning(console.FormatWarningMessage(
			formatCompilerMessage(markdownPath, "warning", warning)))
	}
}

// warnClaudeCopilotSettingsOverride warns when a Claude-on-Copilot workflow passes its
// own --settings in engine.args, because gh-aw then keeps that value and does not add
// the Copilot model-id map (modelOverrides) for Claude Code.
func (c *resolver) warnClaudeCopilotSettingsOverride(data *EngineRun, markdownPath string) {
	if data == nil {
		return
	}
	if engineConfigID(data.EngineConfig()) == string(constants.ClaudeEngine) {
		warnClaudeCopilotSettingsArgs(&c.report, "engine.args", data, markdownPath)
	}
}

// warnClaudeCopilotDetectionSettingsOverride is the safe-outputs.threat-detection.engine
// counterpart of warnClaudeCopilotSettingsOverride. It runs once safe-outputs are parsed
// and resolves the detection provider and model as the detection job does, so a copilot/
// main model selects Copilot inference for the detection engine too.
func (c *compilation) warnClaudeCopilotDetectionSettingsOverride(data *WorkflowData, markdownPath string) {
	if data == nil || !IsDetectionJobEnabled(data.SafeOutputs) {
		return
	}
	td := data.SafeOutputs.ThreatDetection.EngineConfig
	if td == nil || td.ID != string(constants.ClaudeEngine) {
		return
	}
	config := *td
	config.LLMProvider = resolveExternalDetectorEngineConfig(data, td.ID, "").LLMProvider
	detectionData := agentrun.ProviderSettings(agentrun.Host{}, &config, nil, resolveThreatDetectionModel(data, td.ID, NewClaudeEngine()), nil)
	warnClaudeCopilotSettingsArgs(&c.settings.report, "safe-outputs.threat-detection.engine.args", detectionData, markdownPath)
}

func warnClaudeCopilotSettingsArgs(report *diagnostics.Reporter, field string, data *EngineRun, markdownPath string) {
	config := data.EngineConfig()
	if config == nil || !claudeArgsHaveSettings(config.Args) || !claudeUsesCopilotInference(data) {
		return
	}
	message := field + " passes --settings, so the Copilot model-id map (modelOverrides) for Claude Code was not added. " +
		"Add a modelOverrides entry that maps each Anthropic model id to its Copilot id (for example \"claude-haiku-4-5\": \"claude-haiku-4.5\") to your --settings value"
	report.Warning(console.FormatWarningMessage(
		formatCompilerMessage(markdownPath, "warning", message)))
}
