//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsedFrontmatterCaching(t *testing.T) {
	tmpDir := testutil.TempDir(t, "frontmatter-cache-test")

	tests := []struct {
		name        string
		frontmatter string
		markdown    string
		wantPR      bool
	}{
		{
			name: "simple push trigger",
			frontmatter: `---
on: push
engine: copilot
---`,
			markdown: "# Test workflow\n\nTest content",
			wantPR:   false,
		},
		{
			name: "complex on section with pull_request",
			frontmatter: `---
on:
  pull_request:
    types: [opened, synchronize]
    branches: [main]
engine: copilot
---`,
			markdown: "# Test workflow\n\nTest content",
			wantPR:   true,
		},
		{
			name: "on section with draft filter",
			frontmatter: `---
on:
  pull_request:
    draft: true
engine: copilot
---`,
			markdown: "# Test workflow\n\nTest content",
			wantPR:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testContent := tt.frontmatter + "\n\n" + tt.markdown
			testFile := filepath.Join(tmpDir, "test-"+tt.name+".md")
			require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

			compiler := NewCompiler()
			workflowData, err := compiler.ParseWorkflowFile(testFile)
			require.NoError(t, err)
			require.NotNil(t, workflowData)

			assert.NotNil(t, workflowData.ParsedFrontmatter)
			assert.Equal(t, tt.wantPR, workflowData.Triggers.hasPullRequest)
		})
	}
}

func TestParsedTriggerFilters(t *testing.T) {
	tmpDir := testutil.TempDir(t, "frontmatter-filter-test")

	testContent := `---
on:
  pull_request:
    draft: false
    branches: [main]
engine: copilot
---

# Test workflow

Test content`

	testFile := filepath.Join(tmpDir, "test-filter.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)
	require.NoError(t, err)
	require.NotNil(t, workflowData)

	assert.True(t, workflowData.Triggers.hasPullRequest)

	// Verify the If condition was applied (draft filter should add a condition)
	assert.NotEmpty(t, workflowData.If, "If condition should be set by draft filter")
}
