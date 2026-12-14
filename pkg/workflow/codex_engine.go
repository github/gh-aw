package workflow

import (
	"fmt"
	"maps"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var codexEngineLog = logger.New("workflow:codex_engine")

// detectionResponseSchema is the JSON Schema for Codex detection runs.
// It constrains the model output to exactly the threat detection result fields.
// The schema is written to detectionSchemaFilePath before Codex runs and passed
// via --output-schema; the structured result is written to detectionResultFilePath
// via --output-last-message for direct parsing without log scraping.
const detectionResponseSchema = `{"type":"object","properties":{"prompt_injection":{"type":"boolean"},"secret_leak":{"type":"boolean"},"malicious_patch":{"type":"boolean"},"reasons":{"type":"array","items":{"type":"string"}}},"required":["prompt_injection","secret_leak","malicious_patch","reasons"],"additionalProperties":false}`

// detectionSchemaFilePath is the path where the detection JSON schema is written
// before Codex runs. It is referenced by --output-schema.
const detectionSchemaFilePath = "/tmp/gh-aw/threat-detection/detection_schema.json"

// detectionResultFilePath is the path where Codex writes the final structured
// verdict via --output-last-message. The parser reads this file directly instead
// of scraping the log stream, eliminating false parse_error warnings from noisy
// SSE/tracing output.
const detectionResultFilePath = "/tmp/gh-aw/threat-detection/detection_result.json"

// CodexEngine represents the Codex agentic engine
type CodexEngine struct {
	BaseEngine
}

var _ CodingAgentEngine = (*CodexEngine)(nil)

func NewCodexEngine() *CodexEngine {
	return &CodexEngine{
		BaseEngine: BaseEngine{
			id:               "codex",
			displayName:      "Codex",
			description:      "Uses OpenAI Codex CLI with MCP server support",
			experimental:     false,
			ghSkillAgentName: "codex",
			capabilities: EngineCapabilities{
				ToolsAllowlist:           true,
				MCP:                      true,
				MCPBootstrapWithFirewall: true,
				WebFetchFallback:         true,
				GitHubCLIProxy:           true,
				MaxTurns:                 true,  // AWF max-turns is supported for Codex runs
				MaxContinuations:         false, // Codex does not support --max-autopilot-continues-style continuation mode
				WebSearch:                true,  // Codex has built-in web-search support
				NativeAgentFile:          false, // Codex does not support agent file natively; the compiler prepends the agent file content to prompt.txt
				BashDisable:              true,  // Codex can fully refuse shell execution via `-c features.shell_tool=false`, though it cannot enforce a per-command allowlist
				Plugins:                  true,  // Codex CLI loads Agent Plugins through a generated local marketplace and "codex plugin add"
			},
			dedicatedLLMGatewayPort: constants.CodexLLMGatewayPort,
		},
	}
}

func (e *CodexEngine) UsesWebFetchFallback(data *EngineRun) bool {
	return isFirewallEnabled(data)
}

// GetModelEnvVarName returns an empty string because the Codex CLI does not support
// selecting the model via a native environment variable. Model selection for Codex
// is done via the --model flag in the shell command.
func (e *CodexEngine) GetModelEnvVarName() string {
	return ""
}

// ResolveLLMProvider returns the effective provider for Codex inference.
// A copilot/ model prefix selects GitHub-hosted inference. An explicit
// engine.provider (or engine.model-provider) override always takes precedence.
func (e *CodexEngine) ResolveLLMProvider(workflowData *EngineRun) LLMProvider {
	return resolveEngineLLMProviderFromModel(workflowData, LLMProviderOpenAI)
}

func configureCodexDetection(run *EngineRun, _ *WorkflowData) {
	if run.EngineConfig.LLMProvider == "" &&
		(isOpenAIWIFWithAWF(run) || isAzureOIDCWithAWF(run) || NewCodexEngine().ResolveLLMProvider(run) != LLMProviderGitHub) {
		run.EngineConfig.LLMProvider = LLMProviderOpenAI
	}
}

func codexDaybreakBlueEnabled(input engineInput) bool {
	workflowData := engineSettings(input)
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.ID != "codex" {
		return false
	}
	for name, value := range workflowData.EngineConfig.Features {
		if strings.EqualFold(name, string(constants.CodexDaybreakBlueFeatureFlag)) {
			enabled, ok := value.(bool)
			return ok && enabled
		}
	}
	return false
}

func (e *CodexEngine) GetHostedWebCapabilities(workflowData *WorkflowData) HostedWebCapabilities {
	if e.ResolveLLMProvider(workflowData.engineSettings()) != LLMProviderOpenAI {
		return HostedWebCapabilities{
			UnsupportedReason: "network.hosted-web is not functional with Codex using Copilot inference; use OpenAI inference to enable standalone web search",
		}
	}
	return HostedWebCapabilities{Supported: true}
}

// codexModelID strips the provider prefix from a model identifier because the Codex
// CLI expects a bare model name (for example "gpt-5.3-codex"). Both the "copilot/"
// prefix (GitHub-hosted inference through Codex's BYOK provider) and the "openai/"
// prefix (OpenAI-hosted inference) are removed; keeping them would make Codex request
// a model name the provider does not know and fail with model_not_supported_error.
func codexModelID(model string) string {
	model = strings.TrimSpace(model)
	provider, modelID, found := strings.Cut(model, "/")
	if found && (strings.EqualFold(provider, "copilot") || strings.EqualFold(provider, "openai")) {
		return modelID
	}
	return model
}

// GetRequiredSecretNames returns the list of secrets required by the Codex engine
// and any common MCP secrets.
func (e *CodexEngine) GetRequiredSecretNames(workflowData *EngineRun) []string {
	var secrets []string
	provider := e.ResolveLLMProvider(workflowData)
	if !codexSkipsStaticSecret(provider, workflowData) {
		secrets = append(secrets, llmProviderSecretNames(provider)...)
	}
	return append(append(secrets, collectCommonMCPSecrets(workflowData)...), fallbackProviderSecretNames(workflowData)...)
}

// GetSupportedEnvVarKeys returns the engine.env variable names that the Codex engine
// supports as defined in the AWF specification.
func (e *CodexEngine) GetSupportedEnvVarKeys() []string {
	return []string{
		constants.CodexAPIKey,
		constants.OpenAIAPIKey,
	}
}

// GetSecretValidationStep returns the secret validation step for the Codex engine.
// Returns an empty step if custom command is specified.
func (e *CodexEngine) GetSecretValidationStep(workflowData *WorkflowData) GitHubActionStep {
	provider := e.ResolveLLMProvider(workflowData.engineSettings())
	return BuildEngineSecretValidationStep(workflowData, EngineSecretValidationConfig{
		SecretNames: llmProviderSecretNames(provider),
		EngineName:  "Codex",
		DocsURL:     llmProviderDocsURL(provider),
		Skip: func(workflowData *WorkflowData) bool {
			return codexSkipsStaticSecret(provider, workflowData)
		},
	})
}

func codexSkipsStaticSecret(provider LLMProvider, input engineInput) bool {
	workflowData := engineSettings(input)
	return isCodexAzureOIDC(workflowData) || isCodexOpenAIWIF(workflowData) ||
		provider == LLMProviderGitHub && hasCopilotRequestsWritePermission(workflowData)
}

// Entra token exchange is owned by the AWF sidecar, never by the Codex process.
func isCodexAzureOIDC(input engineInput) bool {
	workflowData := engineSettings(input)
	return isAzureOIDCWithAWF(workflowData) &&
		NewCodexEngine().ResolveLLMProvider(workflowData) == LLMProviderOpenAI
}

func isCodexOpenAIWIF(input engineInput) bool {
	workflowData := engineSettings(input)
	return isOpenAIWIFWithAWF(workflowData) &&
		NewCodexEngine().ResolveLLMProvider(workflowData) == LLMProviderOpenAI
}

func codexOIDCAuthMode(input engineInput) string {
	workflowData := engineSettings(input)
	if isCodexAzureOIDC(workflowData) {
		return "azure"
	}
	if isCodexOpenAIWIF(workflowData) {
		return "openai"
	}
	return ""
}

func (e *CodexEngine) GetInstallationSteps(workflowData *EngineRun) []GitHubActionStep {
	return e.getInstallationSteps(workflowData, actionPinServices{})
}

func (e *CodexEngine) getInstallationSteps(workflowData *EngineRun, pins actionPinServices) []GitHubActionStep {
	codexEngineLog.Printf("Generating installation steps for Codex engine: workflow=%s", workflowData.Name)

	// Skip installation if custom command is specified
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Command != "" {
		codexEngineLog.Printf("Skipping Codex CLI installation: custom command specified (%s)", workflowData.EngineConfig.Command)
		return buildNpmEngineInstallStepsWithAWF(nil, workflowData, false, pins)
	}

	steps := buildStandardNpmEngineInstallSteps(
		codexNpmPackageName,
		string(constants.DefaultCodexVersion),
		"Install Codex CLI",
		"codex",
		workflowData,
		true,
		pins,
	)
	if isCloudHypervisorRuntime(workflowData) {
		steps = append(steps, generateCodexMicroVMCLIInstallStep(workflowData))
	}

	// Add AWF installation step if firewall is enabled
	if isFirewallEnabled(workflowData) {
		firewallConfig := getFirewallConfig(workflowData)
		var awfVersion string
		if firewallConfig != nil {
			awfVersion = firewallConfig.Version
		}

		steps = appendCloudHypervisorSetupSteps(steps, workflowData)

		// Install AWF binary (or skip if custom command is specified)
		awfInstall := generateAWFInstallationStepForWorkflow(awfVersion, workflowData)
		if len(awfInstall) > 0 {
			steps = append(steps, awfInstall)
		}
	}

	return steps
}

func generateCodexMicroVMCLIInstallStep(workflowData *EngineRun) GitHubActionStep {
	version := string(constants.DefaultCodexVersion)
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Version != "" {
		version = workflowData.EngineConfig.Version
	}
	return GenerateMicroVMNpmCLIInstallStep(
		codexNpmPackageName,
		version,
		"Install Codex CLI in microVM path",
		"codex",
		false,
		true,
		resolveEngineCooldownDays(workflowData),
	)
}

// codexPluginMarketplaceName returns the deterministic local marketplace name Codex
// registers the index-th checked-out Agent Plugin under. It only uses characters Codex's
// plugin/marketplace name validation accepts ([A-Za-z0-9_-]+).
func codexPluginMarketplaceName(index int) string {
	return fmt.Sprintf("gh-aw-plugin-%d", index)
}

// GetPluginInstallationSteps checks out plugins before pre-agent steps.
func (e *CodexEngine) GetPluginInstallationSteps(workflowData *WorkflowData) []GitHubActionStep {
	return e.getPluginInstallationSteps(workflowData, actionPinServices{})
}

func (e *CodexEngine) getPluginInstallationSteps(workflowData *WorkflowData, pins actionPinServices) []GitHubActionStep {
	return generatePluginInstallationSteps(workflowData, pluginInstallSpec{DeferRecording: true}, pins)
}

// GetPostConfigPluginInstallationSteps registers plugins in the execution home without
// allowing subsequent configuration generation to overwrite their marketplace state.
func (e *CodexEngine) GetPostConfigPluginInstallationSteps(workflowData *WorkflowData) []GitHubActionStep {
	if workflowData == nil {
		return nil
	}
	commandName := e.codexCommandName(workflowData)
	var steps []GitHubActionStep
	for index, ref := range workflowData.Slices.Plugins.References {
		parsed := parseSkillRefSpec(ref.Plugin)
		if !parsed.isRemote || parsed.ref == "" {
			continue
		}
		checkoutPath := pluginCheckoutPath(index)
		repository := strings.Join(strings.Split(parsed.repoPath, "/")[:2], "/")
		marketplaceName := codexPluginMarketplaceName(index)
		pluginSubpath := pluginRepoSubpath(parsed)
		manifestPath := path.Join(checkoutPath, pluginSubpath, "plugin.json")
		marketplaceDir := path.Join(checkoutPath, ".agents/plugins")
		marketplaceManifestPath := path.Join(marketplaceDir, "marketplace.json")
		installCommand := strings.Join([]string{
			fmt.Sprintf("PLUGIN_NAME=$(jq -r %s %q)", `'.name // empty'`, manifestPath),
			fmt.Sprintf(`if [ -z "$PLUGIN_NAME" ]; then echo %s; exit 1; fi`, shellEscapeArg(fmt.Sprintf("::error::Agent plugin %s is missing a \"name\" in plugin.json", parsed.repoPath))),
			fmt.Sprintf("mkdir -p %q", marketplaceDir),
			fmt.Sprintf("jq -n --arg name \"$PLUGIN_NAME\" --arg path %q '{name: %q, plugins: [{name: $name, source: {source: \"local\", path: $path}}]}' > %q", pluginSubpath, marketplaceName, marketplaceManifestPath),
			fmt.Sprintf("%s plugin marketplace add %q", commandName, "./"+checkoutPath),
			fmt.Sprintf(`%s plugin add "$PLUGIN_NAME@%s"`, commandName, marketplaceName),
			pluginInstallationRecordCommand(parsed, repository, pluginCheckoutSubpath(parsed, index)),
		}, "\n")
		installStep := []string{"      - name: Install agent plugin " + parsed.repoPath}
		steps = append(steps, FormatStepWithCommandAndEnv(installStep, installCommand, map[string]string{"CODEX_HOME": codexHome(workflowData)}))
	}
	return steps
}

// GetDeclaredOutputFiles returns the output files that Codex may produce.
// Use /tmp/gh-aw for Codex runtime logs because ${RUNNER_TEMP}/gh-aw is
// mounted read-only inside the AWF chroot sandbox.
func (e *CodexEngine) GetDeclaredOutputFiles() []string {
	// Return the Codex log directory for artifact collection.
	return []string{
		constants.TmpMcpConfigLogsDir,
	}
}

// GetAgentManifestFiles returns Codex-specific instruction files that should be
// treated as security-sensitive manifests.  AGENTS.md is the primary OpenAI
// Codex agent-instruction file; modifying it can redirect agent behaviour.
func (e *CodexEngine) GetAgentManifestFiles() []string {
	return []string{"AGENTS.md"}
}

// GetAgentManifestPathPrefixes returns Codex-specific config directory prefixes.
// The .codex/ directory can contain agent configuration and task-specific settings.
func (e *CodexEngine) GetAgentManifestPathPrefixes() []string {
	return []string{".codex/"}
}

// GetHarnessScriptName returns the filename of the JavaScript harness script that wraps
// Codex CLI execution with retry logic for transient OpenAI API errors.
func (e *CodexEngine) GetHarnessScriptName() string {
	return "codex_harness.cjs"
}

// GetExecutionSteps returns the GitHub Actions steps for executing Codex
func (e *CodexEngine) GetExecutionSteps(workflowData *EngineRun, logFile string) []GitHubActionStep {
	return e.getExecutionSteps(workflowData, logFile, actionPinServices{})
}

func (e *CodexEngine) getExecutionSteps(workflowData *EngineRun, logFile string, pins actionPinServices) []GitHubActionStep {
	modelConfigured := workflowData.Model != "" && !isModelRoutingUnconditional(workflowData)
	firewallEnabled := isFirewallEnabled(workflowData)
	codexEngineLog.Printf("Building Codex execution steps: workflow=%s, modelConfigured=%v, firewall=%v",
		workflowData.Name, modelConfigured, firewallEnabled)

	modelEnvVar := e.codexModelEnvVar(workflowData)
	structuredOutputParam, detectionSchemaWriteCmd := e.codexStructuredOutputConfig(workflowData)
	commandName := e.codexCommandName(workflowData)
	harnessScriptName := e.codexHarnessScriptName(workflowData)
	codexCommand := e.buildCodexCommand(workflowData, commandName, harnessScriptName, firewallEnabled, modelEnvVar, structuredOutputParam)
	command := e.buildCodexExecutionCommand(workflowData, logFile, codexCommand, harnessScriptName, detectionSchemaWriteCmd, firewallEnabled, pins)
	env := e.buildCodexExecutionEnv(workflowData, firewallEnabled, modelConfigured, modelEnvVar)
	step := e.buildCodexExecutionStep(workflowData, command, env)
	return []GitHubActionStep{step}
}

func (e *CodexEngine) codexModelEnvVar(workflowData *EngineRun) string {
	switch workflowRunPhase(workflowData) {
	case runPhaseEvals:
		return constants.EnvVarModelEvalsCodex
	case runPhaseDetection:
		return constants.EnvVarModelDetectionCodex
	default:
		return constants.EnvVarModelAgentCodex
	}
}

func (e *CodexEngine) codexStructuredOutputConfig(workflowData *EngineRun) (string, string) {
	if workflowRunPhase(workflowData) != runPhaseDetection {
		return "", ""
	}
	codexEngineLog.Printf("Enabling structured outputs for Codex detection run")
	return fmt.Sprintf(` --output-schema %s -o %s`, detectionSchemaFilePath, detectionResultFilePath),
		fmt.Sprintf("mkdir -p /tmp/gh-aw/threat-detection && printf '%%s' '%s' > %s", detectionResponseSchema, detectionSchemaFilePath)
}

func (e *CodexEngine) codexCommandName(input engineInput) string {
	workflowData := engineSettings(input)
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Command != "" {
		codexEngineLog.Printf("Using custom command: %s", workflowData.EngineConfig.Command)
		return workflowData.EngineConfig.Command
	}
	return "codex"
}

func (e *CodexEngine) codexHarnessScriptName(workflowData *EngineRun) string {
	harnessScriptName := e.GetHarnessScriptName()
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.HarnessScript != "" {
		harnessScriptName = workflowData.EngineConfig.HarnessScript
		codexEngineLog.Printf("Using custom harness script: %s", harnessScriptName)
	}
	return harnessScriptName
}

func (e *CodexEngine) buildCodexCommand(workflowData *EngineRun, commandName, harnessScriptName string, firewallEnabled bool, modelEnvVar, structuredOutputParam string) string {
	modelParam := fmt.Sprintf(`${%s:+ --model "$%s"}`, modelEnvVar, modelEnvVar)
	if isModelRoutingUnconditional(workflowData) {
		modelParam = ""
	}
	if workflowData.EngineConfig != nil && codexArgsSelectModel(workflowData.EngineConfig.Args) {
		modelParam = ""
	}
	executionPolicyParam := ` --sandbox workspace-write --skip-git-repo-check -c approval_policy="never" `
	if firewallEnabled {
		executionPolicyParam = " --dangerously-bypass-approvals-and-sandbox --skip-git-repo-check "
	}
	webSearchParam := ` -c web_search="disabled"`
	if workflowData.Tools != nil && (workflowData.Tools.WebSearch != nil || workflowData.Tools.WebFetch != nil) {
		webSearchParam = ""
	}
	shellToolParam := ""
	if workflowData.effectiveTools().bashDisabled {
		// tools.bash was fully disabled (bash: false, or bash: []). Codex cannot enforce a
		// per-command allowlist, but it can refuse all shell execution via this feature flag.
		shellToolParam = ` -c features.shell_tool=false`
	}
	customArgsParam := ""
	if workflowData.EngineConfig != nil && len(workflowData.EngineConfig.Args) > 0 {
		var sb strings.Builder
		for _, arg := range workflowData.EngineConfig.Args {
			sb.WriteString(arg + " ")
		}
		customArgsParam = sb.String()
	}
	if harnessScriptName != "" {
		execPrefix := fmt.Sprintf(`%s %s/%s %s`, nodeRuntimeResolutionCommand, SetupActionDestinationShell, harnessScriptName, commandName)
		command := fmt.Sprintf("%s exec%s%s%s%s%s%s --prompt-file /tmp/gh-aw/aw-prompts/prompt.txt",
			execPrefix, modelParam, webSearchParam, shellToolParam, executionPolicyParam, structuredOutputParam, customArgsParam)
		return wrapCustomHarnessDecisionCommand(workflowData, e.GetID(), e.GetHarnessScriptName(), command)
	}
	return getWorkspaceCommandPrefixFor(workflowData.EngineConfig) + fmt.Sprintf("%s exec%s%s%s%s%s%s -- \"$INSTRUCTION\"",
		commandName, modelParam, webSearchParam, shellToolParam, executionPolicyParam, structuredOutputParam, customArgsParam)
}

func codexArgsSelectModel(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--model" || strings.HasPrefix(arg, "--model=") || strings.HasPrefix(arg, "-m") {
			return true
		}
	}
	return false
}

