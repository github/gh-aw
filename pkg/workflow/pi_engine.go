package workflow

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var piLog = logger.New("workflow:pi_engine")

// PiEngine represents the Pi AI coding agent.
// Pi is a provider-agnostic agentic coding assistant that communicates via stdin/stdout
// and emits a streaming JSONL log for structured event capture.  When engine.model uses
// provider/model format (e.g. "copilot/claude-sonnet-4-20250514"), Pi borrows the
// matching engine's AWF configuration (secrets, gateway port, allowed domains) so the
// firewall can route LLM traffic through the correct sidecar port.  Without a provider
// prefix Pi defaults to the GitHub/Copilot gateway.
//
// Native MCP connects through the compiler-managed MCP gateway. CLI-mounted tools
// remain available when a workflow explicitly selects cli-proxy.
type PiEngine struct {
	BaseEngine
}

var _ CodingAgentEngine = (*PiEngine)(nil)

// NewPiEngine creates and returns a new PiEngine instance.
func NewPiEngine() *PiEngine {
	return &PiEngine{
		BaseEngine: BaseEngine{
			id:               "pi",
			displayName:      "Pi",
			description:      "Pi AI coding agent",
			experimental:     false,
			ghSkillAgentName: "pi",
			capabilities: EngineCapabilities{
				ToolsAllowlist:       true,
				MCP:                  true,
				MaxTurns:             true,
				ContextWindow:        true,
				MaxContinuations:     false,
				WebSearch:            false,
				WebFetchFallback:     true,
				NativeAgentFile:      false,
				BareMode:             true,
				ChildSessions:        true,
				BashCommandAllowlist: true,
				BashDisable:          true,
			},
		},
	}
}

// GetModelEnvVarName returns the legacy Pi model env-var name exposed by gh-aw.
// gh-aw passes the model to the Pi CLI via --model and separately exports the
// original workflow model for extensions.
func (e *PiEngine) GetModelEnvVarName() string {
	return constants.PiCLIModelEnvVar
}

// ResolveLLMProvider returns the effective provider for Pi inference.
// Default is github, overridable via engine.model-provider.
func (e *PiEngine) ResolveLLMProvider(workflowData *EngineRun) LLMProvider {
	return resolveEngineLLMProvider(workflowData, LLMProvider(piReflectProviderName(resolvePiBackend(workflowData))))
}

// resolvePiBackend extracts the provider prefix from the engine model (if any) and maps
// it to the matching UniversalLLMBackend.  A model without a slash (e.g. "claude-sonnet-4")
// defaults to the GitHub (Copilot) backend for backward compatibility.
//
// "github-copilot/" is accepted as an alias for "copilot/" since that is the
// provider name used by Pi CLI's built-in model registry.
func resolvePiBackend(workflowData *EngineRun) UniversalLLMBackend {
	if workflowData == nil || workflowData.EngineConfig() == nil {
		return UniversalLLMBackendCopilot
	}
	if workflowData.EngineConfig().LLMProvider != "" {
		switch normalizeLLMProvider(string(workflowData.EngineConfig().LLMProvider)) {
		case LLMProviderGitHub:
			return UniversalLLMBackendCopilot
		case LLMProviderAnthropic:
			return UniversalLLMBackendAnthropic
		case LLMProviderOpenAI:
			return UniversalLLMBackendCodex
		case "google", "gemini":
			return piBackendGoogle
		}
	}
	model := workflowData.Model()
	if routing := workflowData.EngineConfig().ModelRouting; model == "" && routing != nil {
		model = routing.SizeAlias
	}
	if model == "" && len(workflowData.ModelPolicy().Aliases[""]) > 0 {
		model = workflowData.ModelPolicy().Aliases[""][0]
	}
	if !strings.Contains(model, "/") {
		// No provider prefix — default to Copilot (backward compatibility).
		return UniversalLLMBackendCopilot
	}
	// "github-copilot" is Pi CLI's internal name for GitHub Copilot.  Accept it as
	// an alias so workflows can use either "copilot/..." or "github-copilot/...".
	backend, err := resolveBackendWithAliases(model, map[string]UniversalLLMBackend{
		"github-copilot": UniversalLLMBackendCopilot,
		"google":         piBackendGoogle,
		"gemini":         piBackendGoogle,
	})
	if err != nil {
		piLog.Printf("Could not resolve backend for Pi model %q, defaulting to copilot: %v", model, err)
		return UniversalLLMBackendCopilot
	}
	return backend
}

// extractPiModelID returns the model ID portion of a provider/model string.
// For "copilot/claude-sonnet-4" it returns "claude-sonnet-4".
// For a bare model name (no slash) the whole string is returned unchanged.
func extractPiModelID(model string) string {
	if _, after, found := strings.Cut(model, "/"); found {
		return after
	}
	return model
}

// piReflectProviderName maps an AWF UniversalLLMBackend to the normalized
// provider name used by the AWF api-proxy /reflect endpoint and the
// GH_AW_LLM_PROVIDER convention (see llm_provider.go). This is distinct from
// piConfiguredProvider, which returns Pi-CLI-specific provider identifiers.
func piReflectProviderName(backend UniversalLLMBackend) string {
	switch backend {
	case UniversalLLMBackendAnthropic:
		return string(LLMProviderAnthropic)
	case UniversalLLMBackendCodex:
		return string(LLMProviderOpenAI)
	case piBackendGoogle:
		return "google"
	default:
		return string(LLMProviderGitHub)
	}
}

