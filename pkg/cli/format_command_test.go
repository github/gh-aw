//go:build !integration

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatWorkflowContentAppliesCodemodsAndPreservesComments(t *testing.T) {
	t.Parallel()
	input := `---
timeout_minutes: 30 # migrate this
engine:
    model: test
    id: copilot
# Trigger comment
on:
    workflow_dispatch:
permissions:
    issues: read
    contents: read
---

# Workflow

Keep this Markdown exactly.
`

	formatted, _, err := formatWorkflowContentWithOptions(input, "workflow.md", GetAllCodemods(), false)
	require.NoError(t, err)

	assert.NotContains(t, formatted, "timeout_minutes:")
	assert.Contains(t, formatted, "timeout-minutes: 30 # migrate this")
	assert.Contains(t, formatted, "# Trigger comment")
	assert.Contains(t, formatted, "  workflow_dispatch:")
	assert.Less(t, strings.Index(formatted, "on:"), strings.Index(formatted, "permissions:"))
	assert.Less(t, strings.Index(formatted, "permissions:"), strings.Index(formatted, "engine:"))
	assert.Less(t, strings.Index(formatted, "  contents:"), strings.Index(formatted, "  issues:"))
	assert.Contains(t, formatted, "# Workflow\n\nKeep this Markdown exactly.")
}

func TestFormatWorkflowContentSkipsImageAssetAdvisory(t *testing.T) {
	t.Parallel()
	input := "---\nsafe-outputs:\n  upload-asset: null\n---\n"

	formatted, applied, err := formatWorkflowContentWithOptions(input, "workflow.md", GetAllCodemods(), false)
	require.NoError(t, err)
	assert.Contains(t, formatted, "upload-asset: null")
	assert.NotContains(t, applied, "upload-asset-image-advisory")
	assert.NotContains(t, applied, getImageAssetAdvisoryCodemod().Name)
}

func TestFormatWorkflowContentRoundTrips(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"nested lists and inline comment": `---
tools:
   web-fetch:
      allowed-domains:
       - example.com
on:
 workflow_dispatch:
engine: copilot # engine comment
---
Body with no trailing newline`,
		"standalone and nested comments": `---
# tools comment
tools:
  web-fetch:
    # domain comment
    allowed-domains: [example.com]
engine: copilot
---

# Body
`,
	}

	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			once, _, err := formatWorkflowContentWithOptions(input, "workflow.md", nil, false)
			require.NoError(t, err)
			twice, _, err := formatWorkflowContentWithOptions(once, "workflow.md", nil, false)
			require.NoError(t, err)

			assert.Equal(t, once, twice)
			assert.Contains(t, once, "comment")
		})
	}
}

func TestNormalizeFrontmatterDoesNotTreatBlockScalarAsDelimiter(t *testing.T) {
	t.Parallel()
	input := `---
description: |
  before
  ---
  after
engine: copilot
---
# Body`

	formatted, err := normalizeFrontmatter(input)
	require.NoError(t, err)

	assert.Contains(t, formatted, "  ---")
	assert.Contains(t, formatted, "  after")
	assert.Contains(t, formatted, "engine: copilot")
	assert.True(t, strings.HasSuffix(formatted, "\n# Body"))
}

func TestNormalizeFrontmatterUsesLogicalThenAlphabeticalFieldOrder(t *testing.T) {
	t.Parallel()
	input := `---
zzz: last
steps: []
bbb: middle
on: workflow_dispatch
aaa: first
permissions: read-all
network: defaults
---
`

	formatted, err := normalizeFrontmatter(input)
	require.NoError(t, err)

	expectedOrder := []string{
		"on:",
		"permissions:",
		"network:",
		"steps:",
		"aaa:",
		"bbb:",
		"zzz:",
	}
	previous := -1
	for _, field := range expectedOrder {
		index := strings.Index(formatted, field)
		require.Greater(t, index, previous, "%s was not in logical/alphabetical order:\n%s", field, formatted)
		previous = index
	}
}

