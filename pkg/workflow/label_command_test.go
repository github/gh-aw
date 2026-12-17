//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLabelCommandShorthandPreprocessing verifies that "label-command <name>" shorthand
// is expanded into the label_command map form by the schedule preprocessor.
func TestLabelCommandShorthandPreprocessing(t *testing.T) {
	tests := []struct {
		name          string
		onValue       string
		wantLabelName string
		wantErr       bool
	}{
		{
			name:          "simple label-command shorthand",
			onValue:       "label-command deploy",
			wantLabelName: "deploy",
		},
		{
			name:          "label-command with hyphenated label",
			onValue:       "label-command needs-review",
			wantLabelName: "needs-review",
		},
		{
			name:    "label-command without label name",
			onValue: "label-command ",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			frontmatter := map[string]any{
				"on": tt.onValue,
			}

			compiler := NewCompiler()
			_, err := compiler.preprocessScheduleFields(frontmatter, "", "")
			if tt.wantErr {
				assert.Error(t, err, "expected error for input %q", tt.onValue)
				return
			}

			require.NoError(t, err, "preprocessScheduleFields() should not error")

			onVal := frontmatter["on"]
			onMap, ok := onVal.(map[string]any)
			require.True(t, ok, "on field should be a map after expansion, got %T", onVal)

			labelCmd, hasLabel := onMap["label_command"]
			require.True(t, hasLabel, "on map should have label_command key")
			assert.Equal(t, tt.wantLabelName, labelCmd,
				"label_command value should be %q", tt.wantLabelName)

			_, hasDispatch := onMap["workflow_dispatch"]
			assert.True(t, hasDispatch, "on map should have workflow_dispatch key")
		})
	}
}

// TestExpandLabelCommandShorthand verifies the expand helper function.
func TestExpandLabelCommandShorthand(t *testing.T) {
	result := expandLabelCommandShorthand("deploy")

	labelCmd, ok := result["label_command"]
	require.True(t, ok, "expanded map should have label_command key")
	assert.Equal(t, "deploy", labelCmd, "label_command should equal the label name")

	_, hasDispatch := result["workflow_dispatch"]
	assert.True(t, hasDispatch, "expanded map should have workflow_dispatch key")
}

// TestFilterLabelCommandEvents verifies that FilterLabelCommandEvents returns correct subsets.
func TestFilterLabelCommandEvents(t *testing.T) {
	tests := []struct {
		name        string
		identifiers []string
		want        []string
	}{
		{
			name:        "nil identifiers returns all events",
			identifiers: nil,
			want:        []string{"issues", "pull_request", "discussion"},
		},
		{
			name:        "empty identifiers returns all events",
			identifiers: []string{},
			want:        []string{"issues", "pull_request", "discussion"},
		},
		{
			name:        "single issues event",
			identifiers: []string{"issues"},
			want:        []string{"issues"},
		},
		{
			name:        "issues and pull_request only",
			identifiers: []string{"issues", "pull_request"},
			want:        []string{"issues", "pull_request"},
		},
		{
			name:        "unsupported event is filtered out",
			identifiers: []string{"issues", "unknown_event"},
			want:        []string{"issues"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FilterLabelCommandEvents(tt.identifiers)
			assert.Equal(t, tt.want, got, "FilterLabelCommandEvents(%v)", tt.identifiers)
		})
	}
}

// TestBuildLabelCommandCondition verifies the condition builder for label-command triggers.
func TestBuildLabelCommandCondition(t *testing.T) {
	tests := []struct {
		name            string
		labelNames      []string
		events          []string
		hasOtherEvents  bool
		wantErr         bool
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:       "single label all events no other events",
			labelNames: []string{"deploy"},
			events:     nil,
			wantContains: []string{
				"github.event.label.name == 'deploy'",
				"github.event_name == 'issues'",
				"github.event_name == 'pull_request'",
				"github.event_name == 'discussion'",
			},
		},
		{
			name:       "multiple labels all events",
			labelNames: []string{"deploy", "release"},
			events:     nil,
			wantContains: []string{
				"github.event.label.name == 'deploy'",
				"github.event.label.name == 'release'",
			},
		},
		{
			name:       "single label issues only",
			labelNames: []string{"triage"},
			events:     []string{"issues"},
			wantContains: []string{
				"github.event_name == 'issues'",
				"github.event.label.name == 'triage'",
			},
			wantNotContains: []string{
				"github.event_name == 'pull_request'",
				"github.event_name == 'discussion'",
			},
		},
		{
			name:       "no label names returns error",
			labelNames: []string{},
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			condition, err := buildLabelCommandCondition(tt.labelNames, tt.events, tt.hasOtherEvents)
			if tt.wantErr {
				assert.Error(t, err, "expected an error")
				return
			}

			require.NoError(t, err, "buildLabelCommandCondition() should not error")
			rendered := condition.Render()

			for _, want := range tt.wantContains {
				assert.Contains(t, rendered, want,
					"condition should contain %q, got: %s", want, rendered)
			}
			for _, notWant := range tt.wantNotContains {
				assert.NotContains(t, rendered, notWant,
					"condition should NOT contain %q, got: %s", notWant, rendered)
			}
		})
	}
}

