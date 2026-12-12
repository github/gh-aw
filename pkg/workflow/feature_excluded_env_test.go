//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveExcludedEnv(t *testing.T) {
	t.Run("merges main and ordered imports without mutating frontmatter", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		mainFM := map[string]any{
			"excluded-env": []any{"OTEL_EXPORTER_OTLP_HEADERS", "SHARED_TOKEN"},
		}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/a.md",
					Frontmatter: map[string]any{
						"excluded-env": []any{"WORKFLOW_PRIVATE_HEADER", "SHARED_TOKEN"},
					},
				},
				{
					Path:        "shared/empty.md",
					Frontmatter: map[string]any{"engine": "copilot"},
				},
			},
		}

		require.NoError(t, c.resolveExcludedEnv(mainFM, data, imports))
		assert.Equal(t, []string{
			"OTEL_EXPORTER_OTLP_HEADERS",
			"SHARED_TOKEN",
			"WORKFLOW_PRIVATE_HEADER",
		}, excludedEnvNames(data))
		assert.Equal(t, []any{"OTEL_EXPORTER_OTLP_HEADERS", "SHARED_TOKEN"}, mainFM["excluded-env"])
	})

	t.Run("handles nil frontmatter and nil imports", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		require.NoError(t, c.resolveExcludedEnv(nil, data, nil))
		assert.Nil(t, excludedEnvNames(data))
	})

	t.Run("returns decode error on malformed main excluded-env", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		err := c.resolveExcludedEnv(map[string]any{"excluded-env": "NOT_A_LIST"}, data, nil)
		require.ErrorContains(t, err, "excluded-env must be a list of strings")
	})

	t.Run("wraps import path on malformed imported excluded-env", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/bad.md",
					Frontmatter: map[string]any{
						"excluded-env": []any{123},
					},
				},
			},
		}
		err := c.resolveExcludedEnv(map[string]any{}, data, imports)
		require.ErrorContains(t, err, `import "shared/bad.md"`)
		require.ErrorContains(t, err, "excluded-env list items must be strings")
	})
}

func TestCompileExcludedEnvMergedFromImportAndMain(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	sharedContent := `---
excluded-env:
  - WORKFLOW_PRIVATE_HEADER
---
Shared instructions.
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "exclusions.md"), []byte(sharedContent), 0o600))

	mainPath := filepath.Join(dir, "main.md")
	mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - shared/exclusions.md
excluded-env:
  - OTEL_EXPORTER_OTLP_HEADERS
---
Say hello.
`
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o600))

	c := NewCompiler()
	require.NoError(t, c.CompileWorkflow(mainPath))

	lockBytes, err := os.ReadFile(filepath.Join(dir, "main.lock.yml"))
	require.NoError(t, err)
	lock := string(lockBytes)
	assert.Contains(t, lock, "--exclude-env OTEL_EXPORTER_OTLP_HEADERS")
	assert.Contains(t, lock, "--exclude-env WORKFLOW_PRIVATE_HEADER")
}

func TestCompileExcludedEnvRejectsMalformedMarkdownImport(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports: [shared.md]
---
Say hello.
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
excluded-env: HOST_ONLY
---
Shared instructions.
`), 0o600))

	err := NewCompiler().CompileWorkflow(mainPath)
	require.ErrorContains(t, err, `import "shared.md"`)
	require.ErrorContains(t, err, "excluded-env must be a list of strings")
}
