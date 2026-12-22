package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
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
	data                   *WorkflowData
	preActivationJob       bool
	workflowRunRepoSafety  string
	lockFilename           string
	steps                  []string
	setup                  setupRequirements
	runInfoSlot            jobsteps.Slot
	preStepsSlot           jobsteps.Slot
	contentSlot            jobsteps.Slot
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
func resolveActivationEngineID(workflowData *WorkflowData) string {
	engineID := strings.TrimSpace(ResolveEngineID(workflowData))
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
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef == "" {
		compilerActivationJobLog.Print("Failed to resolve setup action reference for activation job")
		return nil, errors.New("failed to resolve setup action reference; ensure ./actions/setup exists and is accessible")
	}

	ctx := newActivationBuildContext(data, preActivationJobCreated, workflowRunRepoSafety, lockFilename)
	ctx.inputs = in
	if err := cacheActivationPreStepPermissions(ctx); err != nil {
		return nil, err
	}
	if err := c.addActivationSetupAndWorkflowCallSteps(ctx, setupActionRef); err != nil {
		return nil, err
	}
	webhookSteps, err := c.buildWebhookValidationStep(data)
	if err != nil {
		return nil, err
	}
	ctx.steps = append(ctx.steps, webhookSteps...)
	// Experiment variants must be selected before the aw_info step, which reads
	// steps.pick-experiment.outputs.<name> when engine.model references an experiment.
	c.addActivationExperimentSteps(ctx)

	engine, err := in.getAgenticEngine(ResolveEngineID(data))
	if err != nil {
		return nil, fmt.Errorf("failed to get agentic engine: %w", err)
	}
	c.addActivationEngineOutputs(ctx, engine)
	addActivationExperimentOutputs(ctx)

	return ctx, nil
}

func newActivationBuildContext(data *WorkflowData, preActivationJobCreated bool, workflowRunRepoSafety, lockFilename string) *activationJobBuildContext {
	ctx := &activationJobBuildContext{
		data:                   data,
		preActivationJob:       preActivationJobCreated,
		workflowRunRepoSafety:  workflowRunRepoSafety,
		lockFilename:           lockFilename,
		outputs:                map[string]string{},
		hasReaction:            data.Triggers.ActivationFeedback.Reaction.Active(),
		reactionIssues:         data.Triggers.ActivationFeedback.Reaction.IncludesIssues(),
		reactionPullRequests:   data.Triggers.ActivationFeedback.Reaction.IncludesPullRequests(),
		reactionDiscussions:    data.Triggers.ActivationFeedback.Reaction.IncludesDiscussions(),
		hasStatusComment:       data.Triggers.ActivationFeedback.StatusComment.Started(),
		hasLabelCommand:        data.Triggers.Commands.Label.Enabled(),
		filteredLabelEvents:    FilterLabelCommandEvents(data.Triggers.Commands.Label.Events),
		needsAppTokenForAccess: data.Triggers.ActivationCredentials.GitHubApp != nil && data.Triggers.ActivationChecks.StaleCheckEnabled(),
	}
	ctx.shouldRemoveLabel = ctx.hasLabelCommand && data.Triggers.Commands.Label.RemoveLabel
	return ctx
}

func cacheActivationPreStepPermissions(ctx *activationJobBuildContext) error {
	// Cache scripts from setup/pre-steps and inferred permissions once to avoid redundant
	// extraction and inference calls in buildActivationPermissions and
	// addActivationFeedbackAndValidationSteps.
	// Activation setup/pre/regular steps are injected into the built-in activation job;
	// scan their scripts so permission inference stays aligned with emitted steps.
	activationJobName := string(constants.ActivationJobName)
	ctx.activationAllScripts = extractRunScriptsFromJobSection(ctx.data.Jobs, activationJobName, "setup-steps")
	ctx.activationAllScripts = append(ctx.activationAllScripts, extractRunScriptsFromJobSection(ctx.data.Jobs, activationJobName, "pre-steps")...)
	ctx.activationAllScripts = append(ctx.activationAllScripts, extractRunScriptsFromJobSection(ctx.data.Jobs, activationJobName, "steps")...)
	if len(ctx.activationAllScripts) > 0 {
		inferredPerms, err := ghaccess.SuggestReads(ctx.activationAllScripts)
		if err != nil {
			return err
		}
		ctx.activationInferredPerms = inferredPerms
	}
	return nil
}

func (c *compilation) addActivationSetupAndWorkflowCallSteps(ctx *activationJobBuildContext, setupActionRef string) error {
	checkout := c.generateCheckoutActionsFolder(ctx.data)
	activationSetupTraceID, activationSetupParentSpanID := buildActivationSetupParentSpans(ctx.preActivationJob)
	enableArtifactClient := hasMaxDailyAICGuardrail(ctx.data)
	artifactClientCondition := ""
	if enableArtifactClient {
		artifactClientCondition = maxDailyAICreditsConfiguredIfExpr
	}
	setup := c.generateBoundSetupStep(ctx.inputs.engineBinding, checkout,
		"activation",
		ctx.data,
		setupActionRef,
		SetupActionDestination,
		enableArtifactClient,
		activationSetupTraceID,
		activationSetupParentSpanID,
		artifactClientCondition,
	)
	ctx.steps = append(ctx.steps, setup.steps...)
	ctx.setup = setup.requirements
	ctx.outputs["setup-trace-id"] = "${{ steps.setup.outputs.trace-id }}"
	ctx.outputs["setup-span-id"] = "${{ steps.setup.outputs.span-id }}"
	ctx.outputs["setup-parent-span-id"] = "${{ steps.setup.outputs.parent-span-id || steps.setup.outputs.span-id }}"
	if err := c.addActivationAdmissionStep(ctx); err != nil {
		return err
	}
	ctx.preStepsSlot = jobsteps.Slot{Name: builtinPreStepsSlot, Before: len(ctx.steps)}
	c.addActivationWorkflowCallResolutionSteps(ctx)
	return nil
}

