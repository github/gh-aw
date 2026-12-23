package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var notifyCommentLog = logger.New("workflow:notify_comment")

// assembleConclusionJob creates a job that handles workflow completion tasks
// This job is generated when safe-outputs are configured and handles:
// - Updating status comments (if status-comment: true)
// - Processing noop messages
// - Handling agent failures
// - Recording missing tools
// This job runs when:
// 1. always() - runs even if agent fails
// 2. Agent job was not skipped, activation failed, or a custom prerequisite failed
// 3. NO add_comment output was produced, or detection produced no verdict
// This job depends on all safe output jobs to ensure it runs last
func (c *compilation) assembleConclusionJob(in outputJobInputs, data *WorkflowData, mainJobName string, safeOutputJobNames []string) (*Job, error) {
	notifyCommentLog.Printf("Building conclusion job: main_job=%s, safe_output_jobs_count=%d", mainJobName, len(safeOutputJobNames))
	// Always create this job when safe-outputs exist (because noop is always enabled)
	// This ensures noop messages can be handled even without reactions
	if data.SafeOutputs == nil {
		notifyCommentLog.Printf("Skipping job: no safe-outputs configured")
		return nil, nil // No safe-outputs configured, no need for conclusion job
	}
	if err := validateConclusionIssueReporting(data); err != nil {
		return nil, err
	}
	conditionData := data
	data = withoutConclusionIssueReporting(data)
	job, err := c.buildConclusionContent(in, data, mainJobName, safeOutputJobNames)
	if err != nil {
		return nil, err
	}
	needs := buildConclusionJobNeeds(data, mainJobName, safeOutputJobNames)
	// If any message template references needs.pre_activation.outputs.*, add pre_activation
	// as a dependency so that GitHub Actions can resolve the expression at runtime.
	if data.SafeOutputs != nil && messagesContainPreActivationRef(data.SafeOutputs.Messages) {
		if _, exists := in.jobs.GetJob(string(constants.PreActivationJobName)); exists {
			preActName := string(constants.PreActivationJobName)
			if !slices.Contains(needs, preActName) {
				needs = append(needs, preActName)
				notifyCommentLog.Print("Added pre_activation dependency to conclusion job (messages reference pre_activation outputs)")
			}
		}
	}
	notifyCommentLog.Printf("Job built successfully: dependencies_count=%d", len(needs))
	conclusionPerms := computeConclusionJobPermissions(data)
	if usesTokenBrokerSafeOutputs(data) {
		conclusionPerms.Set(PermissionIdToken, PermissionWrite)
		job.steps.Append(generatedSteps(c.jobRefs().buildBrokerInvalidationStep(data)))
	}
	job.Name = "conclusion"
	job.If = RenderCondition(in.buildConclusionJobCondition(conditionData, mainJobName, safeOutputJobNames))
	job.RunsOn = c.formatFrameworkJobRunsOn(data)
	job.Environment = c.indentYAMLLines(resolveSafeOutputsEnvironment(data), "    ")
	job.Permissions = conclusionPerms
	job.Concurrency = c.buildConclusionJobConcurrency(data)
	job.Needs = needs
	job.Env = c.addIssueLabelEnv(job.Env)
	return job, nil
}

func conclusionIssueReportingDisabled(data *WorkflowData) bool {
	return data.SafeOutputs != nil && data.SafeOutputs.ReportIssues != nil && !*data.SafeOutputs.ReportIssues
}

func validateConclusionIssueReporting(data *WorkflowData) error {
	if !conclusionIssueReportingDisabled(data) {
		return nil
	}
	if isSteeringIssueEnabled(data) {
		return errors.New("safe-outputs.report-issues: false is incompatible with safe-outputs.steer; disable steering or enable issue reporting")
	}
	if workQueueRequiresAssignment(data) && workQueueIssuesConfig(data) != nil {
		return errors.New("safe-outputs.report-issues: false is incompatible with issue-backed work queue workers; disable work-queue.issues or enable issue reporting")
	}
	if reactionCleanupEnabled(data) {
		perms := tokenperms.New()
		addReactionCleanupPermissions(data, perms)
		if level, ok := perms.Get(PermissionIssues); ok && level == PermissionWrite {
			return errors.New("safe-outputs.report-issues: false is incompatible with trigger reaction cleanup requiring issues: write; disable reaction cleanup or enable issue reporting")
		}
	}
	if data.Triggers.ActivationFeedback.StatusComment.Started() {
		ctx := newActivationBuildContext(data, false, "", "")
		ctx.hasReaction = false
		perms := tokenperms.New()
		addActivationAppInteractionPermissions(perms, ctx)
		if level, ok := perms.Get(PermissionIssues); ok && level == PermissionWrite {
			return errors.New("safe-outputs.report-issues: false is incompatible with status comments requiring issues: write; disable status comments or enable issue reporting")
		}
	}
	return nil
}

