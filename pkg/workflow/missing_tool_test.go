//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestMissingToolSafeOutput(t *testing.T) {
	tests := []struct {
		name         string
		frontmatter  map[string]any
		expectConfig bool
		expectJob    bool
		expectMax    int
	}{
		{
			name:         "No safe-outputs config should NOT enable missing-tool by default",
			frontmatter:  map[string]any{"name": "Test"},
			expectConfig: false,
			expectJob:    false,
			expectMax:    0,
		},
		{
			name: "Safe-outputs with other config should enable missing-tool by default",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"create-issue": nil,
				},
			},
			expectConfig: true,
			expectJob:    true,
			expectMax:    0,
		},
		{
			name: "Explicit missing-tool: false should disable it",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"create-issue": nil,
					"missing-tool": false,
				},
			},
			expectConfig: false,
			expectJob:    false,
			expectMax:    0,
		},
		{
			name: "Explicit missing-tool config with max",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"missing-tool": map[string]any{
						"max": 5,
					},
				},
			},
			expectConfig: true,
			expectJob:    true,
			expectMax:    5,
		},
		{
			name: "Missing-tool with other safe outputs",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"create-issue": nil,
					"missing-tool": nil,
				},
			},
			expectConfig: true,
			expectJob:    true,
			expectMax:    0,
		},
		{
			name: "Empty missing-tool config",
			frontmatter: map[string]any{
				"name": "Test",
				"safe-outputs": map[string]any{
					"missing-tool": nil,
				},
			},
			expectConfig: true,
			expectJob:    true,
			expectMax:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			// Extract safe outputs config
			safeOutputs := compiler.extractSafeOutputsConfig(tt.frontmatter)

			// Verify config expectations
			if tt.expectConfig {
				if safeOutputs == nil {
					t.Fatal("Expected SafeOutputsConfig to be created, but it was nil")
				}
				if safeOutputs.MissingTool == nil {
					t.Fatal("Expected MissingTool config to be enabled, but it was nil")
				}
				if safeoutputs.TemplatableIntValue(safeOutputs.MissingTool.Max) != tt.expectMax {
					t.Errorf("Expected max to be %d, got %v", tt.expectMax, safeOutputs.MissingTool.Max)
				}
			} else {
				if safeOutputs != nil && safeOutputs.MissingTool != nil {
					t.Error("Expected MissingTool config to be nil, but it was not")
				}
			}
		})
	}
}

func TestGeneratePromptIncludesGitHubAWPrompt(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		Prompt: PromptConfig{MarkdownContent: "Test workflow content"},
	}

	var yaml strings.Builder
	compiler.generatePrompt(compiler.builderInputs(), &yaml, data, false, nil)

	output := yaml.String()

	// Check that GH_AW_PROMPT environment variable is always included
	if !strings.Contains(output, "GH_AW_PROMPT: ${{ runner.temp }}/gh-aw/aw-prompts/prompt.txt") {
		t.Error("Expected runner temp GH_AW_PROMPT path in prompt generation step")
	}

	// Check that env section is always present now
	if !strings.Contains(output, "env:") {
		t.Error("Expected 'env:' section in prompt generation step")
	}
}

func TestMissingToolPromptGeneration(t *testing.T) {
	compiler := newJobBuilderCompiler()

	// Create workflow data with missing-tool enabled
	data := &WorkflowData{
		Prompt: PromptConfig{MarkdownContent: "Test workflow content"},
		SafeOutputs: &SafeOutputsConfig{
			MissingTool: &MissingToolConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("10")}},
		},
	}

	var yaml strings.Builder
	compiler.generatePrompt(compiler.builderInputs(), &yaml, data, false, nil)

	output := yaml.String()

	// Check that GH_AW_SAFE_OUTPUTS environment variable is included when SafeOutputs is configured
	// This is how safe outputs tools are now discovered (via MCP server tool discovery)
	// In the activation/prompt job, the path is hardcoded (no set-runtime-paths step available).
	if !strings.Contains(output, "GH_AW_SAFE_OUTPUTS: ${{ runner.temp }}/gh-aw/safeoutputs/outputs.jsonl") {
		t.Error("Expected 'GH_AW_SAFE_OUTPUTS' environment variable when SafeOutputs is configured")
	}
}

func TestMissingToolNotEnabledByDefault(t *testing.T) {
	compiler := NewCompiler()

	// Test with completely empty frontmatter
	emptyFrontmatter := map[string]any{}
	safeOutputs := compiler.extractSafeOutputsConfig(emptyFrontmatter)

	if safeOutputs != nil && safeOutputs.MissingTool != nil {
		t.Error("Expected MissingTool to not be enabled by default with empty frontmatter")
	}

	// Test with frontmatter that has other content but no safe-outputs
	frontmatterWithoutSafeOutputs := map[string]any{
		"name": "Test Workflow",
		"on":   map[string]any{"workflow_dispatch": nil},
	}
	safeOutputs = compiler.extractSafeOutputsConfig(frontmatterWithoutSafeOutputs)

	if safeOutputs != nil && safeOutputs.MissingTool != nil {
		t.Error("Expected MissingTool to not be enabled by default without safe-outputs section")
	}
}
