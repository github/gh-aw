//go:build !integration

package cli

import (
	"context"
	"encoding/base64"
	"runtime"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFakeGHWithStderrWarning(t *testing.T, payload string) {
	t.Helper()
	t.Setenv("GH_HOST", "github.com")
	t.Setenv("GH_TEST_PAYLOAD", payload)
	prependFakeGH(t, `echo 'warning: this flag is deprecated' >&2
printf '%s' "$GH_TEST_PAYLOAD"`)
}

func TestFetchRunEvidenceIgnoresGHStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	const payload = `[[{"number":7,"state":"closed"}],[{"number":3,"state":"open"}]]`
	writeFakeGHWithStderrWarning(t, payload)

	for _, repo := range []string{"", "owner/repo"} {
		t.Run(repo, func(t *testing.T) {
			output, err := fetchRunEvidence(t.Context(), repo, "Checking PR lifecycle...", "commits/abc/pulls?per_page=100")
			require.NoError(t, err)
			assert.Equal(t, payload, string(output), "stderr warnings must not be spliced into the JSON evidence payload")
		})
	}
}

func TestFetchRunEvidenceRequestHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	defer ghcli.SetDefaultGHHost(ghcli.DefaultHost())
	ghcli.SetDefaultGHHost("default.example.com")
	prependFakeGH(t, `printf '%s' "$GH_HOST"`)

	for _, tc := range []struct{ env, bound, want string }{
		{"explicit.example.com", "request.example.com", "explicit.example.com"},
		{"", "request.example.com", "request.example.com"},
		{"", "", ""},
	} {
		t.Setenv("GH_HOST", tc.env)
		ctx := ghcli.WithHost(t.Context(), tc.bound)
		output, err := fetchRunEvidence(ctx, "", "Fetching job details...", "actions/runs/42/jobs?per_page=100")
		require.NoError(t, err)
		assert.Equal(t, tc.want, string(output))
	}
}

func TestGHAPIReadersRespectCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	prependFakeGH(t, "echo '[]'")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := downloadWorkflowContent(ctx, "owner/repo", "workflow.md", "main", false)
	require.ErrorIs(t, err, context.Canceled)
	_, err = fetchRunEvidence(ctx, "owner/repo", "Checking PR lifecycle...", "commits/abc/pulls?per_page=100")
	require.ErrorIs(t, err, context.Canceled)
	_, _, err = listWorkflowRunsWithPagination(ListWorkflowRunsOptions{Context: ctx, RepoOverride: "owner/repo"})
	require.ErrorIs(t, err, context.Canceled)
}

func TestDownloadWorkflowContentIgnoresGHStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	const content = "---\non: push\n---\n# Workflow\n"
	writeFakeGHWithStderrWarning(t, base64.StdEncoding.EncodeToString([]byte(content)))

	got, err := downloadWorkflowContent(t.Context(), "owner/repo", ".github/workflows/example.md", "main", false)
	require.NoError(t, err)
	assert.Equal(t, content, string(got), "stderr warnings must not corrupt the base64 workflow payload")
}

func TestFetchWorkflowRunMetadataIgnoresGHStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	writeFakeGHWithStderrWarning(t, `{"databaseId":42,"workflowName":"Daily report"}`)
	run, err := fetchWorkflowRunMetadata(t.Context(), 42, "owner", "repo", "", false)
	require.NoError(t, err)
	assert.Equal(t, int64(42), run.DatabaseID)
	assert.Equal(t, "Daily report", run.WorkflowName)
}

func TestGHAPIStderrFailures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	t.Setenv("GH_HOST", "github.com")

	t.Run("run metadata not found", func(t *testing.T) {
		prependFakeGH(t, "echo 'gh: Could not resolve to a Repository' >&2\nexit 1")
		_, err := fetchAndCacheWorkflowRunMetadata(t.Context(), WorkflowRun{DatabaseID: 42}, t.TempDir(), "owner", "repo", "", false)
		require.ErrorContains(t, err, "workflow run 42 not found")
		_, err = fetchWorkflowRunMetadata(t.Context(), 42, "owner", "repo", "", false)
		require.ErrorContains(t, err, "workflow run 42 not found")
	})

	t.Run("download authentication fallback", func(t *testing.T) {
		prependFakeGH(t, "echo 'gh: authentication required' >&2\nexit 1")
		// An invalid git ref stops the fallback before it can contact a remote.
		_, err := downloadWorkflowContent(t.Context(), "owner/repo", "workflow.md", "-invalid", false)
		require.ErrorContains(t, err, "authentication required")
		require.ErrorContains(t, err, "refusing git fallback")
	})
}