// disableConclusionIssueReporting turns off every conclusion-job path that would open
// or update an issue (failure reports, failed-job reports, missing-tool, incomplete,
// noop and threat-detection reports). It mutates outputs in place; callers must pass
// a shallow copy so shared configuration is not modified.
func disableConclusionIssueReporting(outputs *SafeOutputsConfig) {
	disabled := TemplatableBool("false")
	outputs.ReportFailureAsIssue = &disabled
	outputs.ReportFailedJobs = &disabled
	outputs.MissingTool = disableConclusionIssueCreation(outputs.MissingTool)
	outputs.ReportIncomplete = disableConclusionIssueCreation(outputs.ReportIncomplete)
	if outputs.NoOp != nil {
		noop := *outputs.NoOp
		value := "false"
		noop.ReportAsIssue = &value
		outputs.NoOp = &noop
	}
	if outputs.ThreatDetection != nil {
		detection := *outputs.ThreatDetection
		value := false
		detection.ReportAsIssue = &value
		outputs.ThreatDetection = &detection
	}
}

func withoutConclusionIssueReporting(data *WorkflowData) *WorkflowData {
	if !conclusionIssueReportingDisabled(data) {
		return data
	}
	result := *data
	outputs := *data.SafeOutputs
	disableConclusionIssueReporting(&outputs)
	result.SafeOutputs = &outputs
	return &result
}

// A report owns the script inputs and any references to its results. The
// builder supplies the shared notification gates and places the named slots.
type conclusionReport struct {
	step       *GitHubScriptStepConfig
	outputs    map[string]string
	commentEnv []string
}

func (c *compilation) buildConclusionContent(in outputJobInputs, data *WorkflowData, mainJobName string, safeOutputJobNames []string) (*Job, error) {
	memory := memoryConclusion(data.EffectiveTools().Memory, mainJobName)
	job := &Job{Outputs: map[string]string{}, Env: memory.jobEnv}
	prepared := c.buildConclusionSetupSteps(&job.appTokens, in.engines, data, in.routes)
	job.steps = jobsteps.LegacyText(prepared.steps, &jobsteps.Legacy{Slots: prepared.stepSlots})
	job.setup = prepared.setup
	termination := c.buildWorkQueueTerminationStep(&job.appTokens, data)
	job.steps.Append(jobsteps.LegacyText(termination.steps, &jobsteps.Legacy{Slots: termination.stepSlots}))
	job.steps.Append(jobsteps.LegacyText(c.buildConclusionWorkQueueSummaryStep(data), nil))
	addReport := func(report conclusionReport, condition string) {
		if report.step == nil {
			return
		}
		step := *report.step
		step.MainJobName = mainJobName
		step.StepCondition = condition
		job.steps.Reserve(jobsteps.Slot{Name: step.StepID, Before: job.steps.Len()})
		job.steps.Append(jobsteps.LegacyText(c.buildGitHubScriptStepWithoutDownload(data, step), nil))
		maps.Copy(job.Outputs, report.outputs)
	}

	so := data.SafeOutputs
	workflowEnv := buildWorkflowMetadataEnvVarsWithTrackerID(data.DisplayName, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(in.markdownPath))
	detection := detectionConclusion(IsDetectionJobEnabled(so), conclusionDetectionMayCreateIssue(data), workflowEnv)
	participant := isWorkQueueParticipant(data)
	hasAddCommentJob := slices.Contains(safeOutputJobNames, "add_comment")
	steeringTokenSteps, steeringToken := c.buildConclusionSteeringIssueTokenSteps(&job.appTokens, data)
	if participant {
		// Queue outputs and failure reports are settled only in their trusted Claim pass.
		addReport(detection, "always()")
	} else {
		condition := conclusionReportStepCondition(data, "", hasAddCommentJob)
		metadata := slices.Concat(workflowEnv, buildEngineMetadataEnvVars(data.Engine, data.Model, mainJobName))
		addReport(continuationConclusion(so.RequestContinuation), condition)
		noop := noopConclusion(so.NoOp, noopConclusionFacts{
			mainJob: mainJobName, workflowID: data.WorkflowID, metadata: metadata,
			detection: IsDetectionJobEnabled(so), evals: c.hasEvalsJob(data), steering: isSteeringIssueEnabled(data),
		})
		addReport(noop, condition)
		detectionCondition := ""
		if isSteeringIssueEnabled(data) && hasAddCommentJob {
			detectionCondition = RenderCondition(BuildAnd(BuildFunctionCall("success"), buildConclusionCommentCondition(data)))
		}
		addReport(detection, detectionCondition)
		addReport(missingToolConclusion(so.MissingTool, metadata), condition)
		addReport(incompleteConclusion(so.ReportIncomplete, metadata), condition)

		messagesJSON := serializeConclusionMessagesJSON(data)
		job.steps.Append(generatedSteps(steeringTokenSteps))
		failure, err := c.buildAgentFailureStep(in, data, mainJobName, conclusionFailureInputs{
			messagesJSON: messagesJSON, steeringToken: steeringToken, hasAddCommentJob: hasAddCommentJob, memory: memory,
		})
		if err != nil {
			return nil, err
		}
		job.steps.Append(jobsteps.LegacyText(failure, nil))
		failedJobs, err := c.buildConclusionReportFailedJobsStep(in.markdownPath, data, mainJobName, hasAddCommentJob)
		if err != nil {
			return nil, err
		}
		job.steps.Append(jobsteps.LegacyText(failedJobs, nil))
		if data.Triggers.ActivationFeedback.StatusComment.Started() {
			comment, err := c.buildConclusionStatusComment(data, mainJobName, conclusionCommentInputs{
				safeOutputJobNames: safeOutputJobNames, hasAddCommentJob: hasAddCommentJob, messagesJSON: messagesJSON,
				noopEnv: noop.commentEnv, detectionEnv: detection.commentEnv,
			})
			if err != nil {
				return nil, err
			}
			job.steps.Append(jobsteps.LegacyText(comment, nil))
		}
	}
	steering := c.buildConclusionSteeringIssueStep(data, mainJobName, steeringToken)
	steps, err := c.appendConclusionUsageSteps(&job.appTokens, steering, data, mainJobName)
	if err != nil {
		return nil, err
	}
	job.steps.Append(jobsteps.LegacyText(steps, nil))
	cleanup := c.buildReactionCleanupSteps(&job.appTokens, data)
	job.steps.Append(jobsteps.LegacyText(cleanup.steps, &jobsteps.Legacy{Slots: cleanup.stepSlots}))
	return job, nil
}

