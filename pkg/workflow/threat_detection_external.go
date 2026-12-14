// Package workflow - external-detector-specific install, run, and conclude logic.
package workflow

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	yamlparser "github.com/goccy/go-yaml"
)

func (c *Compiler) buildPrepareDetectionEngineConfigForExternalDetectorStep(data *WorkflowData) []string {
	engineID := c.getExternalThreatDetectionEngineID(data)
	if engineID != "codex" {
		if threatLog.Enabled() {
			threatLog.Printf("Skipping Codex config preparation: detection engine is %q", engineID)
		}
		return nil
	}
	threatLog.Print("Preparing Codex config for external threat-detect")

	const emptyMCPServersJSON = `{"mcpServers":{}}`
	shellCodexConfigPath := constants.ShellMcpConfigDir + "/config.toml"
	codexHomeConfigPath := constants.TmpMcpConfigDir + "/config.toml"
	codexHomeDir := constants.TmpMcpConfigDir
	codexLogsDir := constants.TmpMcpConfigLogsDir
	if isArcDindTopology(data) {
		// Stage Codex's writable home with the detector inputs; the runner's
		// private /tmp/mcp-config is not visible to the DinD daemon.
		codexHomeDir = constants.ThreatDetectionDir + "/codex-home"
		codexHomeConfigPath = path.Join(codexHomeDir, "config.toml")
		codexLogsDir = path.Join(codexHomeDir, "logs")
	}
	detectionData := buildExternalDetectorWorkflowData(data, "codex")
	// Reuse the agent job's provider endpoint resolution so detection never pins
	// Codex at a non-OpenAI api-proxy ingress (e.g. the Anthropic port 10001,
	// which rejects Codex requests with 403 "Credentials for Anthropic ... are
	// not configured"). Codex speaks the OpenAI Responses wire API, so only the
	// OpenAI (10000) or Copilot (10002) ingress can serve it.
	codexAPIBase := NewCodexEngine().getOpenAIProxyProviderBaseURL(detectionData)
	codexWSSBase := codexProxyWebsocketBaseURL(codexAPIBase)
	codexConfig := buildExternalDetectorCodexConfig(codexAPIBase, codexWSSBase, isCodexAzureOIDC(detectionData) || isCodexOpenAIWIF(detectionData))
	codexConfigDelimiter := GenerateHeredocDelimiterFromContent("CODEX_DETECTION_CONFIG", codexConfig)

	return []string{
		"      - name: Prepare Codex config for threat-detect\n",
		fmt.Sprintf("        if: %s\n", detectionStepCondition),
		"        run: |\n",
		fmt.Sprintf("          mkdir -p %q %q %q\n", constants.ShellMcpConfigDir, codexHomeDir, codexLogsDir),
		fmt.Sprintf("          printf '%%s\\n' %q > %q\n", emptyMCPServersJSON, constants.ShellMcpServersJsonPath),
		"          # Point Codex at the AWF OpenAI proxy and disable websocket startup.\n",
		fmt.Sprintf("          cat > %q << %s\n", shellCodexConfigPath, codexConfigDelimiter), //nolint:generatedyamlheredoc // Legacy detector config rendering remains to be migrated.
		codexConfig,
		fmt.Sprintf("          %s\n", codexConfigDelimiter),
		fmt.Sprintf("          cp %q %q\n", shellCodexConfigPath, codexHomeConfigPath),
		fmt.Sprintf("          chmod 600 %q %q\n", shellCodexConfigPath, codexHomeConfigPath),
	}
}

func buildExternalDetectorCodexConfig(apiBase, wssBase string, keyless bool) string {
	// The top-level model_provider selector must precede any table header
	// ([history], [model_providers.*], ...). TOML assigns bare keys to the most
	// recent table, so emitting model_provider after [history] would parse it as
	// history.model_provider, which Codex ignores (falling back to the default
	// openai provider and bypassing the AWF api-proxy sidecar).
	lines := []string{
		"          model_provider = \"" + codexOpenAIProxyProviderID + "\"",
		"",
		"          [history]",
		"          persistence = \"none\"",
		"",
		"          [model_providers." + codexOpenAIProxyProviderID + "]",
		"          name = \"" + codexOpenAIProxyProviderName + "\"",
		"          base_url = \"" + apiBase + "\"",
		"          api_base = \"" + apiBase + "\"",
		"          wss_base = \"" + wssBase + "\"",
	}
	if !keyless {
		lines = append(lines, "          env_key = \"CODEX_API_KEY\"")
	}
	lines = append(lines,
		"          wire_api = \"responses\"",
		"          requires_openai_auth = false",
		"          supports_websockets = false",
		"",
	)
	return strings.Join(lines, "\n")
}

func codexProxyWebsocketBaseURL(apiBase string) string {
	switch {
	case strings.HasPrefix(apiBase, "https://"):
		return "wss://" + strings.TrimPrefix(apiBase, "https://")
	case strings.HasPrefix(apiBase, "http://"):
		return "ws://" + strings.TrimPrefix(apiBase, "http://")
	default:
		return apiBase
	}
}

// buildThreatDetectionWorkflowData creates the shared minimal WorkflowData used by
// detection-job helper steps so topology- and feature-dependent behavior stays in sync.
// It always initializes Slices.Sandbox.Agent because downstream detection helpers
// extend the agent sandbox configuration (for example, external-detector mounts).
// Callers can pass an empty engineID to inherit the detection job's default engine
// resolution from the source WorkflowData.
func buildThreatDetectionWorkflowData(data *WorkflowData, engineID string) *WorkflowData {
	return buildThreatDetectionWorkflowDataWithPins(data, engineID, actionPinServices{})
}

