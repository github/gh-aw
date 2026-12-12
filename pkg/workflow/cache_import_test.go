//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImportedCacheGeneratesStepsAndEnablesCacheWrites(t *testing.T) {
	tmpDir := t.TempDir()
	sharedDir := filepath.Join(tmpDir, ".github", "workflows", "shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		t.Fatal(err)
	}

	sharedWorkflow := `---
cache:
  key: probe-${{ runner.os }}-v1
  path:
    - ~/probe-dir
---
`
	if err := os.WriteFile(filepath.Join(sharedDir, "cache.md"), []byte(sharedWorkflow), 0644); err != nil {
		t.Fatal(err)
	}

	mainWorkflow := `---
on: workflow_dispatch
permissions:
  contents: read
safe-outputs:
  add-comment:
imports:
  - shared/cache.md
cache:
  key: local-${{ runner.os }}-v1
  path: ./local-cache
engine: claude
strict: false
---
Say hello in a comment.
`
	mainPath := filepath.Join(tmpDir, ".github", "workflows", "imported.md")
	if err := os.MkdirAll(filepath.Dir(mainPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte(mainWorkflow), 0644); err != nil {
		t.Fatal(err)
	}

	if err := NewCompiler().CompileWorkflow(mainPath); err != nil {
		t.Fatalf("CompileWorkflow() error = %v", err)
	}
	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(mainPath))
	if err != nil {
		t.Fatal(err)
	}

	lock := string(lockContent)
	if got := strings.Count(lock, "uses: actions/cache"); got != 4 {
		t.Errorf("expected cache and restore steps for both configurations, got %d actions/cache steps", got)
	}
	if !strings.Contains(lock, "key: probe-${{ runner.os }}-v1") {
		t.Error("compiled workflow is missing the imported cache key")
	}
	if !strings.Contains(lock, "key: local-${{ runner.os }}-v1") {
		t.Error("compiled workflow is missing the main workflow cache key")
	}
	if strings.Contains(lock, "cache-mode: read") {
		t.Error("agent job should not remain read-only when a dependency cache is configured")
	}
}

func TestImportedCacheMergesInOrderAndEnvSourcesTrackImportsAndOverrides(t *testing.T) {
	tmpDir := t.TempDir()
	sharedDir := filepath.Join(tmpDir, ".github", "workflows", "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "first.md"), []byte(`---
env:
  FIRST_VAR: from-first
  SHARED_VAR: from-first-import
cache:
  key: first-${{ runner.os }}-v1
  path: ./first-cache
---
`), 0644))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "second.md"), []byte(`---
env:
  SECOND_VAR: from-second
cache:
  - key: second-a-${{ runner.os }}-v1
    path: ./second-a
  - key: second-b-${{ runner.os }}-v1
    path: ./second-b
---
`), 0644))

	mainPath := filepath.Join(tmpDir, ".github", "workflows", "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
imports:
  - shared/first.md
  - shared/second.md
env:
  SHARED_VAR: from-main
cache:
  key: main-${{ runner.os }}-v1
  path: ./main-cache
engine: claude
strict: false
---
Run check.
`), 0644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(mainPath))
	lockBytes, err := os.ReadFile(stringutil.MarkdownToLockFile(mainPath))
	require.NoError(t, err)
	lock := string(lockBytes)

	idxFirst := strings.Index(lock, "key: first-${{ runner.os }}-v1")
	idxSecondA := strings.Index(lock, "key: second-a-${{ runner.os }}-v1")
	idxSecondB := strings.Index(lock, "key: second-b-${{ runner.os }}-v1")
	idxMain := strings.Index(lock, "key: main-${{ runner.os }}-v1")
	assert.Greater(t, idxFirst, -1)
	assert.Greater(t, idxSecondA, idxFirst)
	assert.Greater(t, idxSecondB, idxSecondA)
	assert.Greater(t, idxMain, idxSecondB)

	assert.Contains(t, lock, "FIRST_VAR: from-first")
	assert.Contains(t, lock, "SECOND_VAR: from-second")
	assert.Contains(t, lock, "SHARED_VAR: from-main")
	assert.Contains(t, lock, "#   - FIRST_VAR: shared/first.md")
	assert.Contains(t, lock, "#   - SECOND_VAR: shared/second.md")
	assert.Contains(t, lock, "#   - SHARED_VAR: (main workflow)")
}

func TestMergeImportedCachesSkipsEmptyMapAndRejectsInvalidShape(t *testing.T) {
	compiler := NewCompiler()

	t.Run("skips empty cache map without overwriting main cache", func(t *testing.T) {
		workflowData := &WorkflowData{Cache: "cache:\n  key: main-only\n  path: ./main\n"}
		err := compiler.mergeImportedCaches(
			map[string]any{"cache": map[string]any{"key": "main-only", "path": "./main"}},
			workflowData,
			[]parser.ImportedFrontmatter{
				{Path: "shared/empty.md", Frontmatter: map[string]any{"cache": map[string]any{}}},
			},
		)
		require.NoError(t, err)
		assert.Equal(t, "cache:\n  key: main-only\n  path: ./main\n", workflowData.Cache)
	})

	t.Run("rejects invalid imported cache shape", func(t *testing.T) {
		workflowData := &WorkflowData{}
		err := compiler.mergeImportedCaches(
			map[string]any{},
			workflowData,
			[]parser.ImportedFrontmatter{
				{Path: "shared/bad.md", Frontmatter: map[string]any{"cache": "invalid"}},
			},
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid imported cache configuration")
	})
}
