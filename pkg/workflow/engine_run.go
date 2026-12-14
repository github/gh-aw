package workflow

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
)

// EngineRun describes one engine invocation. Detection must construct its own
// run rather than inheriting the main agent's tools, mounts or retry policy.
type EngineRun struct {
	phase                          string
	detectorPath                   detectionPath
	EngineID                       string
	Model                          string
	ModelPolicy                    modelpolicy.Resolved
	PromptPath                     string
	Network                        NetworkPermissions
	Sandbox                        SandboxConfig
	Budgets                        budgets.Config
	HarnessMaxRetries              string
	Env                            map[string]string
	Tools                          []string
	MCPServers                     []string
	SkipQuestions                  []string
	detectorConfig                 *EngineConfig
	codexDetectorAWFSandbox        bool
	hostPublishesDetectorCandidate bool
}

func newMainEngineRun(data *WorkflowData) EngineRun {
	run := EngineRun{
		phase:         runPhaseAgent,
		EngineID:      ResolveEngineID(data),
		Model:         data.Model,
		ModelPolicy:   data.Slices.ModelPolicy,
		PromptPath:    constants.AwPromptsFile,
		Network:       data.Slices.Network.Clone(),
		Sandbox:       data.Slices.Sandbox.Clone(),
		Budgets:       data.Slices.Budgets,
		Tools:         data.Tools.GetToolNames(),
		MCPServers:    slices.Sorted(maps.Keys(data.effectiveTools().resolvedMCPServers)),
		Env:           maps.Clone(getEngineEnvOverrides(data)),
		SkipQuestions: slices.Clone(data.Slices.SkipIfDecision.Questions),
	}
	if data.EngineConfig != nil {
		run.HarnessMaxRetries = data.EngineConfig.HarnessMaxRetries
	}
	return run
}

type detectionPath int

const (
	inlineDetection detectionPath = iota
	bundledDetection
)

// newDetectionEngineRun selects execution policy independently of the main
// agent. In particular, neither its tool grants nor its MCP servers are inputs.
func (c *Compiler) newDetectionEngineRun(data *WorkflowData, engine CodingAgentEngine, path detectionPath) EngineRun {
	id := engine.GetID()
	run := newDetectorSetup(data, id, path, c.pinServices())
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

	run.Network.ExplicitlyDefined = true
	run.Network.Blocked = slices.Clone(data.Slices.Network.Blocked)
	run.PromptPath = constants.AwPromptsFile
	if path == inlineDetection {
		return run
	}

	c.resolveDetectorVersion(data, run.detectorConfig)
	run.PromptPath = constants.ThreatDetectionInputDir
	run.ModelPolicy.DefaultPricing = data.Slices.ModelPolicy.DefaultPricing
	run.codexDetectorAWFSandbox = useCodexDetectorAWFSandbox(data, id)
	run.hostPublishesDetectorCandidate = detectorUsesHostPublication(id) || run.codexDetectorAWFSandbox
	if !run.hostPublishesDetectorCandidate {
		run.Sandbox = run.Sandbox.WithAgentMounts(threatDetectionRWMount)
	}
	if !isArcDindTopology(data) {
		run.Sandbox = run.Sandbox.WithAgentMounts(run.PromptPath + ":" + run.PromptPath + ":ro")
	}
	return run
}

func newDetectionBase(data *WorkflowData, id string, pins actionPinServices) EngineRun {
	agent := &AgentSandboxConfig{
		Type:            SandboxTypeAWF,
		ChecksumsSHA256: getAWFChecksumsSHA256(data),
		Images:          maps.Clone(getSandboxAgentImagesWithCache(data, pins.effectiveCache())),
		CACert:          resolveThreatDetectionCACert(data, id),
	}
	delete(agent.Images, awfImageRoleRouter)
	run := EngineRun{
		phase:    runPhaseDetection,
		EngineID: id,
		Sandbox:  SandboxConfig{Agent: agent},
		Network:  NetworkPermissions{}.WithFirewall(getFirewallConfig(data)),
	}
	if fw := run.Network.Firewall; fw != nil {
		agent.Version = fw.Version
	}
	run.ModelPolicy.Costs = data.Slices.ModelPolicy.Costs
	if sameThreatDetectionEngine(data, id) {
		agent.Targets = cloneAgentAPITargets(data)
		run.ModelPolicy.Aliases = modelpolicy.MergeAliases(nil, data.Slices.ModelPolicy.Aliases, nil)
		if usesConnectorInference(data) {
			disabled := "false"
			agent.ModelFallback = &disabled
		}
	} else {
		run.ModelPolicy.Aliases = MergeImportedModelAliases(nil, nil)
	}
	return run
}