func (e *CodexEngine) buildCodexExecutionCommand(workflowData *EngineRun, logFile, codexCommand, harnessScriptName, detectionSchemaWriteCmd string, firewallEnabled bool, pins actionPinServices) string {
	if firewallEnabled {
		var codexCommandWithSetup string
		if harnessScriptName != "" {
			codexCommandWithSetup = fmt.Sprintf(`%s && %s`, GetNpmBinPathSetup(), codexCommand)
		} else {
			codexCommandWithSetup = fmt.Sprintf(`%s && INSTRUCTION="$(cat /tmp/gh-aw/aw-prompts/prompt.txt)" && %s`, GetNpmBinPathSetup(), codexCommand)
		}
		if microVMCLIPath := GetMicroVMNpmCLIPathSetup(workflowData); microVMCLIPath != "" {
			codexCommandWithSetup = fmt.Sprintf("%s && %s", microVMCLIPath, codexCommandWithSetup)
		}
		if mcpCLIPath := GetMCPCLIPathSetup(workflowData); mcpCLIPath != "" {
			codexCommandWithSetup = fmt.Sprintf("%s && %s", mcpCLIPath, codexCommandWithSetup)
		}
		if e.ResolveLLMProvider(workflowData) == LLMProviderGitHub {
			codexCommandWithSetup = codexBYOKAPIKeyExport() + " && " + codexCommandWithSetup
		}
		return BuildAWFCommand(AWFCommandConfig{
			EngineName:         "codex",
			EngineCommand:      codexCommandWithSetup,
			LogFile:            logFile,
			Run:                workflowData,
			UsesTTY:            false,
			AllowedDomains:     e.codexAllowedDomains(workflowData, pins),
			PathSetup:          e.codexPathSetup(workflowData, detectionSchemaWriteCmd),
			ExcludeEnvVarNames: ComputeAWFExcludeEnvVarNames(workflowData, []string{"CODEX_API_KEY", "OPENAI_API_KEY", "COPILOT_GITHUB_TOKEN"}),
			actionPins:         pins,
		})
	}
	schemaWritePrefix := ""
	if workflowRunPhase(workflowData) == runPhaseDetection {
		schemaWritePrefix = detectionSchemaWriteCmd + " && "
	}
	if harnessScriptName != "" {
		return fmt.Sprintf(`set -o pipefail
printf '%%s' "$(date +%%s%%3N)" > %s
touch %s
(umask 177 && touch %s)
mkdir -p "$CODEX_HOME/logs"
%s%s 2>&1 | tee %s`, AgentCLIStartMsPath, AgentStepSummaryPath, logFile, schemaWritePrefix, codexCommand, logFile)
	}
	return fmt.Sprintf(`set -o pipefail
printf '%%s' "$(date +%%s%%3N)" > %s
touch %s
(umask 177 && touch %s)
INSTRUCTION="$(cat "$GH_AW_PROMPT")"
mkdir -p "$CODEX_HOME/logs"
%s%s 2>&1 | tee %s`, AgentCLIStartMsPath, AgentStepSummaryPath, logFile, schemaWritePrefix, codexCommand, logFile)
}

