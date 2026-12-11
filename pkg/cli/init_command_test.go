//go:build !integration

package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitAutoMergeRequiresPR(t *testing.T) {
	t.Parallel()
	cmd := NewInitCommand()
	flag := cmd.Flags().Lookup("auto-merge")
	require.NotNil(t, flag)
	assert.Equal(t, "false", flag.DefValue)
	assert.Contains(t, flag.Usage, "requires --create-pull-request")
	require.NoError(t, cmd.Flags().Set("auto-merge", "true"))
	require.ErrorContains(t, cmd.RunE(cmd, nil), "--auto-merge requires --create-pull-request")
	require.ErrorContains(t, InitRepository(InitOptions{AutoMerge: true}), "--auto-merge requires --create-pull-request")
}

func TestInitCommandNoGitattributes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		skip     bool
		existing bool
	}{
		{name: "default"},
		{name: "skip missing", skip: true},
		{name: "skip existing", skip: true, existing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			chdirForTest(t, dir)
			require.NoError(t, exec.Command("git", "init").Run())
			t.Setenv("CI", "true")
			path := filepath.Join(dir, ".gitattributes")
			if tc.existing {
				require.NoError(t, os.WriteFile(path, []byte("existing\n"), 0o644))
			}
			cmd := NewInitCommand()
			args := []string{"--no-skill", "--no-agent", "--no-mcp"}
			if tc.skip {
				args = append(args, "--no-gitattributes")
			}
			cmd.SetArgs(args)
			require.NoError(t, cmd.Execute())
			switch {
			case tc.existing:
				content, err := os.ReadFile(path)
				require.NoError(t, err)
				require.Equal(t, "existing\n", string(content))
			case tc.skip:
				require.NoFileExists(t, path)
			default:
				content, err := os.ReadFile(path)
				require.NoError(t, err)
				require.Contains(t, string(content), ".lock.yml")
			}
			require.FileExists(t, filepath.Join(dir, ".vscode", "settings.json"))
		})
	}
}

func TestInitCommandAutoMergePropagation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		prFlag    string
		autoMerge bool
	}{
		{name: "default", prFlag: "pr"},
		{name: "short PR flag", prFlag: "pr", autoMerge: true},
		{name: "long PR flag", prFlag: "create-pull-request", autoMerge: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := initPRTransferRepo(t)
			chdirForTest(t, repoDir)
			prependFakeGH(t, "exit 0\n")
			t.Setenv("CI", "true")
			originalCreatePR := createPRRunGHContextWithHost
			originalAutoMerge := autoMergeRunGH
			t.Cleanup(func() {
				createPRRunGHContextWithHost = originalCreatePR
				autoMergeRunGH = originalAutoMerge
			})
			const prURL = "https://github.com/octo/repo/pull/42"
			created := false
			createPRRunGHContextWithHost = func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
				if args[0] == "repo" {
					return []byte(`{"owner":{"login":"octo"},"name":"repo"}`), nil
				}
				created = true
				return []byte(prURL), nil
			}
			autoMergeCalls := 0
			enableErr := errors.New("auto-merge unavailable")
			autoMergeRunGH = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				assert.True(t, created, "auto-merge must happen after PR creation")
				autoMergeCalls++
				return nil, enableErr
			}
			cmd := NewInitCommand()
			for _, flag := range []string{tc.prFlag, "no-skill", "no-agent", "no-mcp"} {
				require.NoError(t, cmd.Flags().Set(flag, "true"))
			}
			if tc.autoMerge {
				require.NoError(t, cmd.Flags().Set("auto-merge", "true"))
			}
			err := cmd.RunE(cmd, nil)
			if tc.autoMerge {
				require.ErrorIs(t, err, enableErr)
				require.ErrorContains(t, err, prURL)
				assert.Equal(t, 1, autoMergeCalls)
			} else {
				require.NoError(t, err)
				assert.Zero(t, autoMergeCalls)
			}
			assert.True(t, created)
			assert.Equal(t, "main", strings.TrimSpace(gitOutput(t, repoDir, "branch", "--show-current")))
		})
	}
}

