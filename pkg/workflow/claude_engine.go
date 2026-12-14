package workflow

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var claudeLog = logger.New("workflow:claude_engine")

const claudeDebugLogFile = constants.TmpGhAwDir + "/claude-debug.log"

// ClaudeEngine represents the Claude Code agentic engine
type ClaudeEngine struct {
	BaseEngine
}

var _ CodingAgentEngine = (*ClaudeEngine)(nil)

func NewClaudeEngine() *ClaudeEngine {
	return &ClaudeEngine{
		BaseEngine: BaseEngine{
			id:               "claude",
			displayName:      "Claude Code",
			description:      "Uses Claude Code with full MCP tool support and allow-listing",
			experimental:     false,
			ghSkillAgentName: "claude-code",
			capabilities: EngineCapabilities{
				ToolsAllowlist:       true,
				MCP:                  true,
				MaxTurns:             true,  // Claude supports max-turns feature
				MaxContinuations:     false, // Claude Code does not support --max-autopilot-continues-style continuation
				WebSearch:            true,  // Claude has built-in WebSearch support
				NativeAgentFile:      false, // Claude does not support agent file natively; the compiler prepends the agent file content to prompt.txt
				BareMode:             true,  // Claude CLI supports --bare
				BashCommandAllowlist: true,  // Claude enforces tools.bash allowlist via --allowed-tools Bash(cmd)
				BashDisable:          true,  // Explicit Bash deny rules remove shell execution.
				Plugins:              true,  // Claude Code loads Agent Plugins via --plugin-dir
				DynamicWorkflows:     true,
			},
			dedicatedLLMGatewayPort: constants.ClaudeLLMGatewayPort,
		},
	}
}

// GetModelEnvVarName returns the native environment variable name that the Claude Code CLI uses
// for model selection. Setting ANTHROPIC_MODEL is equivalent to passing --model to the CLI.
func (e *ClaudeEngine) GetModelEnvVarName() string {
	return constants.ClaudeCLIModelEnvVar
}

// ResolveLLMProvider returns the effective provider for Claude inference.
// A copilot/ model selects GitHub inference unless the provider is explicitly overridden.
func (e *ClaudeEngine) ResolveLLMProvider(workflowData *WorkflowData) LLMProvider {
	return resolveEngineLLMProviderFromModel(workflowData, LLMProviderAnthropic)
}

func (e *ClaudeEngine) UsesWebFetchFallback(data *WorkflowData) bool {
	return e.ResolveLLMProvider(data) == LLMProviderGitHub || isFirewallEnabled(data)
}

func (e *ClaudeEngine) GetHostedWebCapabilities(_ *WorkflowData) HostedWebCapabilities {
	return HostedWebCapabilities{Supported: true, SupportsMaxUses: true}
}

// GetAPMTarget returns "claude" so that apm-action packs Claude-specific primitives.
func (e *ClaudeEngine) GetAPMTarget() string {
	return "claude"
}

// GetRequiredSecretNames returns the list of secrets required by the Claude engine.
// When Anthropic WIF (github-oidc + provider=anthropic) is configured, no static API key
// is needed and only common MCP secrets are returned.
func (e *ClaudeEngine) GetRequiredSecretNames(workflowData *WorkflowData) []string {
	provider := e.ResolveLLMProvider(workflowData)
	if claudeSkipsStaticSecret(provider, workflowData) {
		return append(collectCommonMCPSecrets(workflowData), fallbackProviderSecretNames(workflowData)...)
	}
	return append(append(llmProviderSecretNames(provider), collectCommonMCPSecrets(workflowData)...), fallbackProviderSecretNames(workflowData)...)
}

// GetSupportedEnvVarKeys returns the engine.env variable names that the Claude engine
// supports as defined in the AWF specification.
func (e *ClaudeEngine) GetSupportedEnvVarKeys() []string {
	return []string{
		constants.AnthropicAPIKey,
	}
}

// GetSecretValidationStep returns the secret validation step for the Claude engine.
// Returns an empty step if custom command is specified or if Anthropic WIF is configured.
func (e *ClaudeEngine) GetSecretValidationStep(workflowData *WorkflowData) GitHubActionStep {
	provider := e.ResolveLLMProvider(workflowData)
	return BuildEngineSecretValidationStep(workflowData, EngineSecretValidationConfig{
		SecretNames: llmProviderSecretNames(provider),
		EngineName:  "Claude Code",
		DocsURL:     llmProviderDocsURL(provider),
		Skip: func(workflowData *WorkflowData) bool {
			return claudeSkipsStaticSecret(provider, workflowData)
		},
	})
}

func claudeSkipsStaticSecret(provider LLMProvider, workflowData *WorkflowData) bool {
	return provider == LLMProviderAnthropic && (isAnthropicWIF(workflowData) || isDatabricksOIDC(workflowData)) ||
		provider == LLMProviderGitHub && hasCopilotRequestsWritePermission(workflowData)
}

