//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTriggerAccessNormalAndDryRunCompile(t *testing.T) {
	dir := t.TempDir()
	sharedPath := filepath.Join(dir, "shared-bots.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
on:
  bots:
    - dependabot[bot]
---
`), 0o600))

	mainPath := filepath.Join(dir, "trigger-access.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on:
  issues:
    types: [opened]
  roles: [admin, write]
  allow-bot-authored-trigger-comment: true
imports:
  - shared-bots.md
user-rate-limit:
  max-runs-per-window: 4
  window: 30
engine: copilot
strict: false
permissions:
  contents: read
---

# Trigger Access Workflow
`), 0o600))

	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	compiler.SetApprove(true)

	require.NoError(t, compiler.CompileWorkflow(mainPath))
	normalLock, err := os.ReadFile(stringutil.MarkdownToLockFile(mainPath))
	require.NoError(t, err)
	normalStr := string(normalLock)

	assert.Contains(t, normalStr, `GH_AW_REQUIRED_ROLES: "admin,write"`)
	assert.Contains(t, normalStr, `GH_AW_ALLOWED_BOTS: "dependabot[bot]"`)
	assert.Contains(t, normalStr, `GH_AW_ALLOW_BOT_AUTHORED_TRIGGER_COMMENT: "true"`)
	assert.Contains(t, normalStr, `GH_AW_RATE_LIMIT_MAX: "4"`)
	assert.Contains(t, normalStr, `GH_AW_RATE_LIMIT_WINDOW: "30"`)
	assert.Contains(t, normalStr, `GH_AW_RATE_LIMIT_EVENTS: "issues"`)

	compiler.SetDryRun(true)
	require.NoError(t, compiler.CompileWorkflow(mainPath))
	dryRunLock, err := os.ReadFile(stringutil.MarkdownToLockFile(mainPath))
	require.NoError(t, err)
	dryRunStr := string(dryRunLock)

	assert.Contains(t, dryRunStr, `GH_AW_REQUIRED_ROLES: "admin"`)
	assert.NotContains(t, dryRunStr, `GH_AW_ALLOWED_BOTS:`)
	assert.Contains(t, dryRunStr, `GH_AW_RATE_LIMIT_MAX: "4"`)
}

func TestResolveTriggerAccessImportsAndErrors(t *testing.T) {
	t.Run("ignores non-mapping imported on and merges valid imported bots in order", func(t *testing.T) {
		compiler := NewCompiler()
		data := &WorkflowData{}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{Path: "non-workflow.md", Frontmatter: map[string]any{"on": true}},
				{Path: "bots-a.md", Frontmatter: map[string]any{"on": map[string]any{"bots": []any{"dependabot[bot]"}}}},
				{Path: "bots-b.md", Frontmatter: map[string]any{"on": map[string]any{"bots": []any{"copilot"}}}},
			},
		}
		err := compiler.resolveTriggerAccess(map[string]any{
			"on": map[string]any{"roles": []any{"admin", "write"}},
		}, data, imports)
		require.NoError(t, err)
		assert.Equal(t, []string{"admin", "write"}, data.Slices.TriggerAccess.Roles)
		assert.Equal(t, []string{
			"dependabot[bot]",
			"copilot-swe-agent",
			"Copilot",
			"copilot",
			"@app/copilot-swe-agent",
		}, data.Slices.TriggerAccess.Bots)
	})

	t.Run("wraps imported on.bots decode error with import path", func(t *testing.T) {
		compiler := NewCompiler()
		data := &WorkflowData{}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{Path: "bad-bots.md", Frontmatter: map[string]any{"on": map[string]any{"bots": 42}}},
			},
		}
		err := compiler.resolveTriggerAccess(map[string]any{}, data, imports)
		require.ErrorContains(t, err, `import "bad-bots.md"`)
		require.ErrorContains(t, err, "on.bots must be a string or list of strings")
	})
}
