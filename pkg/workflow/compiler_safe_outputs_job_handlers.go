package workflow

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// buildSafeOutputsHandlerOutputsAndActionSteps builds the handler-manager step (if needed),
// all job-level outputs derived from the handler, SARIF artifact upload, custom action steps,
// and the named convenience outputs for first-created items.
// It returns the collected steps, outputs map, and the list of safe-output step names registered.
func (c *compilation) buildSafeOutputsHandlerOutputsAndActionSteps(appTokens *appTokenOrigins, in outputJobInputs, data *WorkflowData, agentArtifactPrefix string) (*safeOutputsHandlerOutputsAndActionState, error) {
	state := safeOutputsHandlerOutputsAndActionState{outputs: make(map[string]string)}
	if err := c.appendCustomScriptFilesStep(data, &state, in.routes); err != nil {
		return nil, err
	}
	c.appendUploadArtifactStagingDownloadStep(data.SafeOutputs, agentArtifactPrefix, &state)
	c.appendPullRequestArtifactImageStagingDownloadStep(data.SafeOutputs, agentArtifactPrefix, &state)
	if err := c.appendHandlerManagerStep(appTokens, in.engines, data, &state); err != nil {
		return nil, err
	}
	if step := c.buildWorkQueueFinishStep(in.engines, data); step != nil {
		state.steps = append(state.steps, step)
	}
	c.appendLedgerTransactionsArtifactUpload(data, &state)
	c.appendSarifArtifactUploadStep(data, agentArtifactPrefix, &state)
	if err := c.appendCustomActionSteps(data, &state); err != nil {
		return nil, err
	}
	addNamedSafeOutputHandlerOutputs(data.SafeOutputs, state.outputs)

	return &state, nil
}

type safeOutputsHandlerOutputsAndActionState struct {
	connectors          []actions.Step
	scripts             actions.Step
	steps               []actions.Step
	customActions       jobsteps.List
	outputs             map[string]string
	safeOutputStepNames []string
}

// hasHandlerManagerTypes reports whether the workflow configures any safe-output type that is
// processed by the consolidated handler manager step (as opposed to a dedicated job/step).
func hasHandlerManagerTypes(data *WorkflowData) bool {
	if safeoutputs.NeedsManager(data.SafeOutputs) {
		return true
	}
	return isWorkQueueParticipant(data) ||
		safeoutputs.IsRoutedRequestContinuation(data.SafeOutputs) || // Process Safe Outputs is the only route consumer
		len(data.SafeOutputs.Scripts) > 0 || // Custom scripts run in the handler loop
		len(data.SafeOutputs.Actions) > 0 || // Custom actions need handler to export their payloads
		(data.EffectiveTools().Memory.Ledger != nil && data.EffectiveTools().Memory.Ledger.Enabled())
}

func (c *compilation) appendLedgerTransactionsArtifactUpload(data *WorkflowData, state *safeOutputsHandlerOutputsAndActionState) {
	if data.EffectiveTools().Memory.Ledger == nil || !data.EffectiveTools().Memory.Ledger.Enabled() {
		return
	}
	step := actions.ActionStep{Uses: c.getActionPin("actions/upload-artifact")}
	step.Name = "Upload validated ledger transactions"
	step.SetWith("name", actions.Literal(ledgerTransactionsArtifactName))
	step.SetWith("path", actions.Literal(ledgerTransactionsArtifactPath))
	step.SetWith("if-no-files-found", actions.Literal("error"))
	step.SetWith("retention-days", actions.Number(1))
	state.steps = append(state.steps, step)
}

// appendCustomScriptFilesStep appends the setup step(s) for writing custom safe-output scripts to
// disk, when the workflow declares any, to the accumulated job state.
func (c *compilation) appendCustomScriptFilesStep(data *WorkflowData, state *safeOutputsHandlerOutputsAndActionState, routes connectorRoutes) error {
	for _, alias := range sliceutil.SortedKeys(data.Connectors.Resolved) {
		if data.Connectors.Resolved[alias].SafeOutputs != nil {
			if isWorkQueueParticipant(data) {
				return fmt.Errorf("connectors.%s.safe-outputs is not supported for work-queue participants; independent connector effect verification is required", alias)
			}
		}
	}
	timeout := ""
	if len(routes["safe-output"].brokers) > 0 {
		timeout = strconv.Itoa(safeOutputsJobTimeoutMinutes(data.SafeOutputs))
		if override, ok := builtinJobTimeoutOverride(data.Jobs, string(constants.SafeOutputsJobName)); ok {
			timeout = override
		}
	}
	state.connectors = c.connectorSteps(data.Connectors.Resolved, data.Engine, "safe-output", routes, timeout)
	if !isWorkQueueParticipant(data) && len(data.SafeOutputs.Scripts) > 0 {
		consolidatedSafeOutputsJobLog.Printf("Adding setup step for %d custom safe-output script(s)", len(data.SafeOutputs.Scripts))
		scriptSetupSteps, err := buildCustomScriptFilesStep(data.SafeOutputs.Scripts)
		if err != nil {
			return fmt.Errorf("failed to build custom script files step: %w", err)
		}
		state.scripts = scriptSetupSteps
	}
	return nil
}

