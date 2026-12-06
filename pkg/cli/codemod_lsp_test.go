package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLSPToToolsCodemod(t *testing.T) {
	t.Parallel()
	codemod := getLSPToToolsCodemod()
	require.Equal(t, "lsp-to-tools-lsp", codemod.ID)
	require.NotEmpty(t, codemod.Name)
	require.NotEmpty(t, codemod.Description)
	require.NotEmpty(t, codemod.IntroducedIn)
	require.NotNil(t, codemod.Apply)

	for _, tc := range []struct {
		name, fields string
		want         map[string]any
	}{
		{"top-level", "lsp:\n  go:\n    command: gopls\n    fileExtensions: {'.go': go}\n", map[string]any{"languages": []any{"go"}, "mcp": true}},
		{"engine", "engine: # keep engine options\n  id: copilot\n  lsp:\n    typescript:\n      command: typescript-language-server\n      args: ['--stdio']\n      fileExtensions: {'.ts': typescript, '.js': javascript}\n", map[string]any{"languages": []any{"javascript", "typescript"}, "mcp": true}},
		{"servers", "tools:\n  lsp:\n    languages: [yaml]\n    mcp: true\n    servers: {go: {command: gopls, fileExtensions: {'.go': go}}}\n", map[string]any{"languages": []any{"yaml", "go"}, "mcp": true}},
		{"implicit native only", "tools: {lsp: {languages: [go]}}\n", map[string]any{"languages": []any{"go"}, "mcp": true}},
		{"structural only", "tools:\n  lsp:\n    languages: [go] # keep languages\n    agent: false\n    structural-diff: {includes: ['pkg/**']}\n", map[string]any{"languages": []any{"go"}, "structural-diff": map[string]any{"includes": []any{"pkg/**"}}}},
		{"MCP only", "tools: {lsp: {languages: [go], agent: false, mcp: true}}\n", map[string]any{"languages": []any{"go"}, "mcp": true}},
		{"explicit native with structural", "tools: {lsp: {languages: [go], agent: true, structural-diffs: true}}\n", map[string]any{"languages": []any{"go"}, "mcp": true, "structural-diffs": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const body = "---\n\n# Untouched\n\nKeep this body.\n"
			content := "---\non: workflow_dispatch # keep trigger\n" + tc.fields + body
			before, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			updated, applied, err := codemod.Apply(content, before.Frontmatter)
			require.NoError(t, err)
			require.True(t, applied)
			after, err := parser.ExtractFrontmatterFromContent(updated)
			require.NoError(t, err)
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(after.Frontmatter, "workflow.md"))
			require.Equal(t, map[string]any{"lsp": tc.want}, after.Frontmatter["tools"])
			require.NotContains(t, after.Frontmatter, "lsp")
			if tc.name == "engine" {
				assert.Equal(t, map[string]any{"id": "copilot"}, after.Frontmatter["engine"])
				assert.Contains(t, updated, "engine: # keep engine options\n")
			}
			if tc.name == "structural only" {
				assert.Contains(t, updated, "    languages: [go] # keep languages\n")
			}
			assert.Contains(t, updated, "on: workflow_dispatch # keep trigger\n")
			assert.Contains(t, updated, body)
			repeated, applied, err := codemod.Apply(updated, after.Frontmatter)
			require.NoError(t, err)
			assert.False(t, applied)
			assert.Equal(t, updated, repeated)
		})
	}
}

