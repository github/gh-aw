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
	dependencyEvidenceMetadataLimit        = 8 << 20
	dependencyEvidenceLogLimit             = 8 << 20
	dependencyEvidenceStepLimit            = 256 << 10
	dependencyEvidenceMaxJobs              = 500
	dependencyEvidenceMaxSteps             = 1000
	dependencyEvidenceRecordLimit          = 2 << 10
	dependencyEvidenceArchiveLimit         = 32 << 20
	dependencyEvidenceArchiveDownloadLimit = 32 << 20
	dependencyEvidenceWorkflowRefLimit     = 255
)

// AuditDependencyEvidenceConfig selects one run attempt and, optionally, one
// workflow, job or step. A zero attempt resolves the selected job's attempt,
// or the run's current attempt when no job is selected.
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
	Version         int                                   `json:"version"`
	Hostname        string                                `json:"hostname"`
	Repository      string                                `json:"repository"`
	WorkflowID      int64                                 `json:"workflow_id"`
	WorkflowPath    string                                `json:"workflow_path"`
	WorkflowRef     string                                `json:"workflow_ref,omitempty"`
	HeadSHA         string                                `json:"head_sha"`
	RunID           int64                                 `json:"run_id"`
	Attempt         int                                   `json:"attempt"`
	JobID           int64                                 `json:"job_id"`
	StepNumber      int                                   `json:"step_number"`
	Status          string                                `json:"status"`
	Reason          string                                `json:"reason,omitempty"`
	UnsupportedTool workflow.RuntimeDiagnosticTool        `json:"unsupported_tool,omitempty"`
	Diagnostic      *workflow.RuntimeDiagnosticClassifier `json:"diagnostic,omitempty"`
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

type dependencyEvidenceArchive struct {
	Files       map[string]map[int][]byte
	Ambiguous   map[string]map[int]bool
	Unmatchable map[string]bool
}

type dependencyEvidenceFetch func(context.Context, string, int) ([]byte, error)

var dependencyEvidenceRepoPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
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
	if cfg.JobID != 0 {
		endpoint := fmt.Sprintf("repos/%s/%s/actions/jobs/%d", cfg.Owner, cfg.Repo, cfg.JobID)
		data, err := fetch(ctx, endpoint, dependencyEvidenceMetadataLimit)
		if err != nil {
			return nil, errors.Join(ctx.Err(), errors.New("unable to read dependency evidence job metadata"))
		}
		var job dependencyJob
		if json.Unmarshal(data, &job) != nil || job.ID != cfg.JobID || job.RunID != cfg.RunID ||
			job.Attempt <= 0 || (cfg.Attempt != 0 && cfg.Attempt != job.Attempt) {
			return nil, errors.New("dependency evidence job identity mismatch")
		}
		if cfg.Attempt == 0 {
			cfg.Attempt = job.Attempt
		}
	}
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
			!validDependencyEvidenceWorkflowPath(run.Path) ||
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
	if cfg.Attempt == 0 {
		cfg.Attempt = current.Attempt
	}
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
	var archive dependencyEvidenceArchive
	var archiveErr error
	needArchive := false
	for _, job := range jobs {
		if cfg.JobID != 0 && job.ID != cfg.JobID {
			continue
		}
		firstFailedStep := 0
		if cfg.JobID != 0 && cfg.StepNumber == 0 {
			firstFailedStep = dependencyEvidenceFirstFailedStep(job.Steps)
		}
		for _, step := range job.Steps {
			if (cfg.StepNumber == 0 || step.Number == cfg.StepNumber) &&
				(firstFailedStep == 0 || step.Number == firstFailedStep) &&
				step.Status == "completed" && step.Conclusion == "failure" {
				needArchive = true
			}
		}
	}
	if needArchive {
		archiveData, err := fetch(ctx, attemptBase+"/logs", dependencyEvidenceArchiveDownloadLimit)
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
		firstFailedStep := 0
		if cfg.JobID != 0 && cfg.StepNumber == 0 {
			firstFailedStep = dependencyEvidenceFirstFailedStep(job.Steps)
		}
		for _, step := range job.Steps {
			if cfg.StepNumber != 0 && step.Number != cfg.StepNumber {
				continue
			}
			if cfg.JobID != 0 && cfg.StepNumber == 0 && step.Number != firstFailedStep {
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
				WorkflowID: run.WorkflowID, HeadSHA: run.HeadSHA,
				RunID: cfg.RunID, Attempt: cfg.Attempt, JobID: job.ID, StepNumber: step.Number,
				Status: "incomplete",
			}
			observation.WorkflowPath, observation.WorkflowRef, _ = splitDependencyEvidenceWorkflowPath(run.Path)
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
			observation.Reason = string(classification.Reason)
			switch string(classification.Status) {
			case "classified":
				observation.Status = "recovered"
				observation.Diagnostic = classification.Diagnostic
			case "unsupported":
				observation.Status = "unsupported"
				observation.UnsupportedTool = classification.UnsupportedTool
			case "conflict":
				observation.Status = "incomplete"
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

func validDependencyEvidenceWorkflowPath(path string) bool {
	_, _, ok := splitDependencyEvidenceWorkflowPath(path)
	return ok
}

func splitDependencyEvidenceWorkflowPath(path string) (string, string, bool) {
	if len(path) == 0 || len(path) > 400 || !strings.HasPrefix(path, ".github/workflows/") {
		return "", "", false
	}
	filePath := path
	ref := ""
	for refIndex := range len(path) {
		if path[refIndex] == '@' && (strings.HasSuffix(path[:refIndex], ".yml") ||
			strings.HasSuffix(path[:refIndex], ".yaml")) {
			candidateRef := path[refIndex+1:]
			if !strings.HasPrefix(candidateRef, "refs/") &&
				(strings.HasSuffix(candidateRef, ".yml") || strings.HasSuffix(candidateRef, ".yaml")) {
				return "", "", false
			}
			filePath = path[:refIndex]
			ref = candidateRef
			if len(ref) > dependencyEvidenceWorkflowRefLimit || !validDependencyEvidenceRef(ref) {
				return "", "", false
			}
			break
		}
	}
	if !strings.HasPrefix(filePath, ".github/workflows/") {
		return "", "", false
	}
	relative := strings.TrimPrefix(filePath, ".github/workflows/")
	if relative == "" || strings.ContainsRune(relative, '\x00') {
		return "", "", false
	}
	for component := range strings.SplitSeq(relative, "/") {
		if component == "" || component == "." || component == ".." {
			return "", "", false
		}
		for _, r := range component {
			if r < 0x20 || r == 0x7f {
				return "", "", false
			}
		}
	}
	if !strings.HasSuffix(filePath, ".yml") && !strings.HasSuffix(filePath, ".yaml") {
		return "", "", false
	}
	return filePath, ref, true
}

func validDependencyEvidenceRef(ref string) bool {
	if ref == "" || ref == "@" || strings.Contains(ref, "@{") || strings.Contains(ref, "..") {
		return false
	}
	components := strings.Split(ref, "/")
	for _, component := range components {
		if component == "" || component == "." || component == ".." ||
			strings.HasPrefix(component, ".") || strings.HasSuffix(component, ".") ||
			strings.HasSuffix(component, ".lock") ||
			strings.ContainsAny(component, " ~^:?*[\\") {
			return false
		}
		for _, r := range component {
			if r < 0x20 || r == 0x7f {
				return false
			}
		}
	}
	if !strings.HasPrefix(ref, "refs/") {
		return true
	}
	if strings.Contains(ref, "@refs/") || len(components) < 3 {
		return false
	}
	switch components[1] {
	case "heads", "tags":
		return len(components) >= 3
	case "pull":
		if len(components) != 4 || components[3] != "head" && components[3] != "merge" {
			return false
		}
		if _, err := strconv.ParseUint(components[2], 10, 64); err != nil {
			return false
		}
		return true
	default:
		return false
	}
}

func dependencyEvidenceFirstFailedStep(steps []dependencyStep) int {
	first := 0
	for _, step := range steps {
		if step.Status == "completed" && step.Conclusion == "failure" &&
			(first == 0 || step.Number < first) {
			first = step.Number
		}
	}
	return first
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
func readDependencyEvidenceArchive(data []byte) (dependencyEvidenceArchive, error) {
	if len(data) > dependencyEvidenceArchiveDownloadLimit {
		return dependencyEvidenceArchive{}, errors.New("dependency evidence archive limit exceeded")
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(reader.File) > 10000 {
		return dependencyEvidenceArchive{}, errors.New("invalid dependency evidence log archive")
	}
	archive := dependencyEvidenceArchive{
		Files:       make(map[string]map[int][]byte),
		Ambiguous:   make(map[string]map[int]bool),
		Unmatchable: make(map[string]bool),
	}
	markAmbiguous := func(dir string, step int) {
		if archive.Ambiguous[dir] == nil {
			archive.Ambiguous[dir] = make(map[int]bool)
		}
		archive.Ambiguous[dir][step] = true
	}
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
		dir := parts[0]
		if _, exists := archive.Files[dir][step]; exists || archive.Ambiguous[dir][step] {
			markAmbiguous(dir, step)
			continue
		}
		if total >= dependencyEvidenceArchiveLimit {
			markAmbiguous(dir, step)
			continue
		}
		remaining := dependencyEvidenceArchiveLimit - total
		if file.UncompressedSize64 > dependencyEvidenceLogLimit {
			if remaining <= dependencyEvidenceLogLimit {
				markAmbiguous(dir, step)
				continue
			}
			rc, err := file.Open()
			if err != nil {
				markAmbiguous(dir, step)
				continue
			}
			n, _ := io.CopyN(io.Discard, rc, int64(dependencyEvidenceLogLimit)+1)
			_ = rc.Close()
			total += int(n)
			if n > int64(dependencyEvidenceLogLimit) {
				archive.Unmatchable[dir] = true
			} else {
				markAmbiguous(dir, step)
			}
			continue
		}
		if file.UncompressedSize64 > uint64(remaining) {
			markAmbiguous(dir, step)
			continue
		}
		rc, err := file.Open()
		if err != nil {
			markAmbiguous(dir, step)
			continue
		}
		memberLimit := min(remaining, dependencyEvidenceLogLimit)
		content, err := io.ReadAll(io.LimitReader(rc, int64(memberLimit)+1))
		closeErr := rc.Close()
		total += len(content)
		if err != nil || closeErr != nil || len(content) > dependencyEvidenceLogLimit ||
			len(content) > memberLimit {
			markAmbiguous(dir, step)
			continue
		}
		if content == nil {
			content = []byte{}
		}
		if archive.Files[dir] == nil {
			archive.Files[dir] = make(map[int][]byte)
		}
		archive.Files[dir][step] = content
	}
	return archive, nil
}

// Match the complete nested log to the independently fetched, ID-addressed job
// log. A name match alone cannot distinguish matrix jobs or colliding names.
func dependencyEvidenceStepContent(archive dependencyEvidenceArchive, jobLog []byte, steps []dependencyStep, target int) (string, bool) {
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
	candidateDirs := make(map[string]struct{})
	for dir := range archive.Files {
		candidateDirs[dir] = struct{}{}
	}
	for dir := range archive.Ambiguous {
		candidateDirs[dir] = struct{}{}
	}
	for dir := range candidateDirs {
		files := archive.Files[dir]
		if archive.Unmatchable[dir] {
			continue
		}
		numberSet := make(map[int]bool, len(files)+len(archive.Ambiguous[dir]))
		for number := range archive.Ambiguous[dir] {
			numberSet[number] = true
		}
		for number := range files {
			numberSet[number] = true
		}
		if len(numberSet) != len(expected) {
			continue
		}
		numbers := make([]int, 0, len(numberSet))
		for number := range numberSet {
			numbers = append(numbers, number)
		}
		for _, number := range numbers {
			if !expected[number] {
				numbers = nil
				break
			}
			if archive.Ambiguous[dir][number] {
				return "", false
			}
		}
		if numbers == nil {
			continue
		}
		sort.Ints(numbers)
		var combined bytes.Buffer
		tooLarge := false
		for _, number := range numbers {
			combined.Write(files[number])
			if combined.Len() > dependencyEvidenceLogLimit {
				tooLarge = true
				break
			}
		}
		if tooLarge {
			continue
		}
		if bytes.Equal(combined.Bytes(), jobLog) {
			matches++
			matched = files[target]
		}
	}
	return string(matched), matches == 1 && len(matched) > 0 && len(matched) <= dependencyEvidenceStepLimit
}
