//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mcpPolicyWorkflowTemplate = `---
on: push
engine: claude
mcp-servers:
  approved-tool:
    type: stdio
    command: node
    args: ["approved.js"]
    allowed: ["run"]
  extra-tool:
    type: stdio
    command: node
    args: ["extra.js"]
    allowed: ["run"]
---

# MCP policy test

Use the configured tools.
`

func compileMCPPolicyWorkflow(t *testing.T, content string) error {
	t.Helper()
	file := filepath.Join(t.TempDir(), "workflow.md")
	require.NoError(t, os.WriteFile(file, []byte(content), 0o644), "write workflow")
	return NewCompiler().CompileWorkflow(file)
}

func TestMCPServerAllowlistPolicyCompile(t *testing.T) {
	t.Run("unset policy is unrestricted", func(t *testing.T) {
		t.Setenv(compilerenv.PolicyMCPServersAllowed, "")
		require.NoError(t, compileMCPPolicyWorkflow(t, mcpPolicyWorkflowTemplate))
	})

	t.Run("all declared servers listed", func(t *testing.T) {
		t.Setenv(compilerenv.PolicyMCPServersAllowed, "approved-tool, extra-tool")
		require.NoError(t, compileMCPPolicyWorkflow(t, mcpPolicyWorkflowTemplate))
	})

	t.Run("unlisted server fails compilation", func(t *testing.T) {
		t.Setenv(compilerenv.PolicyMCPServersAllowed, "approved-tool")
		err := compileMCPPolicyWorkflow(t, mcpPolicyWorkflowTemplate)
		require.Error(t, err, "extra-tool is not allowlisted")
		assert.Contains(t, err.Error(), "extra-tool")
		assert.Contains(t, err.Error(), compilerenv.PolicyMCPServersAllowed)
		assert.NotContains(t, err.Error(), "approved.js", "error must not echo server arguments")
	})

	t.Run("allowlist applies to workflows without declared servers", func(t *testing.T) {
		t.Setenv(compilerenv.PolicyMCPServersAllowed, "approved-tool")
		require.NoError(t, compileMCPPolicyWorkflow(t, "---\non: push\nengine: claude\n---\n\n# No servers\n\nDo work.\n"))
	})

	t.Run("imported server is covered", func(t *testing.T) {
		dir := t.TempDir()
		shared := "---\nmcp-servers:\n  imported-tool:\n    type: stdio\n    command: node\n    args: [\"imported.js\"]\n    allowed: [\"run\"]\n---\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(shared), 0o644))
		main := "---\non: push\nengine: claude\nimports:\n  - shared.md\n---\n\n# Imports\n\nDo work.\n"
		file := filepath.Join(dir, "workflow.md")
		require.NoError(t, os.WriteFile(file, []byte(main), 0o644))

		t.Setenv(compilerenv.PolicyMCPServersAllowed, "imported-tool")
		require.NoError(t, NewCompiler().CompileWorkflow(file))

		t.Setenv(compilerenv.PolicyMCPServersAllowed, "other-tool")
		err := NewCompiler().CompileWorkflow(file)
		require.Error(t, err, "imported-tool is not allowlisted")
		assert.Contains(t, err.Error(), "imported-tool")
	})

	t.Run("malformed value fails closed", func(t *testing.T) {
		t.Setenv(compilerenv.PolicyMCPServersAllowed, " , ,\n")
		err := compileMCPPolicyWorkflow(t, mcpPolicyWorkflowTemplate)
		require.Error(t, err, "set value with no names must not disable the policy")
		assert.Contains(t, err.Error(), "lists no MCP server names")
	})
}

func TestCheckMCPServersAgainstAllowlist(t *testing.T) {
	allowed := []string{"a", "b"}

	assert.NoError(t, checkMCPServersAgainstAllowlist(nil, "w", allowed), "no tools means no servers")

	tools := &Tools{
		Custom:             map[string]MCPServerConfig{"a": {Command: "x"}},
		ShadowedMCPServers: map[string]MCPServerConfig{"b": {Command: "y"}},
		ResolvedMCPServers: map[string]*MCPServerConfig{"a": {Command: "x"}},
	}
	assert.NoError(t, checkMCPServersAgainstAllowlist(tools, "w", allowed))

	tools.ResolvedMCPServers["imported-z"] = &MCPServerConfig{Command: "z"}
	tools.ShadowedMCPServers["shadow-y"] = MCPServerConfig{Command: "s"}
	err := checkMCPServersAgainstAllowlist(tools, "w", allowed)
	require.Error(t, err, "imported and shadowing servers are covered")
	assert.Contains(t, err.Error(), "imported-z, shadow-y", "denied names are sorted")
}