func TestRunFormatFormatsSelectedWorkflow(t *testing.T) {
	t.Parallel()
	tempDir := t.TempDir()
	workflowPath := filepath.Join(tempDir, "example.md")
	input := "---\nengine: copilot\non:\n workflow_dispatch:\n---\n# Body"
	require.NoError(t, os.WriteFile(workflowPath, []byte(input), 0o644))

	err := runFormatCommand([]string{workflowPath}, tempDir, false, false, os.Stderr)
	require.NoError(t, err)

	formatted, err := os.ReadFile(workflowPath)
	require.NoError(t, err)
	assert.Equal(t, "---\non:\n  workflow_dispatch:\nengine: copilot\n---\n# Body", string(formatted))
}

func TestRunFormatOnlyFormatsAgenticWorkflowsInDirectory(t *testing.T) {
	t.Parallel()
	tempDir := t.TempDir()
	workflowPath := filepath.Join(tempDir, "workflow.md")
	documentationPath := filepath.Join(tempDir, "documentation.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte("---\nengine: copilot\non: push\n---\n# Body"), 0o644))
	require.NoError(t, os.WriteFile(documentationPath, []byte("# Documentation\n"), 0o644))

	err := runFormatCommand(nil, tempDir, false, false, os.Stderr)
	require.NoError(t, err)

	formatted, err := os.ReadFile(workflowPath)
	require.NoError(t, err)
	assert.Equal(t, "---\non: push\nengine: copilot\n---\n# Body", string(formatted))
	documentation, err := os.ReadFile(documentationPath)
	require.NoError(t, err)
	assert.Equal(t, "# Documentation\n", string(documentation))
}

func TestNewFormatCommand(t *testing.T) {
	t.Parallel()
	cmd := NewFormatCommand()

	assert.Equal(t, "format", cmd.Name())
	assert.NotNil(t, cmd.Flags().Lookup("dir"))
	assert.NotNil(t, cmd.Flags().Lookup("dry-run"))
	assert.NotNil(t, cmd.ValidArgsFunction)
}

func TestFormatDryRunDoesNotWriteOrScaffold(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "workflow.md")
	input := "---\ntools:\n  serena: [go]\non: workflow_dispatch\n---\n# Body\n"
	require.NoError(t, os.WriteFile(path, []byte(input), 0o644))

	var output bytes.Buffer
	cmd := NewFormatCommand()
	cmd.SetErr(&output)
	cmd.SetArgs([]string{"--dir", dir, "--dry-run"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, output.String(), "Would format "+path)
	assert.Contains(t, output.String(), "Serena")
	assert.Contains(t, output.String(), "Would scaffold "+filepath.Join(dir, "shared", "mcp", "serena.md"))
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, input, string(content))
	_, err = os.Stat(filepath.Join(dir, "shared", "mcp", "serena.md"))
	assert.True(t, os.IsNotExist(err))

	output.Reset()
	cmd = NewFormatCommand()
	cmd.SetErr(&output)
	cmd.SetArgs([]string{"--dir", dir})
	require.NoError(t, cmd.Execute())
	content, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(content), "shared/mcp/serena.md")
	_, err = os.Stat(filepath.Join(dir, "shared", "mcp", "serena.md"))
	require.NoError(t, err)
}

func TestFormatDryRunDoesNotWriteRemoteImportCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "workflow.md")
	input := `---
on: workflow_dispatch
imports:
  - uses: github/gh-aw/.github/workflows/shared/mcp/serena.md@abcdef0123456789abcdef0123456789abcdef01
engine: copilot
---
# Body
`
	normalized, err := normalizeFrontmatter(input)
	require.NoError(t, err)
	require.Equal(t, input, normalized)
	require.NoError(t, os.WriteFile(path, []byte(input), 0o644))

	var output bytes.Buffer
	cmd := NewFormatCommand()
	cmd.SetErr(&output)
	cmd.SetArgs([]string{"--dir", dir, "--dry-run"})
	require.NoError(t, cmd.Execute())
	assert.Empty(t, output.String())
	_, err = os.Stat(filepath.Join(dir, ".github", "aw", "imports"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(dir, ".github", "aw", "imports", ".gitattributes"))
	assert.True(t, os.IsNotExist(err))
}
