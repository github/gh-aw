package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLSPToToolsCodemod(t *testing.T) {
	t.Parallel()

	const legacy = `lsp: # custom server configuration
  yaml: # override built-in
    command: 'yaml-language-server' # keep this spelling
    args: [--stdio]
    # Recognize workflow files
    fileExtensions: {".yml": yaml}
    version: '1.15.0'
`
	const body = "\n# Use the workflow\n\nLeave this body unchanged.\n"

	for _, tc := range []struct {
		name  string
		tools string
	}{
		{name: "creates tools mapping"},
		{name: "preserves other tools", tools: "tools: # other tools\n  edit: false # editing disabled\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			content := "---\non: push\n" + tc.tools + legacy + "---\n" + body
			before, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)

			codemod := getLSPToToolsCodemod()
			updated, applied, err := codemod.Apply(content, before.Frontmatter)
			require.NoError(t, err)
			require.True(t, applied)

			after, err := parser.ExtractFrontmatterFromContent(updated)
			require.NoError(t, err)
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(after.Frontmatter, "workflow.md"))
			expectedTools := map[string]any{
				"lsp": map[string]any{"agent": true, "servers": before.Frontmatter["lsp"]},
			}

			if tc.tools != "" {
				expectedTools["edit"] = false
				assert.Contains(t, updated, "tools: # other tools\n")
				assert.Contains(t, updated, "  edit: false # editing disabled\n")
			}
			assert.Equal(t, map[string]any{"on": "push", "tools": expectedTools}, after.Frontmatter)
			assert.Contains(t, updated, "    servers: # custom server configuration\n")
			assert.Contains(t, updated, "      yaml: # override built-in\n")
			assert.Contains(t, updated, "        command: 'yaml-language-server' # keep this spelling\n")
			assert.Contains(t, updated, "        # Recognize workflow files\n")
			assert.Contains(t, updated, "---\n"+body)

			repeated, applied, err := codemod.Apply(updated, after.Frontmatter)
			require.NoError(t, err)
			assert.False(t, applied)
			assert.Equal(t, updated, repeated)
		})
	}
}

func TestRunFixMigratesLegacyLSP(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "workflow.md")
	const content = `---
on: workflow_dispatch
engine: copilot
lsp:
  go:
    command: gopls
    fileExtensions: {".go": go}
---
Inspect the Go code.
`
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	before, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	config := FixConfig{WorkflowIDs: []string{"workflow"}, WorkflowDir: dir, SkipInstructionFileUpdates: true}

	require.NoError(t, RunFix(config))
	unchanged, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, content, string(unchanged))

	config.Write = true
	require.NoError(t, RunFix(config))
	updated, err := os.ReadFile(file)
	require.NoError(t, err)
	after, err := parser.ExtractFrontmatterFromContent(string(updated))
	require.NoError(t, err)
	require.NotContains(t, after.Frontmatter, "lsp")
	require.Equal(t, map[string]any{"lsp": map[string]any{"agent": true, "servers": before.Frontmatter["lsp"]}}, after.Frontmatter["tools"])
	require.Contains(t, string(updated), "---\nInspect the Go code.\n")
}

func TestLSPToToolsCodemodConservativeEdits(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		fields  string
		wantErr string
	}{
		{name: "no legacy field", fields: "tools: {edit: false}\n"},
		{name: "only new field", fields: "tools: {lsp: {agent: false}}\n"},
		{
			name:    "conflicting agent configuration",
			fields:  "lsp: {}\ntools: {lsp: {agent: false, structural-diffs: true}}\n",
			wantErr: "alongside tools.lsp",
		},
		{
			name:    "explicit null is not overwritten",
			fields:  "lsp: {}\ntools: {lsp: null}\n",
			wantErr: "alongside tools.lsp",
		},
		{
			name:    "invalid legacy mapping is unchanged",
			fields:  "lsp: true\n",
			wantErr: "expected a language server mapping",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			content := "---\non: push\n" + tc.fields + "---\n# Untouched\n"
			result, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)

			updated, applied, err := getLSPToToolsCodemod().Apply(content, result.Frontmatter)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}

			assert.False(t, applied)
			assert.Equal(t, content, updated)
		})
	}
}

func TestLSPToToolsCodemodFlowMapping(t *testing.T) {
	t.Parallel()

	const content = "---\non: push\nlsp: {} # legacy settings\ntools: {edit: false}\n---\n# Prompt\n"
	before, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)

	updated, applied, err := getLSPToToolsCodemod().Apply(content, before.Frontmatter)
	require.NoError(t, err)
	require.True(t, applied)
	after, err := parser.ExtractFrontmatterFromContent(updated)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"on": "push",
		"tools": map[string]any{
			"edit": false,
			"lsp":  map[string]any{"agent": true, "servers": map[string]any{}},
		},
	}, after.Frontmatter)
	assert.Contains(t, updated, "# legacy settings")
}
