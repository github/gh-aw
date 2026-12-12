// This file implements the implicit cost/auto model-routing default.
//
// Eligible main-agent workflows that choose neither a model nor a routing
// configuration, and whose inference runs on GitHub Copilot, are routed with
// goal cost and mode auto. The default is conservative: any explicit model or
// routing choice, the `engine.model-routing: false` opt-out, or a configuration
// whose routing eligibility is uncertain keeps the previous non-routed behavior
// without new errors, warnings, or notices.
//
// For engines with Actions model variables (copilot, claude, codex), the
// activation job decides before AWF starts whether the implicit default applies:
// a nonempty vars.GH_AW_MODEL_AGENT_<ENGINE> or vars.GH_AW_DEFAULT_MODEL_<ENGINE>
// selects the existing non-routed execution path. Explicit routing is unchanged.

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/goccy/go-yaml"
)

var modelRoutingDefaultLog = logger.New("workflow:model_routing_default")

const (
	defaultModelRoutingGoal = "cost"
	defaultModelRoutingMode = "auto"

	// modelRoutingDecisionStepID is the activation step that resolves whether the
	// implicit routing default applies for this run.
	modelRoutingDecisionStepID = "resolve-model-routing"
	// modelRoutingDecisionOutput is the activation step and job output name. The
	// hyphen keeps it outside the experiment-name namespace ([a-zA-Z_][a-zA-Z0-9_]*),
	// so an experiment output can never overwrite the routing decision.
	modelRoutingDecisionOutput = "model-routing"
)

// modelRoutingActiveInActivation is the expression, valid in the activation job,
// that is true when routing applies to this run.
const modelRoutingActiveInActivation = "steps." + modelRoutingDecisionStepID + ".outputs." + modelRoutingDecisionOutput + " == 'true'"

// modelRoutingInactiveInActivation is the activation-job expression that is true
// when the activation decision disabled routing for this run.
const modelRoutingInactiveInActivation = "steps." + modelRoutingDecisionStepID + ".outputs." + modelRoutingDecisionOutput + " != 'true'"

// modelRoutingInactiveDownstream is the downstream-job counterpart of
// modelRoutingInactiveInActivation.
const modelRoutingInactiveDownstream = "needs.activation.outputs." + modelRoutingDecisionOutput + " != 'true'"

// modelRoutingActiveDownstream is the expression, valid in jobs that need the
// activation job, that is true when routing applies to this run.
const modelRoutingActiveDownstream = "needs.activation.outputs." + modelRoutingDecisionOutput + " == 'true'"

// isModelRoutingImplicit reports whether routing comes from the compiler default
// rather than an authored or imported engine.model-routing block.
func isModelRoutingImplicit(data *WorkflowData) bool {
	return isModelRoutingEnabled(data) && data.EngineConfig.ModelRouting.implicit
}

// modelRoutingRuntimeVariables returns the Actions variables that select a fixed
// main-agent model for engines whose legacy non-routed path reads them.
func modelRoutingRuntimeVariables(engineID string) (agentVar, defaultVar string, ok bool) {
	switch strings.ToLower(engineID) {
	case string(constants.CopilotEngine):
		return constants.EnvVarModelAgentCopilot, compilerenv.DefaultModelCopilot, true
	case string(constants.ClaudeEngine):
		return constants.EnvVarModelAgentClaude, compilerenv.DefaultModelClaude, true
	case string(constants.CodexEngine):
		return constants.EnvVarModelAgentCodex, compilerenv.DefaultModelCodex, true
	default:
		return "", "", false
	}
}

// isModelRoutingRuntimeGuarded reports whether the activation job decides at run
// time whether routing applies: from the engine's model variables for the
// implicit default, or from the main agent's model expression for dynamic routing.
func isModelRoutingRuntimeGuarded(data *WorkflowData) bool {
	if !isModelRoutingImplicit(data) && !isModelRoutingDynamic(data) {
		return false
	}
	_, _, ok := modelRoutingRuntimeVariables(data.EngineConfig.ID)
	return ok
}