// appendUploadArtifactStagingDownloadStep appends a step that downloads the upload-artifact
// staging artifact produced by the agent job, when the workflow uses the upload_artifact safe
// output, so the handler manager can process staged files.
func (c *compilation) appendUploadArtifactStagingDownloadStep(outputs *SafeOutputsConfig, agentArtifactPrefix string, state *safeOutputsHandlerOutputsAndActionState) {
	types := safeOutputsArtifactStagingTypes(outputs)
	if len(types) != 0 {
		consolidatedSafeOutputsJobLog.Print("Adding upload-artifact staging download step")
		condition := BuildSafeOutputType(types[0])
		for _, outputType := range types[1:] {
			condition = BuildOr(condition, BuildSafeOutputType(outputType))
		}
		stagingArtifactName := agentArtifactPrefix + SafeOutputsUploadArtifactStagingArtifactName
		step := actions.ActionStep{Uses: c.getActionPin("actions/download-artifact")}
		step.Name = "Download upload-artifact staging"
		step.If = actions.Context(RenderCondition(condition))
		step.ContinueOnError = actions.Boolean(true)
		step.SetWith("name", actions.Literal(stagingArtifactName))
		step.SetWith("path", actions.Literal(artifactStagingDirExpr))
		state.steps = append(state.steps, step)
	}
}

// appendPullRequestArtifactImageStagingDownloadStep downloads the dedicated PR image
// artifact before safe-output handlers run, allowing fail-closed rehydration.
func (c *compilation) appendPullRequestArtifactImageStagingDownloadStep(outputs *SafeOutputsConfig, agentArtifactPrefix string, state *safeOutputsHandlerOutputsAndActionState) {
	if step := pullRequestArtifactImageStagingDownloadStep(outputs, agentArtifactPrefix, c.getActionPin); step != nil {
		state.steps = append(state.steps, step)
	}
}

func pullRequestArtifactImageStagingDownloadStep(outputs *SafeOutputsConfig, agentArtifactPrefix string, pinAction func(string) string) actions.Step {
	types := pullRequestArtifactImageStagingTypes(outputs)
	if len(types) == 0 {
		return nil
	}
	consolidatedSafeOutputsJobLog.Print("Adding PR artifact image staging download step")
	condition := BuildSafeOutputType(types[0])
	for _, outputType := range types[1:] {
		condition = BuildOr(condition, BuildSafeOutputType(outputType))
	}
	stagingOutput := BuildPropertyAccess("needs.agent.outputs.pr_artifact_images_requested")
	condition = BuildAnd(condition, BuildEquals(stagingOutput, BuildStringLiteral("true")))
	step := actions.ActionStep{Uses: pinAction("actions/download-artifact")}
	step.Name = "Download PR artifact images"
	step.If = actions.Context(RenderCondition(condition))
	step.ContinueOnError = actions.Boolean(true)
	step.SetWith("name", actions.Literal(agentArtifactPrefix+SafeOutputsPullRequestArtifactImageStagingArtifactName))
	step.SetWith("path", actions.Literal(pullRequestArtifactImageStagingDirExpr))
	return step
}

// appendHandlerManagerStep appends the consolidated handler manager step, when the workflow
// declares any safe-output type it handles, and records its outputs and step name.
func (c *compilation) appendHandlerManagerStep(appTokens *appTokenOrigins, engines engineBinding, data *WorkflowData, state *safeOutputsHandlerOutputsAndActionState) error {
	if hasHandlerManagerTypes(data) {
		consolidatedSafeOutputsJobLog.Print("Using handler manager for safe outputs")
		state.steps = append(state.steps, c.addAppTokenMintingSteps(appTokens, data)...)
		handlerManagerStep, err := c.buildBoundHandlerManagerStep(engines, data)
		if err != nil {
			return err
		}
		state.steps = append(state.steps, handlerManagerStep)
		checkouts := NewCheckoutManager(data.Checkout.Entries)
		checkouts.resolveUnsignedCheckoutPushes(data.SafeOutputs)
		state.steps = append(state.steps, checkouts.unsignedPushCleanupSteps()...)
		state.safeOutputStepNames = append(state.safeOutputStepNames, "process_safe_outputs")
		addHandlerManagerOutputs(data, state.outputs)
	}
	return nil
}

// appendSarifArtifactUploadStep appends the step that uploads the SARIF artifact produced by the
// handler manager, when create_code_scanning_alert is configured and not staged, and exposes its
// sarif_file output for the downstream upload_code_scanning_sarif job.
func (c *compilation) appendSarifArtifactUploadStep(data *WorkflowData, agentArtifactPrefix string, state *safeOutputsHandlerOutputsAndActionState) {
	if !isWorkQueueParticipant(data) && data.SafeOutputs.CreateCodeScanningAlerts != nil && !safeoutputs.IsHandlerStaged(c.settings.trialMode || safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged), data.SafeOutputs.CreateCodeScanningAlerts.Staged) {
		consolidatedSafeOutputsJobLog.Print("Exposing sarif_file output for upload_code_scanning_sarif job")
		state.outputs["sarif_file"] = "${{ steps.process_safe_outputs.outputs.sarif_file }}"
		state.steps = append(state.steps, buildSarifArtifactUploadStep(agentArtifactPrefix, c.getActionPin))
	}
}

