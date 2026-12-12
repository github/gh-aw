//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveSecretMasking(t *testing.T) {
	t.Run("merges main steps first followed by imports in order", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		frontmatter := map[string]any{
			"secret-masking": map[string]any{
				"steps": []any{
					map[string]any{"name": "Main mask", "run": "echo main"},
				},
			},
		}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/first.md",
					Frontmatter: map[string]any{
						"secret-masking": map[string]any{
							"steps": []any{
								map[string]any{"name": "First import 1", "run": "echo f1"},
								map[string]any{"name": "First import 2", "run": "echo f2"},
							},
						},
					},
				},
				{
					Path: "shared/second.md",
					Frontmatter: map[string]any{
						"secret-masking": map[string]any{
							"steps": []any{
								map[string]any{"name": "Second import", "run": "echo s1"},
							},
						},
					},
				},
			},
		}

		require.NoError(t, c.resolveSecretMasking(frontmatter, data, imports))
		steps := secretMaskingSteps(data)
		require.Len(t, steps, 4)
		assert.Equal(t, "Main mask", steps[0]["name"])
		assert.Equal(t, "First import 1", steps[1]["name"])
		assert.Equal(t, "First import 2", steps[2]["name"])
		assert.Equal(t, "Second import", steps[3]["name"])
		assert.True(t, hasSecretMaskingSteps(data))
	})

	t.Run("rejects malformed imported secret-masking naming the import", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/bad-masking.md",
					Frontmatter: map[string]any{
						"secret-masking": map[string]any{
							"steps": "not-a-list",
						},
					},
				},
			},
		}

		err := c.resolveSecretMasking(nil, data, imports)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `import "shared/bad-masking.md":`)
		assert.Contains(t, err.Error(), "secret-masking.steps must be a list of objects")
	})

	t.Run("validates per-import step placement with 0-based indices", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		frontmatter := map[string]any{
			"secret-masking": map[string]any{
				"steps": []any{
					map[string]any{"name": "Valid main 1", "run": "echo ok1"},
					map[string]any{"name": "Valid main 2", "run": "echo ok2"},
				},
			},
		}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/sandboxed.md",
					Frontmatter: map[string]any{
						"secret-masking": map[string]any{
							"steps": []any{
								map[string]any{"run": "echo hi", "network": map[string]any{}},
							},
						},
					},
				},
			},
		}

		err := c.resolveSecretMasking(frontmatter, data, imports)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "secret-masking.steps[0]")
		assert.Contains(t, err.Error(), "would run without AWF")
	})

	t.Run("zero-value and nil WorkflowData helpers are safe", func(t *testing.T) {
		assert.Nil(t, secretMaskingSteps(nil))
		assert.False(t, hasSecretMaskingSteps(nil))
		assert.Nil(t, secretMaskingSteps(&WorkflowData{}))
		assert.False(t, hasSecretMaskingSteps(&WorkflowData{}))
		assert.NoError(t, validateSecretMaskingStepPlacement(secretmasking.Config{}, nil))
	})
}

func TestSecretMaskingCompileImportedOrderAndMalformedError(t *testing.T) {
	t.Run("compiles main step before imported steps in import order", func(t *testing.T) {
		dir := testutil.TempDir(t, "secret-masking-order")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-a.md"), []byte(`---
secret-masking:
  steps:
    - name: Imported Mask A1
      run: echo mask-a1
    - name: Imported Mask A2
      run: echo mask-a2
---
`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-b.md"), []byte(`---
secret-masking:
  steps:
    - name: Imported Mask B1
      run: echo mask-b1
---
`), 0o600))

		workflowFile := filepath.Join(dir, "workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: claude
imports:
  - ./shared-a.md
  - ./shared-b.md
secret-masking:
  steps:
    - name: Main Mask
      run: echo mask-main
---

# Secret masking order test
`), 0o600))

		c := NewCompiler()
		require.NoError(t, c.CompileWorkflow(workflowFile))

		lockBytes, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowFile))
		require.NoError(t, err)
		lock := string(lockBytes)

		idxMain := strings.Index(lock, "name: Main Mask")
		idxA1 := strings.Index(lock, "name: Imported Mask A1")
		idxA2 := strings.Index(lock, "name: Imported Mask A2")
		idxB1 := strings.Index(lock, "name: Imported Mask B1")
		require.Positive(t, idxMain)
		assert.Less(t, idxMain, idxA1)
		assert.Less(t, idxA1, idxA2)
		assert.Less(t, idxA2, idxB1)
	})

	t.Run("malformed imported secret-masking fails compile naming the import", func(t *testing.T) {
		dir := testutil.TempDir(t, "secret-masking-malformed-import")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-bad.md"), []byte(`---
secret-masking:
  steps:
    - "not-a-step-object"
---
`), 0o600))

		workflowFile := filepath.Join(dir, "workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: claude
imports:
  - ./shared-bad.md
---

# Malformed imported secret masking
`), 0o600))

		err := NewCompiler().CompileWorkflow(workflowFile)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `import "./shared-bad.md":`)
		assert.Contains(t, err.Error(), "secret-masking.steps[0] must be an object")
	})
}