// isModelRoutingUnconditional reports whether routing applies to every run, so
// compile-time emissions can omit the non-routed model settings.
func isModelRoutingUnconditional(data *WorkflowData) bool {
	return isModelRoutingEnabled(data) && !isModelRoutingRuntimeGuarded(data)
}

// withoutModelRouting returns a shallow copy of data whose engine config has no
// routing, describing the non-routed execution path of a runtime-guarded workflow.
func withoutModelRouting(data *WorkflowData) *WorkflowData {
	if !isModelRoutingEnabled(data) {
		return data
	}
	copied := *data
	engineConfig := *data.EngineConfig
	engineConfig.ModelRouting = nil
	copied.EngineConfig = &engineConfig
	return &copied
}

// guardModelExpressionForImplicitRouting wraps a ${{ }} model expression so it is
// empty when the activation job selected routing for this run.
func guardModelExpressionForImplicitRouting(value string) string {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "${{") || !strings.HasSuffix(trimmed, "}}") || strings.Count(trimmed, "${{") != 1 {
		return value
	}
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "${{"), "}}"))
	// When the activation job disables routing, the non-routed model expression is
	// used as is; an empty result falls back to the engine's model variables.
	return fmt.Sprintf("${{ %s && (%s) || '' }}", modelRoutingInactiveDownstream, inner)
}

// guardImplicitRoutingModelEnv wraps the named non-routed model env entries so
// they are populated only when the activation job disabled routing.
func guardImplicitRoutingModelEnv(env map[string]string, data *WorkflowData, keys ...string) {
	if !isModelRoutingRuntimeGuarded(data) {
		return
	}
	for _, key := range keys {
		if value, ok := env[key]; ok {
			env[key] = guardModelExpressionForImplicitRouting(value)
		}
	}
}

// modelRoutingRuntimeFlag returns the GH_AW_MODEL_ROUTING value for the agent job.
func modelRoutingRuntimeFlag(data *WorkflowData) string {
	if isModelRoutingRuntimeGuarded(data) {
		return "${{ " + modelRoutingActiveDownstream + " && '1' || '0' }}"
	}
	return "1"
}

// generateModelRoutingDecisionStep emits the activation step that decides, before
// AWF starts, whether the implicit routing default applies. A nonempty phase-specific
// agent model variable wins over the engine default model variable; either one
// selects the legacy non-routed execution path.
func generateModelRoutingDecisionStep(data *WorkflowData) string {
	if !isModelRoutingRuntimeGuarded(data) {
		return ""
	}
	if isModelRoutingDynamic(data) {
		return generateDynamicModelRoutingDecisionStep(data)
	}
	agentVar, defaultVar, _ := modelRoutingRuntimeVariables(data.EngineConfig.ID)
	return fmt.Sprintf(`      - name: Resolve model routing
        id: %s
        env:
          GH_AW_MODEL_ROUTING: ${{ vars.%s == '' && vars.%s == '' }}
          GH_AW_MODEL_AGENT_OVERRIDE: ${{ vars.%s != '' }}
          GH_AW_DEFAULT_MODEL_OVERRIDE: ${{ vars.%s != '' }}
          GH_AW_MODEL_AGENT_VARIABLE: %s
          GH_AW_DEFAULT_MODEL_VARIABLE: %s
          GH_AW_MODEL_ROUTING_GOAL: %s
          GH_AW_MODEL_ROUTING_MODE: %s
        run: bash "${RUNNER_TEMP}/gh-aw/actions/resolve_model_routing.sh"
`, modelRoutingDecisionStepID, agentVar, defaultVar, agentVar, defaultVar, agentVar, defaultVar, data.EngineConfig.ModelRouting.Goal, data.EngineConfig.ModelRouting.Mode)
}

