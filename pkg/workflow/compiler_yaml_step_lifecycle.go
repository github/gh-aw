package workflow

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var compilerYamlStepLifecycleLog = logger.New("workflow:compiler_yaml:steps")

func writeFormattedYAML(yaml *strings.Builder, format string, args ...any) {
	formatted := fmt.Sprintf(format, args...)
	yaml.WriteString(formatted)
}

func (c *Compiler) generatePreSteps(yaml *strings.Builder, data *WorkflowData) {
	writeStepsSection(yaml, data.PreSteps)
	writeStepsSection(yaml, data.GeneratedPreSteps)
}

func (c *Compiler) generatePostSteps(yaml *strings.Builder, data *WorkflowData) {
	writeStepsSection(yaml, data.PostSteps)
}

func (c *Compiler) generatePreAgentSteps(yaml *strings.Builder, data *WorkflowData) {
	writeStepsSection(yaml, data.PreAgentSteps)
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

func (c *Compiler) generateCreateAwInfo(yaml *strings.Builder, data *WorkflowData, engine CodingAgentEngine) { //nolint:largefunc // Existing run-info environment assembly keeps related fields together.
	// Engine ID (prefer EngineConfig.ID, fallback to AI field for backwards compatibility)
	engineID := engine.GetID()
	if data.EngineConfig != nil && data.EngineConfig.ID != "" {
		engineID = data.EngineConfig.ID
	} else if data.AI != "" {
		engineID = data.AI
	}

	// Model - explicit config or runtime env var via vars context
	modelConfigured := data.Model != ""
	var modelEnvVar string
	if !modelConfigured {
		switch engineID {
		case "copilot":
			modelEnvVar = constants.EnvVarModelAgentCopilot
		case "claude":
			modelEnvVar = constants.EnvVarModelAgentClaude
		case "codex":
			modelEnvVar = constants.EnvVarModelAgentCodex
		case "custom":
			modelEnvVar = constants.EnvVarModelAgentCustom
		default:
			modelEnvVar = constants.EnvVarModelAgentCustom
		}
	}

	// Agent version - use the actual installation version (includes defaults)
	agentVersion := getInstallationVersion(data, engine, c.engineRegistry)

	// Version: prefer explicit engine config version, fall back to the installation version
	// so the run details always show the version being used rather than "(none)".
	version := agentVersion
	if data.EngineConfig != nil && data.EngineConfig.Version != "" {
		version = data.EngineConfig.Version
	}

	// Staged value from safe-outputs configuration
	stagedValue := "false"
	if data.SafeOutputs != nil && data.SafeOutputs.Staged != nil {
		stagedValue = data.SafeOutputs.Staged.String()
	}

	// Network configuration
	var allowedDomains []string
	firewallEnabled := false
	firewallVersion := ""
	if data.NetworkPermissions != nil {
		allowedDomains = data.NetworkPermissions.Allowed
	}
	if firewallConfig := getFirewallConfig(data); firewallConfig != nil {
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
	if data.SandboxConfig != nil && data.SandboxConfig.MCP != nil {
		mcpGatewayVersion = effectiveMCPGatewayVersion(data)
	} else if enclaveDynamicRepositoryPolicyEnabled(data) {
		mcpGatewayVersion = effectiveMCPGatewayVersion(data)
	}

	// Firewall type
	firewallType := ""
	if isFirewallEnabled(data) {
		firewallType = "squid"
	}

	// Sandbox agent runtime (e.g., "cloud-hypervisor"), stored in aw_info.json
	// for observability and used by the logs/audit --runtime filter.
	agentRuntime := ""
	if data.SandboxConfig != nil && data.SandboxConfig.Agent != nil {
		agentRuntime = string(data.SandboxConfig.Agent.Runtime)
	}

	compilerYamlStepLifecycleLog.Printf("Generating aw_info step: engine=%s, modelConfigured=%t, version=%s, firewallEnabled=%t, staged=%s, agentRuntime=%s", engineID, modelConfigured, version, firewallEnabled, stagedValue, agentRuntime)

	yaml.WriteString("      - name: Generate agentic run info\n")
	yaml.WriteString("        id: generate_aw_info\n")
	yaml.WriteString("        env:\n")
	writeFormattedYAML(yaml, "          GH_AW_INFO_ENGINE_ID: \"%s\"\n", engineID)
	writeFormattedYAML(yaml, "          GH_AW_INFO_ENGINE_NAME: \"%s\"\n", engine.GetDisplayName())
	if provider := resolveBYOKGenAIProviderName(data); provider != "" {
		writeFormattedYAML(yaml, "          GH_AW_INFO_GENAI_PROVIDER: \"%s\"\n", provider)
	}
	if endpoint := resolveBYOKGenAIEndpoint(data); endpoint != "" {
		writeFormattedYAML(yaml, "          GH_AW_INFO_GENAI_ENDPOINT: %q\n", endpoint)
	}
	if modelConfigured {
		// data.Model may reference an experiment variant as needs.activation.outputs.<name>
		// (rewritten from engine.model: ${{ experiments.<name> }} for jobs downstream of
		// activation), or the activation job's resolved model expression. This step runs
		// inside the activation job itself, so it must read the step outputs directly
		// rather than via the needs context.
		infoModel := activationModelExpression(data)
		writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL: \"%s\"\n", infoModel)
		// When the model expression resolves empty, the harness uses GH_AW_MODEL_FALLBACK.
		// Publish the same fallback so activation checks the model the harness will use.
		if containsExpression(data.Model) && !isModelRoutingUnconditional(data) {
			if fallback := mainAgentModelFallbackExpression(engineID); fallback != "" {
				writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL_FALLBACK: %s\n", fallback)
			}
		}
	} else {
		// Use the engine's default model as fallback when neither explicit model nor
		// model variable is configured, so the run details show "agent" rather than "(none)".
		defaultModel := getDefaultAgentModel(engineID)
		defaultModelOverrideVar := getDefaultModelOverrideVar(engineID)
		if defaultModel != "" && defaultModelOverrideVar != "" {
			writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL: %s\n", compilerenv.BuildModelOverrideExpression(modelEnvVar, defaultModelOverrideVar, defaultModel))
		} else if defaultModel != "" {
			writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL: ${{ vars.%s || '%s' }}\n", modelEnvVar, defaultModel)
		} else if defaultModelOverrideVar != "" {
			writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL: %s\n", compilerenv.BuildModelOverrideExpressionEmptyFallback(modelEnvVar, defaultModelOverrideVar))
		} else {
			writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL: ${{ vars.%s || '' }}\n", modelEnvVar)
		}
	}
	writeFormattedYAML(yaml, "          GH_AW_INFO_VERSION: \"%s\"\n", version)
	writeFormattedYAML(yaml, "          GH_AW_INFO_AGENT_VERSION: \"%s\"\n", agentVersion)
	// CLI version only for released builds
	if IsReleasedVersion(c.version) {
		writeFormattedYAML(yaml, "          GH_AW_INFO_CLI_VERSION: \"%s\"\n", c.version)
	}
	writeFormattedYAML(yaml, "          GH_AW_INFO_WORKFLOW_NAME: %q\n", data.Name)
	// Unlike github.workflow_ref, job.workflow_ref identifies the executing reusable workflow.
	yaml.WriteString("          GH_AW_INFO_WORKFLOW_ID: ${{ job.workflow_ref }}\n")
	yaml.WriteString("          GH_AW_INFO_WORKFLOW_SHA: ${{ job.workflow_sha }}\n")
	writeFormattedYAML(yaml, "          GH_AW_INFO_EXPERIMENTAL: \"%t\"\n", engine.IsExperimental())
	writeFormattedYAML(yaml, "          GH_AW_INFO_SUPPORTS_TOOLS_ALLOWLIST: \"%t\"\n", engine.GetCapabilities().ToolsAllowlist)
	writeFormattedYAML(yaml, "          GH_AW_INFO_STAGED: \"%s\"\n", stagedValue)
	if c.dryRun {
		yaml.WriteString("          GH_AW_INFO_DRY_RUN: \"true\"\n")
	}
	writeFormattedYAML(yaml, "          GH_AW_INFO_ALLOWED_DOMAINS: '%s'\n", domainsJSON)
	writeFormattedYAML(yaml, "          GH_AW_INFO_FIREWALL_ENABLED: \"%t\"\n", firewallEnabled)
	writeFormattedYAML(yaml, "          GH_AW_INFO_AWF_VERSION: \"%s\"\n", firewallVersion)
	writeFormattedYAML(yaml, "          GH_AW_INFO_AWMG_VERSION: \"%s\"\n", mcpGatewayVersion)
	writeFormattedYAML(yaml, "          GH_AW_INFO_FIREWALL_TYPE: \"%s\"\n", firewallType)
	writeFormattedYAML(yaml, "          GH_AW_INFO_AGENT_RUNTIME: \"%s\"\n", agentRuntime)
	if harness := copilotEngineHarness(engineID, data); harness != "" {
		writeFormattedYAML(yaml, "          GH_AW_INFO_ENGINE_HARNESS: \"%s\"\n", harness)
	}
	if modelConfigJSON, budget := buildAwInfoModelConfig(data); modelConfigJSON != "" {
		modelConfigValue := modelConfigJSON
		if isModelRoutingDynamic(data) {
			// The activation job records the routing mode its decision step chose.
			modelConfigValue = dynamicRoutingAwInfoModelConfig(data)
		} else if isModelRoutingRuntimeGuarded(data) {
			// The activation job records routing only when it applies to this run.
			plainModelConfigJSON, _ := buildAwInfoModelConfig(withoutModelRouting(data))
			modelConfigValue = fmt.Sprintf("${{ %s && '%s' || '%s' }}", modelRoutingActiveInActivation,
				strings.ReplaceAll(modelConfigJSON, "'", "''"), strings.ReplaceAll(plainModelConfigJSON, "'", "''"))
		}
		writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL_CONFIG: '%s'\n", strings.ReplaceAll(modelConfigValue, "'", "''"))
		if budget != "" {
			if containsExpression(budget) {
				writeFormattedYAML(yaml, "          GH_AW_INFO_MAX_AI_CREDITS: %s\n", budget)
			} else {
				writeFormattedYAML(yaml, "          GH_AW_INFO_MAX_AI_CREDITS: \"%s\"\n", budget)
			}
		}
	}
	// Only emit the cache-memory flag when at least one cache is configured.
	if data.CacheMemoryConfig != nil && len(data.CacheMemoryConfig.Caches) > 0 {
		yaml.WriteString("          GH_AW_INFO_CACHE_MEMORY: \"true\"\n")
	}
	if data.Source != "" {
		writeFormattedYAML(yaml, "          GH_AW_INFO_FRONTMATTER_SOURCE: %q\n", data.Source)
		// Body-modified defaults to false at compile time; update flows may override this
		// signal when source/body drift is detected before execution.
		yaml.WriteString("          GH_AW_INFO_BODY_MODIFIED: \"false\"\n")
	}
	if data.FrontmatterEmoji != "" {
		writeFormattedYAML(yaml, "          GH_AW_INFO_FRONTMATTER_EMOJI: %q\n", data.FrontmatterEmoji)
	}
	// Always include strict mode flag for lockdown validation.
	// validateLockdownRequirements uses this to enforce strict: true for public repositories.
	// Use effectiveStrictMode to infer strictness from the source (frontmatter), not just the CLI flag.
	writeFormattedYAML(yaml, "          GH_AW_COMPILED_STRICT: \"%t\"\n", c.effectiveStrictMode(data.RawFrontmatter))
	// When a workflow_call trigger is present, pass the target_repo resolved by the
	// resolve-host-repo step so it can be stored in aw_info.json for observability.
	if hasWorkflowCallTrigger(data.On) && !data.InlinedImports {
		yaml.WriteString("          GH_AW_INFO_TARGET_REPO: ${{ steps.resolve-host-repo.outputs.target_repo }}\n")
		yaml.WriteString("          GH_AW_INFO_IS_CALL: ${{ job.workflow_ref != github.workflow_ref }}\n")
		yaml.WriteString("          GH_AW_INFO_CALL_CONTEXT: ${{ inputs.aw_context }}\n")
		names := []string{}
		if on, ok := data.RawFrontmatter["on"].(map[string]any); ok {
			if call, ok := on["workflow_call"].(map[string]any); ok {
				if inputs, ok := call["inputs"].(map[string]any); ok {
					for name := range inputs {
						names = append(names, name)
					}
				}
			}
		}
		if shouldUseWorkflowCallNetworkAllowedInput(data) {
			names = append(names, NetworkAllowedInputName)
		}
		sort.Strings(names)
		namesJSON, err := json.Marshal(names)
		if err != nil {
			compilerYamlStepLifecycleLog.Printf("Failed to marshal workflow input names: %v", err)
			namesJSON = []byte("[]")
		}
		writeFormattedYAML(yaml, "          GH_AW_INFO_CALL_INPUT_NAMES: %q\n", string(namesJSON))
	}
	// Include lockdown validation env vars when lockdown is explicitly enabled.
	// validateLockdownRequirements is called from generate_aw_info.cjs and uses these vars.
	githubTool, hasGitHub := data.Tools["github"]
	if hasGitHub && githubTool != false {
		toolConfig, ok := githubTool.(map[string]any)
		if ok && hasGitHubLockdownExplicitlySet(toolConfig) && getGitHubLockdown(toolConfig) {
			yaml.WriteString("          GITHUB_MCP_LOCKDOWN_EXPLICIT: \"true\"\n")
			yaml.WriteString("          GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}\n")
			yaml.WriteString("          GH_AW_GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN }}\n")
			if customToken := getGitHubToken(toolConfig); customToken != "" {
				writeFormattedYAML(yaml, "          CUSTOM_GITHUB_TOKEN: %s\n", customToken)
			}
		}
	}
	// Pass explicit frontmatter model overlays to activation and AWF.
	if len(data.ModelCosts) > 0 {
		if modelCostsJSON, err := json.Marshal(data.ModelCosts); err == nil {
			// Escape single quotes for YAML single-quoted scalar safety
			escapedModelCostsJSON := strings.ReplaceAll(string(modelCostsJSON), "'", "''")
			writeFormattedYAML(yaml, "          GH_AW_INFO_MODEL_COSTS: '%s'\n", escapedModelCostsJSON)
		}
	}
	if runtimeFeatures := runtimeVisibleFeatures(data.Features); len(runtimeFeatures) > 0 {
		if featuresJSON, err := json.Marshal(runtimeFeatures); err == nil {
			// Escape single quotes for YAML single-quoted scalar safety
			escapedFeaturesJSON := strings.ReplaceAll(string(featuresJSON), "'", "''")
			writeFormattedYAML(yaml, "          GH_AW_INFO_FEATURES: '%s'\n", escapedFeaturesJSON)
		}
	}
	if len(data.Skills) > 0 {
		if skillsJSON, err := json.Marshal(data.Skills); err == nil {
			escapedSkillsJSON := strings.ReplaceAll(string(skillsJSON), "'", "''")
			writeFormattedYAML(yaml, "          GH_AW_INFO_SKILLS: '%s'\n", escapedSkillsJSON)
		} else {
			compilerYamlStepLifecycleLog.Printf("Failed to marshal skills for GH_AW_INFO_SKILLS, engine will not receive skill list: %v", err)
		}
	}
	writeSubagentModelDeclarations(yaml, data, engineID)
	writeFormattedYAML(yaml, "        uses: %s\n", getCachedActionPin("actions/github-script", data))
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/generate_aw_info.cjs');\n")
	yaml.WriteString("            await main(core, context);\n")
}

func writeSubagentModelDeclarations(yaml *strings.Builder, data *WorkflowData, engineID string) {
	if len(data.SubAgentModels) == 0 || (engineID != "pi" && engineID != "copilot" && engineID != "claude" && engineID != "codex") {
		return
	}
	declarations := make([]map[string]any, 0, len(data.SubAgentModels))
	provider := "github-copilot"
	switch engineID {
	case "pi":
		provider = piSubagentProvider(piConfiguredProvider(data))
		if provider == "copilot" {
			provider = "github-copilot"
		}
	case "claude", "codex":
		provider = claudeCodexSubagentProvider(data, engineID)
	}
	for _, agent := range data.SubAgentModels {
		model := RewriteExperimentsReferenceForDownstreamJobs(agent.Model, data.Experiments)
		model = RewriteActivationOutputsToLocalStepOutputs(model, data.Experiments)
		var patterns []string
		if engineID == "claude" || engineID == "codex" {
			patterns = expandSubagentModelPatternsWith(agent.Model, data, provider, func(model string) string {
				return stripSubagentProviderPrefix(model, provider)
			})
			patterns = providerScopedSubagentPatterns(agent.Model, patterns, provider)
		} else {
			patterns = expandSubagentModelPatterns(agent.Model, data, provider)
		}
		declarations = append(declarations, map[string]any{
			"name": agent.Name, "model": model,
			"patterns": patterns,
		})
	}
	encoded, err := json.Marshal(declarations)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode sub-agent model declarations: %v", err))
	}
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_INFO_SUB_AGENT_MODELS", string(encoded)))
}

