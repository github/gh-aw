package workflow

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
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

// Routing must be bound before computing the generation hash, not just before
// job assembly. Explicit choices already passed declaration validation.
func (c *Compiler) bindAdaptiveRouting(data *WorkflowData) modelpolicy.AdaptiveSetting {
	repo, err := c.loadRepoConfig(c.gitRoot, &c.report)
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
	settings.workflowStrictMode = c.workflowStrict(data.WorkflowPolicy)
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
	repoConfig, err := c.loadRepoConfig(c.gitRoot, &c.report)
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

type bindingScope uint8

const (
	buildBinding bindingScope = iota
	queueBinding
	queueDeclaration
	policyBinding
)

// bindWorkflow is the only owner of build-time workflow writes. Init also
// needs the queue projection, but owns its input and never renders jobs.
func bindWorkflow(c *compilation, authored *WorkflowData, path string, scope bindingScope) (*WorkflowData, error) { //nolint:largefunc // workflowwrite restricts assignments to this boundary.
	data := authored
	if scope == buildBinding || scope == policyBinding {
		data = new(*authored)
	}
	if scope != policyBinding {
		settings, bound, err := c.settings.workQueueDefaults(data.EffectiveTools().WorkQueue, c.settings.gitRoot, &c.settings.report, scope != queueDeclaration)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, nil
		}
		if err := data.EffectiveTools().WorkQueue.DecodeError(); err != nil {
			return nil, err
		}
		outputs, err := workQueueMemoryOutputs(data.EffectiveTools().WorkQueue, data.SafeOutputs)
		if err != nil {
			return nil, err
		}
		data.SafeOutputs = outputs
		queue, err := resolveWorkQueueConfiguration(data)
		if err != nil {
			return nil, err
		}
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

		if queue.Enabled() && queue.IsParticipant(hasWorkQueueDispatchTargets(data.SafeOutputs)) {
			if err := validateWorkQueueSafeOutputs(data); err != nil {
				return nil, err
			}
		}
		if scope == queueDeclaration {
			return data, nil
		}
		c.compileState.features.queue, err = c.settings.finishWorkQueuePolicy(c.engines, data, path, settings, bound)
		if err != nil {
			return nil, err
		}
		if scope == queueBinding {
			return data, nil
		}
		// Source hashes and direct-caller runner metadata belong to this attempt.
		// Parsed workflows already distinguish explicit runners from defaults.

		// Build preparation derives missing paths before later checks can fail.
		data.Checkout.Entries = slices.Clone(data.Checkout.Entries)
		for i, entry := range data.Checkout.Entries {
			if entry != nil {
				local := *entry
				data.Checkout.Entries[i] = &local
			}
		}
		if data.Document.Source == nil {
			data.AgentImageRunner = formatAgentImageRunnerIdentifier(data.RunsOn)
		}

		if data.EngineDefinitions.ByID == nil && c.engines.engineCatalog != nil {
			data.EngineDefinitions.ByID = c.engines.engineCatalog.definitions
		}
		if err := validateStrictFirewall(c.settings.workflowStrictMode, "", nil, &data.Sandbox); err != nil {
			return nil, formatCompilerError(path, "error", err.Error(), err)
		}
		if err := c.prepareWorkflow(data, path); err != nil {
			return nil, err
		}
		request := c.settings.requestContext(c.settings.ctx)
		data.Skills = resolveFrontmatterSkillRefs(request, c.settings.actionResolver, &c.settings.report, data.Skills, path)
		data.Plugins, err = c.engines.resolveFrontmatterPluginRefs(request, c.settings.actionResolver, data.Plugins, engineConfigID(data.Engine))
		if err != nil {
			return nil, err
		}
		// Samples suppress detection, but dry-run must still reject authored detector steps.
		if err := validateDryRunEffects(c.settings.dryRun, data); err != nil {
			return nil, fmt.Errorf("workflow compilation requires valid jobs and dependencies; check job definitions and needs references: %w", err)
		}
	}
	if c.settings.effectiveUseSamples(data) && data.SafeOutputs != nil {
		outputs := *data.SafeOutputs
		outputs.ThreatDetection = nil
		data.SafeOutputs = &outputs
	}
	if scope == buildBinding {
		if err := c.validateWorkflowData(c.engines, data, path); err != nil {
			if isFormattedCompilerError(err) {
				return nil, err
			}
			return nil, formatCompilerError(path, "error", "workflow validation: "+err.Error(), err)
		}
		hashes, err := c.computeWorkflowHashes(data, path)
		if err != nil {
			return nil, err
		}
		c.compileState.hashes = &hashes
		data.Document.FrontmatterHash = hashes.frontmatter
		data.Document.RoutingFrontmatterHash = hashes.routingFrontmatter
		data.Document.BodyHash = hashes.body
		if c.needsRoutingHash() && routingGenerationHash(data) == "" {
			return nil, errors.New("model-routing.adaptive requires the workflow's frontmatter and body hashes, which identify its definition")
		}
		gates, _, err := c.settings.bindRunGating(data.Triggers.RunGating, path)
		if err != nil {
			return nil, err
		}
		features := &c.compileState.features
		features.admission = gates.Admission
		data.Triggers.RunGating.Admission = gates.Admission
		data.Triggers.RunGating.StopAfter = gates.StopTime
		data.ModelPolicy.AdaptiveSetting = features.adaptive
		if features.queue.Issues != nil {
			data.Tools.WorkQueue.Config.Issues = features.queue.Issues
		}
		repo, err := c.settings.loadRepoConfig(c.settings.gitRoot, &c.settings.report)
		if err != nil {
			return nil, err
		}
		data.SafeOutputs = withArtifactRetention(data.SafeOutputs, repo)
		if data.SandboxedAgentStepCount > 0 {
			settings := c.pinServicesFor(c.engines).settings(data)
			for _, section := range []*stepList{&data.Steps, &data.PreSteps, &data.PreAgentSteps, &data.PostSteps} {
				*section, err = bindSandboxedSteps(*section, settings, c.settings.actionCache)
				if err != nil {
					return nil, formatCompilerError(path, "error", err.Error(), err)
				}
			}
		}
	}
	var err error
	if c.settings.dryRun {
		data.Triggers.TriggerAccess = data.Triggers.TriggerAccess.DryRun()
		data.Triggers.Commands = data.Triggers.Commands.DryRun()
		data.Triggers.ActivationChecks = data.Triggers.ActivationChecks.DryRun()
		data.ModelPolicy.AdaptiveSetting.Enabled = false
		tools := *data.EffectiveTools()
		tools.Memory = tools.Memory.DryRun()
		data.Tools = &tools
		data.Experiments = data.Experiments.DryRun()
		tools.WorkQueue = tools.WorkQueue.DryRun()
		data.RunName = workqueueslice.SuppressWorkerRunName(data.RunName)
		// Suppress telemetry generation here; final YAML filtering also covers
		// environment entries introduced by job builders.
		data.Observability = data.Observability.DryRun()
		data.Triggers.ActivationFeedback = data.Triggers.ActivationFeedback.DryRun()
		data.Triggers.RunGating = data.Triggers.RunGating.DryRun()
		data.Budgets, _ = data.Budgets.DryRun(budgets.DailyCreditFallback{Limit: data.DailyAICredits.Limit, Explicit: data.DailyAICredits.Explicit})
		data.DailyAICredits = data.DailyAICredits.DryRun()
		if tools.GitHub != nil {
			github := *tools.GitHub
			github.ReadOnly = true
			tools.GitHub = &github
		}
		if data.SafeOutputs != nil {
			outputs := *data.SafeOutputs
			staged := TemplatableBool("true")
			outputs.Staged = &staged
			outputs.AuthorizationCoverage = maps.Clone(outputs.AuthorizationCoverage)
			for name, coverage := range outputs.AuthorizationCoverage {
				switch coverage {
				case "", "unconfigured", "builtin-exempt", "staged":
				default:
					outputs.AuthorizationCoverage[name] = "staged"
				}
			}
			disableConclusionIssueReporting(&outputs)
			data.SafeOutputs = &outputs
		}

		data.Steps = nil
		data.PostSteps = nil
		data.SandboxedInstallSection = ""
		if err := prepareDryRunWorkflowDispatch(&data.Triggers); err != nil {
			return nil, err
		}
		data.Env, err = filterDryRunWorkflowEnv(data.Env)
		if err != nil {
			return nil, err
		}
		if data.Engine != nil {
			engine := *data.Engine
			engine.Env = maps.Clone(engine.Env)
			maps.DeleteFunc(engine.Env, func(name, _ string) bool { return isDryRunTelemetryEnv(name) })
			data.Engine = &engine
		}
		logDryRunWorkflowChanges(authored, data)
	}
	if scope == policyBinding {
		return data, nil
	}
	if c.settings.split {
		if c.settings.ghesArtifactCompat {
			return nil, errors.New("split compilation requires job.workflow_ref and job.workflow_sha, unavailable in GitHub Enterprise Server compatibility mode (--ghes); remove split: true from the workflow frontmatter")
		}
		if err := validateSplitWorkflow(data); err != nil {
			return nil, err
		}
		data.Triggers.ActivationChecks.StaleCheck = activationchecks.StaleCheckDisabled
		warnSplitPortability(c.settings.report.Warning, data, path)
	}
	// Dynamic tools need action input schemas before the first job is built.
	actions, err := c.resolveAllActions(data, path)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve safe-output action schemas: %w", err)
	}
	data.SafeOutputs = cloneRenderSafeOutputs(data.SafeOutputs, actions, c.compileState.features.queue.ApprovalReads)
	if err := populateDispatchWorkflowFiles(&c.settings.workflowReads, data.SafeOutputs, isWorkQueueParticipant(data), path, c.settings.getSharedImportCache()); err != nil {
		return nil, err
	}
	populateCallWorkflowFiles(&c.settings.workflowReads, data.SafeOutputs, path)
	return data, nil
}
