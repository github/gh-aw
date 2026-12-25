//go:build !integration && !windows

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdjustToolsForNonMCPEnginePreservesProxyConfiguration(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(loadDeepSeekSample(t))
	require.NoError(t, err)
	tools := map[string]any{
		"github":       map[string]any{"mode": "gh-proxy", "toolsets": []string{"repos"}},
		"cache-memory": true,
		"bash":         []string{"*"},
		"cli-proxy":    true,
		"probe":        map[string]any{"command": "echo", "args": []string{"test"}},
	}
	compiler := NewCompiler()
	actual := adjustToolsForEngineCapabilities(&compiler.report, true, engine, tools)
	assert.Equal(t, tools, actual)
	assert.Zero(t, compiler.BatchReport().WarningCount, "CLI-backed tools do not require native MCP allow-listing")
}

func TestResolveNonMCPEngineToolsPreservesToolsetsAndServers(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(loadDeepSeekSample(t))
	require.NoError(t, err)
	frontmatter, err := parser.ExtractFrontmatterFromContent(`---
on: workflow_dispatch
model: copilot/gpt-5.4
tools:
  github:
    mode: gh-proxy
    toolsets: [repos]
  cache-memory: true
  bash: ["*"]
mcp-servers:
  probe:
    command: echo
    args: [test]
---
Run the configured tools.
`)
	require.NoError(t, err)
	compiler := NewCompiler()
	result, err := compiler.resolveToolsConfiguration(frontmatter, frontmatter.Markdown, t.TempDir(), &engineSetupResult{importsResult: &parser.ImportsResult{}, agenticEngine: engine})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"mode": "gh-proxy", "toolsets": []any{"repos"}}, result.tools["github"])
	assert.Contains(t, result.tools, "cache-memory")
	assert.Contains(t, result.tools, "probe")
	assert.Equal(t, true, result.tools["cli-proxy"])
	assert.Zero(t, compiler.BatchReport().WarningCount)
}

func TestResolveNonMCPEngineToolsRejectsRestrictedBash(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(loadDeepSeekSample(t))
	require.NoError(t, err)
	frontmatter, err := parser.ExtractFrontmatterFromContent(`---
on: workflow_dispatch
model: copilot/gpt-5.4
tools:
  bash: [echo]
---
Run echo.
`)
	require.NoError(t, err)
	_, err = NewCompiler().resolveToolsConfiguration(frontmatter, frontmatter.Markdown, t.TempDir(), &engineSetupResult{importsResult: &parser.ImportsResult{}, agenticEngine: engine})
	require.ErrorContains(t, err, "does not support bash command allow-listing")
}

func TestAdjustToolsForNativeMCPEngineWithoutAllowlistRetainsFallback(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)
	tools := map[string]any{"bash": []string{"*"}}
	compiler := NewCompiler()
	actual := adjustToolsForEngineCapabilities(&compiler.report, true, engine, tools)
	assert.Equal(t, map[string]any{"github": map[string]any{}}, actual)
	assert.Equal(t, 2, compiler.BatchReport().WarningCount)
	assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings, "ignored tool restrictions are not experimental notices")
}

func TestAdjustToolsForNativeMCPEngineWithoutAllowlistPreservesGitHubPolicy(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)
	tools := map[string]any{
		"github": map[string]any{"min-integrity": "approved", "allowed-repos": []any{"example/private-repo"}},
		"bash":   []any{"*"},
	}
	actual := adjustToolsForEngineCapabilities(&NewCompiler().report, true, engine, tools)
	assert.Equal(t, tools["github"], actual["github"])
	assert.NotContains(t, actual, "bash")
}

func TestResolveNativeMCPEngineValidatesBashBeforeFallback(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)
	frontmatter, err := parser.ExtractFrontmatterFromContent("---\non: workflow_dispatch\ntools:\n  bash: [echo]\n---\nRun echo.\n")
	require.NoError(t, err)
	_, err = NewCompiler().resolveToolsConfiguration(frontmatter, frontmatter.Markdown, t.TempDir(), &engineSetupResult{importsResult: &parser.ImportsResult{}, agenticEngine: engine})
	require.ErrorContains(t, err, "does not support bash command allow-listing")
}

func TestExperimentalEngineNoticeWithoutIgnoredTools(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)
	compiler := NewCompiler()
	adjustToolsForEngineCapabilities(&compiler.report, false, engine, nil)
	assert.Equal(t, 1, compiler.BatchReport().WarningCount)
	assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
}

func TestAdjustToolsForNativeMCPEngineWithoutAllowlistPreservesQueueControls(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)
	tools := map[string]any{
		"bash":       []string{"*"},
		"work-queue": map[string]any{"worker": true, "require-assignment": true},
		"cli-proxy":  true,
	}
	actual := adjustToolsForEngineCapabilities(&NewCompiler().report, true, engine, tools)
	assert.Equal(t, map[string]any{
		"github":     map[string]any{},
		"work-queue": tools["work-queue"],
		"cli-proxy":  true,
	}, actual)
}
