//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseWorkflowRejectsUnavailableTopLevelEnvContext(t *testing.T) {
	workflow := `---
name: Invalid top-level env
on: workflow_dispatch
engine: copilot
env:
  PLAYWRIGHT_BROWSERS_PATH: ${{ runner.temp }}/gh-aw/playwright-browsers
---

# Test
`

	compiler := NewCompiler(WithNoEmit(true))
	_, err := compiler.ParseWorkflowString(workflow, "test.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "env.PLAYWRIGHT_BROWSERS_PATH")
	assert.Contains(t, err.Error(), "unavailable outside jobs: runner")
}

func TestMergeWorkflowEnvValidatesUnresolvableImportedEnv(t *testing.T) {
	compiler := NewCompiler(WithNoEmit(true))
	workflowData := &WorkflowData{}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:        "shared/env.md",
				Frontmatter: map[string]any{"env": map[string]any{"A": "${{ env.UNDEFINED }}"}},
			},
		},
	}

	err := compiler.mergeWorkflowEnv(map[string]any{}, workflowData, importsResult)
	require.Error(t, err)
	var validationErr *WorkflowValidationError
	require.ErrorAs(t, err, &validationErr)
	assert.Equal(t, "env.A", validationErr.Field)
	assert.Contains(t, err.Error(), "env.A")
	assert.Contains(t, err.Error(), "unavailable outside jobs: env")
}

func TestMergeWorkflowEnvValidatesRawImportedRunnerContext(t *testing.T) {
	compiler := NewCompiler(WithNoEmit(true))
	workflowData := &WorkflowData{}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:        "shared/env.md",
				Frontmatter: map[string]any{"env": map[string]any{"PLAYWRIGHT_BROWSERS_PATH": "${{ runner.temp }}/browsers"}},
			},
		},
	}

	err := compiler.mergeWorkflowEnv(map[string]any{}, workflowData, importsResult)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "env.PLAYWRIGHT_BROWSERS_PATH")
	assert.Contains(t, err.Error(), "unavailable outside jobs: runner")
}
