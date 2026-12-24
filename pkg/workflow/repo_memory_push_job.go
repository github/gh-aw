package workflow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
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
	steps := append(setup.steps, buildPushRepoMemoryDownloadSteps(refs.References, stores, upstream.prefix, upstream.idMap)...)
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
		steps = append(steps, buildSinglePushRepoMemoryStep(refs.References, memory, setup.hasRef, upstream.idMap, ledger.writer))
	}

	// No job-level concurrency group is set here on purpose. GitHub Actions keeps at
	// most one running and one pending job per concurrency group: when more than two
	// runs sharing a memory branch finish close together, every additional pending job
	// is cancelled and its memory writes are silently lost. Instead of serialising the
	// pushes, the push script converges optimistically: createCommitOnBranch is a
	// compare-and-swap on the expected head OID, and a rejected push re-reads the remote
	// head, rebases with a JSONL merge=union policy and retries with exponential backoff.

	return &Job{
		appTokens:      tokens,
		Name:           pushRepoMemoryJobName,
		DisplayName:    "",
		RunsOn:         placement.runsOn,
		Environment:    environment,
		If:             upstream.condition,
		Permissions:    permissions,
		TimeoutMinutes: pushRepoMemoryTimeoutMinutes,
		Needs:          upstream.needs,
		steps:          jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: setup.finish(refs.References, steps)}),
		setup:          setup.requirements,
		Outputs:        buildPushRepoMemoryOutputs(stores),
	}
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
	steps := setup.steps
	var checkoutStep strings.Builder
	checkoutStep.WriteString("      - name: Checkout repository\n")
	fmt.Fprintf(&checkoutStep, "        uses: %s\n", c.getActionPin("actions/checkout")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	checkoutStep.WriteString("        with:\n")
	checkoutStep.WriteString("          persist-credentials: false\n")
	checkoutStep.WriteString("          sparse-checkout: .\n")
	steps = append(steps, checkoutStep.String())
	setup.steps = steps
	setup.slots = append(setup.slots, generatedAt(len(steps), gitConfigurationStep(trialPolicy{}, checkout.Resolved{})))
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
func buildPushRepoMemoryDownloadSteps(refs actionrefs.References, stores []RepoMemoryEntry, repoMemoryPrefix string, hasConsolidatedSafeOutputsJob bool) []string {

	var steps []string
	if hasConsolidatedSafeOutputsJob {
		steps = append(steps,
			"      - name: Download safe-output temporary ID map\n",
			fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/download-artifact")),
			"        continue-on-error: true\n",
			"        with:\n",
			fmt.Sprintf("          name: %s%s\n", repoMemoryPrefix, constants.SafeOutputItemsArtifactName),
			"          path: /tmp/gh-aw/safe-outputs-items\n",
		)
	}
	for _, memory := range stores {
		sanitizedID := SanitizeWorkflowIDForCacheKey(memory.ID)
		var step strings.Builder
		if memory.Wiki {
			fmt.Fprintf(&step, "      - name: Download wiki-memory artifact (%s)\n", memory.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		} else {
			fmt.Fprintf(&step, "      - name: Download repo-memory artifact (%s)\n", memory.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
		fmt.Fprintf(&step, "        if: %s\n", repoMemoryUploadNotEmpty(memory.ID))           //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		fmt.Fprintf(&step, "        uses: %s\n", refs.StrictPin("actions/download-artifact")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		step.WriteString("        continue-on-error: true\n")
		step.WriteString("        with:\n")
		fmt.Fprintf(&step, "          name: %srepo-memory-%s\n", repoMemoryPrefix, sanitizedID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		fmt.Fprintf(&step, "          path: /tmp/gh-aw/repo-memory/%s\n", memory.ID)            //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		steps = append(steps, step.String())
	}
	return steps
}

func repoMemoryUploadNotEmpty(memoryID string) string {
	return fmt.Sprintf("needs.%s.outputs.%s != 'true'", constants.AgentJobName, repoMemoryEmptyUploadOutput(memoryID))
}

// buildSinglePushRepoMemoryStep builds a single push-repo-memory step for one memory entry.
func buildSinglePushRepoMemoryStep(refs actionrefs.References, memory RepoMemoryEntry, useRequire, hasConsolidatedSafeOutputsJob bool, writer string) string {
	targetRepo := repoMemoryTargetRepo(memory, PermissionWrite)
	artifactDir := constants.TmpRepoMemoryDir + memory.ID
	fileGlobFilter := ""
	if len(memory.FileGlob) > 0 {
		fileGlobFilter = strings.Join(memory.FileGlob, " ")
	}
	var step strings.Builder
	if memory.Wiki {
		fmt.Fprintf(&step, "      - name: Push wiki-memory changes (%s)\n", memory.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	} else {
		fmt.Fprintf(&step, "      - name: Push repo-memory changes (%s)\n", memory.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	fmt.Fprintf(&step, "        id: push_repo_memory_%s\n", memory.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	condition := "always()"
	if targetCondition := repoMemoryAppTargetCondition(memory, PermissionWrite); targetCondition != "" {
		condition = combineGitHubIfExpressions(condition, targetCondition)
	}
	// The trusted daily AIC ledger can add files downstream of the agent upload.
	if memory.ID != writer {
		condition = combineGitHubIfExpressions(condition, repoMemoryUploadNotEmpty(memory.ID))
	}
	fmt.Fprintf(&step, "        if: %s\n", condition)                           //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "        uses: %s\n", refs.Pin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	step.WriteString("        env:\n")
	step.WriteString(buildRepoMemoryGitHubEnv(hasConsolidatedSafeOutputsJob, memory))
	fmt.Fprintf(&step, "          ARTIFACT_DIR: %s\n", artifactDir)      //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          MEMORY_ID: %s\n", memory.ID)           //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          TARGET_REPO: %s\n", targetRepo)        //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          BRANCH_NAME: %s\n", memory.BranchName) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	if writer != "" && writer == memory.ID {
		step.WriteString("          GH_AW_DAILY_AIC_REPO_MEMORY_WRITER: ${{ steps.daily-aic-repo-memory-reset.outcome == 'success' }}\n")
	}
	if memory.Wiki || (memory.GitHubAppForWrite() != nil && memory.TargetRepo != "") {
		fmt.Fprintf(&step, "          REPO_MEMORY_ALLOWED_REPOS: %s\n", targetRepo) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	fmt.Fprintf(&step, "          MAX_FILE_SIZE: %d\n", memory.MaxFileSize)     //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          MAX_FILE_COUNT: %d\n", memory.MaxFileCount)   //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          MAX_PATCH_SIZE: %d\n", memory.MaxPatchSize)   //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	allowedExtsJSON, _ := json.Marshal(memory.AllowedExtensions)                //nolint:jsonmarshalignoredeerror // marshaling a string slice cannot fail
	fmt.Fprintf(&step, "          ALLOWED_EXTENSIONS: '%s'\n", allowedExtsJSON) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	if fileGlobFilter != "" {
		fmt.Fprintf(&step, "          FILE_GLOB_FILTER: \"%s\"\n", fileGlobFilter) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	if memory.FormatJSON {
		step.WriteString("          FORMAT_JSON: 'true'\n")
	}
	appendMemoryValidationEnvironment(&step, memory.Validation)
	appendRepoMemoryLedgerLimitsEnv(&step, memory.Ledger)
	step.WriteString("        with:\n")
	if memory.GitHubAppForWrite() != nil {
		fmt.Fprintf(&step, "          github-token: %s\n", repoMemoryAppToken(memory, PermissionWrite)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	step.WriteString("          script: |\n")
	step.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	step.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	if useRequire {
		step.WriteString("            const { main } = require('" + SetupActionDestination + "/push_repo_memory.cjs');\n")
		step.WriteString("            await main();\n")
	} else {
		for _, line := range FormatJavaScriptForYAML("const { main } = require('${{ runner.temp }}/gh-aw/actions/push_repo_memory.cjs'); await main();") {
			step.WriteString(line)
		}
	}
	return step.String()
}

func appendRepoMemoryLedgerLimitsEnv(step *strings.Builder, ledger *RepoMemoryLedgerConfig) {
	if ledger != nil {
		if ledger.MaxSegmentKB > 0 {
			fmt.Fprintf(step, "          GH_AW_LEDGER_MAX_SEGMENT_KB: %d\n", ledger.MaxSegmentKB) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
		if ledger.MaxRecordKB > 0 {
			fmt.Fprintf(step, "          GH_AW_LEDGER_MAX_RECORD_KB: %d\n", ledger.MaxRecordKB) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
		if ledger.MaxPatchKB > 0 {
			fmt.Fprintf(step, "          GH_AW_LEDGER_MAX_PATCH_KB: %d\n", ledger.MaxPatchKB) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
}

func buildRepoMemoryGitHubEnv(hasConsolidatedSafeOutputsJob bool, memory RepoMemoryEntry) string {
	token := "${{ github.token }}"
	if memory.GitHubAppForWrite() != nil {
		token = repoMemoryAppToken(memory, PermissionWrite)
	}
	env := fmt.Sprintf("          GH_TOKEN: %s\n", token) +
		"          GITHUB_RUN_ID: ${{ github.run_id }}\n" +
		"          GITHUB_SERVER_URL: ${{ github.server_url }}\n" +
		fmt.Sprintf("          REPO_MEMORY_BASE_COMMIT: ${{ needs.%s.outputs.%s }}\n", constants.AgentJobName, repoMemoryBaseCommitOutput(memory.ID))
	if memory.Validation != nil && memory.Validation.Script != "" {
		env += fmt.Sprintf("          GH_AW_MEMORY_SOURCE_JOB_RESULT: ${{ needs.%s.result }}\n", constants.AgentJobName)
	}
	if hasConsolidatedSafeOutputsJob {
		env += "          GH_AW_TEMPORARY_ID_MAP_FILE: /tmp/gh-aw/safe-outputs-items/" + constants.TemporaryIdMapFilename.String() + "\n"
	}
	return env
}

// buildPushRepoMemoryJobCondition computes the job condition and needs list.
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
