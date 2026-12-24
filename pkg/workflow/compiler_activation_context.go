package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/ghaccess"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// compiler_activation_context contains activation job build context initialization and engine-resolution helpers.

// activationJobBuildContext carries mutable state while composing the activation job.
// It is created once by newActivationJobBuildContext, then incrementally mutated by
// helper methods in buildActivationJob, and discarded after the final Job is assembled.
type activationJobBuildContext struct {
	appTokens              appTokenOrigins
	inputs                 jobInputs
	preActivationJob       bool
	workflowRunRepoSafety  string
	lockFilename           string
	steps                  []string
	stepSlots              []jobsteps.Slot
	setup                  setupRequirements
	outputs                map[string]string
	engine                 CodingAgentEngine
	hasReaction            bool
	reactionIssues         bool
	reactionPullRequests   bool
	reactionDiscussions    bool
	hasStatusComment       bool
	hasLabelCommand        bool
	shouldRemoveLabel      bool
	filteredLabelEvents    []string
	needsAppTokenForAccess bool

	customJobsBeforeActivation []string
	activationNeeds            []string
	activationCondition        string

	// activationAllScripts holds the `run` scripts extracted from jobs.activation setup,
	// pre, and activation steps, cached to avoid repeated extraction.
	activationAllScripts []string
	// activationInferredPerms holds the permissions inferred from activationAllScripts,
	// cached here to avoid repeated inference.
	activationInferredPerms map[PermissionScope]PermissionLevel
}

// resolveActivationEngineID resolves the workflow engine for activation-time paths,
// defaulting to the repository-wide default engine when frontmatter leaves it unset.
// This keeps skill installation and activation artifact uploads on the same engine-specific directory.
func (ctx *activationJobBuildContext) addGenerated(steps ...actions.Step) {
	ctx.stepSlots = append(ctx.stepSlots, jobsteps.Slot{Before: len(ctx.steps), Steps: steps})
}

func (ctx *activationJobBuildContext) reserve(name string) {
	ctx.stepSlots = append(ctx.stepSlots, jobsteps.Slot{Name: name, Before: len(ctx.steps)})
}

func resolveActivationEngineID(workflowData *WorkflowData) string {
	engineID := strings.TrimSpace(runEngineID(workflowEngineSettings(workflowData)))
	if engineID == "" {
		return string(constants.DefaultEngine)
	}
	return engineID
}

// newActivationJobBuildContext initializes activation-job state with setup, aw_info, and base outputs.
func (c *compilation) newActivationJobBuildContext(
	in jobInputs,
	data *WorkflowData,
	preActivationJobCreated bool,
	workflowRunRepoSafety string,
	lockFilename string,
) (*activationJobBuildContext, error) {
	compilerActivationJobLog.Printf("Initializing activation job build context: pre_activation=%t, lock=%s", preActivationJobCreated, lockFilename)
	ctx := newActivationBuildContext(data.Triggers, preActivationJobCreated, workflowRunRepoSafety, lockFilename)
	ctx.inputs = in
	if err := cacheActivationPreStepPermissions(data.Jobs, ctx); err != nil {
		return nil, err
	}
	if err := c.addActivationSetupAndWorkflowCallSteps(data, ctx); err != nil {
		return nil, err
	}
	webhookSteps, err := buildWebhookValidationStep(c.getCachedActionPin("actions/github-script"), webhookTriggerExpression(data.WorkflowID), data.Connectors.WebhookSubscriptions)
	if err != nil {
		return nil, err
	}
	ctx.addGenerated(webhookSteps...)
	// Experiment variants must be selected before the aw_info step, which reads
	// steps.pick-experiment.outputs.<name> when engine.model references an experiment.
	c.addActivationExperimentSteps(data, ctx)

	engine, err := in.getAgenticEngine(runEngineID(workflowEngineSettings(data)))
	if err != nil {
		return nil, fmt.Errorf("failed to get agentic engine: %w", err)
	}
	c.addActivationEngineOutputs(data, ctx, engine)
	addActivationExperimentOutputs(data.Experiments, ctx)

	return ctx, nil
}

