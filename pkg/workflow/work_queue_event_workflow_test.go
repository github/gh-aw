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
	data := []*WorkflowData{{
		Slices: FeatureSlices{
			WorkQueue: workqueueslice.Resolved{
				Config: workqueueslice.Config{
					Enabled: true,
					Issues:  &workqueueslice.IssuesConfig{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30},
				},
				PolicyResolved: true,
				PolicyJSON:     `{"version":5}`,
			},
		},
	}}

	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkflowDataList: data,
		WorkflowDir:      dir,
	}))
	content, err := os.ReadFile(filepath.Join(dir, workQueueEventWorkflowFilename))
	require.NoError(t, err)
	require.Contains(t, string(content), "name: Agentic Workqueue")
	require.Contains(t, string(content), "  issues:\n    types: [closed]")
	require.Contains(t, string(content), "  issue_comment:\n    types: [created]")
	require.Contains(t, string(content), "work_queue_issue_events.cjs")
	require.Contains(t, string(content), "github.event.comment.user.type != 'Bot'")
	require.Contains(t, string(content), `GH_AW_WORKFLOW_ID: "agentic-workqueue"`)
	require.Contains(t, string(content), `GH_AW_WORK_QUEUE_POLICY: "{\"version\":5}"`)
}

func TestGenerateWorkQueueEventWorkflowRemovesWhenIssueMirroringIsUnused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, workQueueEventWorkflowFilename)
	require.NoError(t, os.WriteFile(path, []byte("stale"), 0o600))

	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkflowDataList: []*WorkflowData{{
			Slices: FeatureSlices{WorkQueue: workQueueObserverSlice()},
		}},
		WorkflowDir: dir,
	}))
	_, err := os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestGenerateWorkQueueEventWorkflowDoesNotSubscribeToWorkerCompletions(t *testing.T) {
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	dir := t.TempDir()
	worker := func(name string) *WorkflowData {
		return &WorkflowData{Name: name, Slices: FeatureSlices{WorkQueue: workQueueWorkerSlice()}}
	}
	data := []*WorkflowData{worker("Zulu worker"), worker("Alpha worker"), worker("Alpha worker"), worker(workQueueEventWorkflowName),
		worker("Daily AIC Consumption Report (Sentry + Grafana OTel)"), worker("Worker * + [special]"), nil,
		{Name: "Observer", Slices: FeatureSlices{WorkQueue: workQueueObserverSlice()}},
	}
	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkflowDataList: data,
		WorkflowDir:      dir,
	}))
	_, err := os.Stat(filepath.Join(dir, workQueueEventWorkflowFilename))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestGenerateWorkQueueEventWorkflowSeparatesIssueAndRunEvents(t *testing.T) {
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	dir := t.TempDir()
	data := []*WorkflowData{{
		Name: "Queue worker",
		Slices: FeatureSlices{
			WorkQueue: workqueueslice.FromConfig(workqueueslice.Config{
				Enabled:           true,
				RequireAssignment: true,
				Issues:            &workqueueslice.IssuesConfig{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30},
			}, workqueueslice.ParseFacts{}),
		},
	}}
	require.NoError(t, GenerateWorkQueueEventWorkflow(context.Background(), GenerateWorkQueueEventWorkflowOptions{
		WorkflowDataList: data,
		WorkflowDir:      dir,
	}))
	content, err := os.ReadFile(filepath.Join(dir, workQueueEventWorkflowFilename))
	require.NoError(t, err)
	require.NotContains(t, string(content), "workflow_run")
	require.NotContains(t, string(content), "worker_termination")
	require.Contains(t, string(content), "work_queue_issue_events.cjs")
}
