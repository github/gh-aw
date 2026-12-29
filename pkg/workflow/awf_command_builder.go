// This file contains AWF command and argument assembly helpers.

package workflow

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

const copilotAWFSessionStateDir = constants.TmpGhAwDir + "/sandbox/agent/session-state"

var otlpSandboxExcludedEnvVarNames = []string{
	"OTEL_EXPORTER_OTLP_ENDPOINT",
	"OTEL_EXPORTER_OTLP_HEADERS",
	"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
	"OTEL_EXPORTER_OTLP_TRACES_HEADERS",
	"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
	"OTEL_EXPORTER_OTLP_METRICS_HEADERS",
	"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
	"OTEL_EXPORTER_OTLP_LOGS_HEADERS",
	"GH_AW_OTLP_ENDPOINTS",
	"GH_AW_OTLP_ALL_HEADERS",
}

// sandboxedRunStepHostPolicyEnvVarNames contains ambient variables that AWF
// uses to add API endpoints to its network allowlist. Sandboxed run steps must
// not inherit these host policy overrides.
var sandboxedRunStepHostPolicyEnvVarNames = []string{
	"GITHUB_SERVER_URL",
	"GITHUB_API_URL",
	"ENGINE_API_TARGET",
	"COPILOT_API_TARGET",
	"COPILOT_PROVIDER_BASE_URL",
	"OPENAI_API_TARGET",
	"OPENAI_ENDPOINT_OVERRIDE",
	"OPENAI_BASE_URL",
	"OPENAI_BASE_URL_ENV",
	"ANTHROPIC_API_TARGET",
	"ANTHROPIC_BASE_URL",
	"GEMINI_API_TARGET",
	"VERTEX_API_TARGET",
	"FOUNDRY_API_TARGET",
}

// awfHostRuntimeTmpEnvVarNames are host-only temp-dir variables exported by
// install_awf_binary.sh. The private host runtime directory is not writable inside
// the AWF sandbox (whose /tmp is a private tmpfs sharing only /tmp/gh-aw), so the
// agent must fall back to its own /tmp instead of inheriting them via --env-all.
var awfHostRuntimeTmpEnvVarNames = []string{
	"GH_AW_RUNTIME_TMP_DIR",
	"GH_AW_RUNTIME_TMP_ID",
	"TMPDIR",
}

// BuildAWFCommand builds a complete AWF command with all arguments.
// This consolidates the AWF command building logic that was duplicated across
// Copilot, Claude, and Codex engines.
//
// Parameters:
//   - config: AWF command configuration
//
// Returns:
//   - string: Complete AWF command with arguments and wrapped engine command
func BuildAWFCommand(config AWFCommandConfig) string {
	if config.Run != nil && workflowRunPhase(config.Run) == runPhaseDetection {
		// Apply the detector policy after engine-specific domain assembly so
		// custom targets and tool defaults cannot expand the emitted allow-list.
		config.AllowedDomains = threatDetectionAllowedDomains(config.EngineName)
	}
	awfHelpersLog.Printf("Building AWF command for engine: %s", config.EngineName)
	if err := validateAWFCommandConfig(config); err != nil {
		return "echo " + shellEscapeArg(err.Error()) + " >&2; exit 1"
	}
	isArcDind := isArcDindTopology(config.Run)
	awfCommand := GetAWFCommandPrefix(config.Run)
	firewallConfig := getFirewallConfig(config.Run)
	isCloudHypervisor := isCloudHypervisorRuntime(getAgentConfig(config.Run))
	arcDindPrefixProbe, arcDindDockerHostProbe, arcDindDockerHostRef := buildArcDindDockerHostSettings(config, firewallConfig)
	toolCacheMountProbe, toolCacheMountRef := buildToolCacheMountSettings(isCloudHypervisor || isNVXRuntime(getAgentConfig(config.Run)))
	var expandableArgs string
	expandableArgs, arcDindDockerHostProbe = buildExpandableAWFArgs(config, isCloudHypervisor, isArcDind, arcDindDockerHostProbe)
	configFileSetup, err := buildAWFCommandConfigSetup(config)
	if err != nil {
		return "echo " + shellEscapeArg(err.Error()) + " >&2; exit 1"
	}
	if configFileSetup != "" {
		expandableArgs = fmt.Sprintf("--config %q ", awfConfigRuntimePathExpr) + expandableArgs
	}
	if config.detectionTargets != nil {
		for _, binding := range *config.detectionTargets {
			config.ExcludeEnvVarNames = append(config.ExcludeEnvVarNames, binding.Env)
		}
	}
	awfArgs := BuildAWFArgs(config)
	modelsJSONPathExport := buildModelsJSONPathExportScript(isArcDind)
	if canAttemptSelfHostedEnclaves(config.Run) {
		// Enforce the profile even on AWF releases that skip auto-detection for enclaves.
		modelsJSONPathExport += `
awf_runner_args=()
if [[ "${RUNNER_ENVIRONMENT:-}" != github-hosted ]]; then
  awf_runner_args+=(--cloud-hypervisor-self-hosted)
fi`
		expandableArgs += ` "${awf_runner_args[@]}"`
	}
	engineCommand := rewriteEngineCommandForRuntime(config.EngineCommand, isArcDind)
	if systemPromptMode(config.Run.Features()) != "" && config.Run.PromptIsolation() == "awf-docker-files" {
		engineCommand = nodeRuntimeResolutionCommand + ` "${RUNNER_TEMP}/gh-aw/actions/system_prompt_skills.cjs" verify-execution || exit $?; ` + engineCommand
	}
	if isNVXRuntime(getAgentConfig(config.Run)) {
		engineCommand = rewriteNVXEngineCommand(engineCommand)
		modelsJSONPathExport += "\n" + buildNVXAssetSetup()
	}
	if !awfSupportsExcludeEnv(firewallConfig) {
		// Older AWF needs the host environment itself, but must not pass these paths to the engine.
		engineCommand = "unset TMPDIR GH_AW_RUNTIME_TMP_DIR GH_AW_RUNTIME_TMP_ID; " + engineCommand
	}
	shellWrappedCommand := config.actionPins.launch.wrapCommand(engineCommand)
	preCreateLog := fmt.Sprintf("(umask 177 && touch %s)", shellEscapeArg(config.LogFile))
	if config.ProtectLogCapture {
		preCreateLog = ""
	}
	writeAgentCLIStartMs := "printf '%s' \"$(date +%s%3N)\" > " + shellEscapeArg(AgentCLIStartMsPath)
	command := buildAWFCommandScript(buildAWFCommandScriptInput{
		writeAgentCLIStartMs:   writeAgentCLIStartMs,
		pathSetup:              config.PathSetup,
		preCreateLog:           preCreateLog,
		configFileSetup:        configFileSetup,
		modelsJSONPathExport:   modelsJSONPathExport,
		arcDindDockerHostProbe: arcDindDockerHostProbe,
		arcDindPrefixProbe:     arcDindPrefixProbe,
		toolCacheMountProbe:    toolCacheMountProbe,
		awfCommand:             awfCommand,
		expandableArgs:         expandableArgs,
		toolCacheMountRef:      toolCacheMountRef,
		arcDindDockerHostRef:   arcDindDockerHostRef,
		awfArgs:                awfArgs,
		values:                 config.actionPins.launch,
		shellWrappedCommand:    shellWrappedCommand,
		logFile:                config.LogFile,
		protectLogCapture:      config.ProtectLogCapture,
		engineName:             config.EngineName,
		streamOutput:           config.StreamOutput,
		retryStartupFailures:   config.RetryStartupFailures || usesBuiltInEngineHarness(config.EngineName, config.EngineCommand),
	})

	awfHelpersLog.Print("Successfully built AWF command")
	if config.Run != nil {
		if server := config.Run.Enclaves().Server(); server != nil && server.Runtime == "docker" && !isArcDindTopology(config.Run) {
			command = `if [ ! -x /usr/bin/busybox ] || ! /usr/bin/busybox true || ! command -v readelf >/dev/null 2>&1 || ! readelf -l /usr/bin/busybox >/dev/null 2>&1 || readelf -l /usr/bin/busybox | grep -q INTERP; then
  echo "Docker server enclaves require executable static /usr/bin/busybox and readelf on the runner; install busybox-static and binutils, and verify BusyBox on the Docker daemon host" >&2
  exit 1
fi
` + command
		}
	}
	return prependHostGitHubTokenCheck(command, config.Run)
}

