package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

const conclusionWorkQueueActivationArtifactDir = "${{ runner.temp }}/gh-aw-activation"

func buildDetectionNoVerdictCondition() ConditionNode {
	job := "needs." + string(constants.DetectionJobName)
	reason := BuildPropertyAccess(job + ".outputs.detection_reason")
	return BuildAnd(
		BuildNotEquals(BuildPropertyAccess(job+".result"), BuildStringLiteral("skipped")),
		BuildOr(
			BuildEquals(reason, BuildStringLiteral("agent_failure")),
			BuildOr(
				BuildEquals(reason, BuildStringLiteral("parse_error")),
				BuildEquals(BuildPropertyAccess(job+".outputs.detection_conclusion"), BuildStringLiteral("")),
			),
		),
	)
}

// buildDetectionQuotaBlockedSummaryStep surfaces a detection deferred by GitHub API
// quota exhaustion in the final summary. It makes no API calls: the quota is
// exhausted, and deferred detection is not a security pass.
func buildDetectionQuotaBlockedSummaryStep() []string {
	job := "needs." + string(constants.DetectionJobName)
	condition := BuildAnd(
		BuildFunctionCall("always"),
		BuildEquals(BuildPropertyAccess(job+".outputs.detection_reason"), BuildStringLiteral("github_api_quota_exhausted")),
	)
	return []string{
		"      - name: Report quota-blocked threat detection\n",
		fmt.Sprintf("        if: %s\n", RenderCondition(condition)),
		"        run: |\n",
		"          echo \"::warning::GitHub API quota exhausted: threat detection was deferred and is not a security pass. Safe outputs were not published; agent artifacts are retained for a later run.\"\n",
		"          {\n",
		"            echo \"### GitHub API quota exhausted\"\n",
		"            echo \"\"\n",
		"            echo \"Threat detection was deferred because AWF attestation verification could not complete before the GitHub API quota reset. This is not a security pass: safe outputs were not published, and completed agent artifacts are retained. See the detection job summary for resource, limit, remaining, and reset details.\"\n",
		"          } >> \"$GITHUB_STEP_SUMMARY\"\n",
	}
}

// buildConclusionSetupSteps extracts the common setup, token minting, and artifact steps.
func (c *Compiler) buildConclusionSetupSteps(data *WorkflowData) []string {
	var steps []string
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.actionMode.IsScript() {
		// For dev mode (local action path), checkout the actions folder first
		steps = append(steps, c.generateCheckoutActionsFolder(data)...)

		// Notify comment job doesn't need project support
		// Conclusion/notify job depends on activation, reuse its trace ID
		notifyTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		notifyParentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		steps = append(steps, c.generateSetupStepForJob("conclusion", data, setupActionRef, SetupActionDestination, false, notifyTraceID, notifyParentSpanID, "")...)
	}

	if usesTokenBrokerSafeOutputs(data) {
		steps = append(steps, c.buildGitHubBrokerTokenStep(data, "safe-outputs-app-token")...)
	}
	if data.SafeOutputs.GitHubApp != nil {
		// Reaction cleanup uses the activation credential, not the safe-output App.
		permissions := conclusionSafeOutputAppPermissions(data)
		var appTokenFallbackRepo string
		if hasWorkflowCallTrigger(data.On) {
			appTokenFallbackRepo = activationTargetRepoNameExpr
		}
		steps = append(steps, c.buildGitHubAppTokenMintStepForRepository(
			"conclusion",
			data.SafeOutputs.GitHubApp,
			permissions,
			appTokenFallbackRepo,
			inferSingleCheckoutRepositoryForGitHubAppOwner(data),
		)...)
	}

	// Add artifact download steps once (shared by noop and conclusion steps).
	// In workflow_call context, use the per-invocation prefix to avoid artifact name clashes.
	steps = append(steps, buildAgentOutputDownloadSteps(artifactPrefixExprForDownstreamJob(data), c.getActionPin)...)
	steps = append(steps, buildWorkflowInfoDownloadSteps(artifactPrefixExprForDownstreamJob(data), c.getActionPin)...)
	if isModelRoutingEnabled(data) || data.EngineConfig != nil && data.EngineConfig.ID == string(constants.CopilotEngine) {
		steps = append(steps,
			"      - name: Restore runtime model metadata\n",
			"        if: always()\n",
			"        run: |\n",
			"          if [ -f /tmp/gh-aw/runtime/aw_info.json ]; then cp /tmp/gh-aw/runtime/aw_info.json /tmp/gh-aw/aw_info.json; fi\n",
		)
	}
	// Download the detection artifact (when threat detection is enabled) so its firewall
	// proxy/audit logs (collected under threat-detection/sandbox/firewall/ by
	// buildCopyDetectionFirewallLogsStep) land at the paths collect_usage_artifact_files.sh
	// expects, letting detection-phase usage surface in the usage artifact and count toward
	// the AI-credits budget cap (see gh-aw#54047).
	if IsDetectionJobEnabled(data.SafeOutputs) {
		steps = append(steps,
			"      - name: Warn if threat detection produced no verdict\n",
			fmt.Sprintf("        if: %s\n", RenderCondition(BuildAnd(BuildFunctionCall("always"), buildDetectionNoVerdictCondition()))),
			"        run: echo \"::warning::Threat detection produced no security verdict. Review the detection job logs before trusting the agent outputs.\"\n",
		)
		steps = append(steps, buildDetectionQuotaBlockedSummaryStep()...)
		steps = append(steps, buildDetectionArtifactDownloadSteps(artifactPrefixExprForDownstreamJob(data), c.getActionPin)...)
	}
	steps = append(steps, buildUsageArtifactInputDownloadSteps(artifactPrefixExprForDownstreamJob(data), c.hasEvalsJob(data), usageExperimentArtifactName(data), c.getActionPin)...)
	if data.Slices.LSP.StructuralDiffs {
		steps = append(steps, c.buildConclusionStructuralDiffDownloadSteps(data)...)
	}
	return append(steps, c.buildAzureBrokerEvidenceDownloadSteps(data)...)
}

func (c *Compiler) buildConclusionStructuralDiffDownloadSteps(data *WorkflowData) []string {
	condition := fmt.Sprintf("always() && needs.%[1]s.result == 'success' && needs.%[1]s.outputs.produced == 'true'", structuralDiffsJobName)
	steps := []string{
		"      - name: Prepare isolated structural diff download\n",
		"        id: prepare-structural-diff-download\n",
		fmt.Sprintf("        if: %s\n", condition),
		"        continue-on-error: true\n",
		"        shell: bash\n",
		"        run: |\n",
		"          set -euo pipefail\n",
		"          directory=$(mktemp -d \"$RUNNER_TEMP/gh-aw-structural-diffs.XXXXXXXX\")\n",
		"          printf 'directory=%s\\n' \"$directory\" >> \"$GITHUB_OUTPUT\"\n",
	}
	return append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForDownstreamJob(data) + structuralDiffsArtifactName,
		DownloadPath: "${{ steps.prepare-structural-diff-download.outputs.directory }}",
		StepName:     "Download structural diff evidence",
		StepID:       "download-structural-diffs",
		IfCondition:  condition + " && steps.prepare-structural-diff-download.outcome == 'success'",
	}, c.getActionPin)...)
}

