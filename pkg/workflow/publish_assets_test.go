//go:build !integration

package workflow

import (
	"strings"
	"testing"
)

func TestHasSafeOutputsEnabledWithUploadAsset(t *testing.T) {
	// Test that UploadAsset is properly detected
	config := &SafeOutputsConfig{
		UploadAssets: &UploadAssetsConfig{},
	}

	if !HasSafeOutputsEnabled(config) {
		t.Error("Expected UploadAsset to be detected as enabled safe output")
	}

	// Test with nil config
	if HasSafeOutputsEnabled(nil) {
		t.Error("Expected nil config to return false")
	}

	// Test with empty config
	emptyConfig := &SafeOutputsConfig{}
	if HasSafeOutputsEnabled(emptyConfig) {
		t.Error("Expected empty config to return false")
	}
}

func TestUploadAssetsJobUsesFileInput(t *testing.T) {
	// Test that the upload_assets job reads from file (via env var) not JSON payload
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			UploadAssets: &UploadAssetsConfig{
				BranchName:  "assets/test",
				MaxSizeKB:   10240,
				AllowedExts: []string{".png", ".jpg"},
			},
		},
	}

	job, err := c.assembleUploadAssetsJob(c.outputInputs(c.settings.markdownPath), data, "agent", false)
	if err != nil {
		t.Fatalf("Failed to build upload assets job: %v", err)
	}

	// Convert steps to string to check for expected patterns
	var stepsStrSb strings.Builder
	for _, step := range job.stepFragments() {
		stepsStrSb.WriteString(step)
	}
	stepsStr := stepsStrSb.String()

	// Verify artifact download steps are present
	if !strings.Contains(stepsStr, "Download agent output artifact") {
		t.Error("Expected artifact download step to be present")
	}

	if !strings.Contains(stepsStr, "Setup agent output environment variable") {
		t.Error("Expected environment variable setup step to be present")
	}

	// Verify the correct environment variable is used (file path, not JSON payload)
	if !strings.Contains(stepsStr, "GH_AW_AGENT_OUTPUT: ${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}") {
		t.Error("Expected GH_AW_AGENT_OUTPUT to use step output (file path)")
	}

	// Verify it does NOT use the old pattern (JSON payload)
	if strings.Contains(stepsStr, "${{ needs.agent.outputs.output }}") {
		t.Error("Should not use needs.*.outputs.output (JSON payload) - should use file path instead")
	}

	// Verify custom environment variables are present
	if !strings.Contains(stepsStr, "GH_AW_ASSETS_BRANCH") {
		t.Error("Expected GH_AW_ASSETS_BRANCH environment variable")
	}

	if !strings.Contains(stepsStr, "GH_AW_ASSETS_MAX_SIZE_KB") {
		t.Error("Expected GH_AW_ASSETS_MAX_SIZE_KB environment variable")
	}

	if !strings.Contains(stepsStr, "GH_AW_ASSETS_ALLOWED_EXTS") {
		t.Error("Expected GH_AW_ASSETS_ALLOWED_EXTS environment variable")
	}
}
