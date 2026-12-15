package workflow

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

// EngineRun describes one engine invocation. Detection must construct its own
// run rather than inheriting the main agent's tools, mounts or retry policy.
type EngineRun struct {
	diagnosticSink
	phase                          string
	compiledVersion                string
	Name                           string
	WorkflowID                     string
	EngineConfig                   *EngineConfig
	engineDefinition               *EngineDefinition
	engineRegistry                 *EngineRegistry
	Model                          string
	PromptPath                     string
	Slices                         engineRunSlices
	Env                            string
	Tools                          *ToolsConfig
	webFetchFallback               bool
	ToolsTimeout                   string
	ToolsStartupTimeout            string
	SubAgents                      []parser.InlineSubAgent
	Connectors                     ConnectorState
	safeOutputsConfigured          bool
	safeOutputsEnabled             bool
	brokerTasks                    bool
	brokerSafeOutputs              bool
	stageSafeOutputArtifacts       bool
	safeOutputEnv                  map[string]string
	copilotRequestsWrite           bool
	workflowCallNetworkAllowed     bool
	TimeoutMinutes                 string
	agentJobCapMinutes             int
	RunsOn                         string
	Container                      string
	ServicePortExpressions         string
	ValidateAWFConfig              bool
	ActionPinMappings              map[string]string
	ActionPinPrefixes              map[string]string
	ActionPinSourceVersions        map[string]string
	StrictMode                     bool
	AllowActionRefs                bool
	GHES                           bool
	allowedDomains                 *string
	ContainerPinMappings           map[string]string
	admissionOutputs               bool
	creditExpression               string
	skipTimeoutHeadroom            bool
	features                       map[string]any
	otlpEnabled                    bool
	promptIsolation                string
	SkipQuestions                  []string
	codexDetectorAWFSandbox        bool
	hostPublishesDetectorCandidate bool
}

type engineRunSlices struct {
	ModelPolicy modelpolicy.Resolved
	Network     NetworkPermissions
	Sandbox     SandboxConfig
	Budgets     budgets.Config
	Enclaves    enclaves.Config
	ExcludedEnv excludedenv.Config
	Experiments experiments.Config
	MCPScripts  mcpscripts.Config
	Memory      memory.Config
	Plugins     plugins.Config
	Runner      runner.Config
	Runtimes    runtimes.Resolved
	TokenBroker tokenbroker.Resolved
	WorkQueue   workqueueslice.Resolved
}

// Shared policy checks run during workflow validation as well as rendering.
// Renderers take only the concrete run, never the source workflow.
type engineInput interface {
	engineSettings() *EngineRun
	engineVisibleTools() map[string]any
}

func engineSettings(input engineInput) *EngineRun {
	if input == nil {
		return nil
	}
	return input.engineSettings()
}

func (run *EngineRun) engineSettings() *EngineRun { return run }

func (run *EngineRun) resolvedRuntime() CodingAgentEngine {
	if run == nil {
		return nil
	}
	id := ResolveEngineID(run)
	if run.engineRegistry == nil {
		return builtinEngine(id)
	}
	if run.engineDefinition != nil && run.engineDefinition.RuntimeID != "" {
		id = run.engineDefinition.RuntimeID
	}
	if id == "" {
		return nil
	}
	engine, err := run.engineRegistry.GetEngine(id)
	if err != nil {
		engine, _ = run.engineRegistry.GetEngineByPrefix(id)
	}
	return engine
}

func (run *EngineRun) emittedVersion() string {
	if run != nil && run.compiledVersion != "" {
		return run.compiledVersion
	}
	return defaultCompilerBuild().emittedVersion()
}

func (run *EngineRun) engineVisibleTools() map[string]any {
	return run.effectiveTools().engineVisibleTools(run.Slices.WorkQueue.Enabled())
}

