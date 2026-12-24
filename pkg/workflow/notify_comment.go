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
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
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
	if usesTokenBrokerSafeOutputs(data.SafeOutputs) {
		conclusionPerms.Set(PermissionIdToken, PermissionWrite)
		job.steps.Append(generatedSteps(c.jobRefs().buildBrokerInvalidationStep(workflowEngineSettings(data))))
	}
	job.Name = "conclusion"
	job.If = RenderCondition(in.buildConclusionJobCondition(data, mainJobName, safeOutputJobNames))
	job.RunsOn = c.formatFrameworkJobRunsOn(data)
	job.Environment = resolveSafeOutputsEnvironment(data)
	job.Permissions = conclusionPerms
	job.Concurrency = c.buildConclusionJobConcurrency(data)
	job.Needs = needs
	config, configErr := c.settings.loadRepoConfig(c.settings.gitRoot, &c.settings.report)
	job.Env = addIssueLabelEnv(job.Env, config, configErr)
	return job, nil
}

func conclusionIssueReportingDisabled(so *SafeOutputsConfig) bool {
	return so != nil && so.ReportIssues != nil && !*so.ReportIssues
}

func validateConclusionIssueReporting(data *WorkflowData) error {
	if !conclusionIssueReportingDisabled(data.SafeOutputs) {
		return nil
	}
	if isSteeringIssueEnabled(data.SafeOutputs) {
		return errors.New("safe-outputs.report-issues: false is incompatible with safe-outputs.steer; disable steering or enable issue reporting")
	}
	if workQueueRequiresAssignment(data) && workQueueIssuesConfig(data) != nil {
		return errors.New("safe-outputs.report-issues: false is incompatible with issue-backed work queue workers; disable work-queue.issues or enable issue reporting")
	}
	if reactionCleanupEnabled(data.Triggers) {
		perms := tokenperms.New()
		addReactionCleanupPermissions(data.Triggers, perms)
		if level, ok := perms.Get(PermissionIssues); ok && level == PermissionWrite {
			return errors.New("safe-outputs.report-issues: false is incompatible with trigger reaction cleanup requiring issues: write; disable reaction cleanup or enable issue reporting")
		}
	}
	if data.Triggers.ActivationFeedback.StatusComment.Started() {
		ctx := newActivationBuildContext(data.Triggers, false, "", "")
		ctx.hasReaction = false
		perms := tokenperms.New()
		addActivationAppInteractionPermissions(data.Triggers, perms, ctx)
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

func conclusionOutputs(so *SafeOutputsConfig) *SafeOutputsConfig {
	if !conclusionIssueReportingDisabled(so) {
		return so
	}
	outputs := *so
	disableConclusionIssueReporting(&outputs)
	return &outputs
}

// A report owns the script inputs and any references to its results. The
// builder supplies the shared notification gates and places the named slots.
type conclusionReport struct {
	step       *GitHubScriptStepConfig
	outputs    map[string]string
	commentEnv scriptEnv
}

func (c *compilation) buildConclusionContent(in outputJobInputs, data *WorkflowData, mainJobName string, safeOutputJobNames []string) (*Job, error) {
	memory := memoryConclusion(data.EffectiveTools().Memory, mainJobName)
	job := &Job{Outputs: map[string]string{}, Env: memory.jobEnv}
	job.addSetup(c.buildConclusionSetupSteps(&job.appTokens, in.engines, data, in.routes))
	if projector, termination := c.buildWorkQueueTerminationStep(&job.appTokens, data); termination != nil {
		job.steps.Append(generatedSteps(projector))
		job.steps.Append(jobsteps.Generated(termination, nil))
	}
	job.steps.Append(generatedSteps(c.buildConclusionWorkQueueSummaryStep(data)))
	addReport := func(report conclusionReport, condition string) {
		if report.step == nil {
			return
		}
		step := *report.step
		step.MainJobName = mainJobName
		step.StepCondition = condition
		job.steps.Reserve(jobsteps.Slot{Name: step.StepID, Before: job.steps.Len()})
		job.steps.Append(jobsteps.Generated(c.buildGitHubScriptStepWithoutDownload(data, step), nil))
		maps.Copy(job.Outputs, report.outputs)
	}

	so := conclusionOutputs(data.SafeOutputs)
	workflowEnv := buildWorkflowMetadataEnvVarsWithTrackerID(data.DisplayName, data.Source, data.TrackerID, buildLocalWorkflowSourceURL(in.markdownPath))
	detection := detectionConclusion(IsDetectionJobEnabled(so), conclusionDetectionMayCreateIssue(data.SafeOutputs), workflowEnv)
	participant := isWorkQueueParticipant(data)
	hasAddCommentJob := slices.Contains(safeOutputJobNames, "add_comment")
	steeringTokenSteps, steeringToken := c.jobRefs().buildConclusionSteeringIssueTokenSteps(&job.appTokens, data.SafeOutputs)
	if participant {
		// Queue outputs and failure reports are settled only in their trusted Claim pass.
		addReport(detection, "always()")
	} else {
		condition := conclusionReportStepCondition(data, "", hasAddCommentJob)
		metadata := slices.Concat(workflowEnv, buildEngineMetadataEnvVars(c.engines.installedConfig(data.Engine), data.Model, mainJobName))
		addReport(continuationConclusion(so.RequestContinuation), condition)
		noop := noopConclusion(so.NoOp, noopConclusionFacts{
			mainJob: mainJobName, workflowID: data.WorkflowID, metadata: metadata,
			detection: IsDetectionJobEnabled(so), evals: c.hasEvalsJob(data), steering: isSteeringIssueEnabled(data.SafeOutputs),
		})
		addReport(noop, condition)
		detectionCondition := ""
		if isSteeringIssueEnabled(data.SafeOutputs) && hasAddCommentJob {
			detectionCondition = RenderCondition(BuildAnd(BuildFunctionCall("success"), buildConclusionCommentCondition(data.SafeOutputs)))
		}
		addReport(detection, detectionCondition)
		addReport(missingToolConclusion(so.MissingTool, metadata), condition)
		addReport(incompleteConclusion(so.ReportIncomplete, metadata), condition)

		messagesJSON := serializeConclusionMessagesJSON(data.SafeOutputs)
		job.steps.Append(generatedSteps(steeringTokenSteps))
		failure, err := c.buildAgentFailureStep(in, data, mainJobName, conclusionFailureInputs{
			messagesJSON: messagesJSON, steeringToken: steeringToken, hasAddCommentJob: hasAddCommentJob, memory: memory,
		})
		if err != nil {
			return nil, err
		}
		job.steps.Append(jobsteps.Generated(failure, nil))
		failedJobs, err := c.buildConclusionReportFailedJobsStep(in.markdownPath, data, mainJobName, hasAddCommentJob)
		if err != nil {
			return nil, err
		}
		if failedJobs != nil {
			job.steps.Append(jobsteps.Generated(failedJobs, nil))
		}
		if data.Triggers.ActivationFeedback.StatusComment.Started() {
			comment, err := c.buildConclusionStatusComment(data, mainJobName, conclusionCommentInputs{
				safeOutputJobNames: safeOutputJobNames, hasAddCommentJob: hasAddCommentJob, messagesJSON: messagesJSON,
				noopEnv: noop.commentEnv, detectionEnv: detection.commentEnv,
			})
			if err != nil {
				return nil, err
			}
			job.steps.Append(jobsteps.Generated(comment, nil))
		}
	}
	if step := c.buildConclusionSteeringIssueStep(data, mainJobName, steeringToken); step != nil {
		job.steps.Append(jobsteps.Generated(step, nil))
	}
	usage, err := c.buildConclusionUsageSteps(data, mainJobName)
	if err != nil {
		return nil, err
	}
	job.steps.Append(generatedSteps(usage))
	if c.compileState.features.admission {
		if err := validateAdmissionWorkflowHashes(data.Document); err != nil {
			return nil, err
		}
		step := conclusionAdmissionStep(c.getCachedActionPin("actions/github-script"), c.settings.executingWorkflowContext(data.Triggers.YAML), data.Document.FrontmatterHash+":"+data.Document.BodyHash)
		job.steps.Append(jobsteps.Generated(step, nil))
	}
	if c.settings.GetActionMode().IsScript() {
		job.steps.Append(jobsteps.Generated(generateScriptModeCleanupStep(data), nil))
	}
	for _, step := range c.jobRefs().buildReactionCleanupSteps(&job.appTokens, data.Triggers) {
		job.steps.Append(jobsteps.Generated(step, nil))
	}
	return job, nil
}

type conclusionCommentInputs struct {
	safeOutputJobNames    []string
	hasAddCommentJob      bool
	messagesJSON          string
	noopEnv, detectionEnv scriptEnv
}

func (c *compilation) buildConclusionStatusComment(data *WorkflowData, mainJobName string, inputs conclusionCommentInputs) (actions.Step, error) {
	var token string
	stepCondition := conclusionCommentStepCondition("always()", inputs.hasAddCommentJob)
	if data.SafeOutputs.AddComments != nil {
		token = data.SafeOutputs.AddComments.GitHubToken
	}

	envVars := c.buildConclusionScriptEnvVars(data, mainJobName, inputs)
	domains, err := c.addSafeOutputDomainEnvVars(data)
	if err != nil {
		return nil, err
	}
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:              "Update reaction comment with completion status",
		StepID:                "conclusion",
		MainJobName:           mainJobName,
		CustomEnvVars:         append(envVars, domains...),
		ProtectCustomEnvVars:  true,
		Script:                getNotifyCommentErrorScript(),
		ScriptFile:            "notify_comment_error.cjs",
		CustomToken:           token,
		FallbackToGitHubToken: true,
		StepCondition:         stepCondition,
	}), nil
}

