package workflow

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
		authoredStrict = data.Slices.WorkflowPolicy.Strict()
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
	return data != nil && data.Slices.WorkflowPolicy.SamplesEnabled()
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
