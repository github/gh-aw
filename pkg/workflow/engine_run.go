package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

type EngineRun = agentrun.EngineRun
type detectorSettings = agentrun.DetectionOptions

// Shared policy checks run during workflow validation as well as rendering.
// Renderers take only the concrete run, never the source workflow.
type engineInput interface {
	EngineVisibleTools() map[string]any
}

func engineSettings(input engineInput) *EngineRun {
	return actionPinServices{}.settings(input)
}

func (p actionPinServices) settings(input engineInput) *EngineRun {
	switch data := input.(type) {
	case *WorkflowData:
		if data == nil {
			return nil
		}
		return agentrun.MainSettings(data, p.mainOptions(data))
	case *EngineRun:
		return data
	case nil:
		return nil
	default:
		workflowLog.Printf("Cannot project engine settings from unsupported input %T", input)
		return nil
	}
}

func (registry *EngineRegistry) runRuntime(id string) agentrun.Runtime {
	if registry == nil {
		return builtinEngine(id)
	}
	if id == "" {
		return nil
	}
	engine, err := registry.GetEngine(id)
	if err != nil {
		engine, _ = registry.GetEngineByPrefix(id)
	}
	return engine
}

func (p actionPinServices) runHost() agentrun.Host {
	version := p.compiledVersion
	if version == "" {
		version = defaultCompilerBuild().emittedVersion()
	}
	return agentrun.Host{
		ResolveRuntime: p.engineRegistry.runRuntime, EmitDiagnostic: p.emitDiagnostic,
		EmittedVersion: version, ContainerPinMappings: p.containers,
	}
}

func workflowEngineSettings(data *WorkflowData) *EngineRun {
	return engineSettings(data)
}

func (p actionPinServices) mainOptions(data *WorkflowData) agentrun.MainOptions {
	return agentrun.MainOptions{
		Host:               p.runHost(),
		SafeOutputsEnabled: HasSafeOutputsEnabled(data.SafeOutputs),
		BrokerTasks:        usesTokenBrokerTasks(data), BrokerSafeOutputs: usesTokenBrokerSafeOutputs(data),
		WorkflowCallNetworkAllowed: data.Network.AllowedInput && hasWorkflowCallTrigger(data.Triggers.YAML),
		SkipTimeoutHeadroom:        data.WorkflowPolicy.SamplesEnabled(), AdaptiveRouting: adaptiveRoutingActive(data),
		ActionPinMappings: p.actions, ActionPinPrefixes: p.prefixes,
		StrictMode: p.strict, AllowActionRefs: p.allowRefs, GHES: p.ghes, ValidateAWFConfig: p.validateAWF,
	}
}

// NewMainEngineRun projects execution grants after tool defaults and MCP setup.
func NewMainEngineRun(data *WorkflowData) *EngineRun {
	return newMainEngineRun(data, actionPinServices{}, nil)
}

func newMainEngineRun(data *WorkflowData, pins actionPinServices, safeOutputInputs map[string]string) *EngineRun {
	if data == nil {
		return nil
	}
	opts := pins.mainOptions(data)
	opts.AgentJobCapMinutes, _ = builtinJobTimeoutOverrideMinutes(data, string(constants.AgentJobName))
	opts.AllowedDomains = pins.allowedDomains
	useSamples := effectiveSamplesFlag(data, pins.useSamples)
	opts.SkipTimeoutHeadroom = useSamples
	opts.AdaptiveRouting = !useSamples && opts.AdaptiveRouting
	opts.OTLPEnabled = isOTLPEnabled(data)
	opts.PromptIsolation = systemPromptIsolation(data, useSamples)
	if data.SafeOutputs != nil {
		opts.SafeOutputsConfigured = true
		opts.StageSafeOutputArtifacts = usesSafeOutputsArtifactStaging(data.SafeOutputs)
		opts.SafeOutputEnv = map[string]string{}
		applySafeOutputEnvToMap(opts.SafeOutputEnv, data, safeOutputInputs, pins.trial)
	}
	run := agentrun.NewMain(data, opts)
	if pins.installedVersion != "" && run.EngineConfig().Version != pins.installedVersion {
		return run.WithVersion(pins.installedVersion)
	}
	return run
}

