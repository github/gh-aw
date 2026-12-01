//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
)

func TestAddMCPTool_BasicFunctionality(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "gh-aw-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	if err := os.Chdir(tempDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Create .github/workflows directory
	workflowsDir := filepath.Join(constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}

	// Create a test workflow file
	workflowContent := `---
name: Test Workflow
on:
  schedule:
    - cron: "0 9 * * 1"
tools:
  github:
---

# Test Workflow

This is a test workflow.
`
	workflowPath := filepath.Join(workflowsDir, "test-workflow.md")
	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write test workflow: %v", err)
	}

	// Create a mock registry server
	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/servers" {
			// Return mock search response with correct structure based on ServerListResponse
			response := `{
				"servers": [
					{
						"server": {
							"name": "io.github.makenotion/notion-mcp-server",
							"description": "MCP server for Notion integration",
							"version": "1.0.0",
							"repository": {
								"url": "https://github.com/example/notion-mcp",
								"source": "github"
							},
							"packages": [
								{
									"registryType": "npm",
									"identifier": "notion-mcp",
									"version": "1.0.0",
									"runtimeHint": "node",
									"transport": {
										"type": "stdio"
									},
									"packageArguments": [
										{
											"type": "positional",
											"value": "notion-mcp"
										}
									],
									"environmentVariables": [
										{
											"name": "NOTION_TOKEN",
											"description": "Notion API token",
											"isRequired": true,
											"isSecret": true
										}
									]
								}
							]
						},
						"_meta": {
							"io.modelcontextprotocol.registry/official": {
								"status": "active"
							}
						}
					}
				]
			}`

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(response))
		}
	}))
	defer registryServer.Close()

	// Test adding MCP tool
	err = AddMCPTool(context.Background(), "test-workflow", "notion", registryServer.URL, "", "", false)
	if err != nil {
		t.Fatalf("AddMCPTool failed: %v", err)
	}

	// Read the updated workflow file
	updatedContent, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("Failed to read updated workflow: %v", err)
	}

	updatedContentStr := string(updatedContent)

	// Check that the MCP tool was added with the cleaned tool ID
	if !strings.Contains(updatedContentStr, "notion-mcp-server:") {
		t.Error("Expected MCP tool (notion-mcp-server) to be added to workflow")
	}

	// Check that it has MCP configuration
	if !strings.Contains(updatedContentStr, "mcp:") {
		t.Error("Expected MCP configuration to be added")
	}

	// Check that it has the correct transport type
	if !strings.Contains(updatedContentStr, "type: stdio") {
		t.Error("Expected stdio transport type")
	}

	// Check that it has the correct command (now uses runtime_hint)
	if !strings.Contains(updatedContentStr, "command: node") {
		t.Error("Expected node command from runtime_hint")
	}

	// Check that environment variables use GitHub Actions syntax
	if !strings.Contains(updatedContentStr, "${{ secrets.NOTION_TOKEN }}") {
		t.Logf("Workflow content: %s", updatedContentStr)
		t.Error("Expected GitHub Actions syntax for environment variables")
	}
}

func TestMCPAddTransportFlagDescriptionUsesLowercaseValues(t *testing.T) {
	t.Parallel()
	cmd := NewMCPAddSubcommand()
	transportFlag := cmd.Flags().Lookup("transport")
	if transportFlag == nil {
		t.Fatal("expected --transport flag to exist")
	}

	if !strings.Contains(transportFlag.Usage, "http") {
		t.Fatalf("expected --transport usage to include http (lowercase), got: %s", transportFlag.Usage)
	}

	if !strings.Contains(transportFlag.Usage, "docker") {
		t.Fatalf("expected --transport usage to include docker (lowercase), got: %s", transportFlag.Usage)
	}

	if !strings.Contains(transportFlag.Usage, "stdio") {
		t.Fatalf("expected --transport usage to include stdio, got: %s", transportFlag.Usage)
	}
}

