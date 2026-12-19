package workflow

import "fmt"

// buildWorkQueueTerminationStep releases the run's Claims that are still open
// when the worker run ends without a finish commit, then projects Issues.
func (c *compilation) buildWorkQueueTerminationStep(data *WorkflowData) []string {
	if !workQueueRequiresAssignment(data) {
		return nil
	}
	issues := workQueueIssuesConfig(data) != nil
	var steps []string
	token := workQueueCLIDefaultToken
	projectorStep := false
	if issues {
		projectorSteps := c.workQueueProjectorTokenSteps(data, "conclusion")
		projectorStep = len(projectorSteps) > 0
		steps = append(steps, projectorSteps...)
		token = c.workQueueProjectorToken(data, "conclusion")
		if projectorStep {
			token = combineTokenExpressions(token, workQueueCLIDefaultToken)
		}
	}
	steps = append(steps,
		"      - name: Terminate work queue worker\n",
		"        id: worker_termination\n",
		"        if: always()\n",
	)
	steps = append(steps, workQueueStepEnv(token, c.workQueuePolicyEnvironment(data))...)
	if projectorStep {
		steps = append(steps, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN: "+c.workQueueProjectorToken(data, "conclusion")+"\n")
		steps = append(steps, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED: \"true\"\n")
	}
	if issues {
		steps = append(steps, "          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}\n")
		steps = append(steps, formatYAMLEnv("          ", "GH_AW_WORKFLOW_ID", data.WorkflowID))
	}
	if issues && data.TrackerID != "" {
		steps = append(steps, formatYAMLEnv("          ", "GH_AW_TRACKER_ID", data.TrackerID))
	}
	var staged *TemplatableBool
	if data.SafeOutputs != nil {
		staged = data.SafeOutputs.Staged
	}
	if value := resolveSafeOutputsStagedValue(c.trialMode, staged); value != nil {
		steps = append(steps, fmt.Sprintf("          GH_AW_SAFE_OUTPUTS_STAGED: %q\n", *value))
	}
	return append(steps, workQueueStepRun("terminate")...)
}