// declaresModelOrRoutingChoice reports whether the main workflow or its resolved
// imports choose a model or routing: a top-level or engine model (including
// aliases, auto, expressions, and empty values), engine.model-routing (including
// false), fallback models, or a recognized engine.env model override.
func declaresModelOrRoutingChoice(frontmatter map[string]any, model string, engineSpecs []string, mergedEngineModel string, importedModelChoice bool) bool {
	if model != "" || mergedEngineModel != "" || importedModelChoice {
		return true
	}
	if _, ok := frontmatter["model"]; ok {
		return true
	}
	if rawModels, ok := frontmatter["models"].(map[string]any); ok {
		if _, hasDefaultAlias := rawModels[""]; hasDefaultAlias {
			return true
		}
	}
	if declaresTopLevelRoutingChoice(frontmatter) {
		return true
	}
	if engineObj, ok := frontmatter["engine"].(map[string]any); ok && engineObjectDeclaresModelChoice(engineObj) {
		return true
	}
	for _, spec := range engineSpecs {
		var engine any
		if err := decodeModelRoutingJSONDocument(spec, &engine); err != nil {
			return true
		}
		if engineObj, ok := engine.(map[string]any); ok && engineObjectDeclaresModelChoice(engineObj) {
			return true
		}
	}
	return false
}

// normalizedEngineObject returns the engine options of an engine object,
// unwrapping the `engine.pi` form the same way engine extraction does.
func normalizedEngineObject(engineObj map[string]any) map[string]any {
	if pi, ok := engineObj["pi"].(map[string]any); ok {
		return pi
	}
	return engineObj
}

func engineObjectDeclaresModelChoice(engineObj map[string]any) bool {
	engineObj = normalizedEngineObject(engineObj)
	for _, key := range []string{"model", "model-routing", "fallback-models"} {
		if _, ok := engineObj[key]; ok {
			return true
		}
	}
	if env, ok := engineObj["env"].(map[string]any); ok {
		for key := range env {
			if isModelRoutingOverrideEnvKey(key) {
				return true
			}
		}
	}
	return false
}

// applyDefaultModelRouting applies the implicit cost/auto routing default to
// an eligible workflow. Ineligible or uncertain workflows are left unchanged.
func (c *Compiler) applyDefaultModelRouting(ctx *workflowBuildContext) {
	if ctx == nil || ctx.workflowData == nil || ctx.engineSetup == nil || ctx.engineSetup.modelChoiceDeclared {
		return
	}
	data := ctx.workflowData
	if reason := defaultModelRoutingIneligibility(data); reason != "" {
		modelRoutingDefaultLog.Printf("Implicit model routing not applied to %s: %s", filepath.Base(ctx.cleanPath), reason)
		return
	}
	data.EngineConfig.ModelRouting = &CopilotModelRoutingConfig{Goal: defaultModelRoutingGoal, Mode: defaultModelRoutingMode, implicit: true}
	if reason := modelRoutingValidationFailure(c, data, nil); reason != "" {
		data.EngineConfig.ModelRouting = nil
		modelRoutingDefaultLog.Printf("Implicit model routing not applied to %s: %s", filepath.Base(ctx.cleanPath), reason)
		return
	}
	modelRoutingDefaultLog.Printf("Applied implicit model routing (goal=%s, mode=%s) to %s for engine %s", defaultModelRoutingGoal, defaultModelRoutingMode, filepath.Base(ctx.cleanPath), data.EngineConfig.ID)
}

// reportDefaultModelRouting emits the informational notice for a workflow that
// received the implicit routing default. It runs once per compiled workflow from
// the compilation path, so parse-only callers (such as dry-run baselines) stay
// silent. Batch compilation counts workflows for one aggregated notice instead.
func (c *Compiler) reportDefaultModelRouting(data *WorkflowData, markdownPath string) {
	if data == nil || !isModelRoutingImplicit(data) {
		return
	}
	if c.batchMode {
		c.defaultRoutingCount++
		return
	}
	if c.quiet {
		return
	}
	fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr(defaultModelRoutingNotice(filepath.Base(markdownPath), data.EngineConfig.ID)))
}