func TestNewInitCommand(t *testing.T) {
	t.Parallel()

	cmd := NewInitCommand()

	if cmd == nil {
		t.Fatal("NewInitCommand() returned nil")
	}

	if cmd.Use != "init [--codespaces[=REPOS]]" {
		t.Errorf("Expected Use to include optional Codespaces repositories, got %q", cmd.Use)
	}

	if cmd.Short == "" {
		t.Error("Expected Short description to be set")
	}

	if cmd.Long == "" {
		t.Error("Expected Long description to be set")
	}

	// Verify flags
	noMcpFlag := cmd.Flags().Lookup("no-mcp")
	if noMcpFlag == nil {
		t.Error("Expected 'no-mcp' flag to be defined")
		return
	}

	noSkillFlag := cmd.Flags().Lookup("no-skill")
	if noSkillFlag == nil {
		t.Error("Expected 'no-skill' flag to be defined")
		return
	}

	noAgentFlag := cmd.Flags().Lookup("no-agent")
	if noAgentFlag == nil {
		t.Error("Expected 'no-agent' flag to be defined")
		return
	}

	// Verify hidden --mcp flag still exists for backward compatibility
	mcpFlag := cmd.Flags().Lookup("mcp")
	if mcpFlag == nil {
		t.Error("Expected 'mcp' flag to be defined (for backward compatibility)")
		return
	}

	engineFlag := cmd.Flags().Lookup("engine")
	if engineFlag == nil {
		t.Error("Expected 'engine' flag to be defined")
		return
	}
	if engineFlag.Hidden {
		t.Error("Expected 'engine' flag to be visible")
	}

	// Verify --mcp flag is hidden
	if !mcpFlag.Hidden {
		t.Error("Expected 'mcp' flag to be hidden")
	}

	if noMcpFlag.DefValue != "false" {
		t.Errorf("Expected no-mcp flag default to be 'false', got %q", noMcpFlag.DefValue)
	}
	if noSkillFlag.DefValue != "false" {
		t.Errorf("Expected no-skill flag default to be 'false', got %q", noSkillFlag.DefValue)
	}
	if noAgentFlag.DefValue != "false" {
		t.Errorf("Expected no-agent flag default to be 'false', got %q", noAgentFlag.DefValue)
	}

	if mcpFlag.DefValue != "false" {
		t.Errorf("Expected mcp flag default to be 'false', got %q", mcpFlag.DefValue)
	}

	codespaceFlag := cmd.Flags().Lookup("codespaces")
	if codespaceFlag == nil {
		t.Error("Expected 'codespaces' flag to be defined")
		return
	}
	if !strings.Contains(codespaceFlag.Usage, "or use without a value for the current repo only") {
		t.Errorf("Expected codespaces flag help text to mention value-optional usage, got %q", codespaceFlag.Usage)
	}
	if !strings.Contains(cmd.Use, "[=REPOS]") {
		t.Errorf("Expected init usage to show the optional repository placeholder, got %q", cmd.Use)
	}

	// String flags without NoOptDefVal require an explicit value
	if codespaceFlag.DefValue != "" {
		t.Errorf("Expected codespaces flag default to be '', got %q", codespaceFlag.DefValue)
	}

	// Verify NoOptDefVal is set so --codespaces can be used without a value
	if codespaceFlag.NoOptDefVal == "" {
		t.Errorf("Expected codespaces flag NoOptDefVal to be non-empty (optional value), got %q", codespaceFlag.NoOptDefVal)
	}

	// Check create-pull-request flags
	createPRFlag := cmd.Flags().Lookup("create-pull-request")
	if createPRFlag == nil {
		t.Error("Expected 'create-pull-request' flag to be defined")
		return
	}

	prFlag := cmd.Flags().Lookup("pr")
	if prFlag == nil {
		t.Error("Expected 'pr' flag to be defined (alias)")
		return
	}

	// Verify --pr flag is hidden
	if !prFlag.Hidden {
		t.Error("Expected 'pr' flag to be hidden")
	}
}

