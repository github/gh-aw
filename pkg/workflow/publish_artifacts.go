package workflow

import (
	"fmt"
	"slices"
	"strings"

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

type (
	ArtifactFiltersConfig  = model.ArtifactFiltersConfig
	ArtifactDefaultsConfig = model.ArtifactDefaultsConfig
	UploadArtifactConfig   = model.UploadArtifactConfig
)

// generateSafeOutputsArtifactStagingUpload generates a step in the main agent job that uploads
// the artifact staging directory so the safe_outputs job can download it for inline processing.
// This step only appears when upload-artifact is configured in safe-outputs.
// pinAction resolves the upload-artifact action reference; pass c.getActionPin from Compiler methods.
func generateSafeOutputsArtifactStagingUpload(builder *strings.Builder, data *WorkflowData, pinAction func(string) string) {
	if data.SafeOutputs == nil || !usesSafeOutputsArtifactStaging(data.SafeOutputs) {
		return
	}

	publishArtifactsLog.Print("Generating safe-outputs artifact staging upload step")

	prefix := artifactPrefixExprForDownstreamJob(data)

	// Only upload staged files when the agent emitted a matching safe-output request;
	// otherwise files written directly to the staging directory would be published
	// without the later allowed-paths, size, staged-mode and authorization checks.
	var outputTypeChecks []string
	for _, outputType := range safeOutputsArtifactStagingTypes(data.SafeOutputs) {
		outputTypeChecks = append(outputTypeChecks, fmt.Sprintf("contains(format(',{0},', steps.collect_output.outputs.output_types), ',%s,')", outputType))
	}

	builder.WriteString("      # Upload safe-outputs upload-artifact staging for the upload_artifact job\n")
	builder.WriteString("      - name: Upload upload-artifact staging\n")
	builder.WriteString("        if: always() && " + secretRedactionSuccessCondition(data) + " && (" + strings.Join(outputTypeChecks, " || ") + ")\n")
	fmt.Fprintf(builder, "        uses: %s\n", pinAction("actions/upload-artifact")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	builder.WriteString("        with:\n")
	fmt.Fprintf(builder, "          name: %s%s\n", prefix, SafeOutputsUploadArtifactStagingArtifactName) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(builder, "          path: %s\n", artifactStagingDirExpr)                                 //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	builder.WriteString("          retention-days: 1\n")
	builder.WriteString("          if-no-files-found: ignore\n")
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
