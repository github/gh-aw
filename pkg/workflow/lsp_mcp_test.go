package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compileLSPMCPFixture(t *testing.T, source string) (string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "workflow.md")
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	if err := NewCompiler(WithVersion("dev")).CompileWorkflow(file); err != nil {
		return "", err
	}
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	return string(lock), err
}

func TestLSPMCPCompilation(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nstrict: false\nengine: " + engine + "\ntools:\n  github: false\n  lsp:\n    languages: [typescript, javascript]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
			lock, err := compileLSPMCPFixture(t, source)
			require.NoError(t, err)
			agent := extractJobSection(lock, "agent")
			assert.Equal(t, 1, strings.Count(agent, "Install TypeScript LSP dependencies"))
			assert.NotContains(t, agent, "lspServers")
			assert.NotContains(t, lock, "Capture structural diff snapshots")
			for _, value := range []string{"Snapshot source for read-only LSP MCP", isolatedLSPImage, `"lsp": {`, `"list_symbols"`, `"get_symbol"`, `"--network"`, `"none"`, `"--read-only"`, `"--pull=never"`, `/snapshot.json:ro`, `/typescript:ro`} {
				assert.Contains(t, agent, value)
			}
			assert.NotContains(t, agent, "/runtime/lsp_mcp_server.cjs:rw")
			if engine == "claude" {
				assert.Contains(t, agent, "mcp__lsp__list_symbols,mcp__lsp__get_symbol")
			}
			assert.Less(t, strings.Index(agent, "Install TypeScript LSP dependencies"), strings.Index(agent, "Snapshot source for read-only LSP MCP"))
			assert.Less(t, strings.Index(agent, "Snapshot source for read-only LSP MCP"), strings.Index(agent, "Start MCP Gateway"))
			assert.Greater(t, strings.Index(agent, "Remove read-only LSP MCP source snapshot"), strings.Index(agent, "Stop MCP Gateway"))
			assert.Contains(t, agent, "NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
		})
	}
}

func TestLSPMCPDoesNotReplaceOtherConsumers(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [typescript]\n    structural-diffs: true\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, "lspServers")
	assert.Contains(t, agent, "Snapshot source for read-only LSP MCP")
	assert.Equal(t, 1, strings.Count(agent, "Install TypeScript LSP dependencies"))
	assert.Contains(t, extractJobSection(lock, structuralDiffsJobName), "Analyze structural changes offline")
}

func TestLSPMCPRejectsUnsupportedConfiguration(t *testing.T) {
	for _, tc := range []struct{ name, language, extra, message string }{
		{"custom collision", "typescript", "mcp-servers:\n  lsp:\n    url: https://example.com/mcp\n", "conflicts with mcp-servers.lsp"},
		{"unsupported language", "go", "", "cannot safely run"},
		{"no language", "", "", "requires at least one language"},
		{"unsupported runner", "javascript", "runs-on: windows-latest\n", "requires a Linux runner"},
		{"slim runner", "javascript", "runs-on: ubuntu-slim\n", "requires a Linux runner"},
		{"unpinned gateway", "javascript", "sandbox:\n  mcp:\n    version: latest\n", "requires a pinned MCP Gateway"},
		{"custom gateway", "javascript", "sandbox:\n  mcp:\n    container: ghcr.io/example/gateway\n", "requires the built-in MCP gateway"},
		{"no checkout", "javascript", "checkout: false\n", "requires a primary repository checkout"},
		{"unsupported engine", "javascript", "engine: pi\n", "supported only by"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nstrict: false\n" + tc.extra + "tools:\n  lsp:\n    languages: [" + tc.language + "]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
			_, err := compileLSPMCPFixture(t, source)
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestLSPMCPDisabledDoesNotReserveCustomServer(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\nmcp-servers:\n  lsp:\n    url: https://example.com/mcp\ntools:\n  lsp:\n    languages: [go]\n    agent: false\n    mcp: false\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, `"lsp": {`)
	assert.Contains(t, agent, "https://example.com/mcp")
	assert.NotContains(t, agent, "Snapshot source for read-only LSP MCP")
}
