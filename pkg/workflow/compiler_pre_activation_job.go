package workflow

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	cond "github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/model"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var compilerActivationJobsLog = logger.New("workflow:compiler_activation_jobs")

// buildPreActivationJob creates a unified pre-activation job that combines membership checks and stop-time validation.
// This job exposes a single "activated" output that indicates whether the workflow should proceed.
func (c *compilation) buildPreActivationJob(engines engineBinding, data *WorkflowData, needsPermissionCheck bool) (*Job, error) {
	var appTokens appTokenOrigins
	compilerActivationJobsLog.Printf("Building pre-activation job: needsPermissionCheck=%v, hasStopTime=%v", needsPermissionCheck, data.Triggers.RunGating.HasStopTime())

	// Extract custom steps and outputs from jobs.pre-activation if present.
	customSteps, customOutputs, err := extractPreActivationCustomFields(data.Jobs)
	if err != nil {
		return nil, fmt.Errorf("failed to extract pre-activation custom fields (check that jobs.pre_activation and jobs.activation only use 'steps', 'outputs', and 'pre-steps' fields): %w", err)
	}

	setup, permissions := c.buildPreActivationPermissions(engines, data)
	pin := c.getCachedActionPin("actions/github-script")
	triggers := data.Triggers
	var steps jobsteps.List
	steps.Reserve(setup.preStepSlots()...)
	checks := preActivationChecks{
		triggers: triggers, name: data.DisplayName,
		membership: needsPermissionCheck && len(data.Connectors.WebhookSubscriptions) == 0,
	}
	if usesPreActivationWorkQueueBackoff(data) {
		checks.backoff = generateWorkQueueBackoffCheck(pin, data.EffectiveTools().WorkQueue.Backoff.Env)
	}
	steps.Append(generatedSteps(preActivationCheckSteps(pin, checks)))
	if app := triggers.ActivationCredentials.GitHubApp; app != nil && hasSkipConditionsSearchGate(triggers.SkipConditions) {
		steps.Append(generatedSteps(c.jobRefs().buildPreActivationAppTokenMintStep(&appTokens, app)))
	}
	steps.Append(generatedSteps(skipConditionSteps(pin, data.DisplayName, resolvePreActivationSkipIfToken(data.Triggers.ActivationCredentials), triggers)))
	restore, driveAccess := c.buildActivationHooksMemoryRestoreSteps(&appTokens, data)
	steps.Append(generatedSteps(restore))
	steps.Append(customSteps)
	var onStepIDs []string
	for _, fields := range triggers.ActivationHooks.Steps {
		steps.Append(authoredStep(fields))
		if id, ok := fields["id"].(string); ok && id != "" {
			onStepIDs = append(onStepIDs, id)
		}
	}

	// Generate the activated output expression using expression builders.
	activatedExpression, err := buildPreActivationActivatedExpression(data.Triggers, buildPreActivationActivatedConditions(data, needsPermissionCheck))
	if err != nil {
		return nil, err
	}

	jobIfCondition := applyPreActivationIfConditionGuards(data.Triggers, needsPermissionCheck, buildPreActivationBaseIfCondition(data))
	if c.settings.GetActionMode().IsScript() {
		steps.Append(jobsteps.Generated(generateScriptModeCleanupStep(data), nil))
	}

	placement := c.outputPlacement(data)
	if activationHooksRequireUbuntuLatestRunner(data) {
		placement.runsOn = "ubuntu-latest"
	}

	access := preActivationAccess{permissions: permissions, drive: driveAccess}
	outputs := buildPreActivationJobOutputs(data.Triggers, activatedExpression, onStepIDs, customOutputs)
	job := newPreActivationJob(placement, access, steps, preActivationGate{jobIfCondition, data.Triggers.ActivationHooks.Needs}, outputs)
	job.setup = setup.requirements
	job.appTokens = appTokens
	return job, nil
}

type preActivationAccess struct {
	permissions *Permissions
	drive       PermissionLevel
}

type preActivationGate struct {
	condition string
	needs     []string
}

func newPreActivationJob(placement stateJobPlacement, access preActivationAccess, steps jobsteps.List, gate preActivationGate, outputs map[string]string) *Job {
	return &Job{
		Name:        string(constants.PreActivationJobName),
		storage:     storageRequirements{drive: access.drive},
		If:          gate.condition,
		RunsOn:      placement.runsOn,
		Environment: placement.environment,
		Permissions: access.permissions,
		steps:       steps,
		Outputs:     outputs,
		Needs:       sliceutil.Deduplicate(gate.needs),
	}
}