func buildActivationSetupParentSpans(preActivationJobCreated bool) (traceID string, parentSpanID string) {
	if !preActivationJobCreated {
		return "", ""
	}
	return fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.PreActivationJobName),
		setupParentSpanNeedsExpr(constants.PreActivationJobName)
}

func (c *compilation) addActivationWorkflowCallResolutionSteps(ctx *activationJobBuildContext) {
	if isOTLPHeadersPresent(ctx.data) {
		ctx.steps = append(ctx.steps, generateOTLPHeadersMaskStep())
	}
	if isOTLPAttributesPresent(ctx.data) {
		ctx.steps = append(ctx.steps, generateOTLPAttributesMaskStep())
	}
	if needsActivationHostRepoCheckout(ctx.data) {
		compilerActivationJobLog.Print("Adding resolve-host-repo step for workflow_call trigger")
		ctx.steps = append(ctx.steps, c.generateResolveHostRepoStep(ctx.data))
	}
	if hasWorkflowCallTrigger(ctx.data.Triggers.YAML) {
		compilerActivationJobLog.Print("Adding artifact prefix computation step for workflow_call trigger")
		ctx.steps = append(ctx.steps, generateArtifactPrefixStep()...)
		ctx.outputs[constants.ArtifactPrefixOutputName] = "${{ steps.artifact-prefix.outputs.prefix }}"
	}
}

// addActivationExperimentSteps appends the experiment selection steps when experiments are
// declared in the frontmatter. These steps run early in the activation job so that the selected
// variants are available both to the aw_info step (which resolves an engine.model that
// references an experiment) and to the prompt substitute_placeholders step later in the job.
func (c *compilation) addActivationExperimentSteps(ctx *activationJobBuildContext) {
	experimentSteps := c.generateExperimentSteps(ctx.data)
	if len(experimentSteps) == 0 {
		return
	}
	compilerActivationJobLog.Printf("Adding %d experiment step(s) for %d experiment(s)", len(experimentSteps), len(ctx.data.Experiments.Experiments))
	ctx.steps = append(ctx.steps, experimentSteps...)
}

// addActivationExperimentOutputs exposes the selected experiment variants as activation job
// outputs. It is called after addActivationEngineOutputs so that a declared experiment name
// keeps precedence over a same-named built-in output.
func addActivationExperimentOutputs(ctx *activationJobBuildContext) {
	if len(ctx.data.Experiments.Experiments) == 0 {
		return
	}
	// Expose the combined experiment JSON as a job output so downstream jobs can access
	// the variant assignments via needs.activation.outputs.experiments.
	ctx.outputs["experiments"] = "${{ steps.pick-experiment.outputs.experiments }}"
	// Also expose each experiment variant individually so downstream jobs can reference
	// needs.activation.outputs.<name> in timeout-minutes or other expressions.
	for _, name := range sliceutil.SortedKeys(ctx.data.Experiments.Experiments) {
		ctx.outputs[name] = "${{ steps.pick-experiment.outputs." + name + " }}"
	}
}

func (c *compilation) addActivationEngineOutputs(ctx *activationJobBuildContext, engine CodingAgentEngine) {
	ctx.engine = engine
	compilerActivationJobLog.Print("Generating aw_info step in activation job")
	if decisionStep := generateModelRoutingDecisionStep(ctx.data); decisionStep != "" {
		ctx.steps = append(ctx.steps, decisionStep)
		ctx.outputs[modelRoutingDecisionOutput] = "${{ steps." + modelRoutingDecisionStepID + ".outputs." + modelRoutingDecisionOutput + " }}"
		if isModelRoutingDynamic(ctx.data) {
			ctx.outputs[modelRoutingModeOutput] = "${{ " + modelRoutingModeInActivation + " }}"
			ctx.outputs[modelSelectorOutput] = "${{ " + modelSelectorInActivation + " }}"
		}
	}
	var awInfoYAML strings.Builder
	envStart := c.generateCreateAwInfo(ctx.inputs.engineRegistry, &awInfoYAML, ctx.data, engine)
	ctx.runInfoSlot = jobsteps.Slot{Name: activationRunInfoSlot, Before: len(ctx.steps), EnvStart: envStart}
	ctx.steps = append(ctx.steps, awInfoYAML.String())
	ctx.outputs["engine_id"] = "${{ steps.generate_aw_info.outputs.engine_id }}"
	ctx.outputs["model"] = "${{ steps.generate_aw_info.outputs.model }}"
	ctx.outputs["aw_context"] = "${{ steps.generate_aw_info.outputs.aw_context }}"
	ctx.outputs["lockdown_check_failed"] = "${{ steps.generate_aw_info.outputs.lockdown_check_failed == 'true' }}"
	ctx.outputs["oauth_token_check_failed"] = "${{ steps.check-oauth-tokens.outputs.oauth_token_check_failed == 'true' }}"
	if ctx.data.Triggers.ActivationChecks.StaleCheckEnabled() {
		ctx.outputs["stale_lock_file_failed"] = "${{ steps.check-lock-file.outputs.stale_lock_file_failed == 'true' }}"
	}
	if hasWorkflowCallTrigger(ctx.data.Triggers.YAML) && !ctx.data.Prompt.InlinedImports {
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
