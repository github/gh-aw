//go:build !integration

package cli

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestCrossRepositoryDispatchCaptureToGoEvaluation(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required for the dispatch capture regression")
	}
	scripts, err := filepath.Abs(filepath.Join("..", "..", "actions", "setup", "js"))
	require.NoError(t, err)
	root := t.TempDir()
	command := nodejstest.Command(t, nodejstest.Fixture(t, "outcome_dispatch_capture_cross_repository_dispatch_capture_to_go_evaluation.cjs"), scripts, root)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)

	items := extractCreatedItemsFromManifest(root)
	require.Len(t, items, 1)
	require.Equal(t, "remote-org/remote-repo", items[0].Repo)
	require.Equal(t, int64(987654), dispatchOutcomeRunID(items[0].Metadata))

	old := workflowOutcomeGHAPIGet
	t.Cleanup(func() { workflowOutcomeGHAPIGet = old })
	calls := 0
	workflowOutcomeGHAPIGet = func(_ context.Context, endpoint, repo string) (map[string]any, error) {
		calls++
		require.Equal(t, "actions/runs/987654", endpoint)
		require.Equal(t, "remote-org/remote-repo", repo)
		return map[string]any{"status": "completed", "conclusion": "success"}, nil
	}
	reports := EvaluateOutcomes(context.Background(), items, "caller-org/caller-repo", nil)
	require.Equal(t, 1, calls)
	require.Len(t, reports, 1)
	require.Equal(t, "remote-org/remote-repo", reports[0].Repo)
	require.Equal(t, OutcomeStatusAccepted, reports[0].OutcomeStatus)
	require.Equal(t, "workflow_success", reports[0].Signal)
	require.Empty(t, reports[0].EvalError)
}
