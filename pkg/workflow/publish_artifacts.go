package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"

	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var publishArtifactsLog = logger.New("workflow:publish_artifacts")

// artifactStagingDirExpr is the GitHub Actions expression form of the staging directory.
// `actions/upload-artifact` and `actions/download-artifact` do not expand shell variables
// in their `path:` inputs, so we must use ${{ runner.temp }} here.
const artifactStagingDirExpr = "${{ runner.temp }}/gh-aw/safeoutputs/upload-artifacts/"

// SafeOutputsUploadArtifactStagingArtifactName is the artifact that carries the staging directory
// from the main agent job to the upload_artifact job.
const SafeOutputsUploadArtifactStagingArtifactName = "safe-outputs-upload-artifacts"

// pullRequestArtifactImageStagingDirExpr is the dedicated staging directory for PR artifact images.
const pullRequestArtifactImageStagingDirExpr = "${{ runner.temp }}/gh-aw/safeoutputs/pr-artifact-images/"

// SafeOutputsPullRequestArtifactImageStagingArtifactName carries image bytes referenced by PR artifacts.
const SafeOutputsPullRequestArtifactImageStagingArtifactName = "safe-outputs-pr-artifact-images"

type (
	ArtifactFiltersConfig  = model.ArtifactFiltersConfig
	ArtifactDefaultsConfig = model.ArtifactDefaultsConfig
	UploadArtifactConfig   = model.UploadArtifactConfig
)

// generateSafeOutputsArtifactStagingUpload generates a step in the main agent job that uploads
// the artifact staging directory so the safe_outputs job can download it for inline processing.
// This step only appears when upload-artifact is configured in safe-outputs.
// pinAction resolves the upload-artifact action reference; pass c.getActionPin from Compiler methods.
func generateSafeOutputsArtifactStagingUpload(data *WorkflowData, pinAction func(string) string) actions.Step {
	if data.SafeOutputs == nil || !usesSafeOutputsArtifactStaging(data.SafeOutputs) {
		return nil
	}
	publishArtifactsLog.Print("Generating safe-outputs artifact staging upload step")

	prefix := artifactPrefixExprForDownstreamJob(data.Triggers.YAML)

	step := stagingUpload(pinAction("actions/upload-artifact"), prefix+SafeOutputsUploadArtifactStagingArtifactName, artifactStagingDirExpr, "always() && "+secretRedactionSuccessCondition(data)+" && steps.collect_output.outputs.staging_requested == 'true'")
	step.Name = "Upload upload-artifact staging"
	step.Comment = "Upload safe-outputs upload-artifact staging for the upload_artifact job"
	return step
}

// generatePullRequestArtifactImageStagingUpload uploads PR image bytes separately
// from safe-output text and metadata.
func generatePullRequestArtifactImageStagingUpload(data *WorkflowData, pinAction func(string) string) actions.Step {
	if data.SafeOutputs == nil || len(pullRequestArtifactImageStagingTypes(data.SafeOutputs)) == 0 {
		return nil
	}
	prefix := artifactPrefixExprForDownstreamJob(data.Triggers.YAML)
	step := stagingUpload(pinAction("actions/upload-artifact"), prefix+SafeOutputsPullRequestArtifactImageStagingArtifactName, pullRequestArtifactImageStagingDirExpr, "always() && "+secretRedactionSuccessCondition(data)+" && steps.collect_output.outcome == 'success' && steps.copy_safe_outputs.outcome == 'success' && steps.collect_output.outputs.pr_artifact_images_requested == 'true'")
	step.Name = "Upload PR artifact images"
	step.Comment = "Upload PR artifact image bytes for downstream publication"
	return step
}

func pullRequestArtifactImageStagingTypes(config *SafeOutputsConfig) []string {
	if config == nil {
		return nil
	}
	var types []string
	if config.CreatePullRequests != nil && config.CreatePullRequests.EffectiveMaxArtifacts() > 0 {
		types = append(types, "create_pull_request")
	}
	if config.CreatePullRequestArtifact != nil {
		types = append(types, "create_pull_request_artifact")
	}
	slices.Sort(types)
	return slices.Compact(types)
}

func stagingUpload(ref, name, path, condition string) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.If = actions.Context(condition)
	step.SetWith("name", actions.Literal(name))
	step.SetWith("path", actions.Literal(path))
	step.SetWith("retention-days", actions.Number(1))
	step.SetWith("if-no-files-found", actions.Literal("ignore"))
	return step
}

func usesSafeOutputsArtifactStaging(config *SafeOutputsConfig) bool {
	return len(safeOutputsArtifactStagingTypes(config)) != 0
}

func safeOutputsArtifactStagingTypes(config *SafeOutputsConfig) []string {
	if config == nil {
		return nil
	}
	var types []string
	if config.UploadArtifact != nil {
		types = append(types, "upload_artifact")
	}
	for name, script := range config.Scripts {
		if script != nil && len(connectorStagedFilePolicies(script.ConnectorInputSchema)) != 0 {
			types = append(types, stringutil.NormalizeSafeOutputIdentifier(name))
		}
	}
	slices.Sort(types)
	return slices.Compact(types)
}
