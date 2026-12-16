package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

type featureBindings struct {
	gates     rungating.Bound
	adaptive  modelpolicy.AdaptiveSetting
	telemetry observability.Resolved
	queue     workqueueslice.Bound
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

// Project the bound features onto a render copy so a later compilation can
// use a different host.
func (c *Compiler) bindRenderFeatures(data *WorkflowData, path string) (*WorkflowData, error) {
	gates, _, err := c.bindRunGating(data.Triggers.RunGating, path)
	if err != nil {
		return nil, err
	}
	features := &c.compileState.features
	features.gates = gates
	features.telemetry = observability.Bind(data.Observability, c.compileState.policy.DryRun)
	render := *data
	render.Triggers.RunGating.Admission = features.gates.Admission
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

// compilePolicy holds the effective compile-time host policy bound for a single
// compile run, keeping host overrides off WorkflowData and resolved feature slices.
type compilePolicy struct {
	Strict      bool
	UseSamples  bool
	DryRun      bool
	Trial       trialPolicy
	Environment string
	Effects     dryRunEffects
}

func newDryRunEffects(dryRun bool) dryRunEffects {
	if !dryRun {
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

func (c *Compiler) bindCompilePolicy(data *WorkflowData) compilePolicy {
	if c == nil {
		return compilePolicy{}
	}
	authoredStrict := true
	if data != nil {
		authoredStrict = data.WorkflowPolicy.Strict()
	}
	return compilePolicy{
		Strict:      c.bindStrictMode(authoredStrict),
		UseSamples:  effectiveSamplesFlag(data, c.useSamples),
		DryRun:      c.dryRun,
		Trial:       trialPolicy{Enabled: c.trialMode, LogicalRepo: c.trialLogicalRepoSlug},
		Environment: c.environmentOverride,
		Effects:     newDryRunEffects(c.dryRun),
	}
}

func (c *Compiler) activePolicy(data *WorkflowData) compilePolicy {
	if c != nil && c.compileState.active {
		return c.compileState.policy
	}
	return c.bindCompilePolicy(data)
}

func (c *Compiler) effectiveUseSamples(data *WorkflowData) bool {
	if c != nil && c.compileState.active {
		return c.compileState.policy.UseSamples
	}
	// Pin resolution also reads this during parsing, before compile policy is bound.
	return effectiveSamplesFlag(data, c != nil && c.useSamples)
}

func (c *Compiler) effectiveTrial() trialPolicy {
	if c != nil && c.compileState.active {
		return c.compileState.policy.Trial
	}
	if c == nil {
		return trialPolicy{}
	}
	return trialPolicy{Enabled: c.trialMode, LogicalRepo: c.trialLogicalRepoSlug}
}

func (c *Compiler) dryRunEffects() dryRunEffects {
	if c != nil && c.compileState.active {
		return c.compileState.policy.Effects
	}
	return newDryRunEffects(c != nil && c.dryRun)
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