func isDatabricksOIDC(workflowData *WorkflowData) bool {
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.Auth == nil {
		return false
	}
	auth := workflowData.EngineConfig.Auth
	return auth.Type == "github-oidc" && auth.Provider == "databricks"
}

// isAnthropicWIF returns true when the workflow is configured to use Anthropic
// Workload Identity Federation (github-oidc auth type with provider=anthropic).
func isAnthropicWIF(workflowData *WorkflowData) bool {
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.Auth == nil {
		return false
	}
	auth := workflowData.EngineConfig.Auth
	return auth.Type == "github-oidc" && auth.Provider == "anthropic"
}

func (e *ClaudeEngine) GetInstallationSteps(workflowData *WorkflowData) []GitHubActionStep {
	return e.getInstallationSteps(workflowData, actionPinServices{})
}

func (e *ClaudeEngine) getInstallationSteps(workflowData *WorkflowData, pins actionPinServices) []GitHubActionStep {
	claudeLog.Printf("Generating installation steps for Claude engine: workflow=%s", workflowData.Name)

	// Skip installation if custom command is specified
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Command != "" {
		claudeLog.Printf("Skipping Claude CLI installation: custom command specified (%s)", workflowData.EngineConfig.Command)
		return buildNpmEngineInstallStepsWithAWF(nil, workflowData, false, pins)
	}

	// Use version from engine config if provided, otherwise default to pinned version
	version := string(constants.DefaultClaudeCodeVersion)
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Version != "" {
		version = workflowData.EngineConfig.Version
	}

	// Claude Code requires post-install scripts (native binaries) so --ignore-scripts must
	// NOT be passed. This is intentionally different from other engine installs.
	cooldownDays := resolveEngineCooldownDays(workflowData)
	npmSteps := GenerateNpmInstallSteps(
		claudeNpmPackageName,
		version,
		"Install Claude Code CLI",
		"claude",
		NPMInstallOptions{
			IncludeNodeSetup:  true,
			RunInstallScripts: true,
			CooldownDays:      &cooldownDays,
		},
	)
	if isCloudHypervisorRuntime(workflowData) || isNVXRuntime(workflowData) {
		npmSteps = append(npmSteps, GenerateMicroVMNpmCLIInstallStep(
			claudeNpmPackageName,
			version,
			"Install Claude Code CLI in microVM path",
			"claude",
			true,
			true,
			cooldownDays,
		))
	}
	return buildNpmEngineInstallStepsWithAWF(npmSteps, workflowData, false, pins)
}

// GetPluginInstallationSteps checks out pinned Agent Plugins for the Claude engine.
// Claude Code loads plugin directories through the --plugin-dir flag added by
// appendClaudePluginArgs, so no CLI installation command is required.
func (e *ClaudeEngine) GetPluginInstallationSteps(workflowData *WorkflowData) []GitHubActionStep {
	return e.getPluginInstallationSteps(workflowData, actionPinServices{})
}

func (e *ClaudeEngine) getPluginInstallationSteps(workflowData *WorkflowData, pins actionPinServices) []GitHubActionStep {
	return generatePluginInstallationSteps(workflowData, pluginInstallSpec{}, pins)
}

// GetDeclaredOutputFiles returns the diagnostic files that Claude may produce.
func (e *ClaudeEngine) GetDeclaredOutputFiles() []string {
	return []string{claudeDebugLogFile}
}

// GetAgentManifestFiles returns Claude-specific instruction files that should be
// treated as security-sensitive manifests.  Modifying these files can change the
// agent's instructions, guidelines, or permissions on the next run.
// CLAUDE.md is the primary per-project instruction file; AGENTS.md is the
// cross-engine convention that Claude Code also reads.
func (e *ClaudeEngine) GetAgentManifestFiles() []string {
	return []string{"CLAUDE.md", "AGENTS.md"}
}

// GetAgentManifestPathPrefixes returns Claude-specific config directory prefixes.
// The .claude/ directory contains settings, custom commands, hooks, and other
// engine configuration that could affect agent behaviour.
func (e *ClaudeEngine) GetAgentManifestPathPrefixes() []string {
	return []string{".claude/"}
}

// GetExecutionSteps returns the GitHub Actions steps for executing Claude
func (e *ClaudeEngine) GetExecutionSteps(workflowData *WorkflowData, logFile string) []GitHubActionStep {
	return e.getExecutionSteps(workflowData, logFile, actionPinServices{})
}