func (data *WorkflowData) engineSettings() *EngineRun {
	if data == nil {
		return nil
	}
	s := &data.Slices
	run := &EngineRun{
		phase: runPhaseAgent, Name: data.Name, WorkflowID: data.WorkflowID,
		EngineConfig: data.EngineConfig, engineDefinition: data.engineDefinition, Model: data.Model,
		PromptPath: constants.AwPromptsFile, Env: data.Env,
		Tools: data.Tools, webFetchFallback: data.webFetchFallback,
		ToolsTimeout: data.ToolsTimeout, ToolsStartupTimeout: data.ToolsStartupTimeout,
		SubAgents: data.SubAgents, Connectors: data.Connectors,
		safeOutputsEnabled: HasSafeOutputsEnabled(data.SafeOutputs),
		brokerTasks:        usesTokenBrokerTasks(data), brokerSafeOutputs: usesTokenBrokerSafeOutputs(data),
		copilotRequestsWrite:       data.Permissions.HasCopilotRequestsWrite(),
		workflowCallNetworkAllowed: s.Network.AllowedInput && hasWorkflowCallTrigger(data.Triggers.YAML),
		TimeoutMinutes:             data.TimeoutMinutes, RunsOn: data.RunsOn, Container: data.Container, ServicePortExpressions: data.ServicePortExpressions,
		ActionPinSourceVersions: data.ActionPinSourceVersions,
		SkipQuestions:           s.SkipIfDecision.Questions, admissionOutputs: admissionBudgetOutputsEnabled(data),
		features: s.WorkflowPolicy.Features, skipTimeoutHeadroom: s.WorkflowPolicy.UseSamples,
		Slices: engineRunSlices{
			ModelPolicy: s.ModelPolicy, Network: s.Network, Sandbox: s.Sandbox, Budgets: s.Budgets,
			Enclaves: s.Enclaves, ExcludedEnv: s.ExcludedEnv, Experiments: s.Experiments,
			MCPScripts: s.MCPScripts, Memory: s.Memory, Plugins: s.Plugins, Runner: s.Runner,
			Runtimes: s.Runtimes, TokenBroker: s.TokenBroker, WorkQueue: s.WorkQueue,
		},
	}
	if data.engineCatalog != nil {
		run.engineRegistry = data.engineCatalog.registry
	}
	run.Slices.ModelPolicy.AdaptiveRouting = adaptiveRoutingActive(data)
	if data.DryRun && s.Budgets.MaxAICredits.IsExpression() {
		run.creditExpression = s.Budgets.MaxAICredits.Expression
	}
	return run
}

// NewMainEngineRun projects execution grants after tool defaults and MCP setup.
func NewMainEngineRun(data *WorkflowData) *EngineRun {
	return newMainEngineRun(data, actionPinServices{})
}

func newMainEngineRun(data *WorkflowData, pins actionPinServices) *EngineRun {
	run := pins.settings(data)
	if run == nil {
		return nil
	}
	run.diagnosticSink = pins.diagnosticSink
	run.agentJobCapMinutes, _ = builtinJobTimeoutOverrideMinutes(data, string(constants.AgentJobName))
	run.compiledVersion = pins.compiledVersion
	if pins.allowedDomains != nil {
		if domains, ok := pins.allowedDomains(data); ok {
			run.allowedDomains = &domains
		}
	}
	run.Slices.Network = data.Slices.Network.Clone()
	run.Slices.Sandbox = data.Slices.Sandbox.Clone()
	run.SkipQuestions = slices.Clone(run.SkipQuestions)
	run.otlpEnabled = isOTLPEnabled(data)
	run.promptIsolation = systemPromptIsolation(data)
	if data.SafeOutputs != nil {
		run.safeOutputsConfigured = true
		run.stageSafeOutputArtifacts = usesSafeOutputsArtifactStaging(data.SafeOutputs)
		run.safeOutputEnv = map[string]string{}
		applySafeOutputEnvToMap(run.safeOutputEnv, data)
	}

	if data.EngineConfig != nil {
		cfg := *data.EngineConfig
		cfg.Env = maps.Clone(cfg.Env)
		run.EngineConfig = &cfg
	}
	return run
}

func (run *EngineRun) cachedAllowedDomains() (string, bool) {
	if run == nil || run.allowedDomains == nil {
		return "", false
	}
	return *run.allowedDomains, true
}

func (run *EngineRun) effectiveTools() *Tools {
	if run != nil && run.Tools != nil {
		return run.Tools
	}
	return &Tools{}
}

type detectionPath int

const (
	inlineDetection detectionPath = iota
	bundledDetection
)

