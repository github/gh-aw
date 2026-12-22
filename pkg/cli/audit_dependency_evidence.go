package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

const (
	dependencyEvidenceMetadataLimit = 8 << 20
	dependencyEvidenceLogLimit      = 8 << 20
	dependencyEvidenceStepLimit     = 256 << 10
	dependencyEvidenceMaxJobs       = 500
	dependencyEvidenceMaxSteps      = 1000
	dependencyEvidenceRecordLimit   = 2 << 10
	dependencyEvidenceArchiveLimit  = 32 << 20
)

// AuditDependencyEvidenceConfig selects one run attempt and, optionally, one
// workflow, job or step. A zero attempt resolves the latest attempt first.
type AuditDependencyEvidenceConfig struct {
	Hostname   string
	Owner      string
	Repo       string
	RunID      int64
	WorkflowID int64
	Attempt    int
	JobID      int64
	StepNumber int
}

// AuditDependencyObservation contains verified identity and enum-only evidence.
// It never contains log text or user-controlled job and step names.
type AuditDependencyObservation struct {
	Version      int                                   `json:"version"`
	Hostname     string                                `json:"hostname"`
	Repository   string                                `json:"repository"`
	WorkflowID   int64                                 `json:"workflow_id"`
	WorkflowPath string                                `json:"workflow_path"`
	HeadSHA      string                                `json:"head_sha"`
	RunID        int64                                 `json:"run_id"`
	Attempt      int                                   `json:"attempt"`
	JobID        int64                                 `json:"job_id"`
	StepNumber   int                                   `json:"step_number"`
	Status       string                                `json:"status"`
	Reason       string                                `json:"reason,omitempty"`
	Diagnostic   *workflow.RuntimeDiagnosticClassifier `json:"diagnostic,omitempty"`
}

