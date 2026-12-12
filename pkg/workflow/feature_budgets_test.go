//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBudgetsSlice_ImportPrecedenceAndCompatibility(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "first.md"), []byte(`---
max-turns: 15
max-runs: 30
max-ai-credits: 20K
max-turn-cache-misses: 4
max-tool-denials: 6
max-tool-calls: 100
---
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "second.md"), []byte(`---
max-turns: 99
max-runs: 88
max-ai-credits: 500
max-turn-cache-misses: 9
max-tool-denials: 11
max-tool-calls: 250
---
`), 0o600))

	mainPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine:
  id: copilot
  copilot-sdk: true
max-turn-cache-misses: 2
imports:
  - shared/first.md
  - shared/second.md
---

Run with imported budgets.
`), 0o600))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)

	assert.Equal(t, budgets.Config{
		MaxTurns:           "15",
		MaxRuns:            30,
		MaxAICredits:       budgets.CreditLimit{Numeric: 20000},
		MaxTurnCacheMisses: 2,
		MaxToolDenials:     "6",
		MaxToolCalls:       "100",
	}, data.Slices.Budgets)

	require.NotNil(t, data.EngineConfig)
	assert.Equal(t, "15", data.EngineConfig.MaxTurns)
	assert.Equal(t, 30, data.EngineConfig.MaxRuns)
	assert.Equal(t, int64(20000), data.EngineConfig.MaxAICredits)
	assert.Equal(t, 2, data.EngineConfig.MaxTurnCacheMisses)
	assert.Equal(t, "6", data.EngineConfig.MaxToolDenials)
	assert.Equal(t, "100", data.EngineConfig.MaxToolCalls)
}

func TestBudgetsSlice_ExpressionMaxAICreditsPreservedInSlice(t *testing.T) {
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowString(`---
on: workflow_dispatch
engine: copilot
max-ai-credits: "${{ inputs.budget }}"
---

Run with expression budget.
`, "expr-budget.md")
	require.NoError(t, err)

	assert.Equal(t, budgets.CreditLimit{Expression: "${{ inputs.budget }}"}, data.Slices.Budgets.MaxAICredits)
	require.NotNil(t, data.EngineConfig)
	assert.Zero(t, data.EngineConfig.MaxAICredits)
}

func TestBudgetsSlice_ImportedZeroPreservesDefaults(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "first.md"), []byte(`---
max-turns: 0
max-tool-denials: 0
---
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "second.md"), []byte(`---
max-turns: 15
max-tool-denials: 9
max-tool-calls: 100
---
`), 0o600))
	mainPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine:
  id: copilot
  copilot-sdk: true
imports:
  - first.md
  - second.md
---

Run with budget defaults.
`), 0o600))

	data, err := NewCompiler().ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	assert.Empty(t, data.Slices.Budgets.MaxTurns)
	assert.Empty(t, data.Slices.Budgets.MaxToolDenials)
	assert.Equal(t, "100", data.Slices.Budgets.MaxToolCalls)
}

func TestBudgetsSlice_InvalidMainMaxAICreditsFailsWithLocation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad-credits.md")
	// Passes JSON schema regex (^[1-9][0-9]*[kKmM]?$) so compilation exercises budgets.Decode.
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: copilot
max-ai-credits: 9223372036854776K
---

Overflowing credit limit.
`), 0o600))

	compiler := NewCompiler()
	_, err := compiler.ParseWorkflowFile(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max-ai-credits")
	assert.Contains(t, err.Error(), ":4:1: error:")
	firstLine, _, _ := strings.Cut(err.Error(), "\n")
	assert.NotContains(t, firstLine, "9223372036854776K")
}

func TestBudgetsSlice_RelaxedImportIgnoresInvalidBudget(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.md"), []byte(`---
max-turns: placeholder
max-ai-credits: 20K
---
`), 0o600))

	mainPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
max-turns: 10
imports:
  - notes.md
---

Run with relaxed import.
`), 0o600))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	assert.Equal(t, "10", data.Slices.Budgets.MaxTurns)
	assert.Equal(t, int64(20000), data.Slices.Budgets.MaxAICredits.Numeric)
}

func TestBudgetsSlice_DryRunPreservesImportedCreditExpression(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "budget.md"), []byte(`---
max-ai-credits: "${{ inputs.budget }}"
---
`), 0o600))

	mainPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
max-daily-ai-credits: 25
imports:
  - shared/budget.md
---

Run dry-run with imported expression budget.
`), 0o600))

	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	compiler.SetApprove(true)
	compiler.SetDryRun(true)
	require.NoError(t, compiler.CompileWorkflow(mainPath))

	lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), "GH_AW_MAX_AI_CREDITS: ${{ inputs.budget }}")
	assert.NotContains(t, string(lock), `GH_AW_MAX_AI_CREDITS: "25"`)
}
