//go:build !integration

package cli

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLifecycleDeliveryFromSkippedJobs(t *testing.T) {
	safeOutputs := JobInfo{ID: 7, RunID: 42, RunAttempt: 2, Name: "safe_outputs", Status: "completed", Conclusion: "skipped"}
	custom := JobInfo{ID: 8, RunID: 42, RunAttempt: 2, Name: "publish", Status: "completed", Conclusion: "skipped"}
	ran := custom
	ran.Conclusion = "success"
	wrongAttempt := custom
	wrongAttempt.RunAttempt = 1
	wrongRun := custom
	wrongRun.RunID = 41
	ranSteps := custom
	ranSteps.Steps = []JobStep{{Name: "Publish", Conclusion: "success"}}

	calls := installOutcomeAPIFixture(t, `case "$2" in
'repos/acme/repo/actions/runs/42/attempts/2/jobs?per_page=100')
	if [ "$GH_AW_TEST_JOBS_RESPONSE" = "unavailable" ]; then exit 1; fi
	printf '%s' "$GH_AW_TEST_JOBS_RESPONSE" ;;
*) exit 1 ;;
esac
`)
	for _, tc := range []struct {
		name  string
		known []JobInfo
		page  []JobInfo
		total int
		fetch bool
		zero  bool
	}{
		{name: "all jobs skipped", known: []JobInfo{safeOutputs, custom}, page: []JobInfo{safeOutputs, custom}, total: 2, fetch: true, zero: true},
		{name: "job ran", known: []JobInfo{safeOutputs, ran}},
		{name: "other job ran in complete inventory", known: []JobInfo{safeOutputs}, page: []JobInfo{safeOutputs, ran}, total: 2, fetch: true},
		{name: "incomplete inventory", known: []JobInfo{safeOutputs}, page: []JobInfo{safeOutputs}, total: 2, fetch: true},
		{name: "duplicate job", known: []JobInfo{safeOutputs}, page: []JobInfo{safeOutputs, custom, custom}, total: 3, fetch: true},
		{name: "wrong attempt", known: []JobInfo{safeOutputs}, page: []JobInfo{safeOutputs, wrongAttempt}, total: 2, fetch: true},
		{name: "wrong run", known: []JobInfo{safeOutputs}, page: []JobInfo{safeOutputs, wrongRun}, total: 2, fetch: true},
		{name: "step ran despite skipped job", known: []JobInfo{safeOutputs, ranSteps}},
		{name: "inventory unavailable", known: []JobInfo{safeOutputs}, fetch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := ProcessedRun{Run: WorkflowRun{DatabaseID: 42, Attempt: 2, Status: "completed", WorkflowPath: ".github/workflows/test.lock.yml", Repository: "acme/repo", LogsPath: t.TempDir()}}
			for _, job := range tc.known {
				run.JobDetails = append(run.JobDetails, JobInfoWithDuration{JobInfo: job})
			}
			require.NoError(t, os.WriteFile(calls, nil, 0o600))
			if tc.page == nil {
				t.Setenv("GH_AW_TEST_JOBS_RESPONSE", "unavailable")
			} else {
				response, err := json.Marshal(map[string]any{"total_count": tc.total, "jobs": tc.page})
				require.NoError(t, err)
				t.Setenv("GH_AW_TEST_JOBS_RESPONSE", string(response))
			}
			report, err := collectRunLifecycle(t.Context(), run, nil, false, false)
			require.NoError(t, err)
			if tc.fetch {
				assert.Equal(t, []string{"repos/acme/repo/actions/runs/42/attempts/2/jobs?per_page=100"}, outcomeAPICalls(t, calls))
			} else {
				assert.Empty(t, outcomeAPICalls(t, calls))
			}
			if tc.zero {
				assert.Equal(t, "complete", report.Delivery.Coverage)
				assert.Equal(t, deliverySourceJobsAPI, report.Delivery.Source)
				assert.Zero(t, report.Delivery.Delivered)
			} else {
				assert.Equal(t, "unavailable", report.Delivery.Coverage)
				assert.Empty(t, report.Delivery.Source)
			}
		})
	}
}