func newActivationBuildContext(trigger TriggerSummary, preActivationJobCreated bool, workflowRunRepoSafety, lockFilename string) *activationJobBuildContext {
	ctx := &activationJobBuildContext{
		preActivationJob:       preActivationJobCreated,
		workflowRunRepoSafety:  workflowRunRepoSafety,
		lockFilename:           lockFilename,
		outputs:                map[string]string{},
		hasReaction:            trigger.ActivationFeedback.Reaction.Active(),
		reactionIssues:         trigger.ActivationFeedback.Reaction.IncludesIssues(),
		reactionPullRequests:   trigger.ActivationFeedback.Reaction.IncludesPullRequests(),
		reactionDiscussions:    trigger.ActivationFeedback.Reaction.IncludesDiscussions(),
		hasStatusComment:       trigger.ActivationFeedback.StatusComment.Started(),
		hasLabelCommand:        trigger.Commands.Label.Enabled(),
		filteredLabelEvents:    FilterLabelCommandEvents(trigger.Commands.Label.Events),
		needsAppTokenForAccess: trigger.ActivationCredentials.GitHubApp != nil && trigger.ActivationChecks.StaleCheckEnabled(),
	}
	ctx.shouldRemoveLabel = ctx.hasLabelCommand && trigger.Commands.Label.RemoveLabel
	return ctx
}

func cacheActivationPreStepPermissions(jobs map[string]any, ctx *activationJobBuildContext) error {
	// Cache scripts from setup/pre-steps and inferred permissions once to avoid redundant
	// extraction and inference calls in buildActivationPermissions and
	// addActivationFeedbackAndValidationSteps.
	// Activation setup/pre/regular steps are injected into the built-in activation job;
	// scan their scripts so permission inference stays aligned with emitted steps.
	activationJobName := string(constants.ActivationJobName)
	ctx.activationAllScripts = extractRunScriptsFromJobSection(jobs, activationJobName, "setup-steps")
	ctx.activationAllScripts = append(ctx.activationAllScripts, extractRunScriptsFromJobSection(jobs, activationJobName, "pre-steps")...)
	ctx.activationAllScripts = append(ctx.activationAllScripts, extractRunScriptsFromJobSection(jobs, activationJobName, "steps")...)
	if len(ctx.activationAllScripts) > 0 {
		inferredPerms, err := ghaccess.SuggestReads(ctx.activationAllScripts)
		if err != nil {
			return err
		}
		ctx.activationInferredPerms = inferredPerms
	}
	return nil
}

func (c *compilation) addActivationSetupAndWorkflowCallSteps(data *WorkflowData, ctx *activationJobBuildContext) error {
	request := jobSetup{jobName: "activation"}
	if ctx.preActivationJob {
		request.traceFrom = constants.PreActivationJobName
	}
	if data.DailyAICredits.GuardrailEnabled() {
		request.enableArtifactClient = true
		request.artifactClientCondition = maxDailyAICreditsConfiguredIfExpr
	}
	setup := c.workflowSetup(ctx.inputs.engineBinding, data, request)
	ctx.stepSlots = append(ctx.stepSlots, setup.slotsAt(len(ctx.steps))...)
	ctx.setup = setup.requirements
	ctx.outputs["setup-trace-id"] = "${{ steps.setup.outputs.trace-id }}"
	ctx.outputs["setup-span-id"] = "${{ steps.setup.outputs.span-id }}"
	ctx.outputs["setup-parent-span-id"] = "${{ steps.setup.outputs.parent-span-id || steps.setup.outputs.span-id }}"
	if err := c.addActivationAdmissionStep(data, ctx); err != nil {
		return err
	}
	ctx.reserve(builtinPreStepsSlot)
	c.addActivationWorkflowCallResolutionSteps(data, ctx)
	return nil
}

func (c *compilation) addActivationWorkflowCallResolutionSteps(data *WorkflowData, ctx *activationJobBuildContext) {
	if isOTLPHeadersPresent(data) {
		ctx.addGenerated(generateOTLPHeadersMaskStep())
	}
	if isOTLPAttributesPresent(data) {
		ctx.addGenerated(generateOTLPAttributesMaskStep())
	}
	if needsActivationHostRepoCheckout(data) {
		compilerActivationJobLog.Print("Adding resolve-host-repo step for workflow_call trigger")
		ctx.addGenerated(generateResolveHostRepoStep(c.getCachedActionPin("actions/github-script")))
	}
	if hasWorkflowCallTrigger(data.Triggers.YAML) {
		compilerActivationJobLog.Print("Adding artifact prefix computation step for workflow_call trigger")
		ctx.addGenerated(generateArtifactPrefixStep())
		ctx.outputs[constants.ArtifactPrefixOutputName] = "${{ steps.artifact-prefix.outputs.prefix }}"
	}
}

