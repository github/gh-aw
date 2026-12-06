package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

func TestExtractMarkdownBodyPreservesExistingBehavior(t *testing.T) {
	for _, source := range []string{
		"  Plain Markdown.\n\n",
		"# Plain\r\n\r\nMarkdown.\r\n",
		"---\nmodel: gpt-5\n---\n\nPrompt.\n",
		"---\r\nmodel: gpt-5\r\n---\r\n\r\nFirst.\r\nSecond.\r\n",
	} {
		expected, err := ExtractMarkdownContent(source)
		require.NoError(t, err)
		actual, err := ExtractMarkdownBody(source)
		require.NoError(t, err)
		require.Equal(t, expected, actual)
	}
	body, err := ExtractMarkdownBody("---\nmodel: *imported\n---\nPrompt.\n")
	require.NoError(t, err)
	require.Equal(t, "Prompt.", body)
}

func TestFrontmatterConstants(t *testing.T) {
	dir := testutil.TempDir(t, "constants-*")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "defaults.md"), []byte(`---
constants:
  model: &fleet-model gpt-5
  count: &count 12
  enabled: &enabled false
  runners: &runners [ubuntu-latest, windows-latest]
model: *fleet-model
---
`), 0600))
	source := `---
imports: [defaults.md]
on:
  workflow_call:
    inputs:
      chosen-model:
        type: string
        default: *fleet-model
      count:
        type: number
        default: *count
      enabled:
        type: boolean
        default: *enabled
runs-on: *runners
engine:
  model: ${{ inputs.chosen-model }}
---
Prompt.
`
	result, err := ExtractFrontmatterFromContent(source, WithFrontmatterImports(dir, nil))
	require.NoError(t, err)
	inputs := result.Frontmatter["on"].(map[string]any)["workflow_call"].(map[string]any)["inputs"].(map[string]any)
	require.Equal(t, "gpt-5", inputs["chosen-model"].(map[string]any)["default"])
	require.EqualValues(t, 12, inputs["count"].(map[string]any)["default"])
	require.Equal(t, false, inputs["enabled"].(map[string]any)["default"])
	require.Equal(t, []any{"ubuntu-latest", "windows-latest"}, result.Frontmatter["runs-on"])
	require.Equal(t, "${{ inputs.chosen-model }}", result.Frontmatter["engine"].(map[string]any)["model"])
	require.Equal(t, "Prompt.", result.Markdown)
	require.Equal(t, strings.Split(strings.TrimSuffix(strings.TrimPrefix(strings.Split(source, "---")[1], "\n"), "\n"), "\n"), result.FrontmatterLines)
}

func TestFrontmatterConstantsLocal(t *testing.T) {
	result, err := ExtractFrontmatterFromContent(`---
constants:
  timeout: &timeout 15
timeout-minutes: *timeout
---
Prompt.
`)
	require.NoError(t, err)
	require.EqualValues(t, 15, result.Frontmatter["timeout-minutes"])
}

func TestFrontmatterConstantsNested(t *testing.T) {
	dir := testutil.TempDir(t, "nested-constants-*")
	require.NoError(t, os.Mkdir(filepath.Join(dir, "shared"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "base.md"), []byte("---\nconstants:\n  model: &model gpt-5\n---\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "wrapper.md"), []byte("---\nimports: [./base.md]\nconstants:\n  inherited: &inherited {model: *model}\n---\n"), 0600))
	result, err := ExtractFrontmatterFromContent("---\nimports: [shared/wrapper.md]\nmetadata: *inherited\n---\nPrompt.\n", WithFrontmatterImports(dir, nil))
	require.NoError(t, err)
	require.Equal(t, "gpt-5", result.Frontmatter["metadata"].(map[string]any)["model"])
}

func TestFrontmatterConstantsErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fragment string
		source   string
		want     string
	}{
		{"unknown", "constants: {model: &model gpt-5}", "model: *missing", "missing"},
		{"ordinary anchors are private", "model: &model gpt-5", "model: *model", "model"},
		{"runtime expression", "constants: {model: &model '${{ inputs.model }}'}", "model: *model", "compile-time literals"},
		{"tagged runtime expression", "constants: {model: &model !!str '${{ inputs.model }}'}", "model: *model", "compile-time literals"},
		{"expression key", "", "constants: {nested: {'${{ inputs.model }}': value}}", "compile-time literals"},
		{"not a mapping", "", "constants: [one, two]", "constants must be a mapping"},
		{"duplicate", "constants: {model: &model gpt-5}", "constants: {other: &model gpt-4}\nmodel: *missing", "duplicate constant anchor"},
		{"cycle", "constants: {model: &model {self: *model}}", "model: *model", "resolving constants"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "invalid-constants-*")
			require.NoError(t, os.WriteFile(filepath.Join(dir, "defaults.md"), []byte("---\n"+tc.fragment+"\n---\n"), 0600))
			_, err := ExtractFrontmatterFromContent("---\nimports: [defaults.md]\n"+tc.source+"\n---\nPrompt.\n", WithFrontmatterImports(dir, nil))
			require.ErrorContains(t, err, tc.want)
		})
	}
}