func buildAWFCommandConfigSetup(config AWFCommandConfig) (string, error) {
	config.actionPins.inlineRouting = config.routingDecision()
	awfConfigJSON, err := BuildAWFConfigJSON(config)
	if err != nil {
		if config.Run != nil && config.Run.ModelPolicy().AdaptiveSetting.Enabled {
			return "", fmt.Errorf("adaptive routing requires an AWF config: %w", err)
		}
		if enclavesEnabled(config.Run) || len(connectorAzureReaderSecrets(config.Run)) > 0 {
			return "", err
		}
		awfHelpersLog.Printf("Warning: failed to build AWF config JSON: %v", err)
		return "", nil
	}
	awfHelpersLog.Print("Using AWF config file (--config flag)")
	if isModelRoutingRuntimeGuarded(config.Run) {
		return buildGuardedAWFConfigFileSetup(config, awfConfigJSON), nil
	}
	return buildAWFConfigFileSetup(config, awfConfigJSON), nil
}

func validateAWFCommandConfig(config AWFCommandConfig) error {
	if err := validateHostGitHubTokenConfig(config.Run); err != nil {
		return err
	}
	if isNVXRuntime(getAgentConfig(config.Run)) {
		if err := validateNVXRuntimeConfig(config.Run, getAgentConfig(config.Run)); err != nil {
			return fmt.Errorf("NVX configuration is invalid: %w", err)
		}
	}
	if !config.ProtectLogCapture {
		return nil
	}
	if config.UsesTTY {
		return errors.New("protected-session-capture does not support TTY mode")
	}
	return validateNativeSessionCapture(config.Run)
}

func usesBuiltInEngineHarness(engineName, engineCommand string) bool {
	harness := builtinEnginePolicies[engineName].harness
	return harness != "" && strings.Contains(engineCommand, harness)
}