func (c *compilation) buildPreActivationPermissions(engines engineBinding, data *WorkflowData) (setupResult, *Permissions) {
	setup := c.workflowSetup(engines, data, jobSetup{jobName: "pre_activation"})

	var perms *Permissions
	if setup.requirements.actionsCheckout {
		perms = tokenperms.NewContentsRead()
	}
	// Add actions: read permission if run history checks are configured.
	if data.Triggers.TriggerAccess.RateLimit != nil || data.Triggers.RunGating.HasCooldown() {
		if perms == nil {
			perms = tokenperms.New()
		}
		perms.Set(PermissionActions, PermissionRead)
	}
	// The work-queue backoff gate reads run history and the queue branch.
	if usesPreActivationWorkQueueBackoff(data) {
		if perms == nil {
			perms = tokenperms.New()
		}
		perms.Set(PermissionActions, PermissionRead)
		perms.Set(PermissionContents, PermissionRead)
	}
	// Auto-grant pull-requests: read when check_membership.cjs may call the pulls API
	// to verify PR provenance.
	cmds := data.Triggers.Commands
	if (cmds.Slash.Centralized && cmds.Slash.Enabled()) ||
		(cmds.Label.Decentralized && slices.Contains(FilterLabelCommandEvents(cmds.Label.Events), "pull_request")) {
		if perms == nil {
			perms = tokenperms.New()
		}
		perms.Set(PermissionPullRequests, PermissionRead)
	}
	// Search gates need read access to issues and pull requests in private/internal repositories.
	perms = applySkipConditionsPreActivationPermissions(data.Triggers.SkipConditions, perms)
	// Merge on.permissions into the pre-activation job permissions.
	// on.permissions lets users declare extra scopes required by their on.steps steps.
	perms = applyActivationHooksPreActivationPermissions(data.Triggers.ActivationHooks, perms)
	return setup, perms
}

type preActivationChecks struct {
	triggers   model.TriggerSummary
	name       string
	membership bool
	backoff    actions.Step
}

func preActivationCheckSteps(pin string, checks preActivationChecks) []actions.Step {
	triggers := checks.triggers
	var steps []actions.Step
	if filter := triggers.IssueStatusFilter; filter != nil {
		steps = append(steps, issueStatusFilterStep(pin, filter))
	}
	// Membership depends on the command position output.
	slash := triggers.Commands.Slash
	if slash.Enabled() {
		step := activationScript(pin, "Check command position", actions.StepID(constants.CheckCommandPositionStepID), "check_command_position.cjs", "")
		step.SetEnv("GH_AW_COMMANDS", stringListEnv(slash.Names))
		if slash.Placeholder != "" {
			step.SetEnv("GH_AW_COMMAND_PLACEHOLDER", actions.Literal(slash.Placeholder))
		}
		steps = append(steps, step)
	}
	if checks.membership {
		steps = append(steps, membershipCheck(pin, triggers.TriggerAccess, slash.Enabled()))
	}
	if limit := triggers.TriggerAccess.RateLimit; limit != nil {
		steps = append(steps, rateLimitCheck(pin, limit))
	}
	if triggers.RunGating.HasCooldown() {
		steps = append(steps, cooldownCheck(pin, triggers.RunGating.CooldownSeconds()))
	}
	if checks.backoff != nil {
		steps = append(steps, checks.backoff)
	}
	if triggers.RunGating.HasStopTime() {
		step := activationScript(pin, "Check stop-time limit", actions.StepID(constants.CheckStopTimeStepID), "check_stop_time.cjs", "")
		step.SetEnv("GH_AW_STOP_TIME", actions.Literal(stringutil.StripANSI(triggers.RunGating.StopAfter)))
		step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(checks.name))
		steps = append(steps, step)
	}
	return steps
}

func buildPreActivationActivatedConditions(data *WorkflowData, needsPermissionCheck bool) []cond.ConditionNode {
	conditions := buildPreActivationMembershipAndTimeConditions(data, needsPermissionCheck)
	conditions = appendPreActivationCondition(conditions, data.Triggers.IssueStatusFilter != nil, "check_issue_status", "status_match")
	return append(conditions, buildPreActivationSkipAndCommandConditions(data.Triggers)...)
}

