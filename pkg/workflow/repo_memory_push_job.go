package workflow

import (
	"fmt"
	"strconv"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// pushRepoMemoryTimeoutMinutes bounds the retry loop (about two minutes of
// capped jittered backoff) plus git/network overhead.
const pushRepoMemoryTimeoutMinutes = 10

// assemblePushRepoMemoryJob creates a job that downloads repo-memory artifacts and pushes them to git branches
// This job runs after the agent job completes, unless agent success is required and it fails.
// If threat detection is enabled, only runs if no threats were detected
func (c *compilation) assemblePushRepoMemoryJob(jobs *JobManager, data *WorkflowData, threatDetectionEnabled bool) (*Job, error) {
	if data.EffectiveTools().Memory.Repo == nil || len(data.EffectiveTools().Memory.Repo.Memories) == 0 {
		return nil, nil
	}

	repoMemoryLog.Printf("Building push_repo_memory job for %d memories (threatDetectionEnabled=%v)", len(data.EffectiveTools().Memory.Repo.Memories), threatDetectionEnabled)

	setup := c.prepareStateCheckout(data, pushRepoMemoryJobName)
	_, hasConsolidatedSafeOutputsJob := jobs.GetJob(string(constants.SafeOutputsJobName))
	hasEvals := data.Evals.HasEvals()
	jobCondition, jobNeeds := buildPushRepoMemoryJobCondition(threatDetectionEnabled, data.SafeOutputs)
	if hasConsolidatedSafeOutputsJob {
		jobNeeds = append(jobNeeds, string(constants.SafeOutputsJobName))
	}
	if hasEvals {
		jobNeeds = append(jobNeeds, string(constants.EvalsJobName))
	}

	upstream := memoryUpstream{condition: jobCondition, needs: jobNeeds, idMap: hasConsolidatedSafeOutputsJob, prefix: artifactPrefixExprForAgentDownstreamJob(data)}
	refs := c.jobRefs()
	var ledger dailyAICLedger
	if entry, ok := dailyAICRepoMemoryEntry(data); ok {
		ledger = prepareDailyAICLedger(refs, entry, data.WorkflowID, dailyAICLimitPtr(data), usageArtifacts{
			prefix: artifactPrefixExprForDownstreamJob(data), detection: IsDetectionJobEnabled(data.SafeOutputs), evals: hasEvals,
		})
	}
	placement := stateJobPlacement{runsOn: c.formatFrameworkJobRunsOn(data), environment: c.indentYAMLLines(data.Environment, "    ")}
	return buildPushRepoMemoryJob(refs, data.EffectiveTools().Memory.Repo.Memories, setup, placement, upstream, ledger), nil
}

type stateJobPlacement struct {
	runsOn, environment string
}

type memoryUpstream struct {
	condition, prefix string
	needs             []string
	idMap             bool
}

func buildPushRepoMemoryJob(refs jobActionRefs, stores []RepoMemoryEntry, setup stateJobSetup, placement stateJobPlacement, upstream memoryUpstream, ledger dailyAICLedger) *Job {
	steps := setup.steps
	setup.slots = append(setup.slots, generatedAt(len(steps), buildPushRepoMemoryDownloadSteps(refs.References, stores, upstream.prefix, upstream.idMap)...))
	if len(ledger.downloads.Steps) != 0 {
		ledger.downloads.Before += len(steps)
		setup.slots = append(setup.slots, ledger.downloads)
	}
	steps = append(steps, ledger.steps...)
	tokens := ledger.tokens
	permissions := tokenperms.NewContentsRead()
	environment := ""
	for _, memory := range stores {
		if memory.GitHubAppForRead() != nil || memory.GitHubAppForWrite() != nil {
			environment = placement.environment
		}
		app := memory.GitHubAppForWrite()
		if app != nil {
			mint, origins := repoMemoryMint(memory, PermissionWrite, pushRepoMemoryJobName, refs.federatedPin)
			tokens.merge(origins)
			setup.slots = append(setup.slots, jobsteps.Slot{Before: len(steps), Steps: mint})
		}
		if app == nil || app.IgnoreIfMissing {
			permissions = tokenperms.NewContentsWrite()
		}
		setup.slots = append(setup.slots, generatedAt(len(steps), buildSinglePushRepoMemoryStep(refs.References, memory, setup.hasRef, upstream.idMap, ledger.writer)))
	}

	// No job-level concurrency group is set here on purpose. GitHub Actions keeps at
	// most one running and one pending job per concurrency group: when more than two
	// runs sharing a memory branch finish close together, every additional pending job
	// is cancelled and its memory writes are silently lost. Instead of serialising the
	// pushes, the push script converges optimistically: createCommitOnBranch is a
	// compare-and-swap on the expected head OID, and a rejected push re-reads the remote
	// head, rebases with a JSONL merge=union policy and retries with exponential backoff.

	job := &Job{
		appTokens:      tokens,
		Name:           pushRepoMemoryJobName,
		DisplayName:    "",
		RunsOn:         placement.runsOn,
		Environment:    environment,
		If:             upstream.condition,
		Permissions:    permissions,
		TimeoutMinutes: pushRepoMemoryTimeoutMinutes,
		Needs:          upstream.needs,
		Outputs:        buildPushRepoMemoryOutputs(stores),
	}
	setup.steps = steps
	setup.stepSlots = setup.finish(refs.References, steps)
	job.addSetup(setup.setupResult)
	return job
}

func statePushScript(refs actionrefs.References, name string, id actions.StepID, file string) actions.ActionStep {
	step := activationScript(refs.Pin("actions/github-script"), name, id, file, "")
	step.If = actions.Context("always()")
	step.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
	step.SetEnv("GITHUB_RUN_ID", actions.Literal("${{ github.run_id }}"))
	step.SetEnv("GITHUB_SERVER_URL", actions.Literal("${{ github.server_url }}"))
	return step
}

type stateJobSetup struct {
	cleanup actions.Step
	setupResult
	hasRef, dev bool
	slots       []jobsteps.Slot
}

func (c *compilation) prepareStateSetup(data *WorkflowData, job string) stateJobSetup {
	result := c.workflowSetup(c.engines, data, jobSetup{jobName: job, traceFrom: constants.ActivationJobName})
	return stateJobSetup{setupResult: result, hasRef: len(result.stepSlots) > 0, dev: c.settings.GetActionMode().IsDev()}
}

func (c *compilation) prepareStateCheckout(data *WorkflowData, job string) stateJobSetup {
	setup := c.prepareStateSetup(data, job)
	setup.slots = setup.preStepSlots()
	step := actions.ActionStep{Uses: c.getActionPin("actions/checkout")}
	step.Name = "Checkout repository"
	step.SetWith("persist-credentials", actions.Boolean(false))
	step.SetWith("sparse-checkout", actions.Literal("."))
	setup.slots = append(setup.slots, generatedAt(len(setup.steps), step, gitConfigurationStep(trialPolicy{}, checkout.Resolved{})))
	return setup
}

func (s stateJobSetup) finish(refs actionrefs.References, steps []string) []jobsteps.Slot {
	slots := s.slots
	if s.dev {
		slots = append(slots, generatedAt(len(steps), restoreActionsSetupStep(refs.StrictPin("actions/checkout"))))
	}
	return slots
}

// buildPushRepoMemoryDownloadSteps builds download-artifact steps for all memory entries.
func buildPushRepoMemoryDownloadSteps(refs actionrefs.References, stores []RepoMemoryEntry, prefix string, idMap bool) []actions.Step {
	var steps []actions.Step
	if idMap {
		steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{StepName: "Download safe-output temporary ID map", ArtifactName: prefix + string(constants.SafeOutputItemsArtifactName), DownloadPath: "/tmp/gh-aw/safe-outputs-items"}, refs.StrictPin)...)
	}
	for _, memory := range stores {
		steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
			StepName:     fmt.Sprintf("Download %s artifact (%s)", repoMemoryLabel(memory), memory.ID),
			IfCondition:  repoMemoryUploadNotEmpty(memory.ID),
			ArtifactName: prefix + "repo-memory-" + SanitizeWorkflowIDForCacheKey(memory.ID),
			DownloadPath: constants.TmpRepoMemoryDir + memory.ID,
		}, refs.StrictPin)...)
	}
	return steps
}

