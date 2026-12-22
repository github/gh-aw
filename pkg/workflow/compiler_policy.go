package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

// Only decisions needed across phases survive on the build. Routing is bound
// at entry for hashing, queue policy during validation for jobs and the result,
// and admission at render time for activation, conclusion and the manifest.
type featureBindings struct {
	adaptive  modelpolicy.AdaptiveSetting
	queue     workqueueslice.Bound
	admission bool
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
	return c.compileState.features.adaptive.Enabled && !c.useSamples && !c.dryRun
}

// Bind the deadline against this source's prior lock for pre-activation and
// the header. Dry-run narrowing later drops engine admission overrides, not
// the admission checks themselves.
func (c *compilation) bindRenderFeatures(data *WorkflowData, path string) (*WorkflowData, error) {
	gates, _, err := c.bindRunGating(data.Triggers.RunGating, path)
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

// buildSettings is copied from the host and bound once for each workflow.
// Keep host strictness separate: pin resolution uses the host flag alone.
type buildSettings struct {
	strictMode           bool   // If true, enforce strict validation requirements
	forceStaged          bool   // If true, force all safe-outputs into staged mode
	dryRun               bool   // If true, disable push jobs and conclusion issue/comment writes
	environmentOverride  string // If set, override the environment on every generated job
	trialMode            bool   // If true, suppress safe outputs for trial mode execution
	trialLogicalRepoSlug string // If set in trial mode, the logical repository to checkout
	useSamples           bool   // If true, replace the agentic step with a deterministic samples replay driver (hidden feature)
	split                bool   // Emit the central reusable workflow and caller contract
	ghesArtifactCompat   bool   // If true, emit GHES-compatible v3 pins for artifact actions
	workflowStrictMode   bool
	bound                bool
}

func (c *compilerInputs) bindBuildSettings(data *WorkflowData, file fileInputs) buildSettings {
	settings := c.buildSettings
	settings.split = settings.split || file.inheritedSplit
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

func (c *compilerInputs) hostStrictForced() bool {
	if c == nil {
		return false
	}
	if c.effectiveStrictMode() {
		return true
	}
	repoConfig, err := c.loadRepoConfig()
	return err == nil && repoConfig != nil && repoConfig.Strict
}

func (c *compilerInputs) bindStrictMode(authoredStrict bool) bool {
	return c.hostStrictForced() || authoredStrict
}

func (c *compilerInputs) effectiveUseSamples(data *WorkflowData) bool {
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
func (c *compilerInputs) applyCompileTimeSamplesPolicy(data *WorkflowData) *WorkflowData {
	if !c.effectiveUseSamples(data) || data == nil || data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		return data
	}
	copied := *data
	outputs := *data.SafeOutputs
	outputs.ThreatDetection = nil
	copied.SafeOutputs = &outputs
	return &copied
}