func (e *ClaudeEngine) getExecutionSteps(workflowData *WorkflowData, logFile string, pins actionPinServices) []GitHubActionStep {
	claudeLog.Printf("Generating execution steps for Claude engine: workflow=%s, firewall=%v", workflowData.Name, isFirewallEnabled(workflowData))

	var steps []GitHubActionStep
	toolsWithMountedCLIs := withMountedCLIShellCommandsInRestrictedBash(workflowData)

	// Model is always passed via the native ANTHROPIC_MODEL environment variable when configured.
	// This avoids embedding the value directly in the shell command (which fails template injection
	// validation for GitHub Actions expressions like ${{ inputs.model }}).
	// Fallback for unconfigured model uses GH_AW_MODEL_AGENT_CLAUDE with shell expansion.
	modelConfigured := workflowData.Model != "" && !isModelRoutingUnconditional(workflowData)

	claudeArgs, mcpConfigArg, allowedTools := e.buildClaudeCliArgs(workflowData, toolsWithMountedCLIs, logFile)

	claudeCommand := e.buildClaudeCommandString(workflowData, claudeArgs, mcpConfigArg, modelConfigured)

	// Build the full command based on whether firewall is enabled
	command := e.buildClaudeFullCommand(workflowData, claudeCommand, logFile, pins)

	// Build environment variables map
	env := e.buildClaudeCommandEnv(workflowData)

	// Generate the step for Claude CLI execution
	var stepLines []string
	stepLines = append(stepLines, "      - name: Execute Claude Code CLI")
	stepLines = append(stepLines, "        id: agentic_execution")

	// Add allowed tools comment before the run section.
	// Reuse the already-computed allowedTools string (computed earlier for --allowed-tools flag)
	// to avoid redundant allocations from calling computeAllowedClaudeToolsStringWithDynamicWorkflows twice.
	if allowedToolsComment := e.generateAllowedToolsComment(allowedTools, "        "); allowedToolsComment != "" {
		for line := range strings.SplitSeq(strings.TrimSuffix(allowedToolsComment, "\n"), "\n") {
			stepLines = append(stepLines, strings.TrimSuffix(line, "\r"))
		}
	}

	// Add timeout at step level (GitHub Actions standard)
	stepLines = append(stepLines, "        timeout-minutes: "+resolveExecutionStepTimeoutValue(workflowData))

	// Filter environment variables to only include allowed secrets.
	// This is a security measure to prevent exposing unnecessary secrets to the AWF container.
	allowedSecrets := e.GetRequiredSecretNames(workflowData)
	if isDatabricksOIDC(workflowData) {
		allowedSecrets = append(allowedSecrets, "AWF_AUTH_DATABRICKS_HOST", "AWF_AUTH_DATABRICKS_CLIENT_ID", "AWF_AUTH_OIDC_AUDIENCE")
	}
	filteredEnv := FilterEnvForSecrets(env, allowedSecrets)
	addEnclaveGatewayKeyToEnv(filteredEnv, workflowData)

	// Inject GH_TOKEN for CLI proxy (added after filtering since it uses a special
	// fallback expression that is always allowed when cli-proxy is enabled)
	addCliProxyGHTokenToEnv(filteredEnv, workflowData)

	stepLines = FormatStepWithCommandAndEnv(stepLines, wrapAgentExecutionCommand(command), filteredEnv)
	steps = append(steps, GitHubActionStep(stepLines))
	return steps
}