func buildThreatDetectionWorkflowDataWithPins(data *WorkflowData, engineID string, pins actionPinServices) *WorkflowData {
	if engineID == "" {
		engineID = data.AI
	}
	if engineID == "" {
		engineID = "claude"
	}
	detectionData := &WorkflowData{
		AI:                   engineID,
		Features:             data.Features,
		Jobs:                 data.Jobs,
		Permissions:          data.Permissions,
		ParsedFrontmatter:    data.ParsedFrontmatter,
		IsDetectionRun:       true,
		TimeoutMinutes:       "timeout-minutes: " + resolveDetectionJobTimeoutValue(data),
		ContainerPinMappings: maps.Clone(data.ContainerPinMappings),
	}
	detectionData.Slices.Sandbox = sandbox.Config{
		Agent: &sandbox.AgentConfig{
			Type:            SandboxTypeAWF,
			ChecksumsSHA256: getAWFChecksumsSHA256(data),
			Images:          maps.Clone(getSandboxAgentImagesWithCache(data, pins.effectiveCache())),
			CACert:          resolveThreatDetectionCACert(data, engineID),
		},
	}
	detectionData.Slices.RunGating = rungating.Resolved{Admission: admissionBudgetOutputsEnabled(data)}
	detectionData.Slices.TokenBroker = data.Slices.TokenBroker
	detectionData.Slices.Runner = data.Slices.Runner
	if isOTLPEnabled(data) {
		detectionData.Slices.ExcludedEnv = detectionData.Slices.ExcludedEnv.Append(otlpSandboxExcludedEnvVarNames...)
	}
	delete(detectionData.Slices.Sandbox.Agent.Images, awfImageRoleRouter)
	if sameThreatDetectionEngine(data, engineID) {
		detectionData.Slices.Sandbox.Agent.Targets = cloneAgentAPITargets(data)
		detectionData.Slices.ModelPolicy.Aliases = data.Slices.ModelPolicy.Aliases
		if usesConnectorInference(data) {
			disabled := "false"
			detectionData.Slices.Sandbox.Agent.ModelFallback = &disabled
		}
	} else {
		detectionData.Slices.ModelPolicy.Aliases = MergeImportedModelAliases(nil, nil)
	}
	if pullPolicy := dockerImagePullPolicy(data); pullPolicy != "" {
		detectionData.RawFrontmatter = map[string]any{"docker-image-pull-policy": pullPolicy}
	}

	if firewallConfig := getFirewallConfig(data); firewallConfig != nil {
		detectionData.Slices.Network = network.Config{}.WithFirewall(firewallConfig)
		detectionData.Slices.Sandbox.Agent.Version = firewallConfig.Version
	}
	if len(detectionData.Slices.Sandbox.Agent.Images) == 0 {
		detectionData.Slices.Sandbox.Agent.Images = buildThreatDetectionContainerImagesWithPins(detectionData, pins)
	}
	detectionData.Slices.ModelPolicy.Costs = data.Slices.ModelPolicy.Costs
	return detectionData
}

func cloneAgentAPITargets(data *WorkflowData) map[string]*AgentAPIProxyTargetConfig {
	agent := getAgentConfig(data)
	if agent == nil || agent.Targets == nil {
		return nil
	}

	targets := agent.Targets
	cloned := make(map[string]*AgentAPIProxyTargetConfig, len(targets))
	for name, target := range targets {
		if target == nil {
			cloned[name] = nil
			continue
		}
		targetCopy := *target
		targetCopy.ExtraHeaders = maps.Clone(target.ExtraHeaders)
		targetCopy.ExtraBodyFields = maps.Clone(target.ExtraBodyFields)
		cloned[name] = &targetCopy
	}
	return cloned
}

func getAWFChecksumsSHA256(data *WorkflowData) string {
	if agent := getAgentConfig(data); agent != nil {
		return agent.ChecksumsSHA256
	}
	return ""
}

// resolveThreatDetectionCACert prefers an explicit detection CA path, honors
// ca-cert: false, and otherwise inherits the agent path only for the same engine.
func resolveThreatDetectionCACert(data *WorkflowData, engineID string) string {
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.CACert != "" {
		return data.SafeOutputs.ThreatDetection.CACert
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.DisableCACert {
		return ""
	}
	if !sameThreatDetectionEngine(data, engineID) {
		return ""
	}
	return extractAPIProxyCACert(data)
}

// buildThreatDetectionContainerImages translates AWF container pin redirects into
// the closed runtime manifest expected by AWF. A complete manifest is emitted only
// when at least one required AWF role is redirected.
func buildThreatDetectionContainerImages(data *WorkflowData) map[string]string {
	return buildThreatDetectionContainerImagesWithPins(data, actionPinServices{})
}

func buildThreatDetectionContainerImagesWithPins(data *WorkflowData, pins actionPinServices) map[string]string {
	if len(data.ContainerPinMappings) == 0 {
		return nil
	}

	imageTag := getAWFImageTag(getFirewallConfig(data))
	images := make(map[string]string)
	hasMappedImage := false
	for _, role := range requiredAWFImageRoles(data) {
		image := defaultAWFImageForRole(role, imageTag)
		if applyContainerPinMappingWithPins(image, data, pins) != image {
			hasMappedImage = true
		}
		resolved := resolveContainerImageWithPins(image, data, pins)
		if !awfPinnedImagePattern.MatchString(resolved) {
			threatLog.Printf("Skipping detection container manifest: %s image is not digest-pinned", role)
			return nil
		}
		images[role] = resolved
	}
	if !hasMappedImage {
		return nil
	}
	return images
}

// buildPullAWFContainersStep creates a step that pre-pulls AWF (agent workflow firewall)
// container images in the detection job. The detection engine runs inside AWF, which uses
// the firewall stack containers needed for the selected topology (squid, agent, api-proxy,
// plus build-tools on arc-dind). Pre-pulling avoids on-demand pulls at runtime. Only AWF
// images are pulled here; MCP server images are not needed for detection.
func (c *Compiler) buildPullAWFContainersStep(data *WorkflowData) []string {
	// Build a minimal WorkflowData that represents the detection engine context so
	// collectDockerImages returns only the AWF firewall images (no MCP tool images).
	pins := c.pinServices()
	detectionData := buildThreatDetectionWorkflowDataWithPins(data, "", pins)
	detectionData.Tools = map[string]any{}
	if isGitHubCLIModeEnabled(data) {
		detectionData.Tools["github"] = map[string]any{"mode": "gh-proxy"}
	}

	images := collectDockerImagesWithPins(map[string]any{}, detectionData, c.actionMode, pins)
	mergeDetectionDockerInventory(data, detectionData)
	if len(images) == 0 {
		threatLog.Print("No AWF container images to pre-pull for detection job")
		return nil
	}

	threatLog.Printf("Pre-pulling %d AWF container image(s) for detection job", len(images))

	var b strings.Builder
	generateDownloadDockerImagesStep(&b, images, dockerImagePullPolicy(data))
	if b.Len() == 0 {
		return nil
	}

	// Split the generated YAML into individual lines so each is a separate entry
	var steps []string
	for line := range strings.Lines(b.String()) {
		line = strings.TrimSuffix(line, "\n")
		if line != "" {
			steps = append(steps, line+"\n")
		}
	}
	return steps
}

func mergeDetectionDockerInventory(data, detectionData *WorkflowData) {
	data.DockerImages = mergeDockerImages(data.DockerImages, detectionData.DockerImages)
	data.DockerImagePins = mergeDockerImagePins(data.DockerImagePins, detectionData.DockerImagePins)
}

// getThreatDetectionEngineID returns the effective engine ID for the detection job.
// It mirrors threat-detection engine resolution: threat-detection.engine overrides main engine.
func (c *Compiler) getThreatDetectionEngineID(data *WorkflowData) string {
	var engineID string
	hasExplicitEngine := data.SafeOutputs != nil &&
		data.SafeOutputs.ThreatDetection != nil &&
		data.SafeOutputs.ThreatDetection.EngineConfig != nil &&
		data.SafeOutputs.ThreatDetection.EngineConfig.ID != ""

	if hasExplicitEngine {
		engineID = data.SafeOutputs.ThreatDetection.EngineConfig.ID
	} else {
		engineID = ResolveEngineID(data)
	}

	if engineID == "" {
		engineID = "claude"
	}
	// Exact imported IDs take precedence over legacy built-in aliases, matching
	// main-agent engine resolution through this workflow's registry.
	if engine, err := c.getAgenticEngine(engineID); err == nil {
		engineID = engine.GetID()
	}
	threatLog.Printf("Resolved base threat detection engine: %s", engineID)
	if isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) {
		return engineID
	}

	if !hasExplicitEngine {
		if provider, ok := resolveWorkflowEngineProvider(data, engineID); ok {
			if detectionEngineID := threatDetectionEngineForProvider(provider); detectionEngineID != "" {
				threatLog.Printf("Selecting threat detection engine %q for main provider %q", detectionEngineID, provider)
				return detectionEngineID
			}
		}
	}

	// Preserve Pi fallback on the legacy inline path.
	if engineID == "pi" {
		threatLog.Print("Normalizing pi engine to copilot for threat detection")
		return "copilot"
	}

	// Legacy inline detection normalizes custom engines using the definition
	// fallback, or the default built-in detection engine.
	if !slices.Contains(declarableDetectionEngineIDs, engineID) {
		resolved := c.resolveCustomEngineDetectionEngineID(engineID)
		threatLog.Printf("Custom engine %q is not threat-detection capable; resolved to %q", engineID, resolved)
		return resolved
	}

	return engineID
}