func resolvePiGatewaySecretEnvVar(profile universalLLMBackendProfile, backend UniversalLLMBackend, workflowData *EngineRun) string {
	if backend == UniversalLLMBackendCodex && isPiAzureOIDC(workflowData) {
		return "AWF_AZURE_OIDC"
	}
	if len(profile.coreSecretNames) > 0 {
		return profile.coreSecretNames[0] //nolint:uncheckedsliceindex // len(profile.coreSecretNames) is checked above.
	}

	switch backend {
	case UniversalLLMBackendAnthropic:
		return "ANTHROPIC_API_KEY"
	case UniversalLLMBackendCodex:
		return "CODEX_API_KEY"
	case piBackendGoogle:
		return "GEMINI_API_KEY"
	default:
		// copilot-requests: write intentionally leaves coreSecretNames empty and
		// uses COPILOT_GITHUB_TOKEN=${{ github.token }} instead.
		return "COPILOT_GITHUB_TOKEN"
	}
}

// GetRequiredSecretNames returns the list of secrets required by the Pi engine.
// When the model uses provider/model format the provider-specific secret is required
// (e.g. ANTHROPIC_API_KEY for "anthropic/..."); otherwise Pi routes through the
// Copilot LLM gateway and reuses COPILOT_GITHUB_TOKEN.
func (e *PiEngine) GetRequiredSecretNames(workflowData *EngineRun) []string {
	piLog.Print("Collecting required secrets for Pi engine")
	profile := piProviderProfile(workflowData)
	secrets := append([]string{}, profile.coreSecretNames...)
	secrets = append(secrets, collectCommonMCPSecrets(workflowData)...)
	return secrets
}

