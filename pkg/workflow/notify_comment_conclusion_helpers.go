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
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

const (
	conclusionWorkQueueActivationArtifactDir = "${{ runner.temp }}/gh-aw-activation"
	// A skipped activation job uploads no artifacts; reading them would only log errors.
	// When activation ran, a missing artifact is a real failure and stays reported.
	conclusionActivationRanCondition = "always() && needs.activation.result != 'skipped'"
)

func buildDetectionNoVerdictCondition() conditions.ConditionNode {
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
func (c *compilation) buildConclusionSetupSteps(engines engineBinding, data *WorkflowData) preparedJobSteps {
	var setup setupResult
	var steps []string
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.settings.GetActionMode().IsScript() {
		checkout := c.generateCheckoutActionsFolder(data)

		// Notify comment job doesn't need project support
		// Conclusion/notify job depends on activation, reuse its trace ID
		notifyTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		notifyParentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		setup = c.generateBoundSetupStep(engines, checkout, "conclusion", data, setupActionRef, SetupActionDestination, false, notifyTraceID, notifyParentSpanID, "")
		steps = append(steps, setup.steps...)
	}

	if usesTokenBrokerSafeOutputs(data) {
		steps = append(steps, c.buildGitHubBrokerTokenStep(data, "safe-outputs-app-token")...)
	}
	if data.SafeOutputs.GitHubApp != nil {
		// Reaction cleanup uses the activation credential, not the safe-output App.
		permissions := conclusionSafeOutputAppPermissions(data)
		var appTokenFallbackRepo string
		if hasWorkflowCallTrigger(data.Triggers.YAML) {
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
	if isModelRoutingEnabled(data) || data.Engine != nil && data.Engine.ID == string(constants.CopilotEngine) {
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
	if data.EffectiveTools().LSP.StructuralDiffs {
		steps = append(steps, c.buildConclusionStructuralDiffDownloadSteps(data)...)
	}
	return preparedJobSteps{steps: append(steps, c.buildAzureBrokerEvidenceDownloadSteps(data)...), setup: setup.requirements}
}

func (c *compilation) buildConclusionStructuralDiffDownloadSteps(data *WorkflowData) []string {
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

func (c *compilation) buildAzureBrokerEvidenceDownloadSteps(data *WorkflowData) []string {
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
		if len(c.routesForJob(data, phase).brokers) == 0 {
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
	appData.Triggers.ActivationFeedback.Reaction.RemoveOnComplete = false
	return computeConclusionJobPermissions(&appData)
}

func (c *compilation) buildConclusionWorkQueueSummaryStep(data *WorkflowData) []string {
	if !isWorkQueueEnabled(data) {
		return nil
	}
	steps := buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForDownstreamJob(data) + constants.ActivationArtifactName.String(),
		DownloadPath: conclusionWorkQueueActivationArtifactDir,
		StepName:     "Download activation artifact for work queue summary",
		IfCondition:  conclusionActivationRanCondition,
	}, c.getActionPin)
	return append(steps, workQueueStep{
		Name:            "Summarize work queue activity",
		If:              conclusionActivationRanCondition,
		ContinueOnError: true,
		Uses:            c.getCachedActionPin("actions/github-script"),
		Token:           workQueueDefaultToken,
		Step:            "summary",
		Options:         "{ snapshot: '" + conclusionWorkQueueActivationArtifactDir + "/work-queue.snapshot.json' }",
	}.lines()...)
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
func (c *compilation) buildAgentFailureCoreVars(in outputJobInputs, data *WorkflowData, mainJobName string) ([]string, CodingAgentEngine, error) {
	var envVars []string
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.DisplayName, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(in.markdownPath))...)
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENT_CONCLUSION: ${{ needs.%s.result }}\n", mainJobName))
	envVars = append(envVars, "          GH_AW_ACTIVATION_RESULT: ${{ needs.activation.result }}\n")
	envVars = append(envVars, buildDynamicCheckoutFailureEnv(data, mainJobName)...)
	envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", data.WorkflowID))
	envVars = append(envVars, buildModelRoutingOutputEnvVars(data.Engine, mainJobName)...)

	expiresHours := DefaultActionFailureIssueExpiresHours
	if data.SafeOutputs != nil && data.SafeOutputs.ReportFailureAsIssue != nil && data.SafeOutputs.ReportFailureAsIssue.String() == "false" {
		expiresHours = 0
	} else {
		repoConfig, err := c.settings.loadRepoConfig()
		if err != nil {
			notifyCommentLog.Printf("Warning: failed to load repo config for action failure issue expiration (using default %d hours): %v. Check that %s exists and matches schema requirements", DefaultActionFailureIssueExpiresHours, err, RepoConfigFileName)
		} else {
			expiresHours = repoConfig.ActionFailureIssueExpiresHours()
		}
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS: %q\n", strconv.Itoa(expiresHours)))
	if data.Engine != nil && data.Engine.ID != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_ENGINE_ID: %q\n", data.Engine.ID))
	}
	engine, err := in.engines.getAgenticEngine(ResolveEngineID(data))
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
	if ShouldGeneratePRCheckoutStep(data) {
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
	if numeric := data.Budgets.MaxAICredits.Numeric; numeric != 0 {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_MAX_AI_CREDITS: %q\n", strconv.FormatInt(numeric, 10)))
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
	if data.Triggers.ActivationCredentials.GitHubApp != nil {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_ACTIVATION_APP_TOKEN_MINTING_FAILED: ${{ needs.%s.outputs.activation_app_token_minting_failed }}\n", constants.ActivationJobName))
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_LOCKDOWN_CHECK_FAILED: ${{ needs.%s.outputs.lockdown_check_failed }}\n", constants.ActivationJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_OAUTH_TOKEN_CHECK_FAILED: ${{ needs.%s.outputs.oauth_token_check_failed }}\n", constants.ActivationJobName))
	if data.Triggers.ActivationChecks.StaleCheckEnabled() {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_STALE_LOCK_FILE_FAILED: ${{ needs.%s.outputs.stale_lock_file_failed }}\n", constants.ActivationJobName))
	}
	if data.Skills.Enabled() {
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
		envVars = append(envVars, fmt.Sprintf("          GH_AW_DAILY_AI_CREDITS_CONTINUE_ON_ERROR: %q\n", strconv.FormatBool(data.DailyAICredits.ContinueOnError)))
	}
	return envVars
}

// buildAgentFailureReportingPolicyVars appends reporting policy configuration.
func buildAgentFailureReportingPolicyVars(data *WorkflowData) []string {
	var envVars []string
	if omit := data.SafeOutputs.FailureIssueOmitIncompleteReason; omit != nil && *omit {
		envVars = append(envVars, "          GH_AW_FAILURE_ISSUE_OMIT_INCOMPLETE_REASON: \"true\"\n")
	}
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
			envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_FAILURE_REPORT_AS_ISSUE", safeoutputs.TemplatableBoolPtrToStringPtr(data.SafeOutputs.ReportFailureAsIssue))...)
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

// buildAgentFailureTargetVars appends the reporting repository and timeout.
func buildAgentFailureTargetVars(data *WorkflowData) []string {
	var envVars []string
	if data.SafeOutputs.FailureIssueRepo != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_FAILURE_ISSUE_REPO: %q\n", data.SafeOutputs.FailureIssueRepo))
		// SEC-005: a literal "owner/repo" written in the frontmatter is trusted
		// compile-time configuration. Values built from GitHub Actions expressions are
		// resolved at runtime from caller-controlled data (e.g. reusable-workflow inputs),
		// so flag them for allowlist validation by the failure-reporting scripts.
		if conditions.HasExpressionMarker(data.SafeOutputs.FailureIssueRepo) {
			envVars = append(envVars, "          GH_AW_FAILURE_ISSUE_REPO_FROM_EXPRESSION: \"true\"\n")
		}
	}
	if timeoutValue := strings.TrimPrefix(data.TimeoutMinutes, "timeout-minutes: "); timeoutValue != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_TIMEOUT_MINUTES: %q\n", timeoutValue))
	}
	return envVars
}

type conclusionFailureInputs struct {
	messagesJSON, steeringToken string
	hasAddCommentJob            bool
	memory                      conclusionMemory
}

func (c *compilation) buildAgentFailureStep(in outputJobInputs, data *WorkflowData, mainJobName string, inputs conclusionFailureInputs) ([]string, error) {
	envVars, engine, err := c.buildAgentFailureCoreVars(in, data, mainJobName)
	if err != nil {
		return nil, err
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF: %q\n", strconv.FormatBool(c.defaultCheckoutUsesTriggerRef(data))))
	if addCommentHasKnownIssueTarget(data) {
		envVars = append(envVars, "          GH_AW_ISSUE_ONLY: \"true\"\n")
	}
	envVars = append(envVars, buildAgentFailureEngineDetectionVars(engine, data, mainJobName)...)
	envVars = append(envVars, buildAgentFailureActivationStatusVars(data)...)
	if inputs.messagesJSON != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_MESSAGES: %q\n", inputs.messagesJSON))
	}
	envVars = append(envVars, inputs.memory.repoFailureEnv...)
	envVars = append(envVars, buildAgentFailureReportingPolicyVars(data)...)
	envVars = append(envVars, buildAgentFailureTargetVars(data)...)
	envVars = append(envVars, inputs.memory.cacheFailureEnv...)
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:              constants.AgentFailureStepName,
		StepID:                "handle_agent_failure",
		MainJobName:           mainJobName,
		CustomEnvVars:         envVars,
		Script:                "const { main } = require('${{ runner.temp }}/gh-aw/actions/handle_agent_failure.cjs'); await main();",
		ScriptFile:            "handle_agent_failure.cjs",
		CustomToken:           inputs.steeringToken,
		FallbackToGitHubToken: true,
		StepCondition:         conclusionReportStepCondition(data, "always()", inputs.hasAddCommentJob),
	}), nil
}

func (c *compilation) defaultCheckoutUsesTriggerRef(data *WorkflowData) bool {
	if c.settings.trialMode || !c.shouldAddCheckoutStep(data) {
		return false
	}
	override := data.Checkout.Merge().Default()
	return override == nil || (!override.Wiki && override.Repository == "" && override.Ref == "")
}

// buildConclusionScriptEnvVars builds environment variables for the completion status script.
func (c *compilation) buildConclusionScriptEnvVars(data *WorkflowData, mainJobName string, inputs conclusionCommentInputs) []string {
	// Build environment variables for the conclusion script
	var envVars []string
	envVars = append(envVars, fmt.Sprintf("          GH_AW_COMMENT_ID: ${{ needs.%s.outputs.comment_id }}\n", constants.ActivationJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_COMMENT_REPO: ${{ needs.%s.outputs.comment_repo }}\n", constants.ActivationJobName))
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", data.DisplayName))
	if data.TrackerID != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_TRACKER_ID: %q\n", data.TrackerID))
	}
	// report_incomplete can fail the handler even when the agent job succeeded.
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENT_CONCLUSION: ${{ (needs.%[1]s.result == 'success' && steps.handle_agent_failure.outcome == 'failure') && 'failure' || needs.%[1]s.result }}\n", mainJobName))
	envVars = append(envVars, buildEngineMetadataEnvVars(data.Engine, data.Model, mainJobName)...)
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AIC: ${{ needs.%s.outputs.aic }}\n", mainJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AMBIENT_CONTEXT: ${{ needs.%s.outputs.ambient_context }}\n", mainJobName))
	envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", data.WorkflowID))
	if c.hasEvalsJob(data) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_EVALS_AIC: ${{ needs.%s.outputs.aic }}\n", constants.EvalsJobName))
	}
	envVars = append(envVars, inputs.noopEnv...)
	envVars = append(envVars, c.buildConclusionSafeOutputPolicyEnvVars(data)...)
	if slices.Contains(inputs.safeOutputJobNames, string(constants.SafeOutputsJobName)) {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUTS_RESULT: ${{ needs.%s.result }}\n", constants.SafeOutputsJobName))
		notifyCommentLog.Print("Added safe_outputs job result environment variable to conclusion job")
		if exportsActivationCommentLinks(data) {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_ACTIVATION_COMMENT_LINKS: ${{ needs.%s.outputs.activation_comment_links }}\n", constants.SafeOutputsJobName))
		}
	}
	envVars = append(envVars, inputs.detectionEnv...)
	if data.SafeOutputs.AssignToAgent != nil {
		envVars = append(envVars, "          GH_AW_ASSIGNMENT_ERROR_COUNT: ${{ needs.safe_outputs.outputs.assign_to_agent_assignment_error_count }}\n")
	}
	if inputs.messagesJSON != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_MESSAGES: %q\n", inputs.messagesJSON))
	}
	if len(inputs.safeOutputJobNames) > 0 {
		if safeOutputJobsJSON, jobURLEnvVars := buildSafeOutputJobsEnvVars(inputs.safeOutputJobNames); safeOutputJobsJSON != "" {
			envVars = append(envVars, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_JOBS: %q\n", safeOutputJobsJSON))
			envVars = append(envVars, jobURLEnvVars...)
			notifyCommentLog.Printf("Added safe output jobs info for %d job(s)", len(inputs.safeOutputJobNames))
		}
	}
	return envVars
}

