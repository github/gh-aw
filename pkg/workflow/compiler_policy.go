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

func (c *Compiler) needsRoutingHash() bool {
	return c.compileState.features.adaptive.Enabled && !c.compileState.policy.UseSamples && !c.dryRun
}

// Bind the deadline against this source's prior lock for pre-activation and
// the header. Dry-run narrowing later drops engine admission overrides, not
// the admission checks themselves.
func (c *Compiler) bindRenderFeatures(data *WorkflowData, path string) (*WorkflowData, error) {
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

// Only workflow-dependent choices need binding. Source checks can resolve
// strictness and samples independently, before all imports are available.
// Trial, dry-run and environment settings are fixed by the receiving host;
// validate original declarations before narrowing or overriding emitted jobs.
type compilePolicy struct {
	Strict             bool
	UseSamples         bool
	actionModeOverride ActionMode // Set only after feature validation succeeds.
}

func (c *Compiler) dryRunEffects() dryRunEffects {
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

func (c *Compiler) hostStrictForced() bool {
	if c == nil {
		return false
	}
	if c.effectiveStrictMode() {
		return true
	}
	repoConfig, err := c.loadRepoConfig()
	return err == nil && repoConfig != nil && repoConfig.Strict
}

func (c *Compiler) bindStrictMode(authoredStrict bool) bool {
	return c.hostStrictForced() || authoredStrict
}

func (c *Compiler) effectiveUseSamples(data *WorkflowData) bool {
	return effectiveSamplesFlag(data, c != nil && c.useSamples)
}

func (c *Compiler) effectiveTrial() trialPolicy {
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
func (c *Compiler) applyCompileTimeSamplesPolicy(data *WorkflowData) *WorkflowData {
	if !c.effectiveUseSamples(data) || data == nil || data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil {
		return data
	}
	copied := *data
	outputs := *data.SafeOutputs
	outputs.ThreatDetection = nil
	copied.SafeOutputs = &outputs
	return &copied
}