// appendCustomActionSteps appends the steps for any custom safe-output actions
// declared by the workflow, recording a step name for each so later steps can depend on it.
func (c *compilation) appendCustomActionSteps(data *WorkflowData, state *safeOutputsHandlerOutputsAndActionState) error {
	if isWorkQueueParticipant(data) {
		return nil
	}
	if len(data.SafeOutputs.Actions) > 0 {
		err := c.appendActionSteps(data, state)
		if err != nil {
			return err
		}

		for actionName := range data.SafeOutputs.Actions {
			normalizedName := stringutil.NormalizeSafeOutputIdentifier(actionName)
			state.safeOutputStepNames = append(state.safeOutputStepNames, "action_"+normalizedName)
		}
	}
	return nil
}

// addHandlerManagerOutputs populates the job outputs map with the common outputs exposed by the
// process_safe_outputs handler manager step, plus any conditional per-type outputs.
func addHandlerManagerOutputs(data *WorkflowData, outputs map[string]string) {
	maps.Copy(outputs, map[string]string{
		"process_safe_outputs_processed_count": "${{ steps.process_safe_outputs.outputs.processed_count }}",
		"process_safe_outputs_items_succeeded": "${{ steps.process_safe_outputs.outputs.items_succeeded }}",
		"process_safe_outputs_items_applied":   "${{ steps.process_safe_outputs.outputs.items_applied }}",
		"process_safe_outputs_items_skipped":   "${{ steps.process_safe_outputs.outputs.items_skipped }}",
		"process_safe_outputs_items_warnings":  "${{ steps.process_safe_outputs.outputs.items_warnings }}",
		"process_safe_outputs_items_cancelled": "${{ steps.process_safe_outputs.outputs.items_cancelled }}",
		"process_safe_outputs_items_deferred":  "${{ steps.process_safe_outputs.outputs.items_deferred }}",
		"process_safe_outputs_items_failed":    "${{ steps.process_safe_outputs.outputs.items_failed }}",
		"process_safe_outputs_status":          "${{ steps.process_safe_outputs.outputs.status }}",
		"create_discussion_errors":             "${{ steps.process_safe_outputs.outputs.create_discussion_errors }}",
		"create_discussion_error_count":        "${{ steps.process_safe_outputs.outputs.create_discussion_error_count }}",
		"code_push_failure_errors":             "${{ steps.process_safe_outputs.outputs.code_push_failure_errors }}",
		"code_push_failure_count":              "${{ steps.process_safe_outputs.outputs.code_push_failure_count }}",
	})
	addConditionalHandlerManagerOutputs(data, outputs)
}

// addConditionalHandlerManagerOutputs exposes trusted queue-control and handler-manager
// outputs only when the corresponding queue role or safe-output type is configured.
func addConditionalHandlerManagerOutputs(data *WorkflowData, outputs map[string]string) {
	if isWorkQueueParticipant(data) && data.EffectiveTools().WorkQueue.HasPolicy() {
		outputs["work_queue_requests"] = "${{ steps.work_queue_controls.outputs.work_queue_requests }}"
	}
	if workQueueRequiresAssignment(data) {
		outputs["work_queue_outcome"] = "${{ steps.work_queue_finish.outputs.work_queue_outcome }}"
	}
	if data.SafeOutputs.UploadArtifact != nil {
		for i := range data.SafeOutputs.UploadArtifact.MaxUploads {
			outputs[fmt.Sprintf("upload_artifact_slot_%d_tmp_id", i)] = fmt.Sprintf("${{ steps.process_safe_outputs.outputs.slot_%d_tmp_id }}", i)
		}
	}

}

func addNamedSafeOutputHandlerOutputs(so *SafeOutputsConfig, outputs map[string]string) {

	for name, source := range safeoutputs.NamedOutputs(so) {
		outputs[name] = "${{ steps.process_safe_outputs.outputs." + source + " }}"
	}
	if exportsActivationCommentLinks(so) {
		outputs["activation_comment_links"] = "${{ steps.process_safe_outputs.outputs.activation_comment_links }}"
	}

	if so.CallWorkflow != nil && so.AuthorizationRequirements["call_workflow"] != nil {
		outputs["call_workflow_record_index"] = "${{ steps.process_safe_outputs.outputs.call_workflow_record_index }}"
	}
}

// exportsActivationCommentLinks reports whether the safe_outputs job may append item links
// (created pull requests, fallback issues, pushed commits) to the activation comment.
// Those links are exported so the conclusion job can preserve them when it re-renders
// the activation comment with the final run status.
func exportsActivationCommentLinks(so *SafeOutputsConfig) bool {
	return so != nil && (so.CreatePullRequests != nil || so.PushToPullRequestBranch != nil)
}
