package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var compilerYamlStepLifecycleLog = logger.New("workflow:compiler_yaml:steps")

func writeFormattedYAML(yaml *strings.Builder, format string, args ...any) {
	formatted := fmt.Sprintf(format, args...)
	yaml.WriteString(formatted)
}

func (s *buildSettings) executingWorkflowContext(triggers string) string {
	if s.split || !s.ghesArtifactCompat {
		return "job"
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(triggers), &parsed); err != nil {
		return "job"
	}
	on, ok := parsed["on"]
	if !ok {
		return "job"
	}
	switch value := on.(type) {
	case string:
		if value == "" {
			return "job"
		}
	case []any:
		if len(value) == 0 {
			return "job"
		}
		for _, trigger := range value {
			name, ok := trigger.(string)
			if !ok || name == "" {
				return "job"
			}
		}
	case map[string]any:
		if len(value) == 0 {
			return "job"
		}
	default:
		return "job"
	}
	// A callable workflow must never record its caller as the executing workflow.
	if containsTrigger(on, "workflow_call") {
		return "job"
	}
	return "github"
}

func renderStepSection(name string, steps stepList) (string, error) {
	if len(steps) == 0 {
		return "", nil
	}
	out, err := yaml.Marshal(map[string]any{name: steps})
	if err != nil {
		return "", fmt.Errorf("writing %s: %w", name, err)
	}
	return unquoteUsesWithComments(string(out)), nil
}

func (result *agentResult) addAgentSection(data *WorkflowData, name string, steps stepList) {
	if data.SandboxedInstallSection == name {
		result.add(sandboxedRunAWFInstallStep(data))
	}
	if name == "pre-steps" {
		result.steps.Append(setupSection(steps))
	} else {
		result.steps.Append(jobsteps.AuthoredSection(steps))
	}
	if name == "pre-steps" && data.Triggers.PullRequestMaxStack > 1 {
		result.add(stackGateStep(data.Triggers.PullRequestMaxStack))
	}
}

// Agent and detector setup share the agent's quoting until a Windows rewrite.
func setupSection(steps stepList) jobsteps.List {
	var section jobsteps.List
	for i, step := range steps {
		last := i == len(steps)-1
		section.Append(jobsteps.SourceStep(step, last, func(_ actions.Step, fields map[string]any) (string, error) {
			return renderAuthoredStep(fields)
		}))
	}
	return section.AsFragment()
}

// writeStepsSection writes a steps section (pre-steps, pre-agent-steps, or post-steps) to the YAML builder,
// stripping the header line and normalising indentation to match the agent job step format:
// top-level items get 6-space indent (      - name:) and nested properties get 8-space indent (        run:).
func writeStepsSection(yaml *strings.Builder, stepsYAML string) {
	if stepsYAML == "" {
		return
	}
	// Inject zizmor ignore annotations before uses: lines from unverified creators.
	// YAML comments are stripped during parse/marshal, so they must be re-injected here
	// before the indentation-normalization pass below rewrites each line.
	stepsYAML = injectZizmorUnverifiedCreatorAnnotations(stepsYAML)
	lines := strings.Split(strings.ReplaceAll(stepsYAML, "\r\n", "\n"), "\n") //nolint:splitlinesonnewline // Normalize CRLF before indentation rewriting.
	var blockScalarState yamlBlockScalarState
	for _, line := range lines[1:] { // skip the "pre-steps:" / "pre-agent-steps:" / "post-steps:" header line
		// Update block-scalar state using the original source line (before the
		// 2-space strip below) so that indent-based entry/exit detection is correct.
		isBS := blockScalarState.update(line)
		if strings.TrimSpace(line) == "" {
			yaml.WriteString("\n")
			continue
		}
		// Normalise indentation: nested properties (2+ leading spaces) get an
		// 8-space indent; top-level step items get a 6-space indent.
		var prefix, content string
		if strings.HasPrefix(line, "  ") {
			prefix = "        "
			content = line[2:]
		} else {
			prefix = "      "
			content = line
		}
		appendYAMLLine(yaml, prefix, content, isBS)
	}
}

type awInfoSettings struct {
	build                compilerBuild
	pin, workflowContext string
	cache                *actioncache.ActionCache
	strict, dryRun       bool
}

