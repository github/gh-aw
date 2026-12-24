package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func (c *compilation) buildWorkQueueSafeOutputDownloadSteps(data *WorkflowData, agentArtifactPrefix string) []actions.Step {
	steps := buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForActivationJob(data.Triggers.YAML) + constants.ActivationArtifactName.String(),
		DownloadPath: constants.TmpGhAwDirSlash,
		SetupEnvStep: false,
		StepName:     "Download activation artifact for work queue",
	}, c.getActionPin)
	steps = append(steps, c.buildWorkQueuePreparedAdapterDownloadSteps(data)...)
	if data.SafeOutputs.UploadAssets != nil {
		steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
			StepName:     "Download Claim-scoped staged assets",
			ArtifactName: agentArtifactPrefix + "safe-outputs-assets",
			DownloadPath: constants.TmpGhAwAssetsDir,
		}, c.getActionPin)...)
	}
	if data.SafeOutputs.UploadCodeCoverage != nil {
		steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
			StepName:     "Download Claim-scoped coverage reports",
			ArtifactName: agentArtifactPrefix + SafeOutputsUploadCodeCoverageStagingArtifactName,
			DownloadPath: "${{ runner.temp }}/gh-aw/safeoutputs/upload-code-coverage/",
		}, c.getActionPin)...)
	}
	return steps
}

func (c *compilation) buildWorkQueuePreparedAdapterDownloadSteps(data *WorkflowData) []actions.Step {
	var steps []actions.Step
	for _, name := range workQueuePreparedAdapterNames(data) {
		artifactID := fmt.Sprintf("needs.%s.outputs.artifact_id", workQueuePreparedJobName(name))
		step := actions.ActionStep{Uses: c.getActionPin("actions/download-artifact")}
		step.Name = "Download isolated Claim adapter preparation " + name
		step.If = actions.Context("always() && " + artifactID + " != ''")
		step.ContinueOnError = actions.Boolean(true)
		step.SetWith("artifact-ids", actions.Literal("${{ "+artifactID+" }}"))
		step.SetWith("path", actions.Literal(constants.TmpGhAwDir+"/claim-adapters/"+name+"/0/claims/"))
		steps = append(steps, step)
	}
	return steps
}

// buildWorkQueueFinishStep publishes the worker's finish commit after Process Safe Outputs
// has applied (and recorded) the Claim-scoped effects.
func (c *compilation) buildWorkQueueFinishStep(engines engineBinding, data *WorkflowData) actions.Step {
	if !isWorkQueueParticipant(data) || !workQueueRequiresAssignment(data) {
		return nil
	}
	env := workQueuePolicyEnvironment(data.EffectiveTools().WorkQueue, data.SafeOutputs, c.compileState.features.queue.PolicyJSON)
	if workQueueProjectsIssues(data, c.settings.trialMode) {
		env = append(env, workQueueProjectorEnv(workQueueProjectorToken(data, "safe_outputs"), workQueueProjectorTokenRequired(data))...)
	}
	env = append(env,
		workQueueEnv{Key: "GH_AW_JOB_CHECK_RUN_ID", Value: "${{ job.check_run_id }}"},
		workQueueEnv{Key: "GH_AW_WORK_QUEUE_FINISH_INTENT", Value: constants.WorkQueueFinishIntentPath},
		workQueueEnv{Key: "GH_AW_WORK_QUEUE_EFFECTS", Value: constants.WorkQueueEffectsPath},
	)
	env = append(env, workQueueStagedEnv(c.settings.trialMode, data.SafeOutputs)...)
	if isQueueRoutedRequestContinuation(data.SafeOutputs) {
		env = append(env, workQueueContinuationFinishEnv(data.SafeOutputs.RequestContinuation, c.addBoundHandlerManagerConfigEnvVar(engines, data))...)
	}
	return workQueueStep{
		Name:    "Finish work queue claim",
		ID:      "work_queue_finish",
		Uses:    c.getCachedActionPin("actions/github-script"),
		Token:   workQueueDefaultToken,
		Env:     env,
		Step:    "finish",
		Options: "{ requireAssignment: true }",
	}.Action()
}

func (c *compilation) buildWorkQueueControlProcessingStep(data *WorkflowData) (actions.Step, error) {
	if !isWorkQueueParticipant(data) || !data.EffectiveTools().WorkQueue.HasPolicy() {
		return nil, nil
	}
	names := workQueueControlWorkflows(data.SafeOutputs)
	config := map[string]any{"work_queue_enabled": true, "work_queue_workflows": names, "aw_context_workflows": names}
	if data.SafeOutputs != nil && data.SafeOutputs.DispatchWorkflow != nil {
		config = safeoutputs.DispatchWorkflowSettings(data.SafeOutputs)
		config["work_queue_workflows"] = names
		config["aw_context_workflows"] = names
	}
	config["work_queue_enabled"] = true
	// The launch credential reaches the CLI as its own variable, not inside the config.
	dispatchToken, _ := config["github-token"].(string)
	delete(config, "github-token")
	encoded, err := safeoutputs.MarshalSafeOutputsConfig(config)
	if err != nil {
		return nil, fmt.Errorf("work-queue: serialize protected control configuration: %w", err)
	}
	env := workQueuePolicyEnvironment(data.EffectiveTools().WorkQueue, data.SafeOutputs, c.compileState.features.queue.PolicyJSON)
	if workQueueProjectsIssues(data, c.settings.trialMode) {
		env = append(env, workQueueProjectorEnv(workQueueProjectorToken(data, "safe_outputs"), workQueueProjectorTokenRequired(data))...)
	}
	env = append(env, workQueueEnv{Key: "GH_AW_JOB_CHECK_RUN_ID", Value: "${{ job.check_run_id }}"})
	env = append(env, workQueueStagedEnv(c.settings.trialMode, data.SafeOutputs)...)
	env = append(env, workQueueEnv{Key: "GH_AW_GITHUB_TOKEN_SOURCE", Value: strings.Trim(safeOutputGitHubTokenSource(data.SafeOutputs), `"`)})
	if dispatchToken != "" {
		env = append(env, workQueueEnv{Key: "GH_AW_WORK_QUEUE_DISPATCH_TOKEN", Value: dispatchToken})
	}
	env = append(env, workQueueEnv{Key: "GH_AW_WORK_QUEUE_INTENTS", Value: constants.WorkQueueIntentPath})
	env = append(env, workQueueEnv{Key: "GH_AW_WORK_QUEUE_CONTROL_CONFIG", Value: string(encoded)})
	step := workQueueStep{
		Name:  "Process trusted work queue controls",
		ID:    "work_queue_controls",
		Uses:  c.getCachedActionPin("actions/github-script"),
		Token: resolveSafeOutputGitHubTokenForConfig(data, "", resolveSafeOutputGitHubToken, true),
		Env:   env,
		Step:  "controls",
	}
	if data.EffectiveTools().WorkQueue.IsWorker() {
		step.Options = "{ requireAssignment: true }"
	}
	return step.Action(), nil
}

func workQueueProjectsIssues(data *WorkflowData, trial bool) bool {
	return isWorkQueueParticipant(data) && workQueueIssuesConfig(data) != nil &&
		!trial && (data.SafeOutputs == nil || !safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged))
}

func workQueueControlWorkflows(so *SafeOutputsConfig) []string {
	if so != nil && so.DispatchWorkflow != nil {
		return slices.Clone(so.DispatchWorkflow.Workflows)
	}
	return nil
}