func threatDetectionEngineForProvider(provider LLMProvider) string {
	switch provider {
	case LLMProviderGitHub:
		return "copilot"
	case LLMProviderAnthropic:
		return "claude"
	case LLMProviderOpenAI:
		return "codex"
	default:
		return ""
	}
}

// defaultThreatDetectionEngineID is the built-in engine used for threat detection when
// the workflow engine is a custom engine that cannot run the detection analyzer and no
// replacement is configured.
const defaultThreatDetectionEngineID = "copilot"

// isThreatDetectionCapableEngineID reports whether the threat detection analyzer can run
// with the given engine ID.
func isThreatDetectionCapableEngineID(engineID string) bool {
	return slices.Contains(bundledDetectionEngineIDs, engineID)
}

func normalizeThreatDetectionEngineID(data *WorkflowData, engineID string) string {
	// Helpers outside Compiler retain the workflow's imported identities. Never
	// reinterpret a declared "codex-private" engine as the built-in Codex engine.
	if data != nil {
		if data.engineDefinition != nil && data.engineDefinition.ID == engineID {
			return engineID
		}
		if _, imported := data.enginePrerequisites[engineID]; imported {
			return engineID
		}
	}
	engine, err := NewEngineRegistry().GetEngineByPrefix(engineID)
	if err != nil || !isThreatDetectionCapableEngineID(engine.GetID()) {
		return engineID
	}
	return engine.GetID()
}

func sameThreatDetectionEngine(data *WorkflowData, engineID string) bool {
	return data != nil && normalizeThreatDetectionEngineID(data, ResolveEngineID(data)) == normalizeThreatDetectionEngineID(data, engineID)
}

var bundledDetectionEngineIDs = []string{"copilot", "claude", "codex", "pi", "gemini", "agy"}

// declarableDetectionEngineIDs are the engine IDs accepted for the engine definition's
// `detection-engine` fallback key and legacy inline path.
var declarableDetectionEngineIDs = []string{"copilot", "claude", "codex"}

// resolveCustomEngineDetectionEngineID returns the built-in engine that runs threat
// detection on behalf of a custom engine. Custom engine definitions can declare their
// own detection engine via the `detection-engine` frontmatter key; unknown or
// unsupported values fall back to the default built-in detection engine.
func (c *Compiler) resolveCustomEngineDetectionEngineID(engineID string) string {
	if def := c.engineCatalog.Get(engineID); def != nil && def.DetectionEngine != "" {
		if slices.Contains(declarableDetectionEngineIDs, def.DetectionEngine) {
			threatLog.Printf("Engine definition %q declares detection-engine %q", engineID, def.DetectionEngine)
			return def.DetectionEngine
		}
		threatLog.Printf("Engine definition %q declares an unsupported detection-engine %q; using %q instead", engineID, def.DetectionEngine, defaultThreatDetectionEngineID)
	}
	return defaultThreatDetectionEngineID
}

// getExternalThreatDetectionEngineID returns the engine used by the external
// threat-detect path. Threat-detection engine resolution is centralized in
// getThreatDetectionEngineID, including Pi -> Copilot normalization.
func (c *Compiler) getExternalThreatDetectionEngineID(data *WorkflowData) string {
	return c.getThreatDetectionEngineID(data)
}

type externalDetectorPathSetup struct {
	hostSetup     string
	commandPrefix string
}

// buildExternalDetectorPathSetup returns the host-side shell commands that run
// before AWF plus any command prefix needed inside the external detector container.
// For the installed Copilot engine, threat-detect invokes the engine binary by
// name, so the mounted ${RUNNER_TEMP}/gh-aw/bin/ directory must be prepended to
// PATH in the container command. Non-ARC topologies also need a host-side copy
// into that mounted directory; ARC/DinD already stages Copilot there during install.
// Every ARC detection engine needs its prepared inputs staged on the shared volume.
func (c *Compiler) buildExternalDetectorPathSetup(data *WorkflowData, engineID string) externalDetectorPathSetup {
	setup := externalDetectorPathSetup{}
	threatLog.Printf("Building external detector path setup: engine=%s", engineID)
	if isArcDindTopology(data) {
		threatLog.Print("ARC/DinD topology detected, staging threat detection inputs on shared volume")
		setup.hostSetup = `bash "${RUNNER_TEMP}/gh-aw/actions/stage_threat_detection_arc_dind.sh" stage`
		setup.commandPrefix = `export PATH="${RUNNER_TEMP}/gh-aw/bin:$PATH" && `
		if engineID == "codex" {
			setup.commandPrefix += `export CODEX_HOME="${RUNNER_TEMP}/gh-aw/threat-detection/codex-home" && `
		}
	}
	if engineID == "codex" && NewCodexEngine().ResolveLLMProvider(data) == LLMProviderGitHub {
		setup.commandPrefix += codexBYOKAPIKeyExport() + " && "
		return setup
	}
	if engineID == "claude" && NewClaudeEngine().ResolveLLMProvider(data) == LLMProviderGitHub {
		setup.commandPrefix += claudeCopilotAPIKeyExport() + " && "
		return setup
	}
	if engineID != "copilot" {
		return setup
	}
	if isArcDindTopology(data) {
		return setup
	}
	setup.commandPrefix = `export PATH="${RUNNER_TEMP}/gh-aw/bin:$PATH" && `
	setup.hostSetup += copilotBinaryPathSetup
	return setup
}