// buildClaudeCliArgs constructs the Claude CLI argument list and returns the args,
// the --mcp-config argument (kept outside shellJoinArgs for runtime ${RUNNER_TEMP} expansion),
// and the allowed-tools string (reused for the comment annotation).
func (e *ClaudeEngine) buildClaudeCliArgs(workflowData *WorkflowData, toolsWithMountedCLIs map[string]any, logFile string) (claudeArgs []string, mcpConfigArg string, allowedTools string) {
	claudeArgs = append(claudeArgs, "--print", "--no-chrome", "--strict-mcp-config")

	if workflowData.Slices.Budgets.MaxTurns != "" {
		claudeLog.Printf("Setting max turns: %s", workflowData.Slices.Budgets.MaxTurns)
		claudeArgs = append(claudeArgs, "--max-turns", workflowData.Slices.Budgets.MaxTurns)
	}

	// Keep --mcp-config outside shellJoinArgs so ${RUNNER_TEMP} expands at runtime.
	if HasMCPServers(workflowData) {
		claudeLog.Print("Adding MCP configuration")
		mcpConfigArg = ` --mcp-config "${RUNNER_TEMP}/gh-aw/mcp-config/mcp-servers.json"`
	}

	// Note: we use --allowed-tools (not the simpler --tools from v2.0.31+) because it provides
	// fine-grained control: Bash(git:*), MCP tool prefixes, path-specific tools, etc.
	allowedToolsInput := toolsWithMountedCLIs
	if !isWorkQueueEnabled(workflowData) {
		if _, exists := allowedToolsInput["work-queue"]; exists {
			allowedToolsInput = maps.Clone(allowedToolsInput)
			delete(allowedToolsInput, "work-queue")
		}
	}
	allowedTools = e.computeAllowedClaudeToolsStringWithDynamicWorkflows(allowedToolsInput, workflowData.SafeOutputs, workflowData.Slices.Memory.Cache, workflowData.Slices.Memory.Drive, &workflowData.Slices.MCPScripts, &workflowData.Slices.Sandbox, dynamicWorkflowsEnabled(e, workflowData.EngineConfig))
	if workflowData.Slices.LSP.MCPEnabled() {
		for _, name := range lspMCPTools(workflowData) {
			if allowedTools != "" {
				allowedTools += ","
			}
			allowedTools += "mcp__" + lspMCPServerName + "__" + name
		}
	}
	if usesWebFetchMCPForEngine(e, workflowData) {
		if e.ResolveLLMProvider(workflowData) == LLMProviderGitHub {
			tools := strings.Split(allowedTools, ",")
			for i, tool := range tools {
				if tool == "WebFetch" {
					tools[i] = "mcp__web-fetch__web_fetch"
				}
			}
			allowedTools = strings.Join(tools, ",")
		} else {
			allowedTools += ",mcp__web-fetch__web_fetch"
		}
	}
	if allowedTools != "" {
		claudeArgs = append(claudeArgs, "--allowed-tools", allowedTools)
	}
	if deniedTools := claudeDisabledTools(workflowData, allowedTools); len(deniedTools) > 0 {
		claudeArgs = append(claudeArgs, "--disallowed-tools", strings.Join(deniedTools, ","))
	}

	// Keep debug output separate from the stream-json transcript captured by tee.
	claudeArgs = append(claudeArgs, "--debug-file", claudeDebugLogFile, "--verbose")

	permissionMode := resolveClaudePermissionMode(workflowData)
	claudeArgs = append(claudeArgs, "--permission-mode", permissionMode)
	permissionModeValueIndex := len(claudeArgs) - 1

	// stream-json outputs JSONL, compatible with the log parser.
	claudeArgs = append(claudeArgs, "--output-format", "stream-json")

	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Bare {
		claudeLog.Print("Bare mode enabled: adding --bare")
		claudeArgs = append(claudeArgs, "--bare")
	}

	claudeArgs = appendClaudePluginArgs(claudeArgs, workflowData)

	claudeArgs = appendClaudeCustomEngineArgs(claudeArgs, permissionModeValueIndex, workflowData)

	return claudeArgs, mcpConfigArg, allowedTools
}

// appendClaudePluginArgs adds one --plugin-dir flag per checked-out Agent Plugin so the
// Claude CLI loads the plugin directory without an interactive marketplace install.
func appendClaudePluginArgs(claudeArgs []string, workflowData *WorkflowData) []string {
	for _, pluginPath := range pluginLocalPaths(workflowData) {
		claudeLog.Printf("Adding plugin directory: %s", pluginPath)
		claudeArgs = append(claudeArgs, "--plugin-dir", "./"+pluginPath)
	}
	return claudeArgs
}

// resolveClaudePermissionMode returns the --permission-mode value to use, applying any
// engine-level overrides. dontAsk permits only pre-approved actions in unattended runs.
func resolveClaudePermissionMode(workflowData *WorkflowData) string {
	permissionMode := "dontAsk"
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.PermissionMode != "" {
		permissionMode = workflowData.EngineConfig.PermissionMode
		claudeLog.Printf("Using engine.permission-mode override: %s", permissionMode)
	}
	return permissionMode
}

// appendClaudeCustomEngineArgs appends engine.args to claudeArgs, applying any
// legacy --permission-mode override found in the custom args.
func appendClaudeCustomEngineArgs(claudeArgs []string, permissionModeValueIndex int, workflowData *WorkflowData) []string {
	if workflowData.EngineConfig == nil || len(workflowData.EngineConfig.Args) == 0 {
		return claudeArgs
	}
	// stripClaudePermissionModeArgs returns an empty string when no override flag is present.
	engineArgs, permissionModeFromArgs := stripClaudePermissionModeArgs(workflowData.EngineConfig.Args)
	if permissionModeFromArgs != "" && workflowData.EngineConfig.PermissionMode == "" {
		if permissionModeValueIndex < 0 || permissionModeValueIndex >= len(claudeArgs) {
			panic("BUG: Claude permission-mode argument index is out of bounds")
		}
		claudeLog.Printf("Using legacy engine.args permission mode override: %s", permissionModeFromArgs)
		claudeArgs[permissionModeValueIndex] = permissionModeFromArgs
	}
	return append(claudeArgs, engineArgs...)
}