func TestInitCommandCodespacesFlagParsing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		args      []string
		wantValue string
		wantArgs  []string
	}{
		{
			name:      "bare flag uses no-opt default",
			args:      []string{"--codespaces"},
			wantValue: " ",
			wantArgs:  nil,
		},
		{
			name:      "equals form consumes explicit value",
			args:      []string{"--codespaces=repo1,repo2"},
			wantValue: "repo1,repo2",
			wantArgs:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cmd := NewInitCommand()
			flagSet := pflag.NewFlagSet("init", pflag.ContinueOnError)
			flagSet.AddFlagSet(cmd.Flags())

			if err := flagSet.Parse(tt.args); err != nil {
				t.Fatalf("Parse(%v) failed: %v", tt.args, err)
			}

			gotValue, err := flagSet.GetString("codespaces")
			if err != nil {
				t.Fatalf("GetString(codespaces) failed: %v", err)
			}
			if gotValue != tt.wantValue {
				t.Fatalf("codespaces value = %q, want %q", gotValue, tt.wantValue)
			}
			if gotArgs := flagSet.Args(); !equalStrings(gotArgs, tt.wantArgs) {
				t.Fatalf("remaining args = %v, want %v", gotArgs, tt.wantArgs)
			}
		})
	}
}

func TestInitCommandHelp(t *testing.T) {
	t.Parallel()

	cmd := NewInitCommand()

	// Test that help can be generated without error
	helpText := cmd.Long
	if !strings.Contains(helpText, "Initialize") {
		t.Error("Expected help text to contain 'Initialize'")
	}

	if !strings.Contains(helpText, ".gitattributes") {
		t.Error("Expected help text to mention .gitattributes")
	}

	if !strings.Contains(helpText, ".github/agents/agentic-workflows.md") {
		t.Error("Expected help text to mention removal of the legacy agent")
	}

	if !strings.Contains(helpText, ".github/skills/agentic-workflows/SKILL.md") {
		t.Error("Expected help text to mention the agentic workflows dispatcher skill")
	}

	if !strings.Contains(helpText, "Copilot") {
		t.Error("Expected help text to mention Copilot")
	}

	if !strings.Contains(helpText, "non-interactive repository setup") {
		t.Error("Expected help text to mention non-interactive setup")
	}

	exampleStart := strings.Index(cmd.Example, "gh aw add ")
	require.NotEqual(t, -1, exampleStart)
	fields := strings.Fields(cmd.Example[exampleStart:])
	require.GreaterOrEqual(t, len(fields), 4)
	_, err := parseWorkflowSpec(fields[3])
	require.NoError(t, err)

	if strings.Contains(helpText, "Usage:") {
		t.Error("Expected init long help text to not embed a Usage section")
	}
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestInitCommandInteractiveModeDetection(t *testing.T) {
	t.Parallel()

	// Test that interactive mode is triggered when no flags are set
	// We can't test the actual interactive prompts in unit tests, but we can
	// verify that the command structure supports the detection logic

	cmd := NewInitCommand()

	// Verify that all the flags exist that are checked for interactive mode detection
	requiredFlags := []string{"mcp", "no-mcp", "no-skill", "no-agent", "codespaces", "completions", "create-pull-request", "pr"}
	for _, flagName := range requiredFlags {
		flag := cmd.Flags().Lookup(flagName)
		if flag == nil {
			t.Errorf("Expected flag %q to exist for interactive mode detection", flagName)
		}
	}
}

func TestInitCommandRequiresCopilotEngineForCopilotArtifacts(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}
	if err := exec.Command("git", "config", "user.name", "Test User").Run(); err != nil {
		t.Fatalf("Failed to set git user.name: %v", err)
	}
	if err := exec.Command("git", "config", "user.email", "test@example.com").Run(); err != nil {
		t.Fatalf("Failed to set git user.email: %v", err)
	}

	cmd := NewInitCommand()
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init command failed: %v", err)
	}

	agentPath := filepath.Join(".github", "agents", "agentic-workflows.md")
	if _, err := os.Stat(agentPath); !os.IsNotExist(err) {
		t.Errorf("Expected Agentic Workflows custom agent file to not be created by default")
	}
	if _, err := os.Stat(filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")); err != nil {
		t.Errorf("Expected dispatcher skill file to be created by default: %v", err)
	}
	if _, err := os.Stat(mcpConfigFilePath); !os.IsNotExist(err) {
		t.Error("Expected .github/mcp.json to not be created by default")
	}
	if _, err := os.Stat(filepath.Join(".github", "workflows", "copilot-setup-steps.yml")); !os.IsNotExist(err) {
		t.Error("Expected copilot-setup-steps.yml to not be created by default")
	}

	cmd = NewInitCommand()
	cmd.SetArgs([]string{"--engine", "copilot"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --engine copilot failed: %v", err)
	}

	if _, err := os.Stat(agentPath); !os.IsNotExist(err) {
		t.Errorf("Expected legacy custom agent to remain absent with --engine copilot, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")); err != nil {
		t.Errorf("Expected dispatcher skill file with --engine copilot: %v", err)
	}
	if _, err := os.Stat(mcpConfigFilePath); err != nil {
		t.Errorf("Expected .github/mcp.json with --engine copilot: %v", err)
	}
	if _, err := os.Stat(filepath.Join(".github", "workflows", "copilot-setup-steps.yml")); err != nil {
		t.Errorf("Expected copilot-setup-steps.yml with --engine copilot: %v", err)
	}
}

