//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveAmbientFolders(t *testing.T) {
	t.Parallel()

	t.Run("merges ordered imports first then main with deduplication", func(t *testing.T) {
		t.Parallel()

		data := &WorkflowData{}
		frontmatter := map[string]any{
			"ambient-folders": []any{".github/agents", "src/context"},
		}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path:        "shared/first.md",
					Frontmatter: map[string]any{"ambient-folders": []any{".squad", ".github/agents"}},
				},
				{
					Path:        "shared/second.md",
					Frontmatter: map[string]any{"ambient-folders": []any{".squad", ".config/agents"}},
				},
			},
		}

		resolvedAmbientFolders, resolveErr := resolveAmbientFolders(frontmatter, imports)
		require.NoError(t, resolveErr)
		data.AmbientFolders = resolvedAmbientFolders
		assert.Equal(t, ambientfolders.Config{
			Folders: []string{".squad", ".github/agents", ".config/agents", "src/context"},
		}, data.AmbientFolders)
	})

	t.Run("wraps wrong-type import error with import path", func(t *testing.T) {
		t.Parallel()

		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path:        "shared/bad-type.md",
					Frontmatter: map[string]any{"ambient-folders": "docs/shared"},
				},
			},
		}

		_, err := resolveAmbientFolders(nil, imports)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `import "shared/bad-type.md"`)
		assert.Contains(t, err.Error(), "ambient-folders has an unsupported type")
	})
}

func TestCompileAmbientFoldersInvalidPathFails(t *testing.T) {
	t.Parallel()

	t.Run("invalid imported path names import", func(t *testing.T) {
		t.Parallel()

		tmpDir := testutil.TempDir(t, "ambient-folders-slice-invalid-import-test")
		sharedDir := filepath.Join(tmpDir, "shared")
		require.NoError(t, os.MkdirAll(sharedDir, 0o755))

		sharedContent := `---
ambient-folders:
  - ../outside
---

# Invalid imported ambient folder
`
		require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "bad.md"), []byte(sharedContent), 0o600))

		workflowContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
imports:
  - shared/bad.md
---

# Invalid imported ambient folder test
`
		workflowFile := filepath.Join(tmpDir, "test-workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0o600))

		compiler := NewCompiler()
		err := compiler.CompileWorkflow(workflowFile)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `import "shared/bad.md"`)
		assert.Contains(t, err.Error(), "is not a relative path within the repository")
	})

	t.Run("invalid main dot-slash path reaches slice decoder", func(t *testing.T) {
		t.Parallel()

		tmpDir := testutil.TempDir(t, "ambient-folders-slice-invalid-main-test")
		workflowContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
ambient-folders:
  - ./.
---

# Invalid main ambient folder test
`
		workflowFile := filepath.Join(tmpDir, "test-workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0o600))

		compiler := NewCompiler()
		err := compiler.CompileWorkflow(workflowFile)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "is not a relative path within the repository")
	})
}
