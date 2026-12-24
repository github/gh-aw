package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

type EngineRun = agentrun.EngineRun
type detectorSettings = agentrun.DetectionOptions

// Only legacy extension entry points accept both call forms. Compiler helpers
// take the selected run directly, including when it is the detector.
type extensionSettings interface {
	EngineVisibleTools() map[string]any
}

func extensionRun(input extensionSettings) *EngineRun {
	switch data := input.(type) {
	case *WorkflowData:
		return workflowEngineSettings(data)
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
	return actionPinServices{}.settings(data)
}

func (p actionPinServices) settings(data *WorkflowData) *EngineRun {
	if data == nil {
		return nil
	}
	return agentrun.MainSettings(data, p.mainOptions(data))
}

func (p actionPinServices) mainOptions(data *WorkflowData) agentrun.MainOptions {
	return agentrun.MainOptions{
		Host:               p.runHost(),
		SafeOutputsEnabled: HasSafeOutputsEnabled(data.SafeOutputs),
		BrokerTasks:        usesTokenBrokerTasks(data.TokenBroker.CopilotTask, data.SafeOutputs), BrokerSafeOutputs: usesTokenBrokerSafeOutputs(data.SafeOutputs),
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
	opts.AgentJobCapMinutes, _ = builtinJobTimeoutOverrideMinutes(data.Jobs, string(constants.AgentJobName))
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

// Setup must not see execution mounts, fallback expressions or the patched Gemini allowlist.
type preparedDetector struct {
	setup, execution *EngineRun
}

func (c engineBinding) newDetectionEngineRun(data *WorkflowData, engine CodingAgentEngine, pins actionPinServices) preparedDetector {
	id := engine.GetID()
	opts := newDetectorSetup(data, id, pins)
	hasDetectorEnv := opts.EngineConfig.Env != nil
	configureBundledDetector(data, &opts)
	c.resolveDetectorVersion(data, opts.EngineConfig)
	setup := agentrun.DetectionSettings(data, opts)
	// Preserve the main engine's authored allowlist when present. Only a
	// detector-only environment needs both generated installation bindings.
	if id == "gemini" && hasDetectorEnv && (data.Engine == nil || len(data.Engine.Env) == 0) {
		opts.EngineConfig = new(*opts.EngineConfig)
		opts.EngineConfig.Env = maps.Clone(opts.EngineConfig.Env)
		opts.EngineConfig.Env["GH_AW_GEMINI_BASE_CONFIG"] = NewGeminiEngine().geminiBaseConfigJSON(setup)
	}
	if _, imported := engine.(*BehaviorDefinedEngine); imported && !isThreatDetectionCapableEngineID(id) {
		opts.BashCommand = "threat_detection_result"
	}
	opts.Model = resolveThreatDetectionModel(data, id, engine)
	originalID := engineConfigID(data.Engine)
	if so := data.SafeOutputs; so != nil && so.ThreatDetection != nil {
		if override := so.ThreatDetection.EngineConfig; override != nil && override.ID != "" {
			originalID = override.ID
		}
	}
	if originalID == "pi" && id != "pi" {
		opts.Model = extractPiModelID(opts.Model)
	}
	opts.Execution = true
	opts.CodexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, id)
	opts.HostPublishesDetectorCandidate = detectorUsesHostPublication(id) || opts.CodexDetectorAWFSandbox
	cfg := SandboxConfig{Agent: opts.Agent}
	if !opts.HostPublishesDetectorCandidate {
		cfg = cfg.WithAgentMounts(threatDetectionRWMount)
	}
	if !data.Runner.IsArcDind() {
		cfg = cfg.WithAgentMounts(constants.ThreatDetectionInputDir + ":" + constants.ThreatDetectionInputDir + ":ro")
	}
	opts.Agent = cfg.Agent
	return preparedDetector{setup: setup, execution: agentrun.NewDetection(data, opts)}
}

func detectionBaseOptions(data *WorkflowData, id string, pins actionPinServices) detectorSettings {
	run := workflowEngineSettings(data)
	if id == "" {
		id = engineConfigID(data.Engine)
	}
	if id == "" {
		id = "claude"
	}
	agent := &AgentSandboxConfig{
		Type:            SandboxTypeAWF,
		ChecksumsSHA256: getAWFChecksumsSHA256(data),
		Images:          maps.Clone(getSandboxAgentImagesWithCache(run, pins.effectiveCache())),
		CACert:          resolveThreatDetectionCACert(data, id),
	}
	delete(agent.Images, awfImageRoleRouter)
	opts := detectorSettings{
		Host: pins.runHost(), EngineConfig: &EngineConfig{ID: id},
		TimeoutMinutes: resolveDetectionJobTimeoutValue(data.Jobs),
		Agent:          agent, Firewall: effectiveFirewallConfig(data.Sandbox, data.Network),
	}
	// Detection always uses the built-in runtime, even for a matching imported ID.
	opts.Host.ResolveRuntime = (*EngineRegistry)(nil).runRuntime
	if opts.Firewall != nil {
		agent.Version = opts.Firewall.Version
	}
	if sameThreatDetectionEngine(data, id) {
		agent.Targets = cloneAgentAPITargets(data)
		opts.Aliases = modelpolicy.MergeAliases(nil, data.ModelPolicy.Aliases, nil)
		if usesConnectorInference(run) {
			agent.ModelFallback = new("false")
		}
	} else {
		opts.Aliases = MergeImportedModelAliases(nil, nil)
	}
	if isOTLPEnabled(data) {
		opts.ExcludedEnv = opts.ExcludedEnv.Append(otlpSandboxExcludedEnvVarNames...)
	}
	if len(agent.Images) == 0 {
		agent.Images = buildThreatDetectionContainerImagesWithPins(agentrun.DetectionSettings(data, opts), pins)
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