// buildClaudeCommandString assembles the claude shell command string from the given args.
// When model is not configured, appends the shell-expansion model-fallback suffix.
func (e *ClaudeEngine) buildClaudeCommandString(workflowData *WorkflowData, claudeArgs []string, mcpConfigArg string, modelConfigured bool) string {
	// Determine which command to use.
	commandName := "claude" // PATH is inherited via --env-all in AWF mode
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Command != "" {
		commandName = workflowData.EngineConfig.Command
		claudeLog.Printf("Using custom command: %s", commandName)
	}

	// Determine harness script to wrap claude execution.
	// The built-in harness provides retry logic for transient Anthropic API errors
	// (overload, rate limit). A custom engine.harness overrides the built-in one.
	harnessScriptName := e.GetHarnessScriptName()
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.HarnessScript != "" {
		harnessScriptName = workflowData.EngineConfig.HarnessScript
		claudeLog.Printf("Using custom harness script: %s", harnessScriptName)
	}

	// The prompt is always read from prompt.txt, assembled by the compiler in the activation job.
	// For engines that do not support native agent-file handling (including Claude), the compiler
	// prepends the agent file content to prompt.txt so no special shell variable juggling is needed.
	var claudeCommand string
	if harnessScriptName != "" {
		// Harness-wrapped execution: the harness reads --prompt-file and sends its content
		// through stdin on the initial run. On exact-session retries it omits the
		// prompt so Claude Code resumes from its on-disk session state.
		// The harness sets cwd=GITHUB_WORKSPACE when spawning the claude process, so no
		// shell-level cd prefix is needed.
		execPrefix := fmt.Sprintf(`%s %s/%s %s`, nodeRuntimeResolutionCommand, SetupActionDestinationShell, harnessScriptName, commandName)
		claudeCommand = fmt.Sprintf("%s %s%s --prompt-file /tmp/gh-aw/aw-prompts/prompt.txt", execPrefix, shellJoinArgs(claudeArgs), mcpConfigArg)
	} else {
		// Without harness: use shell expansion for the prompt (no retry logic).
		// Apply workspace prefix here since there is no JS harness to set the cwd.
		// The prompt command is appended raw after shellJoinArgs because it contains
		// shell variable references ("$(cat ...)") that must NOT be escaped —
		// single-quoting them would prevent shell expansion at runtime.
		promptCommand := `"$(cat /tmp/gh-aw/aw-prompts/prompt.txt)"`
		claudeCommand = getWorkspaceCommandPrefixFor(workflowData.EngineConfig) + fmt.Sprintf("%s%s %s", shellJoinArgs(append([]string{commandName}, claudeArgs...)), mcpConfigArg, promptCommand)
	}

	// When model is not configured, use the GH_AW_MODEL_AGENT_CLAUDE fallback env var
	// via shell expansion so users can set a default via GitHub Actions variables.
	// When model IS configured, ANTHROPIC_MODEL is set in the env block and the Claude CLI
	// reads it natively — no --model flag in the shell command needed.
	if !modelConfigured && !isModelRoutingUnconditional(workflowData) {
		isDetectionJob := isDetectionRun(workflowData)
		var modelEnvVar string
		if workflowRunPhase(workflowData) == runPhaseEvals {
			modelEnvVar = constants.EnvVarModelEvalsClaude
		} else if isDetectionJob {
			modelEnvVar = constants.EnvVarModelDetectionClaude
		} else {
			modelEnvVar = constants.EnvVarModelAgentClaude
		}
		claudeCommand = fmt.Sprintf(`%s${%s:+ --model "$%s"}`, claudeCommand, modelEnvVar, modelEnvVar)
	}

	return wrapCustomHarnessDecisionCommand(workflowData, e.GetID(), e.GetHarnessScriptName(), claudeCommand)
}

