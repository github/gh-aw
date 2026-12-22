package workflow

import (
	"errors"
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var workQueueScheduleJobLog = logger.New("workflow:work_queue_schedule_job")

const workQueueScheduleJobName = string(constants.WorkQueueScheduleJobName)

// isScheduledWorkQueueWorker reports whether a queue worker declares on.schedule.
// Its scheduled runs submit Work for the worker instead of running the agent.
func isScheduledWorkQueueWorker(data *WorkflowData) bool {
	return isWorkQueueWorker(data) && hasWorkQueueScheduleTrigger(data)
}

// workQueueSchedulePool returns the pool a scheduled worker run submits to:
// tools.work-queue.schedule-pool, or the implicit default pool.
func workQueueSchedulePool(data *WorkflowData) string {
	if data == nil {
		return "default"
	}
	return data.EffectiveTools().WorkQueue.EffectiveSchedulePool()
}

// addWorkQueueScheduleJob adds the job that turns a scheduled worker run into a
// work-queue submission. Its needs, condition, and environment are copied from
// the finalized activation job by guardWorkQueueScheduleJobs.
func (c *compilation) addWorkQueueScheduleJob(jobs *JobManager, data *WorkflowData) error {
	if !isScheduledWorkQueueWorker(data) {
		return nil
	}
	if _, exists := data.Jobs[workQueueScheduleJobName]; exists {
		return fmt.Errorf("jobs.%s is compiler-owned and cannot be customized; scheduled work-queue workers generate it", workQueueScheduleJobName)
	}
	workQueueScheduleJobLog.Print("Adding scheduled work submission job")

	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef == "" && !c.settings.GetActionMode().IsScript() {
		return errors.New("setup action reference is required but could not be resolved")
	}

	checkout := c.generateCheckoutActionsFolder(data)
	setup := c.generateSetupStepForJob(checkout, workQueueScheduleJobName, data, setupActionRef, SetupActionDestination, false, "", "", "")
	steps := setup.steps
	env := []string{
		formatYAMLEnv("          ", "GH_AW_WORKFLOW_ID", data.WorkflowID),
		formatYAMLEnv("          ", "GH_AW_WORK_QUEUE_SCHEDULE_POOL", workQueueSchedulePool(data)),
	}
	if data.EffectiveTools().WorkQueue.HasBackoff() {
		env = append(env, formatYAMLEnv("          ", "GH_AW_WORK_QUEUE_BACKOFF", data.EffectiveTools().WorkQueue.Backoff.Env))
	}
	if data.EffectiveTools().WorkQueue.HasPolicy() && c.compileState.features.queue.PolicyJSON != "" {
		env = append(env, workQueuePolicyJSONEnvironment(c.compileState.features.queue.PolicyJSON)...)
	}
	steps = append(steps, workQueueStep{
		Name:  "Submit scheduled work",
		ID:    "work_queue_schedule",
		Uses:  c.getCachedActionPin("actions/github-script"),
		Token: workQueueDefaultToken,
		Env:   append(env, workQueueStagedEnv(c.settings.trialMode, data)...),
		Step:  "schedule",
	}.lines()...)
	if c.settings.GetActionMode().IsScript() {
		steps = append(steps, c.generateScriptModeCleanupStep(data))
	}

	return jobs.AddJob(buildWorkQueueScheduleJob(c.formatFrameworkJobRunsOn(data), preparedJobSteps{steps: steps, setup: setup.requirements}))
}

func buildWorkQueueScheduleJob(runsOn string, prepared preparedJobSteps) *Job {
	permissions := tokenperms.New()
	permissions.Set(PermissionContents, PermissionWrite)
	// A rerun reads earlier attempts' jobs so a submitted run is not submitted again.
	permissions.Set(PermissionActions, PermissionRead)

	return &Job{
		Name:           workQueueScheduleJobName,
		RunsOn:         runsOn,
		Permissions:    permissions,
		steps:          jobsteps.LegacyText(prepared.steps, nil),
		setup:          prepared.setup,
		TimeoutMinutes: 5,
	}
}

// syncWorkQueueScheduleJob copies the finalized activation job's needs, condition,
// and environment (manual approval included), so the schedule job submits Work
// exactly when a scheduled run would have activated, behind the same protections.
func syncWorkQueueScheduleJob(schedule, activation *Job) error {
	condition := "github.event_name == 'schedule'"
	if activation.If != "" {
		existing := conditions.StripExpressionWrapper(activation.If)
		if !isGatewayProvenanceCondition(existing) {
			return errors.New("jobs.activation.if must be one GitHub Actions expression, not interpolated text; use one complete ${{ }} wrapper or omit the wrapper")
		}
		condition += " && (" + existing + ")"
	}
	schedule.If = "${{ " + condition + " }}"
	schedule.actionsCondition = true
	schedule.Needs = slices.Clone(activation.Needs)
	schedule.Environment = activation.Environment
	return nil
}

// guardWorkQueueScheduleJobs syncs the schedule job from the finalized activation
// job, then gates every job off for schedule events except the schedule job and
// the jobs it needs, so a scheduled worker run only submits Work.
// Apply after typed condition lowering so no later pass rewrites the conditions.
func (jm *JobManager) guardWorkQueueScheduleJobs(data *WorkflowData) error {
	if !isScheduledWorkQueueWorker(data) {
		return nil
	}
	jobs := jm.GetAllJobs()
	schedule, exists := jobs[workQueueScheduleJobName]
	if !exists {
		return nil
	}
	if activation, exists := jobs[string(constants.ActivationJobName)]; exists {
		if err := syncWorkQueueScheduleJob(schedule, activation); err != nil {
			return err
		}
		// The copied needs were not part of the earlier dependency validation.
		if err := jm.ValidateDependencies(); err != nil {
			return fmt.Errorf("jobs.%s copies the activation job's needs: %w", workQueueScheduleJobName, err)
		}
	}

	exempt := map[string]struct{}{}
	pending := []string{workQueueScheduleJobName}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if setutil.Contains(exempt, name) {
			continue
		}
		exempt[name] = struct{}{}
		if job, exists := jobs[name]; exists {
			pending = append(pending, job.Needs...)
		}
	}

	for _, name := range sliceutil.SortedKeys(jobs) {
		if setutil.Contains(exempt, name) {
			continue
		}
		job := jobs[name]
		condition := "github.event_name != 'schedule'"
		if job.If != "" {
			existing := conditions.StripExpressionWrapper(job.If)
			if !isGatewayProvenanceCondition(existing) {
				return fmt.Errorf("jobs.%s.if must be one GitHub Actions expression, not interpolated text; use one complete ${{ }} wrapper or omit the wrapper", name)
			}
			condition += " && (" + existing + ")"
		}
		job.If = "${{ " + condition + " }}"
		// Folded YAML would append text outside the expression and make it truthy.
		job.actionsCondition = true
	}
	return nil
}
