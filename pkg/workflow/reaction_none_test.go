//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"

	"github.com/github/gh-aw/pkg/constants"
)

func TestCommandWorkflowWithReactionNone(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "reaction-none-test")

	// Create a test markdown file with command and reaction: none and status-comment: false
	testContent := `---
on:
  command:
    name: test-bot
  reaction: none
  status-comment: false
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: copilot
strict: false
safe-outputs:
  add-comment:
---

# Command Bot with Reaction None

Test command workflow with reaction explicitly disabled.
`

	testFile := filepath.Join(tmpDir, "test-command-bot.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()

	// Parse the workflow
	workflowData, err := compiler.ParseWorkflowFile(testFile)
	if err != nil {
		t.Fatalf("Failed to parse workflow: %v", err)
	}

	// Verify command and reaction fields are parsed correctly
	if len(workflowData.Triggers.Commands.Slash.Names) != 1 || workflowData.Triggers.Commands.Slash.Names[0] != "test-bot" {
		t.Errorf("Expected Slash.Names to be ['test-bot'], got %v", workflowData.Triggers.Commands.Slash.Names)
	}

	if workflowData.Triggers.ActivationFeedback.Reaction.Type != "none" {
		t.Errorf("Expected reaction type to be 'none', got '%s'", workflowData.Triggers.ActivationFeedback.Reaction.Type)
	}

	// Compile the workflow
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	// Read the compiled workflow
	lockFile := filepath.Join(tmpDir, "test-command-bot.lock.yml")
	compiledBytes, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}
	compiled := string(compiledBytes)

	// Verify that activation job does NOT have reaction step
	if strings.Contains(compiled, "Add none reaction to the triggering item") {
		t.Error("Activation job should not have reaction step when reaction is 'none'")
	}

	// Verify that activation job does NOT have reaction permissions
	activationJobSection := extractJobSection(compiled, string(constants.ActivationJobName))
	if strings.Contains(activationJobSection, "issues: write") {
		t.Error("Activation job should not have 'issues: write' permission when reaction is 'none'")
	}
	if strings.Contains(activationJobSection, "pull-requests: write") {
		t.Error("Activation job should not have 'pull-requests: write' permission when reaction is 'none'")
	}
	if strings.Contains(activationJobSection, "discussions: write") {
		t.Error("Activation job should not have 'discussions: write' permission when reaction is 'none'")
	}

	// Verify that activation job DOES have contents: read permission for checkout
	if !strings.Contains(activationJobSection, "contents: read") {
		t.Error("Activation job should have 'contents: read' permission for checkout step")
	}

	// Verify that conclusion job IS created (to handle noop messages)
	if !strings.Contains(compiled, "conclusion:") {
		t.Error("conclusion job should be created when safe-outputs exist (to handle noop)")
	}
}

func TestCommandWorkflowDefaultReaction(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "reaction-default-test")

	// Create a test markdown file with command but no explicit reaction
	testContent := `---
on:
  command:
    name: test-bot
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: copilot
strict: false
safe-outputs:
  add-comment:
---

# Command Bot with Default Reaction

Test command workflow with default (eyes) reaction.
`

	testFile := filepath.Join(tmpDir, "test-command-bot-default.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()

	// Parse the workflow
	workflowData, err := compiler.ParseWorkflowFile(testFile)
	if err != nil {
		t.Fatalf("Failed to parse workflow: %v", err)
	}

	// Verify command is parsed correctly
	if len(workflowData.Triggers.Commands.Slash.Names) != 1 || workflowData.Triggers.Commands.Slash.Names[0] != "test-bot" {
		t.Errorf("Expected Slash.Names to be ['test-bot'], got %v", workflowData.Triggers.Commands.Slash.Names)
	}

	// Verify reaction defaults to "eyes" for command workflows
	if workflowData.Triggers.ActivationFeedback.Reaction.Type != "eyes" {
		t.Errorf("Expected reaction type to default to 'eyes' for command workflows, got '%s'", workflowData.Triggers.ActivationFeedback.Reaction.Type)
	}

	// Verify StatusComment defaults to true for command workflows
	if !workflowData.Triggers.ActivationFeedback.StatusComment.Started() {
		t.Error("Expected StatusComment to default to true for command workflows")
	}

	// Compile the workflow
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	// Read the compiled workflow
	lockFile := filepath.Join(tmpDir, "test-command-bot-default.lock.yml")
	compiledBytes, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}
	compiled := string(compiledBytes)

	// Verify that activation job HAS reaction step (moved from pre-activation)
	if !strings.Contains(compiled, "Add eyes reaction for immediate feedback") {
		t.Error("Activation job should have reaction step when reaction defaults to 'eyes'")
	}

	// Verify that activation job HAS reaction permissions
	activationJobSection := extractJobSection(compiled, string(constants.ActivationJobName))
	if !strings.Contains(activationJobSection, "issues: write") {
		t.Error("Activation job should have 'issues: write' permission when reaction is enabled")
	}
	if !strings.Contains(activationJobSection, "pull-requests: write") {
		t.Error("Activation job should have 'pull-requests: write' permission when reaction is enabled")
	}
	if !strings.Contains(activationJobSection, "discussions: write") {
		t.Error("Activation job should have 'discussions: write' permission when reaction is enabled")
	}

	// Verify that pre-activation job does NOT have reaction permissions
	preActivationJobSection := extractJobSection(compiled, string(constants.PreActivationJobName))
	if strings.Contains(preActivationJobSection, "issues: write") {
		t.Error("Pre-activation job should NOT have 'issues: write' permission (reaction moved to activation)")
	}

	// Verify that activation job has contents: read permission for checkout
	if !strings.Contains(activationJobSection, "contents: read") {
		t.Error("Activation job should have 'contents: read' permission for checkout step")
	}

	// Verify that conclusion job IS created
	if !strings.Contains(compiled, "conclusion:") {
		t.Error("conclusion job should be created when reaction is enabled and add-comment is configured")
	}
}