type conclusionCommentInputs struct {
	safeOutputJobNames    []string
	hasAddCommentJob      bool
	messagesJSON          string
	noopEnv, detectionEnv []string
}

func (c *compilation) buildConclusionStatusComment(data *WorkflowData, mainJobName string, inputs conclusionCommentInputs) ([]string, error) {
	var token string
	stepCondition := conclusionCommentStepCondition("always()", inputs.hasAddCommentJob)
	if data.SafeOutputs.AddComments != nil {
		token = data.SafeOutputs.AddComments.GitHubToken
	}

	envVars := c.buildConclusionScriptEnvVars(data, mainJobName, inputs)
	if err := c.addSafeOutputDomainEnvVars(&envVars, data); err != nil {
		return nil, err
	}
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:             "Update reaction comment with completion status",
		StepID:               "conclusion",
		MainJobName:          mainJobName,
		CustomEnvVars:        envVars,
		ProtectCustomEnvVars: true,
		Script:               getNotifyCommentErrorScript(),
		ScriptFile:           "notify_comment_error.cjs",
		CustomToken:          token,
		StepCondition:        stepCondition,
	}), nil
}

func (c *compilation) appendConclusionUsageSteps(appTokens *appTokenOrigins, steps []string, data *WorkflowData, mainJobName string) ([]string, error) {
	gradersEnv, err := graderEnvironment(&data.Graders)
	if err != nil {
		return nil, fmt.Errorf("cannot serialize grader configuration: %w", err)
	}
	safeJobNames := configuredUsageSafeJobNames(data)
	usageEnv := []string{gradersEnv}
	if len(safeJobNames) > 0 {
		namesJSON, err := json.Marshal(safeJobNames)
		if err != nil {
			return nil, fmt.Errorf("cannot serialize safe-job names: %w", err)
		}
		usageEnv = append(usageEnv, fmt.Sprintf("          GH_AW_SAFE_JOB_NAMES: %q\n", namesJSON), buildUsageSafeJobResultsEnv(safeJobNames, data.SafeOutputs.Jobs))
	}
	usageEnv = append(usageEnv, buildUsageDetectionEnv(IsDetectionJobEnabled(data.SafeOutputs))...)
	usageEnv = append(usageEnv, buildUsageRuntimeInvocationEnv(mainJobName))
	if systemPromptMode(data) != "" {
		usageEnv = append(usageEnv, "          GH_AW_RESOLVED_SYSTEM_PROMPT_MODE: "+systemPromptAgentMode+"\n")
	}
	prefix := artifactPrefixExprForDownstreamJob(data)
	if !c.settings.ghesArtifactCompat {
		usageEnv = append(usageEnv, fmt.Sprintf("          GH_AW_UAS_FILE_NAME: %s%s\n", prefix, constants.UnifiedSessionArtifactName))
	}
	steps = append(steps, buildUsageArtifactCollectionStep(mainJobName)...)
	// Admission still runs in dry-run mode; record its decision without applying
	// its budget to agent, detection, or evals execution.
	admission := c.compileState.features.admission
	steps = append(steps, buildUsageActivityGenerationStepWithCondition("always() && steps.clear_azure_broker_evidence.outcome == 'success'", admission, hasMaxDailyAICGuardrail(data), !isWorkQueueParticipant(data) && conclusionReportFailedJobsEnabled(data), data.EffectiveTools().LSP.StructuralDiffs, data.StructuralDiffCrossRunFingerprints(), c.getActionPin, usageEnv...)...)
	steps = append(steps, buildUsageArtifactUploadStep(prefix, usesExperimentsBroker(data), c.getActionPin)...)
	if !c.settings.ghesArtifactCompat {
		steps = append(steps, buildUnifiedSessionArtifactUploadStep(prefix, c.getActionPin)...)
	}
	if admission {
		if err := validateAdmissionWorkflowHashes(data); err != nil {
			return nil, err
		}
		steps = append(steps, c.buildConclusionAdmissionStep(data)...)
	}
	if c.settings.GetActionMode().IsScript() {
		steps = append(steps, c.generateScriptModeCleanupStep(data))
	}

	return steps, nil
}

