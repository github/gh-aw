package cli

import (
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func applyLSPAgentToMCP(t *testing.T, content string) (string, bool) {
	t.Helper()
	result, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	updated, applied, err := getLSPAgentToMCPCodemod().Apply(content, result.Frontmatter)
	require.NoError(t, err)
	return updated, applied
}

func TestLSPAgentToMCPCodemodMigrates(t *testing.T) {
	t.Parallel()

	const body = "---\n# Prompt\n\nLeave this body unchanged.\n"
	for _, tc := range []struct {
		name          string
		lsp           string
		wantLanguages []any
	}{
		{
			name:          "languages with default agent",
			lsp:           "  lsp: # code intelligence\n    languages: [python, go] # selected languages\n",
			wantLanguages: []any{"python", "go"},
		},
		{
			name:          "explicit agent true",
			lsp:           "  lsp:\n    languages: [yaml]\n    agent: true # native LSP\n",
			wantLanguages: []any{"yaml"},
		},
		{
			name: "built-in servers become languages",
			lsp: "  lsp:\n    languages: [go]\n    servers:\n" +
				"      typescript:\n        command: typescript-language-server\n        args: [--stdio]\n" +
				"        fileExtensions: {\".ts\": typescript, \".js\": javascript}\n" +
				"      go:\n        command: gopls\n        fileExtensions: {\".go\": go}\n",
			wantLanguages: []any{"go", "javascript", "typescript"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			content := "---\non: push\nengine: copilot\ntools:\n  edit: # keep editing\n" + tc.lsp + body
			updated, applied := applyLSPAgentToMCP(t, content)
			require.True(t, applied)

			after, err := parser.ExtractFrontmatterFromContent(updated)
			require.NoError(t, err)
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(after.Frontmatter, "workflow.md"))
			tools := after.Frontmatter["tools"].(map[string]any)
			assert.Equal(t, map[string]any{"languages": tc.wantLanguages, "mcp": true, "agent": false}, tools["lsp"])
			assert.Contains(t, tools, "edit")
			assert.Contains(t, updated, "  edit: # keep editing\n")
			assert.Contains(t, updated, body)

			repeated, applied := applyLSPAgentToMCP(t, updated)
			assert.False(t, applied)
			assert.Equal(t, updated, repeated)
		})
	}
}

func TestLSPAgentToMCPCodemodPreservesComments(t *testing.T) {
	t.Parallel()

	content := "---\non: push\ntools:\n  lsp: # code intelligence\n    languages: [python] # selected languages\n    structural-diffs: true # keep diffs\n---\n# Prompt\n"
	updated, applied := applyLSPAgentToMCP(t, content)
	require.True(t, applied)
	assert.Contains(t, updated, "  lsp: # code intelligence\n")
	assert.Contains(t, updated, "    structural-diffs: true # keep diffs\n")
}

func TestLSPAgentToMCPCodemodNoOp(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		fields string
	}{
		{name: "no tools", fields: "engine: copilot\n"},
		{name: "no lsp", fields: "tools: {edit: false}\n"},
		{name: "legacy top-level lsp handled elsewhere", fields: "lsp: {go: {command: gopls, fileExtensions: {\".go\": go}}}\n"},
		{name: "agent already disabled", fields: "tools: {lsp: {languages: [go], agent: false, structural-diffs: true}}\n"},
		{name: "agent-only language selector", fields: "tools: {lsp: {languages: [go, unknown]}}\n"},
		{name: "custom server", fields: "tools: {lsp: {servers: {vue: {command: vls, fileExtensions: {\".vue\": vue}}}}}\n"},
		{name: "built-in server with uncovered extension", fields: "tools: {lsp: {servers: {go: {command: gopls, fileExtensions: {\".go\": go, \".tmpl\": gotmpl}}}}}\n"},
		{name: "no languages", fields: "tools: {lsp: {}}\n"},
		{name: "conflicting mcp-servers.lsp", fields: "mcp-servers: {lsp: {command: my-lsp}}\ntools: {lsp: {languages: [go]}}\n"},
		{name: "agent-only java pin", fields: "tools: {lsp: {languages: [java], pins: {java: {version: '1.63.0', sha256: abc}}}}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			content := "---\non: push\n" + tc.fields + "---\n# Untouched\n"
			updated, applied := applyLSPAgentToMCP(t, content)
			assert.False(t, applied)
			assert.Equal(t, content, updated)
		})
	}
}
