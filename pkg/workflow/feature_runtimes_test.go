//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveRuntimes_ImportsAndMainOnlySeparation(t *testing.T) {
	c := NewCompiler()

	mainCfg, err := decodeMainRuntimes(map[string]any{
		"runtimes": map[string]any{
			"python": map[string]any{"version": "3.12"},
		},
	})
	require.NoError(t, err)

	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/node.md",
				Frontmatter: map[string]any{
					"runtimes": map[string]any{
						"node": map[string]any{
							"version":             "22",
							"run-install-scripts": true,
						},
					},
				},
			},
			{
				Path: "shared/override.md",
				Frontmatter: map[string]any{
					"runtimes": map[string]any{
						"node": map[string]any{
							"version": "24",
						},
					},
				},
			},
		},
	}

	resolved, err := c.resolveRuntimes(mainCfg, imports)
	require.NoError(t, err)
	assert.True(t, resolved.RunInstallScripts)
	assert.Equal(t, "24", resolved.Merged["node"].Version)
	assert.Equal(t, "3.12", resolved.Merged["python"].Version)
	assert.Len(t, resolved.Main, 1)
	assert.Equal(t, "3.12", resolved.Main["python"].Version)
	assert.NotContains(t, resolved.Main, "node")
}

func TestResolveRuntimes_WrapsImportDecodeError(t *testing.T) {
	c := NewCompiler()
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/bad-runtimes.md",
				Frontmatter: map[string]any{
					"runtimes": map[string]any{
						"node": map[string]any{"version": true},
					},
				},
			},
		},
	}

	_, err := c.resolveRuntimes(runtimes.Config{}, imports)
	require.Error(t, err)
	require.ErrorContains(t, err, `import "shared/bad-runtimes.md"`)
	require.ErrorContains(t, err, "runtimes.node.version")
}

func TestParseFrontmatterConfig_RuntimesRedirectsThroughSlice(t *testing.T) {
	t.Run("rejects malformed runtimes with frontmatterConfigError", func(t *testing.T) {
		_, err := ParseFrontmatterConfig(map[string]any{
			"runtimes": map[string]any{
				"node": map[string]any{"version": true},
			},
		})
		require.Error(t, err)
		var fcErr *frontmatterConfigError
		require.ErrorAs(t, err, &fcErr)
		assert.Equal(t, runtimes.FieldName, fcErr.field)
	})

	t.Run("does not mutate input frontmatter map", func(t *testing.T) {
		fm := map[string]any{
			"name": "test",
			"runtimes": map[string]any{
				"node": map[string]any{"version": 22},
			},
		}
		cfg, err := ParseFrontmatterConfig(fm)
		require.NoError(t, err)
		require.NotNil(t, cfg.RuntimesTyped)
		require.NotNil(t, cfg.RuntimesTyped.Node)
		assert.Equal(t, "22", cfg.RuntimesTyped.Node.Version)
		assert.Equal(t, 22, fm["runtimes"].(map[string]any)["node"].(map[string]any)["version"])
	})
}

func TestParseWorkflowFile_RuntimesSliceAndCompatViews(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, ".github", "workflows")
	sharedDir := filepath.Join(workflowsDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	sharedContent := `---
runtimes:
  node:
    version: "22"
    run-install-scripts: true
---
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "node-runtime.md"), []byte(sharedContent), 0o644))

	mainContent := `---
on: workflow_dispatch
strict: false
engine: copilot
imports:
  - shared/node-runtime.md
runtimes:
  python:
    version: "3.12"
---

Test workflow body.
`
	mainPath := filepath.Join(workflowsDir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o644))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)

	// Slice holds merged, main-only, and install-scripts views.
	assert.True(t, data.Slices.Runtimes.RunInstallScripts)
	assert.Equal(t, "22", data.Slices.Runtimes.Merged["node"].Version)
	assert.Equal(t, "3.12", data.Slices.Runtimes.Merged["python"].Version)
	assert.Len(t, data.Slices.Runtimes.Main, 1)
	assert.Equal(t, "3.12", data.Slices.Runtimes.Main["python"].Version)
	assert.NotContains(t, data.Slices.Runtimes.Main, "node")

	// Compatibility views on WorkflowData and ParsedFrontmatter match legacy expectations.
	assert.True(t, data.RunInstallScripts)
	assert.Equal(t, map[string]any{"version": "22", "run-install-scripts": true}, data.Runtimes["node"])
	assert.Equal(t, map[string]any{"version": "3.12"}, data.Runtimes["python"])

	require.NotNil(t, data.ParsedFrontmatter)
	require.NotNil(t, data.ParsedFrontmatter.RuntimesTyped)
	require.NotNil(t, data.ParsedFrontmatter.RuntimesTyped.Python)
	assert.Equal(t, "3.12", data.ParsedFrontmatter.RuntimesTyped.Python.Version)
	assert.Nil(t, data.ParsedFrontmatter.RuntimesTyped.Node, "main-only typed view must not inherit imported node runtime")
}

func TestParseWorkflowFile_RuntimesRelaxedExternalMarkdownImport(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, ".github", "workflows")
	docsDir := filepath.Join(tmpDir, ".github", "docs")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
	require.NoError(t, os.MkdirAll(docsDir, 0o755))

	externalDoc := `---
title: CI Notes
runtimes:
  node:
    version: "${{ github.aw.import-inputs.node-version }}"
    notes: "CI only"
---

External documentation imported with relaxed validation.
`
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "ci-notes.md"), []byte(externalDoc), 0o644))

	metadataDoc := `---
title: Runtime Notes
runtimes:
  node:
    version: false
    notes: "Not a runtime override"
---

Metadata-only runtime entry after filtering.
`
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "runtime-notes.md"), []byte(metadataDoc), 0o644))

	invalidOverride := `---
runtimes:
  node:
    version: [18, 22]
    action-repo: actions/setup-node
    run-install-scripts: true
  python:
    version: null
    action-repo: actions/setup-python
---

An invalid version must not become a default runtime override.
`
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "invalid-override.md"), []byte(invalidOverride), 0o644))

	mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - uses: ../docs/ci-notes.md
    with:
      node-version: "22"
  - ../docs/runtime-notes.md
  - ../docs/invalid-override.md
---

Test workflow body.
`
	mainPath := filepath.Join(workflowsDir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o644))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	assert.Equal(t, "22", data.Slices.Runtimes.Merged["node"].Version)
	assert.Equal(t, map[string]any{"version": "22"}, data.Runtimes["node"])
	assert.NotContains(t, data.Runtimes, "python")
	assert.True(t, data.RunInstallScripts)
}
