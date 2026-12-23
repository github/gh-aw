// This file provides command-line interface functionality for gh-aw.
// This file (logs_github_api.go) contains functions for interacting with the GitHub API
// to fetch workflow runs, job statuses, and job details.
//
// Key responsibilities:
//   - Listing workflow runs with pagination
//   - Fetching job statuses and details for workflow runs
//   - Handling GitHub CLI authentication and error responses

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

var logsGitHubAPILog = logger.New("cli:logs_github_api")

// buildCreatedFilter constructs a single --created filter value from the provided date
// bounds.  Using a single --created flag is required because gh run list treats --created
// as a single string flag; supplying it multiple times only keeps the last value, silently
// discarding earlier bounds (see https://github.com/cli/cli/blob/trunk/pkg/cmd/run/list/list.go).
//
// When both a lower bound (startDate) and an upper bound are present the function uses
// GitHub's range syntax ("start..end") so that both bounds are enforced in one expression.
//
// beforeDate is an exclusive upper bound used for cursor-based pagination.  Because the
// range syntax is inclusive on both ends, one second is subtracted from beforeDate so that
// the run at the cursor position is not returned again on the next page.
func buildCreatedFilter(startDate, endDate, beforeDate string) string {
	// Determine the effective inclusive upper bound.
	var upper string
	if beforeDate != "" {
		// beforeDate is exclusive (< beforeDate); convert to inclusive by subtracting 1 s.
		t, err := time.Parse(time.RFC3339, beforeDate)
		if err == nil {
			upper = t.Add(-time.Second).Format(time.RFC3339)
		} else {
			// Unparseable beforeDate: use it as-is and treat as inclusive best-effort.
			// Log a warning so the caller knows the exact exclusive bound may be missed.
			logsGitHubAPILog.Printf("buildCreatedFilter: could not parse beforeDate %q as RFC3339, using as-is: %v", beforeDate, err)
			upper = beforeDate
		}
	} else if endDate != "" {
		upper = endDate
	}

	switch {
	case startDate != "" && upper != "":
		return startDate + ".." + upper
	case startDate != "":
		return ">=" + startDate
	case beforeDate != "":
		// No startDate, but we have a pagination cursor: keep the original < form.
		return "<" + beforeDate
	case endDate != "":
		return "<=" + endDate
	default:
		return ""
	}
}

