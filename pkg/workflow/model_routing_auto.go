// This file normalizes a statically authored main-agent `model: auto` or
// `model: copilot/auto` into `model: router` wherever the workflow is eligible
// for implicit routing on AWF v0.29.21+ (router fallback enabled).
//
// Workflows where routing does not apply or stage-2 validation rejects it keep
// their existing `auto` behavior cleanly without failing compilation. Both
// outcomes emit a deprecation warning during compilation, and `gh aw fix`
// shares the exact same two-stage decision via InspectAutoModelRouting.

package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/engineconfig"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

var modelRoutingAutoLog = logger.New("workflow:model_routing_auto")

// AutoModelRoutingOutcome records how the compiler handled an authored
// main-agent `model: auto` or `model: copilot/auto` value.
type AutoModelRoutingOutcome = modelpolicy.AutoRoutingOutcome

// Deprecated: use engineconfig.AutoModelPathFromFrontmatter.
func AuthoredAutoModelPath(frontmatter map[string]any) ([]string, string, bool) {
	return engineconfig.AutoModelPathFromFrontmatter(frontmatter)
}

// isAuthoredAutoModelValue reports whether model is an exact bare `auto` or
// `copilot/auto` value (no query parameters such as `?effort=high`, no
// GitHub Actions expressions).
func isAuthoredAutoModelValue(model string) (string, bool) {
	return modelpolicy.IsAuthoredAutoModelValue(model)
}

func (c *resolver) resolveAutoModelRouting(data *WorkflowData, authored string, fromImport, canPinLocalProvider bool, workflowFile string) modelChoice {
	choice := authoredChoice(data)
	if data.Engine == nil {
		choice.auto = keepAutoModelOutcome(authored, "", fromImport, "no engine configuration")
		return choice
	}
	id := data.Engine.ID
	if choice.routing != nil {
		choice.auto = &AutoModelRoutingOutcome{AuthoredModel: authored, EngineID: id, FromImport: fromImport, AlreadyConfiguredRouting: true}
		return choice
	}
	trial := choice
	// copilot/auto selects GitHub inference unless a provider was explicitly set.
	if authored == "copilot/auto" && choice.provider == "" && modelRoutingProvider(id, workflowEngineSettings(data)) != LLMProviderGitHub {
		trial.provider = LLMProviderGitHub
	}
	reason := autoModelRoutingStage1Ineligibility(assembleWorkflow(*data, trial, nil), authored)
	if reason == "" {
		trial.model = ""
		trial.routing = &CopilotModelRoutingConfig{Goal: routerModelGoal, Mode: defaultModelRoutingMode, Requested: "router"}
		reason = modelRoutingValidationFailure(c, assembleWorkflow(*data, trial, nil), conciseValidationReason)
	}
	if reason != "" {
		modelRoutingAutoLog.Printf("Model %q kept existing auto behavior in %s: %s", authored, workflowFile, reason)
		choice.auto = keepAutoModelOutcome(authored, id, fromImport, reason)
		return choice
	}
	trial.auto = modelpolicy.RoutedAutoRoutingOutcome(authored, id, fromImport, trial.provider != choice.provider, canPinLocalProvider)
	return trial
}

func keepAutoModelOutcome(authored, engineID string, fromImport bool, reason string) *AutoModelRoutingOutcome {
	return modelpolicy.KeepAutoRoutingOutcome(authored, engineID, fromImport, reason)
}

func autoModelRoutingStage1Ineligibility(data *WorkflowData, authored string) string {
	if reason := modelRoutingRuntimeIneligibility(data); reason != "" {
		return reason
	}
	if !apiProxySupportsRoutingFallback(workflowEngineSettings(data)) {
		return fmt.Sprintf("AWF version does not support router fallback (requires %s or newer)", constants.AWFModelRoutingFallbackMinVersion)
	}
	return autoModelThreatDetectionProviderChange(data.SafeOutputs, authored)
}

func conciseValidationReason(err error) string {
	var validationErr *WorkflowValidationError
	if errors.As(err, &validationErr) && strings.TrimSpace(validationErr.Reason) != "" {
		return strings.TrimSpace(validationErr.Reason)
	}
	firstLine, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	return firstLine
}

// autoModelThreatDetectionProviderChange reports when clearing an authored
// `copilot/auto` model would switch an explicit Claude or Codex threat-detection
// engine from GitHub Copilot to its native provider.
func autoModelThreatDetectionProviderChange(outputs *SafeOutputsConfig, authored string) string {
	if authored != "copilot/auto" || !IsDetectionJobEnabled(outputs) {
		return ""
	}
	td := outputs.ThreatDetection
	if td == nil || td.Model != "" || td.EngineConfig == nil || td.EngineConfig.LLMProvider != "" {
		return ""
	}
	tdEngineID := strings.ToLower(td.EngineConfig.ID)
	if tdEngineID != string(constants.ClaudeEngine) && tdEngineID != string(constants.CodexEngine) {
		return ""
	}
	return fmt.Sprintf("safe-outputs.threat-detection.engine %q relies on the copilot/ prefix to select GitHub Copilot; set safe-outputs.threat-detection.engine.model-provider: github (or a detection model) first", tdEngineID)
}

// reportAutoModelRouting emits the deprecation warning for an authored
// main-agent `model: auto` or `model: copilot/auto` after routing eligibility
// and validation have settled. It runs only from the compilation path so
// parse-only callers stay quiet, and remains a warning even in strict mode.
func reportAutoModelRouting(report *diagnostics.Reporter, outcome *AutoModelRoutingOutcome, markdownPath string) {
	if outcome == nil {
		return
	}
	message := FormatAutoModelRoutingWarning(outcome)
	report.RecordDiagnostic(CompilerDiagnostic{
		Path:    markdownPath,
		Level:   "warning",
		Message: message,
	})
	report.IncrementWarningCount()
	report.Notice(console.FormatWarningMessage(
		formatCompilerMessage(markdownPath, "warning", message)))
}