func (c *Compiler) buildAzureBrokerEvidenceDownloadSteps(data *WorkflowData) []string {
	const evidenceRoot = "/tmp/gh-aw/azure-broker"
	steps := []string{
		"      - name: Clear Azure token broker evidence directory\n",
		"        id: clear_azure_broker_evidence\n",
		"        if: always()\n",
		"        shell: bash\n",
		"        run: |\n",
		"          test ! -L /tmp/gh-aw\n",
		"          rm -rf -- " + evidenceRoot + "\n",
		"          test ! -e " + evidenceRoot + " && test ! -L " + evidenceRoot + "\n",
	}
	for _, phase := range []string{"agent", "safe-output"} {
		if len(c.connectorAzureBrokerSteps(data, phase, false)) == 0 {
			continue
		}
		steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
			ArtifactName: artifactPrefixExprForDownstreamJob(data) + "azure-token-broker-" + phase,
			DownloadPath: path.Join(evidenceRoot, phase),
			StepName:     "Download Azure token broker " + phase + " evidence",
			IfCondition:  "always() && steps.clear_azure_broker_evidence.outcome == 'success'",
		}, c.getActionPin)...)
	}
	return steps
}

func conclusionSafeOutputAppPermissions(data *WorkflowData) *Permissions {
	appData := *data
	appData.Slices.ActivationFeedback.Reaction.RemoveOnComplete = false
	return computeConclusionJobPermissions(&appData)
}

func (c *Compiler) buildConclusionWorkQueueSummaryStep(data *WorkflowData) []string {
	if !isWorkQueueEnabled(data) {
		return nil
	}
	steps := buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForDownstreamJob(data) + constants.ActivationArtifactName.String(),
		DownloadPath: conclusionWorkQueueActivationArtifactDir,
		StepName:     "Download activation artifact for work queue summary",
		IfCondition:  "always()",
	}, c.getActionPin)
	steps = append(steps,
		"      - name: Summarize work queue activity\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/github-script")),
	)
	return append(steps,
		"        with:\n",
		"          script: |\n",
		"            const { main } = require('${{ runner.temp }}/gh-aw/actions/work_queue_summary.cjs');\n",
		fmt.Sprintf("            await main({ core, githubClient: github, context, snapshotPath: '%s' });\n", path.Join(conclusionWorkQueueActivationArtifactDir, "work-queue.snapshot.json")),
	)
}

// buildConclusionNoOpStep builds the merged no-op handler step.
func (c *Compiler) buildConclusionNoOpStep(data *WorkflowData, mainJobName string, hasAddCommentJob bool) []string {
	// Add noop processing step if noop is configured.
	// This single step replaces the former two-step "Process No-Op Messages" + "Handle No-Op Message"
	// sequence: handle_noop_message.cjs now loads agent output directly (no cross-step dep).
	if data.SafeOutputs.NoOp == nil {
		return nil
	}
	var envVars []string
	envVars = append(envVars, buildTemplatableIntEnvVar("GH_AW_NOOP_MAX", data.SafeOutputs.NoOp.Max)...)
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.Name, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(c.markdownPath))...)
	envVars = append(envVars, buildEngineMetadataEnvVars(data.EngineConfig, data.Model, mainJobName)...)
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENT_CONCLUSION: ${{ needs.%s.result }}\n", mainJobName))
	envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_NOOP_REPORT_AS_ISSUE", data.SafeOutputs.NoOp.ReportAsIssue)...)
	if data.SafeOutputs.NoOp.ReportAsIssue == nil {
		envVars = append(envVars, "          GH_AW_NOOP_REPORT_AS_ISSUE: \"true\"\n")
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AIC: ${{ needs.%s.outputs.aic }}\n", mainJobName))
	if IsDetectionJobEnabled(data.SafeOutputs) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_THREAT_DETECTION_AIC: ${{ needs.%s.outputs.aic }}\n", constants.DetectionJobName))
	}
	if c.hasEvalsJob(data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_EVALS_AIC: ${{ needs.%s.outputs.aic }}\n", constants.EvalsJobName))
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AMBIENT_CONTEXT: ${{ needs.%s.outputs.ambient_context }}\n", mainJobName))
	if data.WorkflowID != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", data.WorkflowID))
		if isSteeringIssueEnabled(data) {
			envVars = append(envVars,
				"          GH_AW_STEERING_ISSUE_NUMBER: ${{ needs.activation.outputs.steering_issue_number }}\n",
				"          GH_AW_STEERING_ISSUE_URL: ${{ needs.activation.outputs.steering_issue_url }}\n",
			)
		}
	}
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:      "Process no-op messages",
		StepID:        "noop",
		StepCondition: conclusionReportStepCondition(data, "", hasAddCommentJob),
		MainJobName:   mainJobName,
		CustomEnvVars: envVars,
		ScriptFile:    "handle_noop_message.cjs",
		CustomToken:   data.SafeOutputs.NoOp.GitHubToken,
	})
}

// buildConclusionDetectionRunsStep builds the detection-runs logging step.
func (c *Compiler) buildConclusionDetectionRunsStep(data *WorkflowData, mainJobName string, hasAddCommentJob bool) []string {
	// Add detection runs logging step if threat detection is enabled.
	// This posts a comment to the "[aw] Detection Runs" tracking issue whenever
	// the detection job produces a warning or failure conclusion.
	// Allow opting out of the "[aw] Detection Runs" tracking issue independently of
	// threat detection itself via safe-outputs.threat-detection.report-as-issue: false.
	if !conclusionDetectionMayCreateIssue(data) {
		notifyCommentLog.Print("Skipping detection runs logging step: detection is not runnable or report-as-issue is disabled")
		return nil
	}
	envVars := buildWorkflowMetadataEnvVarsWithTrackerID(data.Name, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(c.markdownPath))
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_CONCLUSION: ${{ needs.%s.outputs.detection_conclusion }}\n", constants.DetectionJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_REASON: ${{ needs.%s.outputs.detection_reason }}\n", constants.DetectionJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_THREAT_KINDS: ${{ needs.%s.outputs.detection_threat_kinds }}\n", constants.DetectionJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_MODELS: ${{ needs.%s.outputs.detection_models || '[]' }}\n", constants.DetectionJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_MODEL_NAMES_UNAVAILABLE: ${{ needs.%s.outputs.detection_model_names_unavailable || 'false' }}\n", constants.DetectionJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_RUN_DETECTION: ${{ needs.%s.outputs.run_detection }}\n", constants.DetectionJobName))
	stepCondition := ""
	if isWorkQueueParticipant(data) {
		stepCondition = "always()"
	} else if isSteeringIssueEnabled(data) && hasAddCommentJob {
		stepCondition = RenderCondition(BuildAnd(BuildFunctionCall("success"), buildConclusionCommentCondition(data)))
	}
	steps := c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:      "Log detection run",
		StepID:        "detection_runs",
		StepCondition: stepCondition,
		MainJobName:   mainJobName,
		CustomEnvVars: envVars,
		ScriptFile:    "handle_detection_runs.cjs",
	})
	notifyCommentLog.Print("Added detection runs logging step to conclusion job")
	return steps
}

// buildConclusionMissingToolStep builds the missing-tool handler step.
func (c *Compiler) buildConclusionMissingToolStep(data *WorkflowData, mainJobName string, hasAddCommentJob bool) []string {
	// Add missing_tool processing step if missing-tool is configured
	if data.SafeOutputs.MissingTool == nil {
		return nil
	}
	var envVars []string
	envVars = append(envVars, buildTemplatableIntEnvVar("GH_AW_MISSING_TOOL_MAX", data.SafeOutputs.MissingTool.Max)...)
	envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_MISSING_TOOL_CREATE_ISSUE", data.SafeOutputs.MissingTool.CreateIssue)...)
	if data.SafeOutputs.MissingTool.TitlePrefix != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MISSING_TOOL_TITLE_PREFIX: %q\n", data.SafeOutputs.MissingTool.TitlePrefix))
	}
	if len(data.SafeOutputs.MissingTool.Labels) > 0 {
		if labelsJSON, err := json.Marshal(data.SafeOutputs.MissingTool.Labels); err == nil {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_MISSING_TOOL_LABELS: %q\n", string(labelsJSON)))
		}
	}
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.Name, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(c.markdownPath))...)
	envVars = append(envVars, buildEngineMetadataEnvVars(data.EngineConfig, data.Model, mainJobName)...)
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:      "Record missing tool",
		StepID:        "missing_tool",
		StepCondition: conclusionReportStepCondition(data, "", hasAddCommentJob),
		MainJobName:   mainJobName,
		CustomEnvVars: envVars,
		Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/missing_tool.cjs'); await main();",
		ScriptFile:    "missing_tool.cjs",
		CustomToken:   data.SafeOutputs.MissingTool.GitHubToken,
	})
}