func fetchRunEvidence(ctx context.Context, repo, message, endpoint string) ([]byte, error) {
	// The result is JSON that callers parse and cache, so capture stdout only;
	// gh warnings on stderr must not be spliced into the payload.
	if repo == "" {
		return ghcli.RunGHContext(ctx, message, "api", "repos/{owner}/{repo}/"+endpoint, "--paginate", "--slurp")
	}
	ownerRepo, _ := repoutil.NormalizeRepoForAPI(repo)
	for part := range strings.SplitSeq(ownerRepo, "/") {
		if part == "." || part == ".." {
			return nil, fmt.Errorf("invalid evidence repository %q: dot segments are not allowed", repo)
		}
	}
	args, err := repositoryAPIArgs(repo, "", endpoint, "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	return ghcli.RunGHContext(ctx, message, args...)
}

type jobDetailsTarget struct {
	runID   int64
	attempt int
	repo    string
}

func (r *DownloadResult) jobTarget() jobDetailsTarget {
	return jobDetailsTarget{runID: r.Run.DatabaseID, attempt: r.Run.Attempt, repo: r.repoTarget}
}

// fetchJobDetailsWithCounts returns all jobs for the selected run or attempt and counts failures.
func fetchJobDetailsWithCounts(ctx context.Context, target jobDetailsTarget, outputDir string, verbose bool) ([]JobInfoWithDuration, int, error) {
	runID := target.runID
	logsGitHubAPILog.Printf("Fetching job details: runID=%d", runID)
	if verbose {
		fmt.Fprintln(os.Stderr, console.FormatVerboseMessage(fmt.Sprintf("Fetching job details for run %d", runID)))
	}

	endpoint := fmt.Sprintf("actions/runs/%d", runID)
	if target.attempt > 0 {
		endpoint = path.Join(endpoint, "attempts", strconv.Itoa(target.attempt))
	}
	output, err := fetchRunEvidence(ctx, target.repo, "Fetching job details...", path.Join(endpoint, "jobs?per_page=100"))
	if err != nil {
		if verbose {
			fmt.Fprintln(os.Stderr, console.FormatVerboseMessage(fmt.Sprintf("Failed to fetch job details for run %d: %v", runID, err)))
		}
		return nil, 0, err
	}

	jobs, failedJobs, err := parseJobsAPIResponses(output, runID, verbose)
	if err != nil {
		return nil, 0, err
	}

	if outputDir != "" {
		responsePath := filepath.Join(outputDir, jobsAPIResponseFileName)
		if err := writeSensitiveFile(responsePath, output); err != nil {
			return jobs, failedJobs, &jobDetailsCacheError{err: fmt.Errorf("failed to cache jobs API response: %w", err)}
		}
		logsGitHubAPILog.Printf("Cached jobs API response: path=%s", responsePath)
	}

	logsGitHubAPILog.Printf("Job fetch complete: total=%d failed=%d", len(jobs), failedJobs)
	return jobs, failedJobs, nil
}

func parseJobsAPIResponses(output []byte, runID int64, verbose bool) ([]JobInfoWithDuration, int, error) {
	var rawResponses []json.RawMessage
	if err := json.Unmarshal(output, &rawResponses); err != nil {
		return nil, 0, fmt.Errorf("failed to parse jobs API response: %w", err)
	}

	jobs := []JobInfoWithDuration{}
	failedJobs := 0
	incomplete := len(rawResponses) == 0
	for _, rawResponse := range rawResponses {
		var response struct {
			Jobs       []json.RawMessage `json:"jobs"`
			TotalCount int               `json:"total_count"`
		}
		if err := json.Unmarshal(rawResponse, &response); err != nil {
			logsGitHubAPILog.Printf("Skipping malformed jobs API page for run %d: %v", runID, err)
			incomplete = true
			continue
		}
		if response.Jobs == nil || (len(response.Jobs) == 0 && response.TotalCount > 0) {
			incomplete = true
		}
		for _, rawJob := range response.Jobs {
			var job JobInfo
			if err := json.Unmarshal(rawJob, &job); err != nil {
				logsGitHubAPILog.Printf("Skipping malformed job in run %d: %v", runID, err)
				incomplete = true
				continue
			}
			jobWithDuration := JobInfoWithDuration{JobInfo: job}
			if !job.StartedAt.IsZero() && !job.CompletedAt.IsZero() {
				jobWithDuration.Duration = job.CompletedAt.Sub(job.StartedAt)
			}
			jobs = append(jobs, jobWithDuration)
			if isFailureConclusion(job.Conclusion) {
				failedJobs++
				logsGitHubAPILog.Printf("Found failed job: name=%s, conclusion=%s", job.Name, job.Conclusion)
				if verbose {
					fmt.Fprintln(os.Stderr, console.FormatVerboseMessage(fmt.Sprintf("Found failed job '%s' with conclusion '%s'", job.Name, job.Conclusion)))
				}
			}
		}
	}
	if incomplete && len(jobs) == 0 {
		return nil, 0, fmt.Errorf("incomplete jobs API response for run %d: cannot establish job presence", runID)
	}
	return jobs, failedJobs, nil
}

type jobDetailsCacheError struct {
	err error
}

func (e *jobDetailsCacheError) Error() string {
	return e.err.Error()
}

func (e *jobDetailsCacheError) Unwrap() error {
	return e.err
}

func writeSensitiveFile(path string, data []byte) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}
		if removeErr := os.Remove(tempPath); err == nil && removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = removeErr
		}
	}()
	if err := file.Chmod(constants.FilePermSensitive); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	closed = true
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	return nil
}

