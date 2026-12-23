package workflow

import "github.com/github/gh-aw/pkg/workflow/jobsteps"

// buildWorkQueueTerminationStep releases the run's Claims that are still open
// when the worker run ends without a finish commit, then projects Issues.
func (c *compilation) buildWorkQueueTerminationStep(appTokens *appTokenOrigins, data *WorkflowData) preparedJobSteps {
	if !workQueueRequiresAssignment(data) {
		return preparedJobSteps{}
	}
	issues := workQueueIssuesConfig(data) != nil
	var steps preparedJobSteps
	token := workQueueDefaultToken
	projectorStep := false
	if issues {
		projectorSteps := c.workQueueProjectorTokenSteps(appTokens, data, "conclusion")
		projectorStep = len(projectorSteps) > 0
		steps.stepSlots = []jobsteps.Slot{{Steps: projectorSteps}}
		token = c.workQueueProjectorToken(data, "conclusion")
		if projectorStep {
			token = combineTokenExpressions(token, workQueueDefaultToken)
		}
	}
	env := c.workQueuePolicyEnvironment(data)
	if projectorStep {
		env = append(env, workQueueProjectorEnv(c.workQueueProjectorToken(data, "conclusion"), true)...)
	}
	if issues {
		env = append(env, "          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}\n")
		env = append(env, formatYAMLEnv("          ", "GH_AW_WORKFLOW_ID", data.WorkflowID))
	}
	if issues && data.TrackerID != "" {
		env = append(env, formatYAMLEnv("          ", "GH_AW_TRACKER_ID", data.TrackerID))
	}
	steps.steps = workQueueStep{
		Name:  "Terminate work queue worker",
		ID:    "worker_termination",
		If:    "always()",
		Uses:  c.getCachedActionPin("actions/github-script"),
		Token: token,
		Env:   append(env, workQueueStagedEnv(c.settings.trialMode, data)...),
		Step:  "terminate",
	}.lines()
	return steps
}
