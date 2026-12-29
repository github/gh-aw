package workflow

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/model"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var publishCodeCoverageLog = logger.New("workflow:publish_code_coverage")

// codeCoverageStagingDirExpr is the GitHub Actions expression form of the staging directory
// where the agent stages the coverage report file before calling the upload_code_coverage tool.
// actions/upload-artifact and actions/download-artifact do not expand shell variables in
// their `path:` inputs, so we must use ${{ runner.temp }} here (mirrors artifactStagingDirExpr).
const codeCoverageStagingDirExpr = "${{ runner.temp }}/gh-aw/safeoutputs/upload-code-coverage/"

// codeCoverageDownloadPath is the location where the upload_code_coverage job
// downloads the staging artifact before invoking actions/upload-code-coverage.
const codeCoverageDownloadPath = "/tmp/gh-aw/upload-code-coverage/"

// SafeOutputsUploadCodeCoverageStagingArtifactName is the artifact that carries the staging
// directory (containing the staged coverage report file) from the agent job to the
// upload_code_coverage job.
const SafeOutputsUploadCodeCoverageStagingArtifactName = "safe-outputs-upload-code-coverage"

type UploadCodeCoverageConfig = model.UploadCodeCoverageConfig

// generateSafeOutputsCodeCoverageStagingUpload generates a step in the main agent job that
// uploads the upload-code-coverage staging directory (containing the coverage report file
// staged by the agent) so the separate upload_code_coverage job can download it and pass it
// to actions/upload-code-coverage. This step only appears when upload-code-coverage is
// configured in safe-outputs.
// pinAction resolves the upload-artifact action reference; pass c.getActionPin from Compiler methods.
func generateSafeOutputsCodeCoverageStagingUpload(data *WorkflowData, pinAction func(string) string) actions.Step {
	if data.SafeOutputs == nil || data.SafeOutputs.UploadCodeCoverage == nil {
		return nil
	}

	publishCodeCoverageLog.Print("Generating safe-outputs upload-code-coverage staging upload step")

	// In workflow_call context, apply the per-invocation prefix to avoid artifact name clashes.
	prefix := artifactPrefixExprForDownstreamJob(data.Triggers.YAML)

	step := stagingUpload(pinAction("actions/upload-artifact"), prefix+SafeOutputsUploadCodeCoverageStagingArtifactName, codeCoverageStagingDirExpr, "always() && "+secretRedactionSuccessCondition(data))
	step.Name = "Upload upload-code-coverage staging"
	step.Comment = "Upload safe-outputs upload-code-coverage staging for the upload_code_coverage job"
	return step
}

// assembleUploadCodeCoverageJob creates a dedicated job that uploads the code coverage report
// staged by the agent to GitHub's code coverage API via actions/upload-code-coverage.
//
// This is a separate job (not a step inside safe_outputs) so that the real, third-party
// action can be invoked with a literal `uses:` step and its own dedicated permissions
// (code-quality: write), without affecting the consolidated safe_outputs job.
//
// The job:
//   - depends on the agent job (to download the staged coverage file artifact) and on
//     safe_outputs (for the file/language/label metadata recorded by the
//     upload_code_coverage handler)
//   - runs only when the safe_outputs job exported a coverage file
//     (the job condition checks that upload_code_coverage_file is non-empty)
//   - does not perform a checkout: actions/upload-code-coverage resolves the commit/ref/PR
//     number itself from the triggering event context
func (c *compilation) assembleUploadCodeCoverageJob(in outputJobInputs, data *WorkflowData, mainJobName string) (*Job, error) {
	publishCodeCoverageLog.Print("Building upload_code_coverage job")

	if data.SafeOutputs == nil || data.SafeOutputs.UploadCodeCoverage == nil {
		return nil, errors.New("safe-outputs.upload-code-coverage configuration is required")
	}

	var setup setupResult
	if data.SafeOutputs.AuthorizationRequirements["upload_code_coverage"] != nil || usesTokenBrokerCodeCoverage(data) {
		setup = c.buildSafeOutputsSetupSteps(in.engines, data)
	}
	return buildUploadCodeCoverageJob(c.jobRefs(), setup, c.outputPlacement(data), data, mainJobName, c.settings.outputAuthorizationEnv(c.settings.gitRoot, &c.settings.report, c.settings.effectiveTrial(), c.engines.installedVersion, data, in.markdownPath))
}