type workflowRunAPIResponse struct {
	ID           int64     `json:"id"`
	RunNumber    int       `json:"run_number"`
	RunAttempt   int       `json:"run_attempt"`
	HTMLURL      string    `json:"html_url"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	CreatedAt    time.Time `json:"created_at"`
	RunStartedAt time.Time `json:"run_started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Event        string    `json:"event"`
	HeadBranch   string    `json:"head_branch"`
	HeadSHA      string    `json:"head_sha"`
	DisplayTitle string    `json:"display_title"`
	Actor        struct {
		Login string `json:"login"`
	} `json:"actor"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func parseWorkflowRunAPIResponse(data []byte) (WorkflowRun, error) {
	var response workflowRunAPIResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return WorkflowRun{}, fmt.Errorf("failed to parse workflow run API response: %w", err)
	}
	return response.workflowRun(), nil
}

func (response workflowRunAPIResponse) workflowRun() WorkflowRun {
	return WorkflowRun{
		DatabaseID:   response.ID,
		Number:       response.RunNumber,
		URL:          response.HTMLURL,
		Status:       response.Status,
		Conclusion:   response.Conclusion,
		WorkflowName: response.Name,
		WorkflowPath: response.Path,
		CreatedAt:    response.CreatedAt,
		StartedAt:    response.RunStartedAt,
		UpdatedAt:    response.UpdatedAt,
		Event:        response.Event,
		HeadBranch:   response.HeadBranch,
		HeadSha:      response.HeadSHA,
		DisplayTitle: response.DisplayTitle,
		Attempt:      response.RunAttempt,
		Repository:   response.Repository.FullName,
		Actor:        response.Actor.Login,
	}
}

func applyWorkflowRunMetadata(run *WorkflowRun, metadata WorkflowRun) bool {
	applied := applyNonZero(&run.DatabaseID, metadata.DatabaseID)
	applied = applyNonZero(&run.Number, metadata.Number) || applied
	applied = applyNonZero(&run.URL, metadata.URL) || applied
	applied = applyNonZero(&run.Status, metadata.Status) || applied
	applied = applyNonZero(&run.Conclusion, metadata.Conclusion) || applied
	if !strings.HasPrefix(metadata.WorkflowName, constants.GithubDir) || run.WorkflowName == "" {
		applied = applyNonZero(&run.WorkflowName, metadata.WorkflowName) || applied
	}
	applied = applyNonZero(&run.WorkflowPath, metadata.WorkflowPath) || applied
	applied = applyNonZero(&run.CreatedAt, metadata.CreatedAt) || applied
	applied = applyNonZero(&run.StartedAt, metadata.StartedAt) || applied
	applied = applyNonZero(&run.UpdatedAt, metadata.UpdatedAt) || applied
	applied = applyNonZero(&run.Event, metadata.Event) || applied
	applied = applyNonZero(&run.HeadBranch, metadata.HeadBranch) || applied
	applied = applyNonZero(&run.HeadSha, metadata.HeadSha) || applied
	applied = applyNonZero(&run.DisplayTitle, metadata.DisplayTitle) || applied
	applied = applyNonZero(&run.Attempt, metadata.Attempt) || applied
	applied = applyNonZero(&run.Repository, metadata.Repository) || applied
	applied = applyNonZero(&run.Actor, metadata.Actor) || applied
	return applied
}

func applyNonZero[T comparable](target *T, value T) bool {
	var zero T
	if value == zero {
		return false
	}
	changed := *target != value
	*target = value
	return changed
}

func fetchAndCacheWorkflowRunMetadata(ctx context.Context, currentRun WorkflowRun, outputDir, owner, repo, hostname string, verbose bool) (WorkflowRun, error) {
	responsePath := filepath.Join(outputDir, runAPIResponseFileName)
	if output, err := os.ReadFile(responsePath); err == nil {
		if run, parseErr := parseWorkflowRunAPIResponse(output); parseErr == nil && cachedWorkflowRunMetadataIsCurrent(run, currentRun, owner, repo, hostname) {
			return run, nil
		}
		logsGitHubAPILog.Printf("Ignoring invalid cached workflow run API response: path=%s", responsePath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return WorkflowRun{}, fmt.Errorf("failed to read cached workflow run API response: %w", err)
	}

	args := buildWorkflowRunAPIArgs(currentRun.DatabaseID, owner, repo, hostname)
	if verbose {
		fmt.Fprintln(os.Stderr, console.FormatVerboseMessage("Executing: gh "+strings.Join(args, " ")))
	}
	output, err := ghcli.RunGHContext(ctx, "Fetching run metadata...", args...)
	if err != nil {
		output = workflowRunMetadataDiagnostics(output, err)
		return WorkflowRun{}, classifyWorkflowRunMetadataError(currentRun.DatabaseID, err, output)
	}
	run, err := parseWorkflowRunAPIResponse(output)
	if err != nil {
		return WorkflowRun{}, err
	}
	if err := writeSensitiveFile(responsePath, output); err != nil {
		return WorkflowRun{}, fmt.Errorf("failed to cache workflow run API response: %w", err)
	}
	return run, nil
}

func workflowRunMetadataCacheNeedsRefresh(outputDir string, currentRun WorkflowRun, owner, repo, hostname string) (bool, error) {
	output, err := os.ReadFile(filepath.Join(outputDir, runAPIResponseFileName))
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read cached workflow run API response: %w", err)
	}
	cached, err := parseWorkflowRunAPIResponse(output)
	return err != nil || !cachedWorkflowRunMetadataIsCurrent(cached, currentRun, owner, repo, hostname), nil
}

func cachedWorkflowRunMetadataIsCurrent(cached, current WorkflowRun, owner, repo, hostname string) bool {
	if cached.DatabaseID != current.DatabaseID {
		return false
	}
	if owner != "" && repo != "" && !strings.EqualFold(cached.Repository, buildRepoFlag(owner, repo, "")) {
		return false
	}
	if hostname == "" {
		hostname = workflowRunURLHostname(current.URL)
	}
	if hostname == "" || !strings.EqualFold(workflowRunURLHostname(cached.URL), hostname) {
		return false
	}
	if current.Attempt > 0 && cached.Attempt != current.Attempt {
		return false
	}
	if !current.UpdatedAt.IsZero() && cached.UpdatedAt.Before(current.UpdatedAt) {
		return false
	}
	return cached.Status == "completed"
}

func workflowRunURLHostname(runURL string) string {
	parsed, err := url.Parse(runURL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

// fetchJobDetails gets detailed job information including durations for a workflow run.
// Errors from the underlying API call are suppressed so that callers can continue
// processing even when job data is unavailable (e.g. missing permissions).
func fetchJobDetails(ctx context.Context, target jobDetailsTarget, outputDir string, verbose bool) ([]JobInfoWithDuration, error) {
	jobs, _, err := fetchJobDetailsWithCounts(ctx, target, outputDir, verbose)
	if err != nil {
		var cacheErr *jobDetailsCacheError
		if errors.As(err, &cacheErr) {
			return jobs, err
		}
		// Don't fail the entire operation if we can't get job info
		return nil, nil
	}
	return jobs, nil
}

// ListWorkflowRunsOptions holds the options for listWorkflowRunsWithPagination
type ListWorkflowRunsOptions struct {
	Context            context.Context
	WorkflowName       string  // filter by specific workflow (if empty, fetches all agentic workflows)
	Status             string  // filter by run status/conclusion (for example: completed, success, failure)
	Limit              int     // maximum number of runs to fetch in this API call (batch size)
	StartDate          string  // filter by creation date (>=); combined with EndDate/BeforeDate into a single --created range
	EndDate            string  // filter by creation date (<=); combined with StartDate into a single --created range
	BeforeDate         string  // exclusive upper bound used for pagination (<); combined with StartDate into a single --created range
	Ref                string  // filter by branch or tag name
	BeforeRunID        int64   // filter by run database ID (< this ID)
	AfterRunID         int64   // filter by run database ID (> this ID)
	IgnoreWorkflowRuns []int64 // exclude these workflow run database IDs
	// IncludeNonDispatchedRuns preserves skipped and cancelled completed runs
	// for callers that account for them explicitly.
	IncludeNonDispatchedRuns bool
	RepoOverride             string // fetch from a specific repository instead of current
	// OldestFetchedCreatedAt, when set, is populated with the oldest run creation
	// timestamp returned by GitHub in this batch before any workflow/conclusion filtering.
	OldestFetchedCreatedAt *time.Time
	// OldestFetchedRunID, when set, is populated with the smallest run database ID
	// returned by GitHub in this batch before any filtering (0 when empty).
	OldestFetchedRunID *int64
	ProcessedCount     int  // number of runs already processed (for progress display)
	TargetCount        int  // target number of runs to fetch (for progress display)
	Verbose            bool // enable verbose logging
	CachedJSONLCache   *cachedLogsJSONLCache
	CachedJSONLWriter  *cachedLogsJSONLWriter
	remoteWorkflowIDs  func() (map[int64]struct{}, error)
}

// listWorkflowRunsWithPagination fetches workflow runs from GitHub Actions using the GitHub CLI.
//
// This function retrieves workflow runs with pagination support and applies various filters
// as specified in the ListWorkflowRunsOptions.
//
// Returns:
//   - []WorkflowRun: filtered list of workflow runs
//   - int: total number of runs fetched from API before agentic workflow filtering
//   - error: any error that occurred
//
// The totalFetched count is critical for pagination - it indicates whether more data is available
// from GitHub, whereas the filtered runs count may be much smaller after filtering for agentic workflows.
//
// The limit parameter specifies the batch size for the GitHub API call (how many runs to fetch in this request),
// not the total number of matching runs the user wants to find.
//
// The processedCount and targetCount parameters are used to display progress in the spinner message.
func listWorkflowRunsWithPagination(opts ListWorkflowRunsOptions) ([]WorkflowRun, int, error) { //nolint:largefunc // Existing run listing keeps pagination, error classification, and filtering together.
	logsGitHubAPILog.Printf("Listing workflow runs: workflow=%s, limit=%d, startDate=%s, endDate=%s, ref=%s", opts.WorkflowName, opts.Limit, opts.StartDate, opts.EndDate, opts.Ref)
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	fields := "databaseId,number,url,status,conclusion,workflowName,createdAt,startedAt,updatedAt,event,headBranch,headSha,displayTitle,attempt"
	if opts.WorkflowName == "" && opts.RepoOverride != "" {
		fields += ",workflowDatabaseId"
	}
	args := []string{"run", "list", "--json", fields}

	// Add filters
	if opts.WorkflowName != "" {
		args = append(args, "--workflow", opts.WorkflowName)
	}
	if opts.Status != "" {
		args = append(args, "--status", opts.Status)
	}
	if opts.Limit > 0 {
		args = append(args, "--limit", strconv.Itoa(opts.Limit))
	}
	// Build a single --created filter that covers the full date range.
	// gh run list's --created flag is a single string (not a slice); passing it
	// multiple times only keeps the last value and silently drops earlier bounds.
	// buildCreatedFilter combines all bounds into one expression so that every
	// bound is honoured.
	if createdFilter := buildCreatedFilter(opts.StartDate, opts.EndDate, opts.BeforeDate); createdFilter != "" {
		args = append(args, "--created", createdFilter)
	}
	// Add ref filter (uses --branch flag which also works for tags)
	if opts.Ref != "" {
		args = append(args, "--branch", opts.Ref)
	}
	// Add repo filter
	if opts.RepoOverride != "" {
		args = append(args, "--repo", opts.RepoOverride)
	}
	request := cachedWorkflowRunsRequest{
		Host:       normalizedGitHubAPIHost(logsRateLimitHost(opts.RepoOverride)),
		Repository: workflowRunListRepository(opts.RepoOverride),
		Args:       append([]string(nil), args...),
	}

	var output []byte
	cached, cacheHit := opts.CachedJSONLCache.lookupWorkflowRuns(request)
	if cacheHit {
		output = append([]byte(nil), cached...)
		logsGitHubAPILog.Printf("Using cached workflow runs payload: repository=%s", request.Repository)
	} else {
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Executing: gh "+strings.Join(args, " ")))
		}

		spinnerMsg := workflowRunsSpinnerMessage(opts)
		spinner := console.NewSpinner(spinnerMsg)
		if !opts.Verbose {
			spinner.Start()
		}

		cmd := ghcli.ExecGHContext(opts.Context, args...)
		// Keep stderr out of the JSON payload: gh warnings would otherwise break
		// json.Unmarshal and be persisted into the workflow-run cache.
		commandStdout, commandStderr, err := runCommandSeparateStreams(cmd)
		output = commandStdout
		if !opts.Verbose {
			spinner.Stop()
		}

		if err != nil {
			output = combineDiagnostics(commandStdout, commandStderr)
			var exitCode int
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitCode()
				logsGitHubAPILog.Printf("gh run list command failed with exit code %d. Command: gh %v", exitCode, args)
				logsGitHubAPILog.Printf("combined output: %s", string(output))
			} else {
				logsGitHubAPILog.Printf("gh run list command failed (not ExitError): %v. Command: gh %v", err, args)
			}

			if ctxErr := opts.Context.Err(); ctxErr != nil {
				logsGitHubAPILog.Printf("gh run list interrupted by context: %v", ctxErr)
				return nil, 0, ctxErr
			}

			errMsg := err.Error()
			outputMsg := string(output)
			combinedMsg := errMsg + " " + outputMsg
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatVerboseMessage(outputMsg))
			}
			combinedMsgLower := strings.ToLower(combinedMsg)
			if strings.Contains(combinedMsgLower, "invalid field") ||
				strings.Contains(combinedMsgLower, "unknown field") ||
				strings.Contains(combinedMsgLower, "unknown json field") ||
				strings.Contains(combinedMsgLower, "unknown json") ||
				strings.Contains(combinedMsgLower, "field not found") ||
				strings.Contains(combinedMsgLower, "no such field") {
				return nil, 0, fmt.Errorf("invalid field in JSON query (exit code %d): %s", exitCode, string(output))
			}
			if isPermissionErrorStr(combinedMsg) {
				return nil, 0, errors.New("GitHub CLI authentication required. Run 'gh auth login' first")
			}
			if len(output) > 0 {
				return nil, 0, fmt.Errorf("failed to list workflow runs (exit code %d): %s", exitCode, string(output))
			}
			return nil, 0, fmt.Errorf("failed to list workflow runs (exit code %d): %w", exitCode, err)
		}
	}

	var runs []WorkflowRun
	if err := json.Unmarshal(output, &runs); err != nil {
		return nil, 0, fmt.Errorf("failed to parse workflow runs: %w", err)
	}
	if !cacheHit {
		if err := opts.CachedJSONLWriter.AppendWorkflowRuns(request, output); err != nil {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(err.Error()))
		}
	}

	applyWorkflowRunListRepository(runs, opts.RepoOverride)

	// Store the total count fetched from API before filtering
	totalFetched := len(runs)
	if opts.OldestFetchedCreatedAt != nil {
		var oldest time.Time
		for _, run := range runs {
			oldest = run.CreatedAt
		}
		*opts.OldestFetchedCreatedAt = oldest
	}
	if opts.OldestFetchedRunID != nil {
		var oldestID int64
		for _, run := range runs {
			if oldestID == 0 || (run.DatabaseID > 0 && run.DatabaseID < oldestID) {
				oldestID = run.DatabaseID
			}
		}
		*opts.OldestFetchedRunID = oldestID
	}

	agenticRuns := runs
	if opts.WorkflowName == "" && len(runs) > 0 {
		var err error
		agenticRuns, err = filterAgenticWorkflowRuns(runs, opts)
		if err != nil {
			return nil, 0, err
		}
	}

	// Apply run ID filtering if specified
	if opts.BeforeRunID > 0 || opts.AfterRunID > 0 {
		var filteredRuns []WorkflowRun
		for _, run := range agenticRuns {
			// Apply before-run-id filter (exclusive)
			if opts.BeforeRunID > 0 && run.DatabaseID >= opts.BeforeRunID {
				continue
			}

			// Apply after-run-id filter (exclusive)
			if opts.AfterRunID > 0 && run.DatabaseID <= opts.AfterRunID {
				continue
			}
			filteredRuns = append(filteredRuns, run)
		}
		agenticRuns = filteredRuns
	}

	agenticRuns = filterIgnoredWorkflowRuns(agenticRuns, opts.IgnoreWorkflowRuns)

	// Ordinary log collection excludes runs that never dispatched an agentic job.
	// Historical detector replay opts in so it can count these as exclusions.
	if !opts.IncludeNonDispatchedRuns {
		filtered := agenticRuns[:0]
		for _, run := range agenticRuns {
			if isNonDispatchedConclusion(run.Conclusion) || run.Conclusion == "cancelled" {
				continue
			}
			filtered = append(filtered, run)
		}
		agenticRuns = filtered
	}

	return agenticRuns, totalFetched, nil
}

func filterAgenticWorkflowRuns(runs []WorkflowRun, opts ListWorkflowRunsOptions) ([]WorkflowRun, error) {
	if opts.RepoOverride != "" {
		var ids map[int64]struct{}
		var err error
		if opts.remoteWorkflowIDs != nil {
			ids, err = opts.remoteWorkflowIDs()
		} else {
			ids, err = fetchLogsAgenticWorkflowIDs(opts.Context, opts.RepoOverride, opts.Verbose)
		}
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(runs, func(run WorkflowRun) bool {
			_, ok := ids[run.WorkflowDatabaseID]
			return !ok
		}), nil
	}
	names, err := getAgenticWorkflowNames(opts.Verbose)
	if err != nil {
		return nil, fmt.Errorf("failed to get agentic workflow names: %w", err)
	}
	return slices.DeleteFunc(runs, func(run WorkflowRun) bool {
		return !slices.Contains(names, run.WorkflowName)
	}), nil
}

func fetchLogsAgenticWorkflowIDs(ctx context.Context, repo string, verbose bool) (map[int64]struct{}, error) {
	workflows, err := fetchGitHubWorkflowsFiltered(ctx, repo, verbose, true)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, fmt.Errorf("failed to discover agentic workflows in %s: %w", repo, err)
	}
	ids := make(map[int64]struct{}, len(workflows))
	for _, workflow := range workflows {
		ids[workflow.ID] = struct{}{}
	}
	return ids, nil
}

func filterIgnoredWorkflowRuns(runs []WorkflowRun, ignoredRunIDs []int64) []WorkflowRun {
	if len(ignoredRunIDs) == 0 {
		return runs
	}
	filtered := make([]WorkflowRun, 0, len(runs))
	for _, run := range runs {
		if !slices.Contains(ignoredRunIDs, run.DatabaseID) {
			filtered = append(filtered, run)
		}
	}
	return filtered
}

func applyWorkflowRunListRepository(runs []WorkflowRun, repoOverride string) {
	if len(runs) == 0 {
		return
	}
	repository := workflowRunListRepository(repoOverride)
	if repository == "" {
		return
	}
	for i := range runs {
		if runs[i].Repository == "" {
			runs[i].Repository = repository
		}
	}
}

func workflowRunListRepository(repoOverride string) string {
	if repoOverride != "" {
		parts := strings.Split(repoOverride, "/")
		if len(parts) >= 2 {
			return strings.Join(parts[len(parts)-2:], "/")
		}
		return repoOverride
	}
	repository, err := GetCurrentRepoSlug()
	if err != nil {
		logsGitHubAPILog.Printf("Unable to determine current repository for workflow run list: %v", err)
		return ""
	}
	return repository
}

func workflowRunsSpinnerMessage(opts ListWorkflowRunsOptions) string {
	if opts.TargetCount > 0 {
		return fmt.Sprintf("Fetching workflow runs from GitHub... (%d / %d)", opts.ProcessedCount, opts.TargetCount)
	}
	return "Fetching workflow runs from GitHub..."
}
