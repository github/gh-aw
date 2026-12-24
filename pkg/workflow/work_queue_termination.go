package workflow

import "github.com/github/gh-aw/pkg/workflow/actions"

// buildWorkQueueTerminationStep releases the run's Claims that are still open
// when the worker run ends without a finish commit, then projects Issues.
func (c *compilation) buildWorkQueueTerminationStep(appTokens *appTokenOrigins, data *WorkflowData) ([]string, actions.Step) {
	if !workQueueRequiresAssignment(data) {
		return nil, nil
	}
	issues := workQueueIssuesConfig(data) != nil
	var steps []string
	token := workQueueDefaultToken
	projectorStep := false
	if issues {
		projectorSteps := c.workQueueProjectorTokenSteps(appTokens, data, "conclusion")
		projectorStep = len(projectorSteps) > 0
		steps = append(steps, projectorSteps...)
		token = c.workQueueProjectorToken(data, "conclusion")
		if projectorStep {
			token = combineTokenExpressions(token, workQueueDefaultToken)
		}
	}
	env := workQueuePolicyEnvironment(data.EffectiveTools().WorkQueue, data.SafeOutputs, c.compileState.features.queue.PolicyJSON)
	if projectorStep {
		env = append(env, workQueueProjectorEnv(c.workQueueProjectorToken(data, "conclusion"), true)...)
	}
	if issues {
		env = append(env, workQueueEnv{Key: "GH_AW_JOB_CHECK_RUN_ID", Value: "${{ job.check_run_id }}"})
		env = append(env, workQueueEnv{Key: "GH_AW_WORKFLOW_ID", Value: data.WorkflowID})
	}
	if issues && data.TrackerID != "" {
		env = append(env, workQueueEnv{Key: "GH_AW_TRACKER_ID", Value: data.TrackerID})
	}
	return steps, workQueueStep{
		Name:  "Terminate work queue worker",
		ID:    "worker_termination",
		If:    "always()",
		Uses:  c.getCachedActionPin("actions/github-script"),
		Token: token,
		Env:   append(env, workQueueStagedEnv(c.settings.trialMode, data.SafeOutputs)...),
		Step:  "terminate",
	}.Action()
}
