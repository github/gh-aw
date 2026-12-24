//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type compiledStatusCommentJob struct {
	Needs       yaml.RawMessage
	If          string
	Permissions map[string]string
	Environment any
	Steps       []struct {
		ID   string
		With struct {
			Script     string
			Token      string `yaml:"github-token"`
			PrivateKey string `yaml:"private-key"`
		}
	}
}

func compileStatusCommentJobs(t *testing.T, source string) map[string]compiledStatusCommentJob {
	t.Helper()
	path := filepath.Join(t.TempDir(), "check.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0644), "write workflow source")
	require.NoError(t, NewCompiler().CompileWorkflow(path), "compile workflow")
	lock, err := os.ReadFile(filepath.Join(filepath.Dir(path), "check.lock.yml"))
	require.NoError(t, err, "read compiled workflow")
	var compiled struct {
		Jobs map[string]compiledStatusCommentJob
	}
	require.NoError(t, yaml.Unmarshal(lock, &compiled), "parse compiled workflow")
	return compiled.Jobs
}

func TestCommandFailureOnlyStatusComment(t *testing.T) {
	for _, tt := range []struct {
		name    string
		trigger string
		routed  bool
		slash   bool
	}{
		{"slash", "  slash_command:\n    name: check\n    events: [issue_comment]\n", false, true},
		{"centralized-slash", "  slash_command:\n    name: check\n    events: [issue_comment]\n    strategy: centralized\n", true, true},
		{"label", "  label_command:\n    name: check\n    events: [issues]\n", false, false},
		{"routed-label", "  label_command:\n    name: check\n    events: [issues]\n    strategy: decentralized\n", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := `---
on:
` + tt.trigger + `  status-comment: failure-only
engine: copilot
safe-outputs:
  create-issue:
jobs:
  verify:
    needs: [detection]
    runs-on: ubuntu-latest
    steps:
      - run: exit 1
---
Check the triggering item.
`
			jobs := compileStatusCommentJobs(t, source)
			status, ok := jobs[commandFailureStatusJob]
			require.True(t, ok, "failure-only mode must generate a notification job")
			var needs []string
			require.NoError(t, yaml.Unmarshal(status.Needs, &needs), "parse notification dependencies")
			assert.Contains(t, needs, "pre_activation", "notification must depend on command admission")
			var reaction bool
			for jobID, job := range jobs {
				if jobID == commandFailureStatusJob {
					continue
				}
				assert.Contains(t, needs, jobID, "notification must wait for %s to settle", jobID)
				for _, step := range job.Steps {
					assert.NotContains(t, step.With.Script, "add_workflow_run_comment.cjs", "%s must not post a start comment", jobID)
					assert.NotContains(t, step.With.Script, "notify_comment_error.cjs", "%s must not update a start comment", jobID)
					reaction = reaction || (jobID == "activation" && step.ID == "react")
				}
			}
			assert.Contains(t, needs, "verify", "notification must wait for user-defined jobs")
			assert.Len(t, needs, len(jobs)-1, "notification must depend on every other job")
			assert.Regexp(t, `^\$\{\{ .+ \}\}$`, status.If, "the entire YAML scalar must be one condition expression, with no trailing text")
			assert.Contains(t, status.If, "failure() && !cancelled()", "notification must only run on failure and not on cancellation")
			assert.Contains(t, status.If, "needs.pre_activation.outputs.activated == 'true'", "notification must only run for accepted commands")
			assert.Equal(t, map[string]string{"contents": "read", "issues": "write"}, status.Permissions, "notification must have only the permissions needed for setup and posting")
			if tt.slash {
				assert.Contains(t, status.If, "needs.pre_activation.outputs.matched_command != ''", "slash commands must match before notifying")
			}

			if tt.routed {
				assert.Contains(t, status.If, "github.event_name == 'workflow_dispatch'", "notification must recognize routed dispatches")
				workflow := &WorkflowData{
					WorkflowID: "check",
					Triggers: TriggerSummary{
						ActivationFeedback: activationfeedback.Config{
							Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
							StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentFailureOnly},
						},
					},
				}
				if tt.slash {
					workflow.Triggers.Commands.Slash.Names, workflow.Triggers.Commands.Slash.Centralized = []string{"check"}, true
				} else {
					workflow.Triggers.Commands.Label.Names, workflow.Triggers.Commands.Label.Decentralized = []string{"check"}, true
				}
				slashRoutes, labelRoutes, _ := collectCentralCommandRoutes(CommandWorkflowInputs([]*WorkflowData{workflow}))
				routes := slashRoutes["check"]
				if !tt.slash {
					routes = labelRoutes["check"]
				}
				require.NotEmpty(t, routes, "the router must register the command")
				for _, route := range routes {
					assert.False(t, route.StatusComment, "router must not post a start comment")
					assert.Equal(t, "eyes", route.AIReaction, "router must still acknowledge the command")
				}
			} else {
				assert.True(t, reaction, "activation must still acknowledge direct commands")
			}
		})
	}
}