func TestInitRepositoryBasic(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo (required for some init operations)
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	if err := exec.Command("git", "config", "user.name", "Test User").Run(); err != nil {
		t.Fatalf("Failed to set git user.name: %v", err)
	}
	if err := exec.Command("git", "config", "user.email", "test@example.com").Run(); err != nil {
		t.Fatalf("Failed to set git user.email: %v", err)
	}

	// Test basic init with the Copilot engine and MCP enabled.
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) failed: %v", err)
	}

	// Verify .gitattributes was created/updated
	gitAttributesPath := ".gitattributes"
	if _, err := os.Stat(gitAttributesPath); os.IsNotExist(err) {
		t.Error("Expected .gitattributes to be created")
	}

	// Read and verify .gitattributes content
	content, err := os.ReadFile(gitAttributesPath)
	if err != nil {
		t.Fatalf("Failed to read .gitattributes: %v", err)
	}

	expectedEntry := ".github/workflows/*.lock.yml linguist-generated=true"
	if !strings.Contains(string(content), expectedEntry) {
		t.Errorf("Expected .gitattributes to contain %q", expectedEntry)
	}

	// Verify Copilot MCP files were created.
	mcpConfigPath := mcpConfigFilePath
	if _, err := os.Stat(mcpConfigPath); os.IsNotExist(err) {
		t.Error("Expected .github/mcp.json to be created for the Copilot engine")
	}

	setupStepsPath := filepath.Join(".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); os.IsNotExist(err) {
		t.Error("Expected .github/workflows/copilot-setup-steps.yml to be created for the Copilot engine")
	}

	skillPath := filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")
	if _, err := os.Stat(skillPath); os.IsNotExist(err) {
		t.Errorf("Expected dispatcher skill file to be created at %s", skillPath)
	}

	assert.NoFileExists(t, filepath.Join(".github", "agents", "agentic-workflows.md"))
}

func TestInitRepositoryWithMCP(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Test init with MCP explicitly enabled (same as default)
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with MCP failed: %v", err)
	}

	// Verify .github/mcp.json was created
	mcpConfigPath := mcpConfigFilePath
	if _, err := os.Stat(mcpConfigPath); os.IsNotExist(err) {
		t.Error("Expected .github/mcp.json to be created")
	}

	// Verify copilot-setup-steps.yml was created
	setupStepsPath := filepath.Join(".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); os.IsNotExist(err) {
		t.Error("Expected .github/workflows/copilot-setup-steps.yml to be created")
	}
}