func (e *CodexEngine) codexAllowedDomains(workflowData *EngineRun, pins actionPinServices) string {
	allowedDomains, ok := workflowData.cachedAllowedDomains()
	if !ok {
		allowedDomains = GetAllowedDomainsForEngine(constants.CodexEngine, &workflowData.Slices.Network, workflowData.engineVisibleTools(), workflowData.Slices.Runtimes.Merged)
	}
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.APITarget != "" {
		allowedDomains = mergeAPITargetDomains(allowedDomains, workflowData.EngineConfig.APITarget)
	}
	return allowedDomains
}

func (e *CodexEngine) codexPathSetup(workflowData *EngineRun, detectionSchemaWriteCmd string) string {
	base := "mkdir -p \"$CODEX_HOME/logs\" && touch " + AgentStepSummaryPath
	if workflowRunPhase(workflowData) == runPhaseDetection {
		return base + " && " + detectionSchemaWriteCmd
	}
	return base
}

func codexBYOKAPIKeyExport() string {
	return "export CODEX_API_KEY=\"$" + constants.CopilotBYOKDummyAPIKeyEnvVar + "\""
}

func (e *CodexEngine) buildCodexExecutionEnv(workflowData *EngineRun, firewallEnabled, modelConfigured bool, modelEnvVar string) map[string]string {
	resolvedGitHubToken := resolveGitHubToken("")
	provider := e.ResolveLLMProvider(workflowData)
	oidcAuth := codexOIDCAuthMode(workflowData)
	env := map[string]string{
		"CODEX_HOME":                   codexHome(workflowData),
		"GH_AW_GITHUB_TOKEN":           resolvedGitHubToken,
		"GH_AW_LLM_PROVIDER":           string(provider),
		"GH_AW_MCP_CONFIG":             constants.CodexMcpConfigTomlPath,
		"GH_AW_PROMPT":                 constants.AwPromptsFile,
		"GH_AW_TIMEOUT_MINUTES":        resolveStepTimeoutValue(workflowData),
		"GITHUB_AW":                    "true",
		"GITHUB_PERSONAL_ACCESS_TOKEN": resolvedGitHubToken,
		"GITHUB_STEP_SUMMARY":          AgentStepSummaryPath,
		"RUNNER_TEMP":                  "${{ runner.temp }}",
		"RUST_LOG":                     "${{ runner.debug == 1 && 'trace,hyper_util=info,mio=info,reqwest=info,os_info=info,codex_otel=warn,codex_core=debug,codex_exec=debug' || 'warn' }}",
	}
	if provider == LLMProviderGitHub {
		copilotToken := llmProviderSecretExpression(provider, workflowData)
		env["COPILOT_GITHUB_TOKEN"] = copilotToken
		env[constants.CopilotBYOKDummyAPIKeyEnvVar] = constants.CopilotBYOKDummyAPIKey
	} else if oidcAuth == "" {
		openAIKey := llmProviderSecretExpression(provider, workflowData)
		env["CODEX_API_KEY"] = openAIKey
		env["OPENAI_API_KEY"] = openAIKey
	}
	injectWorkflowCallNetworkAllowedEnv(env, workflowData)
	env["GH_AW_PHASE"] = workflowRunPhase(workflowData)
	if IsRelease() {
		env["GH_AW_VERSION"] = GetVersion()
	} else {
		env["GH_AW_VERSION"] = "dev"
	}
	maps.Copy(env, workflowData.safeOutputEnv)
	applyDefaultMaxAICreditsEnvToMap(env, workflowData)
	applyAWFRuntimeAgentTimeoutEnvToMap(env, workflowData)
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.LLMProvider != "" {
		env["GH_AW_LLM_PROVIDER_EXPLICIT"] = "1"
	}
	applyTraceContextEnvToMap(env)
	if firewallEnabled {
		maps.Copy(env, getGitIdentityEnvVars())
		env["AWF_REFLECT_ENABLED"] = "1"
	}
	applyOptionalEngineToolTimeouts(env, workflowData)
	applyEngineMaxTurnsEnv(env, workflowData)
	applyEngineHarnessRetryEnv(env, workflowData)
	applyCodexModelEnv(env, workflowData, modelConfigured, modelEnvVar)
	applyEngineCwdEnv(env, workflowData)
	applyEngineAndAgentEnv(env, workflowData, codexEngineLog)
	if firewallEnabled && provider == LLMProviderOpenAI && oidcAuth == "" && codexDaybreakBlueEnabled(workflowData) {
		// Codex's native daybreak option requires account state that stays outside the sandbox.
		env["AWF_OPENAI_CYBER_ACCESS_PROGRAM"] = "daybreak_blue"
	}
	env["CODEX_HOME"] = codexHome(workflowData)
	if oidcAuth != "" {
		// Non-secret launch policy; the harness also verifies fresh AWF reflection.
		env["GH_AW_CODEX_OIDC_AUTH"] = oidcAuth
	}
	if !firewallEnabled && provider == LLMProviderOpenAI && workflowData.EngineConfig != nil && workflowData.EngineConfig.APITarget != "" {
		env["OPENAI_BASE_URL"] = "https://" + path.Join(workflowData.EngineConfig.APITarget, "v1")
	}
	applyModelRoutingEnv(env, workflowData)
	applyModelAliasesEnv(env, workflowData)
	applyDurableExecutionEnv(env, workflowData)
	return env
}

