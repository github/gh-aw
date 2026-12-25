package agentrun

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	"github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/model"
)

// Runtime is the part of a registered engine used during rendering.
type Runtime interface {
	GetID() string
	GetCapabilities() model.EngineCapabilities
	GetRequiredSecretNames(*EngineRun) []string
}

// Host keeps registry lookup and diagnostic delivery in the compiler.
type Host struct {
	ResolveRuntime       func(string) Runtime
	EmitDiagnostic       func(string)
	EmittedVersion       string
	ContainerPinMappings map[string]string
}

// MainOptions are compiler decisions not stored on the resolved workflow.
type MainOptions struct {
	Host                                                             Host
	SafeOutputsEnabled, BrokerTasks, BrokerSafeOutputs               bool
	WorkflowCallNetworkAllowed, AdaptiveRouting, SkipTimeoutHeadroom bool
	ActionPinMappings, ActionPinPrefixes                             map[string]string
	StrictMode, AllowActionRefs, GHES, ValidateAWFConfig             bool
	AgentJobCapMinutes                                               int
	AllowedDomains                                                   *string
	OTLPEnabled                                                      bool
	PromptIsolation                                                  string
	SafeOutputsConfigured, StageSafeOutputArtifacts                  bool
	SafeOutputEnv                                                    map[string]string
}

// EngineRun describes one engine invocation, never the entire source workflow.
type EngineRun struct {
	phase                                                   string
	host                                                    Host
	main                                                    MainOptions
	name, workflowID, model, promptPath, env                string
	engineConfig                                            *model.EngineConfig
	engineDefinition                                        *model.EngineDefinition
	tools                                                   *model.ToolsConfig
	webFetchFallback                                        bool
	subAgents                                               []parser.InlineSubAgent
	connectorInference                                      bool
	connectorDomains, azureReaderSecrets                    []string
	copilotRequestsWrite, admissionOutputs                  bool
	timeoutMinutes, servicePortExpressions                  string
	runsOn, container                                       any
	actionPinSourceVersions                                 map[string]string
	creditExpression                                        string
	features                                                map[string]any
	skipQuestions                                           []string
	codexDetectorAWFSandbox, hostPublishesDetectorCandidate bool
	modelPolicy                                             modelpolicy.Resolved
	network                                                 network.Config
	sandbox                                                 sandbox.Config
	budgets                                                 budgets.Config
	enclaves                                                enclaves.Config
	excludedEnv                                             excludedenv.Config
	experiments                                             experiments.Config
	mcpScripts                                              mcpscripts.Config
	plugins                                                 plugins.Config
	runner                                                  runner.Config
	runtimes                                                runtimes.Resolved
	tokenBroker                                             tokenbroker.Resolved
}

// ProviderSettings supplies provider hooks with the authored engine before workflow assembly.
func ProviderSettings(host Host, config *model.EngineConfig, definition *model.EngineDefinition, name string, aliases map[string][]string) *EngineRun {
	return &EngineRun{
		phase: "agent", host: host, engineConfig: config, engineDefinition: definition,
		model: name, modelPolicy: modelpolicy.Resolved{Aliases: aliases}, promptPath: constants.AwPromptsFile,
	}
}

func WebFetchSettings(config *model.EngineConfig, name string, agent sandbox.Config, net network.Config) *EngineRun {
	return &EngineRun{phase: "agent", engineConfig: config, model: name, sandbox: agent, network: net}
}

func NewMain(data *model.Workflow, opts MainOptions) *EngineRun {
	r := MainSettings(data, snapshot(opts))
	if r == nil {
		return nil
	}
	r.engineConfig = snapshot(r.engineConfig)
	r.engineDefinition = snapshot(r.engineDefinition)
	r.runsOn = snapshot(r.runsOn)
	r.container = snapshot(r.container)
	r.tools = snapshot(r.tools)
	r.subAgents = snapshot(r.subAgents)
	r.actionPinSourceVersions = maps.Clone(r.actionPinSourceVersions)
	r.skipQuestions = slices.Clone(r.skipQuestions)
	r.features = snapshot(r.features)
	r.modelPolicy = snapshot(r.modelPolicy)
	r.network = r.network.Clone()
	r.sandbox = r.sandbox.Clone()
	r.enclaves = snapshot(r.enclaves)
	r.excludedEnv = snapshot(r.excludedEnv)
	r.experiments = snapshot(r.experiments)
	r.mcpScripts = snapshot(r.mcpScripts)
	r.plugins = snapshot(r.plugins)
	r.runtimes = snapshot(r.runtimes)
	r.tokenBroker = snapshot(r.tokenBroker)
	return r
}