// buildInstallAWFForExternalDetectorStep creates the AWF installation step required
// by the external detector execution path, which invokes `awf` directly.
func (c *Compiler) buildInstallAWFForExternalDetectorStep(data *WorkflowData) []string {
	version := string(constants.DefaultFirewallVersion)
	if firewallConfig := getFirewallConfig(data); firewallConfig != nil && firewallConfig.Version != "" {
		version = firewallConfig.Version
	}

	// Pass the detection job's own sandbox agent config so the install mode matches
	// how AWF is invoked in this job. Passing nil would install without --rootless
	// while the execution step still runs the rootless `awf` command, which breaks on
	// runners where /usr/local is not writable by the runner user.
	detectionData := buildThreatDetectionWorkflowData(data, "")
	threatLog.Printf("Building AWF installation step for external detector (version=%s)", version)
	step := generateAWFInstallationStep(version, getAgentConfig(detectionData))
	if len(step) == 0 {
		return nil
	}

	lines := make([]string, 0, len(step)+1)
	for i, line := range step {
		lines = append(lines, line+"\n")
		if i == 0 {
			// Expose the install outcome so execution is gated on a verified AWF and
			// the conclude step can report a GitHub API quota stop explicitly.
			lines = append(lines, "        id: "+detectionAWFInstallStepID+"\n")
		}
	}
	return lines
}

// detectionAWFInstallStepID identifies the external detector's AWF installation step.
const detectionAWFInstallStepID = "detection_awf_install"

// hasExternalDetectorAWFInstallStep reports whether the external detector path emits
// an AWF installation step whose outcome can gate execution and conclusion.
func (c *Compiler) hasExternalDetectorAWFInstallStep(data *WorkflowData) bool {
	return len(c.buildInstallAWFForExternalDetectorStep(data)) > 0
}

// Bundled setup starts with the main Node pin before merged overrides are
// applied. Keep this installation-only input out of detector network grants.
func bundledDetectorInstallSteps(engine CodingAgentEngine, detector, data *WorkflowData, pins actionPinServices) []GitHubActionStep {
	install := *detector
	if version := data.Slices.Runtimes.Main["node"].Version; version != "" {
		install.Slices.Runtimes.Merged = map[string]runtimes.Entry{"node": {Version: version}}
	}
	return getEngineInstallationStepsWithPins(engine, &install, pins)
}

// buildInstallDetectionEngineForExternalDetectorStep installs the selected detection
// engine in the external detector path so threat-detect can invoke the engine binary.
func (c *Compiler) buildInstallDetectionEngineForExternalDetectorStep(data *WorkflowData) []string {
	engineID := c.getExternalThreatDetectionEngineID(data)
	engine, err := c.getAgenticEngine(engineID)
	if err != nil {
		threatLog.Printf("Failed to resolve detection engine %q for external detector installation: %v (compilation will continue without engine install steps; threat-detect will only succeed if the engine binary is already available at runtime)", engineID, err)
		return nil
	}

	// Build a synthetic detection WorkflowData solely to generate the engine's
	// installation steps for this separate detection job context.
	threatDetectionData := c.externalDetectorSetupData(data, engineID)

	if imported, ok := engine.(*BehaviorDefinedEngine); ok && !isThreatDetectionCapableEngineID(engineID) {
		return c.buildImportedDetectorInstallation(data, threatDetectionData, imported)
	}

	pins := c.pinServices()
	installSteps := bundledDetectorInstallSteps(engine, threatDetectionData, data, pins)
	filteredInstallSteps := make([]GitHubActionStep, 0, len(installSteps))
	for _, step := range installSteps {
		if isAWFBinaryInstallStep(step) {
			continue
		}
		filteredInstallSteps = append(filteredInstallSteps, step)
	}

	if engineRequiresNodeHarness(engine) && !installStepsContainNodeSetup(filteredInstallSteps) {
		threatLog.Print("Injecting Node.js setup step for external detection engine harness")
		filteredInstallSteps = append([]GitHubActionStep{generateNodeJsSetupStepWithPins(data, pins)}, filteredInstallSteps...)
	}

	filteredInstallSteps = applyNodeSetupOverridesWithPins(filteredInstallSteps, data, pins)

	var yaml strings.Builder
	arcDind := isArcDindTopology(threatDetectionData)
	if arcDind && installStepsContainNodeSetup(filteredInstallSteps) {
		c.generateArcDindToolCacheRedirectStep(&yaml)
	}
	c.emitRuntimeSetupSteps(&yaml, filteredInstallSteps, arcDind)
	return []string{yaml.String()}
}

func (c *Compiler) externalDetectorSetupData(data *WorkflowData, engineID string) *WorkflowData {
	d := buildExternalDetectorWorkflowDataWithPins(data, engineID, c.pinServices())
	if !isThreatDetectionCapableEngineID(engineID) && d.EngineConfig.Version == "" {
		if data.EngineConfig != nil && sameThreatDetectionEngine(data, engineID) && data.EngineConfig.Version != "" {
			d.EngineConfig.Version = data.EngineConfig.Version
		} else if def := c.engineCatalog.Get(engineID); def != nil {
			d.EngineConfig.Version = def.Version
		}
	}
	return d
}

