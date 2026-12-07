// Package workflow - external-detector-specific install, run, and conclude logic.
package workflow

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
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
// It always initializes SandboxConfig.Agent because downstream detection helpers
// extend the agent sandbox configuration (for example, external-detector mounts).
// Callers can pass an empty engineID to inherit the detection job's default engine
// resolution from the source WorkflowData.
func buildThreatDetectionWorkflowData(data *WorkflowData, engineID string) *WorkflowData {
	if engineID == "" {
		engineID = data.AI
	}
	if engineID == "" {
		engineID = "claude"
	}
	detectionData := &WorkflowData{
		AI:                   engineID,
		ActionCache:          data.ActionCache,
		Features:             data.Features,
		Jobs:                 data.Jobs,
		Permissions:          data.Permissions,
		ParsedFrontmatter:    data.ParsedFrontmatter,
		CachedPermissions:    data.CachedPermissions,
		IsDetectionRun:       true,
		AdmissionEnabled:     admissionBudgetOutputsEnabled(data),
		RunnerConfig:         data.RunnerConfig,
		TimeoutMinutes:       "timeout-minutes: " + resolveDetectionJobTimeoutValue(data),
		CompiledVersion:      data.CompiledVersion,
		ContainerPinMappings: maps.Clone(data.ContainerPinMappings),
		SandboxConfig: &SandboxConfig{
			Agent: &AgentSandboxConfig{
				Type:            SandboxTypeAWF,
				ChecksumsSHA256: getAWFChecksumsSHA256(data),
				Images:          maps.Clone(getSandboxAgentImages(data)),
				CACert:          resolveThreatDetectionCACert(data, engineID),
			},
		},
	}
	inheritTokenBrokerConfig(data, detectionData)
	if isOTLPEnabled(data) {
		detectionData.ExcludedEnv = append(detectionData.ExcludedEnv, otlpSandboxExcludedEnvVarNames...)
	}
	delete(detectionData.SandboxConfig.Agent.Images, awfImageRoleRouter)
	if ResolveEngineID(data) == engineID {
		detectionData.SandboxConfig.Agent.Targets = cloneAgentAPITargets(data)
		detectionData.ModelMappings = data.ModelMappings
		if usesConnectorInference(data) {
			disabled := TemplatableBool("false")
			detectionData.SandboxConfig.Agent.ModelFallback = &disabled
		}
	} else {
		detectionData.ModelMappings = MergeImportedModelAliases(nil, nil)
	}
	if pullPolicy := dockerImagePullPolicy(data); pullPolicy != "" {
		detectionData.RawFrontmatter = map[string]any{"docker-image-pull-policy": pullPolicy}
	}

	if firewallConfig := getFirewallConfig(data); firewallConfig != nil {
		firewallCopy := *firewallConfig
		detectionData.NetworkPermissions = &NetworkPermissions{Firewall: &firewallCopy}
		detectionData.SandboxConfig.Agent.Version = firewallCopy.Version
	}
	if len(detectionData.SandboxConfig.Agent.Images) == 0 {
		detectionData.SandboxConfig.Agent.Images = buildThreatDetectionContainerImages(detectionData)
	}
	detectionData.ModelCosts, detectionData.ModelCostOverrides = data.ModelCosts, data.ModelCostOverrides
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
	if ResolveEngineID(data) != engineID {
		return ""
	}
	return extractAPIProxyCACert(data)
}