// MainSettings borrows the resolved model for synchronous policy checks.
// Copy only what a check reads, not the full alias catalogue on every lookup.
// Use NewMain for an execution that outlives the current model revision.
func MainSettings(data *model.Workflow, opts MainOptions) *EngineRun {
	if data == nil {
		return nil
	}
	r := &EngineRun{
		phase: "agent", host: opts.Host, main: opts,
		name: data.DisplayName, workflowID: data.WorkflowID, model: data.Model,
		engineConfig: data.Engine, engineDefinition: data.SelectedEngine(),
		promptPath: constants.AwPromptsFile, env: data.Env.YAML,
		tools: data.Tools, webFetchFallback: data.WebFetchFallback,
		subAgents:            data.SubAgents,
		copilotRequestsWrite: data.Permissions.HasCopilotRequestsWrite(),
		timeoutMinutes:       data.TimeoutMinutes, runsOn: data.RunsOn, container: data.Container,
		servicePortExpressions:  data.ServicePortExpressions,
		actionPinSourceVersions: data.Document.ActionPinSourceVersions,
		skipQuestions:           data.SkipIfDecision.Questions, admissionOutputs: data.Triggers.RunGating.Admission,
		features: data.WorkflowPolicy.Features, creditExpression: data.Budgets.EffectiveCreditExpression(),
		modelPolicy: data.ModelPolicy, network: data.Network, sandbox: data.Sandbox,
		budgets: data.Budgets, enclaves: data.Enclaves, excludedEnv: data.ExcludedEnv,
		experiments: data.Experiments, mcpScripts: data.MCPScripts,
		plugins: data.Plugins, runner: data.Runner, runtimes: data.Runtimes, tokenBroker: data.TokenBroker,
	}
	r.modelPolicy.AdaptiveSetting.Enabled = opts.AdaptiveRouting
	r.projectConnectors(data.Connectors)
	return r
}

// A run needs the selected routes, never a connector plan or its private state.
func (r *EngineRun) projectConnectors(state model.ConnectorState) {
	for _, alias := range sliceutil.SortedKeys(state.Resolved) {
		config := state.Resolved[alias]
		if config == nil {
			continue
		}
		if config.Inference != nil {
			r.connectorInference = true
			r.connectorDomains = append(r.connectorDomains, config.Inference.AllowedDomains...)
		}
		if config.Agent == nil || len(config.AzureOIDC) == 0 {
			continue
		}
		for _, secret := range config.Agent.Secrets() {
			if config.AzureRoute(secret) != nil {
				r.azureReaderSecrets = append(r.azureReaderSecrets, secret)
			}
		}
	}
	slices.Sort(r.azureReaderSecrets)
	r.azureReaderSecrets = slices.Compact(r.azureReaderSecrets)
}

// DetectionOptions cannot grant agent tools, MCP servers, or skip questions.
type DetectionOptions struct {
	Host                                                               Host
	EngineConfig                                                       *model.EngineConfig
	Model, TimeoutMinutes                                              string
	Agent                                                              *sandbox.AgentConfig
	Firewall                                                           *network.FirewallConfig
	Aliases                                                            map[string][]string
	ExcludedEnv                                                        excludedenv.Config
	Budgets                                                            budgets.Config
	Execution, CodexDetectorAWFSandbox, HostPublishesDetectorCandidate bool
	BashCommand                                                        string
	Edit                                                               bool
	GitHubMode                                                         model.GitHubMCPMode
}

// NewDetection requires the resolved workflow supplying the inherited grants.
func NewDetection(data *model.Workflow, opts DetectionOptions) *EngineRun {
	r := DetectionSettings(data, snapshot(opts))
	r.tokenBroker = snapshot(r.tokenBroker)
	r.features = snapshot(r.features)
	r.modelPolicy.Costs = snapshot(r.modelPolicy.Costs)
	r.modelPolicy.DefaultPricing = snapshot(r.modelPolicy.DefaultPricing)
	return r
}

