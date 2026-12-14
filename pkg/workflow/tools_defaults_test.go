package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Unit and integration fixtures exercise defaults from YAML-shaped inputs.
func (c *Compiler) applyDefaultTools(input map[string]any, outputs *SafeOutputsConfig, sandbox *SandboxConfig, network *NetworkPermissions) map[string]any {
	tools := NewTools(input)
	tools.applyDefaults(outputs, isSandboxEnabled(sandbox, network))
	return tools.ToMap()
}

func TestEffectiveGitHubTools(t *testing.T) {
	compiler := NewCompiler()
	absent := NewTools(nil)
	require.Nil(t, absent.GitHub)
	require.NotContains(t, absent.ToMap(), "github")
	absent.applyDefaults(nil, false)
	require.True(t, absent.GitHub.ReadOnly)
	require.Equal(t, map[string]any{"read-only": true}, absent.ToMap()["github"])

	disabled := NewTools(map[string]any{"github": false, "bash": false, "edit": false})
	require.Equal(t, false, disabled.ToMap()["github"])
	disabled.applyDefaults(nil, true)
	disabled.applyDefaults(nil, true)
	require.Nil(t, disabled.GitHub)
	require.Equal(t, map[string]any{"edit": false}, disabled.ToMap())

	tools := NewTools(map[string]any{"github": map[string]any{"mode": "remote", "read-only": false}})
	data := &WorkflowData{
		ParsedTools: tools, ParsedFrontmatter: &FrontmatterConfig{},
		Tools:    map[string]any{"github": false},
		Triggers: TriggerSummary{YAML: "on: workflow_dispatch"},
	}
	require.NoError(t, compiler.applyDefaults(data, "test.md"))
	require.Same(t, tools, data.ParsedTools)
	require.Equal(t, map[string]any{"mode": "remote", "read-only": false}, data.Tools["github"])
	compiler.SetDryRun(true)
	dry := compiler.dryRunWorkflowData(data)
	require.True(t, dry.ParsedTools.GitHub.ReadOnly)
	require.Equal(t, map[string]any{"mode": "remote", "read-only": true}, dry.Tools["github"])
	require.Equal(t, dry.ParsedTools.ToMap(), dry.Tools)
	require.False(t, tools.GitHub.ReadOnly)
	require.Equal(t, false, data.Tools["github"].(map[string]any)["read-only"])
}

func TestApplyDefaults_DefaultTimeoutMinutesUsesActionVariable(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-default-timeout")
	markdownPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(markdownPath, []byte("# Test"), 0644))

	data := &WorkflowData{
		Name: "Test",
		Triggers: TriggerSummary{YAML: `on:
  workflow_dispatch:`},
	}

	compiler := NewCompiler()
	require.NoError(t, compiler.applyDefaults(data, markdownPath))
	assert.Equal(t, "timeout-minutes: ${{ fromJSON(vars.GH_AW_DEFAULT_TIMEOUT_MINUTES || '20') }}", data.TimeoutMinutes)
}
