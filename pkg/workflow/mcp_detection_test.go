//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
)

func TestDetectorMCPIsolation(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Tools:  NewTools(map[string]any{"github": true}),
	}
	main := workflowEngineSettings(data)
	detector := c.engines.newDetectionEngineRun(data, NewCopilotEngine(), c.pinServices()).execution
	assert.True(t, hasRunMCPServers(main))
	assert.Contains(t, buildCopilotMCPConfigExport(main), "GH_AW_MCP_CONFIG")
	assert.False(t, hasRunMCPServers(detector))
	assert.NotContains(t, buildCopilotMCPConfigExport(detector), "GH_AW_MCP_CONFIG")
}

func TestHasMCPServers(t *testing.T) {
	cacheOnly := NewTools(map[string]any{"github": false})
	cacheOnly.Memory.Cache = &memory.CacheConfig{Caches: memory.DefaultCacheEntries()}
	disabled := NewTools(map[string]any{"github": false, "cache-memory": false})
	disabled.Memory.Cache = &memory.CacheConfig{}
	tests := []struct {
		name         string
		workflowData *WorkflowData
		expected     bool
	}{
		{
			name:         "nil workflow data",
			workflowData: nil,
			expected:     false,
		},
		{
			name: "workflow with github tool",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"github": true,
				}),
			},
			expected: true,
		},
		{
			name: "workflow with playwright tool",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"playwright": map[string]any{
						"version": "0.1.18",
					},
				}),
			},
			expected: false,
		},
		{
			name: "cache-only workflow still needs MCP bootstrap",
			workflowData: &WorkflowData{
				Tools: cacheOnly,
			},
			expected: true,
		},
		{
			name: "explicitly disabled cache memory does not need MCP bootstrap",
			workflowData: &WorkflowData{
				Tools: disabled,
			},
			expected: false,
		},
		{
			name: "workflow with agentic-workflows tool",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"agentic-workflows": true,
				}),
			},
			expected: true,
		},
		{
			name: "workflow with disabled github tool",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"github": false,
				}),
			},
			expected: false,
		},
		{
			name: "workflow with custom MCP tool",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"custom-mcp": map[string]any{
						"type": "mcp",
						"url":  "http://example.com",
					},
				}),
			},
			expected: true,
		},
		{
			name: "workflow with safe-outputs enabled",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{}),
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{},
				},
			},
			expected: true,
		},
		{
			name: "workflow with mcp-scripts enabled",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{}),
				WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{
					"mcp-scripts": true,
				}},
				MCPScripts: MCPScriptsConfig{
					Tools: map[string]*MCPScriptToolConfig{
						"test-tool": {
							Name: "test-tool",
							Run:  "echo test",
						},
					},
				},
			},
			expected: true,
		},
		{
			name: "workflow with no MCP servers",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{}),
			},
			expected: false,
		},
		{
			name: "workflow with multiple MCP tools",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"github":     true,
					"playwright": true,
				}),
			},
			expected: true,
		},
		{
			name: "workflow with mixed enabled and disabled tools",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"github":     false,
					"playwright": true,
				}),
			},
			expected: false,
		},
		{
			name: "workflow with playwright in CLI mode is not an MCP server",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"playwright": map[string]any{
						"mode": "cli",
					},
				}),
			},
			expected: false,
		},
		{
			name: "workflow with removed playwright MCP mode is not an MCP server",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"playwright": map[string]any{
						"mode": "mcp",
					},
				}),
			},
			expected: false,
		},
		{
			name: "workflow with playwright CLI mode plus other MCP tool still has MCP servers",
			workflowData: &WorkflowData{
				Tools: NewTools(map[string]any{
					"github": true,
					"playwright": map[string]any{
						"mode": "cli",
					},
				}),
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := HasMCPServers(tt.workflowData)
			assert.Equal(t, tt.expected, result, "HasMCPServers result should match expected")
		})
	}
}

func TestHasMCPServers_EdgeCases(t *testing.T) {
	t.Run("empty tools map", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(make(map[string]any)),
		}
		result := HasMCPServers(workflowData)
		assert.False(t, result, "Empty tools map should return false")
	})

	t.Run("tools map with non-MCP tools", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools: NewTools(map[string]any{
				"bash":   true,
				"python": true,
			}),
		}
		result := HasMCPServers(workflowData)
		assert.False(t, result, "Non-MCP tools should return false")
	})

	t.Run("safe-outputs with no fields", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools:       NewTools(map[string]any{}),
			SafeOutputs: &SafeOutputsConfig{},
		}
		result := HasMCPServers(workflowData)
		assert.False(t, result, "Safe-outputs with no fields should return false")
	})

	t.Run("mcp-scripts without feature flag", func(t *testing.T) {
		workflowData := &WorkflowData{
			Tools:          NewTools(map[string]any{}),
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{}},
			MCPScripts: MCPScriptsConfig{
				Tools: map[string]*MCPScriptToolConfig{
					"test-tool": {
						Name: "test-tool",
						Run:  "echo test",
					},
				},
			},
		}
		result := HasMCPServers(workflowData)
		// MCP Scripts feature flag is optional now, so this should return true
		assert.True(t, result, "MCP Scripts without feature flag should still return true")
	})
}