func buildPreActivationMembershipAndTimeConditions(data *WorkflowData, needsPermissionCheck bool) []cond.ConditionNode {
	conditions := appendPreActivationCondition(nil, needsPermissionCheck && len(data.Connectors.WebhookSubscriptions) == 0, constants.CheckMembershipStepID, constants.IsTeamMemberOutput)
	if len(data.Connectors.WebhookSubscriptions) > 0 {
		conditions = append(conditions, BuildComparison(
			BuildPropertyAccess("needs."+gatewayProvenanceJobName+".outputs.verified"),
			"==",
			BuildStringLiteral("true"),
		))
	}
	conditions = appendPreActivationCondition(conditions, data.Triggers.RunGating.HasStopTime(), constants.CheckStopTimeStepID, constants.StopTimeOkOutput)
	conditions = appendPreActivationCondition(conditions, data.Triggers.TriggerAccess.RateLimit != nil, constants.CheckRateLimitStepID, constants.RateLimitOkOutput)
	conditions = appendPreActivationCondition(conditions, data.Triggers.RunGating.HasCooldown(), constants.CheckCooldownStepID, constants.CooldownOkOutput)
	return appendPreActivationCondition(conditions, usesPreActivationWorkQueueBackoff(data), constants.CheckWorkQueueBackoffStepID, constants.WorkQueueBackoffOkOutput)
}

func buildPreActivationSkipAndCommandConditions(trigger TriggerSummary) []cond.ConditionNode {
	conditions := appendSkipConditionsActivatedConditions(nil, trigger.SkipConditions)
	return appendPreActivationCondition(conditions, trigger.Commands.Slash.Enabled(), constants.CheckCommandPositionStepID, constants.CommandPositionOkOutput)
}

func appendPreActivationCondition(conditions []cond.ConditionNode, enabled bool, stepID constants.StepID, outputName string) []cond.ConditionNode {
	if !enabled {
		return conditions
	}
	return append(conditions, BuildComparison(
		BuildPropertyAccess(fmt.Sprintf("steps.%s.outputs.%s", stepID, outputName)),
		"==",
		BuildStringLiteral("true"),
	))
}

func buildPreActivationActivatedExpression(trigger TriggerSummary, conditions []cond.ConditionNode) (string, error) {
	activatedNode, err := buildPreActivationActivatedNode(trigger, conditions)
	if err != nil {
		return "", err
	}
	if literal, ok := activatedNode.(*cond.StringLiteralNode); ok {
		return literal.Value, nil
	}
	return fmt.Sprintf("${{ %s }}", activatedNode.Render()), nil
}

func buildPreActivationActivatedNode(trigger TriggerSummary, conditions []cond.ConditionNode) (cond.ConditionNode, error) {
	// Build the final expression.
	if len(conditions) == 0 {
		// Pre-activation was created solely for on.steps injection.
		// The activated output is unconditionally true; the user controls
		// agent execution through their own if: condition referencing the
		// on.steps outputs (e.g., needs.pre_activation.outputs.gate_result).
		hooks := trigger.ActivationHooks
		if hooks.RequiresPreActivationJob() || hasSkipAuthorAssociations(trigger.SkipConditions) {
			compilerActivationJobsLog.Printf(
				"Pre-activation created with no output checks (on.steps=%d, on.needs=%d, skip-author-associations=%v); activated output is unconditionally true",
				len(hooks.Steps), len(hooks.Needs), hasSkipAuthorAssociations(trigger.SkipConditions),
			)
			return BuildStringLiteral("true"), nil
		}
		return nil, errors.New("developer error: pre-activation job created without activation checks or custom steps")
	}
	var activatedNode cond.ConditionNode
	for i, condition := range conditions {
		if i == 0 {
			activatedNode = condition
			continue
		}
		activatedNode = BuildAnd(activatedNode, condition)
	}
	return activatedNode, nil
}

