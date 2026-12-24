package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// Only decisions needed across phases survive on the build. Routing is bound
// at entry for hashing, queue policy during preparation for jobs and the result,
// and admission at render time for activation, conclusion and the manifest.
type featureBindings struct {
	adaptive  modelpolicy.AdaptiveSetting
	queue     workqueueslice.Bound
	admission bool
}

func actionModeOverride(features map[string]any) ActionMode {
	value, _ := features["action-mode"].(string)
	return ActionMode(value)
}

type pinnedReferences struct {
	skills  skills.Config
	plugins plugins.Config
}

type workflowBindings struct {
	queue   *workqueueslice.Resolved
	refs    *pinnedReferences
	actions map[string]*SafeOutputActionConfig
}

// Bind into the supplied workflow. Compilation passes a private copy; init
// keeps the prepared workflow for maintenance generation.
func bindWorkflow(data *WorkflowData, bindings workflowBindings) {
	if refs := bindings.refs; refs != nil {
		data.Skills, data.Plugins = refs.skills, refs.plugins
	}
	if bindings.actions != nil {
		outputs := *data.SafeOutputs
		outputs.Actions = bindings.actions
		data.SafeOutputs = &outputs
	}
	if bindings.queue == nil {
		return
	}
	queue := *bindings.queue
	tools := *data.EffectiveTools()
	tools.WorkQueue = queue
	data.Tools = &tools
	if queue.IsWorker() {
		data.RunName = workQueueWorkerRunName
	}
	if safeoutputs.RequestContinuationRoute(data.SafeOutputs) == safeoutputs.RequestContinuationRouteDispatch {
		outputs := *data.SafeOutputs
		outputs.RequestContinuation = new(*outputs.RequestContinuation)
		data.SafeOutputs = &outputs
	}
}

// Routing must be bound before computing the generation hash, not just before
// job assembly. Explicit choices already passed declaration validation.
func (c *Compiler) bindAdaptiveRouting(data *WorkflowData) modelpolicy.AdaptiveSetting {
	repo, err := c.loadRepoConfig()
	adaptive := modelpolicy.Bind(data.ModelPolicy, err == nil && repo != nil && repo.AdaptiveRouting)
	if adaptive.Enabled && !adaptive.Explicit {
		if reason := adaptiveRoutingIneligibilityWithCache(data, c.actionCache); reason != "" {
			adaptiveRoutingLog.Printf("Repository default model-routing.adaptive skipped for %s: %s", data.WorkflowID, reason)
			adaptive.Enabled = false
		}
	}
	return adaptive
}

func (c *compilation) needsRoutingHash() bool {
	return c.compileState.features.adaptive.Enabled && !c.settings.useSamples && !c.settings.dryRun
}

// Bind the deadline against this source's prior lock for pre-activation and
// the header. Dry-run narrowing later drops engine admission overrides, not
// the admission checks themselves.
func (c *compilation) bindRenderFeatures(data *WorkflowData, path string) (*WorkflowData, error) {
	gates, _, err := c.settings.bindRunGating(data.Triggers.RunGating, path)
	if err != nil {
		return nil, err
	}
	features := &c.compileState.features
	features.admission = gates.Admission
	render := *data
	render.Triggers.RunGating.Admission = gates.Admission
	render.Triggers.RunGating.StopAfter = gates.StopTime
	render.ModelPolicy.AdaptiveSetting = features.adaptive
	if features.queue.Issues != nil {
		tools := *data.EffectiveTools()
		tools.WorkQueue.Config.Issues = features.queue.Issues
		render.Tools = &tools
	}
	return &render, nil
}

// trialPolicy holds host-supplied trial-mode settings bound at compile time,
// kept separate from dry-run restrictions and execution roles.
type trialPolicy struct {
	Enabled     bool
	LogicalRepo string
}

// dryRunEffects is the closed plan of emit-only dry-run effects applied during
// job assembly and YAML emission, separate from semantic WorkflowData narrowing.
type dryRunEffects struct {
	DisablePushJobs   bool
	DisableCustomJobs bool
	ReadOnlyCacheMode bool
	StripTelemetry    bool
}

