package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/github/gh-aw/pkg/workqueue"
	"go.yaml.in/yaml/v3"
)

// HealthWorkQueue reports current ledger evidence separately from sampled Actions runs.
type HealthWorkQueue struct {
	Status    string                `json:"status"`
	Workflows []string              `json:"workflows,omitempty"`
	Warnings  []string              `json:"warnings,omitempty"`
	Stats     *workQueueStatsReport `json:"stats,omitempty"`
}

var healthReadWorkQueue = func(ctx context.Context, branch workqueue.Branch) (workqueue.Snapshot, error) {
	return branch.Read(ctx)
}

func (report *HealthWorkQueue) warn(err error) {
	report.Warnings = append(report.Warnings, err.Error())
	healthLog.Printf("Work-queue health unavailable: %v", err)
}

func healthWorkQueueAccessError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timeout: request timed out; retry when the GitHub host is reachable")
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("canceled: request canceled; retry the health command")
	}
	if errors.Is(err, errHealthAPIBudget) {
		return errors.New("request_budget: health API request budget exhausted; narrow the health sample and retry")
	}
	if errors.Is(err, errLogsAPIRateLimitReached) {
		return errors.New("rate_limit: GitHub API quota exhausted; retry after the quota resets")
	}
	var response *api.HTTPError
	if errors.As(err, &response) {
		switch response.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
			return errors.New("access_unavailable: verify GitHub authentication and repository read access")
		case http.StatusTooManyRequests:
			return errors.New("rate_limit: GitHub API quota exhausted; retry after the quota resets")
		}
	}
	return errors.New("read_unavailable: verify GitHub authentication, repository read access, and host connectivity, then retry")
}

func healthWorkQueueAPIWarning(collection *HealthCollection, err error) error {
	safe := healthWorkQueueAccessError(err)
	if collection.stopped && collection.Reason == "rate_limit" {
		safe = healthWorkQueueAccessError(errLogsAPIRateLimitReached)
	}
	// healthAPI can also copy command output into the enclosing collection warning.
	if collection.Warning != "" && collection.stopped && collection.Reason != "time_budget" {
		collection.Warning = safe.Error()
	}
	return safe
}

func collectHealthWorkQueue(collection *HealthCollection) {
	if len(collection.workflows) == 0 {
		return
	}
	report := &HealthWorkQueue{Status: "unavailable"}
	collection.WorkQueue = report
	if collection.stopped {
		report.warn(errors.New("work-queue detection not completed: health API collection stopped"))
		return
	}
	out, err := healthAPI(collection, healthRepositoryEndpoint(collection.repoOverride))
	if err != nil {
		report.warn(fmt.Errorf("cannot resolve work-queue repository: %w", healthWorkQueueAPIWarning(collection, err)))
		return
	}
	var repository struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(out, &repository); err != nil || repository.FullName == "" || repository.DefaultBranch == "" {
		report.warn(errors.New("cannot resolve work-queue repository: missing or invalid repository metadata"))
		return
	}
	enableHealthLocalGit(WorkflowRun{Repository: repository.FullName}, collection)
	detectHealthWorkQueueWorkflows(repository.DefaultBranch, collection, report)
	if len(report.Workflows) == 0 {
		if len(report.Warnings) == 0 {
			collection.WorkQueue = nil
		}
		return
	}
	stats, err := readHealthWorkQueueStats(repository.FullName, collection)
	if err != nil {
		report.warn(err)
		return
	}
	report.Stats = stats
	report.Status = "observed"
	if failed := stats.ClaimCancellationReasons["worker_failed"]; failed > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("work-queue recorded %d failed worker Claim(s); counts reflect ledger history, not the sampled Actions runs", failed))
		report.Status = "attention_required"
	}
	if exhausted := stats.WorkCancellationReasons["attempts_exhausted"]; exhausted > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("work-queue cancelled %d Work after exhausting worker attempts", exhausted))
		report.Status = "attention_required"
	}
}

func detectHealthWorkQueueWorkflows(ref string, collection *HealthCollection, report *HealthWorkQueue) {
	for _, entry := range collection.workflows {
		content, err := healthWorkQueueWorkflowContent(entry.Path, ref, collection)
		if err != nil {
			report.warn(fmt.Errorf("cannot detect work-queue usage in %s: %w", entry.Path, healthWorkQueueAPIWarning(collection, err)))
			if collection.stopped {
				break
			}
			continue
		}
		enabled, err := healthWorkflowUsesWorkQueue(content)
		if err != nil {
			report.warn(fmt.Errorf("cannot detect work-queue usage in %s: invalid workflow YAML", entry.Path))
			continue
		}
		if enabled {
			report.Workflows = append(report.Workflows, entry.Path)
		}
	}
}