// buildConclusionReportIncompleteStep builds the report-incomplete handler step.
func (c *Compiler) buildConclusionReportIncompleteStep(data *WorkflowData, mainJobName string, hasAddCommentJob bool) []string {
	// Add report_incomplete processing step if report-incomplete is configured
	if data.SafeOutputs.ReportIncomplete == nil {
		return nil
	}
	var envVars []string
	envVars = append(envVars, buildTemplatableIntEnvVar("GH_AW_REPORT_INCOMPLETE_MAX", data.SafeOutputs.ReportIncomplete.Max)...)
	envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_REPORT_INCOMPLETE_CREATE_ISSUE", data.SafeOutputs.ReportIncomplete.CreateIssue)...)
	if data.SafeOutputs.ReportIncomplete.TitlePrefix != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPORT_INCOMPLETE_TITLE_PREFIX: %q\n", data.SafeOutputs.ReportIncomplete.TitlePrefix))
	}
	if len(data.SafeOutputs.ReportIncomplete.Labels) > 0 {
		if labelsJSON, err := json.Marshal(data.SafeOutputs.ReportIncomplete.Labels); err == nil {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_REPORT_INCOMPLETE_LABELS: %q\n", string(labelsJSON)))
		}
	}
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.Name, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(c.markdownPath))...)
	envVars = append(envVars, buildEngineMetadataEnvVars(data.EngineConfig, data.Model, mainJobName)...)
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:      "Record incomplete",
		StepID:        "report_incomplete",
		StepCondition: conclusionReportStepCondition(data, "", hasAddCommentJob),
		MainJobName:   mainJobName,
		CustomEnvVars: envVars,
		Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/report_incomplete_handler.cjs'); await main();",
		ScriptFile:    "report_incomplete_handler.cjs",
		CustomToken:   data.SafeOutputs.ReportIncomplete.GitHubToken,
	})
}

func (c *Compiler) buildConclusionRequestContinuationStep(data *WorkflowData, mainJobName string, hasAddCommentJob bool) []string {
	if data.SafeOutputs.RequestContinuation == nil {
		return nil
	}
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:      "Record continuation request",
		StepID:        "request_continuation",
		StepCondition: conclusionReportStepCondition(data, "", hasAddCommentJob),
		MainJobName:   mainJobName,
		CustomEnvVars: buildTemplatableIntEnvVar("GH_AW_REQUEST_CONTINUATION_MAX", data.SafeOutputs.RequestContinuation.Max),
		Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/record_request_continuation.cjs'); await main();",
		ScriptFile:    "record_request_continuation.cjs",
	})
}

// serializeConclusionMessagesJSON serializes safe-output messages once for reuse.
func serializeConclusionMessagesJSON(data *WorkflowData) string {
	// Serialize messages config once for reuse in both handler steps below.
	if data.SafeOutputs == nil || data.SafeOutputs.Messages == nil {
		return ""
	}
	jsonText, err := serializeMessagesConfig(data.SafeOutputs.Messages)
	if err != nil {
		notifyCommentLog.Printf("Warning: failed to serialize messages config: %v", err)
		return ""
	}
	return jsonText
}

// buildAgentFailureCoreVars builds the core environment for the agent failure handler.
func (c *Compiler) buildAgentFailureCoreVars(data *WorkflowData, mainJobName string) ([]string, CodingAgentEngine, error) {
	var envVars []string
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.Name, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(c.markdownPath))...)
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENT_CONCLUSION: ${{ needs.%s.result }}\n", mainJobName))
	envVars = append(envVars, "          GH_AW_ACTIVATION_RESULT: ${{ needs.activation.result }}\n")
	envVars = append(envVars, buildDynamicCheckoutFailureEnv(data, mainJobName)...)
	envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", data.WorkflowID))
	envVars = append(envVars, buildModelRoutingOutputEnvVars(data.EngineConfig, mainJobName)...)

	expiresHours := DefaultActionFailureIssueExpiresHours
	if data.SafeOutputs != nil && data.SafeOutputs.ReportFailureAsIssue != nil && data.SafeOutputs.ReportFailureAsIssue.String() == "false" {
		expiresHours = 0
	} else {
		repoConfig, err := c.loadRepoConfig()
		if err != nil {
			notifyCommentLog.Printf("Warning: failed to load repo config for action failure issue expiration (using default %d hours): %v. Check that %s exists and matches schema requirements", DefaultActionFailureIssueExpiresHours, err, RepoConfigFileName)
		} else {
			expiresHours = repoConfig.ActionFailureIssueExpiresHours()
		}
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS: %q\n", strconv.Itoa(expiresHours)))
	if data.EngineConfig != nil && data.EngineConfig.ID != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_ENGINE_ID: %q\n", data.EngineConfig.ID))
	}
	engine, err := c.getAgenticEngine(data.AI)
	if err != nil {
		return nil, nil, fmt.Errorf("could not resolve agentic engine from workflow AI configuration; ensure a supported engine or model is configured: %w", err)
	}
	if hasSecretValidationStep(engine, data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SECRET_VERIFICATION_RESULT: ${{ needs.%s.outputs.secret_verification_result }}\n", constants.ActivationJobName))
		if EngineHasValidateSecretStep(engine, data) {
			if msg := engine.GetSecretFailureMessage(data); msg != "" {
				envVars = append(envVars, fmt.Sprintf("          GH_AW_ENGINE_SECRET_FAILURE_MESSAGE: %q\n", msg))
			}
		}
	}
	if c.shouldGeneratePRCheckoutStep(data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_CHECKOUT_PR_SUCCESS: ${{ needs.%s.outputs.checkout_pr_success }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_CHECKOUT_PR_INVALIDATED: ${{ needs.%s.outputs.checkout_pr_invalidated }}\n", mainJobName))
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AI_CREDITS_RATE_LIMIT_ERROR: ${{ needs.%s.outputs.ai_credits_rate_limit_error || 'false' }}\n", mainJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_UNKNOWN_MODEL_AI_CREDITS: ${{ needs.%s.outputs.unknown_model_ai_credits || 'false' }}\n", mainJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AIC: ${{ needs.%s.outputs.aic }}\n", mainJobName))
	if IsDetectionJobEnabled(data.SafeOutputs) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_THREAT_DETECTION_AIC: ${{ needs.%s.outputs.aic }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_JOB_RESULT: ${{ needs.%s.result }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_ACCEPTED: ${{ %s }}\n", RenderCondition(buildDetectionAcceptedCondition())))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_CONCLUSION: ${{ needs.%s.outputs.detection_conclusion }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_REASON: ${{ needs.%s.outputs.detection_reason }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_MODELS: ${{ needs.%s.outputs.detection_models || '[]' }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_MODEL_NAMES_UNAVAILABLE: ${{ needs.%s.outputs.detection_model_names_unavailable || 'false' }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_RUN_DETECTION: ${{ needs.%s.outputs.run_detection }}\n", constants.DetectionJobName))
	}
	if c.hasEvalsJob(data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_EVALS_AIC: ${{ needs.%s.outputs.aic }}\n", constants.EvalsJobName))
	}
	if data.EngineConfig != nil && data.EngineConfig.MaxAICredits != 0 {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MAX_AI_CREDITS: %q\n", strconv.FormatInt(data.EngineConfig.MaxAICredits, 10)))
	} else {
		expr := compilerenv.BuildDefaultMaxAICreditsExpression(strconv.FormatInt(constants.DefaultMaxAICredits, 10))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MAX_AI_CREDITS: %s\n", expr))
	}
	return envVars, engine, nil
}