// buildClaudeFullCommand wraps the claude command with the AWF firewall wrapper (when enabled)
// or formats it as a plain bash command (when the firewall is disabled).
func (e *ClaudeEngine) buildClaudeFullCommand(workflowData *WorkflowData, claudeCommand string, logFile string, pins actionPinServices) string {
	if isFirewallEnabled(workflowData) {
		// Build AWF command with all configuration.
		// AWF v0.15.0+ uses chroot mode by default, providing transparent access to host binaries.
		// AWF with --enable-chroot and --env-all handles most PATH setup natively:
		// - GOROOT, JAVA_HOME, etc. are handled via AWF_HOST_PATH and entrypoint.sh
		// However, npm-installed CLIs (like claude) need hostedtoolcache bin directories in PATH.
		// We prepend GetNpmBinPathSetup() to the engine command so it runs inside the AWF container.
		npmPathSetup := GetNpmBinPathSetup()
		claudeCommandWithPath := fmt.Sprintf(`%s && %s`, npmPathSetup, claudeCommand)
		if e.ResolveLLMProvider(workflowData) == LLMProviderGitHub {
			claudeCommandWithPath = claudeCopilotAPIKeyExport() + " && " + claudeCommandWithPath
		}
		if microVMCLIPath := GetMicroVMNpmCLIPathSetup(workflowData); microVMCLIPath != "" {
			claudeCommandWithPath = fmt.Sprintf("%s && %s", microVMCLIPath, claudeCommandWithPath)
		}
		// Add MCP CLI bin directory to PATH when cli-proxy is enabled.
		if mcpCLIPath := GetMCPCLIPathSetup(workflowData); mcpCLIPath != "" {
			claudeCommandWithPath = fmt.Sprintf("%s && %s", mcpCLIPath, claudeCommandWithPath)
		}

		return BuildAWFCommand(AWFCommandConfig{
			EngineName:     "claude",
			EngineCommand:  claudeCommandWithPath, // Command with npm PATH setup runs inside AWF
			LogFile:        logFile,
			WorkflowData:   workflowData,
			UsesTTY:        true, // Claude Code CLI requires TTY
			AllowedDomains: e.claudeAllowedDomains(workflowData, pins),
			PathSetup:      "mkdir -p " + constants.TmpGhAwDir + " && (umask 177 && touch " + claudeDebugLogFile + ") && touch " + AgentStepSummaryPath, // Runs BEFORE AWF on the host
			// Exclude every env var whose step-env value is a secret so the agent
			// cannot read raw token values via bash tools (env / printenv).
			ExcludeEnvVarNames:   ComputeAWFExcludeEnvVarNames(workflowData, claudeSecretEnvVarNames(workflowData)),
			RetryStartupFailures: true,
			actionPins:           pins,
		})
	}

	// Run Claude command without AWF wrapper.
	// Note: Claude Code CLI writes debug logs to a separate --debug-file and JSON output to stdout.
	// Use tee to capture stdout (stream-json output) to the log file while also displaying on console.
	// Leave stderr on the workflow log so non-JSON diagnostics cannot corrupt the parser input.
	// PATH is already set correctly by actions/setup-* steps which prepend to PATH.
	return fmt.Sprintf(`set -o pipefail
          printf '%%s' "$(date +%%s%%3N)" > %s
          touch %s
          (umask 177 && touch %s)
          mkdir -p %s
          (umask 177 && touch %s)
          # Execute Claude Code CLI with prompt from file
          %s | tee -a %s`, AgentCLIStartMsPath, AgentStepSummaryPath, logFile, constants.TmpGhAwDir, claudeDebugLogFile, claudeCommand, logFile)
}

func (e *ClaudeEngine) claudeAllowedDomains(data *WorkflowData, pins actionPinServices) string {
	domains, ok := pins.cachedAllowedDomains(data)
	if !ok {
		domains = GetAllowedDomainsForEngine(constants.ClaudeEngine, &data.Slices.Network, data.Tools, data.Slices.Runtimes.Merged)
	}
	// The default Anthropic target is reached through the AWF proxy; only an
	// explicitly configured target is added by mergeAPITargetDomains below.
	if data.EngineConfig != nil && data.EngineConfig.APITarget != "" {
		domains = mergeAPITargetDomains(domains, data.EngineConfig.APITarget)
	}
	return domains
}

func claudeSecretEnvVarNames(data *WorkflowData) []string {
	return append(engineCoreSecretVarNames("claude"), llmProviderSecretNames(NewClaudeEngine().ResolveLLMProvider(data))...)
}

// buildClaudeCommandEnv builds the environment variable map for the Claude execution step.
func (e *ClaudeEngine) buildClaudeCommandEnv(workflowData *WorkflowData) map[string]string {
	provider := e.ResolveLLMProvider(workflowData)
	env := buildClaudeBaseEnvMap(provider, workflowData)
	env["GH_AW_LLM_PROVIDER"] = string(provider)
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.LLMProvider != "" {
		env["GH_AW_LLM_PROVIDER_EXPLICIT"] = "1"
	}
	if isFirewallEnabled(workflowData) && provider != LLMProviderAnthropic {
		env["ANTHROPIC_BASE_URL"] = llmProviderGatewayBaseURL(provider, workflowData)
	}
	injectWorkflowCallNetworkAllowedEnv(env, workflowData)
	phase := workflowRunPhase(workflowData)
	env["GH_AW_PHASE"] = phase
	if phase != runPhaseDetection {
		// Limit Claude CLI internal retries so terminal errors such as
		// 403 ai_credits_limit_exceeded are surfaced quickly to the harness.
		// The outer harness already owns the full retry/backoff loop for 429/529.
		// Detection retains the CLI's default retry behavior.
		env["CLAUDE_CODE_MAX_RETRIES"] = "0"
	} else if settings := claudeDetectionSettings(workflowData); settings != "" {
		// claude_harness.cjs adds --settings from this variable when none is present.
		env[claudeSettingsEnvVar] = settings
	}
	if IsRelease() {
		env["GH_AW_VERSION"] = GetVersion()
	} else {
		env["GH_AW_VERSION"] = "dev"
	}
	if HasMCPServers(workflowData) {
		env["GH_AW_MCP_CONFIG"] = constants.McpServersJsonPathExpr
	}
	// In sandbox (AWF) mode, set git identity so the first commit succeeds inside the container
	// and enable AWF /reflect discovery consistently with Copilot, Codex, and Pi.
	if isFirewallEnabled(workflowData) {
		maps.Copy(env, getGitIdentityEnvVars())
		env["AWF_REFLECT_ENABLED"] = "1"
	}
	applyClaudeTimeoutEnvVars(env, workflowData)
	applyDefaultMaxAICreditsEnvToMap(env, workflowData)
	applyAWFRuntimeAgentTimeoutEnvToMap(env, workflowData)
	applySafeOutputEnvToMap(env, workflowData)
	applyTraceContextEnvToMap(env)
	applyOptionalEngineToolTimeouts(env, workflowData)
	applyEngineMaxTurnsEnv(env, workflowData)
	applyEngineHarnessRetryEnv(env, workflowData)
	if !isModelRoutingUnconditional(workflowData) {
		applyClaudeModelEnvVars(env, workflowData)
		guardImplicitRoutingModelEnv(env, workflowData, constants.EnvVarModelAgentClaude, constants.ClaudeCLIModelEnvVar)
	}
	applyEngineCwdEnv(env, workflowData)
	applyEngineAndAgentEnv(env, workflowData, claudeLog)
	if isEditToolExplicitlyDisabled(workflowData.Tools) {
		env["GH_AW_CLAUDE_DISABLE_REPO_EDITS"] = "true"
	}
	applyModelRoutingEnv(env, workflowData)
	applyModelAliasesEnv(env, workflowData)
	applyDurableExecutionEnv(env, workflowData)
	return env
}