func readHealthWorkQueueStats(repository string, collection *HealthCollection) (*workQueueStatsReport, error) {
	if err := checkHealthTimeBudget(collection); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(collection.context(), 30*time.Second)
	defer cancel()
	branch := workqueue.Branch{Remote: repository, Name: protocol.DefaultBranch, Host: collection.Host}
	snapshot, err := healthReadWorkQueue(ctx, branch)
	if budgetErr := checkHealthTimeBudget(collection); budgetErr != nil {
		return nil, budgetErr
	}
	if err != nil {
		var protocolErr *protocol.ProtocolError
		if errors.As(err, &protocolErr) {
			switch protocolErr.Code {
			case "git_transport_failed", "repository_unavailable", "queue_missing":
				return nil, fmt.Errorf("cannot read work-queue ledger: %w", healthWorkQueueAccessError(err))
			default:
				return nil, fmt.Errorf("cannot read work-queue ledger: %w", currentWorkQueueDiagnosticError("read", protocolErr))
			}
		}
		return nil, fmt.Errorf("cannot read work-queue ledger: %w", healthWorkQueueAccessError(err))
	}
	state := snapshot.State
	if snapshot.Head == "" || state.Tip == "" {
		return nil, errors.New("work-queue ledger is empty; the first dispatcher run creates it")
	}
	if !strings.EqualFold(state.Repository, repository) {
		return nil, errors.New("work-queue ledger repository differs from the health target")
	}
	stats := workQueueStats(state, branch.Name)
	return &stats, nil
}

func healthWorkQueueWorkflowContent(workflowPath, ref string, collection *HealthCollection) ([]byte, error) {
	sha, err := healthWorkflowFileSHA(workflowPath, ref, collection)
	if err != nil {
		return nil, err
	}
	if cached, checked := collection.lockSnapshots[sha]; checked && cached.content != nil {
		return cached.content, nil
	}
	if collection.localGit != nil {
		content, err := collection.localGit.blob(sha)
		if err == nil {
			collection.LocalRevisionReads++
			cacheHealthLockSnapshot(sha, content, nil, collection)
			return content, nil
		}
		healthLog.Printf("Local work-queue workflow blob unavailable: %v; using GitHub API", err)
	}
	endpoint := path.Join(healthRepositoryEndpoint(collection.repoOverride), "git/blobs", sha)
	content, err := healthAPI(collection, endpoint, "--jq", ".content | @base64d")
	collection.RevisionLookups++
	if err == nil {
		cacheHealthLockSnapshot(sha, content, nil, collection)
	}
	return content, err
}

func healthWorkflowUsesWorkQueue(content []byte) (bool, error) {
	// The compiler emits this marker in YAML env as well as engine run-script
	// configuration. Inspect only env: prompt examples in run scripts are not usage.
	type environment struct {
		Env map[string]string `yaml:"env"`
	}
	var definition struct {
		Env  map[string]string `yaml:"env"`
		Jobs map[string]struct {
			Env   map[string]string `yaml:"env"`
			Steps []environment     `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(content, &definition); err != nil {
		return false, err
	}
	enabled := func(env environment) bool { return env.Env["GH_AW_WORK_QUEUE_ENABLED"] == "true" }
	if enabled(environment{Env: definition.Env}) {
		return true, nil
	}
	for _, job := range definition.Jobs {
		if enabled(environment{Env: job.Env}) {
			return true, nil
		}
		if slices.ContainsFunc(job.Steps, enabled) {
			return true, nil
		}
	}
	return false, nil
}

func renderHealthWorkQueue(w io.Writer, report *HealthWorkQueue) error {
	if report == nil {
		return nil
	}
	if _, err := fmt.Fprintf(w, "\n[health_work_queue] status=%s workflows=%d; current ledger, independent of run time window\n",
		report.Status, len(report.Workflows)); err != nil {
		return err
	}
	if report.Stats != nil {
		if _, err := fmt.Fprintln(w, workQueueStatsText(*report.Stats)); err != nil {
			return err
		}
	}
	for _, warning := range report.Warnings {
		if _, err := fmt.Fprintf(w, "Warning: %s\n", escapeWorkQueueDisplay(warning)); err != nil {
			return err
		}
	}
	return nil
}