// fixedOptions contains only values selected before reading a workflow.
type fixedOptions struct {
	compilerBuild
	defaultGHHost          string
	verbose                bool
	quiet                  bool // If true, suppress success messages (for interactive mode)
	batchMode              bool // If true, aggregate repetitive notices across workflows
	engineOverride         string
	customOutput           string // If set, output will be written to this path instead of default location
	skipValidation         bool   // If true, skip schema validation
	lint                   bool   // Enable in-memory Actions/AW AST linting for CLI compilation
	noEmit                 bool   // If true, validate without generating lock files
	readOnly               bool   // If true, prevent compilation from populating caches or pulling images
	verifyAuthorization    bool   // Requires offline, reproducible compiler inputs
	allowActionRefs        bool   // If true, unresolved action refs are warnings instead of errors
	approve                bool   // If true, approve safe update changes (skip safe update enforcement)
	refreshStopTime        bool   // If true, regenerate stop-after times instead of preserving existing ones
	forceRefreshActionPins bool   // If true, clear action cache and resolve all actions from GitHub API
	failFast               bool   // If true, stop at first validation error instead of collecting all errors
	actionTag              string // Override action SHA or tag for actions/setup (when set, overrides actionMode to release)
	actionsRepo            string // Override the external actions repository (default: github/gh-aw-actions)
	repositorySlugLocked   bool   // If true, repositorySlug was set via --schedule-seed and must not be overridden by per-file detection
	gitRoot                string // Git repository root directory (if set, used for action cache path)
	noLogo                 bool   // If true, omit only the ASCII logo from generated headers
	splitSet               bool   // Explicit mode overrides the existing lock
	inlinePrompt           bool   // If true, inline markdown content in YAML instead of using runtime-import macros (for Wasm builds)
	requireDocker          bool   // If true, fail validation when Docker is not available instead of silently skipping
	requireSelfHosted      bool   // If true, validate that every generated job selects a self-hosted runner
	ghesCompatFromCLI      bool   // If true, GHES compat was requested via --ghes CLI flag (takes precedence over aw.json)
}

// buildSettings is copied from the host and bound once for each workflow.
// Keep host strictness separate: pin resolution uses the host flag alone.
type buildSettings struct {
	fixedOptions
	actionMode           ActionMode // Mode for generating JavaScript steps (inline vs custom actions)
	skipHeader           bool       // If true, skip ASCII art header in generated YAML (for Wasm/editor mode)
	strictMode           bool       // If true, enforce strict validation requirements
	forceStaged          bool       // If true, force all safe-outputs into staged mode
	dryRun               bool       // If true, disable push jobs and conclusion issue/comment writes
	environmentOverride  string     // If set, override the environment on every generated job
	trialMode            bool       // If true, suppress safe outputs for trial mode execution
	trialLogicalRepoSlug string     // If set in trial mode, the logical repository to checkout
	useSamples           bool       // If true, replace the agentic step with a deterministic samples replay driver (hidden feature)
	split                bool       // Emit the central reusable workflow and caller contract
	ghesArtifactCompat   bool       // If true, emit GHES-compatible v3 pins for artifact actions
	workflowStrictMode   bool
	bound                bool
}

func (c *Compiler) bindBuildSettings(data *WorkflowData, file fileInputs) buildSettings {
	settings := c.buildSettings
	settings.split = file.split
	if data.SplitSet {
		settings.split = data.Split
	} else if data.Document.Source != nil {
		settings.split = data.WorkflowPolicy.Split
	}
	settings.workflowStrictMode = c.workflowStrict(data)
	settings.useSamples = c.effectiveUseSamples(data)
	settings.bound = true
	return settings
}

func (c *buildSettings) dryRunEffects() dryRunEffects {
	if c == nil || !c.dryRun {
		return dryRunEffects{}
	}
	return dryRunEffects{
		DisablePushJobs:   true,
		DisableCustomJobs: true,
		ReadOnlyCacheMode: true,
		StripTelemetry:    true,
	}
}

func (c *operation) hostStrictForced() bool {
	if c == nil {
		return false
	}
	if c.effectiveStrictMode() {
		return true
	}
	repoConfig, err := c.loadRepoConfig()
	return err == nil && repoConfig != nil && repoConfig.Strict
}

func (c *operation) bindStrictMode(authoredStrict bool) bool {
	return c.hostStrictForced() || authoredStrict
}

func (c *operation) effectiveUseSamples(data *WorkflowData) bool {
	if c != nil && c.bound {
		return c.useSamples
	}
	return effectiveSamplesFlag(data, c != nil && c.useSamples)
}

func (c *buildSettings) effectiveTrial() trialPolicy {
	if c == nil {
		return trialPolicy{}
	}
	return trialPolicy{Enabled: c.trialMode, LogicalRepo: c.trialLogicalRepoSlug}
}

func effectiveSamplesFlag(data *WorkflowData, useSamples ...bool) bool {
	if len(useSamples) > 0 && useSamples[0] {
		return true
	}
	return data != nil && data.WorkflowPolicy.SamplesEnabled()
}

// applyCompileTimeSamplesPolicy returns a shallow copy of data with threat
// detection disabled when host --use-samples is enabled on pre-parsed data,
// leaving caller-owned WorkflowData untouched.
func (c *compilation) applyCompileTimeSamplesPolicy(data *WorkflowData) *WorkflowData {
	if !c.settings.effectiveUseSamples(data) || data == nil || data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		return data
	}
	copied := *data
	outputs := *data.SafeOutputs
	outputs.ThreatDetection = nil
	copied.SafeOutputs = &outputs
	return &copied
}