func TestInitRepositoryWithNoMCP(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Test init with --no-mcp flag (mcp=false)
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: false, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with --no-mcp failed: %v", err)
	}

	// Verify .github/mcp.json was NOT created
	mcpConfigPath := mcpConfigFilePath
	if _, err := os.Stat(mcpConfigPath); err == nil {
		t.Error("Expected .github/mcp.json to NOT be created with --no-mcp flag")
	}

	// Verify copilot-setup-steps.yml was NOT created
	setupStepsPath := filepath.Join(".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); err == nil {
		t.Error("Expected .github/workflows/copilot-setup-steps.yml to NOT be created with --no-mcp flag")
	}

	// Verify basic files were still created
	if _, err := os.Stat(".gitattributes"); os.IsNotExist(err) {
		t.Error("Expected .gitattributes to be created even with --no-mcp flag")
	}
	if _, err := os.Stat(filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")); os.IsNotExist(err) {
		t.Error("Expected dispatcher skill file to still be created with --no-mcp flag")
	}
	assert.NoFileExists(t, filepath.Join(".github", "agents", "agentic-workflows.md"))
}

func TestInitRepositoryWithNoSkill(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	_ = exec.Command("git", "config", "user.name", "Test User").Run()
	_ = exec.Command("git", "config", "user.email", "test@example.com").Run()

	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: false, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository() with no skill failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")); err == nil {
		t.Error("Expected dispatcher skill file to NOT be created with skill disabled")
	}
	assert.NoFileExists(t, filepath.Join(".github", "agents", "agentic-workflows.md"))
}

func TestInitRepositoryWithNoAgent(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	_ = exec.Command("git", "config", "user.name", "Test User").Run()
	_ = exec.Command("git", "config", "user.email", "test@example.com").Run()

	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: false, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository() with no agent failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")); os.IsNotExist(err) {
		t.Error("Expected dispatcher skill file to still be created with agent disabled")
	}
	if _, err := os.Stat(filepath.Join(".github", "agents", "agentic-workflows.md")); err == nil {
		t.Error("Expected Agentic Workflows custom agent file to NOT be created with agent disabled")
	}
}

func TestInitRepositoryWithNonCopilotEngineSkipsCopilotArtifacts(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	err = InitRepository(InitOptions{Verbose: false, Engine: "claude", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository with --engine claude failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")); err != nil {
		t.Errorf("Expected dispatcher skill file to be created for non-Copilot engine: %v", err)
	}
	if _, err := os.Stat(filepath.Join(".github", "agents", "agentic-workflows.md")); err == nil {
		t.Error("Expected Agentic Workflows custom agent file to NOT be created for non-Copilot engine")
	}
	if _, err := os.Stat(mcpConfigFilePath); err == nil {
		t.Error("Expected .github/mcp.json to NOT be created for non-Copilot engine")
	}
	if _, err := os.Stat(filepath.Join(".github", "workflows", "copilot-setup-steps.yml")); err == nil {
		t.Error("Expected copilot-setup-steps.yml to NOT be created for non-Copilot engine")
	}
	if _, err := os.Stat(".gitattributes"); os.IsNotExist(err) {
		t.Error("Expected .gitattributes to be created for non-Copilot engine")
	}
}

func TestInitRepositoryRemovesLegacyDispatcherAgentFile(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	_ = exec.Command("git", "config", "user.name", "Test User").Run()
	_ = exec.Command("git", "config", "user.email", "test@example.com").Run()

	legacyPath := filepath.Join(".github", "agents", "agentic-workflows.agent.md")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0755); err != nil {
		t.Fatalf("Failed to create legacy agent directory: %v", err)
	}
	if err := os.WriteFile(legacyPath, []byte("legacy dispatcher"), 0644); err != nil {
		t.Fatalf("Failed to create legacy agent file: %v", err)
	}

	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository() failed: %v", err)
	}

	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("Expected legacy dispatcher agent file to be removed, got err=%v", err)
	}

	skillPath := filepath.Join(".github", "skills", "agentic-workflows", "SKILL.md")
	if _, err := os.Stat(skillPath); os.IsNotExist(err) {
		t.Fatalf("Expected dispatcher skill file to be created at %s", skillPath)
	}
}