func (c *Compiler) buildImportedDetectorInstallation(data, detectionData *WorkflowData, engine *BehaviorDefinedEngine) []string {
	prereqs, ok := data.enginePrerequisites[engine.GetID()]
	if !ok {
		return nil
	}
	// Only the definition contributes runtimes, not the primary job's steps, MCP
	// servers, or runtime overrides. Use the original workflow's pin context.
	entries := map[string]runtimes.Entry{"node": {}} // the harness always needs Node
	maps.Copy(entries, prereqs.Runtimes)
	pins := c.pinServices()
	requirements := DetectRuntimeRequirements(&WorkflowData{Slices: FeatureSlices{Runtimes: runtimes.Resolved{Merged: entries}}})
	steps := generateRuntimeSetupStepsWithPins(requirements, data, pins)
	for _, step := range getEngineInstallationStepsWithPins(engine, detectionData, pins) {
		// Node was provisioned above, and AWF is installed separately.
		if !isAWFBinaryInstallStep(step) && extractStepName(strings.Join(step, "\n")) != "Setup Node.js" {
			steps = append(steps, step)
		}
	}
	for i := range steps {
		steps[i] = withDetectionStepCondition(steps[i])
	}
	var yaml strings.Builder
	arcDind := isArcDindTopology(detectionData)
	if arcDind {
		var redirect strings.Builder
		c.generateArcDindToolCacheRedirectStep(&redirect)
		var step GitHubActionStep
		for line := range strings.Lines(redirect.String()) {
			step = append(step, strings.TrimRight(line, "\r\n"))
		}
		yaml.WriteString(strings.Join(withDetectionStepCondition(step), "\n") + "\n")
	}
	c.emitRuntimeSetupSteps(&yaml, steps, arcDind)
	if prereqs.PreAgentSteps != "" {
		var section struct {
			Steps []map[string]any `yaml:"pre-agent-steps"`
		}
		if err := yamlparser.Unmarshal([]byte(prereqs.PreAgentSteps), &section); err == nil {
			for _, step := range section.Steps {
				step["if"] = combineDetectionStepCondition(step["if"])
				env, hasEnv := step["env"].(map[string]any)
				if !hasEnv {
					env = make(map[string]any)
				}
				env["GH_AW_ENGINE_VERSION"] = detectionData.EngineConfig.Version
				env["HOME"] = detectionData.EngineConfig.Env["HOME"]
				env["PYTHONUSERBASE"] = detectionData.EngineConfig.Env["PYTHONUSERBASE"]
				step["env"] = env
			}
			if encoded, err := yamlparser.Marshal(section); err == nil {
				writeStepsSection(&yaml, string(encoded))
			}
		}
	}
	if harness := engine.buildHarnessWriteStep(); len(harness) > 0 {
		yaml.WriteString(strings.Join(withDetectionStepCondition(harness), "\n") + "\n")
	}
	return []string{yaml.String()}
}

func combineDetectionStepCondition(existing any) string {
	condition := detectionStepCondition
	if b, ok := existing.(bool); ok {
		existing = strconv.FormatBool(b)
	}
	if text, ok := existing.(string); ok && strings.TrimSpace(text) != "" {
		expression := strings.TrimSpace(text)
		if strings.HasPrefix(expression, "${{") && strings.HasSuffix(expression, "}}") {
			expression = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(expression, "${{"), "}}"))
		}
		condition += " && (" + expression + ")"
	}
	return condition
}

func withDetectionStepCondition(step GitHubActionStep) GitHubActionStep {
	result := slices.Clone(step)
	// Generated steps start with "- name:"; sibling keys align with "name",
	// not the list marker. Never rewrite a nested key or block-scalar line.
	var indent string
	for i, line := range result {
		if i == 0 {
			indent = line[:len(line)-len(strings.TrimLeft(line, " "))] + "  "
			continue
		}
		if value, ok := strings.CutPrefix(line, indent+"if:"); ok {
			result[i] = indent + "if: " + combineDetectionStepCondition(value)
			return result
		}
	}
	if len(result) > 0 {
		return slices.Insert(result, 1, indent+"if: "+detectionStepCondition)
	}
	return result
}

func isAWFBinaryInstallStep(step GitHubActionStep) bool {
	for _, line := range step {
		if strings.Contains(line, "install_awf_binary.sh") {
			return true
		}
	}
	return false
}

