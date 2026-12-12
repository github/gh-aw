//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcurrencyJobDiscriminatorImport(t *testing.T) {
	tempDir := t.TempDir()
	sharedPath := filepath.Join(tempDir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
concurrency:
  job-discriminator: ${{ inputs.shared_id }}
---

Shared concurrency configuration.
`), 0o644))

	tests := []struct {
		name                  string
		mainConcurrency       string
		expectedDiscriminator string
	}{
		{
			name:                  "uses imported discriminator",
			expectedDiscriminator: "${{ inputs.shared_id }}",
		},
		{
			name: "main workflow wins",
			mainConcurrency: `concurrency:
  job-discriminator: ${{ inputs.main_id }}
`,
			expectedDiscriminator: "${{ inputs.main_id }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mainPath := filepath.Join(tempDir, tt.name+".md")
			content := "---\non: workflow_dispatch\nimports:\n  - shared.md\n" + tt.mainConcurrency + "---\n\nMain workflow.\n"
			require.NoError(t, os.WriteFile(mainPath, []byte(content), 0o644))

			data, err := NewCompiler().ParseWorkflowFile(mainPath)
			require.NoError(t, err)
			assert.Equal(t, tt.expectedDiscriminator, data.ConcurrencyJobDiscriminator)
		})
	}
}

func TestConcurrencyGroupImport(t *testing.T) {
	tempDir := t.TempDir()
	sharedPath := filepath.Join(tempDir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
concurrency:
  group: ${{ github.workflow }}-${{ inputs.shared_id }}
---

Shared concurrency configuration.
`), 0o644))

	tests := []struct {
		name            string
		mainConcurrency string
		expectedGroup   string
	}{
		{
			name:          "uses imported group",
			expectedGroup: "${{ github.workflow }}-${{ inputs.shared_id }}",
		},
		{
			name: "main workflow wins",
			mainConcurrency: `concurrency:
  group: ${{ github.workflow }}-${{ inputs.main_id }}
`,
			expectedGroup: "${{ github.workflow }}-${{ inputs.main_id }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mainPath := filepath.Join(tempDir, tt.name+".md")
			content := "---\non: workflow_dispatch\nimports:\n  - shared.md\n" + tt.mainConcurrency + "---\n\nMain workflow.\n"
			require.NoError(t, os.WriteFile(mainPath, []byte(content), 0o644))

			data, err := NewCompiler().ParseWorkflowFile(mainPath)
			require.NoError(t, err)
			assert.Contains(t, data.Concurrency, "group")
			assert.Contains(t, data.Concurrency, tt.expectedGroup)
		})
	}
}

func TestSharedWorkflowConcurrencyValidationInSubdirectory(t *testing.T) {
	tempDir := t.TempDir()
	sharedDir := filepath.Join(tempDir, ".github", "workflows", "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))
	sharedPath := filepath.Join(sharedDir, "invalid.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
concurrency:
  cancel-in-progress: true
---

Unsupported shared concurrency.
`), 0o644))

	mainPath := filepath.Join(tempDir, "main.md")
	content := "---\non: workflow_dispatch\nimports:\n  - .github/workflows/shared/invalid.md\n---\n\nMain workflow.\n"
	require.NoError(t, os.WriteFile(mainPath, []byte(content), 0o644))

	_, err := NewCompiler().ParseWorkflowFile(mainPath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported key: cancel-in-progress")
}

func TestConcurrencyImport_FirstImportWinsAndCombinesWithMainDiscriminator(t *testing.T) {
	tempDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "first.md"), []byte(`---
concurrency:
  group: first-group
  job-discriminator: ${{ inputs.first_id }}
---
First shared workflow.
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "second.md"), []byte(`---
concurrency:
  group: second-group
  job-discriminator: ${{ inputs.second_id }}
---
Second shared workflow.
`), 0o644))

	t.Run("first import wins for both group and job-discriminator", func(t *testing.T) {
		mainPath := filepath.Join(tempDir, "first-wins.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
imports:
  - first.md
  - second.md
---
Main workflow.
`), 0o644))

		data, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		assert.Contains(t, data.Concurrency, "first-group")
		assert.NotContains(t, data.Concurrency, "second-group")
		assert.Equal(t, "${{ inputs.first_id }}", data.ConcurrencyJobDiscriminator)
	})

	t.Run("main job-discriminator only still inherits imported concurrency group", func(t *testing.T) {
		mainPath := filepath.Join(tempDir, "main-discriminator-only.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
imports:
  - first.md
  - second.md
concurrency:
  job-discriminator: ${{ inputs.main_id }}
---
Main workflow.
`), 0o644))

		data, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		assert.Contains(t, data.Concurrency, "first-group")
		assert.Equal(t, "${{ inputs.main_id }}", data.ConcurrencyJobDiscriminator)
	})
}

func TestImportedPermissions_OrderedFrontmatterValidation(t *testing.T) {
	tempDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "first.md"), []byte(`---
permissions:
  actions: read
---
First shared workflow.
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "second.md"), []byte(`---
permissions:
  issues: read
---
Second shared workflow.
`), 0o644))

	t.Run("passes when main grants all imported permissions", func(t *testing.T) {
		mainPath := filepath.Join(tempDir, "ok.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
strict: false
permissions:
  contents: read
  actions: read
  issues: read
imports:
  - first.md
  - second.md
---
Main workflow.
`), 0o644))

		_, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.NoError(t, err)
	})

	t.Run("fails when main omits permission required by a later import", func(t *testing.T) {
		mainPath := filepath.Join(tempDir, "missing.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
strict: false
permissions:
  contents: read
  actions: read
imports:
  - first.md
  - second.md
---
Main workflow.
`), 0o644))

		_, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.ErrorContains(t, err, "Missing permissions:")
		require.ErrorContains(t, err, "issues: read")
	})
}