func repoMemoryUploadNotEmpty(memoryID string) string {
	return fmt.Sprintf("needs.%s.outputs.%s != 'true'", constants.AgentJobName, repoMemoryEmptyUploadOutput(memoryID))
}

// buildSinglePushRepoMemoryStep builds a single push-repo-memory step for one memory entry.
func buildSinglePushRepoMemoryStep(refs actionrefs.References, memory RepoMemoryEntry, useRequire, hasConsolidatedSafeOutputsJob bool, writer string) actions.ActionStep {
	targetRepo := repoMemoryTargetRepo(memory, PermissionWrite)
	step := actions.ActionStep{Uses: refs.Pin("actions/github-script")}
	step.Name = fmt.Sprintf("Push %s changes (%s)", repoMemoryLabel(memory), memory.ID)
	step.ID = actions.StepID("push_repo_memory_" + memory.ID)
	condition := "always()"
	if targetCondition := repoMemoryAppTargetCondition(memory, PermissionWrite); targetCondition != "" {
		condition = combineGitHubIfExpressions(condition, targetCondition)
	}
	// The trusted daily AIC ledger can add files downstream of the agent upload.
	if memory.ID != writer {
		condition = combineGitHubIfExpressions(condition, repoMemoryUploadNotEmpty(memory.ID))
	}
	step.If = actions.Context(conditions.StripExpressionWrapper(condition))
	token := "${{ github.token }}"
	if memory.GitHubAppForWrite() != nil {
		token = repoMemoryAppToken(memory, PermissionWrite)
		step.SetWith("github-token", actions.Literal(token))
	}
	step.SetEnv("GH_TOKEN", actions.Literal(token))
	step.SetEnv("GITHUB_RUN_ID", actions.Context("github.run_id"))
	step.SetEnv("GITHUB_SERVER_URL", actions.Context("github.server_url"))
	step.SetEnv("REPO_MEMORY_BASE_COMMIT", actions.Context(fmt.Sprintf("needs.%s.outputs.%s", constants.AgentJobName, repoMemoryBaseCommitOutput(memory.ID))))
	if memory.Validation != nil && memory.Validation.Script != "" {
		step.SetEnv("GH_AW_MEMORY_SOURCE_JOB_RESULT", actions.Context(fmt.Sprintf("needs.%s.result", constants.AgentJobName)))
	}
	if hasConsolidatedSafeOutputsJob {
		step.SetEnv("GH_AW_TEMPORARY_ID_MAP_FILE", actions.Literal("/tmp/gh-aw/safe-outputs-items/"+constants.TemporaryIdMapFilename.String()))
	}
	step.SetEnv("ARTIFACT_DIR", actions.Literal(constants.TmpRepoMemoryDir+memory.ID))
	step.SetEnv("MEMORY_ID", actions.Literal(memory.ID))
	step.SetEnv("TARGET_REPO", actions.Literal(targetRepo))
	step.SetEnv("BRANCH_NAME", actions.Literal(memory.BranchName))
	if writer != "" && writer == memory.ID {
		step.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_WRITER", actions.Context("steps.daily-aic-repo-memory-reset.outcome == 'success'"))
	}
	if memory.Wiki || (memory.GitHubAppForWrite() != nil && memory.TargetRepo != "") {
		step.SetEnv("REPO_MEMORY_ALLOWED_REPOS", actions.Literal(targetRepo))
	}
	step.SetEnv("MAX_FILE_SIZE", actions.Literal(strconv.Itoa(memory.MaxFileSize)))
	step.SetEnv("MAX_FILE_COUNT", actions.Literal(strconv.Itoa(memory.MaxFileCount)))
	step.SetEnv("MAX_PATCH_SIZE", actions.Literal(strconv.Itoa(memory.MaxPatchSize)))
	setRepoMemoryFilters(&step, memory)
	if memory.FormatJSON {
		step.SetEnv("FORMAT_JSON", actions.Literal("true"))
	}
	setMemoryValidationEnv(&step, memory.Validation)
	if ledger := memory.Ledger; ledger != nil {
		if ledger.MaxSegmentKB > 0 {
			step.SetEnv("GH_AW_LEDGER_MAX_SEGMENT_KB", actions.Literal(strconv.Itoa(ledger.MaxSegmentKB)))
		}
		if ledger.MaxRecordKB > 0 {
			step.SetEnv("GH_AW_LEDGER_MAX_RECORD_KB", actions.Literal(strconv.Itoa(ledger.MaxRecordKB)))
		}
		if ledger.MaxPatchKB > 0 {
			step.SetEnv("GH_AW_LEDGER_MAX_PATCH_KB", actions.Literal(strconv.Itoa(ledger.MaxPatchKB)))
		}
	}
	separator := " "
	if useRequire {
		separator = "\n"
	}
	script := workflowyaml.GitHubScriptSetupBody(false) + "const { main } = require('" + SetupActionDestination + "/push_repo_memory.cjs');" + separator + "await main();\n"
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step
}

