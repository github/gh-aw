//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestActivationContextFrontmatterFlag verifies that on.activation-context selects
// whether the pull_request activation checkout is pinned to the base SHA.
func TestActivationContextFrontmatterFlag(t *testing.T) {
	const baseSHAPin = "github.event.pull_request.base.sha"

	tests := []struct {
		name        string
		onExtra     string
		wantBasePin bool
		wantComment bool
	}{
		{name: "default pins to base", wantBasePin: true},
		{name: "explicit base pins to base", onExtra: "  activation-context: base\n", wantBasePin: true, wantComment: true},
		{name: "current uses run commit", onExtra: "  activation-context: current\n", wantBasePin: false, wantComment: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowMD := "---\nengine: copilot\non:\n  pull_request:\n    types: [opened]\n" + tt.onExtra + "---\nReview the pull request.\n"
			tmpDir := testutil.TempDir(t, "activation-context-test")
			testFile := filepath.Join(tmpDir, "test-workflow.md")
			require.NoError(t, os.WriteFile(testFile, []byte(workflowMD), 0644), "Should write workflow file")

			require.NoError(t, NewCompiler().CompileWorkflow(testFile), "Workflow should compile without errors")

			lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
			require.NoError(t, err, "Lock file should be readable")
			lockStr := string(lockContent)

			checkoutStep := extractWorkflowStepByName(t, lockStr, "Checkout base repository snapshot")
			if tt.wantBasePin {
				assert.Contains(t, checkoutStep, baseSHAPin, "activation checkout should be pinned to the PR base SHA")
			} else {
				assert.NotContains(t, checkoutStep, baseSHAPin, "activation checkout should use the run's own commit")
				assert.NotContains(t, checkoutStep, "ref:", "activation checkout should not override the ref")
			}

			assert.NotContains(t, lockStr, "\n  activation-context:", "activation-context should not be an active on: key")
			if tt.wantComment {
				assert.Contains(t, lockStr, "# activation-context:", "activation-context should be commented out in the lock file")
			}
		})
	}
}

func TestActivationContextRejectsUnknownValue(t *testing.T) {
	workflowMD := "---\nengine: copilot\non:\n  pull_request:\n    types: [opened]\n  activation-context: head\n---\nReview the pull request.\n"
	tmpDir := testutil.TempDir(t, "activation-context-invalid-test")
	testFile := filepath.Join(tmpDir, "test-workflow.md")
	require.NoError(t, os.WriteFile(testFile, []byte(workflowMD), 0644), "Should write workflow file")

	err := NewCompiler().CompileWorkflow(testFile)
	require.Error(t, err, "unknown activation-context value should fail schema validation")
	assert.Contains(t, err.Error(), "activation-context", "error should name the invalid field")
}

func TestActivationContextCurrentPullRequestWarning(t *testing.T) {
	tests := []struct {
		name        string
		on          string
		wantWarning bool
	}{
		{name: "current with pull_request warns", on: "  pull_request:\n    types: [opened]\n  activation-context: current\n", wantWarning: true},
		{name: "current with pull_request_review warns", on: "  pull_request_review:\n    types: [submitted]\n  activation-context: current\n", wantWarning: true},
		{name: "default with pull_request does not warn", on: "  pull_request:\n    types: [opened]\n"},
		{name: "base with pull_request does not warn", on: "  pull_request:\n    types: [opened]\n  activation-context: base\n"},
		{name: "current with workflow_dispatch does not warn", on: "  workflow_dispatch:\n  activation-context: current\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowMD := "---\nengine: copilot\non:\n" + tt.on + "---\nReview the pull request.\n"
			tmpDir := testutil.TempDir(t, "activation-context-warning-test")
			testFile := filepath.Join(tmpDir, "test-workflow.md")
			require.NoError(t, os.WriteFile(testFile, []byte(workflowMD), 0644), "Should write workflow file")

			compiler := NewCompiler()
			var compileErr error
			stderr := testutil.CaptureStderr(t, func() { compileErr = compiler.CompileWorkflow(testFile) })
			require.NoError(t, compileErr, "Workflow should compile without errors")

			if tt.wantWarning {
				assert.Contains(t, stderr, "on.activation-context: current loads the activation prompt", "should warn that PR authors control activation context")
			} else {
				assert.NotContains(t, stderr, "on.activation-context: current", "should not emit the activation-context warning")
			}
		})
	}
}