func configuredUsageSafeJobNames(data *WorkflowData) []string {
	var names []string
	// Work-queue jobs only prepare adapters; they do not execute safe jobs.
	if data.SafeOutputs != nil && !isWorkQueueParticipant(data) {
		for name := range data.SafeOutputs.Jobs {
			names = append(names, stringutil.NormalizeSafeOutputIdentifier(name))
		}
		slices.Sort(names)
	}
	return names
}

// computeConclusionJobPermissions resolves the GITHUB_TOKEN permissions for the conclusion
// job: safe-outputs permissions plus its stable OIDC capability,
// session job-duration collection, and any issue-creating conclusion mechanism.
func computeConclusionJobPermissions(data *WorkflowData) *Permissions {
	data = withoutConclusionIssueReporting(data)
	conclusionPerms := safeoutputs.ComputePermissionsForSafeOutputs(data.SafeOutputs)
	addReactionCleanupJobPermissions(data, conclusionPerms)
	// Session job-duration collection is always enabled, independently of failure
	// reporting, and reads the current run attempt's Actions jobs.
	if level, ok := conclusionPerms.Get(PermissionActions); !ok || level == PermissionNone {
		conclusionPerms.Set(PermissionActions, PermissionRead)
	}
	if isWorkQueueParticipant(data) {
		conclusionPerms = tokenperms.New()
		conclusionPerms.Set(PermissionContents, PermissionRead)
		conclusionPerms.Set(PermissionActions, PermissionRead)
		if workQueueRequiresAssignment(data) {
			conclusionPerms.Set(PermissionContents, PermissionWrite)
			if workQueueIssuesConfig(data) != nil {
				conclusionPerms.Set(PermissionIssues, PermissionWrite)
			}
		}
		if conclusionDetectionMayCreateIssue(data) {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
		if isSteeringIssueEnabled(data) {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
		conclusionPerms.Set(PermissionIdToken, PermissionWrite)
		addReactionCleanupJobPermissions(data, conclusionPerms)
		limitConclusionIssuePermissions(data, conclusionPerms)
		return conclusionPerms
	}
	conclusionPerms.Set(PermissionIdToken, PermissionWrite)
	if isWorkQueueEnabled(data) {
		if level, ok := conclusionPerms.Get(PermissionContents); !ok || level == PermissionNone {
			conclusionPerms.Set(PermissionContents, PermissionRead)
		}
	}
	// The agent-failure handler checks the PR state and agent job steps before
	// reporting a failed PR merge-ref checkout; Actions access is already granted above.
	if conclusionReportFailureAsIssueEnabled(data) && !addCommentHasKnownIssueTarget(data) {
		if level, ok := conclusionPerms.Get(PermissionPullRequests); !ok || level == PermissionNone {
			conclusionPerms.Set(PermissionPullRequests, PermissionRead)
		}
	}
	addAgentFailureChecksPermission(data, conclusionPerms)
	// Only request issues: write when at least one conclusion-job mechanism can actually
	// create/update an issue and that path is not already covered by
	// ComputePermissionsForSafeOutputs (report-failed-jobs, agent-failure reporting,
	// noop, detection, or missing-tool issue reporting). This keeps the permission grant
	// derived from the resolved configuration instead of being emitted unconditionally.
	if conclusionMayCreateIssue(data) {
		if level, ok := conclusionPerms.Get(PermissionIssues); !ok || level != PermissionWrite {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
		if isSteeringIssueEnabled(data) {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
	}
	limitConclusionIssuePermissions(data, conclusionPerms)
	return conclusionPerms
}

func limitConclusionIssuePermissions(data *WorkflowData, permissions *Permissions) {
	if !conclusionIssueReportingDisabled(data) {
		return
	}
	if isWorkQueueParticipant(data) {
		if level, ok := permissions.Get(PermissionIssues); ok && level == PermissionWrite {
			delete(permissions.Permissions, PermissionIssues)
		}
		return
	}
	if level, ok := permissions.Get(PermissionIssues); ok && level == PermissionWrite {
		permissions.Set(PermissionIssues, PermissionRead)
	}
	// The failure handler runs independently of issue reporting and checks timeout
	// annotations. PR lifecycle checks run for PR events, including callers of
	// reusable workflows.
	scopes := []PermissionScope{PermissionChecks}
	if onSectionHasAnyTrigger(data.Triggers.YAML, "pull_request", "pull_request_target", "workflow_call") && !addCommentHasKnownIssueTarget(data) {
		scopes = append(scopes, PermissionIssues, PermissionPullRequests)
	}
	for _, scope := range scopes {
		if level, ok := permissions.Get(scope); !ok || level == PermissionNone {
			permissions.Set(scope, PermissionRead)
		}
	}
}

func addAgentFailureChecksPermission(data *WorkflowData, permissions *Permissions) {
	if !isWorkQueueParticipant(data) && conclusionReportFailureAsIssueEnabled(data) {
		if level, ok := permissions.Get(PermissionChecks); !ok || level == PermissionNone {
			permissions.Set(PermissionChecks, PermissionRead)
		}
	}
}

// conclusionReportFailedJobsEnabled returns true unless safe-outputs.report-failed-jobs is
// explicitly set to false. Defaults to true.
func conclusionReportFailedJobsEnabled(data *WorkflowData) bool {
	return data.SafeOutputs == nil || data.SafeOutputs.ReportFailedJobs == nil || !strings.EqualFold(strings.TrimSpace(data.SafeOutputs.ReportFailedJobs.String()), "false")
}

// conclusionReportFailureAsIssueEnabled returns true unless safe-outputs.report-failure-as-issue
// is explicitly set to false. Defaults to true.
func conclusionReportFailureAsIssueEnabled(data *WorkflowData) bool {
	if data.SafeOutputs == nil || data.SafeOutputs.ReportFailureAsIssue == nil {
		return true
	}
	return !strings.EqualFold(strings.TrimSpace(data.SafeOutputs.ReportFailureAsIssue.String()), "false")
}

// conclusionMissingToolCreateIssueEnabled returns true unless
// safe-outputs.missing-tool.create-issue is explicitly set to false.
func conclusionMissingToolCreateIssueEnabled(data *WorkflowData) bool {
	return data.SafeOutputs != nil && issueReportingCreateIssueEnabled(data.SafeOutputs.MissingTool)
}

func issueReportingCreateIssueEnabled(config *IssueReportingConfig) bool {
	return config != nil && (config.CreateIssue == nil || !strings.EqualFold(strings.TrimSpace(*config.CreateIssue), "false"))
}

func conclusionDetectionMayCreateIssue(data *WorkflowData) bool {
	return IsDetectionJobEnabled(data.SafeOutputs) && data.SafeOutputs.ThreatDetection.IsReportAsIssueEnabled()
}

// conclusionMayCreateIssue returns true if at least one conclusion-job mechanism can create or
// update an issue: report-failed-jobs, agent-failure reporting (report-failure-as-issue), noop
// reporting (noop.report-as-issue), detection runs, or missing-tool issue reporting. This mirrors the resolved
// configuration so that disabling every issue-creating path removes issues: write from the
// compiled conclusion job's permissions.
func conclusionMayCreateIssue(data *WorkflowData) bool {
	if conclusionReportFailedJobsEnabled(data) {
		return true
	}
	if conclusionReportFailureAsIssueEnabled(data) {
		return true
	}
	if data.SafeOutputs != nil && data.SafeOutputs.NoOp != nil && isNoOpReportAsIssueEnabled(data.SafeOutputs.NoOp.ReportAsIssue) {
		return true
	}
	if conclusionMissingToolCreateIssueEnabled(data) {
		return true
	}
	if conclusionDetectionMayCreateIssue(data) {
		return true
	}
	return false
}

// buildUsageArtifactInputDownloadSteps creates the artifact download steps that feed the
// usage artifact: the safe-outputs items manifest (used by
// generate_usage_activity_summary.cjs), the experiment artifact when the workflow declares
// experiments (experimentArtifactName is non-empty), and the evals artifact when the
// evals job exists. Grader results need no dedicated download because the
// conclusion job already downloads the unified agent artifact, which contains them.
func buildUsageArtifactInputDownloadSteps(prefix string, hasEvals bool, experimentArtifactName string, pinAction func(string) string) []string {
	safeOutputsItemsArtifactName := prefix + constants.SafeOutputItemsArtifactName.String()
	safeOutputsDownloadAction := pinAction("actions/download-artifact")
	steps := []string{
		"      - name: Download Safe Outputs Items Manifest\n",
		"        id: download-safe-outputs-manifest\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", safeOutputsDownloadAction),
		"        with:\n",
	}
	steps = append(steps, downloadArtifactInputLines(safeOutputsItemsArtifactName, safeOutputsDownloadAction)...)
	steps = append(steps, "          path: /tmp/gh-aw/\n")
	if experimentArtifactName != "" {
		experimentDownloadAction := pinAction("actions/download-artifact")
		steps = append(steps,
			"      - name: Download experiment artifact\n",
			"        id: download-experiment-artifact\n",
			"        if: always()\n",
			"        continue-on-error: true\n",
			fmt.Sprintf("        uses: %s\n", experimentDownloadAction),
			"        with:\n",
		)
		steps = append(steps, downloadArtifactInputLines(experimentArtifactName, experimentDownloadAction)...)
		steps = append(steps, fmt.Sprintf("          path: %s/\n", experimentsCacheDir))
	}
	if !hasEvals {
		return steps
	}
	evalsArtifactName := prefix + constants.EvalsArtifactName.String()
	evalsDownloadAction := pinAction("actions/download-artifact")
	steps = append(steps,
		"      - name: Download evals artifact\n",
		"        id: download-evals-artifact\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", evalsDownloadAction),
		"        with:\n",
	)
	steps = append(steps, downloadArtifactInputLines(evalsArtifactName, evalsDownloadAction)...)
	return append(steps, "          path: /tmp/gh-aw/evals/\n")
}

// buildUsageArtifactUploadSteps creates steps that collect and upload a compact usage artifact.
// The artifact includes aw_info.json, aw-info.jsonl, agent_usage.json, agent_usage.jsonl, detection_usage.jsonl,
// evals.jsonl, evals token usage, execution evidence and not-evaluated marker, A/B experiment state and assignments,
// grader results, threat-detection outcome/verdict, and agent/detection token usage and
// model-routing JSONL files
// (when present), so the audit command can mine these results from the usage artifact alone.
// It also downloads the safe-outputs-items artifact so that generate_usage_activity_summary.cjs
// can include safe-output item counts in the activity summary without requiring a separate artifact download.
func buildUsageArtifactUploadSteps(prefix string, hasEvals bool, experimentArtifactName string, hasDetection bool, pinAction func(string) string) []string {
	steps := buildUsageArtifactInputDownloadSteps(prefix, hasEvals, experimentArtifactName, pinAction)
	return append(steps, buildUsageArtifactPublishSteps(prefix, hasDetection, true, false, pinAction)...)
}

func buildUsageArtifactPublishSteps(prefix string, hasDetection, hasDailyAICGuardrail, reuseJobDurations bool, pinAction func(string) string) []string {
	mainJobName := string(constants.AgentJobName)
	steps := buildUsageArtifactCollectionStep(mainJobName)
	usageEnv := append(buildUsageDetectionEnv(hasDetection), buildUsageRuntimeInvocationEnv(mainJobName))
	steps = append(steps, buildUsageActivityGenerationStep(false, hasDailyAICGuardrail, reuseJobDurations, pinAction, usageEnv...)...)
	return append(steps, buildUsageArtifactUploadStep(prefix, false, pinAction)...)
}

func buildUsageArtifactUploadStep(prefix string, broker bool, pinAction func(string) string) []string {
	var steps []string
	usageArtifactUploadAction := pinAction("actions/upload-artifact")
	usageArtifactUploadWithLines := buildUsageArtifactUploadPathLines(prefix, broker)
	retryUsageArtifactUploadWithLines := append([]string{}, usageArtifactUploadWithLines...)
	retryUsageArtifactUploadWithLines = append(retryUsageArtifactUploadWithLines, "          overwrite: true\n")
	steps = append(steps,
		"      - name: Upload usage artifact\n",
		"        id: upload-usage-artifact\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", usageArtifactUploadAction),
	)
	steps = append(steps, usageArtifactUploadWithLines...)
	// The initial upload can fail transiently (e.g. a runner-side DNS blip while
	// talking to blob storage). A missing usage artifact permanently blocks the
	// daily AI Credits guardrail for this run, so wait briefly and retry once
	// before giving up, so a short-lived network hiccup has time to clear.
	steps = append(steps,
		"      - name: Wait before retrying usage artifact upload\n",
		"        if: always() && steps.upload-usage-artifact.outcome == 'failure'\n",
		"        run: sleep 10\n",
		"      - name: Retry upload usage artifact\n",
		"        id: upload-usage-artifact-retry\n",
		"        if: always() && steps.upload-usage-artifact.outcome == 'failure'\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", usageArtifactUploadAction),
	)
	steps = append(steps, retryUsageArtifactUploadWithLines...)
	return steps
}

