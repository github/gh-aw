//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHasMCPScripts(t *testing.T) {
	tests := []struct {
		name     string
		config   *MCPScriptsConfig
		expected bool
	}{
		{
			name:     "nil config",
			config:   nil,
			expected: false,
		},
		{
			name:     "empty tools",
			config:   &MCPScriptsConfig{Tools: map[string]*MCPScriptToolConfig{}},
			expected: false,
		},
		{
			name: "with tools",
			config: &MCPScriptsConfig{
				Tools: map[string]*MCPScriptToolConfig{
					"test": {Name: "test", Description: "Test tool"},
				},
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := HasMCPScripts(tt.config)
			if result != tt.expected {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestMCPScriptArrayItems(t *testing.T) {
	for _, itemType := range []MCPParamType{
		MCPParamTypeString, MCPParamTypeNumber, MCPParamTypeBoolean, MCPParamTypeArray, MCPParamTypeObject,
	} {
		t.Run(string(itemType), func(t *testing.T) {
			toolMap := map[string]any{
				"description": "Array input",
				"script":      "return args;",
				"inputs": map[string]any{
					"args": map[string]any{
						"type":  "array",
						"items": map[string]any{"type": string(itemType)},
					},
					"untyped": map[string]any{"type": "array"},
				},
			}
			decoded, err := mcpscripts.Decode(map[string]any{"example": toolMap})
			require.NoError(t, err)
			tool := decoded.Tools["example"]
			want := &MCPScriptParamItems{Type: itemType}
			if !reflect.DeepEqual(tool.Inputs["args"].Items, want) {
				t.Fatalf("parsed items = %#v, want %#v", tool.Inputs["args"].Items, want)
			}
			if tool.Inputs["untyped"].Items != nil {
				t.Fatal("array without items should remain unconstrained")
			}
			imported := mcpscripts.Resolve(mcpscripts.Config{}, []mcpscripts.Config{decoded})
			if !reflect.DeepEqual(imported.Tools["example"].Inputs["args"].Items, want) {
				t.Fatal("imported item type was not preserved")
			}
			var generated MCPScriptsConfigJSON
			if err := json.Unmarshal([]byte(GenerateMCPScriptsToolsConfig(&imported)), &generated); err != nil {
				t.Fatal(err)
			}
			props := generated.Tools[0].InputSchema["properties"].(map[string]any)
			items := props["args"].(map[string]any)["items"]
			if !reflect.DeepEqual(items, map[string]any{"type": string(itemType)}) {
				t.Fatalf("generated items = %#v", items)
			}
			if _, exists := props["untyped"].(map[string]any)["items"]; exists {
				t.Fatal("array without items should not emit an items schema")
			}
		})
	}
}

func TestIsMCPScriptsEnabled(t *testing.T) {
	// Test config with tools
	configWithTools := &MCPScriptsConfig{
		Tools: map[string]*MCPScriptToolConfig{
			"test": {Name: "test", Description: "Test tool"},
		},
	}

	tests := []struct {
		name     string
		config   *MCPScriptsConfig
		expected bool
	}{
		{
			name:     "nil config - not enabled",
			config:   nil,
			expected: false,
		},
		{
			name:     "empty tools - not enabled",
			config:   &MCPScriptsConfig{Tools: map[string]*MCPScriptToolConfig{}},
			expected: false,
		},
		{
			name:     "with tools - enabled by default",
			config:   configWithTools,
			expected: true,
		},
		{
			name:     "with tools and feature flag enabled - enabled (backward compat)",
			config:   configWithTools,
			expected: true,
		},
		{
			name:     "with tools and feature flag disabled - still enabled (feature flag ignored)",
			config:   configWithTools,
			expected: true,
		},
		{
			name:     "with tools and other features - enabled",
			config:   configWithTools,
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsMCPScriptsEnabled(tt.config)
			if result != tt.expected {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestIsMCPScriptsEnabledWithEnv(t *testing.T) {
	// Test config with tools
	configWithTools := &MCPScriptsConfig{
		Tools: map[string]*MCPScriptToolConfig{
			"test": {Name: "test", Description: "Test tool"},
		},
	}

	// MCP Scripts are enabled by default when configured, environment variable no longer needed
	t.Run("with tools - enabled regardless of GH_AW_FEATURES", func(t *testing.T) {
		t.Setenv("GH_AW_FEATURES", "mcp-scripts")
		result := IsMCPScriptsEnabled(configWithTools)
		if !result {
			t.Errorf("Expected true, got false")
		}
	})

	t.Run("with tools and GH_AW_FEATURES=other - still enabled", func(t *testing.T) {
		t.Setenv("GH_AW_FEATURES", "other")
		result := IsMCPScriptsEnabled(configWithTools)
		if !result {
			t.Errorf("Expected true, got false")
		}
	})
}

func TestMCPScriptsSliceImportResolution(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	importA := `---
mcp-scripts:
  shared-tool:
    description: From import A
    script: |
      return { source: "import-a" };
  first-only:
    description: Import A wins conflict with B
    run: echo from-a
    timeout: 45
---
`
	importB := `---
mcp-scripts:
  first-only:
    description: Import B loses conflict with A
    run: echo from-b
  second-only:
    description: Only in import B
    py: print("from-b")
---
`
	mainWorkflow := `---
on: workflow_dispatch
engine: copilot
imports:
  - shared/a.md
  - shared/b.md
mcp-scripts:
  shared-tool:
    description: From main workflow
    script: |
      return { source: "main" };
    timeout: 120
  main-only:
    description: Only in main
    run: echo main
---

Run custom MCP tools.
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "a.md"), []byte(importA), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "b.md"), []byte(importB), 0o600))
	workflowPath := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(mainWorkflow), 0o600))

	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(workflowPath)
	require.NoError(t, err)

	require.True(t, data.Slices.MCPScripts.Enabled())
	_, hasLegacyField := reflect.TypeFor[WorkflowData]().FieldByName("MCPScripts")
	assert.False(t, hasLegacyField, "WorkflowData should not retain a legacy MCPScripts field")

	require.Len(t, data.Slices.MCPScripts.Tools, 4)
	assert.Equal(t, "From main workflow", data.Slices.MCPScripts.Tools["shared-tool"].Description)
	assert.Equal(t, 120, data.Slices.MCPScripts.Tools["shared-tool"].Timeout)
	assert.Equal(t, "Only in main", data.Slices.MCPScripts.Tools["main-only"].Description)
	assert.Equal(t, 60, data.Slices.MCPScripts.Tools["main-only"].Timeout)
	assert.Equal(t, "Import A wins conflict with B", data.Slices.MCPScripts.Tools["first-only"].Description)
	assert.Equal(t, 45, data.Slices.MCPScripts.Tools["first-only"].Timeout)
	assert.Equal(t, "Only in import B", data.Slices.MCPScripts.Tools["second-only"].Description)
	assert.Equal(t, 60, data.Slices.MCPScripts.Tools["second-only"].Timeout)

	// Only the imported tool uses Python.
	assert.Condition(t, func() bool {
		for _, requirement := range DetectRuntimeRequirements(data) {
			if requirement.Runtime.ID == "python" {
				return true
			}
		}
		return false
	}, "the imported Python tool should require the Python runtime")

	require.NoError(t, compiler.CompileWorkflowData(data, workflowPath))
	lockBytes, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	lockYAML := string(lockBytes)
	assert.Contains(t, lockYAML, "Write MCP Scripts Config")
	assert.Contains(t, lockYAML, "Start MCP Scripts HTTP Server")
	assert.Contains(t, lockYAML, `"shared-tool"`)
	assert.Contains(t, lockYAML, `"main-only"`)
	assert.Contains(t, lockYAML, `"first-only"`)
	assert.Contains(t, lockYAML, `"second-only"`)
	assert.Contains(t, lockYAML, "From main workflow")
	assert.Contains(t, lockYAML, "Import A wins conflict with B")
	assert.NotContains(t, lockYAML, "Import B loses conflict with A")
}