func buildPreActivationJobOutputs(trigger TriggerSummary, activatedExpression string, onStepIDs []string, customOutputs map[string]string) map[string]string {
	outputs := map[string]string{
		"activated":            activatedExpression,
		"setup-trace-id":       "${{ steps.setup.outputs.trace-id }}",
		"setup-span-id":        "${{ steps.setup.outputs.span-id }}",
		"setup-parent-span-id": "${{ steps.setup.outputs.parent-span-id || steps.setup.outputs.span-id }}",
	}
	// Always declare matched_command output so actionlint can resolve the type.
	// For command workflows, reference the check_command_position step output.
	// For non-command workflows, emit an empty string so the output key is defined.
	if trigger.Commands.Slash.Enabled() {
		outputs[constants.MatchedCommandOutput] = fmt.Sprintf("${{ steps.%s.outputs.%s }}", constants.CheckCommandPositionStepID, constants.MatchedCommandOutput)
	} else {
		outputs[constants.MatchedCommandOutput] = ""
	}
	// Wire on.steps step outcomes as pre-activation outputs.
	// For each step with an id, emit output "<id>_result: ${{ steps.<id>.outcome }}"
	// so users can reference them with: needs.pre_activation.outputs.<id>_result
	// This is done BEFORE merging custom outputs so that explicit user-defined outputs
	// in jobs.pre-activation.outputs take precedence over the auto-wired values.
	if len(onStepIDs) > 0 {
		compilerActivationJobsLog.Printf("Wiring %d on.steps step outcomes as pre-activation outputs", len(onStepIDs))
		for _, id := range onStepIDs {
			outputs[id+"_result"] = fmt.Sprintf("${{ steps.%s.outcome }}", id)
		}
	}
	// Merge custom outputs from jobs.pre-activation if present.
	// Custom outputs are applied last so they take precedence over auto-wired on.steps outputs.
	if len(customOutputs) > 0 {
		compilerActivationJobsLog.Printf("Adding %d custom outputs to pre-activation job", len(customOutputs))
		maps.Copy(outputs, customOutputs)
	}
	return outputs
}

func buildPreActivationBaseIfCondition(data *WorkflowData) string {
	// Only the independent trigger filter can run before this job produces its outputs.
	if referencesPreActivationOutputs(data.If) {
		return data.Triggers.WorkflowRunFilter
	}
	if referencesCustomJobOutputs(data.If, data.Jobs) {
		return ""
	}
	return data.If
}

func applyPreActivationIfConditionGuards(trigger TriggerSummary, needsPermissionCheck bool, jobIfCondition string) string {
	// When labels is specified, add a job-level if: condition to the pre-activation job.
	// This causes the entire job to be skipped (gray ⊘) rather than failed (red ❌) when
	// the triggering label does not match, keeping CI dashboards noise-free.
	// workflow_dispatch is always allowed so manual runs are not blocked.
	if len(trigger.LabelNames) > 0 {
		jobIfCondition = combinePreActivationIfCondition(buildLabelNamesCondition(trigger.LabelNames), jobIfCondition)
	}
	// For comment-triggered workflows that require permission checks, add an author_association
	// guard to the job-level if: condition. This prevents the job from running at all for
	// unauthorized commenters (skipped/gray ⊘ vs running and then denying inside check_membership).
	// The guard only applies when:
	//   - the workflow has permission checks enabled (needsPermissionCheck == true), AND
	//   - the compiled on: section includes issue_comment or pull_request_review_comment events.
	// Workflows with roles:all opt out of needsPermissionCheck and are intentionally unrestricted.
	//
	// Exceptions — the static guard is skipped and runtime check_membership always runs:
	//   1. Any bot name in data.Slices.TriggerAccess.Bots is a GitHub Actions expression (contains ${{): we cannot
	//      embed the bot identity into a static if: expression. This also applies to bots that
	//      originate from imported shared agentic workflows.
	//   2. The compiled on: section itself contains a GitHub Actions expression (contains ${{):
	//      event detection cannot be performed reliably at compile time.
	if needsPermissionCheck && !botsContainExpression(trigger.TriggerAccess.Bots) && !strings.Contains(trigger.YAML, "${{") {
		if events := activeCommentEventsInOn(trigger.YAML); len(events) > 0 {
			jobIfCondition = combinePreActivationIfCondition(RenderCondition(buildCommentAuthorAssociationCondition(trigger.TriggerAccess.Bots, events)), jobIfCondition)
		}
	}
	// Add optional skip-author-associations event guards as a job-level if condition.
	// This compiles to a static expression so skipped runs exit early without pre-activation
	// script execution cost for matching event/association combinations.
	return applySkipConditionsIfGuard(trigger.SkipConditions, jobIfCondition)
}

func combinePreActivationIfCondition(guard, jobIfCondition string) string {
	if jobIfCondition == "" {
		return guard
	}
	return RenderCondition(BuildAnd(
		&cond.ExpressionNode{Expression: guard},
		&cond.ExpressionNode{Expression: jobIfCondition},
	))
}