// buildThreatDetectionContainerImages translates AWF container pin redirects into
// the closed runtime manifest expected by AWF. A complete manifest is emitted only
// when at least one required AWF role is redirected.
func buildThreatDetectionContainerImages(data *WorkflowData) map[string]string {
	if len(data.ContainerPinMappings) == 0 {
		return nil
	}

	imageTag := getAWFImageTag(getFirewallConfig(data))
	images := make(map[string]string)
	hasMappedImage := false
	for _, role := range requiredAWFImageRoles(data) {
		image := defaultAWFImageForRole(role, imageTag)
		if applyContainerPinMappingFromData(image, data) != image {
			hasMappedImage = true
		}
		resolved := resolveContainerImage(image, data)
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
	detectionData := buildThreatDetectionWorkflowData(data, "")
	detectionData.Tools = map[string]any{}
	if isGitHubCLIModeEnabled(data) {
		detectionData.Tools["github"] = map[string]any{"mode": "gh-proxy"}
	}

	images := collectDockerImages(map[string]any{}, detectionData, c.actionMode)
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
	threatLog.Printf("Resolved base threat detection engine: %s", engineID)
	if def := c.engineCatalog.Get(engineID); def != nil && def.DetectionEngine == engineID &&
		def.Behaviors != nil && !isThreatDetectionCapableEngineID(engineID) && isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) {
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

	// Threat detection currently does not support the Pi engine backend. If Pi's
	// provider has no matching detector, fall back to Copilot.
	if engineID == "pi" {
		threatLog.Print("Normalizing pi engine to copilot for threat detection")
		return "copilot"
	}

	// Threat detection only supports the built-in engines: the external threat-detect
	// binary rejects any other --engine value with a config_error. Custom engines are
	// normalized to the engine declared by their definition (engine.detection-engine),
	// falling back to the default built-in detection engine.
	if !isThreatDetectionCapableEngineID(engineID) {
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
	return slices.Contains(declarableDetectionEngineIDs, engineID)
}

// declarableDetectionEngineIDs are the engine IDs accepted for the engine definition's
// `detection-engine` key. They match the engines the external threat-detect binary
// accepts through its --engine flag.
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

	installSteps := engine.GetInstallationSteps(threatDetectionData)
	filteredInstallSteps := make([]GitHubActionStep, 0, len(installSteps))
	for _, step := range installSteps {
		if isAWFBinaryInstallStep(step) {
			continue
		}
		filteredInstallSteps = append(filteredInstallSteps, step)
	}

	if engineRequiresNodeHarness(engine) && !installStepsContainNodeSetup(filteredInstallSteps) {
		threatLog.Print("Injecting Node.js setup step for external detection engine harness")
		filteredInstallSteps = append([]GitHubActionStep{generateNodeJsSetupStep(data)}, filteredInstallSteps...)
	}

	filteredInstallSteps = applyNodeSetupOverrides(filteredInstallSteps, data)

	var yaml strings.Builder
	arcDind := isArcDindTopology(threatDetectionData)
	if arcDind && installStepsContainNodeSetup(filteredInstallSteps) {
		c.generateArcDindToolCacheRedirectStep(&yaml)
	}
	c.emitRuntimeSetupSteps(&yaml, filteredInstallSteps, arcDind)
	return []string{yaml.String()}
}

func (c *Compiler) externalDetectorSetupData(data *WorkflowData, engineID string) *WorkflowData {
	d := buildExternalDetectorWorkflowData(data, engineID)
	if !isThreatDetectionCapableEngineID(engineID) && d.EngineConfig.Version == "" {
		if data.EngineConfig != nil && ResolveEngineID(data) == engineID && data.EngineConfig.Version != "" {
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
	runtimes := map[string]any{"node": map[string]any{}} // the harness always needs Node
	maps.Copy(runtimes, prereqs.Runtimes)
	requirements := DetectRuntimeRequirements(&WorkflowData{Runtimes: runtimes})
	steps := GenerateRuntimeSetupSteps(requirements, data)
	for _, step := range engine.GetInstallationSteps(detectionData) {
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

func appendThreatDetectionRWMount(mounts []string) []string {
	if slices.Contains(mounts, threatDetectionRWMount) {
		return mounts
	}
	return append(mounts, threatDetectionRWMount)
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
	if originalEngineID == "pi" {
		resolvedDetectionModel = extractPiModelID(resolvedDetectionModel)
	}
	threatDetectionData.Model = resolvedDetectionModel
	// Propagate default AI credits pricing so the detection AWF config includes
	// apiProxy.defaultAiCreditsPricing when the main workflow configures it.
	threatDetectionData.DefaultAiCreditsPricing = data.DefaultAiCreditsPricing

	threatDetectionData.NetworkPermissions = &NetworkPermissions{
		Allowed: getThreatDetectionAdditionalAllowedDomains(data, engineID),
	}
	if data.NetworkPermissions != nil {
		threatDetectionData.NetworkPermissions.Blocked = slices.Clone(data.NetworkPermissions.Blocked)
	}
	// Keep the final publication directory outside the candidate-producing shell's write policy.
	threatDetectionData.codexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, engineID)
	threatDetectionData.hostPublishesDetectorCandidate = importedHarness || threatDetectionData.codexDetectorAWFSandbox
	if !threatDetectionData.hostPublishesDetectorCandidate {
		threatDetectionData.SandboxConfig.Agent.Mounts = appendThreatDetectionRWMount(threatDetectionData.SandboxConfig.Agent.Mounts)
	}
	if !isArcDindTopology(threatDetectionData) {
		threatDetectionData.SandboxConfig.Agent.Mounts = append(threatDetectionData.SandboxConfig.Agent.Mounts, constants.ThreatDetectionInputDir+":"+constants.ThreatDetectionInputDir+":ro")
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

	// Preserve the transport hosts required by external detection.
	// Codex authentication/telemetry is separate and requires codex-vendor opt-in;
	// detection authenticates through the API proxy, not interactive vendor login.
	// Primary workflow runtimes affect setup, not the detector's firewall.
	var allowedDomains string
	if engineID == string(constants.CodexEngine) {
		// Codex's allowed domains depend on the resolved LLM provider (e.g. GitHub-hosted
		// inference adds CopilotDefaultDomains), which GetAllowedDomainsForEngine's static
		// defaults do not account for. Avoid OpenAI access for GitHub-hosted detection.
		allowedDomains = mergeDomainsWithNetworkToolsAndRuntimes(NewCodexEngine().defaultDomains(threatDetectionData), threatDetectionData.NetworkPermissions, data.Tools, nil)
	} else if importedHarness {
		// Imported detector inference uses the API proxy. Do not inherit provider,
		// installation, or browsing hosts from the engine definition.
		threatDetectionData.NetworkPermissions.Allowed = nil
		var provider, providerHost string
		if network := imported.behavior().Network; network != nil {
			var err error
			provider, err = extractProviderFromModel(threatDetectionData.Model)
			if err == nil {
				if provider == "" {
					provider = network.DefaultProvider
				}
				providerHost = network.ProviderDomains[provider]
			}
		}
		var customHosts []string
		var envVar string
		switch provider {
		case "openai", "codex":
			envVar = "OPENAI_BASE_URL"
		case "anthropic":
			envVar = "ANTHROPIC_BASE_URL"
		case "copilot", "github-copilot":
			envVar = constants.CopilotProviderBaseURL
		}
		if envVar != "" {
			if host := extractLiteralEngineEnvHost(threatDetectionData, envVar); host != "" {
				if hostname, _, err := net.SplitHostPort(host); err == nil {
					host = hostname
				}
				customHosts = append(customHosts, strings.Trim(host, "[]"))
			}
		}
		if data.NetworkPermissions != nil {
			for _, entry := range data.NetworkPermissions.Allowed {
				if entry == "" || strings.Contains(entry, "${{") || threatDetectionRuleAllowsNpmRegistry(entry) {
					continue
				}
				matches := false
				if domains := getEcosystemDomains(entry); len(domains) > 0 {
					if strings.HasSuffix(entry, "-vendor") {
						for _, domain := range domains {
							matches = matches || threatDetectionRuleAllowsHost(domain, providerHost)
						}
					}
				} else {
					matches = threatDetectionRuleAllowsHost(entry, providerHost)
					for _, host := range customHosts {
						matches = matches || threatDetectionRuleAllowsHost(entry, host)
					}
				}
				if matches {
					threatDetectionData.NetworkPermissions.Allowed = append(threatDetectionData.NetworkPermissions.Allowed, entry)
				}
			}
		}
		allowedDomains = mergeDomainsWithNetworkToolsAndRuntimes(nil, threatDetectionData.NetworkPermissions, nil, nil)
	} else {
		allowedDomains = GetAllowedDomainsForEngine(constants.EngineName(engineID), threatDetectionData.NetworkPermissions, data.Tools, nil)
	}
	// Extend the allowlist with any custom API target domains when engine.api-target
	// is set (e.g. GHE or a custom OpenAI-compatible endpoint).
	if threatDetectionData.EngineConfig != nil && threatDetectionData.EngineConfig.APITarget != "" {
		allowedDomains = mergeAPITargetDomains(allowedDomains, threatDetectionData.EngineConfig.APITarget)
	}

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
	} else if executionSteps := engine.GetExecutionSteps(threatDetectionData, constants.ThreatDetectionLogPath); len(executionSteps) > 0 {
		envLines = extractStepEnvLines(executionSteps[0])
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

// buildWorkspaceCheckoutForDetectionStep creates a checkout step for the detection job.
// It runs only when the agent job produced a patch, so the detection engine can
// analyze code changes in the context of the surrounding codebase.
func (c *Compiler) buildWorkspaceCheckoutForDetectionStep(data *WorkflowData) []string {
	checkoutPin := getActionPin("actions/checkout")
	if checkoutPin == "" {
		threatLog.Print("No action pin found for actions/checkout, skipping workspace checkout step")
		return nil
	}

	steps := []string{
		"      - name: Checkout repository for patch context\n",
		fmt.Sprintf("        if: needs.%s.outputs.has_patch == 'true'\n", constants.AgentJobName),
		fmt.Sprintf("        uses: %s\n", checkoutPin),
		"        with:\n",
		"          persist-credentials: false\n",
	}

	threatLog.Print("Added conditional workspace checkout step for patch context")
	return steps
}