func applyCodexModelEnv(env map[string]string, workflowData *EngineRun, modelConfigured bool, modelEnvVar string) {
	if isModelRoutingUnconditional(workflowData) {
		return
	}
	if modelConfigured {
		if containsExpression(workflowData.Model) {
			env[constants.EnvVarModelFallback] = compilerenv.BuildModelOverrideExpressionEmptyFallback(modelEnvVar, compilerenv.DefaultModelCodex)
		}
		model := codexModelID(workflowData.Model)
		codexEngineLog.Printf("Setting %s env var for model: %s", modelEnvVar, model)
		env[modelEnvVar] = model
		guardImplicitRoutingModelEnv(env, workflowData, modelEnvVar)
		return
	}
	env[modelEnvVar] = compilerenv.BuildModelOverrideExpressionEmptyFallback(modelEnvVar, compilerenv.DefaultModelCodex)
	guardImplicitRoutingModelEnv(env, workflowData, constants.EnvVarModelAgentCodex)
}

func (e *CodexEngine) buildCodexExecutionStep(workflowData *EngineRun, command string, env map[string]string) GitHubActionStep {
	stepLines := []string{
		"      - name: Execute Codex CLI",
		"        id: agentic_execution",
		"        timeout-minutes: " + resolveExecutionStepTimeoutValue(workflowData),
	}
	filteredEnv := FilterEnvForSecrets(env, e.GetRequiredSecretNames(workflowData))
	addEnclaveGatewayKeyToEnv(filteredEnv, workflowData)
	addCliProxyGHTokenToEnv(filteredEnv, workflowData)
	return GitHubActionStep(FormatStepWithCommandAndEnv(stepLines, wrapAgentExecutionCommand(command), filteredEnv))
}