// addActivationExperimentSteps appends the experiment selection steps when experiments are
// declared in the frontmatter. These steps run early in the activation job so that the selected
// variants are available both to the aw_info step (which resolves an engine.model that
// references an experiment) and to the prompt substitute_placeholders step later in the job.
func (c *compilation) addActivationExperimentSteps(data *WorkflowData, ctx *activationJobBuildContext) {
	experimentSteps := generateExperimentSteps(c.references().generated, data.Experiments, experimentSource{
		workflowID: data.WorkflowID, prefix: artifactPrefixExprForActivationJob(data.Triggers.YAML), version: experimentHarnessVersion(data.Document),
	})
	if len(experimentSteps) == 0 {
		return
	}
	compilerActivationJobLog.Printf("Adding %d experiment step(s) for %d experiment(s)", len(experimentSteps), len(data.Experiments.Experiments))
	ctx.addGenerated(experimentSteps...)
}

// addActivationExperimentOutputs exposes the selected experiment variants as activation job
// outputs. It is called after addActivationEngineOutputs so that a declared experiment name
// keeps precedence over a same-named built-in output.
func addActivationExperimentOutputs(cfg experiments.Config, ctx *activationJobBuildContext) {
	if len(cfg.Experiments) == 0 {
		return
	}
	// Expose the combined experiment JSON as a job output so downstream jobs can access
	// the variant assignments via needs.activation.outputs.experiments.
	ctx.outputs["experiments"] = "${{ steps.pick-experiment.outputs.experiments }}"
	// Also expose each experiment variant individually so downstream jobs can reference
	// needs.activation.outputs.<name> in timeout-minutes or other expressions.
	for _, name := range sliceutil.SortedKeys(cfg.Experiments) {
		ctx.outputs[name] = "${{ steps.pick-experiment.outputs." + name + " }}"
	}
}

func (c *compilation) addActivationEngineOutputs(data *WorkflowData, ctx *activationJobBuildContext, engine CodingAgentEngine) {
	run := workflowEngineSettings(data)
	ctx.engine = engine
	compilerActivationJobLog.Print("Generating aw_info step in activation job")
	if isModelRoutingRuntimeGuarded(run) {
		ctx.addGenerated(generateModelRoutingDecisionStep(data.Engine, data.Experiments.Variants()))
		ctx.outputs[modelRoutingDecisionOutput] = "${{ steps." + modelRoutingDecisionStepID + ".outputs." + modelRoutingDecisionOutput + " }}"
		if isModelRoutingDynamic(run) {
			ctx.outputs[modelRoutingModeOutput] = "${{ " + modelRoutingModeInActivation + " }}"
			ctx.outputs[modelSelectorOutput] = "${{ " + modelSelectorInActivation + " }}"
		}
	}
	ctx.addGenerated(ctx.awInfoStep(data, awInfoSettings{
		build: c.settings.compilerBuild, pin: c.getCachedActionPin("actions/github-script"),
		workflowContext: c.settings.executingWorkflowContext(data.Triggers.YAML),
		cache:           c.settings.actionCache, strict: c.settings.workflowStrict(data.WorkflowPolicy), dryRun: c.settings.dryRun,
	}))
	ctx.outputs["engine_id"] = "${{ steps.generate_aw_info.outputs.engine_id }}"
	ctx.outputs["model"] = "${{ steps.generate_aw_info.outputs.model }}"
	ctx.outputs["aw_context"] = "${{ steps.generate_aw_info.outputs.aw_context }}"
	ctx.outputs["lockdown_check_failed"] = "${{ steps.generate_aw_info.outputs.lockdown_check_failed == 'true' }}"
	ctx.outputs["oauth_token_check_failed"] = "${{ steps.check-oauth-tokens.outputs.oauth_token_check_failed == 'true' }}"
	if data.Triggers.ActivationChecks.StaleCheckEnabled() {
		ctx.outputs["stale_lock_file_failed"] = "${{ steps.check-lock-file.outputs.stale_lock_file_failed == 'true' }}"
	}
	if hasWorkflowCallTrigger(data.Triggers.YAML) && !data.Prompt.InlinedImports {
		ctx.outputs["target_repo"] = "${{ steps.resolve-host-repo.outputs.target_repo }}"
		ctx.outputs["target_repo_name"] = "${{ steps.resolve-host-repo.outputs.target_repo_name }}"
		// target_ref: dispatch-compatible branch/tag ref (e.g. refs/heads/main) parsed from
		// job.workflow_ref. Used by dispatch_workflow safe outputs as the `ref` argument to
		// createWorkflowDispatch. The GitHub workflow dispatch API does not accept commit SHAs.
		ctx.outputs["target_ref"] = "${{ steps.resolve-host-repo.outputs.target_ref }}"
		// target_checkout_ref: immutable commit SHA from job.workflow_sha. Used by actions/checkout
		// in the activation job to pin to the exact executing revision.
		ctx.outputs["target_checkout_ref"] = "${{ steps.resolve-host-repo.outputs.target_checkout_ref }}"
	}
}