// buildClaudeBaseEnvMap returns the initial Claude execution environment with static flags
// and well-known GitHub Actions context values.
func buildClaudeBaseEnvMap(provider LLMProvider, workflowData *WorkflowData) map[string]string {
	env := map[string]string{
		"DISABLE_TELEMETRY": "1",
		// Prevent telemetry/crash reporting and optional features that don't work in CI.
		"DISABLE_ERROR_REPORTING": "1",
		"DISABLE_BUG_COMMAND":     "1",
		// Disable fast mode: requires server-side flagSettings.fastMode which is unavailable
		// in Agent SDK contexts; without this Claude Code 2.1.120+ crashes mid-session.
		"CLAUDE_CODE_DISABLE_FAST_MODE": "1",
		"GH_AW_PROMPT":                  constants.AwPromptsFile,
		"GH_AW_TIMEOUT_MINUTES":         resolveStepTimeoutValue(workflowData),
		"GITHUB_AW":                     "true",
		// Override GITHUB_STEP_SUMMARY with a sandbox-visible path; the real runner path is
		// unreachable inside AWF. The file is created before the agent starts and appended
		// to the real $GITHUB_STEP_SUMMARY after secret redaction.
		"GITHUB_STEP_SUMMARY": AgentStepSummaryPath,
		"GITHUB_WORKSPACE":    "${{ github.workspace }}",
		"RUNNER_TEMP":         "${{ runner.temp }}",
	}
	if provider == LLMProviderGitHub {
		env["COPILOT_GITHUB_TOKEN"] = llmProviderSecretExpression(provider, workflowData)
		env[constants.CopilotBYOKDummyAPIKeyEnvVar] = constants.CopilotBYOKDummyAPIKey
		env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"] = "1"
	} else {
		env["ANTHROPIC_API_KEY"] = llmProviderSecretExpression(provider, workflowData)
	}
	return env
}

func claudeCopilotAPIKeyExport() string {
	// Set the placeholder only inside the sandbox so AWF does not provision an Anthropic provider.
	return "export ANTHROPIC_API_KEY=\"$" + constants.CopilotBYOKDummyAPIKeyEnvVar + "\""
}

// applyClaudeTimeoutEnvVars sets MCP/Bash timeout env vars derived from workflow config.
func applyClaudeTimeoutEnvVars(env map[string]string, workflowData *WorkflowData) {
	startupTimeoutMs := int(constants.DefaultMCPStartupTimeout / time.Millisecond)
	if n := templatableIntValue(&workflowData.ToolsStartupTimeout); n > 0 {
		startupTimeoutMs = n * 1000
	}
	timeoutMs := int(constants.DefaultToolTimeout / time.Millisecond)
	if n := templatableIntValue(&workflowData.ToolsTimeout); n > 0 {
		timeoutMs = n * 1000
	}
	env["MCP_TIMEOUT"] = strconv.Itoa(startupTimeoutMs)
	env["MCP_TOOL_TIMEOUT"] = strconv.Itoa(timeoutMs)
	env["BASH_DEFAULT_TIMEOUT_MS"] = strconv.Itoa(timeoutMs)
	env["BASH_MAX_TIMEOUT_MS"] = strconv.Itoa(timeoutMs)
}

