package workflow

import (
	stdcmp "cmp"
	"fmt"
	"path"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var createCodeScanningAlertLog = logger.New("workflow:create_code_scanning_alert")

type CreateCodeScanningAlertsConfig = model.CreateCodeScanningAlertsConfig

// parseCodeScanningAlertsConfig handles create-code-scanning-alert configuration
func (c *safeOutputDecoder) parseCodeScanningAlertsConfig(outputMap map[string]any) *CreateCodeScanningAlertsConfig {
	if _, exists := outputMap["create-code-scanning-alert"]; !exists {
		return nil
	}

	createCodeScanningAlertLog.Print("Parsing create-code-scanning-alert configuration")
	configData := outputMap["create-code-scanning-alert"]
	securityReportsConfig := &CreateCodeScanningAlertsConfig{}

	if configMap, ok := configData.(map[string]any); ok {
		// Parse driver
		if driver, exists := configMap["driver"]; exists {
			if driverStr, ok := driver.(string); ok {
				securityReportsConfig.Driver = driverStr
				createCodeScanningAlertLog.Printf("Using custom SARIF driver name: %s", driverStr)
			}
		}

		// Parse target-repo
		securityReportsConfig.TargetRepoSlug = extractStringFromMap(configMap, "target-repo", createCodeScanningAlertLog)
		securityReportsConfig.TargetRef = extractStringFromMap(configMap, "target-ref", createCodeScanningAlertLog)
		if securityReportsConfig.TargetRepoSlug != "" {
			createCodeScanningAlertLog.Printf("Target repo for code scanning alerts: %s", securityReportsConfig.TargetRepoSlug)
		}

		// Parse allowed-repos
		securityReportsConfig.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", createCodeScanningAlertLog)
		if len(securityReportsConfig.AllowedRepos) > 0 {
			createCodeScanningAlertLog.Printf("Allowed repos for cross-repo alerts: %d configured", len(securityReportsConfig.AllowedRepos))
		}

		// Parse common base fields with default max of 0 (unlimited)
		safeoutputs.ParseBase(configMap, &securityReportsConfig.BaseSafeOutputConfig, 0)
	} else {
		// If configData is nil or not a map (e.g., "create-code-scanning-alert:" with no value),
		// still set the default max (nil = unlimited)
		createCodeScanningAlertLog.Print("No config map provided, using defaults (unlimited max)")
		securityReportsConfig.Max = nil
	}

	createCodeScanningAlertLog.Printf("Parsed create-code-scanning-alert config: driver=%q, target-repo=%q, allowed-repos=%d",
		securityReportsConfig.Driver, securityReportsConfig.TargetRepoSlug, len(securityReportsConfig.AllowedRepos))
	return securityReportsConfig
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
func (c *compilation) buildCodeScanningUploadJob(data *WorkflowData) (*Job, error) {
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
	var tokenMintSteps []string

	// Check if the default checkout uses GitHub App auth. If so, mint a fresh token
	// in this job — activation/safe_outputs app tokens have expired by this point.
	defaultOverride := checkoutMgr.GetDefaultCheckoutOverride()
	if defaultOverride != nil && defaultOverride.githubApp != nil {
		permissions := tokenperms.NewContentsRead()
		if uploadFallsBackToRestoreToken {
			permissions = tokenperms.NewContentsReadSecurityEventsWrite()
		}
		tokenMintSteps = append(tokenMintSteps, c.buildGitHubAppTokenMintStepForJob(
			string(constants.UploadCodeScanningJobName),
			defaultOverride.githubApp,
			permissions,
			"",
			"",
			"Generate GitHub App token for checkout restore",
			"checkout-restore-app-token",
		)...)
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
	uploadToken := resolveHandlerGitHubTokenWithStepID(scanningApp, stepID, stdcmp.Or(staticToken, restoreToken))
	if scanningApp != nil {
		// GitHub masks secrets in job outputs, so mint a fresh token for the selected App.
		tokenMintSteps = append(tokenMintSteps, c.buildGitHubAppTokenMintStepForJob(
			string(constants.UploadCodeScanningJobName),
			scanningApp,
			tokenperms.NewSecurityEventsWriteActionsRead(),
			"",
			"",
			"Generate GitHub App token for SARIF upload",
			stepID,
		)...)
		if scanningApp.ShouldIgnoreMissingKey() {
			uploadToken = combineTokenExpressions(uploadToken, resolveSafeOutputGitHubToken(staticToken))
		}
	}

	uploadSteps := c.buildCodeScanningUploadSteps(data, restoreToken, uploadToken)
	steps := make([]string, 0, typeutil.SafeAllocationCapacity(len(tokenMintSteps), len(uploadSteps)))
	steps = append(steps, tokenMintSteps...)
	steps = append(steps, uploadSteps...)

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
		Name:           string(constants.UploadCodeScanningJobName),
		If:             jobCondition,
		RunsOn:         c.formatFrameworkJobRunsOn(data),
		Environment:    c.indentYAMLLines(resolveSafeOutputsEnvironment(data), "    "),
		Permissions:    permissions,
		TimeoutMinutes: 10,
		Steps:          steps,
		Needs:          needs,
	}

	createCodeScanningAlertLog.Print("Built upload_code_scanning_sarif job")
	return job, nil
}

// buildCodeScanningUploadSteps restores the triggering commit because upload-sarif requires HEAD
// to match the scanned commit, then downloads the SARIF artifact because this job has a fresh workspace.
func (c *compilerInputs) buildCodeScanningUploadSteps(data *WorkflowData, restoreToken, uploadToken string) []string {
	steps := []string{
		"      - name: Restore checkout to triggering commit\n",
		fmt.Sprintf("        uses: %s\n", getActionPin("actions/checkout")),
		"        with:\n",
		"          ref: ${{ github.sha }}\n",
		fmt.Sprintf("          token: %s\n", restoreToken),
		"          persist-credentials: false\n",
		"          fetch-depth: 1\n",
	}
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactPrefixExprForDownstreamJob(data) + constants.SarifArtifactName.String(),
		DownloadPath: constants.SarifArtifactDownloadPath.String(),
		StepName:     "Download SARIF artifact",
	}, c.getActionPin)...)

	localSarifPath := path.Join(constants.SarifArtifactDownloadPath.String(), constants.SarifFileName.String())

	steps = append(steps, "      - name: Upload SARIF to GitHub Code Scanning\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.UploadCodeScanningJobName))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getActionPin("github/codeql-action/upload-sarif")))
	steps = append(steps, "        with:\n")
	// NOTE: github/codeql-action/upload-sarif uses 'token' as the input name, not 'github-token'
	steps = append(steps, fmt.Sprintf("          token: %s\n", uploadToken))
	// sarif_file now references the locally-downloaded artifact, not the path from safe_outputs
	steps = append(steps, fmt.Sprintf("          sarif_file: %s\n", localSarifPath))
	// ref and sha pin the upload to the exact triggering commit regardless of local git state
	steps = append(steps, "          ref: ${{ github.ref }}\n")
	steps = append(steps, "          sha: ${{ github.sha }}\n")
	steps = append(steps, "          wait-for-processing: true\n")

	return steps
}