// claudeCodexSubagentProvider returns the pattern provider for Claude and Codex sub-agent
// declarations: the provider the engine is provisioned for, since their sub-agents never
// open another credential route.
func claudeCodexSubagentProvider(data *WorkflowData, engineID string) string {
	defaultProvider := LLMProviderAnthropic
	if engineID == "codex" {
		defaultProvider = LLMProviderOpenAI
	}
	// resolveEngineLLMProviderFromModel returns a normalized LLMProvider (aliases such as
	// "copilot" already map to LLMProviderGitHub), whose pattern provider is "github-copilot".
	provider := string(resolveEngineLLMProviderFromModel(data, defaultProvider))
	if provider == string(LLMProviderGitHub) {
		return "github-copilot"
	}
	return provider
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

func (c *Compiler) generateOutputCollectionStep(yaml *strings.Builder, data *WorkflowData, protectedSessionCapture bool) error { //nolint:largefunc // Existing artifact collection keeps related output paths and ordering together.
	// Copy the raw safe-output NDJSON to a /tmp/gh-aw/ path so it can be included in the
	// unified agent artifact together with all other /tmp/gh-aw/ outputs.
	yaml.WriteString("      - name: Copy Safe Outputs\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_SAFE_OUTPUTS: ${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}\n")
	yaml.WriteString("        run: |\n")
	// /tmp/gh-aw is agent-writable: copy without following planted symlinks.
	writeFormattedYAML(yaml, "          bash %q file \"$GH_AW_SAFE_OUTPUTS\" /tmp/gh-aw/%s || true\n", safeCopyScriptPath, constants.SafeOutputsFilename)
	if isWorkQueueEnabled(data) {
		yaml.WriteString("      - name: Copy work queue claim finish intent\n")
		yaml.WriteString("        if: always()\n")
		yaml.WriteString("        env:\n")
		yaml.WriteString("          GH_AW_SAFE_OUTPUTS: ${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}\n")
		yaml.WriteString("        run: |\n")
		yaml.WriteString("          finish_intent_dir=\"$(dirname \"$GH_AW_SAFE_OUTPUTS\")/work-queue\"\n")
		writeFormattedYAML(yaml, "          if [ -f \"$finish_intent_dir/work-queue.finish.jsonl\" ] && bash %q file \"$finish_intent_dir/work-queue.finish.jsonl\" %s; then\n", safeCopyScriptPath, constants.WorkQueueFinishIntentPath)
		yaml.WriteString("            echo 'Work queue: copied finish intent into agent artifact'\n")
		yaml.WriteString("          else\n")
		yaml.WriteString("            echo 'Work queue: no finish intent to copy (tool not called or file unavailable)'\n")
		yaml.WriteString("          fi\n")
	}

	yaml.WriteString("      - name: Ingest agent output\n")
	yaml.WriteString("        id: collect_output\n")
	condition := "always()"
	if protectedSessionCapture {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	yaml.WriteString("        if: " + condition + "\n")
	writeFormattedYAML(yaml, "        uses: %s\n", getCachedActionPin("actions/github-script", data))

	// Add environment variables for JSONL validation
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_SAFE_OUTPUTS: ${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}\n")
	if protectedSessionCapture {
		yaml.WriteString("          GH_AW_PROTECTED_SESSION_CAPTURE: 1\n")
	}

	// Config is written to file, not passed as env var

	// Add allowed domains configuration for sanitization
	// Use manually configured domains if available, otherwise compute from network configuration
	var domainsStr string
	if data.SafeOutputs != nil && len(data.SafeOutputs.AllowedDomains) > 0 {
		// allowed-domains: additional domains unioned with engine/network base set; supports ecosystem identifiers
		expanded, err := c.computeExpandedAllowedDomainsForSanitization(data)
		if err != nil {
			return err
		}
		domainsStr = expanded
	} else {
		// Fall back to computing from network configuration (same as firewall)
		computed, err := c.computeAllowedDomainsForSanitization(data)
		if err != nil {
			return err
		}
		domainsStr = computed
	}
	if domainsStr != "" {
		writeFormattedYAML(yaml, "          GH_AW_ALLOWED_DOMAINS: %q\n", domainsStr)
	}
	if data.SafeOutputs != nil && data.SafeOutputs.URLs != "" {
		writeFormattedYAML(yaml, "          GH_AW_SAFE_OUTPUTS_URLS: %q\n", data.SafeOutputs.URLs)
	}

	// Add allowed GitHub references configuration for reference escaping
	if data.SafeOutputs != nil && data.SafeOutputs.AllowGitHubReferences != nil {
		refsStr := strings.Join(data.SafeOutputs.AllowGitHubReferences, ",")
		writeFormattedYAML(yaml, "          GH_AW_ALLOWED_GITHUB_REFS: %q\n", refsStr)
	}

	// Add GitHub server URL and API URL for dynamic domain extraction
	// This allows the sanitization code to permit GitHub domains that vary by deployment
	yaml.WriteString("          GITHUB_SERVER_URL: ${{ github.server_url }}\n")
	yaml.WriteString("          GITHUB_API_URL: ${{ github.api_url }}\n")

	// Add command names for command trigger prevention in safe outputs
	if len(data.Command) > 0 {
		if commandsJSON, err := json.Marshal(data.Command); err == nil {
			writeFormattedYAML(yaml, "          GH_AW_COMMANDS: %q\n", string(commandsJSON))
		}
		if data.CommandPlaceholder != "" {
			writeFormattedYAML(yaml, "          GH_AW_COMMAND_PLACEHOLDER: %q\n", data.CommandPlaceholder)
		}
	}
	if len(data.LabelCommand) > 0 {
		if labelCommandsJSON, err := json.Marshal(data.LabelCommand); err == nil {
			writeFormattedYAML(yaml, "          GH_AW_LABEL_COMMANDS: %q\n", string(labelCommandsJSON))
		}
	}

	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")

	// Load script from external file using require()
	yaml.WriteString("            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/collect_ndjson_output.cjs');\n")
	yaml.WriteString("            await main();\n")

	return nil
}