// applyClaudeModelEnvVars configures ANTHROPIC_MODEL (or fallback env vars) in env.
// When model is configured, the Claude CLI reads ANTHROPIC_MODEL natively, avoiding
// template injection issues from embedding the value in shell commands.
// When model is not configured, honor GH_AW_MODEL_AGENT/DETECTION/EVALS_CLAUDE.
// Modern main launches let the harness choose the default; compatibility paths use Sonnet.
func applyClaudeModelEnvVars(env map[string]string, workflowData *WorkflowData) {
	phase := workflowRunPhase(workflowData)
	if workflowData.Model == "" {
		customHarness := workflowData.EngineConfig != nil && workflowData.EngineConfig.HarnessScript != ""
		if phase == runPhaseEvals {
			env[constants.EnvVarModelEvalsClaude] = compilerenv.BuildModelOverrideExpression(constants.EnvVarModelEvalsClaude, compilerenv.DefaultModelClaude, constants.SonnetDefaultModel)
		} else if phase == runPhaseDetection || isDetectionRun(workflowData) {
			env[constants.EnvVarModelDetectionClaude] = compilerenv.BuildModelOverrideExpression(constants.EnvVarModelDetectionClaude, compilerenv.DefaultModelClaude, constants.SonnetDefaultModel)
		} else if isFirewallEnabled(workflowData) && apiProxySupportsModelSelector(workflowData) &&
			(workflowData.EngineConfig == nil || !workflowData.EngineConfig.ModelCatalogDisabled) &&
			(!customHarness || len(workflowData.Slices.ModelPolicy.Aliases[""]) == 0) {
			env[constants.EnvVarModelAgentClaude] = compilerenv.BuildModelOverrideExpressionEmptyFallback(constants.EnvVarModelAgentClaude, compilerenv.DefaultModelClaude)
		} else {
			env[constants.EnvVarModelAgentClaude] = compilerenv.BuildModelOverrideExpression(constants.EnvVarModelAgentClaude, compilerenv.DefaultModelClaude, constants.SonnetDefaultModel)
		}
		return
	}
	var claudeModelVar string
	if phase == runPhaseEvals {
		claudeModelVar = constants.EnvVarModelEvalsClaude
	} else if phase == runPhaseDetection || isDetectionRun(workflowData) {
		claudeModelVar = constants.EnvVarModelDetectionClaude
	} else {
		claudeModelVar = constants.EnvVarModelAgentClaude
	}
	if containsExpression(workflowData.Model) {
		env[constants.EnvVarModelFallback] = compilerenv.BuildModelOverrideExpression(claudeModelVar, compilerenv.DefaultModelClaude, constants.SonnetDefaultModel)
	}
	claudeLog.Printf("Setting %s env var for model: %s", constants.ClaudeCLIModelEnvVar, workflowData.Model)
	model := strings.TrimSpace(workflowData.Model)
	if provider, modelID, found := strings.Cut(model, "/"); found && strings.EqualFold(provider, "copilot") {
		model = modelID
	}
	env[constants.ClaudeCLIModelEnvVar] = model
}

// GetLogParserScriptId returns the JavaScript script name for parsing Claude logs
func (e *ClaudeEngine) GetLogParserScriptId() string {
	return "parse_claude_log"
}

// GetErrorDetectionScriptId returns the JavaScript script name for detecting
// post-run agent errors from the host runner (including invalid/unsupported model names).
func (e *ClaudeEngine) GetErrorDetectionScriptId() string {
	return "detect_agent_errors"
}

// GetHarnessScriptName returns the filename of the JavaScript harness script that wraps
// the Claude Code CLI with retry logic for transient Anthropic API errors (overload, rate limit).
func (e *ClaudeEngine) GetHarnessScriptName() string {
	return "claude_harness.cjs"
}

// GetSquidLogsSteps returns the steps for uploading and parsing Squid logs (after secret redaction)
func (e *ClaudeEngine) GetSquidLogsSteps(workflowData *WorkflowData) []GitHubActionStep {
	return defaultGetSquidLogsSteps(workflowData, claudeLog)
}

func isEditToolExplicitlyDisabled(tools map[string]any) bool {
	if tools == nil {
		return false
	}

	editConfig, hasEdit := tools["edit"]
	if !hasEdit {
		return false
	}

	enabled, isBool := editConfig.(bool)
	return isBool && !enabled
}

// stripClaudePermissionModeArgs removes all --permission-mode flags from args
// (both "--permission-mode <value>" and "--permission-mode=<value>" forms).
// It returns the filtered argument list and the last permission-mode value found.
// The returned permission-mode value is an empty string when no such flag exists.
func stripClaudePermissionModeArgs(args []string) ([]string, string) {
	filtered := make([]string, 0, len(args))
	permissionMode := ""

	skipValue := false
	for i, arg := range args {
		if skipValue {
			skipValue = false
			continue
		}
		switch {
		case arg == "--permission-mode":
			next := i + 1
			if next >= 0 && next < len(args) {
				permissionMode = args[next]
				skipValue = true
			}
		case strings.HasPrefix(arg, "--permission-mode="):
			permissionMode = strings.TrimPrefix(arg, "--permission-mode=")
		default:
			filtered = append(filtered, arg)
		}
	}

	return filtered, permissionMode
}