func buildExpandableAWFArgs(config AWFCommandConfig, isCloudHypervisor, isArcDind bool, arcDindDockerHostProbe string) (string, string) {
	ghAwDir := constants.GhAwRootDirShell
	expandableArgs := `--container-workdir "${GITHUB_WORKSPACE}"`
	if isNVXRuntime(getAgentConfig(config.Run)) {
		agentConfig := getAgentConfig(config.Run)
		if agentConfig != nil {
			nvx := effectiveNVXConfig(agentConfig.NVX)
			expandableArgs = "--container-workdir " + shellEscapeArg(nvx.ContainerWorkDir)
		}
	} else if !isCloudHypervisor {
		expandableArgs += fmt.Sprintf(` --mount "%s:%s:ro" --mount "%s:/host%s:ro"`, ghAwDir, ghAwDir, ghAwDir, ghAwDir)
	}
	if systemPromptMode(config.Run.Features()) != "" {
		if isolation := config.Run.PromptIsolation(); isolation == "awf-docker-files" || isolation == piLazyNativeSkillsIsolation {
			// A stable read-only alias keeps activation routes valid across runner paths.
			expandableArgs += fmt.Sprintf(` --mount "%s:/gh-aw-runtime:ro"`, ghAwDir)
		}
	}
	expandableArgs, arcDindDockerHostProbe = appendArcDindMountSettings(expandableArgs, arcDindDockerHostProbe, isArcDind)
	if config.Run != nil && config.Run.HostPublishesDetectorCandidate() {
		expandableArgs += ` --mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:ro"`
	} else if isArcDind {
		expandableArgs += ` --mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:rw"`
	}
	if isArcDind && config.Run != nil && config.Run.EngineConfig() != nil && config.Run.EngineConfig().CopilotSDK {
		var probe, mounts strings.Builder
		probe.WriteString(arcDindDockerHostProbe)
		mounts.WriteString(expandableArgs)
		for _, dir := range []string{"base/copilot-agents", activationSymlinkAgentDir, activationSymlinkSkillDir} {
			source := path.Join(awfArcDindRootPathExpr, dir)
			fmt.Fprintf(&probe, "\nrm -rf \"%s\" && mkdir -p \"%s\" || exit 1\nif [ -d \"/tmp/gh-aw/%s\" ]; then cp -a \"/tmp/gh-aw/%s/.\" \"%s/\" || exit 1; fi", source, source, dir, dir, source) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			fmt.Fprintf(&mounts, ` --mount "%s:/tmp/gh-aw/%s:ro"`, source, dir)                                                                                                                      //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
		arcDindDockerHostProbe, expandableArgs = probe.String(), mounts.String()
	}
	if usesArcDindDetectionMount(config.Run) {
		detectionDir := rewriteArcDindPath(constants.ThreatDetectionDir)
		expandableArgs += fmt.Sprintf(` --mount "%s:%s:rw"`, detectionDir, detectionDir)
	}
	if config.Run != nil && config.Run.HostPublishesDetectorCandidate() {
		expandableArgs += ` --mount "` + detectorCandidateDir + `:` + detectorCandidateDir + `:rw"`
	}
	if !isCloudHypervisor && !isNVXRuntime(getAgentConfig(config.Run)) && config.Run != nil && config.Run.StageSafeOutputArtifacts() {
		stagingDir := SafeOutputsUploadArtifactsDir
		expandableArgs += fmt.Sprintf(` --mount "%s:%s:rw"`, stagingDir, stagingDir)
		awfHelpersLog.Print("Added read-write mount for upload_artifact staging directory")
	}
	return appendExpandableServiceAndHypervisorArgs(config, isCloudHypervisor, expandableArgs), arcDindDockerHostProbe
}

func appendExpandableServiceAndHypervisorArgs(config AWFCommandConfig, isCloudHypervisor bool, expandableArgs string) string {
	if config.Run != nil && config.Run.ServicePortExpressions() != "" && isLegacySecurityRuntime(getAgentConfig(config.Run)) {
		ports := config.Run.ServicePortExpressions()
		if values := config.actionPins.launch; values != nil {
			ports = conditions.ExpressionPattern.ReplaceAllStringFunc(ports, values.bind)
		}
		expandableArgs += fmt.Sprintf(` --allow-host-service-ports "%s"`, ports)
		awfHelpersLog.Printf("Added --allow-host-service-ports with %s", config.Run.ServicePortExpressions())
	} else if config.Run != nil && config.Run.ServicePortExpressions() != "" {
		awfHelpersLog.Printf("Skipping --allow-host-service-ports: requires sandbox.agent.runtime: %s", AgentRuntimeDockerSudoIptables)
	}
	if awfRuntimeAgentTimeoutExpression(config.Run) != "" {
		expandableArgs += fmt.Sprintf(` ${%s:+--agent-timeout "$%s"}`, awfRuntimeAgentTimeoutVarName, awfRuntimeAgentTimeoutVarName)
		awfHelpersLog.Printf("Added --agent-timeout from %s for an expression step timeout", awfRuntimeAgentTimeoutVarName)
	}
	if isCloudHypervisor {
		expandableArgs += ` --cloud-hypervisor-binary "${GH_AW_CLOUD_HYPERVISOR_BINARY}"` +
			` --cloud-hypervisor-kernel "${GH_AW_CLOUD_HYPERVISOR_KERNEL}"` +
			` --cloud-hypervisor-rootfs "${GH_AW_CLOUD_HYPERVISOR_ROOTFS}"` +
			` --cloud-hypervisor-supervisor "${GH_AW_CLOUD_HYPERVISOR_SUPERVISOR}"` +
			` --cloud-hypervisor-artifact-manifest "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST}"` +
			` --cloud-hypervisor-artifact-manifest-bundle "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST_BUNDLE}"` +
			` --cloud-hypervisor-artifact-release-tag "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_RELEASE_TAG}"`
	}
	if isNVXRuntime(getAgentConfig(config.Run)) {
		expandableArgs += ` --nvx-layer "${GH_AW_NVX_LAYER}"` +
			` --nvx-openvmm "${GH_AW_NVX_OPENVMM}"` +
			` --nvx-kernel "${GH_AW_NVX_KERNEL}"` +
			` --nvx-initramfs "${GH_AW_NVX_INITRAMFS}"` +
			` --nvx-artifact-manifest "${GH_AW_NVX_ARTIFACT_MANIFEST}"` +
			` --nvx-artifact-manifest-bundle "${GH_AW_NVX_ARTIFACT_MANIFEST_BUNDLE}"`
	}
	return expandableArgs
}

func rewriteEngineCommandForRuntime(engineCommand string, isArcDind bool) string {
	if !isArcDind {
		return engineCommand
	}
	return rewriteArcDindEngineCommand(engineCommand)
}

func buildArcDindDockerHostSettings(config AWFCommandConfig, firewallConfig *FirewallConfig) (string, string, string) {
	arcDindPrefixProbe := ""
	arcDindDockerHostProbe := fmt.Sprintf(`%s=""
if [[ "${DOCKER_HOST:-}" =~ %s ]]; then
  %s="${DOCKER_HOST}"
fi`,
		awfDockerHostVarName,
		awfArcDindDockerHostRegex,
		awfDockerHostVarName,
	)
	arcDindDockerHostRef := fmt.Sprintf("${%s:+--docker-host \"$%s\"}", awfDockerHostVarName, awfDockerHostVarName)
	if awfSupportsDockerHostPathPrefix(firewallConfig) && awfSupportsChrootConfig(firewallConfig) {
		if config.Run != nil && workflowRunPhase(config.Run) == runPhaseDetection {
			arcDindPrefixProbe = buildArcDindChrootConfigPatchBodyBash()
		} else {
			arcDindPrefixProbe = buildArcDindChrootConfigPatchBody()
		}
		if !isArcDindTopology(config.Run) {
			arcDindPrefixProbe = fmt.Sprintf(`if [[ "${DOCKER_HOST:-}" =~ %s ]]; then
%s
fi`,
				awfArcDindDockerHostRegex,
				arcDindPrefixProbe)
		}
	}
	return arcDindPrefixProbe, arcDindDockerHostProbe, arcDindDockerHostRef
}

func buildToolCacheMountSettings(isCloudHypervisor bool) (string, string) {
	toolCacheMountProbe := fmt.Sprintf(`%s=""
GH_AW_TOOL_CACHE="${RUNNER_TOOL_CACHE:?RUNNER_TOOL_CACHE must be set}"
if [ -d "$GH_AW_TOOL_CACHE" ]; then
  if [[ "$GH_AW_TOOL_CACHE" != /opt/* ]]; then
    %s="$GH_AW_TOOL_CACHE:$GH_AW_TOOL_CACHE:ro"
  fi
fi`,
		awfToolCacheMountVarName,
		awfToolCacheMountVarName,
	)
	toolCacheMountRef := fmt.Sprintf("${%s:+--mount \"$%s\"}", awfToolCacheMountVarName, awfToolCacheMountVarName)
	if isCloudHypervisor {
		return "", ""
	}
	return toolCacheMountProbe, toolCacheMountRef
}

func appendArcDindMountSettings(expandableArgs, arcDindDockerHostProbe string, isArcDind bool) (string, string) {
	if !isArcDind {
		return expandableArgs, arcDindDockerHostProbe
	}
	expandableArgs += fmt.Sprintf(
		` --mount "%s:%s:rw" --mount "%s:%s:rw"`,
		awfArcDindHomePathExpr, awfArcDindHomePathExpr,
		awfArcDindRootPathExpr+"/sandbox/agent", awfArcDindRootPathExpr+"/sandbox/agent",
	)
	// AWF v0.29.30 protects executable roots under .docker and .local; missing children
	// make the entire HOME bind read-only. Other environment-dependent roots may also apply.
	// https://github.com/github/gh-aw-firewall/blob/v0.29.30/src/services/agent-volumes/host-executables.ts
	arcDindDockerHostProbe += fmt.Sprintf("\nmkdir -p \"%s\" \"%s\" \"%s\" || exit 1",
		awfArcDindHomePathExpr+"/.docker",
		awfArcDindHomePathExpr+"/.local",
		awfArcDindRootPathExpr+"/sandbox/agent",
	)
	arcDindDockerHostProbe += fmt.Sprintf("\nif [ -d /tmp/gh-aw/aw-prompts ]; then cp -a /tmp/gh-aw/aw-prompts \"%s/aw-prompts\"; fi",
		awfArcDindRootPathExpr,
	)
	return expandableArgs, arcDindDockerHostProbe
}

func buildAWFConfigFileSetup(config AWFCommandConfig, awfConfigJSON string) string {
	maxAICreditsExportLine, updatedAWFConfigJSON := buildMaxAICreditsExport(config, awfConfigJSON)
	printfArg := config.actionPins.launch.configArg(updatedAWFConfigJSON, maxAICreditsExportLine != "")
	return finishAWFConfigFileSetup(config, maxAICreditsExportLine, buildConfigFilePrintfLine(printfArg))
}

// buildGuardedAWFConfigFileSetup writes the routed AWF config when the activation
// job selected routing for this run (GH_AW_MODEL_ROUTING=1), and otherwise the
// non-routed config, so AWF never starts the router for a bypassed run.
func buildGuardedAWFConfigFileSetup(config AWFCommandConfig, routedJSON string) string {
	plainConfig := config
	plainConfig.Run = config.Run.WithoutRouting()
	plainConfig.actionPins.inlineRouting = nil
	plainJSON, err := BuildAWFConfigJSON(plainConfig)
	if err != nil {
		awfHelpersLog.Printf("Warning: failed to build non-routed AWF config JSON: %v", err)
		return buildAWFConfigFileSetup(config, routedJSON)
	}
	maxAICreditsExportLine, updatedRoutedJSON := buildMaxAICreditsExport(config, routedJSON)
	_, updatedPlainJSON := buildMaxAICreditsExport(plainConfig, plainJSON)
	hasExport := maxAICreditsExportLine != ""
	routedLines := []string{`if [ "${GH_AW_MODEL_ROUTING:-}" = "1" ]; then`}
	if isModelRoutingDynamic(config.Run) {
		updatedRoutedJSON = injectDynamicModelRoutingMode(updatedRoutedJSON)
		routedLines = append(routedLines, dynamicModelRoutingModeCheck())
	}
	printfLines := strings.Join(append(routedLines,
		buildConfigFilePrintfLine(config.actionPins.launch.configArg(updatedRoutedJSON, hasExport)),
		"else",
		buildConfigFilePrintfLine(config.actionPins.launch.configArg(updatedPlainJSON, hasExport)),
		"fi",
	), "\n")
	return finishAWFConfigFileSetup(config, maxAICreditsExportLine, printfLines)
}

func finishAWFConfigFileSetup(config AWFCommandConfig, maxAICreditsExportLine, configFileSetup string) string {
	if maxAICreditsExportLine != "" {
		configFileSetup = maxAICreditsExportLine + "\n" + configFileSetup
	}
	if routing := config.routingDecision(); !routing.Explicit && routing.Staged() {
		configFileSetup += "\n" + fmt.Sprintf(`if [ ! -f "%s" ]; then
  ( %s "${RUNNER_TEMP}/gh-aw/actions/stage_routing_subagents.cjs" --drop-unstaged-auto "%s" ) || exit $?
fi`, awfRoutingSubagentsRuntimePathExpr, nodeRuntimeResolutionCommand, awfConfigRuntimePathExpr)
	}
	if shouldUseWorkflowCallNetworkAllowedInput(config.Run) {
		updateScript, updateErr := buildWorkflowCallNetworkAllowedUpdateScript()
		if updateErr != nil {
			awfHelpersLog.Printf("Warning: failed to build workflow_call network_allowed updater: %v", updateErr)
		} else {
			configFileSetup += "\n" + updateScript
		}
	}
	if mkdirScript := buildCloudHypervisorFilesystemMkdirScript(config.Run); mkdirScript != "" {
		configFileSetup = mkdirScript + "\n" + configFileSetup
	}
	if config.Run != nil && config.Run.ModelPolicy().AdaptiveSetting.Enabled {
		// Patch adaptiveSummaryFile from the prepare step's verified safe path, or strip it
		// when no safe summary was written so AWF's stageRoutingConversation never fails.
		// Use a checked-in helper rather than inline `node -e` code that rewrites the config file:
		// runner-guard reported RGS-018 on every agent step that carried the inline snippet.
		// Unset GH_AW_ROUTING_SUMMARY_FILE immediately afterward so --env-all never forwards
		// this host-only path into the sandboxed agent guest.
		configFileSetup += "\n" + `node "${RUNNER_TEMP}/gh-aw/actions/patch_awf_routing_summary.cjs" "${RUNNER_TEMP}/gh-aw/awf-config.json"` + "\nunset GH_AW_ROUTING_SUMMARY_FILE"
	}
	if secrets := connectorAzureReaderSecrets(config.Run); len(secrets) > 0 {
		var names []string
		for i := range secrets {
			names = append(names, shellEscapeArg(connectorAzurePrivateDirEnv(i)))
		}
		configFileSetup += "\nnode -e " + shellEscapeArg(`const fs = require("node:fs"); const path = require("node:path"); const file = process.argv[1]; const dirs = process.argv.slice(2).map(name => process.env[name]); if (process.platform !== "linux" || dirs.some(dir => !dir || !path.isAbsolute(dir) || !fs.lstatSync(dir).isDirectory() || !fs.lstatSync(path.join(dir, "token.sock")).isSocket()) || new Set(dirs).size !== dirs.length) throw new Error("Invalid private connector socket directory"); const config = JSON.parse(fs.readFileSync(file, "utf8")); config.filesystem ??= {}; config.filesystem.privateHostSocketDirs = dirs; fs.writeFileSync(file, JSON.stringify(config));`) + fmt.Sprintf(" %q ", awfConfigRuntimePathExpr) + strings.Join(names, " ") + " || exit 1"
	}
	if config.detectionTargets != nil && len(*config.detectionTargets) > 0 {
		configFileSetup += "\n" + buildDetectionTargetConfigPatch(*config.detectionTargets)
	}
	return configFileSetup + fmt.Sprintf("\ncp %q %s", awfConfigRuntimePathExpr, constants.AWFConfigFilePath)
}

// buildCloudHypervisorFilesystemMkdirScript returns a shell command that creates, on the
// host, every directory backing a filesystem.allowWrite entry emitted for the Cloud
// Hypervisor runtime. The AWF planner requires every allowWrite path to already exist on
// the host before AWF starts and fails closed otherwise (e.g. ".awf-home" is not
// auto-created by the Cloud Hypervisor backend the way it is for other runtimes).
// When creating HOME, it also installs a checkout-local Git exclusion for tool state.
// Returns an empty string when the Cloud Hypervisor filesystem.allowWrite section is not being
// emitted, or when there is nothing to create.
func buildCloudHypervisorFilesystemMkdirScript(workflowData *EngineRun) string {
	if !awfEmitsFilesystemAllowWrite(workflowData, getFirewallConfig(workflowData)) {
		return ""
	}
	agentConfig := getAgentConfig(workflowData)
	if agentConfig == nil || agentConfig.Config == nil || agentConfig.Config.Filesystem == nil {
		return ""
	}

	seen := make(map[string]struct{})
	var targets []string
	for _, guestPath := range agentConfig.Config.Filesystem.AllowWrite {
		hostPath, needsMkdir := cloudHypervisorAllowWriteHostMkdirTarget(guestPath)
		if !needsMkdir {
			continue
		}
		if _, ok := seen[hostPath]; ok {
			continue
		}
		seen[hostPath] = struct{}{}
		targets = append(targets, hostPath)
	}
	if len(targets) == 0 {
		return ""
	}
	slices.Sort(targets)
	quoted := make([]string, 0, len(targets))
	for _, target := range targets {
		quoted = append(quoted, shellEscapeArgWithVarsPreserved(target, "GITHUB_WORKSPACE"))
	}
	script := "mkdir -p " + strings.Join(quoted, " ")
	homeTarget, _ := cloudHypervisorAllowWriteHostMkdirTarget(cloudHypervisorAwfHomeWritePath)
	if _, createsHome := seen[homeTarget]; createsHome {
		script += `
if GH_AW_GIT_EXCLUDE="$(git -C "${GITHUB_WORKSPACE}" rev-parse --path-format=absolute --git-path info/exclude 2>/dev/null)"; then
  mkdir -p "$(dirname "$GH_AW_GIT_EXCLUDE")"
  if ! grep -qxF -- '/.awf-home/' "$GH_AW_GIT_EXCLUDE" 2>/dev/null; then
    printf '\n%s\n' '/.awf-home/' >> "$GH_AW_GIT_EXCLUDE"
  fi
fi`
	}
	return script
}

// cloudHypervisorAllowWriteHostMkdirTarget maps a filesystem.allowWrite guest path to the
// host-side directory that must exist before AWF starts under the Cloud Hypervisor
// runtime. The workspace root itself always exists (it is checked out by actions/checkout)
// and does not need to be created.
func cloudHypervisorAllowWriteHostMkdirTarget(guestPath string) (hostPath string, needsMkdir bool) {
	if guestPath == cloudHypervisorWorkspaceWritePath {
		return "", false
	}
	if rel, ok := strings.CutPrefix(guestPath, cloudHypervisorWorkspaceWritePath+"/"); ok {
		return "${GITHUB_WORKSPACE}/" + rel, true
	}
	// Paths outside /workspace (e.g. /tmp/gh-aw/agent) use the same path on the host and
	// in the guest under Cloud Hypervisor's virtiofs exports.
	return guestPath, true
}

func buildMaxAICreditsExport(config AWFCommandConfig, awfConfigJSON string) (string, string) {
	defaultMaxAICredits := strconv.FormatInt(constants.DefaultMaxAICredits, 10)
	hasNumericBudget := false
	if config.Run != nil {
		switch {
		case workflowRunPhase(config.Run) == runPhaseEvals:
			defaultMaxAICredits = strconv.FormatInt(constants.DefaultDetectionMaxAICredits, 10)
		case workflowRunPhase(config.Run) == runPhaseDetection:
			defaultMaxAICredits = strconv.FormatInt(constants.DefaultDetectionMaxAICredits, 10)
		}
		if numeric := config.Run.Budgets().MaxAICredits.Numeric; numeric != 0 {
			defaultMaxAICredits = strconv.FormatInt(numeric, 10)
			hasNumericBudget = true
		}
	}
	awfConfigJSON = injectMaxAICreditsExpression(awfConfigJSON, fmt.Sprintf("${%s}", awfMaxAICreditsVarName))
	awfHelpersLog.Printf("Injected maxAiCredits local var reference into AWF config JSON")
	assignment := fmt.Sprintf(`%s="${%s:-%s}"`, awfMaxAICreditsVarName, awfMaxAICreditsVarName, defaultMaxAICredits)
	if hasNumericBudget {
		assignment = fmt.Sprintf(`%s="%s"`, awfMaxAICreditsVarName, defaultMaxAICredits)
	}
	requirePrimary := ""
	if config.Run != nil && workflowRunPhase(config.Run) != runPhaseDetection && workflowRunPhase(config.Run) != runPhaseEvals {
		requirePrimary = `if [[ "${GH_AW_ADMISSION_RESULT:-}" == "admitted" && -z "${GH_AW_ADMISSION_MAX_AI_CREDITS:-}" ]]; then
  echo "ERR_ADMISSION: Missing required runtime admission allowance." >&2
  exit 1
fi
`
	}
	return fmt.Sprintf(`%s
if [[ ! "$%s" =~ ^(-1|[0-9]+)$ ]]; then
  %s="%s"
fi
%s
if [[ "${GH_AW_ADMISSION_RESULT:-}" == "admitted" && -n "${GH_AW_ADMISSION_MAX_AI_CREDITS:-}" ]]; then
  if [[ ! "$GH_AW_ADMISSION_MAX_AI_CREDITS" =~ ^[1-9][0-9]{0,9}$ ]] || (( GH_AW_ADMISSION_MAX_AI_CREDITS > 2147483647 )); then
    echo "ERR_ADMISSION: Invalid runtime admission allowance." >&2
    exit 1
  fi
  GH_AW_MAX_AI_CREDITS="$GH_AW_ADMISSION_MAX_AI_CREDITS"
  echo "Admission allowance applied (value withheld)."
else
  echo "No component admission allowance; retaining existing budget policy (value withheld)."
fi
unset GH_AW_ADMISSION_RESULT GH_AW_ADMISSION_MAX_AI_CREDITS`, assignment, awfMaxAICreditsVarName, awfMaxAICreditsVarName, defaultMaxAICredits, requirePrimary), awfConfigJSON
}

func buildAWFConfigPrintfArg(awfConfigJSON string, hasMaxAICreditsExport bool) string {
	return (*launchValues)(nil).configArg(awfConfigJSON, hasMaxAICreditsExport)
}

func (v *launchValues) configArg(awfConfigJSON string, hasMaxAICreditsExport bool) string {
	preservedVars := make([]string, 0, 2)
	if v != nil {
		awfConfigJSON, preservedVars = v.interpolate(awfConfigJSON)
	}
	if hasMaxAICreditsExport {
		preservedVars = append(preservedVars, awfMaxAICreditsVarName)
	}
	if strings.Contains(awfConfigJSON, "${RUNNER_TEMP}") {
		preservedVars = append(preservedVars, "RUNNER_TEMP")
	}
	for _, name := range []string{
		modelRoutingModeEnvVar,
		"GH_AW_CLOUD_HYPERVISOR_BINARY",
		"GH_AW_CLOUD_HYPERVISOR_KERNEL",
		"GH_AW_CLOUD_HYPERVISOR_ROOTFS",
		"GH_AW_CLOUD_HYPERVISOR_SUPERVISOR",
		"GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST",
		"GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST_BUNDLE",
		"GH_AW_CLOUD_HYPERVISOR_ARTIFACT_RELEASE_TAG",
		"GH_AW_NVX_LAYER",
		"GH_AW_NVX_OPENVMM",
		"GH_AW_NVX_KERNEL",
		"GH_AW_NVX_INITRAMFS",
		"GH_AW_NVX_ARTIFACT_MANIFEST",
		"GH_AW_NVX_ARTIFACT_MANIFEST_BUNDLE",
	} {
		if strings.Contains(awfConfigJSON, "${"+name+"}") {
			preservedVars = append(preservedVars, name)
		}
	}
	if len(preservedVars) > 0 {
		return shellEscapeArgWithVarsPreserved(awfConfigJSON, preservedVars...)
	}
	return shellEscapeArg(awfConfigJSON)
}

func buildConfigFilePrintfLine(printfArg string) string {
	printfLine := "printf '%%s\\n' %s > %q"
	if strings.HasPrefix(printfArg, "'") {
		printfLine = "# shellcheck disable=SC2016\nprintf '%%s\\n' %s > %q"
	}
	return fmt.Sprintf(printfLine, printfArg, awfConfigRuntimePathExpr)
}

type buildAWFCommandScriptInput struct {
	writeAgentCLIStartMs   string
	pathSetup              string
	preCreateLog           string
	configFileSetup        string
	modelsJSONPathExport   string
	arcDindDockerHostProbe string
	arcDindPrefixProbe     string
	toolCacheMountProbe    string
	awfCommand             string
	expandableArgs         string
	toolCacheMountRef      string
	arcDindDockerHostRef   string
	awfArgs                []string
	values                 *launchValues
	shellWrappedCommand    string
	logFile                string
	protectLogCapture      bool
	engineName             string
	retryStartupFailures   bool
	streamOutput           bool
}

func buildAWFCommandScript(input buildAWFCommandScriptInput) string {
	lines := []string{
		"set -o pipefail",
		input.writeAgentCLIStartMs,
	}
	if input.pathSetup != "" {
		lines = append(lines, input.pathSetup)
	}
	lines = append(lines, input.preCreateLog)
	if input.configFileSetup != "" {
		lines = append(lines, input.configFileSetup)
	}
	lines = append(
		lines,
		input.modelsJSONPathExport,
		input.arcDindDockerHostProbe,
		input.arcDindPrefixProbe,
		input.toolCacheMountProbe,
		awfShellcheckDirective,
		buildAWFInvocationCommand(input),
	)
	return strings.Join(lines, "\n")
}

func buildAWFInvocationCommand(input buildAWFCommandScriptInput) string {
	engineName := input.engineName
	if engineName == "" {
		engineName = "agent"
	}
	safeEngineName := safeAWFTempFileNamePart(engineName)
	harnessMarker := shellEscapeArg(fmt.Sprintf("[%s-harness]", engineName))
	captureArgs := ""
	if input.protectLogCapture {
		captureArgs = ` --work-dir "${RUNNER_TEMP:?RUNNER_TEMP must be set}/gh-aw-awf-${GH_AW_PROTECTED_CAPTURE_ID:?GH_AW_PROTECTED_CAPTURE_ID must be set}" --capture-command-output "${RUNNER_TEMP}/gh-aw-protected-capture-${GH_AW_PROTECTED_CAPTURE_ID}"`
	}
	args := make([]string, len(input.awfArgs))
	for i, arg := range input.awfArgs {
		args[i] = input.values.argument(arg)
	}
	command := fmt.Sprintf(`%s %s %s %s %s%s \
  -- %s`,
		input.awfCommand,
		input.expandableArgs,
		input.toolCacheMountRef,
		input.arcDindDockerHostRef,
		strings.Join(args, " "),
		captureArgs,
		input.shellWrappedCommand,
	)
	if input.protectLogCapture {
		// AWF owns directory isolation, bounded capture and its internal attempts.
		return command
	}
	if input.streamOutput {
		return fmt.Sprintf(`bash "${RUNNER_TEMP}/gh-aw/actions/run_awf_with_startup_retries.sh" --stream-only %s %s \
  %s`, shellEscapeArg(engineName), shellEscapeArg(input.logFile), command)
	}
	if !input.retryStartupFailures {
		return fmt.Sprintf("%s 2>&1 | tee -a %s", command, shellEscapeArg(input.logFile))
	}

	return fmt.Sprintf(`GH_AW_AWF_ENGINE_NAME=%s \
GH_AW_AWF_HARNESS_MARKER=%s \
GH_AW_AWF_LOG_FILE=%s \
GH_AW_AWF_ATTEMPT_LOG_NAME=%s \
bash "${RUNNER_TEMP}/gh-aw/actions/run_awf_with_startup_retries.sh" -- \
  %s`,
		shellEscapeArg(engineName),
		harnessMarker,
		shellEscapeArg(input.logFile),
		shellEscapeArg(safeEngineName),
		command,
	)
}

func safeAWFTempFileNamePart(value string) string {
	if value == "" {
		return "agent"
	}
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, value)
}

