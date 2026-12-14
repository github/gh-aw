//go:build !integration

package workflow_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestModelAliasesFromImportedWorkflow verifies that a workflow can import a shared workflow
// and that compilation succeeds.
func TestModelAliasesFromImportedWorkflow(t *testing.T) {
	tempDir := testutil.TempDir(t, "models-import-test-*")

	// Shared workflow with no model alias declarations.
	sharedWorkflowPath := filepath.Join(tempDir, "shared-models.md")
	sharedWorkflowContent := `---
description: Shared Models
---

# Shared Models
`
	require.NoError(t, os.WriteFile(sharedWorkflowPath, []byte(sharedWorkflowContent), 0644))

	// Main workflow imports the shared file.
	mainWorkflowPath := filepath.Join(tempDir, "main-workflow.md")
	mainWorkflowContent := `---
on: issues
permissions:
  contents: read
  issues: read
strict: false
engine: copilot
imports:
  - shared-models.md
---

# Main Workflow
`
	require.NoError(t, os.WriteFile(mainWorkflowPath, []byte(mainWorkflowContent), 0644))

	compiler := workflow.NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(mainWorkflowPath), "workflow compilation should succeed")

	lockFilePath := stringutil.MarkdownToLockFile(mainWorkflowPath)
	lockFileContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "lock file should be readable")

	lockYAML := string(lockFileContent)

	assert.NotEmpty(t, lockYAML, "lock file should be non-empty after successful compilation")
}

// TestModelAliasesImportMergeOrder verifies the priority order:
// builtins < imported aliases < main workflow aliases.
func TestModelAliasesImportMergeOrder(t *testing.T) {
	t.Run("imported alias visible, main wins over import", func(t *testing.T) {
		imported := []map[string][]string{
			{
				"import-alias": {"import/model"},
				"shared-key":   {"import/shared"},
			},
		}
		mainModels := map[string][]string{
			"main-alias": {"main/model"},
			"shared-key": {"main/shared"},
		}

		merged := workflow.MergeImportedModelAliases(imported, mainModels)

		// Imported alias that main doesn't touch is visible.
		assert.Equal(t, []string{"import/model"}, merged["import-alias"],
			"import-alias from imported workflow should be in the merged map")

		// Main alias beats import for the same key.
		assert.Equal(t, []string{"main/shared"}, merged["shared-key"],
			"main workflow alias should win over imported alias for same key")

		// Main-only alias is present.
		assert.Equal(t, []string{"main/model"}, merged["main-alias"],
			"main-only alias should be present")

		// Builtins are still present.
		assert.NotEmpty(t, merged["sonnet"], "builtin sonnet should still be present")
		assert.NotEmpty(t, merged["agent"], "builtin agent should still be present")
	})
}
