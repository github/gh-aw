//go:build !integration

package workflow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/stretchr/testify/require"
)

func TestGenerateWorkQueueEventWorkflowWhenIssueMirroringIsEnabled(t *testing.T) {
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	dir := t.TempDir()
	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkQueuePolicies: WorkQueuePolicies{{Issues: &workqueueslice.IssuesConfig{Label: "work"}, PolicyJSON: `{"version":6}`}},
		WorkflowDir:       dir,
	}))
	content, err := os.ReadFile(filepath.Join(dir, workQueueEventWorkflowFilename))
	require.NoError(t, err)
	require.Contains(t, string(content), "name: Agentic Workqueue")
	require.Contains(t, string(content), "  issues:\n    types: [closed]")
	require.Contains(t, string(content), "  issue_comment:\n    types: [created]")
	require.Contains(t, string(content), `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step issue-event`)
	// Dev mode builds the binary from the checked-out sources.
	require.Contains(t, string(content), "sparse-checkout: |\n            actions\n            cmd\n            pkg\n")
	require.Contains(t, string(content), `CGO_ENABLED=0 go build -o "${RUNNER_TEMP}/gh-aw/gh-aw" ./cmd/gh-aw`)
	require.Contains(t, string(content), "GH_AW_WORK_QUEUE_TOKEN: ${{ github.token }}")
	require.Contains(t, string(content), "github.event.comment.user.type != 'Bot'")
	require.Contains(t, string(content), `GH_AW_WORKFLOW_ID: "agentic-workqueue"`)
	require.Contains(t, string(content), `GH_AW_WORK_QUEUE_POLICY: "{\"version\":6}"`)
}

func TestGenerateWorkQueueEventWorkflowRemovesWhenIssueMirroringIsUnused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, workQueueEventWorkflowFilename)
	require.NoError(t, os.WriteFile(path, []byte("stale"), 0o600))

	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkflowDir: dir,
	}))
	_, err := os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestGenerateWorkQueueEventWorkflowDoesNotSubscribeToWorkerCompletions(t *testing.T) {
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	dir := t.TempDir()
	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkQueuePolicies: WorkQueuePolicies{{PolicyJSON: `{"version":6}`}},
		WorkflowDir:       dir,
	}))
	_, err := os.Stat(filepath.Join(dir, workQueueEventWorkflowFilename))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestGenerateWorkQueueEventWorkflowSeparatesIssueAndRunEvents(t *testing.T) {
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	dir := t.TempDir()
	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkQueuePolicies: WorkQueuePolicies{{Issues: &workqueueslice.IssuesConfig{Label: "work"}}},
		WorkflowDir:       dir,
	}))
	content, err := os.ReadFile(filepath.Join(dir, workQueueEventWorkflowFilename))
	require.NoError(t, err)
	require.NotContains(t, string(content), "workflow_run")
	require.NotContains(t, string(content), "worker_termination")
	require.Contains(t, string(content), "work-queue step issue-event")
}