// BuildAWFArgs constructs common AWF arguments from configuration.
// This extracts the shared AWF argument building logic from engine implementations.
//
// The following flags are expressed in the generated JSON config file written by
// BuildAWFCommand and are therefore not emitted here:
//   - --allow-domains / --block-domains   → network.allowDomains / network.blockDomains
//   - --image-tag                         → container.imageTag
//   - --openai-api-target                 → apiProxy.targets.openai.host
//   - --anthropic-api-target              → apiProxy.targets.anthropic.host
//   - --copilot-api-target                → apiProxy.targets.copilot.host
//   - --gemini-api-target                 → apiProxy.targets.gemini.host
//
// Note: --enable-api-proxy is deprecated in AWF v0.27.32+ (API proxy is always on).
// The apiProxy.enabled field is still emitted in the config file for backward compat.
//
// Parameters:
//   - config: AWF command configuration
//
// Returns:
//   - []string: List of AWF arguments (safe args only; expandable-var args like
//     --container-workdir and --mount are handled by BuildAWFCommand)
func BuildAWFArgs(config AWFCommandConfig) []string {
	awfHelpersLog.Printf("Building AWF args for engine: %s", config.EngineName)
	firewallConfig := getFirewallConfig(config.Run)
	agentConfig := getAgentConfig(config.Run)
	awfArgs := appendTTYAndContainerRuntimeArgs(config, firewallConfig)
	awfArgs = appendEnvAndMountArgs(config, firewallConfig, agentConfig, awfArgs)
	awfArgs = appendLogAndLegacySecurityArgs(config, firewallConfig, agentConfig, awfArgs)
	awfArgs = appendCopilotSessionStateArgs(config, firewallConfig, awfArgs)
	awfArgs = append(awfArgs, "--skip-pull")
	awfHelpersLog.Print("Using --skip-pull since images are pre-downloaded")
	awfArgs = appendCliProxyArgs(config, firewallConfig, awfArgs)
	awfArgs = appendAPIBasePathArgs(config, awfArgs)
	awfArgs = appendCustomAWFArgs(firewallConfig, agentConfig, awfArgs)
	awfHelpersLog.Printf("Built %d AWF arguments", len(awfArgs))
	return awfArgs
}