func TestCommandFailureOnlyStatusCommentActivationCredentials(t *testing.T) {
	for _, tt := range []struct {
		name        string
		trigger     string
		environment string
		wantEnv     any
		wantToken   string
		wantAppKey  string
	}{
		{
			name:        "custom token with scalar environment",
			trigger:     "  github-token: ${{ secrets.STATUS_TOKEN }}\n",
			environment: "environment: status\n",
			wantEnv:     "status",
			wantToken:   "${{ secrets.STATUS_TOKEN }}",
		},
		{
			name:        "App key with manual approval environment object",
			trigger:     "  manual-approval: status-approval\n  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.STATUS_APP_KEY }}\n",
			environment: "environment:\n  name: status\n  url: https://example.com\n",
			wantEnv:     map[string]any{"name": "status-approval", "url": "https://example.com"},
			wantToken:   "${{ steps.activation-app-token.outputs.token }}",
			wantAppKey:  "${{ secrets.STATUS_APP_KEY }}",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			jobs := compileStatusCommentJobs(t, `---
on:
  slash_command: check
  status-comment: failure-only
`+tt.trigger+tt.environment+`engine: copilot
---
Check the triggering item.
`)
			status, ok := jobs[commandFailureStatusJob]
			require.True(t, ok, "failure-only mode must generate a notification job")
			assert.Equal(t, tt.wantEnv, jobs["activation"].Environment, "activation must use the configured environment")
			assert.Equal(t, jobs["activation"].Environment, status.Environment, "notification must bind the same environment to access its secrets")

			var appKey, commentToken string
			for _, step := range status.Steps {
				if step.ID == "activation-app-token" {
					appKey = step.With.PrivateKey
				}
				if strings.Contains(step.With.Script, "await postFailureStatusComment();") {
					commentToken = step.With.Token
				}
			}
			assert.Equal(t, tt.wantToken, commentToken, "the notification script must use the activation credential")
			assert.Equal(t, tt.wantAppKey, appKey, "the notification job must mint its own token using the App key when configured")
		})
	}
}

func TestCommandFailureOnlyStatusCommentDryRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on:
  slash_command: check
  status-comment: failure-only
engine: copilot
---
Check the triggering item.
`), 0644))
	compiler := NewCompiler()
	compile := func() map[string]map[string]any {
		t.Helper()
		require.NoError(t, compiler.CompileWorkflow(path))
		lock, err := os.ReadFile(filepath.Join(filepath.Dir(path), "check.lock.yml"))
		require.NoError(t, err)
		return lockJobs(t, string(lock))
	}
	require.Contains(t, compile(), commandFailureStatusJob, "failure-only works without explicit safe outputs")
	compiler.dryRun = true
	assert.NotContains(t, compile(), commandFailureStatusJob, "dry run must not post a failure comment")
}

func TestStatusCommentDecouplingCompilation(t *testing.T) {
	// Create a temporary directory for test outputs
	tmpDir, err := os.MkdirTemp("", "status-comment-test-*")
	require.NoError(t, err, "Failed to create temp dir")
	defer os.RemoveAll(tmpDir)

	// Copy test workflow to temp dir
	testWorkflowPath := filepath.Join(tmpDir, "test-status-comment-decoupling.md")
	testWorkflowContent := `---
name: test-status-comment-decoupling
on:
  reaction: eyes
  status-comment: false
  issues:
    types: [opened]
engine: copilot
safe-outputs:
  create-issue:
    max: 1
---

# Test Status Comment Decoupling