// FormatAutoModelRoutingWarning formats the compiler deprecation warning for an
// authored main-agent `model: auto` or `model: copilot/auto` value.
func FormatAutoModelRoutingWarning(outcome *AutoModelRoutingOutcome) string {
	if outcome == nil {
		return ""
	}
	if outcome.AlreadyConfiguredRouting {
		if outcome.FromImport {
			return fmt.Sprintf("imported model: %s is deprecated and is overridden by the existing model-routing configuration. "+
				"Override model in this workflow (or check all consumers before removing model: %s from the imported workflow) while keeping your configured routing mode and shortlist. "+
				"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.AuthoredModel)
		}
		return fmt.Sprintf("model: %s is deprecated and is overridden by the existing model-routing configuration. "+
			"Remove model: %s (or migrate engine.model-routing to model: router while preserving your configured mode and shortlist). "+
			"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.AuthoredModel)
	}
	if outcome.FromImport {
		return formatImportedAutoModelRoutingWarning(outcome)
	}
	if outcome.Routed {
		if outcome.AddedGitHubProvider {
			if !outcome.CanAutoFix {
				return fmt.Sprintf("model: %s is deprecated and now routes as model: router on GitHub Copilot. "+
					"Because engine %q is inherited from an import, set engine.model-provider: github alongside the imported engine (or define engine locally) and switch to model: router manually. "+
					"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.EngineID)
			}
			return fmt.Sprintf("model: %s is deprecated and now routes as model: router on GitHub Copilot. "+
				"Run 'gh aw fix --write' to rewrite it to model: router with engine.model-provider: github. "+
				"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel)
		}
		return fmt.Sprintf("model: %s is deprecated and now routes as model: router. "+
			"Run 'gh aw fix --write' to rewrite it to model: router. "+
			"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel)
	}
	providerHint := ""
	if outcome.AuthoredModel == "copilot/auto" && (outcome.EngineID == string(constants.ClaudeEngine) || outcome.EngineID == string(constants.CodexEngine)) {
		providerHint = " (and set engine.model-provider: github to keep GitHub Copilot inference)"
	}
	if outcome.Reason == "engine.model-routing is false" {
		return fmt.Sprintf("model: %s is deprecated; kept non-routed automatic selection because %s. "+
			"Omit model%s to keep automatic selection with model-routing: false, or pin an explicit model or alias. "+
			"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.Reason, providerHint)
	}
	return fmt.Sprintf("model: %s is deprecated; kept non-routed automatic selection because %s. "+
		"To migrate, remove the blocker and switch to model: router, omit model%s (with model-routing: false) for non-routed automatic selection, or pin an explicit model or alias. "+
		"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.Reason, providerHint)
}

func formatImportedAutoModelRoutingWarning(outcome *AutoModelRoutingOutcome) string {
	if outcome.Routed {
		if outcome.AddedGitHubProvider {
			return fmt.Sprintf("imported model: %s is deprecated and now routes as model: router on GitHub Copilot. "+
				"Set model: router in this workflow and engine.model-provider: github on the engine declaration (or check all consumers before updating the imported workflow). "+
				"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel)
		}
		return fmt.Sprintf("imported model: %s is deprecated and now routes as model: router. "+
			"Set model: router in this workflow (or check all consumers before updating the imported workflow). "+
			"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel)
	}
	providerHint := ""
	if outcome.AuthoredModel == "copilot/auto" && (outcome.EngineID == string(constants.ClaudeEngine) || outcome.EngineID == string(constants.CodexEngine)) {
		providerHint = " (setting engine.model-provider: github to keep GitHub Copilot inference)"
	}
	if outcome.Reason == "engine.model-routing is false" {
		return fmt.Sprintf("imported model: %s is deprecated; kept non-routed automatic selection because %s. "+
			"Override model in this workflow, or check all consumers before removing model from the imported workflow%s to keep automatic selection with model-routing: false, or pin an explicit model or alias. "+
			"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.Reason, providerHint)
	}
	return fmt.Sprintf("imported model: %s is deprecated; kept non-routed automatic selection because %s. "+
		"Override model in this workflow (or check all consumers before updating the imported workflow) to switch to model: router once the blocker is removed, remove model%s with model-routing: false for non-routed automatic selection, or pin an explicit model or alias. "+
		"See https://github.github.com/gh-aw/reference/model-routing/", outcome.AuthoredModel, outcome.Reason, providerHint)
}

// InspectAutoModelRouting runs the compiler's full parse and two-stage
// model: auto eligibility pipeline on content (resolving imports relative to
// filePath when non-empty) so `gh aw fix` shares the exact same decision as the
// compiler. Shared/redirect-only workflows and workflows without an eligible
// deprecation target return (nil, nil).
func InspectAutoModelRouting(content, filePath string, readOnly ...bool) (*AutoModelRoutingOutcome, error) {
	virtualPath := filePath
	if virtualPath == "" {
		virtualPath = "workflow.md"
	}
	compiler := NewFileCompiler(CompilerOptions{Quiet: true, NoEmit: true, ReadOnly: len(readOnly) > 0 && readOnly[0]})

	data, err := compiler.ParseWorkflowString(content, virtualPath)
	if err != nil {
		var sharedErr *SharedWorkflowError
		var redirectErr *RedirectOnlyWorkflowError
		if errors.As(err, &sharedErr) || errors.As(err, &redirectErr) {
			return nil, nil
		}
		return nil, err
	}
	return data.ModelPolicy.AutoRouting, nil
}