func (ctx *activationJobBuildContext) awInfoStep(data *WorkflowData, in awInfoSettings) actions.ActionStep { //nolint:largefunc // Run-info environment order is part of the lock file.
	engine := ctx.engine
	engineID := engine.GetID()
	if data.Engine != nil && data.Engine.ID != "" {
		engineID = data.Engine.ID
	}

	// Model - explicit config or runtime env var via vars context
	modelConfigured := data.Model != ""
	policy := builtinEnginePolicies[engineID]

	// Agent version - use the actual installation version (includes defaults)
	agentVersion := engineInstallVersion(engine.GetID(), data.Engine, ctx.inputs.engineRegistry)

	// Version: prefer explicit engine config version, fall back to the installation version
	// so the run details always show the version being used rather than "(none)".
	version := agentVersion
	if data.Engine != nil && data.Engine.Version != "" {
		version = data.Engine.Version
	}

	// Staged value from safe-outputs configuration
	stagedValue := "false"
	if data.SafeOutputs != nil && data.SafeOutputs.Staged != nil {
		stagedValue = data.SafeOutputs.Staged.String()
	}

	// Network configuration
	allowedDomains := data.Network.Allowed
	firewallEnabled := false
	firewallVersion := ""
	if firewallConfig := effectiveFirewallConfig(data.Sandbox, data.Network); firewallConfig != nil {
		firewallEnabled = firewallConfig.Enabled
		firewallVersion = firewallConfig.Version
		if firewallEnabled && firewallVersion == "" {
			firewallVersion = string(constants.DefaultFirewallVersion)
		}
	}

	// Allowed domains as JSON array string
	domainsJSON := "[]"
	if len(allowedDomains) > 0 {
		b, _ := json.Marshal(allowedDomains) //nolint:jsonmarshalignoredeerror // marshaling a string slice cannot fail
		domainsJSON = string(b)
	}

	// MCP Gateway version
	mcpGatewayVersion := ""
	if data.Sandbox.MCP != nil || data.Enclaves.DynamicPolicyEnabled() {
		mcpGatewayVersion = effectiveMCPGatewayVersion(data.Sandbox.MCP, data.Enclaves.DynamicPolicyEnabled())
	}

	// Firewall type
	firewallType := ""
	if workflowFirewallEnabled(data) {
		firewallType = "squid"
	}

	// Sandbox agent runtime (e.g., "cloud-hypervisor"), stored in aw_info.json
	// for observability and used by the logs/audit --runtime filter.
	agentRuntime := ""
	if data.Sandbox.Agent != nil {
		agentRuntime = string(data.Sandbox.Agent.Runtime)
	}

	compilerYamlStepLifecycleLog.Printf("Generating aw_info step: engine=%s, modelConfigured=%t, version=%s, firewallEnabled=%t, staged=%s, agentRuntime=%s", engineID, modelConfigured, version, firewallEnabled, stagedValue, agentRuntime)

	step := runnerTempScriptStep(in.pin, workflowyaml.GitHubScriptSetupBody(false)+`const { main } = require('${{ runner.temp }}/gh-aw/actions/generate_aw_info.cjs');
await main(core, context);
`)
	step.Name, step.ID = "Generate agentic run info", "generate_aw_info"
	step.SetEnv("GH_AW_INFO_ENGINE_ID", actions.Literal(engineID))
	step.SetEnv("GH_AW_INFO_ENGINE_NAME", actions.Literal(engine.GetDisplayName()))
	if provider := resolveBYOKGenAIProviderName(data); provider != "" {
		step.SetEnv("GH_AW_INFO_GENAI_PROVIDER", actions.Literal(provider))
	}
	if endpoint := resolveBYOKGenAIEndpoint(data); endpoint != "" {
		step.SetEnv("GH_AW_INFO_GENAI_ENDPOINT", actions.Literal(endpoint))
	}
	if isModelRoutingEnabled(workflowEngineSettings(data)) && data.Engine.ModelRouting.SizeAlias != "" {
		// Routing clears data.Model, but the no-routing baseline still needs the authored alias.
		step.SetEnv("GH_AW_INFO_MODEL", actions.Literal(data.Engine.ModelRouting.SizeAlias))
	} else if modelConfigured {
		// data.Model may reference an experiment variant as needs.activation.outputs.<name>
		// (rewritten from engine.model: ${{ experiments.<name> }} for jobs downstream of
		// activation), or the activation job's resolved model expression. This step runs
		// inside the activation job itself, so it must read the step outputs directly
		// rather than via the needs context.
		step.SetEnv("GH_AW_INFO_MODEL", actions.Literal(activationModelExpression(data)))
		if isModelRoutingEnabled(workflowEngineSettings(data)) && (data.Model == "auto" || data.Model == "agent" || conditions.ContainsExpression(data.Model)) {
			step.SetEnv("GH_AW_INFO_MODEL_AUTHORED", actions.Literal("true"))
		}
		// When the model expression resolves empty, the harness uses GH_AW_MODEL_FALLBACK.
		// Publish the same fallback so activation checks the model the harness will use.
		if policy.agentVar != "" && conditions.ContainsExpression(data.Model) && !isModelRoutingUnconditional(workflowEngineSettings(data)) {
			step.SetEnv("GH_AW_INFO_MODEL_FALLBACK", actions.Literal(policy.modelFallbackExpression(policy.agentVar)))
		}
	} else {
		// Use the engine's default model as fallback when neither explicit model nor
		// model variable is configured, so the run details show "agent" rather than "(none)".
		defaultModel := getDefaultAgentModel(engineID)
		if override := getDefaultModelOverrideVar(engineID); override != "" {
			step.SetEnv("GH_AW_INFO_MODEL", actions.Literal(compilerenv.BuildModelOverrideExpression(policy.agentVar, override, defaultModel)))
		} else {
			step.SetEnv("GH_AW_INFO_MODEL", actions.Context(fmt.Sprintf("vars.%s || '%s'", constants.EnvVarModelAgentCustom, defaultModel)))
		}
	}
	step.SetEnv("GH_AW_INFO_VERSION", actions.Literal(version))
	step.SetEnv("GH_AW_INFO_AGENT_VERSION", actions.Literal(agentVersion))
	if in.build.release {
		step.SetEnv("GH_AW_INFO_CLI_VERSION", actions.Literal(in.build.version))
	}
	step.SetEnv("GH_AW_INFO_WORKFLOW_NAME", actions.Literal(data.DisplayName))
	step.SetEnv("GH_AW_INFO_WORKFLOW_ID", actions.Context(in.workflowContext+".workflow_ref"))
	step.SetEnv("GH_AW_INFO_WORKFLOW_SHA", actions.Context(in.workflowContext+".workflow_sha"))
	step.SetEnv("GH_AW_INFO_EXPERIMENTAL", actions.Literal(strconv.FormatBool(engine.IsExperimental())))
	step.SetEnv("GH_AW_INFO_SUPPORTS_TOOLS_ALLOWLIST", actions.Literal(strconv.FormatBool(engine.GetCapabilities().ToolsAllowlist)))
	step.SetEnv("GH_AW_INFO_STAGED", actions.Literal(stagedValue))
	if in.dryRun {
		step.SetEnv("GH_AW_INFO_DRY_RUN", actions.Literal("true"))
	}
	step.SetEnv("GH_AW_INFO_ALLOWED_DOMAINS", actions.Literal(domainsJSON))
	step.SetEnv("GH_AW_INFO_FIREWALL_ENABLED", actions.Literal(strconv.FormatBool(firewallEnabled)))
	step.SetEnv("GH_AW_INFO_AWF_VERSION", actions.Literal(firewallVersion))
	step.SetEnv("GH_AW_INFO_AWMG_VERSION", actions.Literal(mcpGatewayVersion))
	step.SetEnv("GH_AW_INFO_FIREWALL_TYPE", actions.Literal(firewallType))
	step.SetEnv("GH_AW_INFO_AGENT_RUNTIME", actions.Literal(agentRuntime))
	if harness := copilotEngineHarness(engineID, data); harness != "" {
		step.SetEnv("GH_AW_INFO_ENGINE_HARNESS", actions.Literal(harness))
	}
	if modelConfigJSON, budget := buildAwInfoModelConfigWithCache(data, in.cache); modelConfigJSON != "" {
		modelConfigValue := modelConfigJSON
		if isModelRoutingDynamic(workflowEngineSettings(data)) {
			// The activation job records the routing mode its decision step chose.
			modelConfigValue = dynamicRoutingAwInfoModelConfig(data, in.cache)
		} else if isModelRoutingRuntimeGuarded(workflowEngineSettings(data)) {
			// The activation job records routing only when it applies to this run.
			plainModelConfigJSON, _ := buildAwInfoModelConfigWithCache(withoutModelRouting(data), in.cache)
			modelConfigValue = fmt.Sprintf("${{ %s && '%s' || '%s' }}", modelRoutingActiveInActivation,
				strings.ReplaceAll(modelConfigJSON, "'", "''"), strings.ReplaceAll(plainModelConfigJSON, "'", "''"))
		}
		step.SetEnv("GH_AW_INFO_MODEL_CONFIG", actions.Literal(modelConfigValue))
		if budget != "" {
			step.SetEnv("GH_AW_INFO_MAX_AI_CREDITS", actions.Literal(budget))
		}
	}
	// Only emit the cache-memory flag when at least one cache is configured.
	if data.EffectiveTools().Memory.Cache != nil && len(data.EffectiveTools().Memory.Cache.Caches) > 0 {
		step.SetEnv("GH_AW_INFO_CACHE_MEMORY", actions.Literal("true"))
	}
	if data.Source != "" {
		step.SetEnv("GH_AW_INFO_FRONTMATTER_SOURCE", actions.Literal(data.Source))
		// Body-modified defaults to false at compile time; update flows may override this
		// signal when source/body drift is detected before execution.
		step.SetEnv("GH_AW_INFO_BODY_MODIFIED", actions.Literal("false"))
	}
	if data.Emoji != "" {
		step.SetEnv("GH_AW_INFO_FRONTMATTER_EMOJI", actions.Literal(data.Emoji))
	}
	// Always include strict mode flag for lockdown validation.
	// validateLockdownRequirements uses this to enforce strict: true for public repositories.
	step.SetEnv("GH_AW_COMPILED_STRICT", actions.Literal(strconv.FormatBool(in.strict)))
	// When a workflow_call trigger is present, pass the target_repo resolved by the
	// resolve-host-repo step so it can be stored in aw_info.json for observability.
	if hasWorkflowCallTrigger(data.Triggers.YAML) && !data.Prompt.InlinedImports {
		step.SetEnv("GH_AW_INFO_WORKFLOW_INPUTS", actions.Context("toJSON(inputs)"))
		step.SetEnv("GH_AW_INFO_TARGET_REPO", actions.Context("steps.resolve-host-repo.outputs.target_repo"))
	}
	// Include lockdown validation env vars when lockdown is explicitly enabled.
	// validateLockdownRequirements is called from generate_aw_info.cjs and uses these vars.
	if github := data.EffectiveTools().GitHub; github != nil && github.LockdownSet && github.Lockdown {
		step.SetEnv("GITHUB_MCP_LOCKDOWN_EXPLICIT", actions.Literal("true"))
		step.SetEnv("GH_AW_GITHUB_TOKEN", actions.Secret("GH_AW_GITHUB_TOKEN"))
		step.SetEnv("GH_AW_GITHUB_MCP_SERVER_TOKEN", actions.Secret("GH_AW_GITHUB_MCP_SERVER_TOKEN"))
		if github.GitHubToken != "" {
			step.SetEnv("CUSTOM_GITHUB_TOKEN", actions.Literal(github.GitHubToken))
		}
	}
	// Pass explicit frontmatter model overlays to activation and AWF.
	if len(data.ModelPolicy.Costs) > 0 {
		if modelCostsJSON, err := json.Marshal(data.ModelPolicy.Costs); err == nil {
			step.SetEnv("GH_AW_INFO_MODEL_COSTS", actions.Literal(modelCostsJSON))
		}
	}
	runtimeFeatures := runtimeVisibleFeatures(data.WorkflowPolicy.Features)
	if systemPromptMode(data.WorkflowPolicy.Features) != "" {
		runtimeFeatures = maps.Clone(runtimeFeatures)
		delete(runtimeFeatures, systemPromptFeature)
	}
	if len(runtimeFeatures) > 0 {
		if featuresJSON, err := json.Marshal(runtimeFeatures); err == nil {
			step.SetEnv("GH_AW_INFO_FEATURES", actions.Literal(featuresJSON))
		}
	}
	if specs := data.Skills.Specs(); len(specs) > 0 {
		if skillsJSON, err := json.Marshal(specs); err == nil {
			step.SetEnv("GH_AW_INFO_SKILLS", actions.Literal(skillsJSON))
		} else {
			compilerYamlStepLifecycleLog.Printf("Failed to marshal skills for GH_AW_INFO_SKILLS, engine will not receive skill list: %v", err)
		}
	}
	if len(data.SubAgentModels) > 0 {
		if models := subagentModelDeclarations(workflowEngineSettings(data), data.SubAgentModels, engineID, true, in.cache); models != "" {
			step.SetEnv("GH_AW_INFO_SUB_AGENT_MODELS", actions.Literal(models))
		}
	}
	return step
}