// buildAgentFailureEngineDetectionVars appends engine-specific detection outputs.
func buildAgentFailureEngineDetectionVars(engine CodingAgentEngine, data *WorkflowData, mainJobName string) []string {
	// Pass engine error-detection outputs to the conclusion job when the selected engine
	// provides a host-runner detect-agent-errors step.
	// Contract: engines returning a non-empty GetErrorDetectionScriptId() must run
	// actions/setup/js/detect_agent_errors.cjs, which emits all outputs below.
	// These outputs cover:
	//   - inference_access_error: token lacks inference access
	//   - mcp_policy_error: MCP servers blocked by enterprise/organization policy
	//   - agentic_engine_timeout: engine process killed by signal (step timeout)
	//   - model_not_supported_error: configured model name is invalid or unavailable
	//   - model_endpoint_mismatch_error: the model does not support the selected API endpoint
	//   - http_400_response_error: engine returned a generic HTTP 400 Bad Request response
	//   - capi_quota_exceeded_error: Copilot/CAPI quota exhaustion/rate-limit response
	//   - max_cache_misses_exceeded: AWF API proxy consecutive cache miss guardrail fired
	//   - shell_expansion_guard_rejected: sandbox command-injection guard rejected shell expansion patterns
	var envVars []string
	if engine.GetErrorDetectionScriptId() != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_INFERENCE_ACCESS_ERROR: ${{ needs.%s.outputs.inference_access_error }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MCP_POLICY_ERROR: ${{ needs.%s.outputs.mcp_policy_error }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENTIC_ENGINE_TIMEOUT: ${{ needs.%s.outputs.agentic_engine_timeout }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MODEL_NOT_SUPPORTED_ERROR: ${{ needs.%s.outputs.model_not_supported_error }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR: ${{ needs.%s.outputs.model_endpoint_mismatch_error }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_HTTP_400_RESPONSE_ERROR: ${{ needs.%s.outputs.http_400_response_error }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MAX_CACHE_MISSES_EXCEEDED: ${{ needs.%s.outputs.max_cache_misses_exceeded }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MISSING_MODEL_PRICING_ERROR: ${{ needs.%s.outputs.missing_model_pricing_error }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MISSING_MODEL_PRICING_MODEL_NAME: ${{ needs.%s.outputs.missing_model_pricing_model_name }}\n", mainJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SHELL_EXPANSION_GUARD_REJECTED: ${{ needs.%s.outputs.shell_expansion_guard_rejected }}\n", mainJobName))
	}
	if apiHosts := getEngineAPIHosts(data, engine); len(apiHosts) > 0 {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_ENGINE_API_HOSTS: %q\n", strings.Join(apiHosts, ",")))
	}
	return envVars
}

// buildAgentFailureActivationStatusVars appends status outputs from safe outputs and activation jobs.
func buildAgentFailureActivationStatusVars(data *WorkflowData) []string {
	var envVars []string
	if isSteeringIssueEnabled(data) {
		envVars = append(envVars, "          GH_AW_FAILURE_ISSUE_NUMBER: ${{ needs.activation.outputs.steering_issue_number }}\n")
	}
	if data.SafeOutputs.AssignToAgent != nil {
		envVars = append(envVars, "          GH_AW_ASSIGNMENT_ERRORS: ${{ needs.safe_outputs.outputs.assign_to_agent_assignment_errors }}\n")
		envVars = append(envVars, "          GH_AW_ASSIGNMENT_ERROR_COUNT: ${{ needs.safe_outputs.outputs.assign_to_agent_assignment_error_count }}\n")
	}
	if data.SafeOutputs.CreateDiscussions != nil {
		envVars = append(envVars, "          GH_AW_CREATE_DISCUSSION_ERRORS: ${{ needs.safe_outputs.outputs.create_discussion_errors }}\n")
		envVars = append(envVars, "          GH_AW_CREATE_DISCUSSION_ERROR_COUNT: ${{ needs.safe_outputs.outputs.create_discussion_error_count }}\n")
	}
	if data.SafeOutputs.PushToPullRequestBranch != nil || data.SafeOutputs.CreatePullRequests != nil {
		envVars = append(envVars, "          GH_AW_CODE_PUSH_FAILURE_ERRORS: ${{ needs.safe_outputs.outputs.code_push_failure_errors }}\n")
		envVars = append(envVars, "          GH_AW_CODE_PUSH_FAILURE_COUNT: ${{ needs.safe_outputs.outputs.code_push_failure_count }}\n")
	}
	if data.SafeOutputs.GitHubApp != nil {
		envVars = append(envVars, "          GH_AW_SAFE_OUTPUTS_APP_TOKEN_MINTING_FAILED: ${{ needs.safe_outputs.outputs.app_token_minting_failed }}\n")
		envVars = append(envVars, "          GH_AW_CONCLUSION_APP_TOKEN_MINTING_FAILED: ${{ steps.safe-outputs-app-token.outcome == 'failure' }}\n")
	}
	if data.Slices.ActivationCredentials.GitHubApp != nil {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_ACTIVATION_APP_TOKEN_MINTING_FAILED: ${{ needs.%s.outputs.activation_app_token_minting_failed }}\n", constants.ActivationJobName))
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_LOCKDOWN_CHECK_FAILED: ${{ needs.%s.outputs.lockdown_check_failed }}\n", constants.ActivationJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_OAUTH_TOKEN_CHECK_FAILED: ${{ needs.%s.outputs.oauth_token_check_failed }}\n", constants.ActivationJobName))
	if data.Slices.ActivationChecks.StaleCheckEnabled() {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_STALE_LOCK_FILE_FAILED: ${{ needs.%s.outputs.stale_lock_file_failed }}\n", constants.ActivationJobName))
	}
	// SkillReferences holds structured skill refs (with github-token/github-app); Skills holds raw
	// skill specs from simple frontmatter. Both result in activation-job skill install steps.
	if len(data.SkillReferences) > 0 || len(data.Skills) > 0 {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SKILL_INSTALL_FAILURE_COUNT: ${{ needs.%s.outputs.skill_install_failure_count || '0' }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SKILL_INSTALL_ERRORS: ${{ needs.%s.outputs.skill_install_errors || '' }}\n", constants.ActivationJobName))
	}
	if hasMaxDailyAICGuardrail(data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_EXCEEDED: ${{ needs.%s.outputs.daily_ai_credits_exceeded }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS: ${{ needs.%s.outputs.daily_ai_credits_guardrail_status }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_GUARDRAIL_ERROR: ${{ needs.%s.outputs.daily_ai_credits_guardrail_error }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_TOTAL: ${{ needs.%s.outputs.daily_ai_credits_total }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_ESTIMATED: ${{ needs.%s.outputs.daily_ai_credits_estimated }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_THRESHOLD: ${{ needs.%s.outputs.daily_ai_credits_threshold }}\n", constants.ActivationJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_CONTINUE_ON_ERROR: %q\n", strconv.FormatBool(data.Slices.DailyAICredits.ContinueOnError)))
	}
	return envVars
}

// buildAgentFailureRepoMemoryVars appends repo-memory validation outputs.
func buildAgentFailureRepoMemoryVars(data *WorkflowData) []string {
	// Pass repo-memory failure outputs if repo-memory is configured
	// This allows the agent failure handler to report both job-level failures and validation issues
	if data.Slices.Memory.Repo == nil || len(data.Slices.Memory.Repo.Memories) == 0 {
		return nil
	}
	envVars := []string{"          GH_AW_PUSH_REPO_MEMORY_RESULT: ${{ needs.push_repo_memory.result }}\n"}
	for _, memory := range data.Slices.Memory.Repo.Memories {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPO_MEMORY_VALIDATION_FAILED_%s: ${{ needs.push_repo_memory.outputs.validation_failed_%s }}\n", memory.ID, memory.ID))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPO_MEMORY_VALIDATION_ERROR_%s: ${{ needs.push_repo_memory.outputs.validation_error_%s }}\n", memory.ID, memory.ID))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPO_MEMORY_PATCH_SIZE_EXCEEDED_%s: ${{ needs.push_repo_memory.outputs.patch_size_exceeded_%s }}\n", memory.ID, memory.ID))
	}
	return envVars
}

// buildAgentFailureReportingPolicyVars appends reporting policy configuration.
func buildAgentFailureReportingPolicyVars(data *WorkflowData) []string {
	var envVars []string
	if data.SafeOutputs.GroupReports {
		envVars = append(envVars, "          GH_AW_GROUP_REPORTS: \"true\"\n")
	} else {
		envVars = append(envVars, "          GH_AW_GROUP_REPORTS: \"false\"\n")
	}
	if data.SafeOutputs.ReportFailureAsIssue == nil {
		envVars = append(envVars, "          GH_AW_FAILURE_REPORT_AS_ISSUE: \"true\"\n")
	} else {
		appendReportFailureEnvVar := func(enabled bool) {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_FAILURE_REPORT_AS_ISSUE: %q\n", strconv.FormatBool(enabled)))
		}
		shouldIncludeCategoryFilters := true
		reportSetting := data.SafeOutputs.ReportFailureAsIssue.String()
		switch reportSetting {
		case "true":
			appendReportFailureEnvVar(true)
		case "false":
			appendReportFailureEnvVar(false)
			shouldIncludeCategoryFilters = false
		default:
			envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_FAILURE_REPORT_AS_ISSUE", templatableBoolPtrToStringPtr(data.SafeOutputs.ReportFailureAsIssue))...)
			shouldIncludeCategoryFilters = false
		}
		if shouldIncludeCategoryFilters {
			if len(data.SafeOutputs.ReportFailureAsIssueCategories) > 0 {
				if categoriesJSON, err := json.Marshal(data.SafeOutputs.ReportFailureAsIssueCategories); err == nil {
					envVars = append(envVars, fmt.Sprintf("          GH_AW_FAILURE_CATEGORIES_FILTER: %q\n", string(categoriesJSON)))
				}
			}
			if len(data.SafeOutputs.ReportFailureAsIssueExcludedCategories) > 0 {
				if excludedJSON, err := json.Marshal(data.SafeOutputs.ReportFailureAsIssueExcludedCategories); err == nil {
					envVars = append(envVars, fmt.Sprintf("          GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER: %q\n", string(excludedJSON)))
				}
			}
		}
	}
	if data.SafeOutputs.MissingTool != nil && data.SafeOutputs.MissingTool.ReportAsFailure != nil {
		envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_MISSING_TOOL_REPORT_AS_FAILURE", data.SafeOutputs.MissingTool.ReportAsFailure)...)
	} else {
		envVars = append(envVars, "          GH_AW_MISSING_TOOL_REPORT_AS_FAILURE: \"true\"\n")
	}
	if data.SafeOutputs.MissingData != nil && data.SafeOutputs.MissingData.ReportAsFailure != nil {
		envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_MISSING_DATA_REPORT_AS_FAILURE", data.SafeOutputs.MissingData.ReportAsFailure)...)
	} else {
		envVars = append(envVars, "          GH_AW_MISSING_DATA_REPORT_AS_FAILURE: \"true\"\n")
	}
	return envVars
}

// buildAgentFailureCacheMemoryVars appends optional failure-reporting extras.
func buildAgentFailureCacheMemoryVars(data *WorkflowData, mainJobName string) []string {
	var envVars []string
	if data.SafeOutputs.FailureIssueRepo != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_FAILURE_ISSUE_REPO: %q\n", data.SafeOutputs.FailureIssueRepo))
		// SEC-005: a literal "owner/repo" written in the frontmatter is trusted
		// compile-time configuration. Values built from GitHub Actions expressions are
		// resolved at runtime from caller-controlled data (e.g. reusable-workflow inputs),
		// so flag them for allowlist validation by the failure-reporting scripts.
		if hasExpressionMarker(data.SafeOutputs.FailureIssueRepo) {
			envVars = append(envVars, "          GH_AW_FAILURE_ISSUE_REPO_FROM_EXPRESSION: \"true\"\n")
		}
	}
	if timeoutValue := strings.TrimPrefix(data.TimeoutMinutes, "timeout-minutes: "); timeoutValue != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_TIMEOUT_MINUTES: %q\n", timeoutValue))
	}
	if data.Slices.Memory.Cache == nil || len(data.Slices.Memory.Cache.Caches) == 0 {
		return envVars
	}
	envVars = append(envVars, "          GH_AW_CACHE_MEMORY_ENABLED: \"true\"\n")
	for i := range data.Slices.Memory.Cache.Caches {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_CACHE_MEMORY_RESTORE_%d_MATCHED_KEY: ${{ needs.%s.outputs.cache_memory_restore_%d_matched_key || '' }}\n", i, mainJobName, i))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_CACHE_MEMORY_RESTORE_%d_CACHE_HIT: ${{ needs.%s.outputs.cache_memory_restore_%d_cache_hit || 'false' }}\n", i, mainJobName, i))
	}
	return envVars
}

// buildAgentFailureStep builds the agent failure handler step.
func (c *Compiler) buildAgentFailureStep(data *WorkflowData, mainJobName, messagesJSON, steeringToken string, hasAddCommentJob bool) ([]string, error) {
	// Add agent failure handling step - creates/updates an issue when agent job fails
	// This step always runs and checks if the agent job failed
	// Build environment variables for the agent failure handler
	envVars, engine, err := c.buildAgentFailureCoreVars(data, mainJobName)
	if err != nil {
		return nil, err
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF: %q\n", strconv.FormatBool(c.defaultCheckoutUsesTriggerRef(data))))
	if addCommentHasKnownIssueTarget(data) {
		envVars = append(envVars, "          GH_AW_ISSUE_ONLY: \"true\"\n")
	}
	envVars = append(envVars, buildAgentFailureEngineDetectionVars(engine, data, mainJobName)...)
	envVars = append(envVars, buildAgentFailureActivationStatusVars(data)...)
	if messagesJSON != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_MESSAGES: %q\n", messagesJSON))
	}
	envVars = append(envVars, buildAgentFailureRepoMemoryVars(data)...)
	envVars = append(envVars, buildAgentFailureReportingPolicyVars(data)...)
	envVars = append(envVars, buildAgentFailureCacheMemoryVars(data, mainJobName)...)
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:              constants.AgentFailureStepName,
		StepID:                "handle_agent_failure",
		MainJobName:           mainJobName,
		CustomEnvVars:         envVars,
		Script:                "const { main } = require('${{ runner.temp }}/gh-aw/actions/handle_agent_failure.cjs'); await main();",
		ScriptFile:            "handle_agent_failure.cjs",
		CustomToken:           steeringToken,
		FallbackToGitHubToken: true,
		StepCondition:         conclusionReportStepCondition(data, "always()", hasAddCommentJob),
	}), nil
}

