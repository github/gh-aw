package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// stepNameLinePrefix matches the canonical YAML line emitted by this compiler for
// step starts in the job (6-space indent + "- name: ").
const stepNameLinePrefix = "      - name: "

// buildPreambleTokenSteps builds GitHub App token minting steps that must be inserted before
// checkout and safe-output handler steps. It also mutates outputs to track minting failures.
func (c *compilation) buildPreambleTokenSteps(appTokens *appTokenOrigins, data *WorkflowData, outputs map[string]string) []actions.Step {
	var preambleTokenSteps []actions.Step
	if usesTokenBrokerSafeOutputs(data) {
		preambleTokenSteps = append(preambleTokenSteps, c.jobRefs().buildGitHubBrokerTokenStep("safe-outputs-app-token")...)
	}
	if data.SafeOutputs.GitHubApp != nil {
		appPermissions := safeoutputs.PermissionsForTarget(data.SafeOutputs, true)
		if !globalAppTokenNeededForPermissions(appPermissions) {
			// No enabled handler (e.g. a connector-only configuration) consumes GitHub
			// permissions from this global app, so skip minting an unrelated
			// installation token purely because a top-level github-app was
			// configured or auto-copied via applyTopLevelGitHubAppFallbacks.
			safeOutputsPermissionsLog.Print("No GitHub-backed safe output handler enabled; skipping global GitHub App token minting")
		} else {
			addPRLifecycleReadPermission(data, appPermissions)
			outputs["app_token_minting_failed"] = "${{ steps.safe-outputs-app-token.outcome == 'failure' }}"
			var appTokenFallbackRepo string
			if hasWorkflowCallTrigger(data.Triggers.YAML) {
				appTokenFallbackRepo = activationTargetRepoNameExpr
			}
			preambleTokenSteps = append(preambleTokenSteps, c.jobRefs().buildGitHubAppTokenMintStepForRepository(appTokens,
				"safe_outputs",
				data.SafeOutputs.GitHubApp,
				appPermissions,
				appTokenFallbackRepo,
				inferSingleCheckoutRepositoryForGitHubAppOwner(data),
			)...)
		}
	}
	if headApp := getSafeOutputsHeadApp(data.SafeOutputs); headApp != nil {
		headRepoSlug := getSafeOutputsHeadRepoSlug(data.SafeOutputs)
		preambleTokenSteps = append(preambleTokenSteps, c.jobRefs().buildGitHubAppTokenMintStepForJob(appTokens,
			"safe_outputs",
			headApp,
			permissions.NewContentsWritePRWrite(),
			headRepoNameFromSlug(headRepoSlug),
			headRepoSlug,
			"Generate GitHub App head token",
			"safe-outputs-head-app-token",
		)...)
	}
	if pr := data.SafeOutputs.CreatePullRequests; pr != nil && pr.Review != nil && pr.Review.GitHubApp != nil {
		repoSlug := pr.TargetRepoSlug
		repoName := headRepoNameFromSlug(repoSlug)
		// Review-only authentication failures must not prevent PR creation.
		preambleTokenSteps = append(preambleTokenSteps, c.jobRefs().mint(appTokens,
			"safe_outputs",
			pr.Review.GitHubApp,
			permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionPullRequests: PermissionWrite}),
			appTokenMintOptions{
				name: "Generate GitHub App caution review token", id: "create-pull-request-review-app-token",
				fallbackRepoExpr: repoName, ownerSourceRepository: repoSlug,
				optionalOwner: true, optionalMint: true,
			},
		)...)
	}
	return preambleTokenSteps
}

// appendFinalSafeOutputSteps appends the manifest upload, dev-mode restore, and script-mode
// cleanup steps that must come after all safe-output handler steps.
func (c *compilation) appendFinalSafeOutputSteps(order *StepOrderTracker, data *WorkflowData, job *Job, agentArtifactPrefix string) {
	var steps []string
	hasMasks := false
	isStaged := c.settings.trialMode || safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged)
	hasMergeDecisions := data.SafeOutputs.MergePullRequest != nil
	if !isStaged || hasMergeDecisions {
		claimArtifacts := isWorkQueueWorker(data)
		if claimArtifacts || hasMergeDecisions {
			var redaction strings.Builder
			sources := job.stepsForInspection()
			fields := c.writeTrackedSecretRedactionStep(order, &redaction, sources.Secrets(), data, nil)
			job.steps.Append(jobsteps.LegacyText([]string{redaction.String()}, &jobsteps.Legacy{Tokens: fields}))
			hasMasks = hasSecretMaskingSteps(data)
		}
		steps = append(steps, buildSafeOutputManifestUploadStep(agentArtifactPrefix, c.getActionPin, claimArtifacts, data, !isStaged)...)
	}
	var cleanup []actions.Step
	if usesTokenBrokerSafeOutputs(data) {
		cleanup = c.jobRefs().buildBrokerInvalidationStep(data)
	} else {
		cleanup = c.jobRefs().buildTokenBrokerInvalidationStep(data)
	}
	before := len(steps)
	if c.settings.GetActionMode().IsDev() && usesPatchesAndCheckouts(data.SafeOutputs) {
		steps = append(steps, c.generateRestoreActionsSetupStep())
		consolidatedSafeOutputsJobLog.Print("Added restore actions folder step to safe_outputs job (dev mode with checkout)")
	}
	if c.settings.GetActionMode().IsScript() {
		steps = append(steps, c.generateScriptModeCleanupStep(data))
	}
	job.steps.Append(jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: []jobsteps.Slot{{Before: before, Steps: cleanup}}}))
	job.hasSecretMaskingSteps = hasMasks
}