func appendCopilotSessionStateArgs(config AWFCommandConfig, firewallConfig *FirewallConfig, awfArgs []string) []string {
	runtimeID := config.EngineRuntimeID
	if runtimeID == "" {
		runtimeID = config.EngineName
	}
	if runtimeID != "copilot" {
		return awfArgs
	}
	if !awfSupportsSessionStateDir(firewallConfig) {
		awfHelpersLog.Printf("Skipping --session-state-dir: AWF version %q is older than minimum %s", getAWFImageTag(firewallConfig), constants.AWFSessionStateDirMinVersion)
		return awfArgs
	}
	awfHelpersLog.Printf("Added --session-state-dir %s for Copilot session artifacts", copilotAWFSessionStateDir)
	return append(awfArgs, "--session-state-dir", copilotAWFSessionStateDir)
}

func appendTTYAndContainerRuntimeArgs(config AWFCommandConfig, firewallConfig *FirewallConfig) []string {
	var awfArgs []string
	if config.UsesTTY && !isCloudHypervisorRuntime(getAgentConfig(config.Run)) && !isNVXRuntime(getAgentConfig(config.Run)) {
		awfArgs = append(awfArgs, "--tty")
	}
	if isCloudHypervisorRuntime(getAgentConfig(config.Run)) && awfSupportsCloudHypervisor(firewallConfig) {
		awfArgs = append(awfArgs, "--container-runtime", "cloud-hypervisor", "--cloud-hypervisor-preview", "--cloud-hypervisor-vcpus", strconv.Itoa(constants.DefaultCloudHypervisorVCPUs), "--cloud-hypervisor-memory-mib", strconv.Itoa(constants.DefaultCloudHypervisorMemoryMiB))
		if guest := getAgentConfig(config.Run).Guest; guest != nil && config.Run.Phase() == "agent" &&
			awfVersionAtLeast(firewallConfig, constants.AWFCloudHypervisorCustomRootfsMinVersion) {
			awfArgs = append(awfArgs,
				"--cloud-hypervisor-custom-rootfs", guest.Rootfs,
				"--cloud-hypervisor-custom-rootfs-sha256", guest.SHA256,
				"--cloud-hypervisor-custom-rootfs-attestation-repo", guest.Repo,
				"--cloud-hypervisor-custom-rootfs-signer-workflow", guest.SignerWorkflow)
		}
		awfHelpersLog.Print("Added cloud-hypervisor runtime arguments")
	} else if isCloudHypervisorRuntime(getAgentConfig(config.Run)) {
		awfHelpersLog.Printf("Skipping cloud-hypervisor runtime flags: AWF version %q is older than required minimum %s", getAWFImageTag(firewallConfig), constants.AWFCloudHypervisorMinVersion)
	}
	if isNVXRuntime(getAgentConfig(config.Run)) {
		awfArgs = append(awfArgs,
			"--container-runtime", string(AgentRuntimeNVX),
			"--nvx-preview",
			"--network-isolation",
			"--enable-api-proxy",
		)
	}
	return awfArgs
}