func TestCommandWorkflowExplicitReaction(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "reaction-explicit-test")

	// Create a test markdown file with command and explicit reaction
	testContent := `---
on:
  command:
    name: test-bot
  reaction: rocket
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: copilot
strict: false
safe-outputs:
  add-comment:
---

# Command Bot with Rocket Reaction

Test command workflow with explicit rocket reaction.
`

	testFile := filepath.Join(tmpDir, "test-command-bot-rocket.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()

	// Parse the workflow
	workflowData, err := compiler.ParseWorkflowFile(testFile)
	if err != nil {
		t.Fatalf("Failed to parse workflow: %v", err)
	}

	// Verify reaction is set to "rocket"
	if workflowData.Triggers.ActivationFeedback.Reaction.Type != "rocket" {
		t.Errorf("Expected reaction type to be 'rocket', got '%s'", workflowData.Triggers.ActivationFeedback.Reaction.Type)
	}

	// Compile the workflow
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	// Read the compiled workflow
	lockFile := filepath.Join(tmpDir, "test-command-bot-rocket.lock.yml")
	compiledBytes, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}
	compiled := string(compiledBytes)

	// Verify that activation job HAS rocket reaction step (moved from pre-activation)
	if !strings.Contains(compiled, "Add rocket reaction for immediate feedback") {
		t.Error("Activation job should have rocket reaction step")
	}

	// Verify that conclusion job IS created
	if !strings.Contains(compiled, "conclusion:") {
		t.Error("conclusion job should be created when reaction is enabled and add-comment is configured")
	}
}

func TestIssueTemplateWorkflowWithReaction(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "reaction-issue-template-test")

	// Create a test markdown file that mimics workflow-generator and campaign-generator
	testContent := `---
description: Test workflow generator with issue template trigger
on:
  issues:
    types: [opened, labeled]
    lock-for-agent: true
  reaction: "eyes"
permissions:
  contents: read
  issues: read
  pull-requests: read
engine: copilot
tools:
  github:
    toolsets: [default]
if: startsWith(github.event.issue.title, '[Test]')
safe-outputs:
  update-issue:
    status:
    body:
    target: "${{ github.event.issue.number }}"
  assign-to-agent:
timeout-minutes: 5
---

# Test Issue Template Workflow

Test workflow triggered by issue template with "eyes" reaction.
`

	testFile := filepath.Join(tmpDir, "test-issue-template.md")
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()

	// Parse the workflow
	workflowData, err := compiler.ParseWorkflowFile(testFile)
	if err != nil {
		t.Fatalf("Failed to parse workflow: %v", err)
	}

	// Verify reaction is set to "eyes"
	if workflowData.Triggers.ActivationFeedback.Reaction.Type != "eyes" {
		t.Errorf("Expected reaction type to be 'eyes', got '%s'", workflowData.Triggers.ActivationFeedback.Reaction.Type)
	}

	// Verify lock-for-agent is set
	if !workflowData.Triggers.ActivationFeedback.LockForAgent {
		t.Error("Expected LockForAgent to be true")
	}

	// Compile the workflow
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	// Read the compiled workflow
	lockFile := filepath.Join(tmpDir, "test-issue-template.lock.yml")
	compiledBytes, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}
	compiled := string(compiledBytes)

	// Verify that activation job HAS eyes reaction step (moved from pre-activation)
	if !strings.Contains(compiled, "Add eyes reaction for immediate feedback") {
		t.Error("Activation job should have eyes reaction step for issue template workflow")
	}

	// Verify that activation job HAS reaction permissions
	activationJobSection := extractJobSection(compiled, string(constants.ActivationJobName))
	if !strings.Contains(activationJobSection, "issues: write") {
		t.Error("Activation job should have 'issues: write' permission when reaction is enabled")
	}

	// Verify that lock issue step is present (due to lock-for-agent: true)
	if !strings.Contains(compiled, "Lock issue for agentic workflow") {
		t.Error("Activation job should have lock issue step when lock-for-agent is enabled")
	}

	// Verify that conclusion job IS created (for safe-outputs)
	if !strings.Contains(compiled, "conclusion:") {
		t.Error("conclusion job should be created when safe-outputs exist")
	}
}