Test workflow with ai-reaction but no status comments.
`
	err = os.WriteFile(testWorkflowPath, []byte(testWorkflowContent), 0644)
	require.NoError(t, err, "Failed to write test workflow")

	// Compile the workflow
	compiler := NewCompiler()
	err = compiler.CompileWorkflow(testWorkflowPath)
	require.NoError(t, err, "Failed to compile workflow")

	// Read the generated lock file
	lockFilePath := filepath.Join(tmpDir, "test-status-comment-decoupling.lock.yml")
	lockContent, err := os.ReadFile(lockFilePath)
	require.NoError(t, err, "Failed to read lock file")
	lockContentStr := string(lockContent)

	// Verify the workflow has reactions
	assert.Contains(t, lockContentStr, "Add eyes reaction for immediate feedback",
		"Should have reaction step in pre-activation job")
	assert.Contains(t, lockContentStr, "GH_AW_REACTION",
		"Should have reaction environment variable")

	// Verify the workflow does NOT have status comment steps
	assert.NotContains(t, lockContentStr, "Add comment with workflow run link",
		"Should NOT have activation comment step")
	assert.NotContains(t, lockContentStr, "Update reaction comment with completion status",
		"Should NOT have conclusion update step")

	// Test reaction without status-comment (breaking change - no automatic bundling)
	testWorkflowPath2 := filepath.Join(tmpDir, "test-reaction-only.md")
	testWorkflowContent2 := `---
name: test-reaction-only
on:
  reaction: eyes
  issues:
    types: [opened]
engine: copilot
safe-outputs:
  create-issue:
    max: 1
---

# Test Reaction Only

Test workflow with ai-reaction but no status-comment field (should NOT create status comments).
`
	err = os.WriteFile(testWorkflowPath2, []byte(testWorkflowContent2), 0644)
	require.NoError(t, err, "Failed to write test workflow 2")

	// Compile the workflow
	err = compiler.CompileWorkflow(testWorkflowPath2)
	require.NoError(t, err, "Failed to compile workflow 2")

	// Read the generated lock file
	lockFilePath2 := filepath.Join(tmpDir, "test-reaction-only.lock.yml")
	lockContent2, err := os.ReadFile(lockFilePath2)
	require.NoError(t, err, "Failed to read lock file 2")
	lockContentStr2 := string(lockContent2)

	// Verify the workflow has reactions but NO status comments (breaking change)
	assert.Contains(t, lockContentStr2, "Add eyes reaction for immediate feedback",
		"Should have reaction step in pre-activation job")
	assert.NotContains(t, lockContentStr2, "Add comment with workflow run link",
		"Should NOT have activation comment step (no automatic bundling)")
	assert.NotContains(t, lockContentStr2, "Update reaction comment with completion status",
		"Should NOT have conclusion update step (no automatic bundling)")

	// Test explicit status-comment: true
	testWorkflowPath3 := filepath.Join(tmpDir, "test-explicit-true.md")
	testWorkflowContent3 := `---
name: test-explicit-true
on:
  reaction: eyes
  status-comment: true
  issues:
    types: [opened]
engine: copilot
safe-outputs:
  create-issue:
    max: 1
---

# Test Explicit True

Test workflow with explicit status-comment: true.
`
	err = os.WriteFile(testWorkflowPath3, []byte(testWorkflowContent3), 0644)
	require.NoError(t, err, "Failed to write test workflow 3")

	// Compile the workflow
	err = compiler.CompileWorkflow(testWorkflowPath3)
	require.NoError(t, err, "Failed to compile workflow 3")

	// Read the generated lock file
	lockFilePath3 := filepath.Join(tmpDir, "test-explicit-true.lock.yml")
	lockContent3, err := os.ReadFile(lockFilePath3)
	require.NoError(t, err, "Failed to read lock file 3")
	lockContentStr3 := string(lockContent3)

	// Verify the workflow has reactions AND status comments
	assert.Contains(t, lockContentStr3, "Add eyes reaction for immediate feedback",
		"Should have reaction step in pre-activation job")
	assert.Contains(t, lockContentStr3, "Add comment with workflow run link",
		"Should have activation comment step when explicit true")
	assert.Contains(t, lockContentStr3, "Update reaction comment with completion status",
		"Should have conclusion update step when explicit true")
}
