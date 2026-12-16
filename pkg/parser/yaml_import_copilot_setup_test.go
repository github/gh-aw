//go:build !integration

package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsCopilotSetupStepsFile(t *testing.T) {
	tests := []struct {
		name     string
		filePath string
		expected bool
	}{
		{
			name:     "copilot-setup-steps.yml",
			filePath: ".github/workflows/copilot-setup-steps.yml",
			expected: true,
		},
		{
			name:     "copilot-setup-steps.yml uppercase",
			filePath: ".github/workflows/Copilot-Setup-Steps.yml",
			expected: true,
		},
		{
			name:     "other yml file",
			filePath: ".github/workflows/ci.yml",
			expected: false,
		},
		{
			name:     "copilot-setup-steps.yaml (also supported)",
			filePath: ".github/workflows/copilot-setup-steps.yaml",
			expected: true,
		},
		{
			name:     "just filename",
			filePath: "copilot-setup-steps.yml",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isCopilotSetupStepsFile(tt.filePath)
			assert.Equal(t, tt.expected, result, "File: %s", tt.filePath)
		})
	}
}

func TestExtractCopilotSetupSteps(t *testing.T) {
	t.Run("strips checkout step and preserves remaining step order", func(t *testing.T) {
		workflow := map[string]any{
			"name": "Copilot Setup Steps",
			"on":   "workflow_dispatch",
			"jobs": map[string]any{
				"copilot-setup-steps": map[string]any{
					"runs-on": "ubuntu-latest",
					"permissions": map[string]any{
						"contents": "read",
					},
					"steps": []any{
						map[string]any{
							"name": "Install gh-aw extension",
							"run":  "curl -fsSL https://raw.githubusercontent.com/github/gh-aw/refs/heads/main/install-gh-aw.sh | bash",
						},
						map[string]any{
							"name": "Checkout code",
							"uses": "actions/checkout@v4",
						},
						map[string]any{
							"name": "Set up Node.js",
							"uses": "actions/setup-node@v4",
							"with": map[string]any{
								"node-version": "24",
							},
						},
					},
				},
			},
		}

		steps, err := extractCopilotSetupSteps(workflow)
		require.NoError(t, err, "Should extract steps without error")
		require.Len(t, steps, 2, "Checkout step should be stripped")
		assert.Equal(t, "Install gh-aw extension", steps[0].(map[string]any)["name"])
		assert.Equal(t, "Set up Node.js", steps[1].(map[string]any)["name"])
	})

	t.Run("missing job returns error", func(t *testing.T) {
		workflow := map[string]any{
			"name": "Copilot Setup Steps",
			"on":   "workflow_dispatch",
			"jobs": map[string]any{
				"other-job": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{"name": "Some step", "run": "echo hello"},
					},
				},
			},
		}

		_, err := extractCopilotSetupSteps(workflow)
		require.Error(t, err, "Should error when copilot-setup-steps job is missing")
		require.ErrorContains(t, err, "copilot-setup-steps job not found", "Error should mention missing job")
	})

	t.Run("missing steps returns error", func(t *testing.T) {
		workflow := map[string]any{
			"name": "Copilot Setup Steps",
			"on":   "workflow_dispatch",
			"jobs": map[string]any{
				"copilot-setup-steps": map[string]any{
					"runs-on": "ubuntu-latest",
				},
			},
		}

		_, err := extractCopilotSetupSteps(workflow)
		require.Error(t, err, "Should error when steps are missing")
		require.ErrorContains(t, err, "no steps found", "Error should mention missing steps")
	})

	t.Run("no checkout stays clean", func(t *testing.T) {
		workflow := map[string]any{
			"name": "Copilot Setup Steps",
			"on":   "workflow_dispatch",
			"jobs": map[string]any{
				"copilot-setup-steps": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{"name": "Install dependencies", "run": "npm install"},
						map[string]any{"name": "Run linter", "run": "npm run lint"},
					},
				},
			},
		}

		steps, err := extractCopilotSetupSteps(workflow)
		require.NoError(t, err)
		require.Len(t, steps, 2)
		assert.Equal(t, "Install dependencies", steps[0].(map[string]any)["name"])
		assert.Equal(t, "Run linter", steps[1].(map[string]any)["name"])
	})

	t.Run("checkout first is stripped", func(t *testing.T) {
		workflow := map[string]any{
			"name": "Copilot Setup Steps",
			"on":   "workflow_dispatch",
			"jobs": map[string]any{
				"copilot-setup-steps": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{"name": "Checkout code", "uses": "actions/checkout@v4"},
						map[string]any{"name": "Install dependencies", "run": "npm install"},
						map[string]any{"name": "Run tests", "run": "npm test"},
					},
				},
			},
		}

		steps, err := extractCopilotSetupSteps(workflow)
		require.NoError(t, err)
		require.Len(t, steps, 2)
		assert.Equal(t, "Install dependencies", steps[0].(map[string]any)["name"])
		assert.Equal(t, "Run tests", steps[1].(map[string]any)["name"])
	})
}

