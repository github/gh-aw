//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/setutil"
)

func TestHasSafeOutputsEnabledWithUploadArtifact(t *testing.T) {
	t.Run("UploadArtifact is detected as enabled", func(t *testing.T) {
		config := &SafeOutputsConfig{
			UploadArtifact: &UploadArtifactConfig{},
		}
		assert.True(t, HasSafeOutputsEnabled(config), "UploadArtifact should be detected as enabled")
	})

	t.Run("nil SafeOutputsConfig returns false", func(t *testing.T) {
		assert.False(t, HasSafeOutputsEnabled(nil), "nil config should return false")
	})

	t.Run("empty SafeOutputsConfig returns false", func(t *testing.T) {
		assert.False(t, HasSafeOutputsEnabled(&SafeOutputsConfig{}), "empty config should return false")
	})
}

func TestComputeEnabledToolNamesIncludesUploadArtifact(t *testing.T) {
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			UploadArtifact: &UploadArtifactConfig{},
		},
	}
	tools := computeEnabledToolNames(data)
	assert.True(t, setutil.Contains(tools, "upload_artifact"), "upload_artifact should be in enabled tools")
}

func TestGenerateSafeOutputsArtifactStagingUpload(t *testing.T) {
	t.Run("generates step when UploadArtifact is configured", func(t *testing.T) {
		var b strings.Builder
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{
				UploadArtifact: &UploadArtifactConfig{},
				Scripts: map[string]*SafeScriptConfig{
					"upload_artifact_metadata": {},
				},
			},
		}
		result := renderedSharedStep(generateSafeOutputsArtifactStagingUpload(data, getActionPin))
		assert.Contains(t, result, "safe-outputs-upload-artifacts", "should reference staging artifact name")
		assert.Contains(t, result, artifactStagingDirExpr, "should reference staging directory")
		assert.Contains(t, result, "if: always()", "should have always() condition")
		assert.Contains(t, result, "steps.collect_output.outputs.staging_requested == 'true'")
		require.NoError(t, newJobBuilderCompiler().testOutputCollectionStep(&b, data, false))
		assert.Contains(t, b.String(), `await main(["upload_artifact"])`)
		assert.Contains(t, b.String(), "typeof requested !== 'boolean'")
	})

	t.Run("generates nothing when UploadArtifact is nil", func(t *testing.T) {

		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{UploadArtifact: nil},
		}
		assert.Nil(t, generateSafeOutputsArtifactStagingUpload(data, getActionPin), "should generate nothing when UploadArtifact is nil")
	})

	t.Run("generates nothing when SafeOutputs is nil", func(t *testing.T) {

		data := &WorkflowData{SafeOutputs: nil}
		assert.Nil(t, generateSafeOutputsArtifactStagingUpload(data, getActionPin), "should generate nothing when SafeOutputs is nil")
	})
}

func TestGeneratePullRequestArtifactImageStagingUpload(t *testing.T) {
	maxArtifacts := 1
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues:              &CreateIssuesConfig{},
			UpdateIssues:              &UpdateIssuesConfig{},
			CreateIssueArtifact:       &CreateIssueArtifactConfig{},
			CreatePullRequests:        &CreatePullRequestsConfig{MaxArtifacts: &maxArtifacts},
			CreatePullRequestArtifact: &CreatePullRequestArtifactConfig{},
		},
	}
	result := renderedSharedStep(generatePullRequestArtifactImageStagingUpload(data, getActionPin))
	assert.Contains(t, result, "safe-outputs-pr-artifact-images")
	assert.Contains(t, result, "pr-artifact-images")
	assert.Contains(t, result, "steps.collect_output.outputs.pr_artifact_images_requested == 'true'")
	assert.Contains(t, result, "steps.collect_output.outcome == 'success'")
	assert.Contains(t, result, "steps.copy_safe_outputs.outcome == 'success'")

	collectionStep, err := newJobBuilderCompiler().generateOutputCollectionStep(data, false)
	require.NoError(t, err)
	collection := renderedSharedStep(collectionStep)
	assert.Contains(t, collection, "create_pull_request")
	assert.Contains(t, collection, "create_pull_request_artifact")
	assert.NotContains(t, collection, "create_issue")
	assert.NotContains(t, collection, "create_issue_artifact")
	assert.NotContains(t, collection, "update_issue")
	assert.Contains(t, collection, "typeof requested !== 'boolean'")

	issueOnly := &WorkflowData{SafeOutputs: &SafeOutputsConfig{
		CreateIssues:        &CreateIssuesConfig{},
		UpdateIssues:        &UpdateIssuesConfig{},
		CreateIssueArtifact: &CreateIssueArtifactConfig{},
	}}
	assert.Nil(t, generatePullRequestArtifactImageStagingUpload(issueOnly, getActionPin))
	assert.Empty(t, pullRequestArtifactImageStagingTypes(issueOnly.SafeOutputs))
}
