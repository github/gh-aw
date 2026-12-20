package workflow

import (
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func (c *compilerInputs) buildWorkQueueSafeOutputDownloadSteps(data *WorkflowData, agentArtifactPrefix string) []string {
	var steps []string
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForActivationJob(data) + constants.ActivationArtifactName.String(),
		DownloadPath: constants.TmpGhAwDirSlash,
		SetupEnvStep: false,
		StepName:     "Download activation artifact for work queue",
	}, c.getActionPin)...)
	steps = append(steps, c.buildWorkQueuePreparedAdapterDownloadSteps(data)...)
	if data.SafeOutputs.UploadAssets != nil {
		steps = append(steps,
			"      - name: Download Claim-scoped staged assets\n",
			"        continue-on-error: true\n",
			fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/download-artifact")),
			"        with:\n",
			"          name: "+agentArtifactPrefix+"safe-outputs-assets\n",
			"          path: "+constants.TmpGhAwAssetsDir+"\n",
		)
	}
	if data.SafeOutputs.UploadCodeCoverage != nil {
		steps = append(steps,
			"      - name: Download Claim-scoped coverage reports\n",
			"        continue-on-error: true\n",
			fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/download-artifact")),
			"        with:\n",
			"          name: "+agentArtifactPrefix+SafeOutputsUploadCodeCoverageStagingArtifactName+"\n",
			"          path: ${{ runner.temp }}/gh-aw/safeoutputs/upload-code-coverage/\n",
		)
	}
	return steps
}

func (c *compilerInputs) buildWorkQueuePreparedAdapterDownloadSteps(data *WorkflowData) []string {
	var steps []string
	for _, name := range workQueuePreparedAdapterNames(data) {
		artifactID := fmt.Sprintf("needs.%s.outputs.artifact_id", workQueuePreparedJobName(name))
		steps = append(steps,
			fmt.Sprintf("      - name: Download isolated Claim adapter preparation %s\n", name),
			fmt.Sprintf("        if: always() && %s != ''\n", artifactID),
			"        continue-on-error: true\n",
			fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/download-artifact")),
			"        with:\n",
			fmt.Sprintf("          artifact-ids: ${{ %s }}\n", artifactID),
			fmt.Sprintf("          path: %s/claim-adapters/%s/0/claims/\n", constants.TmpGhAwDir, name),
		)
	}
	return steps
}

// buildWorkQueueFinishStep publishes the worker's finish commit after Process Safe Outputs
// has applied (and recorded) the Claim-scoped effects.
func (c *compilation) buildWorkQueueFinishStep(engines engineBinding, data *WorkflowData) []string {
	if !isWorkQueueParticipant(data) || !workQueueRequiresAssignment(data) {
		return nil
	}
	steps := []string{
		"      - name: Finish work queue claim\n",
		"        id: work_queue_finish\n",
	}
	env := workQueueStepEnv(workQueueCLIDefaultToken, c.workQueuePolicyEnvironment(data))
	if c.workQueueProjectsIssues(data) {
		env = append(env, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN: "+c.workQueueProjectorToken(data, "safe_outputs")+"\n")
		if workQueueProjectorTokenRequired(data) {
			env = append(env, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED: \"true\"\n")
		}
	}
	env = append(env,
		"          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}\n",
		"          GH_AW_WORK_QUEUE_FINISH_INTENT: "+constants.WorkQueueFinishIntentPath+"\n",
		"          GH_AW_WORK_QUEUE_EFFECTS: "+constants.WorkQueueEffectsPath+"\n",
	)
	var staged *TemplatableBool
	if data.SafeOutputs != nil {
		staged = data.SafeOutputs.Staged
	}
	if value := resolveSafeOutputsStagedValue(c.trialMode, staged); value != nil {
		if conditions.IsExpression(*value) {
			env = append(env, "          GH_AW_SAFE_OUTPUTS_STAGED: "+*value+"\n")
		} else {
			env = append(env, "          GH_AW_SAFE_OUTPUTS_STAGED: \"true\"\n")
		}
	}
	if isQueueRoutedRequestContinuation(data.SafeOutputs) {
		env = append(env, c.workQueueContinuationFinishEnv(engines, data)...)
	}
	steps = append(steps, env...)
	return append(steps, workQueueStepRun("finish", "--require-assignment")...)
}

func (c *compilation) buildWorkQueueControlProcessingStep(data *WorkflowData) ([]string, error) {
	if !isWorkQueueParticipant(data) || !data.EffectiveTools().WorkQueue.HasPolicy() {
		return nil, nil
	}
	names := workQueueControlWorkflows(data)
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
	steps := []string{
		"      - name: Process trusted work queue controls\n",
		"        id: work_queue_controls\n",
	}
	env := workQueueStepEnv(resolveSafeOutputGitHubTokenForConfig(data, "", resolveSafeOutputGitHubToken, true), c.workQueuePolicyEnvironment(data))
	if c.workQueueProjectsIssues(data) {
		env = append(env, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN: "+c.workQueueProjectorToken(data, "safe_outputs")+"\n")
		if workQueueProjectorTokenRequired(data) {
			env = append(env, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED: \"true\"\n")
		}
	}
	env = append(env, "          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}\n")
	var staged *TemplatableBool
	if data.SafeOutputs != nil {
		staged = data.SafeOutputs.Staged
	}
	if value := resolveSafeOutputsStagedValue(c.trialMode, staged); value != nil {
		env = append(env, "          GH_AW_SAFE_OUTPUTS_STAGED: "+fmt.Sprintf("%q", *value)+"\n")
	}
	env = append(env, fmt.Sprintf("          GH_AW_GITHUB_TOKEN_SOURCE: %s\n", c.safeOutputGitHubTokenSource(data)))
	if dispatchToken != "" {
		env = append(env, "          GH_AW_WORK_QUEUE_DISPATCH_TOKEN: "+dispatchToken+"\n")
	}
	env = append(env, "          GH_AW_WORK_QUEUE_INTENTS: "+constants.WorkQueueIntentPath+"\n")
	env = append(env, "          GH_AW_WORK_QUEUE_CONTROL_CONFIG: "+fmt.Sprintf("%q", string(encoded))+"\n")
	steps = append(steps, env...)
	var flags []string
	if isWorkQueueWorker(data) {
		flags = append(flags, "--require-assignment")
	}
	return append(steps, workQueueStepRun("controls", flags...)...), nil
}

func (c *compilation) workQueueProjectsIssues(data *WorkflowData) bool {
	return isWorkQueueParticipant(data) && workQueueIssuesConfig(data) != nil &&
		!c.trialMode && (data.SafeOutputs == nil || !safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged))
}

func workQueueControlWorkflows(data *WorkflowData) []string {
	if data.SafeOutputs != nil && data.SafeOutputs.DispatchWorkflow != nil {
		return slices.Clone(data.SafeOutputs.DispatchWorkflow.Workflows)
	}
	return nil
}