func appendEnvAndMountArgs(config AWFCommandConfig, firewallConfig *FirewallConfig, agentConfig *AgentSandboxConfig, awfArgs []string) []string {
	awfArgs = append(awfArgs, "--env-all")
	if awfSupportsExcludeEnv(firewallConfig) {
		sortedExclude := append([]string(nil), config.ExcludeEnvVarNames...)
		if (enclavesEnabled(config.Run) || (agentConfig != nil && (agentConfig.HostGitHubToken != "" || agentConfig.Guest != nil))) &&
			!slices.Contains(sortedExclude, "GH_TOKEN") {
			sortedExclude = append(sortedExclude, "GH_TOKEN")
		}
		if config.Run != nil && config.Run.OTLPEnabled() {
			for _, name := range otlpSandboxExcludedEnvVarNames {
				if !slices.Contains(sortedExclude, name) {
					sortedExclude = append(sortedExclude, name)
				}
			}
		}
		for _, name := range awfHostRuntimeTmpEnvVarNames {
			if !slices.Contains(sortedExclude, name) {
				sortedExclude = append(sortedExclude, name)
			}
		}
		slices.Sort(sortedExclude)
		for _, excludedVar := range sortedExclude {
			awfArgs = append(awfArgs, "--exclude-env", excludedVar)
		}
	} else {
		awfHelpersLog.Printf("Skipping --exclude-env: AWF version %q is older than minimum %s", getAWFImageTag(firewallConfig), constants.AWFExcludeEnvMinVersion)
	}
	if !isCloudHypervisorRuntime(getAgentConfig(config.Run)) && !isNVXRuntime(getAgentConfig(config.Run)) {
		mount := constants.DefaultTmpGhAwMount
		if config.Run != nil && config.Run.HostPublishesDetectorCandidate() {
			mount = constants.TmpGhAwDir + ":" + constants.TmpGhAwDir + ":ro"
		}
		awfArgs = append(awfArgs, "--mount", mount)
	}
	return appendCustomMountArgs(config.Run, agentConfig, awfArgs)
}