func TestInitCommandRetiresDispatcherAgents(t *testing.T) {
	withMockAWMarkdownFileList(t, []string{"create-agentic-workflow.md"}, nil)

	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "default"},
		{name: "copilot", args: []string{"--engine", "copilot"}},
		{name: "claude", args: []string{"--engine", "claude"}},
		{name: "opt-outs", args: []string{"--engine", "copilot", "--no-skill", "--no-agent"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			chdirForTest(t, dir)
			t.Setenv("CI", "true")
			require.NoError(t, exec.Command("git", "init", "--quiet").Run())

			agentsDir := filepath.Join(dir, ".github", "agents")
			require.NoError(t, os.MkdirAll(agentsDir, 0o755))
			for _, name := range []string{"agentic-workflows.md", "agentic-workflows.agent.md", "other-agent.md"} {
				require.NoError(t, os.WriteFile(filepath.Join(agentsDir, name), []byte("existing agent\n"), 0o644))
			}

			for range 2 {
				cmd := NewInitCommand()
				cmd.SetArgs(append([]string{"--no-mcp"}, tt.args...))
				require.NoError(t, cmd.Execute())
				assert.NoFileExists(t, filepath.Join(agentsDir, "agentic-workflows.md"))
				assert.NoFileExists(t, filepath.Join(agentsDir, "agentic-workflows.agent.md"))
				content, err := os.ReadFile(filepath.Join(agentsDir, "other-agent.md"))
				require.NoError(t, err)
				assert.Equal(t, "existing agent\n", string(content))
			}
		})
	}
}

func TestInitCommandReportsLegacyAgentRemovalFailure(t *testing.T) {
	dir := t.TempDir()
	chdirForTest(t, dir)
	t.Setenv("CI", "true")
	require.NoError(t, exec.Command("git", "init", "--quiet").Run())
	agentPath := filepath.Join(dir, ".github", "agents", "agentic-workflows.md")
	require.NoError(t, os.MkdirAll(agentPath, 0o755))

	cmd := NewInitCommand()
	cmd.SetArgs([]string{"--no-mcp", "--no-skill"})
	require.ErrorContains(t, cmd.Execute(), "failed to remove legacy agent")
	assert.DirExists(t, agentPath)
}

func TestInitCommandRejectsLegacyAgentOutsideRepository(t *testing.T) {
	dir := t.TempDir()
	chdirForTest(t, dir)
	t.Setenv("CI", "true")
	require.NoError(t, exec.Command("git", "init", "--quiet").Run())

	outside := t.TempDir()
	outsideAgent := filepath.Join(outside, "agentic-workflows.md")
	require.NoError(t, os.WriteFile(outsideAgent, []byte("outside\n"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".github"), 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, ".github", "agents")))

	cmd := NewInitCommand()
	cmd.SetArgs([]string{"--no-mcp", "--no-skill"})
	require.ErrorContains(t, cmd.Execute(), "failed to inspect legacy agent")
	assert.FileExists(t, outsideAgent)
}

func TestInitRepositoryWithMCPBackwardCompatibility(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Test init with deprecated --mcp flag for backward compatibility (mcp=true)
	cmd := NewInitCommand()
	cmd.SetArgs([]string{"--engine", "copilot", "--mcp"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --engine copilot --mcp failed: %v", err)
	}

	// Verify .github/mcp.json was created
	mcpConfigPath := mcpConfigFilePath
	if _, err := os.Stat(mcpConfigPath); os.IsNotExist(err) {
		t.Error("Expected .github/mcp.json to be created with --mcp flag (backward compatibility)")
	}

	// Verify copilot-setup-steps.yml was created
	setupStepsPath := filepath.Join(".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); os.IsNotExist(err) {
		t.Error("Expected .github/workflows/copilot-setup-steps.yml to be created with --mcp flag (backward compatibility)")
	}
}

func TestInitRepositoryVerbose(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Test verbose mode (should not error, just produce more output).
	err = InitRepository(InitOptions{Verbose: true, Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) in verbose mode failed: %v", err)
	}

	// Verify basic files were still created
	if _, err := os.Stat(".gitattributes"); os.IsNotExist(err) {
		t.Error("Expected .gitattributes to be created even in verbose mode")
	}
}

func TestInitRepositoryNotInGitRepo(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Don't initialize git repo - should fail for some operations
	err = InitRepository(InitOptions{Verbose: false, Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})

	// The function should handle this gracefully or return an error
	// Based on the implementation, ensureGitAttributes requires git
	if err == nil {
		t.Log("InitRepository(, false, false, false, nil) succeeded despite not being in a git repo")
	}
}

func TestInitRepositoryIdempotent(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Run init twice with Copilot engine options.
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("First InitRepository(, false, false, false, nil) failed: %v", err)
	}

	// Second run should be idempotent
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("Second InitRepository(, false, false, false, nil) failed: %v", err)
	}

	// Verify .gitattributes still correct
	content, err := os.ReadFile(".gitattributes")
	if err != nil {
		t.Fatalf("Failed to read .gitattributes: %v", err)
	}

	expectedEntry := ".github/workflows/*.lock.yml linguist-generated=true"

	// Count occurrences - should only appear once
	count := strings.Count(string(content), expectedEntry)
	if count != 1 {
		t.Errorf("Expected .gitattributes entry to appear exactly once, got %d occurrences", count)
	}
}