func TestAddMCPTool_WorkflowNotFound(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "gh-aw-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	if err := os.Chdir(tempDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Create a mock registry server
	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"servers": [], "total": 0}`))
	}))
	defer registryServer.Close()

	// Test with nonexistent workflow
	err = AddMCPTool(context.Background(), "nonexistent-workflow", "notion", registryServer.URL, "", "", false)
	if err == nil {
		t.Fatal("Expected error for nonexistent workflow, got nil")
	}

	if !strings.Contains(err.Error(), "workflow file not found") {
		t.Errorf("Expected 'workflow file not found' error, got: %v", err)
	}
}

func TestAddMCPTool_ToolAlreadyExists(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "gh-aw-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	if err := os.Chdir(tempDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Create .github/workflows directory
	workflowsDir := filepath.Join(constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}

	// Create a test workflow file with existing tool (using the same name since it won't be cleaned)
	workflowContent := `---
name: Test Workflow
on:
  schedule:
    - cron: "0 9 * * 1"
tools:
  github:
  io.github.makenotion/notion-mcp-server:
    mcp:
      type: stdio
      command: notion-mcp
      args: ["notion-mcp"]
---

# Test Workflow

This is a test workflow.
`
	workflowPath := filepath.Join(workflowsDir, "test-workflow.md")
	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write test workflow: %v", err)
	}

	// Create a mock registry server
	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := `{
			"servers": [
				{
					"server": {
						"name": "io.github.makenotion/notion-mcp-server",
						"description": "MCP server for Notion integration",
						"version": "1.0.0",
						"repository": {
							"url": "https://github.com/example/notion-mcp",
							"source": "github"
						},
						"packages": [
							{
								"registryType": "npm",
								"identifier": "notion-mcp",
								"version": "1.0.0",
								"runtimeHint": "node",
								"transport": {
									"type": "stdio"
								},
								"packageArguments": [
									{
										"type": "positional",
										"value": "notion-mcp"
									}
								],
								"environmentVariables": []
							}
						]
					},
					"_meta": {
						"io.modelcontextprotocol.registry/official": {
							"status": "active"
						}
					}
				}
			]
		}`

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(response))
	}))
	defer registryServer.Close()

	// Test adding tool that already exists (search for the full server name)
	err = AddMCPTool(context.Background(), "test-workflow", "io.github.makenotion/notion-mcp-server", registryServer.URL, "", "", false)
	if err == nil {
		t.Fatal("Expected error for existing tool, got nil")
	}

	if !strings.Contains(err.Error(), "tool 'io.github.makenotion/notion-mcp-server' already exists") {
		t.Errorf("Expected 'tool already exists' error, got: %v", err)
	}
}

func TestAddMCPTool_CustomToolID(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "gh-aw-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	defer os.Chdir(oldWd)

	if err := os.Chdir(tempDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Create .github/workflows directory
	workflowsDir := filepath.Join(constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}

	// Create a test workflow file
	workflowContent := `---
name: Test Workflow
on:
  schedule:
    - cron: "0 9 * * 1"
tools:
  github:
---

# Test Workflow