func subagentModelDeclarations(run *EngineRun, models []parser.SubAgentModel, engineID string, inActivation bool, cache *actioncache.ActionCache) string {
	routing := builtinEnginePolicies[engineID].routing
	if len(models) == 0 || routing.defaultProvider == "" {
		return ""
	}
	declarations := make([]map[string]any, 0, len(models))
	provider := copilotRoutingNamespace
	if routing.modelConfig {
		provider = piSubagentProvider(piConfiguredProvider(run))
		if provider == "copilot" {
			provider = copilotRoutingNamespace
		}
	} else if native := routing.nativeProvider(); native != "" {
		if resolved := resolveEngineLLMProviderFromModel(run, native); resolved != LLMProviderGitHub {
			provider = string(resolved)
		}
	}
	routedRoles := bindInlineRouting(run, "", cache).Roles
	experiments := run.Experiments()
	aliases := run.ModelPolicy().Aliases
	variants := experiments.Variants()
	for _, agent := range models {
		model := RewriteExperimentsReferenceForDownstreamJobs(agent.Model, variants)
		if inActivation {
			model = RewriteActivationOutputsToLocalStepOutputs(model, variants)
		}
		name := agent.Name
		if role, ok := routedRoles[agent.Name]; ok && role != "" {
			name = role
		}
		var patterns []string
		if isReservedRouterModelName(agent.Model) {
			patterns = []string{}
		} else if routing.nativeProvider() != "" {
			patterns = expandSubagentModelPatternsWith(agent.Model, aliases, experiments, provider, func(model string) string {
				return stripSubagentProviderPrefix(model, provider)
			})
			patterns = providerScopedSubagentPatterns(agent.Model, patterns, provider)
		} else {
			patterns = expandSubagentModelPatternsWith(agent.Model, aliases, experiments, provider, func(model string) string { return model })
		}
		declarations = append(declarations, map[string]any{
			"name": name, "model": model,
			"patterns": patterns,
		})
	}
	encoded, err := json.Marshal(declarations)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode sub-agent model declarations: %v", err))
	}
	return string(encoded)
}

