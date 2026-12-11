//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
)

func TestInitRepository_WithMCP(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := testutil.TempDir(t, "test-*")

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldWd)
	}()
	err = os.Chdir(tempDir)
	if err != nil {
		t.Fatalf("Failed to change directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Fatalf("Failed to init git repo: %v", err)
	}

	// Create go.mod for the copilot-setup-steps.yml to reference
	goModContent := []byte("module github.com/test/repo\n\ngo 1.23\n")
	if err := os.WriteFile("go.mod", goModContent, 0644); err != nil {
		t.Fatalf("Failed to create go.mod: %v", err)
	}

	// Call the function with MCP flag (no campaign agent)
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with MCP returned error: %v", err)
	}

	// Verify standard files were created
	gitAttributesPath := filepath.Join(tempDir, ".gitattributes")
	if _, err := os.Stat(gitAttributesPath); os.IsNotExist(err) {
		t.Errorf("Expected .gitattributes file to exist")
	}

	// Verify copilot-setup-steps.yml was created
	setupStepsPath := filepath.Join(tempDir, ".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); os.IsNotExist(err) {
		t.Errorf("Expected copilot-setup-steps.yml to exist")
	} else {
		// Verify content contains key elements
		content, err := os.ReadFile(setupStepsPath)
		if err != nil {
			t.Fatalf("Failed to read copilot-setup-steps.yml: %v", err)
		}
		contentStr := string(content)

		if !strings.Contains(contentStr, "name: \"Copilot Setup Steps\"") {
			t.Errorf("Expected copilot-setup-steps.yml to contain workflow name")
		}
		if !strings.Contains(contentStr, "copilot-setup-steps:") {
			t.Errorf("Expected copilot-setup-steps.yml to contain job name")
		}
		if !strings.Contains(contentStr, "install-gh-aw.sh") {
			t.Errorf("Expected copilot-setup-steps.yml to contain gh-aw installation steps with bash script")
		}
	}

	// Verify .github/mcp.json was created
	mcpConfigPath := filepath.Join(tempDir, mcpConfigFilePath)
	if _, err := os.Stat(mcpConfigPath); os.IsNotExist(err) {
		t.Errorf("Expected .github/mcp.json to exist")
	} else {
		// Verify content is valid JSON with gh-aw server
		content, err := os.ReadFile(mcpConfigPath)
		if err != nil {
			t.Fatalf("Failed to read .github/mcp.json: %v", err)
		}

		var config MCPConfig
		if err := json.Unmarshal(content, &config); err != nil {
			t.Fatalf("Failed to parse .github/mcp.json: %v", err)
		}

		if _, exists := config.MCPServers["github-agentic-workflows"]; !exists {
			t.Errorf("Expected .github/mcp.json to contain github-agentic-workflows server")
		}

		server := config.MCPServers["github-agentic-workflows"]
		if server.Type != "local" {
			t.Errorf("Expected type to be 'local', got %s", server.Type)
		}
		if server.Command != "gh" {
			t.Errorf("Expected command to be 'gh', got %s", server.Command)
		}
		expectedArgs := []string{"aw", "mcp-server", "--allow-write-tools"}
		if !reflect.DeepEqual(server.Args, expectedArgs) {
			t.Errorf("Expected args to be %v, got %v", expectedArgs, server.Args)
		}
		expectedTools := []string{"compile", "audit", "logs", "mcp-inspect", "status", "audit-diff", "work-queue", "health", "checks"}
		if !reflect.DeepEqual(server.Tools, expectedTools) {
			t.Errorf("Expected tools %v, got %v", expectedTools, server.Tools)
		}
	}
}

func TestInitRepository_MCP_Idempotent(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := testutil.TempDir(t, "test-*")

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldWd)
	}()
	err = os.Chdir(tempDir)
	if err != nil {
		t.Fatalf("Failed to change directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Fatalf("Failed to init git repo: %v", err)
	}

	// Create go.mod
	goModContent := []byte("module github.com/test/repo\n\ngo 1.23\n")
	if err := os.WriteFile("go.mod", goModContent, 0644); err != nil {
		t.Fatalf("Failed to create go.mod: %v", err)
	}

	// Call the function first time with MCP
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with MCP returned error on first call: %v", err)
	}

	// Call the function second time with MCP
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with MCP returned error on second call: %v", err)
	}

	// Verify files still exist
	setupStepsPath := filepath.Join(tempDir, ".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); os.IsNotExist(err) {
		t.Errorf("Expected copilot-setup-steps.yml to exist after second call")
	}

	mcpConfigPath := filepath.Join(tempDir, mcpConfigFilePath)
	if _, err := os.Stat(mcpConfigPath); os.IsNotExist(err) {
		t.Errorf("Expected .github/mcp.json to exist after second call")
	}
}