// newDetectionEngineRun selects execution policy independently of the main
// agent. In particular, neither its tool grants nor its MCP servers are inputs.
func (c *Compiler) newDetectionEngineRun(data *WorkflowData, engine CodingAgentEngine, path detectionPath) *EngineRun {
	id := engine.GetID()
	run := newDetectorSetup(data, id, path, c.pinServices())
	if path == bundledDetection {
		hasDetectorEnv := run.EngineConfig.Env != nil
		configureBundledDetector(data, run)
		// Gemini's detector-only execution allowlist includes both installation bindings.
		if id == "gemini" && hasDetectorEnv && len(getEngineEnvOverrides(data)) == 0 {
			run.EngineConfig.Env["GH_AW_GEMINI_BASE_CONFIG"] = NewGeminiEngine().geminiBaseConfigJSON(run)
		}
	}
	run.Model = resolveThreatDetectionModel(data, id, engine)
	originalID := ResolveEngineID(data)
	if so := data.SafeOutputs; so != nil && so.ThreatDetection != nil {
		if override := so.ThreatDetection.EngineConfig; override != nil && override.ID != "" {
			originalID = override.ID
		}
	}
	if originalID == "pi" && (path == inlineDetection || id != "pi") {
		run.Model = extractPiModelID(run.Model)
	}

	run.Slices.Network.ExplicitlyDefined = true
	run.Slices.Network.Blocked = slices.Clone(data.Slices.Network.Blocked)
	run.PromptPath = constants.AwPromptsFile
	if path == inlineDetection {
		return run
	}

	c.resolveDetectorVersion(data, run.EngineConfig)
	run.PromptPath = constants.ThreatDetectionInputDir
	run.Slices.ModelPolicy.DefaultPricing = data.Slices.ModelPolicy.DefaultPricing
	run.codexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, id)
	run.hostPublishesDetectorCandidate = detectorUsesHostPublication(id) || run.codexDetectorAWFSandbox
	if !run.hostPublishesDetectorCandidate {
		run.Slices.Sandbox = run.Slices.Sandbox.WithAgentMounts(threatDetectionRWMount)
	}
	if !isArcDindTopology(data) {
		run.Slices.Sandbox = run.Slices.Sandbox.WithAgentMounts(run.PromptPath + ":" + run.PromptPath + ":ro")
	}
	// The bundled path retains the pinned sandbox version, not legacy firewall flags.
	run.Slices.Network.Firewall = nil
	return run
}

func newDetectionBase(data *WorkflowData, id string, pins actionPinServices) *EngineRun {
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
	run := &EngineRun{
		diagnosticSink:       pins.diagnosticSink,
		phase:                runPhaseDetection,
		compiledVersion:      pins.compiledVersion,
		EngineConfig:         &EngineConfig{ID: id},
		copilotRequestsWrite: data.Permissions.HasCopilotRequestsWrite(),
		TimeoutMinutes:       "timeout-minutes: " + resolveDetectionJobTimeoutValue(data),
		ContainerPinMappings: maps.Clone(pins.containers), admissionOutputs: admissionBudgetOutputsEnabled(data),
		Slices: engineRunSlices{
			Sandbox:     SandboxConfig{Agent: agent},
			Network:     NetworkPermissions{}.WithFirewall(getFirewallConfig(data)),
			TokenBroker: data.Slices.TokenBroker, Runner: data.Slices.Runner,
		},
		features: data.Slices.WorkflowPolicy.Features,
	}
	if fw := run.Slices.Network.Firewall; fw != nil {
		agent.Version = fw.Version
	}
	run.Slices.ModelPolicy.Costs = data.Slices.ModelPolicy.Costs
	if sameThreatDetectionEngine(data, id) {
		agent.Targets = cloneAgentAPITargets(data)
		run.Slices.ModelPolicy.Aliases = modelpolicy.MergeAliases(nil, data.Slices.ModelPolicy.Aliases, nil)
		if usesConnectorInference(data) {
			disabled := "false"
			agent.ModelFallback = &disabled
		}
	} else {
		run.Slices.ModelPolicy.Aliases = MergeImportedModelAliases(nil, nil)
	}
	if isOTLPEnabled(data) {
		run.Slices.ExcludedEnv = run.Slices.ExcludedEnv.Append(otlpSandboxExcludedEnvVarNames...)
	}
	if len(agent.Images) == 0 {
		agent.Images = buildThreatDetectionContainerImagesWithPins(run, pins)
	}
	return run
}

func newDetectorSetup(data *WorkflowData, id string, path detectionPath, pins actionPinServices) *EngineRun {
	run := newDetectionBase(data, id, pins)
	var config *EngineConfig
	if path == bundledDetection {
		config = bundledDetectorConfig(data, id)
	} else {
		config = resolveExternalDetectorEngineConfig(data, id)
	}
	run.EngineConfig = config
	config.Env = mergeThreatDetectionEngineEnv(data, id, config.Env)
	if config.HarnessMaxRetries == "" {
		config.HarnessMaxRetries = "0"
	}
	run.Slices.Budgets = buildDetectionBudgets(data)
	run.Tools = &ToolsConfig{Bash: &BashToolConfig{AllowedCommands: []string{"*"}}}
	if path == inlineDetection {
		retries := config.HarnessMaxRetries
		resetDetectionEngineTaskSettings(config)
		config.HarnessMaxRetries = retries
		if config.APITarget == "" && data.EngineConfig != nil && ResolveEngineID(data) == id {
			config.APITarget = data.EngineConfig.APITarget
		}
		return run
	}

	if id == "gemini" {
		run.Tools.Edit = &EditToolConfig{object: true}
	}
	if config.deprecatedMaxTurns != "" {
		run.Slices.Budgets.MaxTurns = config.deprecatedMaxTurns
	}
	applyDetectorProxyLimit(data, &run.Slices.Budgets, id)
	return run
}