func buildUploadCodeCoverageJob(refs jobActionRefs, setup setupResult, placement stateJobPlacement, data *WorkflowData, mainJobName string, jobEnv map[string]string) (*Job, error) {
	permissions := tokenperms.NewContentsReadCodeQualityWritePRRead()
	if data.SafeOutputs.AuthorizationRequirements["upload_code_coverage"] != nil &&
		safeoutputs.IsSafeOutputHandlerEnabledAndUnstaged(data.SafeOutputs, "UploadCodeCoverage") {
		permissions.Set(PermissionScope("id-token"), PermissionWrite)
	}
	steps, err := buildUploadCodeCoverageSteps(refs, setup, data, permissions)
	if err != nil {
		return nil, err
	}
	if usesTokenBrokerCodeCoverage(data) {
		steps.Append(generatedSteps(renderBrokerInvalidationStep(refs.Pin("actions/github-script"), true)))
	}
	jobCondition := fmt.Sprintf("needs.%s.outputs.upload_code_coverage_file != ''", constants.SafeOutputsJobName)
	job := &Job{
		Name:           string(constants.UploadCodeCoverageJobName),
		If:             jobCondition,
		RunsOn:         placement.runsOn,
		Environment:    placement.environment,
		Permissions:    permissions,
		TimeoutMinutes: 10,
		steps:          steps,
		setup:          setup.requirements,

		Needs: []string{mainJobName, string(constants.SafeOutputsJobName)},
		Env:   jobEnv,
	}
	publishCodeCoverageLog.Print("Built upload_code_coverage job")
	return job, nil
}

func buildUploadCodeCoverageSteps(refs jobActionRefs, setup setupResult, data *WorkflowData, permissions *Permissions) (jobsteps.List, error) {
	cfg := data.SafeOutputs.UploadCodeCoverage
	// Artifact prefix for workflow_call context: this job depends directly on the agent job,
	// so it must use the agent-job-relative prefix expression (mirrors upload_assets).
	agentArtifactPrefix := artifactPrefixExprForAgentDownstreamJob(data.Triggers.YAML)

	var steps jobsteps.List
	authorizationRequired := data.SafeOutputs.AuthorizationRequirements["upload_code_coverage"] != nil
	needsSetup := authorizationRequired || usesTokenBrokerCodeCoverage(data)
	if needsSetup {
		steps.Append(generatedSteps(setup.generatedSteps()))
		if steps.Len() != 0 {
			steps.Reserve(preStepsAt(steps.Len())...)
		}
		steps.Append(generatedSteps(safeOutputsMasks(data, nil)))
	}
	if authorizationRequired {
		steps.Append(generatedSteps(buildAgentOutputDownloadSteps(agentArtifactPrefix, refs.StrictPin)))
	}

	// Download the coverage staging artifact produced by the agent job.
	const downloadStepID = "download_upload_code_coverage_staging"
	continueOnDownloadError := false
	downloadSteps := buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:    agentArtifactPrefix + SafeOutputsUploadCodeCoverageStagingArtifactName,
		DownloadPath:    codeCoverageDownloadPath,
		StepName:        "Download upload-code-coverage staging",
		StepID:          downloadStepID,
		ContinueOnError: &continueOnDownloadError,
	}, refs.StrictPin)
	steps.Append(generatedSteps(downloadSteps))

	// The local coverage file path is the downloaded staging directory plus the
	// staging-relative path recorded by the upload_code_coverage handler.
	localCoveragePath := codeCoverageDownloadPath + "${{ needs." + string(constants.SafeOutputsJobName) + ".outputs.upload_code_coverage_file }}"

	tokenSteps, coverageToken := buildUploadCodeCoverageToken(refs, data, permissions)

	if !needsSetup && len(tokenSteps) > 0 {
		steps.Reserve(preStepsAt(steps.Len())...)
	}
	steps.Append(generatedSteps(tokenSteps))
	verify := actions.RunStep{Run: "test -s \"$COVERAGE_FILE\"\n"}
	verify.Name = "Verify code coverage report"
	verify.SetEnv("COVERAGE_FILE", actions.Literal(localCoveragePath))
	steps.Append(jobsteps.Generated(verify, nil))
	if authorizationRequired {
		gate, err := buildUploadCodeCoverageAuthorizationSteps(refs, data)
		if err != nil {
			return jobsteps.List{}, err
		}
		steps.Append(jobsteps.Generated(gate, nil))
	}
	upload := actions.ActionStep{Uses: refs.StrictPin("actions/upload-code-coverage")}
	upload.Name = "Upload code coverage report"
	upload.ID = actions.StepID(constants.UploadCodeCoverageJobName)
	if authorizationRequired {
		upload.If = actions.Context("steps.authorize_upload_code_coverage.outputs.authorized == 'true'")
	}
	upload.SetWith("file", actions.Literal(localCoveragePath))
	upload.SetWith("language", actions.Literal("${{ needs.safe_outputs.outputs.upload_code_coverage_language }}"))
	upload.SetWith("label", actions.Literal("${{ needs.safe_outputs.outputs.upload_code_coverage_label }}"))
	upload.SetWith("fail-on-error", actions.Boolean(cfg.FailOnError == nil || *cfg.FailOnError))
	upload.Before = map[string]string{"with.wait-for-processing-timeout": "Timeout is in seconds; 160 matches actions/upload-code-coverage's documented default."}
	upload.SetWith("wait-for-processing-timeout", actions.Number(cfg.WaitForProcessingTimeout))
	upload.SetWith("token", actions.Literal(coverageToken))
	steps.Append(jobsteps.Generated(upload, nil))
	if authorizationRequired {
		steps.Append(jobsteps.Generated(renderAuthorizationEvidenceUploadStep(refs.StrictPin, data, "upload_code_coverage"), nil))
	}
	if !needsSetup && len(tokenSteps) == 0 {
		steps.Reserve(preStepsAt(steps.Len())...)
	}
	return steps, nil
}