func (c *compilation) buildConclusionUsageSteps(data *WorkflowData, mainJobName string) ([]actions.Step, error) {
	usageEnv, err := graderManifestEnv(&data.Graders, false)
	if err != nil {
		return nil, fmt.Errorf("cannot serialize grader configuration: %w", err)
	}
	safeJobNames := configuredUsageSafeJobNames(data)
	if len(safeJobNames) > 0 {
		namesJSON, err := json.Marshal(safeJobNames)
		if err != nil {
			return nil, fmt.Errorf("cannot serialize safe-job names: %w", err)
		}
		usageEnv.add("GH_AW_SAFE_JOB_NAMES", string(namesJSON))
		usageEnv.add("GH_AW_SAFE_JOB_RESULTS", buildUsageSafeJobResultsEnv(safeJobNames, data.SafeOutputs.Jobs))
	}
	usageEnv = append(usageEnv, buildUsageDetectionEnv(IsDetectionJobEnabled(data.SafeOutputs))...)
	usageEnv = append(usageEnv, buildUsageRuntimeInvocationEnv(mainJobName))
	if systemPromptMode(data.WorkflowPolicy.Features) != "" {
		usageEnv.add("GH_AW_RESOLVED_SYSTEM_PROMPT_MODE", systemPromptAgentMode)
	}
	prefix := artifactPrefixExprForDownstreamJob(data.Triggers.YAML)
	if !c.settings.ghesArtifactCompat {
		usageEnv.add("GH_AW_UAS_FILE_NAME", prefix+string(constants.UnifiedSessionArtifactName))
	}
	activity := buildUsageActivityGenerationStep(c.getActionPin, usageActivity{
		env:                  usageEnv,
		admission:            c.compileState.features.admission,
		daily:                data.DailyAICredits.GuardrailEnabled(),
		reuseJobDurations:    !isWorkQueueParticipant(data) && conclusionReportFailedJobsEnabled(data.SafeOutputs),
		structuralDiffs:      data.EffectiveTools().LSP.StructuralDiffs,
		crossRunFingerprints: data.StructuralDiffCrossRunFingerprints(),
	})
	steps := []actions.Step{buildUsageArtifactCollectionStep(mainJobName), activity}
	steps = append(steps, buildUsageArtifactUploadStepsForRun(prefix, usesExperimentsBroker(data.Experiments), c.getActionPin)...)
	if !c.settings.ghesArtifactCompat {
		steps = append(steps, buildUnifiedSessionArtifactUploadStep(prefix, c.getActionPin))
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
	return conclusionPermissions(data, true)
}

func conclusionPermissions(data *WorkflowData, reaction bool) *Permissions {
	conclusionPerms := safeoutputs.ComputePermissionsForSafeOutputs(conclusionOutputs(data.SafeOutputs))
	if reaction {
		addReactionCleanupJobPermissions(data.Triggers, conclusionPerms)
	}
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
		if conclusionDetectionMayCreateIssue(data.SafeOutputs) {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
		if isSteeringIssueEnabled(data.SafeOutputs) {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
		conclusionPerms.Set(PermissionIdToken, PermissionWrite)
		if reaction {
			addReactionCleanupJobPermissions(data.Triggers, conclusionPerms)
		}
		limitConclusionIssuePermissions(data, conclusionPerms)
		return conclusionPerms
	}
	conclusionPerms.Set(PermissionIdToken, PermissionWrite)
	if data.EffectiveTools().WorkQueue.Enabled() {
		if level, ok := conclusionPerms.Get(PermissionContents); !ok || level == PermissionNone {
			conclusionPerms.Set(PermissionContents, PermissionRead)
		}
	}
	// The agent-failure handler checks the PR state and agent job steps before
	// reporting a failed PR merge-ref checkout; Actions access is already granted above.
	if conclusionReportFailureAsIssueEnabled(data.SafeOutputs) && !addCommentHasKnownIssueTarget(data) {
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
	if conclusionMayCreateIssue(data.SafeOutputs) {
		if level, ok := conclusionPerms.Get(PermissionIssues); !ok || level != PermissionWrite {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
		if isSteeringIssueEnabled(data.SafeOutputs) {
			conclusionPerms.Set(PermissionIssues, PermissionWrite)
		}
	}
	limitConclusionIssuePermissions(data, conclusionPerms)
	return conclusionPerms
}

func limitConclusionIssuePermissions(data *WorkflowData, permissions *Permissions) {
	if !conclusionIssueReportingDisabled(data.SafeOutputs) {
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
	if !isWorkQueueParticipant(data) && conclusionReportFailureAsIssueEnabled(data.SafeOutputs) {
		if level, ok := permissions.Get(PermissionChecks); !ok || level == PermissionNone {
			permissions.Set(PermissionChecks, PermissionRead)
		}
	}
}

// conclusionReportFailedJobsEnabled returns true unless safe-outputs.report-failed-jobs is
// explicitly set to false. Defaults to true.
func conclusionReportFailedJobsEnabled(so *SafeOutputsConfig) bool {
	return !conclusionIssueReportingDisabled(so) && reportFailedJobsEnabled(so)
}

func reportFailedJobsEnabled(outputs *SafeOutputsConfig) bool {
	return outputs == nil || outputs.ReportFailedJobs == nil || !strings.EqualFold(strings.TrimSpace(outputs.ReportFailedJobs.String()), "false")
}

// conclusionReportFailureAsIssueEnabled returns true unless safe-outputs.report-failure-as-issue
// is explicitly set to false. Defaults to true.
func conclusionReportFailureAsIssueEnabled(so *SafeOutputsConfig) bool {
	if conclusionIssueReportingDisabled(so) {
		return false
	}
	if so == nil || so.ReportFailureAsIssue == nil {
		return true
	}
	return !strings.EqualFold(strings.TrimSpace(so.ReportFailureAsIssue.String()), "false")
}

// conclusionMissingToolCreateIssueEnabled returns true unless
// safe-outputs.missing-tool.create-issue is explicitly set to false.
func conclusionMissingToolCreateIssueEnabled(so *SafeOutputsConfig) bool {
	if conclusionIssueReportingDisabled(so) {
		return false
	}
	return so != nil && issueReportingCreateIssueEnabled(so.MissingTool)
}

func issueReportingCreateIssueEnabled(config *IssueReportingConfig) bool {
	return config != nil && (config.CreateIssue == nil || !strings.EqualFold(strings.TrimSpace(*config.CreateIssue), "false"))
}

func conclusionDetectionMayCreateIssue(so *SafeOutputsConfig) bool {
	if conclusionIssueReportingDisabled(so) {
		return false
	}
	return IsDetectionJobEnabled(so) && so.ThreatDetection.IsReportAsIssueEnabled()
}

// conclusionMayCreateIssue returns true if at least one conclusion-job mechanism can create or
// update an issue: report-failed-jobs, agent-failure reporting (report-failure-as-issue), noop
// reporting (noop.report-as-issue), detection runs, or missing-tool issue reporting. This mirrors the resolved
// configuration so that disabling every issue-creating path removes issues: write from the
// compiled conclusion job's permissions.
func conclusionMayCreateIssue(so *SafeOutputsConfig) bool {
	if conclusionIssueReportingDisabled(so) {
		return false
	}
	if conclusionReportFailedJobsEnabled(so) {
		return true
	}
	if conclusionReportFailureAsIssueEnabled(so) {
		return true
	}
	if so != nil && so.NoOp != nil && isNoOpReportAsIssueEnabled(so.NoOp.ReportAsIssue) {
		return true
	}
	if conclusionMissingToolCreateIssueEnabled(so) {
		return true
	}
	if conclusionDetectionMayCreateIssue(so) {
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
func buildUsageArtifactInputDownloadSteps(prefix string, hasEvals bool, experimentArtifactName string, pinAction func(string) string) []actions.Step {
	download := func(name, id, artifact, dir string) actions.Step {
		step := mergedArtifactDownload(name, artifact, dir, pinAction("actions/download-artifact"))
		step.ID = actions.StepID(id)
		step.If = actions.Context("always()")
		return step
	}
	steps := []actions.Step{download("Download Safe Outputs Items Manifest", "download-safe-outputs-manifest", prefix+constants.SafeOutputItemsArtifactName.String(), "/tmp/gh-aw/")}
	if experimentArtifactName != "" {
		steps = append(steps, download("Download experiment artifact", "download-experiment-artifact", experimentArtifactName, experimentsCacheDir+"/"))
	}
	if hasEvals {
		steps = append(steps, download("Download evals artifact", "download-evals-artifact", prefix+constants.EvalsArtifactName.String(), "/tmp/gh-aw/evals/"))
	}
	return steps
}

func buildUsageArtifactUploadStepsForRun(prefix string, broker bool, pinAction func(string) string) []actions.Step {
	paths := `/tmp/gh-aw/usage/aw_session.jsonl
/tmp/gh-aw/usage/aw_info.json
/tmp/gh-aw/usage/aw-info.jsonl
/tmp/gh-aw/usage/agent_usage.json
/tmp/gh-aw/usage/agent_usage.jsonl
/tmp/gh-aw/usage/detection_usage.jsonl
/tmp/gh-aw/usage/evals.jsonl
/tmp/gh-aw/usage/graders/grader_manifest.json
/tmp/gh-aw/usage/graders/grader_results.json
/tmp/gh-aw/usage/github_rate_limits.jsonl
/tmp/gh-aw/usage/agent/token_usage.jsonl
/tmp/gh-aw/usage/agent/model-routing.jsonl
/tmp/gh-aw/usage/agent/host-outcome.json
/tmp/gh-aw/usage/agent/execution.json
/tmp/gh-aw/usage/agent/harness_retry.json
/tmp/gh-aw/usage/agent/durable-session.jsonl
/tmp/gh-aw/usage/detection/token_usage.jsonl
/tmp/gh-aw/usage/detection/execution.json
/tmp/gh-aw/usage/detection/harness_retry.json
/tmp/gh-aw/usage/detection/detection_result.json
/tmp/gh-aw/usage/evals/token_usage.jsonl
/tmp/gh-aw/usage/evals/execution.json
/tmp/gh-aw/usage/evals/evals_status.json
/tmp/gh-aw/usage/experiment/state.jsonl
/tmp/gh-aw/usage/experiment/state.json
/tmp/gh-aw/usage/experiment/assignments.json
/tmp/gh-aw/usage/activity/summary.json
`
	if broker {
		paths += "/tmp/gh-aw/usage/activity/experiment-results.json\n"
	}
	pin := pinAction("actions/upload-artifact")
	upload := func(name, id, condition string) actions.ActionStep {
		step := actions.ActionStep{Uses: pin}
		step.Name = name
		step.ID = actions.StepID(id)
		step.If = actions.Context(condition)
		step.ContinueOnError = actions.Boolean(true)
		step.SetWith("name", actions.Literal(prefix+"usage"))
		step.SetWith("path", actions.Literal(paths))
		step.SetWith("if-no-files-found", actions.Literal("ignore"))
		return step
	}
	// A transient upload failure would block the daily AI Credits guardrail.
	const failed = "always() && steps.upload-usage-artifact.outcome == 'failure'"
	retry := upload("Retry upload usage artifact", "upload-usage-artifact-retry", failed)
	retry.SetWith("overwrite", actions.Boolean(true))
	return []actions.Step{
		upload("Upload usage artifact", "upload-usage-artifact", "always()"),
		actions.RunStep{StepOptions: actions.StepOptions{Name: "Wait before retrying usage artifact upload", If: actions.Context(failed)}, Run: "sleep 10"},
		retry,
	}
}

func buildUnifiedSessionArtifactUploadStep(prefix string, pinAction func(string) string) actions.ActionStep {
	step := actions.ActionStep{Uses: pinAction("actions/upload-artifact")}
	step.Name = "Upload unified agentic session artifact"
	step.If = actions.Context("always() && steps.generate_usage.outputs.uas_path != ''")
	step.ContinueOnError = actions.Boolean(true)
	step.SetWith("name", actions.Literal(prefix+string(constants.UnifiedSessionArtifactName)))
	step.SetWith("path", actions.Literal("${{ steps.generate_usage.outputs.uas_path }}"))
	step.SetWith("archive", actions.Boolean(false))
	step.SetWith("if-no-files-found", actions.Literal("error"))
	step.SetWith("overwrite", actions.Boolean(true))
	return step
}

func buildUsageRuntimeInvocationEnv(mainJobName string) scriptVar {
	return scriptVar{"GH_AW_AWF_RUNTIME_INVOCATION_ID", "${{ needs." + mainJobName + ".outputs.awf_agent_runtime_invocation_id }}"}
}

func buildUsageArtifactCollectionStep(mainJobName string) actions.RunStep {
	step := actions.RunStep{Run: `bash "` + SetupActionDestinationShell + `/collect_usage_artifact_files.sh"`}
	step.Name = "Collect usage artifact files"
	step.If = actions.Context("always()")
	step.ContinueOnError = actions.Boolean(true)
	runtime := buildUsageRuntimeInvocationEnv(mainJobName)
	step.SetEnv(runtime.key, actions.Literal(runtime.value))
	return step
}

func buildUsageDetectionEnv(hasDetection bool) scriptEnv {
	if !hasDetection {
		return nil
	}
	return scriptEnv{
		{"GH_AW_DETECTION_JOB_RESULT", "${{ needs.detection.result }}"},
		{"GH_AW_DETECTION_CONCLUSION", "${{ needs.detection.outputs.detection_conclusion }}"},
		{"GH_AW_DETECTION_REASON", "${{ needs.detection.outputs.detection_reason }}"},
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
	return "{" + strings.Join(results, ",") + "}"
}

type usageActivity struct {
	env                                   scriptEnv
	admission, daily, reuseJobDurations   bool
	structuralDiffs, crossRunFingerprints bool
}

func buildUsageActivityGenerationStep(pinAction func(string) string, cfg usageActivity) actions.ActionStep {
	step := actions.ActionStep{Uses: pinAction("actions/github-script")}
	step.Name = "Generate usage activity summary and unified session"
	step.ID = "generate_usage"
	step.If = actions.Context("always() && steps.clear_azure_broker_evidence.outcome == 'success'")
	step.ContinueOnError = actions.Boolean(true)
	if cfg.admission {
		step.SetEnv("GH_AW_ADMISSION_RESULT", actions.Literal("${{ needs.activation.outputs.admission-result }}"))
		step.SetEnv("GH_AW_ADMISSION_MAX_AI_CREDITS", actions.Literal("${{ needs.activation.outputs.admission-max-ai-credits }}"))
		step.SetEnv("GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION", actions.Literal("${{ needs.activation.outputs.admission-max-ai-credits-threat-detection }}"))
		step.SetEnv("GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS", actions.Literal("${{ needs.activation.outputs.admission-max-ai-credits-evals }}"))
	}
	for _, entry := range cfg.env {
		step.SetEnv(entry.key, actions.Literal(entry.value))
	}
	if cfg.reuseJobDurations {
		step.SetEnv("GH_AW_JOB_DURATIONS", actions.Literal("${{ steps.report_failed_jobs.outputs.job_durations }}"))
	}
	if cfg.daily {
		step.SetEnv("GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS", actions.Literal("${{ needs.activation.outputs.daily_ai_credits_guardrail_status }}"))
		step.SetEnv("GH_AW_DAILY_AI_CREDITS_EXCEEDED", actions.Literal("${{ needs.activation.outputs.daily_ai_credits_exceeded }}"))
		step.SetEnv("GH_AW_DAILY_AI_CREDITS_TOTAL", actions.Literal("${{ needs.activation.outputs.daily_ai_credits_total }}"))
		step.SetEnv("GH_AW_DAILY_AI_CREDITS_ESTIMATED", actions.Literal("${{ needs.activation.outputs.daily_ai_credits_estimated }}"))
		step.SetEnv("GH_AW_DAILY_AI_CREDITS_THRESHOLD", actions.Literal("${{ needs.activation.outputs.daily_ai_credits_threshold }}"))
	}
	args := ""
	if cfg.structuralDiffs {
		step.SetEnv("GH_AW_STRUCTURAL_DIFFS_DIRECTORY", actions.Literal("${{ steps.download-structural-diffs.outcome == 'success' && steps.prepare-structural-diff-download.outputs.directory || '' }}"))
		crossRunOption := ""
		if cfg.crossRunFingerprints {
			crossRunOption = ", crossRunFingerprints: true"
		}
		args = "{ structuralDiffs: { directory: process.env.GH_AW_STRUCTURAL_DIFFS_DIRECTORY" + crossRunOption + " } }"
	}
	script := workflowyaml.GitHubScriptSetupBody(false) +
		"const { main } = require('" + SetupActionDestination + "/generate_usage_artifacts.cjs');\nawait main(" + args + ");\n"
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step
}

// isGroupConcurrencyQueueEnabled reports whether compiler-generated concurrency groups
// should include queue: max. The feature is enabled by default and can be disabled
// with features.group-concurrency-queue: false.
func isGroupConcurrencyQueueEnabled(features map[string]any) bool {
	for key, value := range features {
		if strings.EqualFold(key, string(constants.GroupConcurrencyQueueFeatureFlag)) {
			return parseGroupConcurrencyQueueFeatureValue(value)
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