func TestEnsureMCPConfig_UpdatesExistingFile(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := testutil.TempDir(t, "test-*")

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldWd)
	}()
	err = os.Chdir(tempDir)
	if err != nil {
		t.Fatalf("Failed to change directory: %v", err)
	}

	// Create initial .github/mcp.json with a different server
	initialConfig := MCPConfig{
		MCPServers: map[string]VSCodeMCPServer{
			"other-server": {
				Command: "other-command",
				Args:    []string{"arg1"},
			},
		},
	}
	initialData, _ := json.MarshalIndent(initialConfig, "", "  ")
	mcpConfigPath := filepath.Join(tempDir, mcpConfigFilePath)
	if err := os.MkdirAll(filepath.Dir(mcpConfigPath), 0755); err != nil {
		t.Fatalf("Failed to create MCP config directory: %v", err)
	}
	if err := os.WriteFile(mcpConfigPath, initialData, 0644); err != nil {
		t.Fatalf("Failed to write initial .github/mcp.json: %v", err)
	}

	// Call ensureMCPConfig
	if err := ensureMCPConfig(false); err != nil {
		t.Fatalf("ensureMCPConfig() returned error: %v", err)
	}

	// Verify the config was updated in place
	content, err := os.ReadFile(mcpConfigPath)
	if err != nil {
		t.Fatalf("Failed to read .github/mcp.json: %v", err)
	}

	var config MCPConfig
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatalf("Failed to parse .github/mcp.json: %v", err)
	}

	// Check that other-server still exists
	if _, exists := config.MCPServers["other-server"]; !exists {
		t.Errorf("Expected existing 'other-server' to be preserved")
	}

	server, exists := config.MCPServers["github-agentic-workflows"]
	if !exists {
		t.Fatalf("Expected 'github-agentic-workflows' server to be added")
	}
	if server.Type != "local" {
		t.Errorf("Expected type 'local', got %q", server.Type)
	}
	if server.Command != "gh" {
		t.Errorf("Expected command 'gh', got %q", server.Command)
	}
}

func TestEnsureCopilotSetupSteps_RendersInstructions(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := testutil.TempDir(t, "test-*")

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldWd)
	}()
	err = os.Chdir(tempDir)
	if err != nil {
		t.Fatalf("Failed to change directory: %v", err)
	}

	// Create .github/workflows directory
	workflowsDir := filepath.Join(".github", "workflows")
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}

	// Create custom copilot-setup-steps.yml without extension install step
	setupStepsPath := filepath.Join(workflowsDir, "copilot-setup-steps.yml")
	customContent := `name: "Copilot Setup Steps"

jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    steps:
      - name: Some step
        run: echo 'some'

      - name: Build code
        run: make build
`
	if err := os.WriteFile(setupStepsPath, []byte(customContent), 0644); err != nil {
		t.Fatalf("Failed to write custom setup steps: %v", err)
	}

	// Call ensureCopilotSetupSteps
	if err := ensureCopilotSetupSteps(context.Background(), false, workflow.ActionModeDev, "dev"); err != nil {
		t.Fatalf("ensureCopilotSetupSteps(context.Background()) returned error: %v", err)
	}

	// Verify the file was NOT modified (should render instructions instead)
	content, err := os.ReadFile(setupStepsPath)
	if err != nil {
		t.Fatalf("Failed to read setup steps file: %v", err)
	}

	contentStr := string(content)

	// File should remain unchanged
	if contentStr != customContent {
		t.Errorf("Expected file to remain unchanged (should render instructions instead of modifying)")
	}

	// Verify extension install step was NOT injected
	if strings.Contains(contentStr, "Install gh-aw extension") {
		t.Errorf("Expected extension install step to NOT be injected (should render instructions instead)")
	}
}

func TestEnsureCopilotSetupSteps_SkipsWhenStepExists(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := testutil.TempDir(t, "test-*")

	// Change to temp directory
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldWd)
	}()
	err = os.Chdir(tempDir)
	if err != nil {
		t.Fatalf("Failed to change directory: %v", err)
	}

	// Create .github/workflows directory
	workflowsDir := filepath.Join(".github", "workflows")
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatalf("Failed to create workflows directory: %v", err)
	}

	// Create copilot-setup-steps.yml that already has the extension install step
	setupStepsPath := filepath.Join(workflowsDir, "copilot-setup-steps.yml")
	customContent := `name: "Copilot Setup Steps"

jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout code
        uses: actions/checkout@v5

      - name: Install gh-aw extension
        run: |
          curl -fsSL https://raw.githubusercontent.com/github/gh-aw/refs/heads/main/install-gh-aw.sh | bash

      - name: Build code
        run: make build
`
	if err := os.WriteFile(setupStepsPath, []byte(customContent), 0644); err != nil {
		t.Fatalf("Failed to write custom setup steps: %v", err)
	}

	// Call ensureCopilotSetupSteps
	if err := ensureCopilotSetupSteps(context.Background(), false, workflow.ActionModeDev, "dev"); err != nil {
		t.Fatalf("ensureCopilotSetupSteps(context.Background()) returned error: %v", err)
	}

	// Verify the file was not modified (content should be the same)
	content, err := os.ReadFile(setupStepsPath)
	if err != nil {
		t.Fatalf("Failed to read setup steps file: %v", err)
	}

	if string(content) != customContent {
		t.Errorf("Expected file to remain unchanged when extension step already exists")
	}
}