func TestInitRepositoryWithMCPIdempotent(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Run init with MCP twice
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("First InitRepository(, false, false, false, nil) with MCP failed: %v", err)
	}

	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("Second InitRepository(, false, false, false, nil) with MCP failed: %v", err)
	}

	// Verify files still exist and are correct
	mcpConfigPath := mcpConfigFilePath
	if _, err := os.Stat(mcpConfigPath); os.IsNotExist(err) {
		t.Error("Expected .github/mcp.json to still exist after second run")
	}

	setupStepsPath := filepath.Join(".github", "workflows", "copilot-setup-steps.yml")
	if _, err := os.Stat(setupStepsPath); os.IsNotExist(err) {
		t.Error("Expected copilot-setup-steps.yml to still exist after second run")
	}
}

func TestInitRepositoryCreatesDirectories(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Run init with Copilot MCP
	err = InitRepository(InitOptions{Verbose: false, Engine: "copilot", Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) failed: %v", err)
	}

	// Verify directory structure
	vscodeDir := ".vscode"
	info, err := os.Stat(vscodeDir)
	if os.IsNotExist(err) {
		t.Error("Expected .vscode directory to be created")
	} else if !info.IsDir() {
		t.Error("Expected .vscode to be a directory")
	}

	workflowsDir := filepath.Join(".github", "workflows")
	info, err = os.Stat(workflowsDir)
	if os.IsNotExist(err) {
		t.Error("Expected .github/workflows directory to be created")
	} else if !info.IsDir() {
		t.Error("Expected .github/workflows to be a directory")
	}
}

func TestInitCommandFlagValidation(t *testing.T) {
	t.Parallel()

	cmd := NewInitCommand()

	// Test that no-mcp flag is a boolean
	noMcpFlag := cmd.Flags().Lookup("no-mcp")
	if noMcpFlag == nil {
		t.Fatal("Expected 'no-mcp' flag to exist")
	}

	if noMcpFlag.Value.Type() != "bool" {
		t.Errorf("Expected no-mcp flag to be bool, got %s", noMcpFlag.Value.Type())
	}

	// Test verbose flag exists (inherited from parent command likely)
	// Note: verbose flag might be added by parent command, not in init command itself
}

func TestInitRepositoryErrorHandling(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Test init without a git repository.
	err = InitRepository(InitOptions{Verbose: false, Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})

	// Should handle error gracefully or return error
	// The actual behavior depends on implementation
	if err != nil {
		// Error is acceptable if git is required
		if !strings.Contains(err.Error(), "git") {
			t.Logf("Received error (acceptable): %v", err)
		}
	}
}