func TestLSPToToolsCodemodConservativeEdits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, fields, wantErr string }{
		{"absent", "tools: {edit: false}\n", ""},
		{"MCP", "tools: {lsp: {languages: [go], mcp: true}}\n", ""},
		{"structural", "tools: {lsp: {languages: [go], structural-diffs: true}}\n", ""},
		{"custom", "lsp: {go: {command: custom-gopls, fileExtensions: {'.go': go}}}\n", "cannot migrate custom or unrecognized server lsp.go"},
		{"custom args", "lsp: {go: {command: gopls, args: [custom], fileExtensions: {'.go': go}}}\n", "cannot migrate custom"},
		{"custom version", "lsp: {go: {command: gopls, version: '1.0', fileExtensions: {'.go': go}}}\n", "cannot migrate custom"},
		{"conflict", "lsp: {}\nengine: {id: copilot, lsp: {}}\n", "multiple native LSP server declarations"},
		{"duplicate server", "lsp: {go: {command: gopls, fileExtensions: {'.go': go}}, Go: {command: gopls, fileExtensions: {'.go': go}}}\n", "duplicate spellings"},
		{"explicitly disabled MCP", "tools: {lsp: {languages: [go], mcp: false}}\n", "explicitly false"},
		{"disabled native with legacy servers", "lsp: {go: {command: gopls, fileExtensions: {'.go': go}}}\ntools: {lsp: {agent: false}}\n", "alongside tools.lsp.agent: false"},
		{"unsupported runner", "runs-on: windows-latest\ntools: {lsp: {languages: [go]}}\n", "requires a Linux runner with Docker"},
		{"custom MCP name", "mcp-servers: {lsp: {url: 'https://example.com/mcp'}}\nlsp: {go: {command: gopls, fileExtensions: {'.go': go}}}\n", "rename the custom server"},
		{"checkout disabled", "checkout: false\ntools: {lsp: {languages: [go]}}\n", "requires a primary repository checkout"},
		{"default checkout skipped", "permissions: {contents: none}\ntools: {lsp: {languages: [go]}}\n", "requires a primary repository checkout"},
		{"checkout path not mountable", "checkout: {current: true, path: 'my repo'}\ntools: {lsp: {languages: [go]}}\n", "requires a primary checkout path"},
		{"enclave", "enclaves: [{id: isolated, script: {}}]\ntools: {lsp: {languages: [go]}}\n", "not supported with enclaves"},
		{"unpinned gateway", "sandbox: {mcp: {version: latest}}\ntools: {lsp: {languages: [go]}}\n", "requires a pinned MCP Gateway"},
		{"custom gateway startup", "sandbox: {mcp: {entrypoint: custom}}\ntools: {lsp: {languages: [go]}}\n", "requires the built-in MCP gateway"},
		{"incompatible structural language", "lsp: {rust: {command: rust-analyzer, fileExtensions: {'.rs': rust}}}\ntools: {lsp: {languages: [go], structural-diffs: true}}\n", "does not support tools.lsp.structural-diffs"},
		{"unsupported selector", "tools: {lsp: {languages: [unknown]}}\n", "unknown language"},
		{"invalid legacy mapping", "lsp: true\n", "expected a language server mapping"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			content := "---\non: workflow_dispatch\n" + tc.fields + "---\n# Untouched\n"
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

func TestLSPToToolsCodemodWithWorkflowContext(t *testing.T) {
	t.Parallel()
	const native = "lsp: {go: {command: gopls, fileExtensions: {'.go': go}}}\n"
	const mcp = "mcp-servers: {lsp: {url: 'https://example.com/mcp'}}\n"
	const primary = "checkout: {repository: owner/target, current: true, path: repo/}\n"
	for _, tc := range []struct{ name, trigger, fields, dependency, body, wantErr string }{
		{"imported custom MCP", "workflow_dispatch", native + "imports: [./shared.md]\n", mcp, "", "rename the custom server"},
		{"included custom MCP", "workflow_dispatch", native, mcp, "@include shared.md\n", "rename the custom server"},
		{"imported runner", "workflow_dispatch", native + "imports: [./shared.md]\n", "runs-on: ubuntu-slim\n", "", "requires a Linux runner"},
		{"imported primary checkout", "workflow_dispatch", native + "permissions: {contents: none}\nimports: [./shared.md]\n", primary, "", ""},
		{"explicitly disabled checkout overrides import", "workflow_dispatch", native + "checkout: false\nimports: [./shared.md]\n", primary, "", "requires a primary repository checkout"},
		{"implicitly disabled pull request target checkout", "pull_request_target", native, "", "", "requires a primary repository checkout"},
		{"unpinned remote import", "workflow_dispatch", native + "imports: [owner/repo/.github/workflows/shared.md@main]\n", "", "", "offline imports require a cached pinned import"},
		{"structural only skips MCP checks", "workflow_dispatch", "checkout: false\n" + mcp + "tools: {lsp: {languages: [go], agent: false, structural-diffs: true}}\nimports: [./missing.md]\n", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "workflow.md")
			content := "---\non: " + tc.trigger + "\nstrict: false\n" + tc.fields + "---\nInspect symbols.\n" + tc.body
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			if tc.dependency != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\n"+tc.dependency+"---\n"), 0o600))
			}

			fixed, _, err := processWorkflowFileWithInfo(path, []Codemod{getLSPToToolsCodemod()}, true, false)
			updated, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				var guided *GuidedError
				require.ErrorAs(t, err, &guided)
				assert.False(t, fixed)
				assert.Equal(t, content, string(updated))
				return
			}
			require.NoError(t, err)
			require.True(t, fixed)
			if tc.dependency != "" {
				require.NoError(t, workflow.NewCompiler().CompileWorkflow(path))
			} else {
				assert.NotContains(t, string(updated), "agent: false")
				assert.NotContains(t, string(updated), "mcp: true")
			}
		})
	}
}

func TestRunFixMigratesLegacyLSP(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "workflow.md")
	const content = `---
on: workflow_dispatch
strict: false
engine:
  id: copilot
  lsp:
    go:
      command: gopls
      fileExtensions: {'.go': go}
---
Inspect the Go code.
`
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	require.ErrorContains(t, workflow.NewCompiler().CompileWorkflow(file), "gh aw fix --write")
	config := FixConfig{WorkflowIDs: []string{"workflow"}, WorkflowDir: dir, SkipInstructionFileUpdates: true}
	require.NoError(t, RunFix(config))
	unchanged, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, content, string(unchanged))

	config.Write = true
	require.NoError(t, RunFix(config))
	require.NoError(t, workflow.NewCompiler().CompileWorkflow(file))
	lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), "Snapshot source for read-only LSP MCP")
	assert.NotContains(t, string(lock), "lspServers")
}