func buildUnifiedSessionArtifactUploadStep(prefix string, pinAction func(string) string) []string {
	return []string{
		"      - name: Upload unified agentic session artifact\n",
		"        if: always() && steps.generate_usage.outputs.uas_path != ''\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", pinAction("actions/upload-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: %s%s\n", prefix, constants.UnifiedSessionArtifactName),
		"          path: ${{ steps.generate_usage.outputs.uas_path }}\n",
		"          archive: false\n",
		"          if-no-files-found: error\n",
		"          overwrite: true\n",
	}
}

func buildUsageArtifactUploadPathLines(prefix string, broker bool) []string {
	lines := []string{
		"        with:\n",
		fmt.Sprintf("          name: %susage\n", prefix),
		"          path: |\n",
		"            /tmp/gh-aw/usage/aw_session.jsonl\n",
		"            /tmp/gh-aw/usage/aw_info.json\n",
		"            /tmp/gh-aw/usage/aw-info.jsonl\n",
		"            /tmp/gh-aw/usage/agent_usage.json\n",
		"            /tmp/gh-aw/usage/agent_usage.jsonl\n",
		"            /tmp/gh-aw/usage/detection_usage.jsonl\n",
		"            /tmp/gh-aw/usage/evals.jsonl\n",
		"            /tmp/gh-aw/usage/graders/grader_manifest.json\n",
		"            /tmp/gh-aw/usage/graders/grader_results.json\n",
		"            /tmp/gh-aw/usage/github_rate_limits.jsonl\n",
		"            /tmp/gh-aw/usage/agent/token_usage.jsonl\n",
		"            /tmp/gh-aw/usage/agent/model-routing.jsonl\n",
		"            /tmp/gh-aw/usage/agent/host-outcome.json\n",
		"            /tmp/gh-aw/usage/agent/execution.json\n",
		"            /tmp/gh-aw/usage/agent/harness_retry.json\n",
		"            /tmp/gh-aw/usage/agent/durable-session.jsonl\n",
		"            /tmp/gh-aw/usage/detection/token_usage.jsonl\n",
		"            /tmp/gh-aw/usage/detection/execution.json\n",
		"            /tmp/gh-aw/usage/detection/harness_retry.json\n",
		"            /tmp/gh-aw/usage/detection/detection_result.json\n",
		"            /tmp/gh-aw/usage/evals/token_usage.jsonl\n",
		"            /tmp/gh-aw/usage/evals/execution.json\n",
		"            /tmp/gh-aw/usage/evals/evals_status.json\n",
		"            /tmp/gh-aw/usage/experiment/state.jsonl\n",
		"            /tmp/gh-aw/usage/experiment/state.json\n",
		"            /tmp/gh-aw/usage/experiment/assignments.json\n",
		"            /tmp/gh-aw/usage/activity/summary.json\n",
	}
	if broker {
		lines = append(lines, "            /tmp/gh-aw/usage/activity/experiment-results.json\n")
	}
	return append(lines, "          if-no-files-found: ignore\n")
}