func (c *Compiler) defaultCheckoutUsesTriggerRef(data *WorkflowData) bool {
	if c.trialMode || !c.shouldAddCheckoutStep(data) {
		return false
	}
	checkoutMgr := NewCheckoutManager(data.Slices.Checkout.Entries)
	override := checkoutMgr.GetDefaultCheckoutOverride()
	return override == nil || (!override.key.wiki && override.key.repository == "" && override.ref == "")
}

// buildConclusionScriptEnvVars builds environment variables for the completion status script.
func (c *Compiler) buildConclusionScriptEnvVars(data *WorkflowData, mainJobName string, safeOutputJobNames []string, messagesJSON string) []string {
	// Build environment variables for the conclusion script
	var envVars []string
	envVars = append(envVars, fmt.Sprintf("          GH_AW_COMMENT_ID: ${{ needs.%s.outputs.comment_id }}\n", constants.ActivationJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_COMMENT_REPO: ${{ needs.%s.outputs.comment_repo }}\n", constants.ActivationJobName))
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", data.Name))
	if data.TrackerID != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_TRACKER_ID: %q\n", data.TrackerID))
	}
	// report_incomplete can fail the handler even when the agent job succeeded.
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENT_CONCLUSION: ${{ (needs.%[1]s.result == 'success' && steps.handle_agent_failure.outcome == 'failure') && 'failure' || needs.%[1]s.result }}\n", mainJobName))
	envVars = append(envVars, buildEngineMetadataEnvVars(data.EngineConfig, data.Model, mainJobName)...)
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AIC: ${{ needs.%s.outputs.aic }}\n", mainJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AMBIENT_CONTEXT: ${{ needs.%s.outputs.ambient_context }}\n", mainJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", data.WorkflowID))
	if c.hasEvalsJob(data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_EVALS_AIC: ${{ needs.%s.outputs.aic }}\n", constants.EvalsJobName))
	}
	if data.SafeOutputs.NoOp != nil {
		envVars = append(envVars, "          GH_AW_NOOP_COMMENT_BODY: ${{ steps.noop.outputs.noop_comment_body }}\n")
	} else {
		envVars = append(envVars, "          GH_AW_NOOP_COMMENT_BODY: \"\"\n")
	}
	envVars = append(envVars, c.buildConclusionSafeOutputPolicyEnvVars(data)...)
	if slices.Contains(safeOutputJobNames, string(constants.SafeOutputsJobName)) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUTS_RESULT: ${{ needs.%s.result }}\n", constants.SafeOutputsJobName))
		notifyCommentLog.Print("Added safe_outputs job result environment variable to conclusion job")
		if exportsActivationCommentLinks(data) {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_ACTIVATION_COMMENT_LINKS: ${{ needs.%s.outputs.activation_comment_links }}\n", constants.SafeOutputsJobName))
		}
	}
	if IsDetectionJobEnabled(data.SafeOutputs) {
		// Acceptance can also be true for skipped scans; publication still requires an explicit clean conclusion.
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_ACCEPTED: ${{ %s }}\n", RenderCondition(buildDetectionAcceptedCondition())))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_CONCLUSION: ${{ needs.%s.outputs.detection_conclusion }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_REASON: ${{ needs.%s.outputs.detection_reason }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_THREAT_KINDS: ${{ needs.%s.outputs.detection_threat_kinds }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_MODELS: ${{ needs.%s.outputs.detection_models || '[]' }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DETECTION_MODEL_NAMES_UNAVAILABLE: ${{ needs.%s.outputs.detection_model_names_unavailable || 'false' }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_RUN_DETECTION: ${{ needs.%s.outputs.run_detection }}\n", constants.DetectionJobName))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_THREAT_DETECTION_AIC: ${{ needs.%s.outputs.aic }}\n", constants.DetectionJobName))
		notifyCommentLog.Print("Added detection conclusion and reason environment variables to conclusion job")
	} else {
		envVars = append(envVars, "          GH_AW_DETECTION_ACCEPTED: \"false\"\n", "          GH_AW_DETECTION_CONCLUSION: \"\"\n")
	}
	if data.SafeOutputs.AssignToAgent != nil {
		envVars = append(envVars, "          GH_AW_ASSIGNMENT_ERROR_COUNT: ${{ needs.safe_outputs.outputs.assign_to_agent_assignment_error_count }}\n")
	}
	if messagesJSON != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_MESSAGES: %q\n", messagesJSON))
	}
	if len(safeOutputJobNames) > 0 {
		if safeOutputJobsJSON, jobURLEnvVars := buildSafeOutputJobsEnvVars(safeOutputJobNames); safeOutputJobsJSON != "" {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_JOBS: %q\n", safeOutputJobsJSON))
			envVars = append(envVars, jobURLEnvVars...)
			notifyCommentLog.Printf("Added safe output jobs info for %d job(s)", len(safeOutputJobNames))
		}
	}
	return envVars
}

