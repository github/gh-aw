package workflow

import (
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// Reusable-workflow jobs cannot contain steps. A separate job obtains a fresh
// decision immediately before releasing the selected launch to Actions.
func (c *compilation) buildCallWorkflowLaunchAuthorization(in outputJobInputs, data *WorkflowData, workflowName string, callJob *Job) (*Job, error) {
	if c.settings.dryRunEffects().DisableCustomJobs || data.SafeOutputs.AuthorizationRequirements["call_workflow"] == nil {
		return nil, nil
	}
	cfg := data.SafeOutputs.CallWorkflow
	permissions := tokenperms.NewContentsRead()
	permissions.Set(PermissionActions, PermissionRead)
	if !safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged), cfg.Staged) {
		permissions.Set(PermissionScope("id-token"), PermissionWrite)
	}
	setup := c.buildSafeOutputsSetupSteps(in.engines, data)
	var steps jobsteps.List
	steps.Reserve(setup.preStepSlots()...)
	steps.Append(generatedSteps(safeOutputsMasks(data, nil)))
	steps.Append(generatedSteps(buildAgentOutputDownloadSteps(artifactPrefixExprForAgentDownstreamJob(data.Triggers.YAML), c.getActionPin)))
	implementation := map[string]any{
		"workflow": workflowName, "path": callJob.Uses, "with": callJob.With,
		"revision": "${{ github.workflow_sha }}", "repository_id": "${{ github.repository_id }}",
	}
	gate, err := c.buildAuthorizationGateStep(data, "call_workflow", "workflow", implementation, cfg.Staged, authorizationGateOptions{
		Payload:    "${{ format('{{\"workflow\":{0},\"inputs\":{1}}}', toJSON(needs.safe_outputs.outputs.call_workflow_name), needs.safe_outputs.outputs.call_workflow_payload) }}",
		OutputPath: "${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}",
		Phase:      "launch:" + stringutil.NormalizeSafeOutputIdentifier(workflowName),
	})
	if err != nil {
		return nil, err
	}
	steps.Append(jobsteps.Generated(gate, nil))
	steps.Append(jobsteps.Generated(c.buildAuthorizationEvidenceUploadStep(data, "authorize-"+callJob.Name), nil))
	return newCallWorkflowAuthorization(callJob, c.formatFrameworkJobRunsOn(data), permissions, c.settings.buildJobLevelSafeOutputEnvVars(c.settings.gitRoot, &c.settings.report, c.settings.effectiveTrial(), c.engines.installedVersion, data, in.markdownPath), setup.requirements, steps), nil
}

func newCallWorkflowAuthorization(callJob *Job, runsOn any, permissions *Permissions, env map[string]string, setup setupRequirements, steps jobsteps.List) *Job {
	job := &Job{
		setup: setup,

		Name: "authorize-" + callJob.Name, RunsOn: runsOn,
		Needs: []string{"safe_outputs", "activation", "agent"}, Actions: &actions.Job{If: callJob.Actions.If},
		Permissions: permissions, TimeoutMinutes: 5,
		Env:     env,
		steps:   steps,
		Outputs: map[string]string{"authorized": "${{ steps.authorize_call_workflow.outputs.authorized }}"},
	}
	job.Env["GH_AW_AUTHORIZATION_SOURCE_RECORD_INDEX"] = "${{ needs.safe_outputs.outputs.call_workflow_record_index }}"
	callJob.Needs = append(callJob.Needs, "safe_outputs", job.Name)
	callJob.Actions.If = actions.Binary{
		Left: callJob.Actions.If, Operator: "&&",
		Right: actions.Binary{Left: actions.OutputRef{Job: actions.JobID(job.Name), Name: "authorized"}, Operator: "==", Right: actions.Literal("true")},
	}
	return job
}
