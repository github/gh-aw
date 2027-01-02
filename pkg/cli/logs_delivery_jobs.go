package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
)

const deliverySourceJobsAPI = "jobs_api"

// skippedDeliveryAttempt confirms zero delivery only when no job ran in the
// selected attempt. A skipped safe_outputs job alone cannot rule out custom jobs.
func skippedDeliveryAttempt(ctx context.Context, run ProcessedRun) bool {
	if run.Run.Status != "completed" || run.Run.DatabaseID <= 0 || run.Run.Attempt <= 0 || !onlySkippedDeliveryJobs(run.JobDetails, run.Run) {
		return false
	}
	repo := logsOutcomeRepository(run.Run)
	endpoint := fmt.Sprintf("actions/runs/%d/attempts/%d/jobs?per_page=100", run.Run.DatabaseID, run.Run.Attempt)
	evidence, err := fetchDeliveryJobs(ctx, repo, endpoint)
	if err != nil {
		logsOrchestratorLog.Printf("Delivery job inventory unavailable: run=%d err=%v", run.Run.DatabaseID, err)
		return false
	}
	// One bounded page suffices for proof only when it contains the entire inventory.
	var page struct {
		TotalCount int                   `json:"total_count"`
		Jobs       []JobInfoWithDuration `json:"jobs"`
	}
	if err := json.Unmarshal(evidence, &page); err != nil {
		logsOrchestratorLog.Printf("Invalid delivery job inventory: run=%d err=%v", run.Run.DatabaseID, err)
		return false
	}
	return page.TotalCount == len(page.Jobs) && onlySkippedDeliveryJobs(page.Jobs, run.Run)
}

func fetchDeliveryJobs(ctx context.Context, repo, endpoint string) ([]byte, error) {
	args, err := repositoryAPIArgs(repo, "", endpoint)
	if err != nil {
		return nil, err
	}
	return requestBoundedLifecycleAPI(ctx, repo, args)
}

func onlySkippedDeliveryJobs(jobs []JobInfoWithDuration, run WorkflowRun) bool {
	seen := make(map[int64]bool, len(jobs))
	safeOutputs := false
	for _, job := range jobs {
		if job.ID <= 0 || seen[job.ID] || job.RunID != run.DatabaseID || job.RunAttempt != run.Attempt ||
			job.Status != "completed" || job.Conclusion != "skipped" {
			return false
		}
		for _, step := range job.Steps {
			if step.Conclusion != "skipped" {
				return false
			}
		}
		seen[job.ID] = true
		if job.Name == string(constants.SafeOutputsJobName) {
			if safeOutputs {
				return false
			}
			safeOutputs = true
		}
	}
	return safeOutputs
}
