//go:build !integration

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func safeOutputsJobLog(messages []string, extra ...string) string {
	lines := []string{"\uFEFF2026-12-04T10:00:00.0000000Z Processing 1 message(s) in order of appearance..."}
	for i, m := range messages {
		lines = append(lines, "2026-12-04T10:00:00.1Z \x1b[36;1mProcessing message "+strconv.Itoa(i+1)+"/"+strconv.Itoa(len(messages))+": "+m+"\x1b[0m")
	}
	lines = append(lines, extra...)
	return strings.Join(lines, "\n")
}

func summaryLines(total, failed int) []string {
	return []string{"2026-12-04T10:00:01Z === Processing Summary ===", "2026-12-04T10:00:01Z Total messages: " + strconv.Itoa(total),
		"2026-12-04T10:00:01Z Status: success", "2026-12-04T10:00:01Z Successful: " + strconv.Itoa(total-failed), "2026-12-04T10:00:01Z Failed: " + strconv.Itoa(failed)}
}

func TestClassifySafeOutputsJobLog(t *testing.T) {
	tests := []struct {
		name string
		log  string
		zero bool
	}{
		{"only non-effect messages", safeOutputsJobLog([]string{"noop", "report_incomplete"}, summaryLines(2, 0)...), true},
		{"items upload found no manifest", "2026-12-04T10:00:02Z ##[warning]No files were found with the provided path: /tmp/gh-aw/safe-output-items.jsonl. No artifacts will be uploaded.", true},
		{"logged manifest entry", safeOutputsJobLog([]string{"noop"}, append([]string{"2026-12-04T10:00:00Z 📝 Manifest: logged add_comment #12"}, summaryLines(1, 0)...)...), false},
		{"effect message without manifest line", safeOutputsJobLog([]string{"create_discussion"}, summaryLines(1, 0)...), false},
		{"failed message", safeOutputsJobLog([]string{"noop"}, summaryLines(1, 1)...), false},
		{"missing summary", safeOutputsJobLog([]string{"noop"}), false},
		{"summary does not cover every message", safeOutputsJobLog([]string{"noop", "noop"}, summaryLines(1, 0)...), false},
		{"no messages", strings.Join(summaryLines(0, 0), "\n"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.zero, classifySafeOutputsJobLog(tt.log) != "")
		})
	}
}

func jobLogFixtureRun(t *testing.T, job JobInfo) ProcessedRun {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run-42")
	require.NoError(t, os.Mkdir(dir, 0o700))
	return ProcessedRun{
		Run:        WorkflowRun{DatabaseID: 42, Attempt: 1, WorkflowPath: ".github/workflows/test.lock.yml", Repository: "acme/repo", LogsPath: dir},
		JobDetails: []JobInfoWithDuration{{JobInfo: job}},
	}
}

func stubSafeOutputsJobLog(t *testing.T, log string, err error) *[]int64 {
	t.Helper()
	original := fetchSafeOutputsJobLog
	t.Cleanup(func() { fetchSafeOutputsJobLog = original })
	var calls []int64
	fetchSafeOutputsJobLog = func(_ context.Context, repo string, jobID int64) ([]byte, error) {
		assert.Equal(t, "acme/repo", repo)
		calls = append(calls, jobID)
		return []byte(log), err
	}
	return &calls
}

func TestLifecycleDeliveryFromSafeOutputsJobLog(t *testing.T) {
	safeOutputs := JobInfo{ID: 7, RunID: 42, RunAttempt: 1, Name: "safe_outputs", Status: "completed", Conclusion: "success"}

	t.Run("complete zero from a non-effect handler log", func(t *testing.T) {
		calls := stubSafeOutputsJobLog(t, safeOutputsJobLog([]string{"noop"}, summaryLines(1, 0)...), nil)
		report, err := collectRunLifecycle(t.Context(), jobLogFixtureRun(t, safeOutputs), nil, false, true)
		require.NoError(t, err)
		assert.Equal(t, []int64{7}, *calls)
		assert.Equal(t, "complete", report.Coverage)
		assert.Equal(t, "complete", report.Delivery.Coverage)
		assert.Equal(t, deliverySourceJobLog, report.Delivery.Source)
		assert.Zero(t, report.Delivery.Delivered)
		assert.Empty(t, report.Delivery.Error)
	})

	t.Run("complete zero when safe_outputs was skipped without reading its log", func(t *testing.T) {
		skipped := safeOutputs
		skipped.Conclusion = "skipped"
		calls := stubSafeOutputsJobLog(t, "", errors.New("must not be read"))
		report, err := collectRunLifecycle(t.Context(), jobLogFixtureRun(t, skipped), nil, false, false)
		require.NoError(t, err)
		assert.Empty(t, *calls)
		assert.Equal(t, "complete", report.Delivery.Coverage)
		assert.Equal(t, deliverySourceJobLog, report.Delivery.Source)
	})

	for name, tc := range map[string]struct {
		job JobInfo
		log string
		err error
	}{
		"applied effects stay unknown":    {safeOutputs, safeOutputsJobLog([]string{"create_issue"}, summaryLines(1, 0)...), nil},
		"unreadable log stays unknown":    {safeOutputs, "", errors.New("HTTP 410: log expired")},
		"another attempt's job is unused": {JobInfo{ID: 7, RunID: 42, RunAttempt: 2, Name: "safe_outputs", Status: "completed", Conclusion: "skipped"}, "", nil},
		"another run's job is unused":     {JobInfo{ID: 7, RunID: 43, RunAttempt: 1, Name: "safe_outputs", Status: "completed", Conclusion: "skipped"}, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			stubSafeOutputsJobLog(t, tc.log, tc.err)
			report, err := collectRunLifecycle(t.Context(), jobLogFixtureRun(t, tc.job), nil, false, false)
			require.NoError(t, err)
			assert.Equal(t, "unavailable", report.Delivery.Coverage)
			assert.Empty(t, report.Delivery.Source)
		})
	}
}