func (c *Compiler) buildConclusionSafeOutputPolicyEnvVars(data *WorkflowData) []string {
	staged := resolveSafeOutputsStagedValue(c.trialMode, data.SafeOutputs.Staged)
	if staged == nil {
		staged = new("false")
	}
	envVars := buildTemplatableBoolEnvVar("GH_AW_SAFE_OUTPUTS_STAGED", staged)
	addStagedDiagnostic := func(name string, staged *TemplatableBool) {
		envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_COMPLETION_STAGED_"+name, templatableBoolEnvVarValue(staged))...)
	}
	if cfg := data.SafeOutputs.NoOp; cfg != nil {
		addStagedDiagnostic("NOOP", cfg.Staged)
	}
	if cfg := data.SafeOutputs.ReportIncomplete; cfg != nil {
		addStagedDiagnostic("REPORT_INCOMPLETE", cfg.Staged)
	}
	if cfg := data.SafeOutputs.MissingData; cfg != nil {
		addStagedDiagnostic("REPORT_MISSING_DATA", cfg.Staged)
	}
	if cfg := data.SafeOutputs.MissingTool; cfg != nil {
		addStagedDiagnostic("REPORT_MISSING_TOOL", cfg.Staged)
	}
	// Conclusion does not execute invocations or receive their trusted authorization decisions.
	var protectedReports []string
	for _, name := range []string{"noop", "report_incomplete", "report_missing_data", "report_missing_tool", "request_continuation"} {
		if data.SafeOutputs.AuthorizationRequirements[name] != nil {
			protectedReports = append(protectedReports, name)
		}
	}
	return append(envVars, fmt.Sprintf("          GH_AW_AUTHORIZATION_PROTECTED_REPORTS: %q\n", strings.Join(protectedReports, ",")))
}