// newDetectionEngineRun selects execution policy independently of the main
// agent. In particular, neither its tool grants nor its MCP servers are inputs.
func (c engineBinding) newDetectionEngineRun(data *WorkflowData, engine CodingAgentEngine, pins actionPinServices) (*EngineRun, []detectionTargetConfigBinding) {
	id := engine.GetID()
	opts := newDetectorSetup(data, id, pins)
	hasDetectorEnv := opts.EngineConfig.Env != nil
	configureBundledDetector(data, &opts)
	// Gemini's detector-only execution allowlist includes both installation bindings.
	if id == "gemini" && hasDetectorEnv && len(getEngineEnvOverrides(data)) == 0 {
		opts.EngineConfig.Env["GH_AW_GEMINI_BASE_CONFIG"] = NewGeminiEngine().geminiBaseConfigJSON(agentrun.NewDetection(data, opts))
	}
	if _, imported := engine.(*BehaviorDefinedEngine); imported && !isThreatDetectionCapableEngineID(id) {
		opts.BashCommand = "threat_detection_result"
	}
	opts.Model = resolveThreatDetectionModel(data, id, engine)
	originalID := ResolveEngineID(data)
	if so := data.SafeOutputs; so != nil && so.ThreatDetection != nil {
		if override := so.ThreatDetection.EngineConfig; override != nil && override.ID != "" {
			originalID = override.ID
		}
	}
	if originalID == "pi" && id != "pi" {
		opts.Model = extractPiModelID(opts.Model)
	}
	c.resolveDetectorVersion(data, opts.EngineConfig)
	opts.Execution = true
	opts.CodexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, id)
	opts.HostPublishesDetectorCandidate = detectorUsesHostPublication(id) || opts.CodexDetectorAWFSandbox
	cfg := SandboxConfig{Agent: opts.Agent}
	if !opts.HostPublishesDetectorCandidate {
		cfg = cfg.WithAgentMounts(threatDetectionRWMount)
	}
	if !isArcDindTopology(data) {
		cfg = cfg.WithAgentMounts(constants.ThreatDetectionInputDir + ":" + constants.ThreatDetectionInputDir + ":ro")
	}
	opts.Agent = cfg.Agent
	bindings := prepareDetectionTargetConfig(opts.Agent.Targets)
	return agentrun.NewDetection(data, opts), bindings
}

func newDetectionBase(data *WorkflowData, id string, pins actionPinServices) *EngineRun {
	return agentrun.NewDetection(data, detectionBaseOptions(data, id, pins))
}

func detectionBaseOptions(data *WorkflowData, id string, pins actionPinServices) detectorSettings {
	if id == "" {
		id = ResolveEngineID(data)
	}
	if id == "" {
		id = "claude"
	}
	agent := &AgentSandboxConfig{
		Type:            SandboxTypeAWF,
		ChecksumsSHA256: getAWFChecksumsSHA256(data),
		Images:          maps.Clone(getSandboxAgentImagesWithCache(data, pins.effectiveCache())),
		CACert:          resolveThreatDetectionCACert(data, id),
	}
	delete(agent.Images, awfImageRoleRouter)
	opts := detectorSettings{
		Host: pins.runHost(), EngineConfig: &EngineConfig{ID: id},
		TimeoutMinutes: "timeout-minutes: " + resolveDetectionJobTimeoutValue(data),
		Agent:          agent, Firewall: getFirewallConfig(data),
	}
	// Detection always uses the built-in runtime, even for a matching imported ID.
	opts.Host.ResolveRuntime = (*EngineRegistry)(nil).runRuntime
	if opts.Firewall != nil {
		agent.Version = opts.Firewall.Version
	}
	if sameThreatDetectionEngine(data, id) {
		agent.Targets = cloneAgentAPITargets(data)
		opts.Aliases = modelpolicy.MergeAliases(nil, data.ModelPolicy.Aliases, nil)
		if usesConnectorInference(data) {
			agent.ModelFallback = new("false")
		}
	} else {
		opts.Aliases = MergeImportedModelAliases(nil, nil)
	}
	if isOTLPEnabled(data) {
		opts.ExcludedEnv = opts.ExcludedEnv.Append(otlpSandboxExcludedEnvVarNames...)
	}
	if len(agent.Images) == 0 {
		agent.Images = buildThreatDetectionContainerImagesWithPins(agentrun.NewDetection(data, opts), pins)
	}
	return opts
}

func newDetectorSetup(data *WorkflowData, id string, pins actionPinServices) detectorSettings {
	opts := detectionBaseOptions(data, id, pins)
	config := bundledDetectorConfig(data, id, pins.installedVersion)
	opts.EngineConfig = config
	config.Env = mergeThreatDetectionEngineEnv(data, id, config.Env)
	if config.HarnessMaxRetries == "" {
		config.HarnessMaxRetries = "0"
	}
	opts.Budgets = buildDetectionBudgets(data)
	opts.BashCommand = "*"
	opts.Edit = id == "gemini"
	if config.DeprecatedMaxTurns != "" {
		opts.Budgets.MaxTurns = config.DeprecatedMaxTurns
	}
	applyDetectorProxyLimit(data, &opts.Budgets, id)
	return opts
}
