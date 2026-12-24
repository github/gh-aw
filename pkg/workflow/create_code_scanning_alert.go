package workflow

import (
	stdcmp "cmp"
	"fmt"
	"path"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/model"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var createCodeScanningAlertLog = logger.New("workflow:create_code_scanning_alert")

type CreateCodeScanningAlertsConfig = model.CreateCodeScanningAlertsConfig

func (c *compilation) assembleCodeScanningUploadJob(data *WorkflowData) *Job {
	return buildCodeScanningUploadJob(c.jobRefs(), c.outputPlacement(data), data)
}

// buildCodeScanningUploadJob creates a dedicated job that uploads the SARIF file produced by
// the create_code_scanning_alert handler to the GitHub Code Scanning API.
//
// This is a separate job (not a step inside safe_outputs) so that the checkout and SARIF
// upload do not interfere with other safe-output operations running in safe_outputs.
//
// The job:
//   - depends on safe_outputs (needs: [safe_outputs])
//   - runs only when the safe_outputs job exported a SARIF file
//     (if: needs.safe_outputs.outputs.sarif_file != ”)
//   - restores the workspace to the triggering commit via actions/checkout before upload so
//     that github/codeql-action/upload-sarif can resolve the commit reference
//   - uploads the SARIF file with explicit ref/sha to pin the result to the triggering commit
func buildCodeScanningUploadJob(refs jobActionRefs, placement stateJobPlacement, data *WorkflowData) *Job {
	var origins appTokenOrigins
	createCodeScanningAlertLog.Print("Building upload_code_scanning_sarif job")

	// The upload runs in a new job, but keeps the handler's credential overrides.
	// Either a scanning App or a scanning token takes precedence over the shared App.
	safeOutputs := data.SafeOutputs
	scanning := safeOutputs.CreateCodeScanningAlerts
	scanningApp := scanning.GitHubApp
	if topLevelFallbackNeeded(scanningApp, scanning.GitHubToken) {
		scanningApp = safeOutputs.GitHubApp
	}
	staticToken := stdcmp.Or(scanning.GitHubToken, safeOutputs.GitHubToken)
	uploadFallsBackToRestoreToken := staticToken == "" && scanningApp == nil

	checkoutMgr := NewCheckoutManager(data.Checkout.Entries)

	var restoreToken string
	var tokenMintSteps []actions.Step

	// Check if the default checkout uses GitHub App auth. If so, mint a fresh token
	// in this job — activation/safe_outputs app tokens have expired by this point.
	defaultOverride := checkoutMgr.GetDefaultCheckoutOverride()
	if defaultOverride != nil && defaultOverride.GitHubApp != nil {
		permissions := tokenperms.NewContentsRead()
		if uploadFallsBackToRestoreToken {
			permissions = tokenperms.NewContentsReadSecurityEventsWrite()
		}
		tokenMintSteps = append(tokenMintSteps, refs.mint(&origins, string(constants.UploadCodeScanningJobName), defaultOverride.GitHubApp, permissions, appTokenMintOptions{name: "Generate GitHub App token for checkout restore", id: "checkout-restore-app-token"})...)
		//nolint:gosec // G101: False positive - this is a GitHub Actions expression template, not a hardcoded credential
		restoreToken = "${{ steps.checkout-restore-app-token.outputs.token }}"
	} else {
		// No GitHub App configured for checkout — compute a static secret reference
		// directly. This is safe because secret references are evaluated in the job's own
		// context (not through job outputs which would be masked by GitHub Actions).
		restoreToken = resolveStaticCheckoutToken(data.SafeOutputs, checkoutMgr)
	}

	// Permissions: contents:read to checkout, security-events:write to upload SARIF,
	// actions:read for upload-sarif workflow run lookup in private repos.
	permissions := tokenperms.NewContentsReadSecurityEventsWriteActionsRead()

	const stepID = "upload-sarif-app-token"
	uploadToken := safeoutputs.ResolveHandlerGitHubTokenWithStepID(scanningApp, stepID, stdcmp.Or(staticToken, restoreToken))
	if scanningApp != nil {
		// GitHub masks secrets in job outputs, so mint a fresh token for the selected App.
		tokenMintSteps = append(tokenMintSteps, refs.mint(&origins, string(constants.UploadCodeScanningJobName), scanningApp, tokenperms.NewSecurityEventsWriteActionsRead(), appTokenMintOptions{name: "Generate GitHub App token for SARIF upload", id: stepID})...)
		if scanningApp.ShouldIgnoreMissingKey() {
			uploadToken = combineTokenExpressions(uploadToken, resolveSafeOutputGitHubToken(staticToken))
		}
	}

	var steps jobsteps.List
	steps.Reserve(preStepsAt(0)...)
	steps.Append(generatedSteps(tokenMintSteps))
	steps.Append(buildCodeScanningUploadSteps(refs.References, artifactPrefixExprForDownstreamJob(data.Triggers.YAML), restoreToken, uploadToken))

	// The job only runs when the safe_outputs job exported a non-empty SARIF file path.
	jobCondition := fmt.Sprintf("needs.%s.outputs.sarif_file != ''", constants.SafeOutputsJobName)

	// Permissions: contents:read to checkout, security-events:write to upload SARIF,
	// actions:read for upload-sarif workflow run lookup in private repos
	needs := []string{string(constants.ActivationJobName), string(constants.SafeOutputsJobName)}
	if data.SafeOutputs != nil {
		for _, need := range data.SafeOutputs.Needs {
			if !slices.Contains(needs, need) {
				needs = append(needs, need)
			}
		}
	}
	if len(needs) > 2 {
		jobCondition = fmt.Sprintf("(!cancelled()) && needs.%s.result == 'success' && needs.%s.result == 'success' && %s",
			constants.ActivationJobName, constants.SafeOutputsJobName, jobCondition)
	}

	job := &Job{
		appTokens:      origins,
		Name:           string(constants.UploadCodeScanningJobName),
		If:             jobCondition,
		RunsOn:         placement.runsOn,
		Environment:    placement.environment,
		Permissions:    permissions,
		TimeoutMinutes: 10,
		steps:          steps,
		// App mint or checkout is always first.
		Needs: needs,
	}

	createCodeScanningAlertLog.Print("Built upload_code_scanning_sarif job")
	return job
}

// buildCodeScanningUploadSteps restores the triggering commit because upload-sarif requires HEAD
// to match the scanned commit, then downloads the SARIF artifact because this job has a fresh workspace.
func buildCodeScanningUploadSteps(refs actionrefs.References, prefix, restoreToken, uploadToken string) jobsteps.List {
	restore := actions.ActionStep{Uses: refs.StrictPin("actions/checkout")}
	restore.Name = "Restore checkout to triggering commit"
	restore.SetWith("ref", actions.Literal("${{ github.sha }}"))
	restore.SetWith("token", actions.Literal(restoreToken))
	restore.SetWith("persist-credentials", actions.Boolean(false))
	restore.SetWith("fetch-depth", actions.Number(1))
	steps := jobsteps.Generated(restore, &jobsteps.GeneratedOptions{Checkout: true})
	steps.Append(generatedSteps(buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: prefix + constants.SarifArtifactName.String(),
		DownloadPath: constants.SarifArtifactDownloadPath.String(),
		StepName:     "Download SARIF artifact",
	}, refs.StrictPin)))
	upload := actions.ActionStep{Uses: refs.StrictPin("github/codeql-action/upload-sarif")}
	upload.Name = "Upload SARIF to GitHub Code Scanning"
	upload.ID = actions.StepID(constants.UploadCodeScanningJobName)
	upload.SetWith("token", actions.Literal(uploadToken))
	upload.SetWith("sarif_file", actions.Literal(path.Join(constants.SarifArtifactDownloadPath.String(), constants.SarifFileName.String())))
	upload.SetWith("ref", actions.Literal("${{ github.ref }}"))
	upload.SetWith("sha", actions.Literal("${{ github.sha }}"))
	upload.SetWith("wait-for-processing", actions.Boolean(true))
	steps.Append(jobsteps.Generated(upload, nil))
	return steps
}