func TestProcessYAMLWorkflowImport_CopilotSetupSteps(t *testing.T) {
	// Create a temporary copilot-setup-steps.yml file
	tmpDir, err := os.MkdirTemp("", "copilot-setup-test*")
	require.NoError(t, err, "Failed to create temp directory")
	defer os.RemoveAll(tmpDir)

	workflowContent := `name: Copilot Setup Steps
on:
  workflow_dispatch:
  push:
    paths:
      - .github/workflows/copilot-setup-steps.yml

jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - name: Install gh-aw extension
        run: curl -fsSL https://raw.githubusercontent.com/github/gh-aw/refs/heads/main/install-gh-aw.sh | bash
      - name: Checkout code
        uses: actions/checkout@v4
      - name: Set up Node.js
        uses: actions/setup-node@v4
        with:
          node-version: "24"
      - name: Set up Go
        uses: actions/setup-go@v4
        with:
          go-version: "1.21"
`

	workflowFile := filepath.Join(tmpDir, "copilot-setup-steps.yml")
	err = os.WriteFile(workflowFile, []byte(workflowContent), 0600)
	require.NoError(t, err, "Failed to write workflow file")

	// Process the file
	imported, _, err := processYAMLWorkflowImportWithSourceVersions(workflowFile)
	require.NoError(t, err, "Should process copilot-setup-steps.yml without error")
	assert.True(t, imported.IsCopilotSetupSteps, "Should mark entry as copilot-setup-steps")
	assert.Empty(t, imported.Jobs, "Should not extract jobs from copilot-setup-steps.yml")
	assert.Empty(t, imported.Services, "Should not extract services from copilot-setup-steps.yml")
	require.Len(t, imported.SetupSteps, 3, "Should strip checkout step and keep remaining 3 setup steps")

	assert.Equal(t, "Install gh-aw extension", imported.SetupSteps[0].(map[string]any)["name"], "Should contain install step")
	assert.Equal(t, "Set up Node.js", imported.SetupSteps[1].(map[string]any)["name"], "Should contain Node.js setup step")
	assert.Equal(t, "Set up Go", imported.SetupSteps[2].(map[string]any)["name"], "Should contain Go setup step")
	for _, raw := range imported.SetupSteps {
		stepMap, ok := raw.(map[string]any)
		require.True(t, ok, "each setup step should be a map")
		assert.NotContains(t, stepMap, "runs-on", "Should not contain runs-on")
		assert.NotContains(t, stepMap, "permissions", "Should not contain permissions")
		assert.NotContains(t, stepMap, "jobs", "Should not contain jobs field")
	}
}

func TestProcessYAMLWorkflowImport_RegularWorkflow(t *testing.T) {
	// Create a temporary regular workflow file
	tmpDir, err := os.MkdirTemp("", "regular-workflow-test*")
	require.NoError(t, err, "Failed to create temp directory")
	defer os.RemoveAll(tmpDir)

	workflowContent := `name: Test Workflow
on: push
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout
        uses: actions/checkout@v4
      - name: Run tests
        run: npm test
`

	workflowFile := filepath.Join(tmpDir, "test.yml")
	err = os.WriteFile(workflowFile, []byte(workflowContent), 0600)
	require.NoError(t, err, "Failed to write workflow file")

	// Process the file
	imported, _, err := processYAMLWorkflowImportWithSourceVersions(workflowFile)
	require.NoError(t, err, "Should process regular workflow without error")
	assert.False(t, imported.IsCopilotSetupSteps, "Regular workflow should not be marked as copilot-setup-steps")
	assert.Empty(t, imported.Services, "Should not extract services from this workflow")
	assert.Empty(t, imported.SetupSteps, "Regular workflow should not populate SetupSteps")
	require.Contains(t, imported.Jobs, "test", "Should contain test job")

	testJob, ok := imported.Jobs["test"].(map[string]any)
	require.True(t, ok, "test job should be a map")
	assert.Equal(t, "ubuntu-latest", testJob["runs-on"], "Should contain runs-on")
}