// buildExternalDetectorExecutionStep creates the AWF execution step for the external
// detector. Imported harnesses and AWF-confined Codex submit candidates for host publication.
//
//nolint:largefunc // Existing external detector assembly is intentionally kept together.
func (c *Compiler) buildExternalDetectorExecutionStep(data *WorkflowData) []string {
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil &&
		data.SafeOutputs.ThreatDetection.EngineDisabled {
		return []string{
			"      # AI engine disabled for threat detection (engine: false)\n",
		}
	}

	engineID := c.getExternalThreatDetectionEngineID(data)
	engine, err := c.getAgenticEngine(engineID)
	if err != nil {
		threatLog.Printf("Failed to resolve detection engine %q for external detector execution: %v", engineID, err)
		return []string{fmt.Sprintf("      # Failed to resolve detection engine %q: %v\n", engineID, err)}
	}

	// Build detection WorkflowData for the external detector.
	threatDetectionData := c.externalDetectorSetupData(data, engineID)
	imported, importedHarness := engine.(*BehaviorDefinedEngine)
	importedHarness = importedHarness && !isThreatDetectionCapableEngineID(engineID)
	if importedHarness {
		threatDetectionData.Tools = map[string]any{
			"bash": []any{"threat_detection_result"},
		}
	}

	// Resolve the detection model, mirroring buildDetectionEngineExecutionStep on the
	// inline path. Without this, the engine env block falls back to
	// ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || ... || 'auto' }}, and when no org var
	// is set COPILOT_MODEL is 'auto'. The AWF API proxy has no pricing for 'auto' and
	// returns HTTP 400, causing every inference attempt to fail.
	resolvedDetectionModel := resolveThreatDetectionModel(data, engineID, engine)
	// Pi workflows use a provider-matched built-in detection engine; strip the
	// provider prefix so it receives a bare model ID.
	// Precedence mirrors the inline path: explicit threat-detection.engine.id overrides
	// the main engine config, which overrides the legacy top-level AI field.
	originalEngineID := data.AI
	if data.EngineConfig != nil && data.EngineConfig.ID != "" {
		originalEngineID = data.EngineConfig.ID
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil &&
		data.SafeOutputs.ThreatDetection.EngineConfig != nil &&
		data.SafeOutputs.ThreatDetection.EngineConfig.ID != "" {
		originalEngineID = data.SafeOutputs.ThreatDetection.EngineConfig.ID
	}
	if originalEngineID == "pi" && engineID != "pi" {
		resolvedDetectionModel = extractPiModelID(resolvedDetectionModel)
	}
	threatDetectionData.Model = resolvedDetectionModel
	// Propagate default AI credits pricing so the detection AWF config includes
	// apiProxy.defaultAiCreditsPricing when the main workflow configures it.
	threatDetectionData.Slices.ModelPolicy.DefaultPricing = data.Slices.ModelPolicy.DefaultPricing

	threatDetectionData.Slices.Network = network.Config{
		ExplicitlyDefined: true,
		Blocked:           slices.Clone(data.Slices.Network.Blocked),
	}
	// Keep the final publication directory outside the candidate-producing shell's write policy.
	threatDetectionData.codexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, engineID)
	threatDetectionData.hostPublishesDetectorCandidate = detectorUsesHostPublication(engineID) || threatDetectionData.codexDetectorAWFSandbox
	if !threatDetectionData.hostPublishesDetectorCandidate {
		threatDetectionData.Slices.Sandbox = threatDetectionData.Slices.Sandbox.WithAgentMounts(threatDetectionRWMount)
	}
	if !isArcDindTopology(threatDetectionData) {
		threatDetectionData.Slices.Sandbox = threatDetectionData.Slices.Sandbox.WithAgentMounts(constants.ThreatDetectionInputDir + ":" + constants.ThreatDetectionInputDir + ":ro")
	}

	// Compute which env vars to exclude from the AWF container. The API proxy
	// handles authentication, so the raw credentials must not reach the container.
	coreSecretVarNames := engineCoreSecretVarNames(engineID)
	if importedHarness {
		coreSecretVarNames = append(coreSecretVarNames, imported.GetRequiredSecretNames(threatDetectionData)...)
		for _, binding := range imported.definition.Auth {
			if binding.Secret != "" {
				coreSecretVarNames = append(coreSecretVarNames, binding.Secret)
			}
		}
	}
	if engineID == "claude" {
		coreSecretVarNames = claudeSecretEnvVarNames(threatDetectionData)
	}
	excludeEnvVarNames := ComputeAWFExcludeEnvVarNames(threatDetectionData, coreSecretVarNames)

	// Use only the detector transport baseline. Proxy targets remain configured
	// separately and do not expand the compiler's network allow-list.
	allowedDomains := threatDetectionAllowedDomains(engineID, threatDetectionData)

	// The bundled harness still needs npm-installed engine CLIs inside the AWF chroot.
	npmPathSetup := GetNpmBinPathSetup()
	if _, python := data.enginePrerequisites[engineID].Runtimes["python"]; importedHarness && python {
		// Prefer the interpreter selected by setup-python. A system python3
		// earlier on PATH may use a different minor-version user site or ABI.
		npmPathSetup += ` && test -x "${pythonLocation:?setup-python must export pythonLocation}/bin/python3" && export PATH="$pythonLocation/bin:$PATH"`
	}
	if importedHarness && imported.usesUniversalLLMConsumer() && imported.resolveBackend(threatDetectionData) == UniversalLLMBackendCopilot {
		npmPathSetup += ` && export OPENAI_API_KEY="$` + constants.CopilotBYOKDummyAPIKeyEnvVar + `"`
	}
	if engineID == "codex" && (isCodexAzureOIDC(threatDetectionData) || isCodexOpenAIWIF(threatDetectionData)) {
		npmPathSetup += " && " + codexOIDCReflectionGuard(threatDetectionData.EngineConfig.Auth.Provider)
	}

	// Build the complete AWF command. BuildAWFCommand handles config file setup,
	// ARC/DinD probes, tool cache mount, and the log tee pattern.
	//
	// PathSetup stages the engine binary (e.g. copilot) to the mounted
	// ${RUNNER_TEMP}/gh-aw/bin/ directory on the host when required. The paired
	// command prefix prepends that staged bin dir to PATH in the AWF container.
	pathSetup := c.buildExternalDetectorPathSetup(threatDetectionData, engineID)
	if threatDetectionData.codexDetectorAWFSandbox {
		// Use the same read-only provider configuration on single-host and split-fs runners.
		// Only the dedicated handoff is writable on the host.
		pathSetup.commandPrefix += `export CODEX_HOME="` + detectorCandidateDir + `/codex-home" GH_AW_HARNESS_TELEMETRY_DIR="` + detectorCandidateDir + `" && mkdir -p "$CODEX_HOME" && cp "${RUNNER_TEMP}/gh-aw/mcp-config/config.toml" "$CODEX_HOME/config.toml" && `
	}
	threatDetectCmd := buildThreatDetectCommand(npmPathSetup, data.SafeOutputs.ThreatDetection, isArcDindTopology(threatDetectionData), threatDetectionData.hostPublishesDetectorCandidate)
	if pathSetup.commandPrefix != "" {
		threatDetectCmd = pathSetup.commandPrefix + threatDetectCmd
	}

	stageArgs := shellEscapeArg(engineID)
	if threatDetectionData.codexDetectorAWFSandbox {
		stageArgs += " --awf-codex-sandbox"
	}
	if threatDetectionData.hostPublishesDetectorCandidate {
		pathSetup.hostSetup += "\n" + `rm -rf -- "` + detectorCandidateDir + `" && mkdir -m 700 -- "` + detectorCandidateDir + `" || exit 1`
	}
	if importedHarness {
		execution := imported.behavior().Execution
		binary := execution.CommandName
		if override := threatDetectionData.EngineConfig.Command; override != "" {
			binary = override
		}
		// Encode literal argv so neither shell quoting nor Actions expressions in
		// an argument can change the host staging command.
		argv, err := json.Marshal(append([]string{binary}, execution.Args...))
		if err != nil {
			panic(fmt.Sprintf("BUG: cannot encode detection argv (string slice): %v", err))
		}
		stageArgs += " " + base64.StdEncoding.EncodeToString(argv)
		if config := imported.behavior().ConfigFile; config != nil && config.Path != "" {
			configFiles, err := json.Marshal([]map[string]string{{"path": config.Path, "content": config.Content}})
			if err != nil {
				panic(fmt.Sprintf("BUG: cannot encode imported detection config file: %v", err))
			}
			stageArgs += " " + base64.StdEncoding.EncodeToString(configFiles)
		} else {
			stageArgs += " ''"
		}
	}
	awfConfig := AWFCommandConfig{
		EngineName:         engineID,
		EngineCommand:      threatDetectCmd,
		LogFile:            constants.ThreatDetectionLogPath,
		StreamOutput:       true,
		WorkflowData:       threatDetectionData,
		ExcludeEnvVarNames: excludeEnvVarNames,
		AllowedDomains:     allowedDomains,
		PathSetup:          pathSetup.hostSetup + "\n" + `"${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/stage_threat_detection_runtime.cjs" ` + stageArgs + " --stream-transcript || exit 1",
		actionPins:         c.pinServices(),
	}
	command := BuildAWFCommand(awfConfig)
	command = injectComponentExecutionStartedInShellScript(command, "detection", detectionExecutionEvidencePath)

	// Reuse the engine's own execution env block so the external detector path
	// gets the same token/model/runtime environment configuration as the agent job.
	var envLines []string
	if importedHarness {
		env := imported.externalDetectorExecutionEnv(threatDetectionData)
		envLines = append(envLines, "        env:")
		for _, key := range sliceutil.SortedKeys(env) {
			envLines = appendEnvVarLine(envLines, key, env[key])
		}
	} else if executionSteps := getEngineExecutionStepsWithPins(engine, threatDetectionData, constants.ThreatDetectionLogPath, c.pinServices()); len(executionSteps) > 0 {
		// Gemini emits a settings step before its execution step. Select the
		// actual agent step instead of treating setup environment as runtime env.
		for _, step := range executionSteps {
			if strings.Contains(strings.Join(step, "\n"), "id: agentic_execution") {
				envLines = extractStepEnvLines(step)
				break
			}
		}
		if len(envLines) == 0 {
			threatLog.Printf("Detection engine %q execution step did not expose env lines; external detector will run with minimal env", engineID)
		}
	} else {
		threatLog.Printf("Detection engine %q did not generate execution steps; external detector will run with minimal env", engineID)
	}

	continueOnError := true
	var continueOnErrorExpr *string
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		continueOnError = data.SafeOutputs.ThreatDetection.IsContinueOnError()
		continueOnErrorExpr = data.SafeOutputs.ThreatDetection.ContinueOnErrorExpr
	}

	executionCondition := detectionPreparedCondition + " && steps.detection_staging_reset.outcome == 'success'"
	if c.hasExternalDetectorAWFInstallStep(data) {
		// Never run a missing or unverified AWF binary after a failed installation.
		executionCondition += " && steps." + detectionAWFInstallStepID + ".outcome == 'success'"
	}
	steps := []string{
		"      - name: " + constants.ThreatDetectionExecutionStepName + "\n",
		"        id: detection_agentic_execution\n",
		fmt.Sprintf("        if: %s\n", executionCondition),
		"        continue-on-error: true\n",
		// Bound the step at the workflow level as well as through
		// GH_AW_TIMEOUT_MINUTES: the env var is only honoured once the binary is
		// running, so a wedge before that point (image pull, AWF startup) would
		// otherwise run until the 360 minute GitHub default.
		"        timeout-minutes: " + resolveStepTimeoutValue(threatDetectionData) + "\n",
	}
	if len(envLines) == 0 {
		steps = append(steps, "        env:\n")
	} else {
		for _, line := range envLines {
			steps = append(steps, line+"\n")
		}
	}
	// Pass context as environment variables: AWF's --env-all forwards them to
	// threat-detect without interpolating user-controlled prompt text into a command.
	steps = append(steps, c.buildThreatDetectionContextEnvVars(data, continueOnError, continueOnErrorExpr)...)
	steps = append(steps, "          GH_AW_DETECTION_CHECKOUT_PATHS: ${{ steps.detection_checkout_state.outputs.paths || '[]' }}\n")
	if engineID == "copilot" {
		inputDir := constants.ThreatDetectionInputDir
		if isArcDindTopology(threatDetectionData) {
			inputDir = strings.ReplaceAll(rewriteArcDindPath(inputDir), "${RUNNER_TEMP}", "${{ runner.temp }}")
		}
		steps = append(steps, fmt.Sprintf("          GH_AW_DETECTION_INPUT_DIR: %q\n", inputDir))
	}
	steps = append(steps, "        run: |\n")
	for _, line := range strings.SplitAfter(command, "\n") {
		if line == "" {
			continue
		}
		prefixed := "          " + line
		if !strings.HasSuffix(prefixed, "\n") {
			prefixed += "\n"
		}
		steps = append(steps, prefixed)
	}

	return append(c.buildTokenBrokerRequestStep(threatDetectionData, executionCondition), steps...)
}