// buildConclusionJobCondition builds the condition guarding the conclusion job.
func (c *Compiler) buildConclusionJobCondition(data *WorkflowData, mainJobName string, safeOutputJobNames []string) ConditionNode {
	if workQueueRequiresAssignment(data) || workQueueIssuesConfig(data) != nil && isWorkQueueParticipant(data) {
		return BuildFunctionCall("always")
	}
	// 1. always() - run even if agent fails
	// 2. agent was activated (not skipped), activation failed, or a custom prerequisite failed
	// 3. IF comment_id exists: add_comment job either doesn't exist OR hasn't created a comment yet
	alwaysFunc := BuildFunctionCall("always")
	agentNotSkipped := BuildNotEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.result", mainJobName)), BuildStringLiteral("skipped"))
	activationFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.ActivationJobName)), BuildStringLiteral("failure"))
	lockdownCheckFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.lockdown_check_failed", constants.ActivationJobName)), BuildStringLiteral("true"))
	oauthTokenCheckFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.oauth_token_check_failed", constants.ActivationJobName)), BuildStringLiteral("true"))
	var oauthOrStaleCheckFailed ConditionNode = oauthTokenCheckFailed
	if data.Slices.ActivationChecks.StaleCheckEnabled() {
		staleLockFileFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.stale_lock_file_failed", constants.ActivationJobName)), BuildStringLiteral("true"))
		oauthOrStaleCheckFailed = BuildOr(oauthTokenCheckFailed, staleLockFileFailed)
	}
	activationGuardrailsFailed := BuildOr(activationFailed, BuildOr(lockdownCheckFailed, oauthOrStaleCheckFailed))
	// Only reference the secret_verification_result output when the activation job
	// actually declares it. The output is emitted only when the engine or safe outputs
	// require a secret validation step (see addActivationSecretValidationStep); referencing it
	// unconditionally produces a dangling needs.*.outputs.* expression that fails
	// actionlint in generated lock files.
	if engine, err := c.getAgenticEngine(data.AI); err == nil && hasSecretValidationStep(engine, data) {
		secretVerificationFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.secret_verification_result", constants.ActivationJobName)), BuildStringLiteral("failed"))
		activationGuardrailsFailed = BuildOr(activationGuardrailsFailed, secretVerificationFailed)
	}
	if hasMaxDailyAICGuardrail(data) {
		dailyAICExceeded := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.daily_ai_credits_exceeded", constants.ActivationJobName)), BuildStringLiteral("true"))
		dailyAICStatus := BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.daily_ai_credits_guardrail_status", constants.ActivationJobName))
		dailyAICFailed := BuildOr(
			BuildEquals(dailyAICStatus, BuildStringLiteral("structural_error")),
			BuildEquals(dailyAICStatus, BuildStringLiteral("transient_error")),
		)
		activationGuardrailsFailed = BuildOr(activationGuardrailsFailed, BuildOr(dailyAICExceeded, dailyAICFailed))
	}
	if len(data.SkillReferences) > 0 || len(data.Skills) > 0 {
		skillInstallFailureCount := BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.skill_install_failure_count", constants.ActivationJobName))
		skillInstallFailed := BuildAnd(
			BuildNotEquals(skillInstallFailureCount, BuildStringLiteral("")),
			BuildNotEquals(skillInstallFailureCount, BuildStringLiteral("0")),
		)
		activationGuardrailsFailed = BuildOr(activationGuardrailsFailed, skillInstallFailed)
	}
	if isSteeringIssueEnabled(data) {
		steeringIssueExists := BuildNotEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.steering_issue_number", constants.ActivationJobName)), BuildStringLiteral(""))
		activationGuardrailsFailed = BuildOr(activationGuardrailsFailed, steeringIssueExists)
	}
	runnable := BuildOr(agentNotSkipped, activationGuardrailsFailed)
	if prerequisitesFailed := c.buildConclusionCustomPrerequisitesFailedCondition(data, mainJobName); prerequisitesFailed != nil {
		runnable = BuildOr(runnable, prerequisitesFailed)
	}
	condition := BuildAnd(alwaysFunc, runnable)
	if commentCondition := buildConclusionJobCommentCondition(data, safeOutputJobNames); commentCondition != nil {
		condition = BuildAnd(condition, commentCondition)
	}
	return withReactionCleanupCondition(data, condition)
}

func buildConclusionJobCommentCondition(data *WorkflowData, safeOutputJobNames []string) ConditionNode {
	if !slices.Contains(safeOutputJobNames, "add_comment") {
		return nil
	}
	commentCondition := buildConclusionCommentCondition(data)
	if isSteeringIssueEnabled(data) {
		steeringIssueExists := BuildNotEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.steering_issue_number", constants.ActivationJobName)), BuildStringLiteral(""))
		commentCondition = BuildOr(commentCondition, steeringIssueExists)
	}
	return commentCondition
}

func buildConclusionCommentCondition(data *WorkflowData) ConditionNode {
	noComment := ConditionNode(&NotNode{Child: BuildPropertyAccess("needs.add_comment.outputs.comment_id")})
	if IsDetectionJobEnabled(data.SafeOutputs) {
		noComment = BuildOr(noComment, buildDetectionNoVerdictCondition())
	}
	return noComment
}

func conclusionReportStepCondition(data *WorkflowData, condition string, hasAddCommentJob bool) string {
	if !isSteeringIssueEnabled(data) {
		return condition
	}
	return conclusionCommentStepCondition(condition, hasAddCommentJob)
}

func conclusionCommentStepCondition(condition string, hasAddCommentJob bool) string {
	if !hasAddCommentJob {
		return condition
	}
	commentGate := "!(needs.add_comment.outputs.comment_id)"
	if condition == "" {
		return "success() && " + commentGate
	}
	return condition + " && " + commentGate
}

func (c *Compiler) buildConclusionCustomPrerequisitesFailedCondition(data *WorkflowData, mainJobName string) ConditionNode {
	if !conclusionReportFailedJobsEnabled(data) || isWorkQueueParticipant(data) {
		return nil
	}
	// Conclusion is built before custom jobs and built-in needs augmentations.
	// Combine authored edges with the already-built agent/activation dependencies.
	graph := aw.AuthoredJobDependencies(data.Jobs)
	for id, job := range c.jobManager.GetAllJobs() {
		graph[id] = mergeJobNeeds(graph[id], job.Needs)
	}
	var names []string
	for id := range data.Jobs {
		if !isBuiltinJobName(normalizeBuiltinJobAlias(id)) && graph.DependsOn(mainJobName, id) && !graph.DependsOn(id, mainJobName) {
			names = append(names, id)
		}
	}
	slices.Sort(names)
	var failed ConditionNode
	for _, id := range names {
		jobFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.result", id)), BuildStringLiteral("failure"))
		if failed == nil {
			failed = jobFailed
		} else {
			failed = BuildOr(failed, jobFailed)
		}
	}
	if failed == nil {
		return nil
	}
	gate := BuildAnd(
		&NotNode{Child: BuildFunctionCall("cancelled")},
		BuildEquals(BuildPropertyAccess("needs.activation.result"), BuildStringLiteral("success")),
	)
	if hasMaxDailyAICGuardrail(data) && !data.Slices.DailyAICredits.ContinueOnError {
		gate = BuildAnd(gate, BuildNotEquals(BuildPropertyAccess("needs.activation.outputs.daily_ai_credits_guardrail_status"), BuildStringLiteral("quota_blocked")))
	}
	return BuildAnd(gate, failed)
}

// buildConclusionJobNeeds builds dependencies for the conclusion job.
func buildConclusionJobNeeds(data *WorkflowData, mainJobName string, safeOutputJobNames []string) []string {
	// Build dependencies - this job depends on all safe output jobs to ensure it runs last
	needs := append([]string{mainJobName, string(constants.ActivationJobName)}, safeOutputJobNames...)
	if IsDetectionJobEnabled(data.SafeOutputs) {
		needs = append(needs, string(constants.DetectionJobName))
		notifyCommentLog.Print("Added detection job dependency to conclusion job")
	}
	if data.Slices.LSP.StructuralDiffs {
		needs = append(needs, structuralDiffsJobName)
	}
	return needs
}