func buildPushRepoMemoryJobCondition(threatDetectionEnabled bool, safeOutputs *SafeOutputsConfig) (string, []string) {
	agentCompleted := BuildNotEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.AgentJobName)),
		BuildStringLiteral("skipped"),
	)
	notCancelled := &conditions.NotNode{Child: BuildFunctionCall("cancelled")}
	jobNeeds := []string{string(constants.AgentJobName), string(constants.ActivationJobName)}
	var jobCondition conditions.ConditionNode
	if threatDetectionEnabled {
		jobCondition = BuildAnd(BuildAnd(BuildAnd(BuildFunctionCall("always"), notCancelled), buildDetectionPassedCondition()), agentCompleted)
		jobNeeds = append(jobNeeds, string(constants.DetectionJobName))
	} else {
		// Without a detection job, only cancellation prevents this cleanup job from running.
		jobCondition = BuildAnd(BuildFunctionCall("always"), notCancelled)
	}
	return RenderCondition(requireSafeOutputsAgentSuccess(jobCondition, safeOutputs)), jobNeeds
}

// buildPushRepoMemoryOutputs builds the persistence and validation outputs from all memory steps.
func buildPushRepoMemoryOutputs(memories []RepoMemoryEntry) map[string]string {
	outputs := make(map[string]string)
	for _, memory := range memories {
		stepID := "push_repo_memory_" + memory.ID
		outputs["save_status_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outputs.save_status }}", stepID)
		outputs["save_outcome_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outcome }}", stepID)
		outputs["save_branch_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outputs.save_branch }}", stepID)
		outputs["save_commit_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outputs.save_commit }}", stepID)
		outputs["validation_failed_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outputs.validation_failed }}", stepID)
		outputs["validation_error_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outputs.validation_error }}", stepID)
		outputs["patch_size_exceeded_"+memory.ID] = fmt.Sprintf("${{ steps.%s.outputs.patch_size_exceeded }}", stepID)
	}
	return outputs
}