func TestInitRepositoryWithExistingFiles(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Create existing .gitattributes with different content
	existingContent := "*.md linguist-documentation=true\n"
	if err := os.WriteFile(".gitattributes", []byte(existingContent), 0644); err != nil {
		t.Fatalf("Failed to create existing .gitattributes: %v", err)
	}

	// Run init with default options.
	err = InitRepository(InitOptions{Verbose: false, Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: false, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) failed: %v", err)
	}

	// Verify existing content is preserved and new entry is added
	content, err := os.ReadFile(".gitattributes")
	if err != nil {
		t.Fatalf("Failed to read .gitattributes: %v", err)
	}

	contentStr := string(content)

	// Should contain both old and new entries
	if !strings.Contains(contentStr, "*.md linguist-documentation=true") {
		t.Error("Expected existing content to be preserved")
	}

	expectedEntry := ".github/workflows/*.lock.yml linguist-generated=true"
	if !strings.Contains(contentStr, expectedEntry) {
		t.Error("Expected new entry to be added")
	}
}

func TestInitRepositoryWithCodespace(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()

	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize git repo
	if err := exec.Command("git", "init").Run(); err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Test init with --codespaces and additional repositories.
	additionalRepos := []string{"org/repo1", "owner/repo2"}
	err = InitRepository(InitOptions{Verbose: false, Skill: true, Agent: true, MCP: true, CodespaceRepos: additionalRepos, CodespaceEnabled: true, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with codespaces failed: %v", err)
	}

	// Verify .devcontainer/devcontainer.json was created at default location
	devcontainerPath := filepath.Join(".devcontainer", "devcontainer.json")
	if _, err := os.Stat(devcontainerPath); os.IsNotExist(err) {
		t.Error("Expected .devcontainer/devcontainer.json to be created")
	}

	// Verify additional repos were added
	data, err := os.ReadFile(devcontainerPath)
	if err != nil {
		t.Fatalf("Failed to read devcontainer.json: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "org/repo1") {
		t.Error("Expected org/repo1 to be in devcontainer.json")
	}
	if !strings.Contains(content, "owner/repo2") {
		t.Error("Expected owner/repo2 to be in devcontainer.json")
	}

	// Verify basic files are still created
	gitAttributesPath := ".gitattributes"
	if _, err := os.Stat(gitAttributesPath); os.IsNotExist(err) {
		t.Error("Expected .gitattributes to be created")
	}
}

func TestInitCommandWithCodespacesNoArgs(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := testutil.TempDir(t, "test-*")

	// Save and restore original directory
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}
	defer func() {
		_ = os.Chdir(originalDir)
	}()
	if err := os.Chdir(tempDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Initialize a git repository
	err = exec.Command("git", "init").Run()
	if err != nil {
		t.Skip("Git not available")
	}

	// Create a mock git remote to test owner extraction
	err = exec.Command("git", "remote", "add", "origin", "https://github.com/testorg/testrepo.git").Run()
	if err != nil {
		t.Skip("Git not available")
	}

	// Configure git
	exec.Command("git", "config", "user.name", "Test User").Run()
	exec.Command("git", "config", "user.email", "test@example.com").Run()

	// Test init with --codespaces and no additional repositories.
	err = InitRepository(InitOptions{Verbose: false, Skill: true, Agent: true, MCP: true, CodespaceRepos: []string{}, CodespaceEnabled: true, Completions: false, CreatePR: false, RootCmd: nil})
	if err != nil {
		t.Fatalf("InitRepository(, false, false, false, nil) with codespaces (no args) failed: %v", err)
	}

	// Verify .devcontainer/devcontainer.json was created at default location
	devcontainerPath := filepath.Join(".devcontainer", "devcontainer.json")
	if _, err := os.Stat(devcontainerPath); os.IsNotExist(err) {
		t.Error("Expected .devcontainer/devcontainer.json to be created")
	}

	// Verify only current repo is configured
	data, err := os.ReadFile(devcontainerPath)
	if err != nil {
		t.Fatalf("Failed to read devcontainer.json: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "testorg/testrepo") {
		t.Error("Expected testorg/testrepo to be in devcontainer.json")
	}

	// Verify basic files are still created
	gitAttributesPath := ".gitattributes"
	if _, err := os.Stat(gitAttributesPath); os.IsNotExist(err) {
		t.Error("Expected .gitattributes to be created")
	}
}