func appendCustomMountArgs(workflowData *EngineRun, agentConfig *AgentSandboxConfig, awfArgs []string) []string {
	if isCloudHypervisorRuntime(getAgentConfig(workflowData)) || isNVXRuntime(getAgentConfig(workflowData)) || agentConfig == nil || len(agentConfig.Mounts) == 0 {
		return awfArgs
	}
	sortedMounts := make([]string, len(agentConfig.Mounts))
	copy(sortedMounts, agentConfig.Mounts)
	slices.Sort(sortedMounts)
	for _, mount := range sortedMounts {
		if usesArcDindDetectionMount(workflowData) && mount == threatDetectionRWMount {
			continue // Emitted with shell expansion by buildExpandableAWFArgs.
		}
		awfArgs = append(awfArgs, "--mount", mount)
	}
	awfHelpersLog.Printf("Added %d custom mounts from agent config", len(sortedMounts))
	return awfArgs
}

func appendLogAndLegacySecurityArgs(config AWFCommandConfig, firewallConfig *FirewallConfig, agentConfig *AgentSandboxConfig, awfArgs []string) []string {
	awfLogLevel := string(constants.AWFDefaultLogLevel)
	if firewallConfig != nil && firewallConfig.LogLevel != "" {
		awfLogLevel = firewallConfig.LogLevel
	}
	awfArgs = append(awfArgs, "--log-level", awfLogLevel)
	if isFeatureEnabled(constants.AwfDiagnosticLogsFeatureFlag, config.Run.Features()) {
		awfArgs = append(awfArgs, "--diagnostic-logs")
		awfHelpersLog.Print("Added --diagnostic-logs because awf-diagnostic-logs feature flag is enabled")
	}
	return appendLegacySecurityArgs(config.Run, firewallConfig, agentConfig, awfArgs)
}

func appendLegacySecurityArgs(workflowData *EngineRun, firewallConfig *FirewallConfig, agentConfig *AgentSandboxConfig, awfArgs []string) []string {
	if !isLegacySecurityRuntime(getAgentConfig(workflowData)) {
		awfHelpersLog.Print("Strict security: skipping host-access flag (default)")
		return awfArgs
	}
	if awfSupportsLegacySecurity(firewallConfig) {
		awfArgs = append(awfArgs, "--legacy-security")
		awfHelpersLog.Printf("Added --legacy-security (sandbox.agent.runtime: %s)", AgentRuntimeDockerSudoIptables)
	} else {
		awfHelpersLog.Printf("Skipping --legacy-security: AWF version %q is older than minimum %s (legacy mode is the default for older versions)", getAWFImageTag(firewallConfig), constants.AWFLegacySecurityMinVersion)
	}
	awfArgs = append(awfArgs, "--enable-host-access")
	awfHelpersLog.Printf("Added --enable-host-access for the %s runtime profile", AgentRuntimeDockerSudoIptables)
	return appendLegacyHostPortsArgs(workflowData, firewallConfig, agentConfig, awfArgs)
}

func appendLegacyHostPortsArgs(workflowData *EngineRun, firewallConfig *FirewallConfig, agentConfig *AgentSandboxConfig, awfArgs []string) []string {
	hostPorts := collectAllowedHostPorts(workflowData, agentConfig)
	if len(hostPorts) == 0 {
		return awfArgs
	}
	if awfSupportsAllowHostPorts(firewallConfig) {
		hostPortsValue := joinPorts(hostPorts)
		awfArgs = append(awfArgs, "--allow-host-ports", hostPortsValue)
		awfHelpersLog.Printf("Added --allow-host-ports %s", hostPortsValue)
		return awfArgs
	}
	warning := fmt.Sprintf("sandbox host ports require AWF %s or newer; skipping --allow-host-ports for AWF version %q", constants.AWFAllowHostPortsMinVersion, getAWFImageTag(firewallConfig))
	workflowData.EmitDiagnostic(console.FormatWarningMessage(warning))
	awfHelpersLog.Printf("Warning: %s", warning)
	return awfArgs
}