// DetectionSettings borrows policy inputs for synchronous checks, like MainSettings.
func DetectionSettings(data *model.Workflow, opts DetectionOptions) *EngineRun {
	r := &EngineRun{
		phase: "detection", host: opts.Host,
		engineConfig: opts.EngineConfig, model: opts.Model,
		copilotRequestsWrite: data.Permissions.HasCopilotRequestsWrite(),
		timeoutMinutes:       opts.TimeoutMinutes, admissionOutputs: data.Triggers.RunGating.Admission,
		sandbox: sandbox.Config{Agent: opts.Agent},
		network: network.Config{}.WithFirewall(opts.Firewall),
		budgets: opts.Budgets, excludedEnv: opts.ExcludedEnv,
		tokenBroker: data.TokenBroker, runner: data.Runner,
		features:                       data.WorkflowPolicy.Features,
		codexDetectorAWFSandbox:        opts.CodexDetectorAWFSandbox,
		hostPublishesDetectorCandidate: opts.HostPublishesDetectorCandidate,
	}
	r.modelPolicy.Costs = data.ModelPolicy.Costs
	r.modelPolicy.Aliases = opts.Aliases
	if opts.BashCommand != "" {
		r.tools = &model.ToolsConfig{Bash: &model.BashToolConfig{AllowedCommands: []string{opts.BashCommand}}}
		if opts.Edit {
			r.tools.Edit = &model.EditToolConfig{Object: true}
		}
	} else if opts.GitHubMode != "" {
		r.tools = &model.ToolsConfig{GitHub: &model.GitHubToolConfig{Mode: opts.GitHubMode, ReadOnly: true}}
	}
	if opts.Execution {
		// Bundled execution keeps the pinned sandbox version, not legacy firewall flags.
		r.network = network.Config{ExplicitlyDefined: true, Blocked: slices.Clone(data.Network.Blocked)}
		r.promptPath = constants.ThreatDetectionInputDir
		r.modelPolicy.DefaultPricing = data.ModelPolicy.DefaultPricing
	}
	return r
}

// NewEvalsEngine projects the legacy engine rendering path. Standalone
// Decisions uses NewDecisions and never receives an engine configuration.
func NewEvalsEngine(data *model.Workflow, host Host, proxy model.GitHubMCPMode) *EngineRun {
	r := &EngineRun{
		phase: "evals", host: snapshot(host), model: data.Model,
		sandbox: data.Sandbox.Clone(), budgets: data.Budgets,
		admissionOutputs: data.Triggers.RunGating.Admission,
	}
	if data.Engine != nil {
		r.engineConfig = &model.EngineConfig{ID: data.Engine.ID, LLMProvider: data.Engine.LLMProvider}
	}
	if proxy != "" {
		r.tools = &model.ToolsConfig{GitHub: &model.GitHubToolConfig{Mode: proxy, ReadOnly: true}}
	}
	return r
}

func (r *EngineRun) ResolvedRuntime() Runtime {
	if r == nil || r.host.ResolveRuntime == nil {
		return nil
	}
	id := ""
	if r.engineConfig != nil {
		id = r.engineConfig.ID
	}
	if r.engineDefinition != nil && r.engineDefinition.RuntimeID != "" {
		id = r.engineDefinition.RuntimeID
	}
	return r.host.ResolveRuntime(id)
}

func (r *EngineRun) EmitDiagnostic(line string) {
	if r.host.EmitDiagnostic == nil {
		logger.New("workflow:agentrun").Print(line)
		return
	}
	r.host.EmitDiagnostic(line)
}

