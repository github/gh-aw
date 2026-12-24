//go:build !integration

package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installFakeGH puts a fake gh executable first on PATH that prints stdout on
// stdout and a warning on stderr, then exits with the given code.
func installFakeGH(t *testing.T, stdout string, exitCode string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	binDir := t.TempDir()
	t.Setenv("GH_FAKE_STDOUT", stdout)
	script := "#!/bin/sh\necho 'warning: a new release of gh is available' >&2\nprintf '%s' \"$GH_FAKE_STDOUT\"\nexit " + exitCode + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestFetchRateLimitForHostIgnoresStderrNoiseOnSuccess(t *testing.T) {
	installFakeGH(t, `{"resources":{"core":{"limit":5000,"remaining":4321,"used":679,"reset":1700000000}}}`, "0")

	core, err := fetchRateLimitForHost(context.Background(), "")

	require.NoError(t, err, "gh stderr warnings must not corrupt the rate limit JSON")
	assert.Equal(t, 5000, core.Limit)
	assert.Equal(t, 4321, core.Remaining)
}

func TestFindPreviousSuccessfulWorkflowRunsIgnoresStderrNoiseOnSuccess(t *testing.T) {
	installFakeGH(t, `[{"databaseId":41,"number":7,"workflowName":"Daily","workflowPath":".github/workflows/daily.lock.yml"}]`, "0")

	current := WorkflowRun{
		DatabaseID:   42,
		WorkflowPath: ".github/workflows/daily.lock.yml",
		CreatedAt:    time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}

	runs, err := findPreviousSuccessfulWorkflowRuns(context.Background(), current, "octo", "repo", "")

	require.NoError(t, err, "gh stderr warnings must not corrupt the workflow runs JSON")
	require.Len(t, runs, 1)
	assert.Equal(t, int64(41), runs[0].DatabaseID)
	assert.Equal(t, "Daily", runs[0].WorkflowName)
}

func TestFetchRateLimitForHostErrorIncludesStderr(t *testing.T) {
	installFakeGH(t, "", "1")

	_, err := fetchRateLimitForHost(context.Background(), "")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "a new release of gh is available", "stderr should be attached to the error")
}

func TestResolveDefaultBranchIgnoresStderrNoiseOnSuccess(t *testing.T) {
	installFakeGH(t, "trunk\n", "0")

	c := &AddInteractiveConfig{RepoOverride: "octo/repo"}

	assert.Equal(t, "trunk", c.resolveDefaultBranch(), "gh stderr warnings must not be spliced into the branch name")
}

func TestResolveRunStateBranchRefIgnoresStderrNoiseOnSuccess(t *testing.T) {
	installFakeGH(t, `[{"sha":"abc123","commit":{"message":"Update evals results from workflow run 123"}}]`, "0")

	ref, err := resolveRunStateBranchRef(context.Background(), "github/gh-aw", "evals/workflow", 123, "", "evals results")

	require.NoError(t, err, "gh stderr warnings must not corrupt the commits JSON")
	assert.Equal(t, "abc123", ref)
}