// GetSquidLogsSteps returns the steps for uploading and parsing Squid logs (after secret redaction)
func (e *CodexEngine) GetSquidLogsSteps(workflowData *WorkflowData) []GitHubActionStep {
	return defaultGetSquidLogsSteps(workflowData, codexEngineLog)
}

// RenderMCPConfig is implemented in codex_mcp.go

// renderCodexMCPConfig is implemented in codex_mcp.go

// GetLogParserScriptId returns the JavaScript script name for parsing Codex logs
func (e *CodexEngine) GetLogParserScriptId() string {
	return "parse_codex_log"
}

// GetErrorDetectionScriptId returns the JavaScript script name for detecting
// post-run agent errors from the host runner (including invalid/unsupported model names).
func (e *CodexEngine) GetErrorDetectionScriptId() string {
	return "detect_agent_errors"
}

// GetInternalLogsDir returns the host-runner path of the directory containing Codex CLI's own
// tracing/diagnostic log files ($CODEX_HOME/logs). Codex CLI writes this output (controlled by
// RUST_LOG) to files rather than to stdout/stderr, so a bare non-zero exit code with no console
// output can still have a diagnosable error recorded there. The error detection step tails the
// most recently modified log file under this directory into the step log on failure.
func (e *CodexEngine) GetInternalLogsDir() string {
	return strings.TrimSuffix(constants.TmpMcpConfigLogsDir, "/")
}