// GetSupportedEnvVarKeys returns the engine.env variable names that the Pi engine
// supports as defined in the AWF specification. Pi is a multi-provider engine so all
// provider API keys are valid engine.env overrides.
func (e *PiEngine) GetSupportedEnvVarKeys() []string {
	keys := []string{
		constants.CopilotGitHubToken,
		constants.AnthropicAPIKey,
		constants.CodexAPIKey,
		constants.OpenAIAPIKey,
		"ANTHROPIC_OAUTH_TOKEN",
		"ANTHROPIC_AUTH_TOKEN",
		"AWS_ACCESS_KEY_ID",
		"AWS_SECRET_ACCESS_KEY",
		"AWS_SESSION_TOKEN",
		"AWS_BEARER_TOKEN_BEDROCK",
		"GOOGLE_CLOUD_API_KEY",
	}
	for _, providerKeys := range piNativeProviderKeys {
		keys = append(keys, providerKeys...)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// GetSecretValidationStep returns the secret validation step for the Pi engine.
// The validated secret depends on the resolved provider backend.
func (e *PiEngine) GetSecretValidationStep(workflowData *WorkflowData) GitHubActionStep {
	return BuildEngineSecretValidationStep(workflowData, e.secretValidationConfig(workflowEngineSettings(workflowData)))
}

func (e *PiEngine) secretValidationConfig(run *EngineRun) EngineSecretValidationConfig {
	profile := piProviderProfile(run)
	return EngineSecretValidationConfig{
		SecretNames: profile.coreSecretNames,
		EngineName:  "Pi",
		DocsURL:     "https://github.github.com/gh-aw/engines/pi/",
	}
}

// GetInstallationSteps returns the GitHub Actions steps needed to install the Pi CLI.
// If engine.extensions is configured, additional `pi install <extension>` steps are emitted
// after the main CLI install step.
func (e *PiEngine) GetInstallationSteps(workflowData *EngineRun) []GitHubActionStep {
	return e.getInstallationSteps(workflowData, actionPinServices{}).actions()
}

func (e *PiEngine) getInstallationSteps(workflowData *EngineRun, pins actionPinServices) installation {
	piLog.Printf("Generating installation steps for Pi engine: workflow=%s", workflowData.Name())

	var steps installation
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Command != "" {
		piLog.Printf("Skipping Pi CLI installation: custom command specified (%s)", workflowData.EngineConfig().Command)
		steps = buildNpmEngineInstallStepsWithAWF(nil, workflowData, false, pins)
	} else {
		version := string(constants.DefaultPiVersion)
		if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Version != "" {
			version = workflowData.EngineConfig().Version
		}

		cooldownDays := resolveEngineCooldownDays(workflowData)
		npmSteps := npmInstallation(
			piNpmPackageName,
			version,
			"Install Pi CLI",
			NPMInstallOptions{
				IsGlobal:          true,
				IncludeNodeSetup:  true,
				RunInstallScripts: false,
				CooldownDays:      &cooldownDays,
			},
		)

		// MicroVM runtimes cannot rely on the globally installed
		// CLI in the hosted tool cache, so stage a second copy under RUNNER_TEMP.
		if isCloudHypervisorRuntime(getAgentConfig(workflowData)) || isNVXRuntime(getAgentConfig(workflowData)) {
			npmSteps = append(npmSteps, microVMNpmCLIInstallStep(
				piNpmPackageName,
				version,
				"Install Pi CLI in microVM path",
				"pi",
				false,
				true,
				cooldownDays,
			))
		}

		steps = buildNpmEngineInstallStepsWithAWF(npmSteps, workflowData, false, pins)
		location := actions.RunStep{
			StepOptions: actions.StepOptions{Name: "Record Pi package location"},
			RunComment:  "zizmor: ignore[github-env] - value is derived from npm root -g and a constant package name, not user input.",
			Run: `GH_AW_PI_PACKAGE_ROOT="$(npm root -g)/` + piNpmPackageName + `"
printf 'GH_AW_PI_PACKAGE_ROOT=%s\n' "$GH_AW_PI_PACKAGE_ROOT" >> "$GITHUB_ENV"
`,
		}
		steps = append(steps, installStep{typed: location})
	}

	return append(steps, e.extensionInstallationSteps(workflowData)...)
}

func (e *PiEngine) extensionInstallationSteps(data *EngineRun) installation {
	if data.EngineConfig() == nil || len(data.EngineConfig().Extensions) == 0 {
		return nil
	}
	command := "pi"
	if data.EngineConfig().Command != "" {
		command = data.EngineConfig().Command
	}
	steps := make(installation, 0, len(data.EngineConfig().Extensions))
	for _, source := range data.EngineConfig().Extensions {
		var values launchValues
		cmd := fmt.Sprintf("%s install %s", simpleLaunchArgs(command, values.bind), values.argument(source))
		env := map[string]string{
			"PI_CODING_AGENT_DIR": constants.TmpPiAgentDir, "PI_OFFLINE": "1",
		}
		steps = append(steps, installCommandStep("Install Pi extension "+source, values.finish(cmd, env), env))
	}
	return steps
}

// GetDeclaredOutputFiles returns the output files that Pi may produce.
// The streaming JSONL log is the primary artifact for post-run analysis.
func (e *PiEngine) GetDeclaredOutputFiles() []string {
	return []string{
		PiStreamingLogFile,
		PiSessionDirectory + "/*.jsonl",
		constants.TmpPiAgentDir + "/session.html",
	}
}

// GetLogParserScriptId returns the script ID for parsing Pi logs.
func (e *PiEngine) GetLogParserScriptId() string {
	return "parse_pi_log"
}

// GetLogFileForParsing returns the Pi streaming log file path used by the JS log parser.
func (e *PiEngine) GetLogFileForParsing() string {
	return PiStreamingLogFile
}

// GetAgentManifestFiles returns Pi-specific instruction files treated as
// security-sensitive manifests.
func (e *PiEngine) GetAgentManifestFiles() []string {
	return []string{"PI.md", "AGENTS.md", "AGENTS.override.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"}
}

// GetAgentManifestPathPrefixes returns Pi-specific config directory prefixes.
func (e *PiEngine) GetAgentManifestPathPrefixes() []string {
	return []string{".pi/"}
}

func hasPiCustomAPITarget(data *EngineRun) bool {
	return hasCustomLLMAPITarget(data) || (data != nil && data.EngineConfig() != nil && strings.TrimSpace(data.EngineConfig().APITarget) != "")
}

// GetExecutionSteps returns the GitHub Actions steps for executing the Pi CLI.
// The prompt is piped to Pi via stdin; streaming JSON events are written to
// PiStreamingLogFile for post-run analysis and step summary rendering.
func (e *PiEngine) GetExecutionSteps(workflowData *EngineRun, logFile string) []GitHubActionStep {
	return e.prepareExecution(workflowData, logFile, actionPinServices{}).steps(nil)
}

func (e *PiEngine) prepareExecution(workflowData *EngineRun, logFile string, pins actionPinServices) engineExecution {
	pins.launch = newLaunchValues(workflowData)
	run, command, env := e.preparePiExecution(workflowData, logFile, pins)
	return engineExecution{
		values:  pins.launch,
		header:  executionHeader(run, "Execute Pi CLI", ""),
		command: wrapAgentExecutionCommand(command),
		env:     env,
	}
}

func (e *PiEngine) executionBindings(data *EngineRun, pins actionPinServices) map[string]string {
	_, _, env := e.preparePiExecution(data, constants.ThreatDetectionLogPath, pins)
	return env
}

func (e *PiEngine) preparePiExecution(workflowData *EngineRun, logFile string, pins actionPinServices) (*EngineRun, string, map[string]string) {
	modelCatalogDisabled := workflowData.EngineConfig() != nil && workflowData.EngineConfig().ModelCatalogDisabled
	hasDeferredDefaultAlias := workflowData.Model() == "" && len(workflowData.ModelPolicy().Aliases[""]) > 0 && runFirewallEnabled(workflowData) && !modelCatalogDisabled
	if workflowData.Model() == "" && !hasDeferredDefaultAlias {
		var defaultModel string
		if len(workflowData.ModelPolicy().Aliases[""]) > 0 {
			// On unsandboxed or model-catalog: false compatibility paths, keep the first authored default entry.
			defaultModel = workflowData.ModelPolicy().Aliases[""][0]
		} else {
			defaultModel = "copilot/gpt-5.4"
			if runFirewallEnabled(workflowData) && !modelCatalogDisabled {
				switch resolvePiBackend(workflowData) {
				case UniversalLLMBackendCopilot:
					defaultModel = "copilot/auto"
				case UniversalLLMBackendCodex:
					if apiProxySupportsModelSelector(workflowData) && !hasPiCustomAPITarget(workflowData) {
						defaultModel = "openai/auto"
					}
				case UniversalLLMBackendAnthropic:
					if apiProxySupportsModelSelector(workflowData) && !hasPiCustomAPITarget(workflowData) {
						defaultModel = "anthropic/auto"
					}
				}
			}
		}
		workflowData = workflowData.WithModel(defaultModel)
	}
	piLog.Printf("Generating execution steps for Pi engine: workflow=%s, firewall=%v",
		workflowData.Name(), runFirewallEnabled(workflowData))

	commandName := "pi"
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Command != "" {
		commandName = workflowData.EngineConfig().Command
	}

	// Resolve backend and profile early so we can use them when building piArgs.
	modelRouting := isModelRoutingEnabled(workflowData)
	modelConfigured := (workflowData.Model() != "" || hasDeferredDefaultAlias) && !modelRouting
	backend := resolvePiBackend(workflowData)
	profile := piProviderProfile(workflowData)
	firewallEnabled := runFirewallEnabled(workflowData)

	// When engine.driver is set, run the driver script directly instead of the pi CLI.
	driverConfigured := workflowData.EngineConfig() != nil && workflowData.EngineConfig().Driver != ""
	piArgs := e.buildPiArgs(workflowData)
	piModelsJSONSetup, piArgs := e.buildPiModelsJSONSetup(workflowData, profile, backend, piArgs, firewallEnabled, modelConfigured, driverConfigured)
	piCommand := e.buildPiCommand(workflowData, commandName, piArgs, piModelsJSONSetup, driverConfigured)
	command := e.buildPiExecutionCommand(workflowData, logFile, piCommand, firewallEnabled, modelConfigured, profile, pins)
	env := e.buildPiExecutionEnv(workflowData, profile, backend, firewallEnabled, modelConfigured, piModelsJSONSetup != "")
	applyDurableExecutionEnv(env, workflowData)
	return workflowData, command, filteredExecutionEnv(workflowData, env, e.GetRequiredSecretNames(workflowData))
}

func (e *PiEngine) buildPiArgs(workflowData *EngineRun) []string {
	piArgs := []string{"--print", "--mode", "json"}
	modelRouting := isModelRoutingEnabled(workflowData)
	session := piSessionSettings(workflowData)
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Durable != nil {
		root := durableSessionDirectory("pi")
		piArgs = append(piArgs, "--session-dir", root, "--session", path.Join(root, "session.jsonl"))
	} else if session.Enabled {
		piArgs = append(piArgs, "--session-dir", PiSessionDirectory)
		switch {
		case session.Resume != "":
			piArgs = append(piArgs, "--session", session.Resume)
		case session.Fork != "":
			piArgs = append(piArgs, "--fork", session.Fork)
		}
		if session.ID != "" {
			piArgs = append(piArgs, "--session-id", session.ID)
		}
	} else {
		piArgs = append(piArgs, "--no-session")
	}
	piArgs = append(piArgs, "--no-approve")
	tools := workflowData.EngineVisibleTools()
	if workflowData.EffectiveTools().BashDisabled || hasBashFullyDisabled(tools) {
		piArgs = append(piArgs, "--exclude-tools", "bash")
	}
	if tools["edit"] == false {
		piArgs = append(piArgs, "--exclude-tools", "edit,write")
	}
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Bare {
		piArgs = append(piArgs, "--no-context-files", "--no-skills", "--no-prompt-templates", "--no-extensions", "--no-themes")
	} else if systemPromptMode(workflowData.Features()) == "lazy" && workflowData.PromptIsolation() == piLazyNativeSkillsIsolation {
		piArgs = append(piArgs, piLazyNativeSkillArgs()...)
	}
	if workflowData.EngineConfig() != nil {
		piArgs = append(piArgs, filterPiArgs(workflowData.EngineConfig().Args, modelRouting)...)
	}
	return piArgs
}

func piLazyNativeSkillArgs() []string {
	// An explicit empty base prompt selects Pi's default instead of a discovered SYSTEM.md.
	return []string{"--no-context-files", "--no-prompt-templates", "--no-extensions", "--no-themes", "--system-prompt", ""}
}

// piWorkflowSkillArgs expands the verified lazy list or the legacy bare-mode list.
func piWorkflowSkillArgs(workflowData *EngineRun) string {
	if systemPromptMode(workflowData.Features()) != "" && workflowData.PromptIsolation() != "" {
		return ` ${GH_AW_PI_WORKFLOW_SKILL_ARGS}`
	}
	if workflowData.EngineConfig() == nil || !workflowData.EngineConfig().Bare {
		return ""
	}
	return fmt.Sprintf(` $(cat %s 2>/dev/null)`, path.Join(constants.TmpPiAgentDir, piWorkflowSkillArgsFile))
}

// piResolvedModelFile is where pi_models_json.cjs writes the main model id chosen by the
// shared "resolve configured model" step.
const piResolvedModelFile = "/tmp/gh-aw/pi-model"

// piModelIsAlias reports whether the configured Pi model (without provider prefix or
// parameters) is a gh-aw alias that is resolved at runtime. Copilot's `auto` stays a
// gateway sentinel on Pi, so it is not treated as an alias here.
func piModelIsAlias(workflowData *EngineRun) bool {
	if workflowData == nil || workflowData.Model() == "" {
		return false
	}
	key, _, _ := strings.Cut(extractPiModelID(workflowData.Model()), "?")
	if key == "" || strings.EqualFold(key, "auto") {
		return false
	}
	_, ok := workflowData.ModelPolicy().Aliases[key]
	return ok
}

// piModelIsAuto reports whether the configured Pi model is an automatic selector
// spelling (auto, copilot/auto, openai/auto, anthropic/auto, with optional parameters).
func piModelIsAuto(workflowData *EngineRun) bool {
	if workflowData == nil || workflowData.Model() == "" {
		return false
	}
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().ModelCatalogDisabled {
		return false
	}
	key, _, _ := strings.Cut(extractPiModelID(workflowData.Model()), "?")
	return strings.EqualFold(strings.TrimSpace(key), "auto")
}

func piHasCLIModelFlag(workflowData *EngineRun) bool {
	if workflowData == nil || workflowData.EngineConfig() == nil {
		return false
	}
	args := workflowData.EngineConfig().Args
	limit := findPiDoubleDash(args)
	if limit < 0 {
		limit = len(args)
	}
	for i := 0; i < limit; i++ {
		arg := args[i]
		if arg == "--model" || strings.HasPrefix(arg, "--model=") || arg == "-m" || strings.HasPrefix(arg, "-m=") {
			return true
		}
		if piValueFlags[arg] && i+1 < limit {
			i++
		}
	}
	return false
}

func piModelRequiresRuntimeResolution(workflowData *EngineRun) bool {
	if workflowData == nil {
		return false
	}
	modelCatalogDisabled := workflowData.EngineConfig() != nil && workflowData.EngineConfig().ModelCatalogDisabled
	hasDeferredDefaultAlias := workflowData.Model() == "" && len(workflowData.ModelPolicy().Aliases[""]) > 0 && runFirewallEnabled(workflowData) && !modelCatalogDisabled
	return hasDeferredDefaultAlias || piHasCLIModelFlag(workflowData) || piModelIsAlias(workflowData) || piModelIsAuto(workflowData) || conditions.HasExpressionMarker(workflowData.Model())
}

// GetErrorDetectionScriptId returns the host-runner script that detects agent errors,
// including an unavailable configured model reported by the shared model resolution step.
func (e *PiEngine) GetErrorDetectionScriptId() string {
	return "detect_agent_errors"
}

func (e *PiEngine) buildPiModelsJSONSetup(workflowData *EngineRun, profile universalLLMBackendProfile, backend UniversalLLMBackend, piArgs []string, firewallEnabled, modelConfigured, driverConfigured bool) (string, []string) {
	modelRouting := isModelRoutingEnabled(workflowData)
	if !modelConfigured && !modelRouting {
		return "", piArgs
	}
	modelID := ""
	if modelConfigured {
		modelID = extractPiModelID(workflowData.Model())
	}
	gatewaySecretEnvVar := resolvePiGatewaySecretEnvVar(profile, backend, workflowData)
	if firewallEnabled {
		if gatewaySecretEnvVar == "" {
			piLog.Printf("Pi: no gateway apiKey env resolved for backend=%s; defaulting to COPILOT_GITHUB_TOKEN", backend)
			gatewaySecretEnvVar = "COPILOT_GITHUB_TOKEN"
		}
		reflectProvider := piReflectProviderName(backend)
		// The compile-time gatewayPort is only a fallback: pi_models_json.cjs queries AWF's
		// /reflect endpoint at runtime (when AWF_REFLECT_ENABLED=1) to resolve the live
		// api-proxy port for reflectProvider, since AWF's actual port assignment is the
		// source of truth and can drift from the compiled-in value.
		contextWindowAssignment := ""
		if workflowData.EngineConfig() != nil && workflowData.EngineConfig().ContextWindow > 0 {
			contextWindowAssignment = " GH_AW_PI_CONTEXT_WINDOW=" + shellEscapeArg(strconv.Itoa(workflowData.EngineConfig().ContextWindow))
		}
		setup := fmt.Sprintf(
			`export GH_AW_PI_GATEWAY_SECRET_ENV=%s GH_AW_PI_GATEWAY_FALLBACK_PORT=%d GH_AW_LLM_PROVIDER=%s%s && ( %s "%s/pi_models_json.cjs" ) && `,
			shellEscapeArg(gatewaySecretEnvVar), profile.gatewayPort, shellEscapeArg(reflectProvider),
			contextWindowAssignment,
			nodeRuntimeResolutionCommand, SetupActionDestinationShell,
		)
		piLog.Printf("Pi: using /reflect-resolved models.json gateway routing for model %q via aw-gateway (fallback port %d)", modelID, profile.gatewayPort)
		return setup, piArgs
	}
	if !driverConfigured {
		nativeProvider := piExecutionProvider(workflowData)
		piLog.Printf("Pi: using native provider %q for model %q (no firewall)", nativeProvider, modelID)
	}
	return "", piArgs
}

func (e *PiEngine) buildPiCommand(workflowData *EngineRun, commandName string, piArgs []string, piModelsJSONSetup string, driverConfigured bool) string {
	var piCommand string
	configuredPrompt := systemPromptMode(workflowData.Features()) != "" && workflowData.PromptIsolation() != ""
	nativeSkills := configuredPrompt && workflowData.PromptIsolation() == piLazyNativeSkillsIsolation
	dynamicNativeSkills := nativeSkills && conditions.IsExpression(systemPromptMode(workflowData.Features()))
	if driverConfigured {
		piCommand = buildPiDriverCommand(workflowData.EngineConfig().Driver)
		if piModelsJSONSetup != "" && !isModelRoutingEnabled(workflowData) && piModelRequiresRuntimeResolution(workflowData) {
			piCommand = `GH_AW_PI_MODEL="aw-gateway/$(cat ` + piResolvedModelFile + `)" ` + piCommand
		}
		piLog.Printf("Pi: using driver mode with driver=%s", workflowData.EngineConfig().Driver)
	} else {
		routingEnv := ""
		modelArg := ""
		if isModelRoutingEnabled(workflowData) {
			routingEnv = `GH_AW_PI_MODEL="aw-gateway/$(cat /tmp/gh-aw/pi-routing-model)" GH_AW_PI_NATIVE_PROVIDER="aw-gateway" `
			modelArg = ` --model "aw-gateway/$(cat /tmp/gh-aw/pi-routing-model)"`
			piArgs = stripPiModelFlags(piArgs)
		} else if piModelsJSONSetup != "" && piModelRequiresRuntimeResolution(workflowData) {
			modelArg = ` --model "aw-gateway/$(cat ` + piResolvedModelFile + `)"`
			piArgs = stripPiModelFlags(piArgs)
		} else if workflowData.Model() != "" {
			// Keep model expressions in env, never in the shell source.
			if piModelsJSONSetup != "" {
				modelArg = ` --model "aw-gateway/${GH_AW_PI_MODEL#*/}"`
				piArgs = stripPiModelFlags(piArgs)
			} else {
				modelArg = ` --model "${GH_AW_PI_NATIVE_PROVIDER}/${GH_AW_PI_MODEL#*/}"`
			}
		}
		// Keep managed flags before any user-supplied `--` separator so positional text stays after `--`.
		beforeDash, afterDash := splitPiArgsAtDoubleDash(piArgs)
		trailingArgs := ""
		if len(afterDash) > 0 {
			trailingArgs = " " + shellJoinArgs(afterDash)
		}
		systemPromptPath := "/tmp/gh-aw/aw-prompts/system.txt"
		systemPromptSetup := ""
		nativeSkillArgs := ""
		if configuredPrompt {
			systemPromptSetup = `if [ "$GH_AW_SYSTEM_PROMPT_MODE" = lazy ]; then export GH_AW_PI_SYSTEM_PROMPT="${RUNNER_TEMP}/gh-aw/trusted-system-prompt/system-prompt.md"; fi && `
			if nativeSkills {
				systemPromptSetup = `export GH_AW_PI_SYSTEM_PROMPT="/gh-aw-runtime/trusted-system-prompt/system-prompt.md" && `
				if dynamicNativeSkills {
					systemPromptSetup = `GH_AW_PI_NATIVE_SKILL_ARGS=() && if [ "$GH_AW_SYSTEM_PROMPT_MODE" = lazy ]; then ` + systemPromptSetup +
						`GH_AW_PI_NATIVE_SKILL_ARGS=(` + shellJoinArgs(piLazyNativeSkillArgs()) + `); else export GH_AW_PI_SYSTEM_PROMPT="` + systemPromptPath + `"; fi && `
					nativeSkillArgs = ` "${GH_AW_PI_NATIVE_SKILL_ARGS[@]}"`
				}
			}
			systemPromptPath = `"$GH_AW_PI_SYSTEM_PROMPT"`
		}
		piCommand = fmt.Sprintf(
			`%scat /tmp/gh-aw/aw-prompts/user.txt | %s%s %s%s%s --append-system-prompt %s --extension "${RUNNER_TEMP}/gh-aw/actions/pi_provider.cjs" --extension "${RUNNER_TEMP}/gh-aw/actions/pi_steering_extension.cjs" --extension "${RUNNER_TEMP}/gh-aw/actions/pi_tool_policy.cjs" --extension "${RUNNER_TEMP}/gh-aw/actions/pi_subagent_extension.cjs" --extension builtin:mcp --extension builtin:codemode --extension builtin:tool-search%s 2>&1 | tee %s`,
			systemPromptSetup, routingEnv, commandName, shellJoinArgs(beforeDash)+nativeSkillArgs, piWorkflowSkillArgs(workflowData), modelArg, systemPromptPath, trailingArgs, PiStreamingLogFile)
	}
	if !driverConfigured && piSessionSettings(workflowData).Export {
		piCommand += fmt.Sprintf(` && (export GH_AW_AGENT_OUTPUT="%s" && %s "%s/pi_session_export.cjs")`, PiStreamingLogFile, nodeRuntimeResolutionCommand, SetupActionDestinationShell)
	}
	piRuntimeCommand := fmt.Sprintf(`%s "%s/pi_runtime.cjs"`, nodeRuntimeResolutionCommand, SetupActionDestinationShell)
	if nativeSkills && !dynamicNativeSkills {
		piRuntimeCommand = `case "${GH_AW_SYSTEM_PROMPT_MODE:-}" in ` +
			`lazy) GH_AW_PI_WORKFLOW_SKILL_ARGS=$( ` + piRuntimeCommand + ` ) || exit $? ;; ` +
			`*) printf '%s\n' 'Missing validated lazy system prompt mode in sandbox' >&2; exit 1;; esac`
	} else if configuredPrompt {
		eagerSkillArgs := `$(cat ` + path.Join(constants.TmpPiAgentDir, piWorkflowSkillArgsFile) + ` 2>/dev/null) || true`
		piRuntimeCommand = `case "${GH_AW_SYSTEM_PROMPT_MODE:-}" in ` +
			`lazy) GH_AW_PI_WORKFLOW_SKILL_ARGS=$( ` + piRuntimeCommand + ` ) || exit $? ;; ` +
			`eager) ( ` + piRuntimeCommand + ` ) || exit $?; GH_AW_PI_WORKFLOW_SKILL_ARGS=` + eagerSkillArgs + ` ;; ` +
			`*) printf '%s\n' 'Missing validated system prompt mode in sandbox' >&2; exit 1;; esac`
	}
	if piModelsJSONSetup != "" {
		piCommand = piModelsJSONSetup + piRuntimeCommand + " && " + piCommand
	} else {
		piCommand = piRuntimeCommand + " && " + piCommand
	}
	return getWorkspaceCommandPrefixFor(workflowData.EngineConfig()) + "mkdir -p " + constants.TmpSandboxAgentLogsDir + " && " + piCommand
}

func (e *PiEngine) buildPiExecutionCommand(workflowData *EngineRun, logFile, piCommand string, firewallEnabled, modelConfigured bool, profile universalLLMBackendProfile, pins actionPinServices) string {
	if firewallEnabled {
		piCommandWithPath := fmt.Sprintf("%s && %s", GetNpmBinPathSetup(), piCommand)
		if microVMCLIPath := GetMicroVMNpmCLIPathSetup(workflowData); microVMCLIPath != "" {
			piCommandWithPath = fmt.Sprintf("%s && %s", microVMCLIPath, piCommandWithPath)
		}
		if mcpCLIPath := mcpCLIPathSetup(workflowData, false); mcpCLIPath != "" {
			piCommandWithPath = fmt.Sprintf("%s && %s", mcpCLIPath, piCommandWithPath)
		}
		pathSetup := "touch " + AgentStepSummaryPath + "\n" +
			"GH_AW_NODE_BIN=$(command -v node 2>/dev/null || true)\n" +
			"export GH_AW_NODE_BIN"
		return BuildAWFCommand(AWFCommandConfig{
			EngineName:         "pi",
			EngineCommand:      buildShellHarnessCommand("pi", piCommandWithPath),
			LogFile:            logFile,
			Run:                workflowData,
			UsesTTY:            false,
			AllowedDomains:     e.piAllowedDomains(workflowData, modelConfigured, pins),
			PathSetup:          pathSetup,
			ExcludeEnvVarNames: ComputeAWFExcludeEnvVarNamesForRun(workflowData, e.GetSupportedEnvVarKeys()),
			actionPins:         pins,
		})
	}
	// Even without AWF, a Cloud Hypervisor runtime can be configured
	// (e.g. network.firewall: false paired with sandbox.agent.runtime: cloud-hypervisor),
	// so the staged CLI path must still be exported for the microVM to see `pi`.
	if microVMCLIPath := GetMicroVMNpmCLIPathSetup(workflowData); microVMCLIPath != "" {
		piCommand = fmt.Sprintf("%s && %s", microVMCLIPath, piCommand)
	}
	return fmt.Sprintf(`set -o pipefail
printf '%%s' "$(date +%%s%%3N)" > %s
touch %s
(umask 177 && touch %s)
%s 2>&1 | tee -a %s`, AgentCLIStartMsPath, AgentStepSummaryPath, logFile, simpleLaunchArgs(buildShellHarnessCommand("pi", piCommand), pins.launch.bind), logFile)
}

func (e *PiEngine) piAllowedDomains(workflowData *EngineRun, modelConfigured bool, pins actionPinServices) string {
	allowedDomains, ok := workflowData.CachedAllowedDomains()
	if !ok {
		model := ""
		if modelConfigured {
			model = workflowData.Model()
		}
		allowedDomains = mustGetAllowedDomainsForEngineWithModel(constants.PiEngine, model, new(workflowData.Network()), workflowData.EngineVisibleTools(), workflowData.Runtimes().Merged)
	}
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().APITarget != "" {
		allowedDomains = mergeAPITargetDomains(allowedDomains, workflowData.EngineConfig().APITarget)
	}
	return allowedDomains
}

func (e *PiEngine) buildPiExecutionEnv(workflowData *EngineRun, profile universalLLMBackendProfile, backend UniversalLLMBackend, firewallEnabled, modelConfigured, hasModelsJSONSetup bool) map[string]string {
	env := map[string]string{
		"GH_AW_PROMPT":           constants.AwPromptsFile,
		"GH_AW_PI_USER_PROMPT":   constants.TmpGhAwDir + "/aw-prompts/user.txt",
		"GH_AW_PI_SYSTEM_PROMPT": constants.TmpGhAwDir + "/aw-prompts/system.txt",
		"GITHUB_AW":              "true",
		"GITHUB_STEP_SUMMARY":    AgentStepSummaryPath,
		"GITHUB_WORKSPACE":       "${{ github.workspace }}",
		"GH_AW_TIMEOUT_MINUTES":  resolveStepTimeoutValue(workflowData.TimeoutMinutes()),
		"PI_OFFLINE":             "1",
		"PI_CODING_AGENT_DIR":    constants.TmpPiAgentDir,
		"RUNNER_TEMP":            "${{ runner.temp }}",
	}
	injectWorkflowCallNetworkAllowedEnv(env, workflowData)
	applyPiModelEnv(env, workflowData, modelConfigured)
	maps.Copy(env, profile.env)
	if backend == UniversalLLMBackendCopilot {
		delete(env, "OPENAI_API_KEY")
	}
	if hasModelsJSONSetup {
		env["PI_CODING_AGENT_DIR"] = constants.TmpPiAgentDir
		piLog.Printf("Pi: setting PI_CODING_AGENT_DIR for models.json gateway config")
	}
	env["GH_AW_PHASE"] = workflowRunPhase(workflowData)
	env["GH_AW_VERSION"] = workflowData.EmittedVersion()
	if firewallEnabled {
		maps.Copy(env, getGitIdentityEnvVars())
		env["AWF_REFLECT_ENABLED"] = "1"
	}
	if isPiAzureOIDC(workflowData) {
		env["GH_AW_PI_AZURE_OIDC_AUTH"] = "azure"
	}
	maps.Copy(env, workflowData.SafeOutputEnv())
	applyDefaultMaxAICreditsEnvToMap(env, workflowData)
	applyAWFRuntimeAgentTimeoutEnvToMap(env, workflowData)
	applyTraceContextEnvToMap(env)
	applyEngineMaxTurnsEnv(env, workflowData)
	applyEngineCwdEnv(env, workflowData)
	applyHarnessRetryPolicyEnv(env, workflowData)
	e.applyPiConfigEnv(env, workflowData)
	applyEngineAndAgentEnv(env, workflowData, piLog)
	applyChildSessionsEnv(env, e, workflowData)
	applyPiToolPolicyEnv(env, workflowData)
	applyModelRoutingEnv(env, workflowData)
	if systemPromptMode(workflowData.Features()) != "" {
		env["GH_AW_SYSTEM_PROMPT_OPT_IN"] = "true"
	}
	return env
}

func applyPiModelEnv(env map[string]string, workflowData *EngineRun, modelConfigured bool) {
	if modelConfigured {
		env["GH_AW_PI_MODEL"] = workflowData.Model()
		env["GH_AW_PI_NATIVE_PROVIDER"] = piExecutionProvider(workflowData)
	}
}

// PiStreamingLogFile is the path where Pi CLI writes its streaming JSONL event log.
// All Pi tool calls, messages, and metrics are captured here for post-run analysis
// and step summary rendering.
const PiStreamingLogFile = constants.TmpSandboxAgentLogsDir + "pi-streaming.jsonl"

const PiSessionDirectory = constants.TmpGhAwAgentDir + "pi-sessions"

// piWorkflowSkillArgsFile is written by pi_runtime.cjs (pi_workflow_skills.cjs) inside the
// managed agent directory with the bare-mode --skill arguments.
const piWorkflowSkillArgsFile = "workflow-skill-args"

// piValueFlags lists Pi 1.6.0 CLI options and short aliases that unconditionally
// consume the next token as a value (even if it is `--` or starts with `-`).
var piValueFlags = map[string]bool{
	"--provider": true, "--model": true, "--api-key": true,
	"--system-prompt": true, "--append-system-prompt": true,
	"--name": true, "-n": true, "--session": true, "--session-id": true,
	"--fork": true, "--session-dir": true, "--models": true,
	"--tools": true, "-t": true, "--exclude-tools": true, "-xt": true,
	"--thinking": true, "--export": true, "--extension": true, "-e": true,
	"--skill": true, "--prompt-template": true, "--theme": true,
}

func findPiDoubleDash(args []string) int {
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			return i
		}
		if piValueFlags[args[i]] && i+1 < len(args) {
			i++
		}
	}
	return -1
}