// Use the typed execution definition, never a setup step or a key in its script.
// buildDetectionJob validates the execution contract before building this job.
func (e *BehaviorDefinedEngine) externalDetectorExecutionEnv(data *WorkflowData) map[string]string {
	exec := e.behavior().Execution
	var backend UniversalLLMBackend
	if e.usesUniversalLLMConsumer() || exec.ProviderEnvMode == behaviorProviderEnvModeUniversalLLMConsumer {
		backend = e.resolveBackend(data)
	}
	env := e.buildBehaviorDefinedExecutionEnv(exec, data, e.behaviorDefinedFirewallEnabled(data), backend)
	env = FilterEnvForSecrets(env, e.getRequiredSecretNamesForBackend(data, backend))
	addCliProxyGHTokenToEnv(env, data)
	return env
}

func codexOIDCReflectionGuard(provider string) string {
	authType := strconv.Quote("github-oidc/" + provider)
	errorMessage := strconv.Quote("No configured OpenAI endpoint uses github-oidc/" + provider)
	script := fmt.Sprintf(`fetch("http://api-proxy:10000/reflect", { signal: AbortSignal.timeout(60000) }).then(async response => {
  if (!response.ok) throw new Error("AWF /reflect request failed");
  const reflectData = await response.json();
  const endpoints = Array.isArray(reflectData?.endpoints) ? reflectData.endpoints.filter(endpoint => endpoint?.configured === true) : [];
  const endpoint = endpoints.find(candidate => String(candidate?.provider || "").trim().toLowerCase() === "openai");
  if (!endpoint || endpoint.auth_type !== %s) throw new Error(%s);
}).catch(error => {
  console.error("OpenAI OIDC threat detection requires fresh AWF reflection:", error);
  process.exitCode = 1;
})`, authType, errorMessage)
	return "node -e " + shellEscapeArg(script)
}

// This AWF release has private /tmp and preserves its required control-plane mounts
// when a Docker filesystem.allowWrite policy narrows the workspace and host aliases.
func useCodexDetectorAWFSandbox(data *WorkflowData, engineID string) bool {
	return engineID == "codex" && awfVersionAtLeast(getFirewallConfig(data), "v0.29.22")
}

const detectorCandidateDir = constants.GhAwRootDirShell + "/threat-detection-candidate"