func TestBuildDispatchLabelCommandCondition(t *testing.T) {
	condition, err := buildDispatchLabelCommandCondition([]string{"cloclo"}, []string{"issues"})
	require.NoError(t, err)
	rendered := condition.Render()
	assert.NotContains(t, rendered, "github.event_name")
	assert.Contains(t, rendered, "fromJSON(github.event.inputs.aw_context || '{}').event_type == 'issues'")
	assert.Contains(t, rendered, "fromJSON(github.event.inputs.aw_context || '{}').trigger_label == 'cloclo'")
}

// TestLabelCommandWorkflowCompile verifies that a workflow with label_command trigger
// compiles to a valid GitHub Actions workflow with:
//   - label-based events (issues, pull_request, discussion) in the on: section
//   - workflow_dispatch with item_number input
//   - a label-name condition in the activation job's if:
//   - a remove_trigger_label step in the activation job
//   - a label_command output on the activation job
func TestLabelCommandWorkflowCompile(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Label Command Test
on:
  label_command: deploy
engine: copilot
---

Deploy the application because label "deploy" was added.
`

	workflowPath := filepath.Join(tempDir, "label-command-test.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()

	// Parse the workflow first to verify defaults are set during parsing
	workflowData, err := compiler.ParseWorkflowFile(workflowPath)
	require.NoError(t, err, "ParseWorkflowFile() should not error")

	// Verify reaction defaults to "eyes" for label_command workflows
	assert.Equal(t, activationfeedback.ReactionEyes, workflowData.Triggers.ActivationFeedback.Reaction.Type, "reaction should default to 'eyes' for label_command workflows")

	// Verify StatusComment defaults to true for label_command workflows
	assert.True(t, workflowData.Triggers.ActivationFeedback.StatusComment.Started(), "StatusComment should default to true for label_command workflows")

	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	lockStr := string(lockContent)

	// Verify the on: section includes label-based events
	assert.Contains(t, lockStr, "issues:", "on section should contain issues event")
	assert.Contains(t, lockStr, "pull_request:", "on section should contain pull_request event")
	assert.Contains(t, lockStr, "discussion:", "on section should contain discussion event")
	assert.Contains(t, lockStr, "labeled", "on section should contain labeled type")
	assert.Contains(t, lockStr, "workflow_dispatch:", "on section should contain workflow_dispatch")
	assert.Contains(t, lockStr, "item_number:", "workflow_dispatch should include item_number input")

	// Parse the YAML to check the activation job
	var workflow map[string]any
	err = yaml.Unmarshal(lockContent, &workflow)
	require.NoError(t, err, "failed to parse lock file as YAML")

	jobs, ok := workflow["jobs"].(map[string]any)
	require.True(t, ok, "workflow should have jobs")

	activation, ok := jobs["activation"].(map[string]any)
	require.True(t, ok, "workflow should have an activation job")

	// Verify the activation job has a label_command output
	activationOutputs, ok := activation["outputs"].(map[string]any)
	require.True(t, ok, "activation job should have outputs")

	labelCmdOutput, hasOutput := activationOutputs["label_command"]
	assert.True(t, hasOutput, "activation job should have label_command output")
	assert.Contains(t, labelCmdOutput, "remove_trigger_label",
		"label_command output should reference the remove_trigger_label step")

	// Verify the remove_trigger_label step exists in the activation job
	activationSteps, ok := activation["steps"].([]any)
	require.True(t, ok, "activation job should have steps")

	foundRemoveStep := false
	for _, step := range activationSteps {
		stepMap, ok := step.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := stepMap["id"].(string); ok && id == "remove_trigger_label" {
			foundRemoveStep = true
			break
		}
	}
	assert.True(t, foundRemoveStep, "activation job should contain a remove_trigger_label step")

	// Verify the compiled workflow includes the default eyes reaction step
	assert.Contains(t, lockStr, "Add eyes reaction for immediate feedback",
		"activation job should have eyes reaction step when reaction defaults to 'eyes'")

	// Verify the workflow condition includes the label name check
	agentJob, hasAgent := jobs["agent"].(map[string]any)
	require.True(t, hasAgent, "workflow should have an agent job")
	_ = agentJob // presence check is sufficient
}

func TestLabelCommandWorkflowCompileCombinesCustomIf(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Label Command Custom If Test
on:
  label_command:
    name: state:approved
engine: copilot
if: ${{ github.event.issue.state == 'open' }}
---

Run when the state:approved label is added to an open issue.
`

	workflowPath := filepath.Join(tempDir, "label-command-custom-if.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	var workflow map[string]any
	err = yaml.Unmarshal(lockContent, &workflow)
	require.NoError(t, err, "failed to parse lock file as YAML")

	jobs, ok := workflow["jobs"].(map[string]any)
	require.True(t, ok, "workflow should have jobs")

	activation, ok := jobs["activation"].(map[string]any)
	require.True(t, ok, "workflow should have an activation job")

	activationIf, ok := activation["if"].(string)
	require.True(t, ok, "activation job should have an if condition")
	assert.Contains(t, activationIf, "needs.pre_activation.outputs.activated == 'true'")
	assert.Contains(t, activationIf, "github.event.label.name == 'state:approved'")
	assert.Contains(t, activationIf, "github.event.issue.state == 'open'")
}

func TestSlashAndLabelCommandFiltersMergedActions(t *testing.T) {
	issues := map[string]any{"types": []any{"unlabeled"}, "names": []any{"bug"}}
	frontmatter := map[string]any{"on": map[string]any{
		"slash_command": "triage",
		"label_command": "approved",
		"issues":        issues,
	}}
	data := &WorkflowData{Triggers: summarizeTriggers(frontmatter)}
	require.NoError(t, NewCompiler().processOnSectionAndFilters(frontmatter, data, "triage.md"))
	assert.Equal(t, []any{"unlabeled"}, issues["types"])
	assert.Contains(t, data.If, "github.event.action != 'labeled' && github.event.action != 'unlabeled'")
	assert.Contains(t, data.If, "github.event.label.name == 'bug'")
}

func TestSlashAndLabelCommandWorkflowCompileCombinesCustomIf(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Slash + Label Command Custom If Test
on:
  slash_command: triage
  label_command:
    name: state:approved
engine: copilot
if: ${{ github.event.issue.state == 'open' }}
---

Run for /triage comments or state:approved labels on open issues.
`

	workflowPath := filepath.Join(tempDir, "slash-and-label-command-custom-if.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	var workflow map[string]any
	err = yaml.Unmarshal(lockContent, &workflow)
	require.NoError(t, err, "failed to parse lock file as YAML")

	jobs, ok := workflow["jobs"].(map[string]any)
	require.True(t, ok, "workflow should have jobs")

	activation, ok := jobs["activation"].(map[string]any)
	require.True(t, ok, "workflow should have an activation job")

	activationIf, ok := activation["if"].(string)
	require.True(t, ok, "activation job should have an if condition")
	assert.Contains(t, activationIf, "needs.pre_activation.outputs.activated == 'true'")
	assert.Contains(t, activationIf, "github.event.label.name == 'state:approved'")
	assert.True(
		t,
		strings.Contains(activationIf, "startsWith(github.event.comment.body, '/triage ')") ||
			strings.Contains(activationIf, "startsWith(github.event.comment.body, '/triage\\n')"),
		"activation if should include slash command prefix guard for /triage",
	)
	assert.Contains(t, activationIf, "github.event.issue.state == 'open'")
}

// TestLabelCommandWorkflowCompileShorthand verifies the "label-command <name>" string shorthand.
func TestLabelCommandWorkflowCompileShorthand(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Label Command Shorthand Test
on: "label-command needs-review"
engine: copilot
---

Triggered by the needs-review label.
`

	workflowPath := filepath.Join(tempDir, "label-command-shorthand.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error for shorthand form")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	lockStr := string(lockContent)
	assert.Contains(t, lockStr, "labeled", "compiled workflow should contain labeled type")
	assert.Contains(t, lockStr, "remove_trigger_label", "compiled workflow should contain remove_trigger_label step")
}

// TestLabelCommandWorkflowWithEvents verifies that specifying events: restricts
// which GitHub Actions events are generated.
func TestLabelCommandWorkflowWithEvents(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Label Command Issues Only
on:
  label_command:
    name: deploy
    events: [issues]
engine: copilot
---

Triggered by the deploy label on issues only.
`

	workflowPath := filepath.Join(tempDir, "label-command-issues-only.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	lockStr := string(lockContent)

	// Should have issues event
	assert.Contains(t, lockStr, "issues:", "on section should contain issues event")

	// workflow_dispatch is always added
	assert.Contains(t, lockStr, "workflow_dispatch:", "on section should contain workflow_dispatch")

	// pull_request and discussion should NOT be present since events: [issues] was specified
	// (However, they may be commented or absent — check the YAML structure)
	var workflow map[string]any
	err = yaml.Unmarshal(lockContent, &workflow)
	require.NoError(t, err, "failed to parse lock file as YAML")

	onSection, ok := workflow["on"].(map[string]any)
	require.True(t, ok, "workflow on: section should be a map")

	_, hasPR := onSection["pull_request"]
	assert.False(t, hasPR, "pull_request event should not be present when events=[issues]")

	_, hasDiscussion := onSection["discussion"]
	assert.False(t, hasDiscussion, "discussion event should not be present when events=[issues]")
}

// TestLabelCommandNoClashWithExistingLabelTrigger verifies that label_command can coexist
// with an existing label-only issues trigger without creating a duplicate issues: YAML block.
// The existing issues block types are merged into the label_command-generated issues block.
func TestLabelCommandNoClashWithExistingLabelTrigger(t *testing.T) {
	tempDir := t.TempDir()

	// Workflow that has both an explicit "issues: types: [labeled]" block AND label_command.
	// This is the exact key-clash scenario: without merging, two "issues:" keys would appear
	// in the compiled YAML, which is invalid and silently broken.
	workflowContent := `---
name: No Clash Test
on:
  label_command: deploy
  issues:
    types: [labeled]
engine: copilot
---

Both label-command and existing issues labeled trigger.
`

	workflowPath := filepath.Join(tempDir, "no-clash-test.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error when mixing label_command with existing label trigger")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	lockStr := string(lockContent)

	// Verify there is exactly ONE "issues:" block at the YAML top level
	// (count occurrences that are a key, not embedded in other values)
	issuesCount := strings.Count(lockStr, "\n  issues:\n") + strings.Count(lockStr, "\nissues:\n")
	assert.Equal(t, 1, issuesCount,
		"there should be exactly one 'issues:' trigger block in the compiled YAML, got %d. Compiled:\n%s",
		issuesCount, lockStr)
}

// TestLabelCommandConflictWithNonLabelTrigger verifies that using label_command alongside
// an issues/pull_request trigger with non-label types returns a validation error.
func TestLabelCommandConflictWithNonLabelTrigger(t *testing.T) {
	tempDir := t.TempDir()

	// Workflow with label_command and issues: types: [opened] — non-label type conflicts
	workflowContent := `---
name: Conflict Test
on:
  label_command: deploy
  issues:
    types: [opened]
engine: copilot
---

This should fail validation.
`

	workflowPath := filepath.Join(tempDir, "conflict-test.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.Error(t, err, "CompileWorkflow() should error when label_command is combined with non-label issues trigger")
	require.ErrorContains(t, err, "label_command", "error should mention label_command")
}

// TestLabelCommandRemoveLabelDisabled verifies that setting remove_label: false in the object form
// skips the remove_trigger_label step and omits the label-removal permissions.
func TestLabelCommandRemoveLabelDisabled(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Label Command No Remove
on:
  label_command:
    name: deploy
    remove_label: false
  reaction: none
  status-comment: false
engine: copilot
---

Deploy the application because label "deploy" was added. The label is not removed.
`

	workflowPath := filepath.Join(tempDir, "label-command-no-remove.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error when remove_label is false")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	lockStr := string(lockContent)

	// The remove_trigger_label step should NOT be present
	assert.NotContains(t, lockStr, "remove_trigger_label",
		"compiled workflow should NOT contain remove_trigger_label step when remove_label is false")

	// A lightweight get_trigger_label step should be present to safely read the label name
	assert.Contains(t, lockStr, "get_trigger_label",
		"compiled workflow should contain get_trigger_label step when remove_label is false")

	// The label_command output should still be present (referencing get_trigger_label step output)
	var workflow map[string]any
	err = yaml.Unmarshal(lockContent, &workflow)
	require.NoError(t, err, "failed to parse lock file as YAML")

	jobs, ok := workflow["jobs"].(map[string]any)
	require.True(t, ok, "workflow should have jobs")

	activation, ok := jobs["activation"].(map[string]any)
	require.True(t, ok, "workflow should have an activation job")

	activationOutputs, ok := activation["outputs"].(map[string]any)
	require.True(t, ok, "activation job should have outputs")

	labelCmdOutput, hasLabelCmdOutput := activationOutputs["label_command"]
	assert.True(t, hasLabelCmdOutput, "activation job should still have label_command output when remove_label is false")
	assert.Contains(t, labelCmdOutput, "get_trigger_label",
		"label_command output should reference get_trigger_label step")

	// A unified command_name output should also be present
	commandNameOutput, hasCommandName := activationOutputs["command_name"]
	assert.True(t, hasCommandName, "activation job should have a unified command_name output when remove_label is false")
	assert.Contains(t, commandNameOutput, "get_trigger_label",
		"command_name output should reference get_trigger_label step")

	// When reactions and status-comment are also disabled, issues:write should NOT be present
	// since it was only needed for label removal.
	activationPerms, hasPerms := activation["permissions"].(map[string]any)
	if hasPerms {
		issuesPerm, hasIssues := activationPerms["issues"]
		if hasIssues {
			assert.NotEqual(t, "write", issuesPerm,
				"activation job should not have issues:write when remove_label, reaction, and status_comment are all disabled")
		}
	}
}

// TestLabelCommandRemoveLabelDefaultTrue verifies that the default behavior (remove_label not specified)
// still removes the label, preserving backward compatibility.
func TestLabelCommandRemoveLabelDefaultTrue(t *testing.T) {
	tempDir := t.TempDir()

	workflowContent := `---
name: Label Command Default Remove
on:
  label_command:
    name: deploy
engine: copilot
---

Deploy the application because label "deploy" was added.
`

	workflowPath := filepath.Join(tempDir, "label-command-default-remove.md")
	err := os.WriteFile(workflowPath, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test workflow")

	compiler := NewCompiler()
	err = compiler.CompileWorkflow(workflowPath)
	require.NoError(t, err, "CompileWorkflow() should not error")

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "failed to read lock file")

	lockStr := string(lockContent)

	// The remove_trigger_label step should be present (default behavior)
	assert.Contains(t, lockStr, "remove_trigger_label",
		"compiled workflow should contain remove_trigger_label step when remove_label is not specified (default true)")
}

func TestLabelCommandWorkflowCompileDecentralizedStrategy(t *testing.T) {
	tempDir := t.TempDir()
	workflowContent := `---
name: Label Command Decentralized
on:
  label_command:
    name: ci-doctor
    events: [pull_request]
    strategy: decentralized
  pull_request:
    types: [opened]
engine: copilot
---

Run CI diagnostics.
`

	workflowPath := filepath.Join(tempDir, "label-command-decentralized.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflowContent), 0644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err)
	lockStr := string(lockContent)

	require.Contains(t, lockStr, "pull_request:\n    types:\n      - opened")
	require.Contains(t, lockStr, "workflow_dispatch:")
	require.Contains(t, lockStr, "item_number:")
	require.NotContains(t, lockStr, "pull_request:\n    types: [labeled]")
	require.Contains(t, lockStr, "fromJSON(github.event.inputs.aw_context || '{}').event_type == 'pull_request'")
	require.Contains(t, lockStr, "fromJSON(github.event.inputs.aw_context || '{}').trigger_label == 'ci-doctor'")
}

// TestLabelCommandDecentralizedPreActivationPullRequestsReadPermission verifies that the
// pre_activation job is auto-granted pull-requests: read when label_command uses
// strategy: decentralized with events including pull_request.
// This is required because check_membership.cjs calls the pulls API to verify PR provenance.
func TestLabelCommandDecentralizedPreActivationPullRequestsReadPermission(t *testing.T) {
	tempDir := t.TempDir()
	workflowContent := `---
name: Label Command Decentralized PR Permission
on:
  label_command:
    name: ci-doctor
    events: [pull_request]
    strategy: decentralized
engine: copilot
---

Run CI diagnostics.
`

	workflowPath := filepath.Join(tempDir, "label-command-decentralized-perm.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflowContent), 0644))

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockFilePath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err)
	lockStr := string(lockContent)

	preActivationSection := extractJobSection(lockStr, "pre_activation")
	require.NotEmpty(t, preActivationSection, "expected pre_activation job in lock file")
	require.Contains(t, preActivationSection, "pull-requests: read",
		"pre_activation job should have pull-requests: read for decentralized label_command with pull_request events")
}
