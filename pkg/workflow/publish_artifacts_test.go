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
		generateSafeOutputsArtifactStagingUpload(&b, data, getActionPin)
		result := b.String()
		assert.Contains(t, result, "safe-outputs-upload-artifacts", "should reference staging artifact name")
		assert.Contains(t, result, artifactStagingDirExpr, "should reference staging directory")
		assert.Contains(t, result, "if: always()", "should have always() condition")
		assert.Contains(t, result, "steps.collect_output.outputs.staging_requested == 'true'")
		steps, err := outputCollectionSteps(outputCollectionInput{pin: getActionPin("actions/github-script"), safeOutputs: data.SafeOutputs})
		require.NoError(t, err)
		collection := renderedSharedSteps(steps)
		assert.Contains(t, collection, `await main(["upload_artifact"])`)
		assert.Contains(t, collection, "typeof requested !== 'boolean'")
	})

	t.Run("generates nothing when UploadArtifact is nil", func(t *testing.T) {
		var b strings.Builder
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{UploadArtifact: nil},
		}
		generateSafeOutputsArtifactStagingUpload(&b, data, getActionPin)
		assert.Empty(t, b.String(), "should generate nothing when UploadArtifact is nil")
	})

	t.Run("generates nothing when SafeOutputs is nil", func(t *testing.T) {
		var b strings.Builder
		data := &WorkflowData{SafeOutputs: nil}
		generateSafeOutputsArtifactStagingUpload(&b, data, getActionPin)
		assert.Empty(t, b.String(), "should generate nothing when SafeOutputs is nil")
	})
}