type dependencyRun struct {
	ID         int64  `json:"id"`
	Attempt    int    `json:"run_attempt"`
	WorkflowID int64  `json:"workflow_id"`
	Path       string `json:"path"`
	HeadSHA    string `json:"head_sha"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

type dependencyStep struct {
	Number     int    `json:"number"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

type dependencyJob struct {
	ID      int64            `json:"id"`
	RunID   int64            `json:"run_id"`
	Attempt int              `json:"run_attempt"`
	Status  string           `json:"status"`
	Steps   []dependencyStep `json:"steps"`
}

type dependencyJobsPage struct {
	Total int             `json:"total_count"`
	Jobs  []dependencyJob `json:"jobs"`
}

type dependencyEvidenceFetch func(context.Context, string, int) ([]byte, error)

var dependencyEvidenceRepoPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
var dependencyEvidenceWorkflowPath = regexp.MustCompile(`^\.github/workflows/[A-Za-z0-9_./@-]+$`)
var dependencyEvidenceSHA = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// CollectAuditDependencyEvidence performs only read-only GitHub API calls. It
// does not use locally cached metadata or logs: those caches do not prove the
// exact attempt and job identity. It returns no raw log content.
// On a partial failure, verified observations are returned alongside an error.
func CollectAuditDependencyEvidence(ctx context.Context, cfg AuditDependencyEvidenceConfig) ([]AuditDependencyObservation, error) {
	if cfg.Hostname == "" {
		cfg.Hostname = "github.com"
	}
	fetch := func(ctx context.Context, endpoint string, limit int) ([]byte, error) {
		cmd := ghcli.ExecGHContext(ctx, "api", "--hostname", cfg.Hostname, "--method", "GET", endpoint)
		return valueCommandOutput(cmd, limit)
	}
	return collectAuditDependencyEvidence(ctx, cfg, fetch)
}

func collectAuditDependencyEvidence(ctx context.Context, cfg AuditDependencyEvidenceConfig, fetch dependencyEvidenceFetch) ([]AuditDependencyObservation, error) {
	if !validDependencyEvidenceConfig(cfg) {
		return nil, errors.New("invalid dependency evidence scope")
	}
	base := fmt.Sprintf("repos/%s/%s/actions/runs/%d", cfg.Owner, cfg.Repo, cfg.RunID)
	readRun := func(endpoint string) (dependencyRun, error) {
		var run dependencyRun
		data, err := fetch(ctx, endpoint, dependencyEvidenceMetadataLimit)
		if err != nil {
			return run, errors.Join(ctx.Err(), errors.New("unable to read dependency evidence run metadata"))
		}
		if err := json.Unmarshal(data, &run); err != nil {
			return run, errors.New("invalid dependency evidence run metadata")
		}
		if run.ID != cfg.RunID || run.Attempt <= 0 || run.WorkflowID <= 0 ||
			len(run.Path) > 400 || !dependencyEvidenceWorkflowPath.MatchString(run.Path) ||
			!dependencyEvidenceSHA.MatchString(run.HeadSHA) ||
			!strings.EqualFold(run.Repository.FullName, cfg.Owner+"/"+cfg.Repo) ||
			(cfg.WorkflowID != 0 && run.WorkflowID != cfg.WorkflowID) {
			return run, errors.New("dependency evidence run identity mismatch")
		}
		return run, nil
	}
	current, err := readRun(base)
	if err != nil {
		return nil, err
	}
	if cfg.Attempt != 0 && cfg.Attempt != current.Attempt {
		return nil, errors.New("dependency evidence attempt is not the current attempt")
	}
	cfg.Attempt = current.Attempt
	if cfg.WorkflowID == 0 {
		cfg.WorkflowID = current.WorkflowID
	}
	attemptBase := fmt.Sprintf("%s/attempts/%d", base, cfg.Attempt)
	run, err := readRun(attemptBase)
	if err != nil {
		return nil, err
	}
	if run.Attempt != cfg.Attempt || run.Path != current.Path || run.HeadSHA != current.HeadSHA {
		return nil, errors.New("dependency evidence attempt identity mismatch")
	}
	jobs, err := fetchDependencyEvidenceJobs(ctx, fetch, attemptBase, cfg)
	if err != nil {
		return nil, err
	}
	var archive map[string]map[int][]byte
	var archiveErr error
	needArchive := false
	for _, job := range jobs {
		if cfg.JobID != 0 && job.ID != cfg.JobID {
			continue
		}
		for _, step := range job.Steps {
			if (cfg.StepNumber == 0 || step.Number == cfg.StepNumber) && step.Status == "completed" && step.Conclusion == "failure" {
				needArchive = true
			}
		}
	}
	if needArchive {
		archiveData, err := fetch(ctx, attemptBase+"/logs", dependencyEvidenceMetadataLimit)
		archiveErr = err
		if archiveErr == nil {
			archive, archiveErr = readDependencyEvidenceArchive(archiveData)
		}
	}
	var observations []AuditDependencyObservation
	incomplete := archiveErr != nil
	foundJob, foundStep := cfg.JobID == 0, cfg.StepNumber == 0
	for _, job := range jobs {
		if cfg.JobID != 0 && job.ID != cfg.JobID {
			continue
		}
		foundJob = true
		counts := make(map[int]int)
		for _, step := range job.Steps {
			counts[step.Number]++
		}
		emitted := make(map[int]bool)
		var jobLog []byte
		var jobLogErr error
		jobLogFetched := false
		for _, step := range job.Steps {
			if cfg.StepNumber != 0 && step.Number != cfg.StepNumber {
				continue
			}
			foundStep = true
			if step.Status != "completed" || step.Conclusion != "failure" {
				continue
			}
			if emitted[step.Number] {
				continue
			}
			emitted[step.Number] = true
			observation := AuditDependencyObservation{
				Version: 1, Hostname: cfg.Hostname, Repository: cfg.Owner + "/" + cfg.Repo,
				WorkflowID: run.WorkflowID, WorkflowPath: run.Path, HeadSHA: run.HeadSHA,
				RunID: cfg.RunID, Attempt: cfg.Attempt, JobID: job.ID, StepNumber: step.Number,
				Status: "incomplete",
			}
			if counts[step.Number] != 1 {
				observation.Reason = "ambiguous_step_metadata"
				observations = append(observations, observation)
				continue
			}
			if job.Status != "completed" {
				observation.Reason = "job_not_completed"
				observations = append(observations, observation)
				continue
			}
			if archiveErr != nil {
				observation.Reason = "archive_unavailable"
				observations = append(observations, observation)
				continue
			}
			// A job ID is bound to the exact attempt by the attempt-specific jobs API.
			// Each step is classified independently from the verified archive.
			if !jobLogFetched {
				endpoint := fmt.Sprintf("repos/%s/%s/actions/jobs/%d/logs", cfg.Owner, cfg.Repo, job.ID)
				jobLog, jobLogErr = fetch(ctx, endpoint, dependencyEvidenceLogLimit)
				jobLogFetched = true
			}
			if jobLogErr != nil {
				incomplete = true
				observation.Reason = "log_unavailable"
				observations = append(observations, observation)
				continue
			}
			content, ok := dependencyEvidenceStepContent(archive, jobLog, job.Steps, step.Number)
			if !ok {
				observation.Reason = "unverified_step_content"
				observations = append(observations, observation)
				continue
			}
			classification := workflow.ClassifyRuntimeDiagnostic(content)
			switch string(classification.Status) {
			case "classified":
				observation.Status = "recovered"
				observation.Diagnostic = classification.Diagnostic
			case "unsupported":
				observation.Status = "unsupported"
				observation.Reason = "unrecognized_diagnostic"
			case "conflict":
				observation.Reason = "conflicting_diagnostics"
			default:
				observation.Reason = "incomplete_diagnostic"
			}
			encoded, err := json.Marshal(observation)
			if err != nil || len(encoded) > dependencyEvidenceRecordLimit {
				observation.Status = "incomplete"
				observation.Reason = "record_limit_exceeded"
				observation.Diagnostic = nil
			}
			observations = append(observations, observation)
		}
	}
	if !foundJob || !foundStep {
		return observations, errors.New("dependency evidence target not found in attempt")
	}
	if incomplete {
		return observations, errors.Join(ctx.Err(), errors.New("dependency evidence incomplete: some failed step logs could not be verified"))
	}
	return observations, nil
}

func validDependencyEvidenceConfig(cfg AuditDependencyEvidenceConfig) bool {
	if cfg.RunID <= 0 || cfg.Attempt < 0 || cfg.WorkflowID < 0 || cfg.JobID < 0 || cfg.StepNumber < 0 ||
		(cfg.StepNumber != 0 && cfg.JobID == 0) {
		return false
	}
	for _, part := range []string{cfg.Owner, cfg.Repo} {
		if len(part) > 100 || part == "." || part == ".." || !dependencyEvidenceRepoPart.MatchString(part) {
			return false
		}
	}
	u, err := url.Parse("https://" + cfg.Hostname)
	return err == nil && len(cfg.Hostname) <= 253 && u.Host == cfg.Hostname && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

func fetchDependencyEvidenceJobs(ctx context.Context, fetch dependencyEvidenceFetch, base string, cfg AuditDependencyEvidenceConfig) ([]dependencyJob, error) {
	var jobs []dependencyJob
	totalSteps := 0
	seen := make(map[int64]bool)
	total := -1
	for page := 1; ; page++ {
		data, err := fetch(ctx, fmt.Sprintf("%s/jobs?per_page=100&page=%d", base, page), dependencyEvidenceMetadataLimit)
		if err != nil {
			return nil, errors.Join(ctx.Err(), errors.New("unable to read dependency evidence jobs"))
		}
		var response dependencyJobsPage
		if json.Unmarshal(data, &response) != nil || response.Total < 0 || response.Total > dependencyEvidenceMaxJobs ||
			(total >= 0 && total != response.Total) || len(response.Jobs) > 100 {
			return nil, errors.New("invalid or changing dependency evidence jobs")
		}
		total = response.Total
		for _, job := range response.Jobs {
			totalSteps += len(job.Steps)
			if job.ID <= 0 || seen[job.ID] || job.RunID != cfg.RunID || job.Attempt != cfg.Attempt ||
				totalSteps > dependencyEvidenceMaxSteps || !validDependencySteps(job.Steps) {
				return nil, errors.New("dependency evidence job identity or steps invalid")
			}
			seen[job.ID] = true
			jobs = append(jobs, job)
		}
		if len(jobs) == total {
			return jobs, nil
		}
		if len(jobs) > total || len(response.Jobs) == 0 {
			return nil, errors.New("incomplete dependency evidence jobs")
		}
	}
}

func validDependencySteps(steps []dependencyStep) bool {
	for _, step := range steps {
		if step.Number <= 0 {
			return false
		}
	}
	return true
}

// readDependencyEvidenceArchive only keeps bounded nested step files in memory.
// Flat files cannot establish step identity and are deliberately ignored.
func readDependencyEvidenceArchive(data []byte) (map[string]map[int][]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(reader.File) > 10000 {
		return nil, errors.New("invalid dependency evidence log archive")
	}
	dirs := make(map[string]map[int][]byte)
	total := 0
	for _, file := range reader.File {
		parts := strings.Split(file.Name, "/")
		if len(parts) != 2 || parts[0] == "" || file.FileInfo().IsDir() {
			continue
		}
		num, _, ok := strings.Cut(parts[1], "_")
		step, err := strconv.Atoi(num)
		if err != nil || !ok || step <= 0 || !strings.HasSuffix(parts[1], ".txt") {
			continue
		}
		if file.UncompressedSize64 > dependencyEvidenceStepLimit ||
			file.UncompressedSize64 > uint64(dependencyEvidenceArchiveLimit-total) {
			return nil, errors.New("dependency evidence archive limit exceeded")
		}
		if dirs[parts[0]] == nil {
			dirs[parts[0]] = make(map[int][]byte)
		}
		if _, exists := dirs[parts[0]][step]; exists {
			return nil, errors.New("ambiguous dependency evidence archive")
		}
		rc, err := file.Open()
		if err != nil {
			return nil, errors.New("invalid dependency evidence archive member")
		}
		content, err := io.ReadAll(io.LimitReader(rc, dependencyEvidenceStepLimit+1))
		closeErr := rc.Close()
		if err != nil || closeErr != nil || len(content) > dependencyEvidenceStepLimit {
			return nil, errors.New("invalid dependency evidence archive member")
		}
		total += len(content)
		if total > dependencyEvidenceArchiveLimit {
			return nil, errors.New("dependency evidence archive limit exceeded")
		}
		dirs[parts[0]][step] = content
	}
	return dirs, nil
}

// Match the complete nested log to the independently fetched, ID-addressed job
// log. A name match alone cannot distinguish matrix jobs or colliding names.
func dependencyEvidenceStepContent(archive map[string]map[int][]byte, jobLog []byte, steps []dependencyStep, target int) (string, bool) {
	expected := make(map[int]bool)
	for _, step := range steps {
		if step.Conclusion != "skipped" {
			if expected[step.Number] {
				return "", false
			}
			expected[step.Number] = true
		}
	}
	var matched []byte
	matches := 0
	for _, files := range archive {
		if len(files) != len(expected) {
			continue
		}
		numbers := make([]int, 0, len(files))
		for number := range files {
			if !expected[number] {
				numbers = nil
				break
			}
			numbers = append(numbers, number)
		}
		if numbers == nil {
			continue
		}
		sort.Ints(numbers)
		var combined bytes.Buffer
		for _, number := range numbers {
			combined.Write(files[number])
		}
		if bytes.Equal(combined.Bytes(), jobLog) {
			matches++
			matched = files[target]
		}
	}
	return string(matched), matches == 1 && len(matched) > 0
}