func (c *compilation) buildConclusionSafeOutputPolicyEnvVars(data *WorkflowData) []string {
	staged := resolveSafeOutputsStagedValue(c.settings.trialMode, data.SafeOutputs.Staged)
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
func (in outputJobInputs) buildConclusionJobCondition(data *WorkflowData, mainJobName string, safeOutputJobNames []string) conditions.ConditionNode {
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
	var oauthOrStaleCheckFailed conditions.ConditionNode = oauthTokenCheckFailed
	if data.Triggers.ActivationChecks.StaleCheckEnabled() {
		staleLockFileFailed := BuildEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.stale_lock_file_failed", constants.ActivationJobName)), BuildStringLiteral("true"))
		oauthOrStaleCheckFailed = BuildOr(oauthTokenCheckFailed, staleLockFileFailed)
	}
	activationGuardrailsFailed := BuildOr(activationFailed, BuildOr(lockdownCheckFailed, oauthOrStaleCheckFailed))
	// Only reference the secret_verification_result output when the activation job
	// actually declares it. The output is emitted only when the engine or safe outputs
	// require a secret validation step (see addActivationSecretValidationStep); referencing it
	// unconditionally produces a dangling needs.*.outputs.* expression that fails
	// actionlint in generated lock files.
	if engine, err := in.engines.getAgenticEngine(ResolveEngineID(data)); err == nil && hasSecretValidationStep(engine, data) {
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
	if data.Skills.Enabled() {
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
	if prerequisitesFailed := buildConclusionCustomPrerequisitesFailedCondition(in.jobs, data, mainJobName); prerequisitesFailed != nil {
		runnable = BuildOr(runnable, prerequisitesFailed)
	}
	condition := BuildAnd(alwaysFunc, runnable)
	if commentCondition := buildConclusionJobCommentCondition(data, safeOutputJobNames); commentCondition != nil {
		condition = BuildAnd(condition, commentCondition)
	}
	return withReactionCleanupCondition(data, condition)
}

func buildConclusionJobCommentCondition(data *WorkflowData, safeOutputJobNames []string) conditions.ConditionNode {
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

func buildConclusionCommentCondition(data *WorkflowData) conditions.ConditionNode {
	noComment := conditions.ConditionNode(&conditions.NotNode{Child: BuildPropertyAccess("needs.add_comment.outputs.comment_id")})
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

func buildConclusionCustomPrerequisitesFailedCondition(jobs *JobManager, data *WorkflowData, mainJobName string) conditions.ConditionNode {
	if !conclusionReportFailedJobsEnabled(data) || isWorkQueueParticipant(data) {
		return nil
	}
	// Conclusion is built before custom jobs and built-in needs augmentations.
	// Combine authored edges with the already-built agent/activation dependencies.
	graph := aw.AuthoredJobDependencies(data.Jobs)
	for id, job := range jobs.GetAllJobs() {
		graph[id] = mergeJobNeeds(graph[id], job.Needs)
	}
	var names []string
	for id := range data.Jobs {
		if !isBuiltinJobName(normalizeBuiltinJobAlias(id)) && graph.DependsOn(mainJobName, id) && !graph.DependsOn(id, mainJobName) {
			names = append(names, id)
		}
	}
	slices.Sort(names)
	var failed conditions.ConditionNode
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
		&conditions.NotNode{Child: BuildFunctionCall("cancelled")},
		BuildEquals(BuildPropertyAccess("needs.activation.result"), BuildStringLiteral("success")),
	)
	if hasMaxDailyAICGuardrail(data) && !data.DailyAICredits.ContinueOnError {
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
	if data.EffectiveTools().LSP.StructuralDiffs {
		needs = append(needs, structuralDiffsJobName)
	}
	return needs
}

// buildConclusionJobConcurrency builds workflow-specific concurrency config.
func (c *compilation) buildConclusionJobConcurrency(data *WorkflowData) string {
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
func (c *compilation) buildConclusionReportFailedJobsStep(markdownPath string, data *WorkflowData, mainJobName string, hasAddCommentJob bool) ([]string, error) {
	// Skip when explicitly disabled via frontmatter
	if data.SafeOutputs != nil && data.SafeOutputs.ReportFailedJobs != nil && strings.EqualFold(strings.TrimSpace(data.SafeOutputs.ReportFailedJobs.String()), "false") {
		notifyCommentLog.Print("Skipping report-failed-jobs step: disabled in frontmatter")
		return nil, nil
	}
	var envVars []string
	envVars = append(envVars, buildWorkflowMetadataEnvVarsWithTrackerID(data.DisplayName, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(markdownPath))...)
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	if data.SafeOutputs != nil && data.SafeOutputs.ReportFailedJobs != nil {
		envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_REPORT_FAILED_JOBS", safeoutputs.TemplatableBoolPtrToStringPtr(data.SafeOutputs.ReportFailedJobs))...)
	} else {
		envVars = append(envVars, "          GH_AW_REPORT_FAILED_JOBS: \"true\"\n")
	}
	if c.adaptiveRoutingActive(data) {
		reportEvalsFailure := `"false"`
		if data.Evals.HasEvals() {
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
		if !conditions.ContainsExpression(name) {
			names[id] = name
		}
	}
	return names
}

// finalizeConclusionJobInventory shares one inventory after all jobs and author
// overrides are known, using the same names that the compiler emits.
func (jm *JobManager) finalizeConclusionJobInventory() error {
	conclusion, exists := jm.GetJob(string(constants.ConclusionJobName))
	if !exists {
		return nil
	}
	jobs := jm.GetAllJobs()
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