func newDetectorSetup(data *WorkflowData, id string, path detectionPath, pins actionPinServices) EngineRun {
	run := newDetectionBase(data, id, pins)
	run.detectorPath = path
	config := resolveExternalDetectorEngineConfig(data, id)
	run.detectorConfig = config
	run.Env = mergeThreatDetectionEngineEnv(data, id, config.Env)
	run.HarnessMaxRetries = config.HarnessMaxRetries
	if run.HarnessMaxRetries == "" {
		run.HarnessMaxRetries = "0"
	}
	run.Budgets = buildDetectionBudgets(data)
	run.Tools = []string{"bash"}
	if path == inlineDetection {
		resetDetectionEngineTaskSettings(config)
		if config.APITarget == "" && data.EngineConfig != nil && ResolveEngineID(data) == id {
			config.APITarget = data.EngineConfig.APITarget
		}
		return run
	}

	if id == "gemini" {
		run.Tools = append(run.Tools, "edit")
	}
	if config.deprecatedMaxTurns != "" {
		run.Budgets.MaxTurns = config.deprecatedMaxTurns
	}
	applyDetectorProxyLimit(data, &run.Budgets, id)
	return run
}

// The shared engine and AWF renderers still require WorkflowData. Start empty
// and project only the run's policy plus the job context those renderers need.
func (run *EngineRun) detectionSetupData(data *WorkflowData, pins actionPinServices) *WorkflowData {
	d := &WorkflowData{
		AI:                   run.EngineID,
		IsDetectionRun:       run.phase == runPhaseDetection,
		Jobs:                 data.Jobs,
		Permissions:          data.Permissions,
		ParsedFrontmatter:    data.ParsedFrontmatter,
		TimeoutMinutes:       "timeout-minutes: " + resolveDetectionJobTimeoutValue(data),
		ContainerPinMappings: maps.Clone(data.ContainerPinMappings),
		Slices: FeatureSlices{
			Sandbox:        run.Sandbox,
			Network:        run.Network,
			ModelPolicy:    run.ModelPolicy,
			Budgets:        run.Budgets,
			WorkflowPolicy: data.Slices.WorkflowPolicy,
			RunGating:      rungating.Resolved{Admission: admissionBudgetOutputsEnabled(data)},
			TokenBroker:    data.Slices.TokenBroker,
			Runner:         data.Slices.Runner,
		},
	}
	if isOTLPEnabled(data) {
		d.Slices.ExcludedEnv = d.Slices.ExcludedEnv.Append(otlpSandboxExcludedEnvVarNames...)
	}
	if len(d.Slices.Sandbox.Agent.Images) == 0 {
		d.Slices.Sandbox.Agent.Images = buildThreatDetectionContainerImagesWithPins(d, pins)
	}
	if run.detectorConfig == nil {
		return d
	}
	config := *run.detectorConfig
	config.Env = maps.Clone(run.Env)
	config.HarnessMaxRetries = run.HarnessMaxRetries
	d.EngineConfig = &config
	d.Tools = &ToolsConfig{}
	for _, tool := range run.Tools {
		switch tool {
		case "bash":
			d.Tools.Bash = &BashToolConfig{AllowedCommands: []string{"*"}}
		case "edit":
			d.Tools.Edit = &EditToolConfig{object: true}
		}
	}
	if run.detectorPath == bundledDetection {
		configureBundledDetector(data, d)
	}
	return d
}

func (run *EngineRun) detectionRenderData(data *WorkflowData, pins actionPinServices) *WorkflowData {
	d := run.detectionSetupData(data, pins)
	if run.detectorPath == bundledDetection {
		// Gemini's detector-only env historically included the two installation
		// bindings when computing the execution allowlist. Use the prepared env
		// rather than relying on installation mutating the authored overrides.
		if run.EngineID == "gemini" && run.detectorConfig.Env != nil && len(getEngineEnvOverrides(data)) == 0 {
			d.EngineConfig.Env["GH_AW_GEMINI_BASE_CONFIG"] = NewGeminiEngine().geminiBaseConfigJSON(d)
		}
		// Bundled execution keeps the sandbox version but not legacy firewall arguments.
		d.Slices.Network.Firewall = nil
		d.codexDetectorAWFSandbox = run.codexDetectorAWFSandbox
		d.hostPublishesDetectorCandidate = run.hostPublishesDetectorCandidate
	}
	d.Model = run.Model
	return d
}
