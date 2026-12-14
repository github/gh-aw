package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestEffectiveToolProjections(t *testing.T) {
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "copilot"},
		ParsedTools: NewTools(map[string]any{
			"github":       map[string]any{"allowed": []any{"issue_read"}},
			"bash":         []any{"echo"},
			"cli-proxy":    true,
			"cache-memory": true,
			"drive-memory": true,
			"timeout":      30,
			"docs":         map[string]any{"command": "docs-server", "allowed": []any{"search"}},
			"web-fetch":    nil,
		}),
		webFetchFallback: true,
		Tools:            map[string]any{"stale": map[string]any{"command": "stale"}},
	}
	visible := data.engineVisibleTools()
	require.Equal(t, []string{"bash", "docs", "github", "web-fetch"}, slices.Sorted(maps.Keys(visible)))
	require.Equal(t, []string{"docs", "github"}, getMCPCLIExcludeFromAgentConfig(data))
	require.Equal(t, []any{"echo", "docs:*", "github:*"}, withMountedCLIShellCommandsInRestrictedBash(data)["bash"])
	require.Equal(t, []string{"docs", "github"}, data.gatewaySetupServers().names)
	require.Equal(t, []GHAWManifestMCPServer{
		{Name: "docs", Tools: []string{"search"}},
		{Name: "github", Tools: []string{"issue_read"}, ToolsSource: "allowed"},
		{Name: "web-fetch", Tools: []string{"web_fetch"}},
	}, data.manifestInventory())
	visible["docs"].(map[string]any)["allowed"].([]any)[0] = "changed"
	require.Equal(t, []string{"search"}, data.manifestInventory()[0].Tools)
}

func TestEffectiveGitHubProjections(t *testing.T) {
	compiler := NewCompiler()
	compiler.SetDryRun(true)
	for _, tc := range []struct {
		name                                string
		input                               map[string]any
		defaults, dryRun, enabled, readOnly bool
	}{
		{"absent", nil, false, false, false, false},
		{"disabled", map[string]any{"github": false}, true, false, false, false},
		{"defaulted", nil, true, false, true, true},
		{"explicit", map[string]any{"github": map[string]any{"read-only": false}}, true, false, true, false},
		{"dry-run", map[string]any{"github": map[string]any{"read-only": false}}, true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{ParsedTools: NewTools(tc.input), ParsedFrontmatter: &FrontmatterConfig{}}
			if tc.defaults {
				data.ParsedTools.applyDefaults(nil, false)
			}
			if tc.dryRun {
				data = compiler.dryRunWorkflowData(data)
			}
			setup := data.gatewaySetupServers()
			inventory := data.manifestInventory()
			declarations, _ := data.ManifestMCPDeclarations()
			for _, tools := range []map[string]any{data.engineVisibleTools(), setup.tools, declarations} {
				github, ok := tools["github"]
				require.Equal(t, tc.enabled, ok)
				if ok {
					require.Equal(t, tc.readOnly, github.(map[string]any)["read-only"])
				}
			}
			if tc.enabled {
				require.Equal(t, []string{"github"}, setup.names)
				require.Len(t, inventory, 1)
				require.Equal(t, "github", inventory[0].Name)
			} else {
				require.Empty(t, setup.names)
				require.Empty(t, inventory)
			}
		})
	}
}

func TestEffectiveEditPolicyPreservesPiJSON(t *testing.T) {
	for _, tc := range []struct {
		input any
		want  string
	}{
		{nil, `{"edit":null}`},
		{true, `{"edit":true}`},
		{false, `{"edit":false}`},
		{map[string]any{}, `{"edit":{}}`},
	} {
		tools := NewTools(map[string]any{"edit": tc.input})
		tools.applyDefaults(nil, false)
		data := &WorkflowData{ParsedTools: tools, Tools: tools.ToMap()}
		require.Equal(t, tc.want, piToolPolicyJSON(NewMainEngineRun(data)))
	}
}