func buildUsageRuntimeInvocationEnv(mainJobName string) string {
	return fmt.Sprintf("          GH_AW_AWF_RUNTIME_INVOCATION_ID: ${{ needs.%s.outputs.awf_agent_runtime_invocation_id }}\n", mainJobName)
}

func buildUsageArtifactCollectionStep(mainJobName string) []string {
	return []string{
		"      - name: Collect usage artifact files\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		"        env:\n",
		buildUsageRuntimeInvocationEnv(mainJobName),
		fmt.Sprintf("        run: bash \"%s/collect_usage_artifact_files.sh\"\n", SetupActionDestinationShell),
	}
}

func buildUsageDetectionEnv(hasDetection bool) []string {
	if !hasDetection {
		return nil
	}
	return []string{
		"          GH_AW_DETECTION_JOB_RESULT: ${{ needs.detection.result }}\n",
		"          GH_AW_DETECTION_CONCLUSION: ${{ needs.detection.outputs.detection_conclusion }}\n",
		"          GH_AW_DETECTION_REASON: ${{ needs.detection.outputs.detection_reason }}\n",
	}
}

func buildUsageSafeJobResultsEnv(safeJobNames []string, jobs map[string]*SafeJobConfig) string {
	// Keep private dependency outputs outside the collector's environment.
	// toJSON on each scalar preserves quotes and newlines in output values.
	configured := make(map[string]*SafeJobConfig, len(jobs))
	for name, config := range jobs {
		configured[stringutil.NormalizeSafeOutputIdentifier(name)] = config
	}
	var results []string
	for _, name := range safeJobNames {
		fields := fmt.Sprintf("\"result\":${{ toJSON(needs.%s.result) }}", name)
		var outputs []string
		for _, field := range []string{"status", "url"} {
			if config := configured[name]; config != nil {
				if _, declared := config.Outputs[field]; declared {
					outputs = append(outputs, fmt.Sprintf("%q:${{ toJSON(needs.%s.outputs.%s) }}", field, name, field))
				}
			}
		}
		fields += ",\"outputs\":{" + strings.Join(outputs, ",") + "}"
		results = append(results, fmt.Sprintf("%q:{%s}", name, fields))
	}
	return fmt.Sprintf("          GH_AW_SAFE_JOB_RESULTS: %q\n", "{"+strings.Join(results, ",")+"}")
}