// buildConclusionMemorySaveEnv projects trusted persistence metadata, never memory contents or errors.
func buildConclusionMemorySaveEnv(data *WorkflowData) map[string]string {
	if data.Slices.Memory.Repo == nil || len(data.Slices.Memory.Repo.Memories) == 0 {
		return nil
	}
	results := make(map[string]map[string]string, len(data.Slices.Memory.Repo.Memories))
	var jsonExpressions []string
	for _, memory := range data.Slices.Memory.Repo.Memories {
		results[memory.ID] = map[string]string{
			"jobResult": "${{ needs.push_repo_memory.result }}",
			"outcome":   fmt.Sprintf("${{ needs.push_repo_memory.outputs.save_outcome_%s }}", memory.ID),
			"status":    fmt.Sprintf("${{ needs.push_repo_memory.outputs.save_status_%s }}", memory.ID),
		}
		for _, field := range []string{"branch", "commit"} {
			expression := fmt.Sprintf("${{ toJSON(needs.push_repo_memory.outputs.save_%s_%s) }}", field, memory.ID)
			results[memory.ID][field] = expression
			jsonExpressions = append(jsonExpressions, expression)
		}
	}
	value, err := json.Marshal(results)
	if err != nil {
		panic(fmt.Sprintf("BUG: failed to marshal memory save results: %v", err))
	}
	// Free-text metadata must be JSON-encoded by Actions, not interpolated into JSON strings.
	metadata := string(value)
	for _, expression := range jsonExpressions {
		metadata = strings.ReplaceAll(metadata, strconv.Quote(expression), expression)
	}
	return map[string]string{"GH_AW_MEMORY_SAVE_RESULTS": fmt.Sprintf("%q", metadata)}
}

// buildConclusionJobOutputs builds outputs for the conclusion job.
func buildConclusionJobOutputs(data *WorkflowData) map[string]string {
	// Add noop/missing_tool/report_incomplete outputs only for non-participants,
	// since work-queue participants skip those reporting steps.
	outputs := map[string]string{}
	if isWorkQueueParticipant(data) {
		return outputs
	}
	if data.SafeOutputs.NoOp != nil {
		outputs["noop_message"] = "${{ steps.noop.outputs.noop_message }}"
		outputs["noop_comment_body"] = "${{ steps.noop.outputs.noop_comment_body }}"
	}
	if data.SafeOutputs.MissingTool != nil {
		outputs["tools_reported"] = "${{ steps.missing_tool.outputs.tools_reported }}"
		outputs["total_count"] = "${{ steps.missing_tool.outputs.total_count }}"
	}
	if data.SafeOutputs.ReportIncomplete != nil {
		outputs["incomplete_count"] = "${{ steps.report_incomplete.outputs.incomplete_count }}"
	}
	return outputs
}

// buildConclusionJobConcurrency builds workflow-specific concurrency config.
func (c *Compiler) buildConclusionJobConcurrency(data *WorkflowData) string {
	// Build concurrency config for the conclusion job using the workflow ID.
	// This prevents concurrent agents on the same workflow from interfering with each other.
	if data.WorkflowID == "" {
		return ""
	}
	group := "gh-aw-conclusion-" + data.WorkflowID
	// Failure incidents are shared across runs, regardless of the job discriminator.
	// Expressions may enable reporting at runtime; only known-disabled paths can opt out.
	serializeFailureReports := data.SafeOutputs != nil && !isWorkQueueParticipant(data) &&
		!conclusionIssueReportingDisabled(data) && conclusionReportFailureAsIssueEnabled(data)
	if data.ConcurrencyJobDiscriminator != "" && (!serializeFailureReports || !isGroupConcurrencyQueueEnabled(data)) {
		notifyCommentLog.Printf("Appending job discriminator to conclusion job concurrency group: %s", data.ConcurrencyJobDiscriminator)
		group = fmt.Sprintf("%s-%s", group, data.ConcurrencyJobDiscriminator)
	}
	concurrencyValue := fmt.Sprintf("concurrency:\n  group: %q\n  cancel-in-progress: false", group)
	if isGroupConcurrencyQueueEnabled(data) {
		concurrencyValue += "\n  queue: max"
	}
	notifyCommentLog.Printf("Configuring conclusion job concurrency group: %s", group)
	return c.indentYAMLLines(concurrencyValue, "    ")
}

// buildConclusionReportFailedJobsStep builds the step that queries the workflow run's jobs,
// identifies failed non-builtin jobs, and creates a failure issue for them.
// Returns nil when report-failed-jobs is explicitly set to false.
func (c *Compiler) buildConclusionReportFailedJobsStep(data *WorkflowData, mainJobName string, hasAddCommentJob bool) ([]string, error) {
	// Skip when explicitly disabled via frontmatter
	if data.SafeOutputs != nil && data.SafeOutputs.ReportFailedJobs != nil && strings.EqualFold(strings.TrimSpace(data.SafeOutputs.ReportFailedJobs.String()), "false") {
		notifyCommentLog.Print("Skipping report-failed-jobs step: disabled in frontmatter")
		return nil, nil
	}
	var envVars []string
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.Name, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(c.markdownPath))...)
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	if data.SafeOutputs != nil && data.SafeOutputs.ReportFailedJobs != nil {
		envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_REPORT_FAILED_JOBS", templatableBoolPtrToStringPtr(data.SafeOutputs.ReportFailedJobs))...)
	} else {
		envVars = append(envVars, "          GH_AW_REPORT_FAILED_JOBS: \"true\"\n")
	}
	if adaptiveRoutingActive(data) {
		reportEvalsFailure := `"false"`
		if data.Slices.Evals.HasEvals() {
			reportEvalsFailure = "${{ " + RenderCondition(evalsAgentSucceeded()) + " }}"
		}
		envVars = append(envVars, "          GH_AW_REPORT_EVALS_FAILURE: "+reportEvalsFailure+"\n")
	}
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:              "Report failed jobs",
		StepID:                "report_failed_jobs",
		MainJobName:           mainJobName,
		CustomEnvVars:         envVars,
		ScriptFile:            "report_failed_jobs.cjs",
		FallbackToGitHubToken: true,
		StepCondition:         conclusionReportStepCondition(data, "always()", hasAddCommentJob),
	}), nil
}

func buildFailedJobsDisplayNames(jobs map[string]*Job) map[string]string {
	names := make(map[string]string, len(jobs))
	for id, job := range jobs {
		name := job.DisplayName
		if name == "" {
			name = id
		}
		if !containsExpression(name) {
			names[id] = name
		}
	}
	return names
}

// finalizeConclusionJobInventory shares one inventory after all jobs and author
// overrides are known, using the same names that the compiler emits.
func (c *Compiler) finalizeConclusionJobInventory() error {
	conclusion, exists := c.jobManager.GetJob(string(constants.ConclusionJobName))
	if !exists {
		return nil
	}
	jobs := c.jobManager.GetAllJobs()
	names := buildFailedJobsDisplayNames(jobs)
	eligible := make(map[string]bool, len(jobs))
	for id, job := range jobs {
		_, static := names[id]
		eligible[id] = static && job.Strategy == "" && job.Uses == ""
	}
	for key, inventory := range map[string]any{
		"GH_AW_JOB_DISPLAY_NAMES":   names,
		"GH_AW_JOB_TIMING_ELIGIBLE": eligible,
	} {
		value, err := json.Marshal(inventory)
		if err != nil {
			return fmt.Errorf("failed to serialize conclusion job inventory %s: %w", key, err)
		}
		if conclusion.Env == nil {
			conclusion.Env = make(map[string]string)
		}
		conclusion.Env[key] = fmt.Sprintf("%q", value)
	}
	return nil
}