This is a test workflow.
`
	workflowPath := filepath.Join(workflowsDir, "test-workflow.md")
	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write test workflow: %v", err)
	}

	// Create a mock registry server
	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := `{
			"servers": [
				{
					"server": {
						"name": "io.github.makenotion/notion-mcp-server",
						"description": "MCP server for Notion integration",
						"version": "1.0.0",
						"repository": {
							"url": "https://github.com/example/notion-mcp",
							"source": "github"
						},
						"packages": [
							{
								"registryType": "npm",
								"identifier": "notion-mcp",
								"version": "1.0.0",
								"runtimeHint": "node",
								"transport": {
									"type": "stdio"
								},
								"packageArguments": [
									{
										"type": "positional",
										"value": "notion-mcp"
									}
								],
								"environmentVariables": []
							}
						]
					},
					"_meta": {
						"io.modelcontextprotocol.registry/official": {
							"status": "active"
						}
					}
				}
			]
		}`

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(response))
	}))
	defer registryServer.Close()

	// Test adding tool with custom ID
	customToolID := "my-notion"
	err = AddMCPTool(context.Background(), "test-workflow", "notion", registryServer.URL, "", customToolID, false)
	if err != nil {
		t.Fatalf("AddMCPTool failed: %v", err)
	}

	// Read the updated workflow file
	updatedContent, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("Failed to read updated workflow: %v", err)
	}

	updatedContentStr := string(updatedContent)

	// Check that the custom tool ID was used
	if !strings.Contains(updatedContentStr, "my-notion:") {
		t.Error("Expected custom tool ID 'my-notion' to be used")
	}

	// Check that the original ID is not used
	if strings.Contains(updatedContentStr, "notion-mcp:") {
		t.Error("Expected original tool ID 'notion-mcp' not to be used")
	}
}

func TestCreateMCPToolConfig_StdioTransport(t *testing.T) {
	server := &MCPRegistryServerForProcessing{
		Name:      "io.github.example/test-server",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"test-server"},
		Config: map[string]any{
			"env": map[string]any{
				"TEST_TOKEN": "${TEST_TOKEN}",
			},
		},
	}

	config, err := createMCPToolConfig(server, "", "https://api.mcp.github.com/v0", false)
	if err != nil {
		t.Fatalf("createMCPToolConfig failed: %v", err)
	}

	mcpSection, ok := config["mcp"].(map[string]any)
	if !ok {
		t.Fatal("Expected mcp section to be a map")
	}

	if mcpSection["type"] != "stdio" {
		t.Errorf("Expected type 'stdio', got '%v'", mcpSection["type"])
	}

	if mcpSection["command"] != "npx" {
		t.Errorf("Expected command 'npx', got '%v'", mcpSection["command"])
	}

	args, ok := mcpSection["args"].([]string)
	if !ok || len(args) != 1 || args[0] != "test-server" {
		t.Errorf("Expected args ['test-server'], got %v", mcpSection["args"])
	}

	// Check that environment variables are converted to GitHub Actions syntax
	env, ok := mcpSection["env"].(map[string]string)
	if !ok {
		t.Fatal("Expected env section to be a map[string]string")
	}

	if env["TEST_TOKEN"] != "${{ secrets.TEST_TOKEN }}" {
		t.Errorf("Expected env TEST_TOKEN to be '${{ secrets.TEST_TOKEN }}', got '%s'", env["TEST_TOKEN"])
	}

	// Check that registry field contains the direct server URL with server name
	expectedRegistry := "https://api.mcp.github.com/v0/servers/io.github.example/test-server"
	if mcpSection["registry"] != expectedRegistry {
		t.Errorf("Expected registry to be '%s', got '%v'", expectedRegistry, mcpSection["registry"])
	}
}

func TestCreateMCPToolConfig_StdioCommandAndArgs(t *testing.T) {
	tests := []struct {
		name   string
		server MCPRegistryServerForProcessing
		want   map[string]any
	}{
		{
			name: "nil config uses runtime hint and combines arguments",
			server: MCPRegistryServerForProcessing{
				RuntimeHint: "node", Command: "fallback",
				RuntimeArguments: []string{"--runtime"}, Args: []string{"server.js"},
			},
			want: map[string]any{"command": "node", "args": []string{"--runtime", "server.js"}},
		},
		{
			name: "config without container uses runtime hint and combines arguments",
			server: MCPRegistryServerForProcessing{
				RuntimeHint: "node", Command: "fallback",
				RuntimeArguments: []string{"--runtime"}, Args: []string{"server.js"},
				Config: map[string]any{"env": map[string]any{"TOKEN": "${TOKEN}"}},
			},
			want: map[string]any{
				"command": "node", "args": []string{"--runtime", "server.js"},
				"env": map[string]string{"TOKEN": "${{ secrets.TOKEN }}"},
			},
		},
		{
			name:   "nil config falls back to command",
			server: MCPRegistryServerForProcessing{Command: "npx", Args: []string{"server"}},
			want:   map[string]any{"command": "npx", "args": []string{"server"}},
		},
		{
			name:   "nil config omits empty command and args",
			server: MCPRegistryServerForProcessing{},
			want:   map[string]any{},
		},
		{
			name:   "config without container omits empty command and args",
			server: MCPRegistryServerForProcessing{Config: map[string]any{}},
			want:   map[string]any{},
		},
		{
			name: "non-string container does not fall back",
			server: MCPRegistryServerForProcessing{
				Command: "npx", Args: []string{"server"},
				Config: map[string]any{"container": 42, "env": map[string]any{"TOKEN": "${TOKEN}"}},
			},
			want: map[string]any{},
		},
		{
			name: "string container keeps container behavior",
			server: MCPRegistryServerForProcessing{
				Command: "npx", Args: []string{"server"},
				Config: map[string]any{"container": "image", "env": map[string]any{"TOKEN": "${TOKEN}"}},
			},
			want: map[string]any{"container": "image", "env": map[string]string{"TOKEN": "${{ secrets.TOKEN }}"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.server.Name = "test-server"
			tt.server.Transport = "stdio"
			config, err := createMCPToolConfig(&tt.server, "", "https://example.com", false)
			if err != nil {
				t.Fatalf("createMCPToolConfig failed: %v", err)
			}
			tt.want["type"] = "stdio"
			tt.want["registry"] = "https://example.com/servers/test-server"
			want := map[string]any{"mcp": tt.want}
			if !reflect.DeepEqual(config, want) {
				t.Errorf("config = %#v, want %#v", config, want)
			}
		})
	}
}

func TestCreateMCPToolConfig_PreferredTransport(t *testing.T) {
	t.Parallel()
	server := &MCPRegistryServerForProcessing{
		Name:      "io.github.example/test-server",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"test-server"},
		Config: map[string]any{
			"container": "test-image:latest",
		},
	}

	// Test with preferred docker transport
	config, err := createMCPToolConfig(server, "docker", "https://api.mcp.github.com/v0", false)
	if err != nil {
		t.Fatalf("createMCPToolConfig failed: %v", err)
	}

	mcpSection, ok := config["mcp"].(map[string]any)
	if !ok {
		t.Fatal("Expected mcp section to be a map")
	}

	if mcpSection["type"] != "docker" {
		t.Errorf("Expected type 'docker', got '%v'", mcpSection["type"])
	}

	// Check that registry field contains the direct server URL with server name
	expectedRegistry := "https://api.mcp.github.com/v0/servers/io.github.example/test-server"
	if mcpSection["registry"] != expectedRegistry {
		t.Errorf("Expected registry to be '%s', got '%v'", expectedRegistry, mcpSection["registry"])
	}
}

func TestListAvailableServers(t *testing.T) {
	// Create a test HTTP server
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/servers" {
			response := ServerListResponse{
				Servers: []ServerResponse{
					{
						Server: ServerDetail{
							Name:        "io.github.makenotion/notion-mcp-server",
							Description: "Connect to Notion API",
							Version:     "1.0.0",
						},
						Meta: map[string]any{
							"io.modelcontextprotocol.registry/official": map[string]any{
								"status": "active",
							},
						},
					},
					{
						Server: ServerDetail{
							Name:        "io.github.example/github-mcp-server",
							Description: "Connect to GitHub API",
							Version:     "1.0.0",
						},
						Meta: map[string]any{
							"io.modelcontextprotocol.registry/official": map[string]any{
								"status": "active",
							},
						},
					},
				},
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(response)
		} else {
			http.NotFound(w, r)
		}
	}))
	defer testServer.Close()

	// Test listing servers
	err := listAvailableServers(context.Background(), testServer.URL, false)
	if err != nil {
		t.Errorf("listAvailableServers failed: %v", err)
	}
}

func TestCleanMCPToolID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "remove -mcp suffix",
			input:    "notion-mcp",
			expected: "notion",
		},
		{
			name:     "remove mcp- prefix",
			input:    "mcp-notion",
			expected: "notion",
		},
		{
			name:     "remove both prefix and suffix",
			input:    "mcp-notion-mcp",
			expected: "notion",
		},
		{
			name:     "no changes needed",
			input:    "notion",
			expected: "notion",
		},
		{
			name:     "complex name with mcp suffix",
			input:    "some-server-mcp",
			expected: "some-server",
		},
		{
			name:     "complex name with mcp prefix",
			input:    "mcp-some-server",
			expected: "some-server",
		},
		{
			name:     "mcp only should remain unchanged",
			input:    "mcp",
			expected: "mcp",
		},
		{
			name:     "edge case: mcp-mcp",
			input:    "mcp-mcp",
			expected: "mcp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := stringutil.SanitizeToolID(tt.input)
			if result != tt.expected {
				t.Errorf("stringutil.SanitizeToolID(%s) = %s, expected %s", tt.input, result, tt.expected)
			}
		})
	}
}