func TestImportCopilotSetupStepsInWorkflow(t *testing.T) {
	// Create a temporary directory structure
	tmpDir, err := os.MkdirTemp("", "import-copilot-setup-test*")
	require.NoError(t, err, "Failed to create temp directory")
	defer os.RemoveAll(tmpDir)

	// Create .github/workflows directory
	workflowsDir := filepath.Join(tmpDir, ".github", "workflows")
	err = os.MkdirAll(workflowsDir, 0755)
	require.NoError(t, err, "Failed to create workflows directory")

	// Create copilot-setup-steps.yml
	copilotSetupContent := `name: Copilot Setup Steps
on: workflow_dispatch
jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - name: Install gh-aw extension
        run: curl -fsSL https://raw.githubusercontent.com/github/gh-aw/refs/heads/main/install-gh-aw.sh | bash
      - name: Set up Node.js
        uses: actions/setup-node@v4
        with:
          node-version: "24"
`
	copilotSetupFile := filepath.Join(workflowsDir, "copilot-setup-steps.yml")
	err = os.WriteFile(copilotSetupFile, []byte(copilotSetupContent), 0600)
	require.NoError(t, err, "Failed to write copilot-setup-steps.yml")

	// Create a workflow that imports copilot-setup-steps.yml
	workflowContent := `---
name: Test Workflow
on: issue_comment
imports:
  - copilot-setup-steps.yml
engine: copilot
---

# Test Workflow

This workflow imports copilot-setup-steps.yml.
`
	workflowFile := filepath.Join(workflowsDir, "test-workflow.md")
	err = os.WriteFile(workflowFile, []byte(workflowContent), 0600)
	require.NoError(t, err, "Failed to write test workflow")

	// Read the workflow content
	content, err := os.ReadFile(workflowFile)
	require.NoError(t, err, "Failed to read workflow file")

	// Extract frontmatter from the workflow
	result, err := ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err, "Failed to extract frontmatter")

	// Process imports
	importsResult, err := ProcessImportsFromFrontmatterWithSource(result.Frontmatter, workflowsDir, nil, "", "")
	require.NoError(t, err, "Failed to process imports")

	// Verify that steps were extracted to structured YAMLWorkflowImports (without jobs or Markdown frontmatters)
	assert.Empty(t, importsResult.Frontmatters, "Should not record Markdown frontmatters for YAML-only import")
	require.Len(t, importsResult.YAMLWorkflowImports, 1, "Should record structured copilot-setup-steps YAML import")
	assert.True(t, importsResult.YAMLWorkflowImports[0].IsCopilotSetupSteps)
	assert.Empty(t, importsResult.YAMLWorkflowImports[0].Jobs, "Should not have jobs from copilot-setup-steps.yml")
	require.Len(t, importsResult.YAMLWorkflowImports[0].SetupSteps, 2)

	// Verify the copilot-setup steps contain expected content and no job-level fields
	assert.Equal(t, "Install gh-aw extension", importsResult.YAMLWorkflowImports[0].SetupSteps[0].(map[string]any)["name"], "Should contain install step")
	assert.Equal(t, "Set up Node.js", importsResult.YAMLWorkflowImports[0].SetupSteps[1].(map[string]any)["name"], "Should contain Node.js setup step")
	for _, raw := range importsResult.YAMLWorkflowImports[0].SetupSteps {
		stepMap, ok := raw.(map[string]any)
		require.True(t, ok, "each setup step should be a map")
		assert.NotContains(t, stepMap, "runs-on", "Should not contain runs-on in steps")
		assert.NotContains(t, stepMap, "permissions", "Should not contain permissions in steps")
	}
}