// stripSubagentProviderPrefix removes a `<provider>/` prefix that names the engine's provider,
// as the runtime does before alias lookup, so `anthropic/fast` expands the `fast` alias.
// Another provider's prefix is kept; its patterns are then dropped by provider scoping.
func stripSubagentProviderPrefix(model, provider string) string {
	prefix, rest, ok := strings.Cut(strings.TrimSpace(model), "/")
	if !ok || prefix == "" || rest == "" || strings.Contains(rest, "/") || normalizeLLMProvider(prefix) != normalizeLLMProvider(provider) {
		return model
	}
	return rest
}

// providerScopedSubagentPatterns keeps only the patterns of the engine's provider. Claude's
// `inherit` is an inheritance instruction, not a model, so it declares no patterns.
func providerScopedSubagentPatterns(model string, patterns []string, provider string) []string {
	scoped := []string{}
	if strings.EqualFold(strings.TrimSpace(model), "inherit") {
		return scoped
	}
	for _, pattern := range patterns {
		if prefix, _, ok := strings.Cut(pattern, "/"); ok && prefix == provider {
			scoped = append(scoped, pattern)
		}
	}
	return scoped
}

func outputCopySteps(workQueue, afterCollection bool) []actions.Step {
	const safeOutputs = actions.Context("steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS")
	// /tmp/gh-aw is agent-writable: copy without following planted symlinks.
	condition := "always()"
	copyCommand := fmt.Sprintf("bash %q file \"$GH_AW_SAFE_OUTPUTS\" /tmp/gh-aw/%s", safeCopyScriptPath, constants.SafeOutputsFilename)
	if afterCollection {
		condition += " && steps.collect_output.outcome == 'success'"
	} else {
		copyCommand += " || true"
	}
	copyCommand += "\n"
	copyOutputs := actions.RunStep{
		StepOptions: actions.StepOptions{Name: "Copy Safe Outputs", If: actions.Context(condition)},
		Run:         copyCommand,
	}
	if afterCollection {
		copyOutputs.ID = "copy_safe_outputs"
	}
	copyOutputs.SetEnv("GH_AW_SAFE_OUTPUTS", safeOutputs)
	steps := []actions.Step{copyOutputs}
	if workQueue {
		intent := actions.RunStep{
			StepOptions: actions.StepOptions{Name: "Copy work queue claim finish intent", If: actions.Context("always()")},
			Run: fmt.Sprintf(`finish_intent_dir="$(dirname "$GH_AW_SAFE_OUTPUTS")/work-queue"
if [ -f "$finish_intent_dir/work-queue.finish.jsonl" ] && bash %q file "$finish_intent_dir/work-queue.finish.jsonl" %s; then
  echo 'Work queue: copied finish intent into agent artifact'
else
  echo 'Work queue: no finish intent to copy (tool not called or file unavailable)'
fi
`, safeCopyScriptPath, constants.WorkQueueFinishIntentPath),
		}
		intent.SetEnv("GH_AW_SAFE_OUTPUTS", safeOutputs)
		steps = append(steps, intent)
	}

	return steps
}