func buildUsageActivityGenerationStep(hasAdmission, hasDailyAICGuardrail, reuseJobDurations bool, pinAction func(string) string, extraEnv ...string) []string {
	return buildUsageActivityGenerationStepWithCondition("always()", hasAdmission, hasDailyAICGuardrail, reuseJobDurations, false, false, pinAction, extraEnv...)
}

func buildUsageActivityGenerationStepWithCondition(condition string, hasAdmission, hasDailyAICGuardrail, reuseJobDurations, structuralDiffs, crossRunFingerprints bool, pinAction func(string) string, extraEnv ...string) []string {
	steps := []string{
		"      - name: Generate usage activity summary and unified session\n",
		"        id: generate_usage\n",
		"        if: " + condition + "\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", pinAction("actions/github-script")),
	}
	var env []string
	if hasAdmission {
		env = append(env,
			"          GH_AW_ADMISSION_RESULT: ${{ needs.activation.outputs.admission-result }}\n",
			"          GH_AW_ADMISSION_MAX_AI_CREDITS: ${{ needs.activation.outputs.admission-max-ai-credits }}\n",
			"          GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION: ${{ needs.activation.outputs.admission-max-ai-credits-threat-detection }}\n",
			"          GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS: ${{ needs.activation.outputs.admission-max-ai-credits-evals }}\n",
		)
	}
	env = append(env, extraEnv...)
	if reuseJobDurations {
		env = append(env, "          GH_AW_JOB_DURATIONS: ${{ steps.report_failed_jobs.outputs.job_durations }}\n")
	}
	if hasDailyAICGuardrail {
		env = append(env,
			"          GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS: ${{ needs.activation.outputs.daily_ai_credits_guardrail_status }}\n",
			"          GH_AW_DAILY_AI_CREDITS_EXCEEDED: ${{ needs.activation.outputs.daily_ai_credits_exceeded }}\n",
			"          GH_AW_DAILY_AI_CREDITS_TOTAL: ${{ needs.activation.outputs.daily_ai_credits_total }}\n",
			"          GH_AW_DAILY_AI_CREDITS_ESTIMATED: ${{ needs.activation.outputs.daily_ai_credits_estimated }}\n",
			"          GH_AW_DAILY_AI_CREDITS_THRESHOLD: ${{ needs.activation.outputs.daily_ai_credits_threshold }}\n",
		)
	}
	if structuralDiffs {
		env = append(env, "          GH_AW_STRUCTURAL_DIFFS_DIRECTORY: ${{ steps.download-structural-diffs.outcome == 'success' && steps.prepare-structural-diff-download.outputs.directory || '' }}\n")
	}
	if len(env) > 0 {
		steps = append(steps, "        env:\n")
		steps = append(steps, env...)
	}
	steps = append(steps,
		"        with:\n",
		"          script: |\n",
		fmt.Sprintf("            const { setupGlobals } = require('%s/setup_globals.cjs');\n", SetupActionDestination),
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		fmt.Sprintf("            const { main } = require('%s/generate_usage_artifacts.cjs');\n", SetupActionDestination),
	)
	if structuralDiffs {
		crossRunOption := ""
		if crossRunFingerprints {
			crossRunOption = ", crossRunFingerprints: true"
		}
		return append(steps, "            await main({ structuralDiffs: { directory: process.env.GH_AW_STRUCTURAL_DIFFS_DIRECTORY"+crossRunOption+" } });\n")
	}
	steps = append(steps, "            await main();\n")
	return steps
}

// isGroupConcurrencyQueueEnabled reports whether compiler-generated concurrency groups
// should include queue: max. The feature is enabled by default and can be disabled
// with features.group-concurrency-queue: false.
func isGroupConcurrencyQueueEnabled(data *WorkflowData) bool {
	flag := strings.ToLower(strings.TrimSpace(string(constants.GroupConcurrencyQueueFeatureFlag)))
	if data != nil && data.WorkflowPolicy.Features != nil {
		for key, value := range data.WorkflowPolicy.Features {
			if strings.EqualFold(key, flag) {
				return parseGroupConcurrencyQueueFeatureValue(value)
			}
		}
	}
	return true
}

func parseGroupConcurrencyQueueFeatureValue(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		normalized := strings.ToLower(strings.TrimSpace(v))
		switch normalized {
		case "false", "0", "off", "no":
			return false
		default:
			return true
		}
	default:
		return true
	}
}