func (r *EngineRun) EmittedVersion() string                    { return r.host.EmittedVersion }
func (r *EngineRun) Phase() string                             { return r.phase }
func (r *EngineRun) Name() string                              { return r.name }
func (r *EngineRun) WorkflowID() string                        { return r.workflowID }
func (r *EngineRun) EngineConfig() *model.EngineConfig         { return snapshot(r.engineConfig) }
func (r *EngineRun) EngineDefinition() *model.EngineDefinition { return snapshot(r.engineDefinition) }
func (r *EngineRun) Model() string                             { return r.model }
func (r *EngineRun) PromptPath() string                        { return r.promptPath }
func (r *EngineRun) Env() string                               { return r.env }
func (r *EngineRun) Tools() *model.ToolsConfig                 { return snapshot(r.tools) }
func (r *EngineRun) WebFetchFallback() bool                    { return r.webFetchFallback }
func (r *EngineRun) SubAgents() []parser.InlineSubAgent        { return snapshot(r.subAgents) }
func (r *EngineRun) UsesConnectorInference() bool              { return r.connectorInference }
func (r *EngineRun) ConnectorDomains() []string                { return slices.Clone(r.connectorDomains) }
func (r *EngineRun) AzureReaderSecrets() []string              { return slices.Clone(r.azureReaderSecrets) }
func (r *EngineRun) SafeOutputsConfigured() bool               { return r.main.SafeOutputsConfigured }
func (r *EngineRun) SafeOutputsEnabled() bool                  { return r.main.SafeOutputsEnabled }
func (r *EngineRun) BrokerTasks() bool                         { return r.main.BrokerTasks }
func (r *EngineRun) BrokerSafeOutputs() bool                   { return r.main.BrokerSafeOutputs }
func (r *EngineRun) StageSafeOutputArtifacts() bool            { return r.main.StageSafeOutputArtifacts }
func (r *EngineRun) SafeOutputEnv() map[string]string          { return maps.Clone(r.main.SafeOutputEnv) }
func (r *EngineRun) CopilotRequestsWrite() bool                { return r.copilotRequestsWrite }
func (r *EngineRun) WorkflowCallNetworkAllowed() bool          { return r.main.WorkflowCallNetworkAllowed }
func (r *EngineRun) TimeoutMinutes() string {
	if r == nil {
		return ""
	}
	return r.timeoutMinutes
}
func (r *EngineRun) AgentJobCapMinutes() int        { return r.main.AgentJobCapMinutes }
func (r *EngineRun) RunsOn() any                    { return snapshot(r.runsOn) }
func (r *EngineRun) Container() any                 { return snapshot(r.container) }
func (r *EngineRun) ServicePortExpressions() string { return r.servicePortExpressions }
func (r *EngineRun) ValidateAWFConfig() bool        { return r.main.ValidateAWFConfig }
func (r *EngineRun) ActionPinMappings() map[string]string {
	return maps.Clone(r.main.ActionPinMappings)
}
func (r *EngineRun) ActionPinPrefixes() map[string]string {
	return maps.Clone(r.main.ActionPinPrefixes)
}
func (r *EngineRun) ActionPinSourceVersions() map[string]string {
	return maps.Clone(r.actionPinSourceVersions)
}
func (r *EngineRun) StrictMode() bool      { return r.main.StrictMode }
func (r *EngineRun) AllowActionRefs() bool { return r.main.AllowActionRefs }
func (r *EngineRun) GHES() bool            { return r.main.GHES }
func (r *EngineRun) ContainerPinMappings() map[string]string {
	return maps.Clone(r.host.ContainerPinMappings)
}
func (r *EngineRun) AdmissionOutputs() bool    { return r.admissionOutputs }
func (r *EngineRun) CreditExpression() string  { return r.creditExpression }
func (r *EngineRun) SkipTimeoutHeadroom() bool { return r.main.SkipTimeoutHeadroom }
func (r *EngineRun) Features() map[string]any {
	if r == nil {
		return nil
	}
	return snapshot(r.features)
}
func (r *EngineRun) OTLPEnabled() bool                    { return r.main.OTLPEnabled }
func (r *EngineRun) PromptIsolation() string              { return r.main.PromptIsolation }
func (r *EngineRun) SkipQuestions() []string              { return slices.Clone(r.skipQuestions) }
func (r *EngineRun) CodexDetectorAWFSandbox() bool        { return r.codexDetectorAWFSandbox }
func (r *EngineRun) HostPublishesDetectorCandidate() bool { return r.hostPublishesDetectorCandidate }
func (r *EngineRun) ModelPolicy() modelpolicy.Resolved    { return snapshot(r.modelPolicy) }
func (r *EngineRun) Network() network.Config              { return r.network.Clone() }
func (r *EngineRun) Sandbox() sandbox.Config              { return r.sandbox.Clone() }
func (r *EngineRun) Budgets() budgets.Config              { return r.budgets }
func (r *EngineRun) Enclaves() enclaves.Config            { return snapshot(r.enclaves) }
func (r *EngineRun) ExcludedEnv() excludedenv.Config      { return snapshot(r.excludedEnv) }
func (r *EngineRun) Experiments() experiments.Config      { return snapshot(r.experiments) }
func (r *EngineRun) MCPScripts() mcpscripts.Config        { return snapshot(r.mcpScripts) }
func (r *EngineRun) Plugins() plugins.Config              { return snapshot(r.plugins) }
func (r *EngineRun) Runner() runner.Config                { return r.runner }
func (r *EngineRun) Runtimes() runtimes.Resolved          { return snapshot(r.runtimes) }
func (r *EngineRun) TokenBroker() tokenbroker.Resolved    { return snapshot(r.tokenBroker) }

func (r *EngineRun) CachedAllowedDomains() (string, bool) {
	if r == nil || r.main.AllowedDomains == nil {
		return "", false
	}
	return *r.main.AllowedDomains, true
}

func (r *EngineRun) toolsOrEmpty() *model.ToolsConfig {
	if r != nil && r.tools != nil {
		return r.tools
	}
	return &model.ToolsConfig{}
}

func (r *EngineRun) EffectiveTools() *model.ToolsConfig { return snapshot(r.toolsOrEmpty()) }
func (r *EngineRun) ToolsTimeout() string               { return r.toolsOrEmpty().ResolvedTimeout }
func (r *EngineRun) ToolsStartupTimeout() string        { return r.toolsOrEmpty().ResolvedStartupTimeout }
func (r *EngineRun) Memory() memory.Config              { return snapshot(r.toolsOrEmpty().Memory) }
func (r *EngineRun) WorkQueue() workqueue.Resolved      { return snapshot(r.toolsOrEmpty().WorkQueue) }
func (r *EngineRun) EngineVisibleTools() map[string]any {
	tools := r.toolsOrEmpty()
	return snapshot(tools.EngineVisibleTools(tools.WorkQueue.Enabled()))
}