func (c *compilation) generateOutputCollectionStep(data *WorkflowData, protectedSessionCapture bool) (actions.ActionStep, error) {
	step := actions.ActionStep{Uses: c.getCachedActionPin("actions/github-script")}
	step.Name, step.ID = "Ingest agent output", "collect_output"
	condition := "always()"
	if protectedSessionCapture {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	step.If = actions.Context(condition)
	step.SetEnv("GH_AW_SAFE_OUTPUTS", actions.Literal("${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}"))
	if protectedSessionCapture {
		step.SetEnv("GH_AW_PROTECTED_SESSION_CAPTURE", actions.Literal("1"))
	}

	domainsStr, err := c.computeActivationSanitizationDomains(data)
	if err != nil {
		return actions.ActionStep{}, err
	}
	if domainsStr != "" {
		step.SetEnv("GH_AW_ALLOWED_DOMAINS", actions.Literal(domainsStr))
	}
	if data.SafeOutputs != nil && data.SafeOutputs.URLs != "" {
		step.SetEnv("GH_AW_SAFE_OUTPUTS_URLS", actions.Literal(data.SafeOutputs.URLs))
	}

	// Add allowed GitHub references configuration for reference escaping
	if data.SafeOutputs != nil && data.SafeOutputs.AllowGitHubReferences != nil {
		refsStr := strings.Join(data.SafeOutputs.AllowGitHubReferences, ",")
		step.SetEnv("GH_AW_ALLOWED_GITHUB_REFS", actions.Literal(refsStr))
	}

	// Add GitHub server URL and API URL for dynamic domain extraction
	// This allows the sanitization code to permit GitHub domains that vary by deployment
	step.SetEnv("GITHUB_SERVER_URL", actions.Literal("${{ github.server_url }}"))
	step.SetEnv("GITHUB_API_URL", actions.Literal("${{ github.api_url }}"))

	// Add command names for command trigger prevention in safe outputs
	cmds := data.Triggers.Commands
	if cmds.Slash.Enabled() {
		if commandsJSON, err := json.Marshal(cmds.Slash.Names); err == nil {
			step.SetEnv("GH_AW_COMMANDS", actions.Literal(string(commandsJSON)))
		}
		if cmds.Slash.Placeholder != "" {
			step.SetEnv("GH_AW_COMMAND_PLACEHOLDER", actions.Literal(cmds.Slash.Placeholder))
		}
	}
	if cmds.Label.Enabled() {
		if labelCommandsJSON, err := json.Marshal(cmds.Label.Names); err == nil {
			step.SetEnv("GH_AW_LABEL_COMMANDS", actions.Literal(string(labelCommandsJSON)))
		}
	}

	script := workflowyaml.GitHubScriptSetupBody(false) + "const { main } = require('" + SetupActionDestination + "/collect_ndjson_output.cjs');\n"
	allStagingTypes := append([]string{}, safeOutputsArtifactStagingTypes(data.SafeOutputs)...)
	allStagingTypes = append(allStagingTypes, pullRequestArtifactImageStagingTypes(data.SafeOutputs)...)
	slices.Sort(allStagingTypes)
	allStagingTypes = slices.Compact(allStagingTypes)
	if types := allStagingTypes; len(types) > 0 {
		encoded, err := json.Marshal(types)
		if err != nil {
			return actions.ActionStep{}, err
		}
		script += "const requested = await main(" + string(encoded) + ");\nif (typeof requested !== 'boolean') throw new Error('Update the pinned gh-aw setup action to support artifact staging requests.');\ncore.setOutput('staging_requested', requested);\n"
	} else {
		script += "await main();\n"
	}
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step, nil
}