// buildLabelNamesCondition constructs the GitHub Actions if: expression for labels filtering.
// The generated condition passes when:
//   - the event has no label object (github.event.label == null), which covers
//     workflow_dispatch, push, schedule, and any other non-labeled events, OR
//   - the triggering label name matches any of the specified names.
//
// Using github.event.label == null (rather than checking the name) is semantically
// clearer and handles cases where GitHub Actions evaluates missing nested properties
// as null before coercing to empty string.
func buildLabelNamesCondition(labelNames []string) string {
	// Pass through events without a label payload.
	// github.event.label is null for workflow_dispatch, push, schedule, etc.
	noLabelEvent := cond.ConditionNode(BuildEquals(
		BuildPropertyAccess("github.event.label"),
		BuildNullLiteral(),
	))

	result := noLabelEvent
	for _, name := range labelNames {
		result = BuildOr(result, BuildEquals(
			BuildPropertyAccess("github.event.label.name"),
			BuildStringLiteral(name),
		))
	}

	return result.Render()
}

// activeCommentEventsInOn returns the subset of guarded comment event names
// ("issue_comment", "pull_request_review_comment") that are present as trigger
// keys in the rendered on: section. The result is used to emit a precise
// author_association guard that only references events actually in the workflow.
func activeCommentEventsInOn(on string) []string {
	var events []string
	for _, event := range []string{"issue_comment", "pull_request_review_comment"} {
		if onSectionHasAnyTrigger(on, event) {
			events = append(events, event)
		}
	}
	return events
}

// botsContainExpression reports whether any entry in bots is a GitHub Actions expression
// (i.e. contains "${{"). When true, the static author_association guard must be disabled so
// that check_membership always runs and evaluates the bot list at runtime.
func botsContainExpression(bots []string) bool {
	for _, bot := range bots {
		if strings.Contains(bot, "${{") {
			return true
		}
	}
	return false
}

// generateReportSkipStep generates the "Report skip reason" step for the pre-activation job.
// The step runs with if: always() and writes skip reasons to the GitHub Actions job summary
// extractPreActivationCustomFields extracts custom steps and outputs from jobs.pre-activation field in frontmatter.
// It validates that only steps and outputs fields are present, and errors on any other fields.
// If both jobs.pre-activation and jobs.pre_activation are defined, imports from both.
// Returns (customSteps, customOutputs, error).
func extractPreActivationCustomFields(jobs map[string]any) (jobsteps.List, map[string]string, error) {
	if jobs == nil {
		return jobsteps.List{}, nil, nil
	}

	var customSteps jobsteps.List
	var customOutputs map[string]string

	// Check both jobs.pre-activation and jobs.pre_activation (users might define both by mistake)
	// Import from both if both are defined
	jobVariants := []string{"pre-activation", string(constants.PreActivationJobName)}

	for _, jobName := range jobVariants {
		configMap, err := validatePreActivationJobConfig(jobs, jobName)
		if err != nil {
			return jobsteps.List{}, nil, err
		}
		if configMap == nil {
			continue
		}

		steps, err := extractPreActivationJobSteps(jobName, configMap)
		if err != nil {
			return jobsteps.List{}, nil, err
		}
		customSteps.Append(steps)

		outputs, err := extractPreActivationJobOutputs(jobName, configMap)
		if err != nil {
			return jobsteps.List{}, nil, err
		}
		if len(outputs) > 0 {
			if customOutputs == nil {
				customOutputs = make(map[string]string)
			}
			maps.Copy(customOutputs, outputs)
		}
	}

	return customSteps, customOutputs, nil
}

// validatePreActivationJobConfig returns the config map for a named pre-activation job variant,
// or nil if the variant is absent. It validates the job is a map and contains only allowed fields.
func validatePreActivationJobConfig(jobs map[string]any, jobName string) (map[string]any, error) {
	preActivationJob, exists := jobs[jobName]
	if !exists {
		return nil, nil
	}

	configMap, ok := preActivationJob.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("jobs.%s must be an object, got %T. Example:\njobs:\n  %s:\n    steps:\n      - run: echo hello", jobName, preActivationJob, jobName)
	}

	allowedFields := map[string]struct{}{
		"steps":     {},
		"outputs":   {},
		"pre-steps": {}, // handled by generic built-in pre-steps insertion in compiler_jobs.go
	}
	// Iterate in sorted order so the reported field is deterministic when several are invalid.
	for _, field := range sliceutil.SortedKeys(configMap) {
		if field == "setup-steps" {
			return nil, fmt.Errorf(
				"jobs.%s.setup-steps is not allowed for activation/pre-activation jobs because it can short-circuit protections. Use 'steps', 'outputs', or 'pre-steps' instead. Example:\njobs:\n  %s:\n    steps:\n      - run: echo hello",
				jobName, jobName,
			)
		}
		if !setutil.Contains(allowedFields, field) {
			return nil, fmt.Errorf("jobs.%s: unsupported field '%s'. Only 'steps', 'outputs', and 'pre-steps' are allowed. Example:\njobs:\n  %s:\n    steps:\n      - run: echo hello", jobName, field, jobName)
		}
	}
	return configMap, nil
}