func buildUploadCodeCoverageAuthorizationSteps(refs jobActionRefs, data *WorkflowData) (actions.Step, error) {
	cfg := data.SafeOutputs.UploadCodeCoverage
	payload := "${{ format('{{\"file\":{0},\"language\":{1},\"label\":{2}}}', toJSON(needs.safe_outputs.outputs.upload_code_coverage_file), toJSON(needs.safe_outputs.outputs.upload_code_coverage_language), toJSON(needs.safe_outputs.outputs.upload_code_coverage_label)) }}"
	return renderAuthorizationGateStep(refs.StrictPin, data, "upload_code_coverage", "standalone",
		map[string]any{"action": refs.StrictPin("actions/upload-code-coverage"), "config": cfg}, cfg.Staged,
		authorizationGateOptions{Payload: payload, OutputPath: "${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}", ArtifactRoot: codeCoverageDownloadPath})
}

func buildUploadCodeCoverageToken(refs jobActionRefs, data *WorkflowData, permissions *Permissions) ([]actions.Step, string) {
	cfg := data.SafeOutputs.UploadCodeCoverage
	if usesTokenBrokerCodeCoverage(data) {
		permissions.Set(PermissionCodeQuality, PermissionNone)
		permissions.Set(PermissionIdToken, PermissionWrite)
		return renderGitHubBrokerTokenStep(refs.Pin("actions/github-script"), "upload-code-coverage-app-token"), "${{ steps.upload-code-coverage-app-token.outputs.token }}"
	}
	var steps []actions.Step
	var coverageToken string
	effectiveStaticToken := cfg.GitHubToken
	if effectiveStaticToken == "" && data.SafeOutputs != nil {
		effectiveStaticToken = data.SafeOutputs.GitHubToken
	}
	if effectiveStaticToken != "" {
		coverageToken = resolveSafeOutputGitHubToken(effectiveStaticToken)
	} else {
		var coverageApp *GitHubAppConfig
		if cfg.GitHubApp != nil {
			coverageApp = cfg.GitHubApp
		} else if data.SafeOutputs != nil {
			coverageApp = data.SafeOutputs.GitHubApp
		}
		if coverageApp != nil {
			const appTokenStepID = "upload-code-coverage-app-token"
			opts := appTokenMintOptions{name: "Generate GitHub App token", id: appTokenStepID}
			steps = apptoken.Build(coverageApp, permissions, opts.mintOptions(), refs.federatedPin)
			if coverageApp.ShouldIgnoreMissingKey() {
				coverageToken = combineTokenExpressions(
					fmt.Sprintf("${{ steps.%s.outputs.token }}", appTokenStepID),
					resolveSafeOutputGitHubToken(""),
				)
			} else {
				coverageToken = fmt.Sprintf("${{ steps.%s.outputs.token }}", appTokenStepID)
			}
		} else {
			coverageToken = resolveSafeOutputGitHubToken("")
		}
	}

	return steps, coverageToken
}

func usesTokenBrokerCodeCoverage(data *WorkflowData) bool {
	if !usesTokenBrokerSafeOutputs(data.SafeOutputs) || data.SafeOutputs.UploadCodeCoverage == nil {
		return false
	}
	cfg := data.SafeOutputs.UploadCodeCoverage
	return cfg.GitHubToken == "" && cfg.GitHubApp == nil
}