func splitPiArgsAtDoubleDash(args []string) (before, after []string) {
	if idx := findPiDoubleDash(args); idx >= 0 {
		return args[:idx], args[idx:]
	}
	return args, nil
}

// stripPiModelFlags removes --model / -m / --provider arguments when pi_models_json.cjs
// supplies the authoritative resolved aw-gateway model via /tmp/gh-aw/pi-model.
func stripPiModelFlags(args []string) []string {
	limit := findPiDoubleDash(args)
	if limit < 0 {
		limit = len(args)
	}
	result := make([]string, 0, len(args))
	for i := 0; i < limit; i++ {
		if (args[i] == "--model" || args[i] == "-m" || args[i] == "--provider") && i+1 < limit {
			i++
			continue
		}
		if strings.HasPrefix(args[i], "--model=") || strings.HasPrefix(args[i], "-m=") || strings.HasPrefix(args[i], "--provider=") {
			continue
		}
		if piValueFlags[args[i]] && i+1 < limit {
			result = append(result, args[i], args[i+1])
			i++
			continue
		}
		result = append(result, args[i])
	}
	if limit < len(args) {
		result = append(result, args[limit:]...)
	}
	return result
}

// filterPiArgs removes redundant Pi CLI flags and prevents fixed model or thinking
// options from overriding a routed selection.
func filterPiArgs(args []string, modelRouting bool) []string {
	limit := findPiDoubleDash(args)
	if limit < 0 {
		limit = len(args)
	}
	filtered := make([]string, 0, len(args))
	for i := 0; i < limit; i++ {
		arg := args[i]
		if arg == "--yolo" || strings.HasPrefix(arg, "--yolo=") {
			piLog.Printf("Pi: dropping redundant arg %q because Pi runs in yolo mode by default", arg)
			continue
		}
		if modelRouting {
			if (arg == "--model" || arg == "-m" || arg == "--thinking" || arg == "--provider") && i+1 < limit {
				piLog.Printf("Pi: dropping routed override %q", arg)
				i++
				continue
			}
			if strings.HasPrefix(arg, "--model=") || strings.HasPrefix(arg, "-m=") || strings.HasPrefix(arg, "--thinking=") || strings.HasPrefix(arg, "--provider=") {
				piLog.Printf("Pi: dropping routed override %q", arg)
				continue
			}
		} else if value, found := strings.CutPrefix(arg, "--thinking="); found {
			// Pi CLI expects the two-token `--thinking <level>` form; `--thinking=<level>` is misparsed.
			filtered = append(filtered, "--thinking", value)
			continue
		}
		if piValueFlags[arg] && i+1 < limit {
			filtered = append(filtered, arg, args[i+1])
			i++
			continue
		}
		filtered = append(filtered, arg)
	}
	if limit < len(args) {
		filtered = append(filtered, args[limit:]...)
	}

	return filtered
}

// buildPiDriverCommand builds the shell command to run a pi engine driver script.
//
// When driverName contains a path separator ('/'), it is treated as a workspace-relative
// custom driver: "${GITHUB_WORKSPACE}/<driverName>".  When it is a bare filename
// (no '/'), it is resolved from the setup-action directory: "${RUNNER_TEMP}/gh-aw/actions/<driverName>".
//
// The driver reads GH_AW_PROMPT and GH_AW_PI_MODEL from the environment and emits
// JSONL compatible with parse_pi_log.cjs to stdout; stderr and stdout are both
// captured by tee to PiStreamingLogFile.
func buildPiDriverCommand(driverName string) string {
	var driverPath string
	if strings.Contains(driverName, "/") {
		// Workspace-relative custom driver: validation ensures no shell metacharacters or
		// path traversal, so embedding directly in a double-quoted shell argument is safe.
		driverPath = `"${GITHUB_WORKSPACE}/` + driverName + `"`
	} else {
		driverPath = fmt.Sprintf(`"%s/%s"`, SetupActionDestinationShell, driverName)
	}

	return fmt.Sprintf(`%s %s 2>&1 | tee %s`, nodeRuntimeResolutionCommand, driverPath, PiStreamingLogFile)
}
