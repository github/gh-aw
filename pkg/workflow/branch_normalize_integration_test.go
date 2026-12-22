//go:build integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestBranchNormalizationInlinedInMainJob(t *testing.T) {
	// Test that normalization logic is inlined in upload_assets.cjs when upload-assets is configured
	compiler := newJobBuilderCompiler()

	// Create test workflow data with upload-assets configured
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "on:\n  push:\n"},
		Permissions: permissions.NewContentsRead(),
		SafeOutputs: &SafeOutputsConfig{
			UploadAssets: &UploadAssetsConfig{
				BranchName:  "assets/${{ github.workflow }}",
				MaxSizeKB:   10240,
				AllowedExts: []string{".png", ".jpg"},
			},
		},
		Engine: &EngineConfig{ID: "copilot"},
		Prompt: PromptConfig{MarkdownContent: "Test content"},
	}

	// Build the main job
	job, _, err := compiler.buildMainJob(data, activationResult{})
	if err != nil {
		t.Fatalf("Failed to build main job: %v", err)
	}

	// Check that the job has steps
	if len(job.stepFragments()) == 0 {
		t.Fatal("Expected job to have steps")
	}

	// Convert steps to string
	stepsContent := strings.Join(job.stepFragments(), "\n")

	// Verify that the separate normalization step is NOT present
	if strings.Contains(stepsContent, "Normalize GH_AW_ASSETS_BRANCH") {
		t.Error("Expected separate normalization step to NOT be present (should be inlined)")
	}
}

func TestBranchNormalizationStepNotAddedWhenNoUploadAssets(t *testing.T) {
	// Test that no normalization-related content appears when upload-assets is not configured
	compiler := newJobBuilderCompiler()

	// Create test workflow data WITHOUT upload-assets
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{YAML: "on:\n  push:\n"},
		Permissions: permissions.NewContentsRead(),
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{},
		},
		Engine: &EngineConfig{ID: "copilot"},
		Prompt: PromptConfig{MarkdownContent: "Test content"},
	}

	// Build the main job
	job, _, err := compiler.buildMainJob(data, activationResult{})
	if err != nil {
		t.Fatalf("Failed to build main job: %v", err)
	}

	// Check that the job has steps
	if len(job.stepFragments()) == 0 {
		t.Fatal("Expected job to have steps")
	}

	// Convert steps to string
	stepsContent := strings.Join(job.stepFragments(), "\n")

	// Verify that the normalization step is NOT present
	if strings.Contains(stepsContent, "Normalize GH_AW_ASSETS_BRANCH") {
		t.Error("Expected normalization step to NOT be present when upload-assets is not configured")
	}
}