// extractPreActivationJobSteps extracts and converts custom steps from a pre-activation config map.
func extractPreActivationJobSteps(jobName string, configMap map[string]any) (jobsteps.List, error) {
	stepsValue, hasSteps := configMap["steps"]
	if !hasSteps {
		return jobsteps.List{}, nil
	}

	stepsList, ok := stepsValue.([]any)
	if !ok {
		return jobsteps.List{}, fmt.Errorf("jobs.%s.steps must be an array of step objects, got %T. Example:\njobs:\n  %s:\n    steps:\n      - run: echo hello", jobName, stepsValue, jobName)
	}

	var steps jobsteps.List
	for i, step := range stepsList {
		stepMap, ok := step.(map[string]any)
		if !ok {
			return jobsteps.List{}, fmt.Errorf("jobs.%s.steps[%d] must be an object, got %T. Example:\njobs:\n  %s:\n    steps:\n      - run: echo hello", jobName, i, step, jobName)
		}
		steps.Append(authoredStep(stepMap))
	}

	compilerActivationJobsLog.Printf("Extracted %d custom steps from jobs.%s", steps.Len(), jobName)
	return steps, nil
}

// extractPreActivationJobOutputs extracts custom outputs from a pre-activation config map.
func extractPreActivationJobOutputs(jobName string, configMap map[string]any) (map[string]string, error) {
	outputsValue, hasOutputs := configMap["outputs"]
	if !hasOutputs {
		return nil, nil
	}

	outputsMap, ok := outputsValue.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("jobs.%s.outputs must be an object mapping output names to expressions, got %T. Example:\njobs:\n  %s:\n    outputs:\n      result: ${{ steps.my_step.outputs.result }}", jobName, outputsValue, jobName)
	}

	// If the same output key is defined in both variants, the second one (pre_activation) wins.
	result := make(map[string]string, len(outputsMap))
	for _, key := range sliceutil.SortedKeys(outputsMap) {
		val := outputsMap[key]
		valStr, ok := val.(string)
		if !ok {
			return nil, fmt.Errorf("jobs.%s.outputs.%s must be a string, got %T. Example:\njobs:\n  %s:\n    outputs:\n      %s: ${{ steps.my_step.outputs.result }}", jobName, key, val, jobName, key)
		}
		result[key] = valStr
	}
	compilerActivationJobsLog.Printf("Extracted %d custom outputs from jobs.%s", len(result), jobName)
	return result, nil
}

// buildPreActivationAppTokenMintStep generates a single GitHub App token mint step for use
// by all skip-if checks in the pre-activation job. The step ID is "pre-activation-app-token".
// Auth configuration comes from the top-level on.github-app field.
func (refs jobActionRefs) buildPreActivationAppTokenMintStep(appTokens *appTokenOrigins, app *GitHubAppConfig) []actions.Step {
	permissions := tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
		PermissionIssues:       PermissionRead,
		PermissionPullRequests: PermissionRead,
	})
	return refs.buildGitHubAppTokenMintStepForJob(appTokens,
		"pre_activation",
		app,
		permissions,
		"",
		"",
		"Generate GitHub App token for skip-if checks",
		string(constants.PreActivationAppTokenStepID),
	)
}

// referencesPreActivationOutputs returns true if the condition references the pre_activation job's
// own outputs (e.g., "needs.pre_activation.outputs.foo"). Such conditions cannot be applied to the
// pre_activation job itself (a job cannot reference its own outputs), so they are deferred to
// downstream jobs (activation, agent).
func referencesPreActivationOutputs(condition string) bool {
	if condition == "" {
		return false
	}
	return strings.Contains(condition, "needs."+string(constants.PreActivationJobName)+".outputs.")
}
