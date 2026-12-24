package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const healthMaximumJobPages = 3

type healthJobs struct {
	details  []JobInfoWithDuration
	total    *int
	complete bool
}

type HealthJobEvidence struct {
	Source    string    `json:"source"`
	Jobs      int       `json:"jobs"`
	Complete  bool      `json:"complete"`
	Attempt   int       `json:"attempt,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// Failure-first representatives and lifecycle candidates share typed job evidence.
func collectHealthRepresentativeJobs(run WorkflowRun, collection *HealthCollection) (err error) {
	key := healthRunAttempt{id: run.DatabaseID, attempt: run.Attempt}
	if collection.jobs == nil {
		collection.jobs = make(map[healthRunAttempt]*healthJobs)
	}
	jobs := collection.jobs[key]
	if jobs == nil {
		jobs = &healthJobs{}
		collection.jobs[key] = jobs
	}
	if collection.JobEvidence == nil {
		collection.JobEvidence = make(map[int64]HealthJobEvidence)
	}
	defer func() {
		collection.JobEvidence[run.DatabaseID] = HealthJobEvidence{
			Source: "jobs_api", Jobs: len(jobs.details), Complete: jobs.complete,
			Attempt: run.Attempt, UpdatedAt: run.UpdatedAt,
		}
		if !jobs.complete && !collection.stopped {
			collection.Partial = true
			if collection.Reason == "" {
				collection.Reason = "job_evidence_incomplete"
			}
			warning := fmt.Sprintf("Health job evidence for run %d is incomplete after %d jobs; continuing with available run evidence", run.DatabaseID, len(jobs.details))
			if err != nil {
				warning += ": " + err.Error()
			}
			if collection.Warning != "" {
				collection.Warning += "; "
			}
			collection.Warning += warning
			healthLog.Printf("%s", warning)
		}
	}()
	if !jobs.complete {
		endpoint := fmt.Sprintf("%s/actions/runs/%d", healthRepositoryEndpoint(collection.repoOverride), run.DatabaseID)
		if run.Attempt > 0 {
			endpoint += fmt.Sprintf("/attempts/%d", run.Attempt)
		}
		fetched := &healthJobs{}
		for page := 1; page <= healthMaximumJobPages; page++ {
			if err := appendHealthJobPage(endpoint, page, fetched, collection); err != nil {
				return err
			}
			*jobs = *fetched
			if jobs.complete {
				break
			}
		}
	}
	if healthDependencyEvidenceCandidate(jobs.details) {
		collectHealthDependencyEvidence(run, collection)
	}
	return nil
}

func healthDependencyEvidenceCandidate(jobs []JobInfoWithDuration) bool {
	for _, job := range jobs {
		var textBuilder strings.Builder
		textBuilder.WriteString(strings.ToLower(job.Name))
		for _, step := range job.Steps {
			if step.Conclusion != "failure" && step.Conclusion != "cancelled" {
				continue
			}
			textBuilder.WriteByte(' ')
			textBuilder.WriteString(strings.ToLower(step.Name))
		}
		text := textBuilder.String()
		if strings.Contains(text, "npm") ||
			strings.Contains(text, "uv ") ||
			strings.Contains(text, "uv-") ||
			strings.HasSuffix(text, " uv") ||
			strings.Contains(text, "nuget") ||
			strings.Contains(text, "dotnet") ||
			strings.Contains(text, "pip ") ||
			strings.Contains(text, "pip-") ||
			strings.Contains(text, "pnpm") ||
			strings.Contains(text, "yarn") {
			return true
		}
	}
	return false
}

func collectHealthDependencyEvidence(run WorkflowRun, collection *HealthCollection) {
	repository := strings.TrimSpace(run.Repository)
	if repository == "" {
		repository = strings.TrimSpace(collection.repoOverride)
	}
	owner, repo, ok := strings.Cut(repository, "/")
	if !ok || owner == "" || repo == "" {
		return
	}
	host := strings.TrimSpace(collection.Host)
	if host == "" {
		host = "github.com"
	}
	cfg := AuditDependencyEvidenceConfig{
		Hostname: host, Owner: owner, Repo: repo,
		RunID: run.DatabaseID, Attempt: run.Attempt,
	}
	observations, _ := collectAuditDependencyEvidence(collection.context(), cfg, func(_ context.Context, endpoint string, limit int) ([]byte, error) {
		return healthAPIWithLimit(collection, endpoint, limit)
	})
	if len(observations) == 0 {
		return
	}
	if collection.DependencyEvidence == nil {
		collection.DependencyEvidence = make(map[int64][]AuditDependencyObservation)
	}
	collection.DependencyEvidence[run.DatabaseID] = normalizeAuditDependencyEvidence(observations)
}

func appendHealthJobPage(endpoint string, page int, jobs *healthJobs, collection *HealthCollection) error {
	before := collection.APIRequests
	out, err := healthAPI(collection, fmt.Sprintf("%s/jobs?per_page=100&page=%d", endpoint, page))
	collection.JobRequests += collection.APIRequests - before
	if err != nil {
		return fmt.Errorf("failed to collect health job evidence: %w", err)
	}
	var data struct {
		Jobs       []JobInfoWithDuration `json:"jobs"`
		TotalCount *int                  `json:"total_count"`
	}
	if err := json.Unmarshal(out, &data); err != nil {
		return fmt.Errorf("failed to parse health job evidence: %w", err)
	}
	if data.Jobs == nil {
		return errors.New("failed to parse health job evidence: missing jobs array")
	}
	jobs.details = append(jobs.details, data.Jobs...)
	jobs.total = data.TotalCount
	jobs.complete = len(data.Jobs) < 100
	if data.TotalCount != nil {
		jobs.complete = len(jobs.details) >= *data.TotalCount
	}
	return nil
}
