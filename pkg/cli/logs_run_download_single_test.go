//go:build !integration

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsAgenticWorkflowPath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{
			name: "agentic workflow",
			path: ".github/workflows/research.lock.yml",
			want: true,
		},
		{
			name: "regular yml workflow",
			path: ".github/workflows/ci.yml",
			want: false,
		},
		{
			name: "regular yaml workflow",
			path: ".github/workflows/ci.yaml",
			want: false,
		},
		{
			name: "missing workflow path",
			path: "",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isAgenticWorkflowPath(tt.path))
		})
	}
}

func TestInferMissingWorkflowPathFromAwInfo(t *testing.T) {
	runDir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(runDir, "aw_info.json"),
		[]byte(`{"workflow_name":"Weekly Research"}`),
		0o600,
	))
	result := &DownloadResult{}

	inferMissingWorkflowPath(result, runDir)

	assert.Equal(t, ".github/workflows/weekly-research.lock.yml", result.Run.WorkflowPath)
	assert.True(t, isAgenticWorkflowPath(result.Run.WorkflowPath))
}

func TestSkipUnverifiedWorkflowRun(t *testing.T) {
	t.Run("pathless failure is skipped", func(t *testing.T) {
		result := &DownloadResult{RunAnalysis: RunAnalysis{Run: WorkflowRun{DatabaseID: 1}}}

		skipUnverifiedWorkflowRun(result, false)

		assert.True(t, result.Skipped)
	})

	t.Run("agentic failure is retained", func(t *testing.T) {
		result := &DownloadResult{RunAnalysis: RunAnalysis{Run: WorkflowRun{
			DatabaseID:   2,
			WorkflowPath: ".github/workflows/research.lock.yml",
		}}}

		skipUnverifiedWorkflowRun(result, false)

		assert.False(t, result.Skipped)
	})
}

func TestIsFailureWithoutArtifacts(t *testing.T) {
	assert.True(t, isFailureWithoutArtifacts(ErrNoArtifacts, "failure"))
	assert.False(t, isFailureWithoutArtifacts(ErrNoArtifacts, "success"))
	assert.False(t, isFailureWithoutArtifacts(errors.New("download failed"), "failure"))
}

func TestHandleArtifactDownloadErrorRetainsFailureWithoutArtifacts(t *testing.T) {
	result := &DownloadResult{RunAnalysis: RunAnalysis{Run: WorkflowRun{Conclusion: "failure"}}}

	handleArtifactDownloadError(t.Context(), result, ErrNoArtifacts)

	assert.False(t, result.Skipped)
	assert.Empty(t, result.Metrics)
}

func TestLifecycleArtifactFreeRunFromCleanCache(t *testing.T) {
	installOutcomeAPIFixture(t, `if [ "$2" = "--hostname" ]; then shift 2; fi
case "$2" in
repos/acme/repo/actions/runs/42) printf '%s' '{"id":42,"run_attempt":1,"status":"completed","conclusion":"success","repository":{"full_name":"acme/repo"}}' ;;
repos/acme/repo/actions/runs/42/artifacts*) printf '%s' '{"total_count":0,"artifacts":[]}' ;;
download) printf '%s\n' 'no valid artifacts found' >&2; exit 1 ;;
*) exit 1 ;;
esac
`)
	for _, tc := range []struct {
		name      string
		path      string
		lifecycle bool
		retained  bool
	}{
		{name: "lifecycle retains agentic run", path: ".github/workflows/test.lock.yml", lifecycle: true, retained: true},
		{name: "ordinary logs skip artifact-free success", path: ".github/workflows/test.lock.yml"},
		{name: "lifecycle still skips regular workflow", path: ".github/workflows/ci.yml", lifecycle: true},
		{name: "lifecycle does not retain unverified workflow", lifecycle: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.lifecycle {
				ctx, _ = lifecycleLogsContext(ctx, 0, 0, 0)
			}
			run := WorkflowRun{DatabaseID: 42, Attempt: 1, Status: "completed", Conclusion: "success", Repository: "acme/repo", WorkflowPath: tc.path}
			params := concurrentRunDownloadParams{outputDir: t.TempDir(), dlOwner: "acme", dlRepo: "repo", dlHost: "github.com"}
			result, err := processSingleRunDownload(ctx, run, params, new(atomic.Int64), nil)
			require.NoError(t, err)
			assert.Equal(t, !tc.retained, result.Skipped)
			if tc.retained {
				require.NoError(t, result.Error)
				assert.FileExists(t, filepath.Join(result.LogsPath, runAPIResponseFileName))
			} else if tc.path != ".github/workflows/ci.yml" {
				assert.ErrorIs(t, result.Error, ErrNoArtifacts)
			}
		})
	}
}

func TestApplyKnownWorkflowPathOverridesCachedPath(t *testing.T) {
	result := &DownloadResult{RunAnalysis: RunAnalysis{Run: WorkflowRun{
		WorkflowPath: ".github/workflows/stale.lock.yml",
	}}}

	applyKnownWorkflowPath(result, WorkflowRun{WorkflowPath: ".github/workflows/ci.yml"})

	assert.Equal(t, ".github/workflows/ci.yml", result.Run.WorkflowPath)
}