func appendCliProxyArgs(config AWFCommandConfig, firewallConfig *FirewallConfig, awfArgs []string) []string {
	if !isGitHubCLIModeEnabled(config.Run.EffectiveTools()) {
		return awfArgs
	}
	if !awfSupportsCliProxy(firewallConfig) {
		awfHelpersLog.Printf("Skipping CLI proxy flags: AWF version %q is older than minimum %s", getAWFImageTag(firewallConfig), constants.AWFCliProxyMinVersion)
		return awfArgs
	}
	difcProxyHost := "host.docker.internal:18443"
	if isAWFNetworkIsolationEnabled(config.Run) {
		difcProxyHost = "awmg-cli-proxy:18443"
	}
	awfArgs = append(awfArgs, "--difc-proxy-host", difcProxyHost, "--difc-proxy-ca-cert", constants.TmpDIFCProxyTLSCACert)
	awfHelpersLog.Print("Added --difc-proxy-host and --difc-proxy-ca-cert for CLI proxy sidecar")
	return awfArgs
}

func appendAPIBasePathArgs(config AWFCommandConfig, awfArgs []string) []string {
	openaiBasePath := extractAPIBasePath(config.Run, "OPENAI_BASE_URL")
	if openaiBasePath != "" {
		awfArgs = append(awfArgs, "--openai-api-base-path", openaiBasePath)
		awfHelpersLog.Printf("Added --openai-api-base-path=%s", openaiBasePath)
	}
	anthropicBasePath := extractAPIBasePath(config.Run, "ANTHROPIC_BASE_URL")
	if anthropicBasePath != "" {
		awfArgs = append(awfArgs, "--anthropic-api-base-path", anthropicBasePath)
		awfHelpersLog.Printf("Added --anthropic-api-base-path=%s", anthropicBasePath)
	}
	geminiBasePath := extractAPIBasePath(config.Run, "GEMINI_API_BASE_URL")
	if geminiBasePath != "" {
		awfArgs = append(awfArgs, "--gemini-api-base-path", geminiBasePath)
		awfHelpersLog.Printf("Added --gemini-api-base-path=%s", geminiBasePath)
	}
	return awfArgs
}

func appendCustomAWFArgs(firewallConfig *FirewallConfig, agentConfig *AgentSandboxConfig, awfArgs []string) []string {
	awfArgs = append(awfArgs, getSSLBumpArgs(firewallConfig)...)
	if firewallConfig != nil && len(firewallConfig.Args) > 0 {
		awfArgs = append(awfArgs, firewallConfig.Args...)
	}
	if agentConfig != nil && len(agentConfig.Args) > 0 {
		awfArgs = append(awfArgs, agentConfig.Args...)
		awfHelpersLog.Printf("Added %d custom args from agent config", len(agentConfig.Args))
	}
	if agentConfig != nil && agentConfig.Memory != "" {
		awfArgs = append(awfArgs, "--memory-limit", agentConfig.Memory)
		awfHelpersLog.Printf("Set AWF memory limit to %s", agentConfig.Memory)
	}
	return awfArgs
}

// collectAllowedHostPorts merges the default host-access ports (80, 443, and the
// MCP gateway port) with any explicit sandbox.agent.allow-host-ports values.
//
// This is only called for the docker-sudo-iptables runtime profile:
// --allow-host-ports requires --enable-host-access, which that profile alone enables. GitHub Actions services: ports
// are intentionally NOT derived here — AWF's --allow-host-service-ports flag
// (see ExtractServicePortExpressions) is the correct mechanism for reaching
// services, since it resolves the actual (possibly dynamically assigned) host
// port at runtime via ${{ job.services['<id>'].ports['<port>'] }} expressions
// rather than relying on a static port number.
func collectAllowedHostPorts(workflowData *EngineRun, agentConfig *AgentSandboxConfig) []int {
	ports := map[int]struct{}{
		80:  {},
		443: {},
	}
	ports[getMCPGatewayPort(workflowData)] = struct{}{}
	if agentConfig != nil {
		for _, port := range agentConfig.AllowHostPorts {
			if port < minPort || port > maxPort {
				continue
			}
			// Defense-in-depth: dangerous ports must never reach --allow-host-ports,
			// even if validateAllowHostPorts was bypassed or its call order changes.
			if _, dangerous := awfDangerousHostPorts[port]; dangerous {
				continue
			}
			ports[port] = struct{}{}
		}
	}
	result := make([]int, 0, len(ports))
	for port := range ports {
		result = append(result, port)
	}
	slices.Sort(result)
	return result
}

func getMCPGatewayPort(workflowData *EngineRun) int {
	if workflowData != nil && workflowData.Sandbox().MCP != nil && workflowData.Sandbox().MCP.Port > 0 {
		return workflowData.Sandbox().MCP.Port
	}
	return int(DefaultMCPGatewayPort)
}

func joinPorts(ports []int) string {
	parts := make([]string, 0, len(ports))
	for _, port := range ports {
		parts = append(parts, strconv.Itoa(port))
	}
	return strings.Join(parts, ",")
}

// GetAWFCommandPrefix determines the AWF command to use (custom or standard).
// This extracts the common pattern for determining AWF command from agent config.
//
// Parameters:
//   - workflowData: The workflow data containing agent configuration
//
// Returns:
//   - string: The AWF command to use (privileged system AWF, rootless "awf",
//     or a custom command)
func GetAWFCommandPrefix(workflowData *EngineRun) string {
	agentConfig := getAgentConfig(workflowData)
	if agentConfig != nil && agentConfig.Command != "" {
		awfHelpersLog.Printf("Using custom AWF command: %s", agentConfig.Command)
		return agentConfig.Command
	}
	if len(connectorAzureReaderSecrets(workflowData)) > 0 {
		return constants.AWFPrivilegedCommand
	}
	if hasCloudHypervisorEnclaves(workflowData) {
		return constants.AWFCloudHypervisorCommand
	}

	// The runtime profile decides whether AWF runs rootless or with host privileges.
	profile := resolveSandboxRuntimeProfile(agentConfig)
	awfHelpersLog.Printf("Using AWF command %q for runtime profile %s", profile.AWFCommand, profile.Runtime)
	return profile.AWFCommand
}

// WrapCommandInShell wraps an engine command in a shell invocation for AWF execution.
// This is needed because AWF requires commands to be wrapped in shell for proper execution.
//
// set +o histexpand disables bash history expansion so that agent-authored strings
// containing '!' characters (e.g. "!**") cannot be silently misinterpreted or dropped.
// History expansion is meaningless for non-interactive execution and has no other effect.
//
// Parameters:
//   - command: The engine command to wrap (may include PATH setup and other initialization)
//
// Returns:
//   - string: Shell-wrapped command suitable for AWF execution
func WrapCommandInShell(command string) string {
	return (*launchValues)(nil).wrapCommand(command)
}

func (v *launchValues) wrapCommand(command string) string {
	awfHelpersLog.Print("Wrapping command in shell for AWF execution")
	args := ""
	if v != nil {
		command, args = childShellArguments(command)
		args = simpleLaunchArgs(args, v.bind)
	}

	// Escape single quotes in the command by replacing ' with '\''
	escapedCommand := strings.ReplaceAll(command, "'", "'\\''")

	// Wrap in shell invocation.
	// set +o histexpand is first to prevent bash from expanding !-patterns in any
	// double-quoted strings that appear in the engine command or its arguments.
	return fmt.Sprintf("/bin/bash -c 'set +o histexpand; %s'", escapedCommand) + args
}