func buildThreatDetectCommand(npmPathSetup string, config *ThreatDetectionConfig, arcDind, candidateOnly bool) string {
	args := []string{
		`"${RUNNER_TEMP}/gh-aw/threat-detection-runtime/node"`,
		`"${RUNNER_TEMP}/gh-aw/actions/detect_threats.cjs"`,
		`--launch-config "${RUNNER_TEMP}/gh-aw/threat-detection-runtime/launch.json"`,
	}

	if config != nil {
		if len(config.NpmLockfilePackages) > 0 {
			args = append(args, "--npm-lockfile-evidence")
		}
		if config.EngineTimeout != nil {
			args = append(args, "--engine-timeout", shellEscapeArg(*config.EngineTimeout))
		}
		if config.MaxTurns != nil {
			args = append(args, "--max-turns", strconv.Itoa(*config.MaxTurns))
		}
		if config.Retries != nil {
			args = append(args, "--retries", strconv.Itoa(*config.Retries))
		}
	}

	resultPath := shellEscapeArg(constants.ThreatDetectionResultPath)
	inputPath := shellEscapeArg(constants.ThreatDetectionInputDir)
	if arcDind {
		// These compiler-owned expressions must expand inside the sandbox, with
		// quotes retained so runner temp paths containing spaces remain single args.
		resultPath = strconv.Quote(rewriteArcDindPath(constants.ThreatDetectionResultPath))
		inputPath = strconv.Quote(rewriteArcDindPath(constants.ThreatDetectionInputDir))
	}
	if candidateOnly {
		args = append(args, `--candidate "`+detectorCandidateDir+`/report.json"`, inputPath)
	} else {
		args = append(args, "--output", resultPath, inputPath)
	}

	return fmt.Sprintf("%s && %s", npmPathSetup, strings.Join(args, " "))
}

// extractStepEnvLines copies the YAML env: block from a rendered engine execution step.
// It intentionally stops when a comment line appears because comments in step templates
// are section separators, and consuming past them may bleed into non-env content.
func extractStepEnvLines(step GitHubActionStep) []string {
	envIndex := -1
	for i, line := range step {
		if strings.TrimSpace(line) == "env:" {
			envIndex = i
			break
		}
	}
	if envIndex == -1 {
		return nil
	}

	var envLines []string
	for _, line := range step[envIndex:] {
		if line == "" {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			break
		}
		if !strings.HasPrefix(line, stepEnvIndent) && trimmed != "env:" {
			break
		}
		envLines = append(envLines, line)
	}

	return envLines
}

// buildUploadDetectionArtifactStep creates a step that uploads the structured verdict
// file (detection_result.json) as the detection artifact. Used when
// features: gh-aw-detection: true is set; the inline path uses buildUploadDetectionLogStep.
//
// The raw engine log (detection.log) is intentionally NOT uploaded here: it can contain
// content derived from the untrusted agent transcript/output that was passed to the
// detection engine (including secrets the agent may have echoed), and persisting it to a
// downloadable workflow artifact would create a secret-exfiltration path. It stays on the
// runner's filesystem and is only ever inspected in-job (e.g. by the conclude step).
func (c *Compiler) buildUploadDetectionArtifactStep(data *WorkflowData) []string {
	detectionArtifactName := artifactPrefixExprForAgentDownstreamJob(data) + constants.DetectionArtifactName.String()
	steps := []string{
		"      - name: Upload threat detection artifact\n",
		"        if: " + detectionArtifactsRedactedCondition + " && steps.detection_staging_reset.outcome == 'success' && steps.validate_detection_results.outcome == 'success' && steps.validate_detection_results.outputs.valid == 'true'\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
		"        with:\n",
		"          name: " + detectionArtifactName + "\n",
		"          path: |\n",
		"            " + constants.ThreatDetectionResultPath + "\n",
		"            " + detectionExecutionEvidencePath + "\n",
		"            " + constants.TmpGhAwDir + "/threat-detection/detection_usage.json\n",
		"            " + constants.TmpGhAwDir + "/threat-detection/detection_usage.jsonl\n",
		"            " + constants.TmpGhAwDir + "/threat-detection/detection_harness_retry.json\n",
	}
	// Include the detection AWF run's own firewall proxy/audit logs (token usage, squid
	// logs) so detection-phase usage surfaces in the usage artifact and counts toward the
	// AI-credits budget cap (see gh-aw#54047). These files are collected before the
	// detection-specific redaction passes; console masking cannot sanitize artifacts.
	if isFirewallEnabled(data) {
		threatLog.Print("Including firewall logs in detection artifact upload")
		steps = append(steps,
			"            "+detectionFirewallLogsDir+"/logs/\n",
			"            "+detectionFirewallLogsDir+"/audit/\n",
		)
	}
	steps = append(steps, "          if-no-files-found: ignore\n")
	return steps
}

// buildExternalDetectorConcludeStep reads the external detector's recorded
// verdict on the host. Downstream jobs consume its outputs via needs.detection.
func (c *Compiler) buildExternalDetectorConcludeStep(data *WorkflowData) []string {
	// Determine continue-on-error mode (same logic as buildDetectionConclusionStep).
	continueOnError := true
	var continueOnErrorExpr *string
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		continueOnError = data.SafeOutputs.ThreatDetection.IsContinueOnError()
		continueOnErrorExpr = data.SafeOutputs.ThreatDetection.ContinueOnErrorExpr
	}

	steps := []string{
		"      - name: Conclude threat detection\n",
		"        id: detection_conclusion\n",
		"        if: " + detectionConclusionCondition + "\n",
	}

	// The reader applies warn mode itself; a step-level override would also
	// swallow failures to record the conclusion.
	var coeEnvLine string
	if continueOnErrorExpr != nil {
		coeEnvLine = fmt.Sprintf("          GH_AW_DETECTION_CONTINUE_ON_ERROR: %s\n", *continueOnErrorExpr)
	} else {
		coeEnvLine = fmt.Sprintf("          GH_AW_DETECTION_CONTINUE_ON_ERROR: %q\n", strconv.FormatBool(continueOnError))
	}

	steps = append(steps, []string{
		"        env:\n",
		"          RUN_DETECTION: ${{ steps.detection_guard.outputs.run_detection }}\n",
		"          DETECTION_AGENTIC_EXECUTION_OUTCOME: ${{ steps.detection_agentic_execution.outcome }}\n",
		"          DETECTION_VALIDATION_OUTCOME: ${{ steps.validate_detection_results.outcome }}\n",
		"          DETECTION_RESET_OUTCOME: ${{ steps.detection_staging_reset.outcome }}\n",
	}...)
	if isArcDindTopology(data) {
		steps = append(steps, "          DETECTION_COLLECTION_OUTCOME: ${{ steps.detection_collect.outcome }}\n")
	}
	if c.hasExternalDetectorAWFInstallStep(data) {
		// A failed AWF install (for example a GitHub API quota stop during attestation
		// verification) is reported explicitly instead of as a missing verdict.
		steps = append(steps, "          AWF_INSTALL_OUTCOME: ${{ steps."+detectionAWFInstallStepID+".outcome }}\n")
	}
	steps = append(steps, []string{
		coeEnvLine,
		"        run: |\n",
		fmt.Sprintf("          bash \"${RUNNER_TEMP}/gh-aw/actions/conclude_threat_detection.sh\" %s\n", shellEscapeArg(constants.ThreatDetectionResultPath)),
	}...)

	return steps
}