// DefaultModelRoutingBatchNotice is the aggregated informational notice for
// workflows that received the implicit model-routing default in batch mode.
func DefaultModelRoutingBatchNotice(count int) string {
	return fmt.Sprintf("%d workflow(s) set no model or routing configuration, so they use model routing with goal %s and mode %s on GitHub Copilot inference. "+
		"Set model-routing: false to opt out, or choose a model. A nonempty vars.GH_AW_MODEL_AGENT_<ENGINE> or vars.GH_AW_DEFAULT_MODEL_<ENGINE> bypasses routing at run time. "+
		"See https://github.github.com/gh-aw/reference/model-routing/", count, defaultModelRoutingGoal, defaultModelRoutingMode)
}

func defaultModelRoutingNotice(workflowFile, engineID string) string {
	message := fmt.Sprintf("%s: no model or routing configuration is set, so the %s engine uses model routing with goal %s and mode %s on GitHub Copilot inference. Set model-routing: false to opt out, or choose a model.",
		workflowFile, engineID, defaultModelRoutingGoal, defaultModelRoutingMode)
	if agentVar, defaultVar, ok := modelRoutingRuntimeVariables(engineID); ok {
		message += fmt.Sprintf(" A nonempty vars.%s or vars.%s bypasses routing at run time.", agentVar, defaultVar)
	}
	return message + " See https://github.github.com/gh-aw/reference/model-routing/"
}

// defaultModelRoutingIneligibility returns why the implicit default cannot be
// applied safely, or "" when the workflow is a candidate.
func defaultModelRoutingIneligibility(data *WorkflowData) string {
	if config := data.EngineConfig; config != nil && config.ModelRouting == nil && !config.ModelRoutingDisabled && data.Model != "" {
		return "a model is configured"
	}
	if len(data.ModelMappings[""]) > 0 {
		return "a default model alias is configured"
	}
	if !apiProxySupportsRoutingFallback(data) {
		return fmt.Sprintf("AWF version does not support router fallback (requires %s or newer)", constants.AWFModelRoutingFallbackMinVersion)
	}
	return modelRoutingRuntimeIneligibility(data)
}

// modelRoutingRuntimeIneligibility returns why routing decided at run time cannot
// be applied safely regardless of the configured model, or "" when it can.
func modelRoutingRuntimeIneligibility(data *WorkflowData) string {
	config := data.EngineConfig
	switch {
	case config == nil:
		return "no engine configuration"
	case config.ModelRouting != nil:
		return "model routing is already configured"
	case config.ModelRoutingDisabled:
		return "engine.model-routing is false"
	case config.ModelCatalogDisabled:
		return "engine.model-catalog is false"
	}
	engineID := strings.ToLower(config.ID)
	if engineID != string(constants.CopilotEngine) && engineID != string(constants.ClaudeEngine) &&
		engineID != string(constants.CodexEngine) && engineID != string(constants.PiEngine) {
		return "unsupported engine"
	}
	if config.IsInlineDefinition || config.InlineProviderID != "" || config.InlineProviderAuth != nil || config.InlineProviderRequest != nil {
		return "inline engine definition"
	}
	if !isFirewallEnabled(data) {
		return "AWF firewall is disabled"
	}
	if modelRoutingProvider(engineID, data) != LLMProviderGitHub || modelRoutingEngineCredentialProvider(engineID, data) != LLMProviderGitHub {
		return "inference provider is not GitHub Copilot"
	}
	if len(config.FallbackModels) > 0 {
		return "fallback models are configured"
	}
	if config.Command != "" || config.HarnessScript != "" || config.Driver != "" || config.InlineDriver != nil {
		return "custom execution path"
	}
	if config.Agent != "" || data.AgentFile != "" || len(data.SubAgentModels) > 0 {
		return "custom agent or sub-agent models"
	}
	if config.Config != "" || config.APITarget != "" || config.Auth != nil || config.Durable != nil || config.durableError != nil {
		return "custom engine configuration"
	}
	if argsMayChooseModel(config.Args) {
		return "engine arguments may choose a model"
	}
	if envMayChooseModel(config.Env) {
		return "engine.env may choose a model or inference target"
	}
	if reason := defaultModelRoutingExecutionIneligibility(data); reason != "" {
		return reason
	}
	return ""
}