func TestEffectiveGitHubGuardSettings(t *testing.T) {
	for _, tc := range []struct {
		name  string
		repos any
		want  string
	}{
		{"omitted", nil, ""},
		{"scalar", githubRepositoryExpression, `'${{ github.repository }}'`},
		{"list", []any{githubRepositoryExpression}, `'["${{ github.repository }}"]'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			github := map[string]any{"min-integrity": "approved", "features": "", "version": "v1.7.0"}
			if tc.repos != nil {
				github["allowed-repos"] = tc.repos
			}
			tools := NewTools(map[string]any{"github": github})
			require.NoError(t, validateGitHubGuardPolicy(tools, "guard"))
			tools.applyDefaults(nil, false)
			data := &WorkflowData{ParsedTools: tools, Tools: tools.ToMap()}
			require.Empty(t, getGitHubFeatures(data.Tools["github"].(map[string]any)))
			var yaml strings.Builder
			require.NoError(t, NewCompiler().generateGitHubMCPLockdownDetectionStep(&yaml, data))
			if tc.want == "" {
				require.NotContains(t, yaml.String(), "GH_AW_GITHUB_REPOS:")
			} else {
				require.Contains(t, yaml.String(), "GH_AW_GITHUB_REPOS: "+tc.want+"\n")
			}
		})
	}
}

func TestEffectiveGitHubCallLimitsReachGateway(t *testing.T) {
	const source = `---
on: workflow_dispatch
strict: false
engine: copilot
tools:
  cli-proxy: false
  bash: [echo]
  github:
    allowed:
      - list_issues
      - name: issue_read
        max-calls: 2
---
Read issues.
`
	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	data, err := compiler.ParseWorkflowString(source, "github-limits.md")
	require.NoError(t, err)
	lock, err := compiler.CompileToYAML(data, "github-limits.md")
	require.NoError(t, err)
	require.Regexp(t, `"tool-call-limits":\s*\{\s*"issue_read": 2\s*\}`, lock)
	require.Contains(t, lock, `"min-integrity": "$GITHUB_MCP_GUARD_MIN_INTEGRITY"`)
	require.Contains(t, lock, `GITHUB_MCP_GUARD_MIN_INTEGRITY: ${{ steps.determine-automatic-lockdown.outputs.min_integrity }}`)
	require.Contains(t, lock, `GITHUB_MCP_GUARD_REPOS: ${{ steps.determine-automatic-lockdown.outputs.repos }}`)
	require.Contains(t, (&CopilotEngine{}).computeCopilotToolArguments(NewMainEngineRun(data)), "github(issue_read)")
}

func TestEffectiveToolsPreserveCustomHTTPGitHub(t *testing.T) {
	const source = `---
on: workflow_dispatch
strict: false
engine: copilot
mcp-servers:
  github:
    url: https://example.com/custom-github
---
Read issues.
`
	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	data, err := compiler.ParseWorkflowString(source, "custom-github.md")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"url": "https://example.com/custom-github"}, data.Tools["github"])
	_, err = compiler.CompileToYAML(data, "custom-github.md")
	require.NoError(t, err)
}

func TestEffectiveToolsPreserveShadowingServers(t *testing.T) {
	const source = `---
on: workflow_dispatch
strict: false
engine: copilot
tools:
  cli-proxy: false
mcp-servers:
  edit:
    url: https://example.com/custom-edit
  playwright:
    url: https://example.com/custom-playwright
---
Check tools.
`
	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	data, err := compiler.ParseWorkflowString(source, "servers.md")
	require.NoError(t, err)
	require.Contains(t, data.gatewaySetupServers().names, "edit")
	require.Contains(t, data.gatewaySetupServers().names, "playwright")
	lock, err := compiler.CompileToYAML(data, "servers.md")
	require.NoError(t, err)
	require.Contains(t, lock, "custom-edit")
	require.Contains(t, lock, "custom-playwright")

	withShadow := strings.Replace(source, "mcp-servers:\n", "mcp-servers:\n  cli-proxy:\n    url: https://example.com/custom-cli-proxy\n", 1)
	data, err = compiler.ParseWorkflowString(withShadow, "servers.md")
	require.NoError(t, err)
	require.False(t, data.ParsedTools.CLIProxy)
	lock, err = compiler.CompileToYAML(data, "servers.md")
	require.NoError(t, err)
	require.Contains(t, lock, "custom-cli-proxy")

	withProxy := strings.Replace(source, "cli-proxy: false", "cli-proxy: true", 1)
	data, err = compiler.ParseWorkflowString(withProxy, "servers.md")
	require.NoError(t, err)
	names := getMCPCLIServerNames(data)
	require.Contains(t, names, "edit")
	require.Contains(t, names, "playwright")

	compiler.SetDryRun(true)
	_, err = compiler.CompileToYAML(data, "servers.md")
	require.ErrorContains(t, err, "custom MCP servers")
}

func TestEffectiveGitHubAppFallbackDoesNotInheritPermissions(t *testing.T) {
	permissions := map[string]string{"issues": "write"}
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}", Permissions: permissions}
	data := &WorkflowData{ParsedTools: NewTools(map[string]any{"github": true})}
	data.Slices.WorkflowPolicy.GitHubApp = app

	applyTopLevelGitHubAppFallbacks(data)

	require.Equal(t, app.AppID, data.ParsedTools.GitHub.GitHubApp.AppID)
	require.Empty(t, data.ParsedTools.GitHub.GitHubApp.Permissions)
	require.Equal(t, "write", app.Permissions["issues"])
	github := data.ParsedTools.ToMap()["github"].(map[string]any)
	require.NotContains(t, github["github-app"], "permissions")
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
