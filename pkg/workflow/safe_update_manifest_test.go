//go:build !integration

package workflow

import (
	"encoding/json"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCollectMemoryValidationScripts(t *testing.T) {
	data := &WorkflowData{
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{
				{ID: "repo", Validation: &MemoryValidationConfig{Script: "repo validation"}},
			}}, Cache: &CacheMemoryConfig{Caches: []CacheMemoryEntry{
				{ID: "cache", Validation: &MemoryValidationConfig{Script: "cache validation"}},
				{ID: "unvalidated"},
			}}, Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{
				{ID: "drive", Validation: &MemoryValidationConfig{Script: "drive validation"}},
			}}},
		},
	}

	scripts := collectMemoryValidationScripts(data)

	require.Len(t, scripts, 3)
	assert.Equal(t, "cache-memory:cache", scripts[0].Memory)
	assert.Equal(t, "drive-memory:drive", scripts[1].Memory)
	assert.Equal(t, "repo-memory:repo", scripts[2].Memory)
	assert.Len(t, scripts[0].SHA256, 64)
	assert.Len(t, scripts[1].SHA256, 64)
	assert.Len(t, scripts[2].SHA256, 64)
	assert.NotEqual(t, scripts[0].SHA256, scripts[1].SHA256)
	assert.NotEqual(t, scripts[1].SHA256, scripts[2].SHA256)
}

func TestCollectMCPServersForManifest(t *testing.T) {
	data := &WorkflowData{
		Tools: NewTools(map[string]any{
			"github": map[string]any{
				"toolsets": []any{"issues"},
				"allowed":  []any{"list_issues", "get_issue"},
			},
			"my-api": map[string]any{
				"type":    "http",
				"url":     "https://api.example.test/mcp",
				"allowed": []any{"fetch_data", "list_items"},
			},
			"all-tools": map[string]any{
				"command": "npx example-mcp",
			},
			"dispatch_workflow": map[string]any{
				"type": "http",
				"url":  "https://example.test/mcp",
			},
			"cache-memory": true,
		}),
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{},
			NoOp:         &NoOpConfig{},
			Scripts: map[string]*SafeScriptConfig{
				"triage-script": {},
			},
		},
		MCPScripts: MCPScriptsConfig{Tools: map[string]*MCPScriptToolConfig{
			"lookup": {Name: "lookup"},
		}},
	}

	servers := manifestInventory(data)

	assert.Equal(t, []lockmanifest.MCPServer{
		{Name: "all-tools", Tools: []string{"*"}},
		{Name: "github", Tools: []string{"get_issue", "list_issues"}, ToolsSource: "allowed"},
		{Name: "mcpscripts", Tools: []string{"lookup"}},
		{Name: "my-api", Tools: []string{"fetch_data", "list_items"}},
		{Name: "safeoutputs", Tools: []string{"create_issue", "noop", "triage_script"}},
	}, servers)
}

func TestCollectMCPServersForManifestSamplesReplay(t *testing.T) {
	servers := manifestInventory((&WorkflowData{
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"samples": true}},
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{},
			NoOp:         &NoOpConfig{},
		},
	}))

	assert.Equal(t, []lockmanifest.MCPServer{
		{Name: "safeoutputs", Tools: []string{"noop"}},
	}, servers)

	// Host --use-samples override selects replay without persisting it on WorkflowPolicy.
	hostServers := manifestInventory((&WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{},
			NoOp:         &NoOpConfig{},
		},
	}), true)

	assert.Equal(t, []lockmanifest.MCPServer{
		{Name: "safeoutputs", Tools: []string{"noop"}},
	}, hostServers)
}

func TestCollectMCPServersForManifestGitHubToolsets(t *testing.T) {
	servers := manifestInventory((&WorkflowData{
		Tools: NewTools(map[string]any{
			"github": map[string]any{
				"toolsets": []any{"repos", "issues"},
			},
		}),
	}))

	require.Len(t, servers, 1)
	assert.Equal(t, "github", servers[0].Name)
	assert.Equal(t, "toolsets-snapshot", servers[0].ToolsSource)
	assert.Contains(t, servers[0].Tools, "list_issues")
	assert.NotContains(t, servers[0].Tools, "actions_list")
	assert.NotContains(t, servers[0].Tools, "get_me")
}

func TestCollectMCPServersForManifestEmptyGitHubSnapshot(t *testing.T) {
	servers := manifestInventory((&WorkflowData{
		Tools: NewTools(map[string]any{
			"github": map[string]any{"toolsets": []any{"not-in-catalog"}},
		}),
	}))
	encoded, err := json.Marshal(servers)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"name":"github"}]`, string(encoded))
}

func TestCollectMCPServersForManifestGitHubGHProxy(t *testing.T) {
	servers := manifestInventory((&WorkflowData{
		Tools: NewTools(map[string]any{
			"github": map[string]any{
				"mode": "gh-proxy",
			},
		}),
	}))

	assert.Empty(t, servers)
}

func TestStringsFromAnySlice(t *testing.T) {
	assert.Equal(t, []string{"first", "second"}, stringsFromAnySlice([]any{"first", "second"}))
	assert.Equal(t, []string{"first", "second"}, stringsFromAnySlice([]string{"first", "second"}))
	assert.Equal(t, []string{"tool"}, stringsFromAnySlice("tool"))
	assert.Equal(t, []string{"*"}, stringsFromAnySlice(""))
	assert.Equal(t, []string{"*"}, stringsFromAnySlice(42))
}