func defaultModelRoutingExecutionIneligibility(data *WorkflowData) string {
	if data.TokenBrokerCopilotRequest || data.TokenBrokerCopilotTask || enclavesEnabled(data) {
		return "custom inference credentials or enclaves"
	}
	if conflict := modelRoutingRuntimeCompatibility(data); conflict != nil {
		return conflict.Reason
	}
	if isLegacySecurityRuntime(data) {
		return "legacy-security sandbox runtime"
	}
	agentConfig := getAgentConfig(data)
	if agentConfig != nil && envMayChooseModel(agentConfig.Env) {
		return "sandbox.agent.env may choose a model or inference target"
	}
	if agentConfig != nil && (agentConfig.Command != "" || len(agentConfig.Images) > 0 || len(agentConfig.Targets) > 0) {
		return "custom AWF command, images, or API targets"
	}
	if manualApprovalEnvironmentDiffers(data) {
		return "manual approval runs in a different environment than the agent"
	}
	if len(customAWFArgs(data)) > 0 {
		return "custom AWF arguments"
	}
	return ""
}

// envMayChooseModel conservatively detects environment variables that may
// select a model, reasoning effort, or inference target.
func envMayChooseModel(env map[string]string) bool {
	for key := range env {
		upperKey := strings.ToUpper(key)
		if isModelRoutingOverrideEnvKey(key) || strings.Contains(upperKey, "BASE_URL") ||
			strings.Contains(upperKey, "EFFORT") || strings.Contains(upperKey, "THINKING") || strings.HasPrefix(upperKey, "COPILOT_PROVIDER_") {
			return true
		}
	}
	return false
}

// manualApprovalEnvironmentDiffers reports whether on.manual-approval gates the
// activation job with an environment other than the agent job's environment.
// Activation would then resolve model variables in a different environment from
// the agent, so the implicit default is skipped conservatively.
func manualApprovalEnvironmentDiffers(data *WorkflowData) bool {
	if data.ManualApproval == "" {
		return false
	}
	return jobEnvironmentName(data.Environment) != data.ManualApproval
}

// jobEnvironmentName returns the environment name from a job `environment:`
// YAML section in either string or object form, or "" when none is set.
func jobEnvironmentName(section string) string {
	if strings.TrimSpace(section) == "" {
		return ""
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(section), &parsed); err != nil {
		return ""
	}
	switch environment := parsed["environment"].(type) {
	case string:
		return environment
	case map[string]any:
		if name, ok := environment["name"].(string); ok {
			return name
		}
	}
	return ""
}

// argsMayChooseModel conservatively detects engine arguments that may select a
// model, reasoning effort, or provider. Arguments containing an Actions
// expression are resolved only at run time, so they are treated as uncertain.
func argsMayChooseModel(args []string) bool {
	if codexArgsSelectModel(args) {
		return true
	}
	for _, arg := range args {
		if strings.Contains(arg, "${{") {
			return true
		}
		lower := strings.ToLower(arg)
		for _, marker := range []string{"model", "effort", "reasoning", "thinking", "provider"} {
			if strings.Contains(lower, marker) {
				return true
			}
		}
	}
	return false
}

// modelRoutingValidationFailure runs the explicit-routing validators on a
// tentatively routed workflow; any failure or routed warning makes it
// ineligible. formatErr formats the first validation error, defaulting to
// error.Error when nil.
func modelRoutingValidationFailure(c *Compiler, data *WorkflowData, formatErr func(error) string) string {
	engineID := data.EngineConfig.ID
	validators := []func() error{
		func() error { return validateModelRoutingWithCache(data, engineID, c.actionCache) },
		func() error { return validateSandboxAgentImagesWithCache(data, c.actionCache) },
		func() error { return c.validatePiEngineConfig(data) },
		func() error { return validateEngineFallbackModelsWithCache(data, c.actionCache) },
	}
	for _, validate := range validators {
		if err := validate(); err != nil {
			if formatErr != nil {
				return formatErr(err)
			}
			return err.Error()
		}
	}
	if warnings := modelRoutingCompileWarningsWithCache(data, c.actionCache); len(warnings) > 0 {
		return strings.Join(warnings, "; ")
	}
	return ""
}
