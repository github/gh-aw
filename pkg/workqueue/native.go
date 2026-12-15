//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
)

var nativeLog = logger.New("workqueue:native")

// LaunchUnverified is the code of a run that is not the dispatcher's recorded launch.
const LaunchUnverified = "work_queue_launch_unverified"

var (
	launchRevisionPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	nativeIDPattern       = regexp.MustCompile(`^[1-9][0-9]*$`)
	// launchReadRetryDelays wait before re-reading a just-created run the Actions API does not show yet.
	launchReadRetryDelays = []time.Duration{time.Second, 2 * time.Second}
	// launchSleep waits between launch read-backs (tests substitute a no-op).
	launchSleep = func(ctx context.Context, delay time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
)

// NativeID returns a lossless positive canonical integer identity as a string.
func NativeID(value any, name string) (string, error) {
	switch value := value.(type) {
	case json.Number:
		if nativeIDPattern.MatchString(string(value)) && len(value) <= 16 {
			if parsed, err := value.Int64(); err == nil && parsed <= maxSafeInteger {
				return string(value), nil
			}
		}
	case string:
		if len(value) <= 256 && nativeIDPattern.MatchString(value) {
			return value, nil
		}
	}
	return "", typeError(name + " must be a lossless positive canonical integer")
}

// QueueDestination is the repository, worker workflow and ref of a launch.
type QueueDestination struct {
	Owner, Repo, Workflow, Ref string
}

// PostQueueDispatch posts one worker launch as workflow_dispatch at ref, asking
// GitHub to return the created run. It never retries.
func PostQueueDispatch(ctx context.Context, client GitHub, destination QueueDestination, inputs map[string]string) (map[string]any, error) {
	if destination.Ref == "" {
		return nil, plainError("work_queue_dispatch_ref_missing")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	route := "/repos/" + url.PathEscape(destination.Owner) + "/" + url.PathEscape(destination.Repo) + "/actions/workflows/" + url.PathEscape(path.Base(destination.Workflow)) + "/dispatches"
	nativeLog.Printf("dispatch.post.start named_ref=%t input_count=%d", strings.HasPrefix(destination.Ref, "refs/"), len(inputs))
	response := map[string]any{}
	if _, err := RESTJSON(ctx, client, http.MethodPost, route, map[string]any{"ref": destination.Ref, "inputs": inputs, "return_run_details": true}, &response, "X-GitHub-Api-Version", APIVersion); err != nil {
		logFailure(nativeLog, "dispatch.post.failed", err)
		return nil, err
	}
	nativeLog.Printf("dispatch.post.accepted")
	return response, nil
}

// ReadWorkflowRun reads one workflow run of owner/repo.
func ReadWorkflowRun(ctx context.Context, client GitHub, owner, repo, runID string) (map[string]any, error) {
	id, err := NativeID(runID, "workflow run ID")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	run := map[string]any{}
	_, err = RESTJSON(ctx, client, http.MethodGet, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/actions/runs/"+id, nil, &run, "X-GitHub-Api-Version", APIVersion)
	return run, err
}

// LaunchExpectation is the provenance a launched run must match; an empty
// Revision accepts any full commit revision.
type LaunchExpectation struct {
	Owner, Repo, RunID, Workflow, Revision string
}

// VerifyLaunchedRun checks a run against launch provenance and returns its head
// revision: the exact run, in this repository, of the workflow, started by
// workflow_dispatch at a full commit revision.
func VerifyLaunchedRun(run map[string]any, expected LaunchExpectation) (string, error) {
	mismatch := func(field string) error {
		nativeLog.Printf("launch.provenance.mismatch %s_mismatch=true", field)
		return queueError(LaunchUnverified, "the workflow run's %s does not match the dispatcher's launch", field)
	}
	if run == nil || jsIDString(run["id"]) != expected.RunID {
		return "", mismatch("identity")
	}
	repository, _ := run["repository"].(map[string]any)
	fullName, ok := repository["full_name"].(string)
	if !ok || !strings.EqualFold(fullName, expected.Owner+"/"+expected.Repo) {
		return "", mismatch("repository")
	}
	workflow, ok := run["path"].(string)
	if !ok || strings.Split(workflow, "@")[0] != expected.Workflow {
		return "", mismatch("workflow")
	}
	if run["event"] != "workflow_dispatch" {
		return "", mismatch("event")
	}
	head, ok := run["head_sha"].(string)
	if !ok || !launchRevisionPattern.MatchString(head) || (expected.Revision != "" && head != expected.Revision) {
		return "", mismatch("revision")
	}
	return head, nil
}

// jsIDString renders a JSON identity as JavaScript String(value) does.
func jsIDString(value any) string {
	switch value := value.(type) {
	case json.Number:
		return value.String()
	case string:
		return value
	}
	return ""
}

// LaunchEvidence is the verified run of an accepted launch.
type LaunchEvidence struct {
	RunID    string
	Revision string
}

// LaunchedRunEvidence reads back the run an accepted POST reported creating and
// verifies it. Only a 404 on that run's own read is retried, after each of
// launchReadRetryDelays.
func LaunchedRunEvidence(ctx context.Context, client GitHub, destination QueueDestination, response map[string]any) (LaunchEvidence, error) {
	runID, err := NativeID(response["workflow_run_id"], "workflow_run_id")
	if err != nil {
		return LaunchEvidence{}, queueError(LaunchUnverified, "the launch response did not identify the created run")
	}
	var run map[string]any
	for retry := 0; ; retry++ {
		run, err = ReadWorkflowRun(ctx, client, destination.Owner, destination.Repo, runID)
		if err == nil {
			break
		}
		if HTTPStatus(err) != http.StatusNotFound || retry >= len(launchReadRetryDelays) {
			logFailure(nativeLog, "launch.run.read_failed", err)
			return LaunchEvidence{}, queueError(LaunchUnverified, "the launched run could not be read back")
		}
		nativeLog.Printf("launch.run.read_retry http_status=404 retry=%d delay_ms=%d", retry+1, launchReadRetryDelays[retry].Milliseconds())
		launchSleep(ctx, launchReadRetryDelays[retry])
	}
	revision, err := VerifyLaunchedRun(run, LaunchExpectation{Owner: destination.Owner, Repo: destination.Repo, RunID: runID, Workflow: destination.Workflow})
	if err != nil {
		return LaunchEvidence{}, err
	}
	return LaunchEvidence{RunID: runID, Revision: revision}, nil
}

// LaunchFailureReason is the receipt reason of a failed launch.
func LaunchFailureReason(err error) string {
	if ErrorCode(err) == LaunchUnverified {
		return "unverified"
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		switch {
		case httpErr.Status >= 400 && httpErr.Status < 500:
			return "http_4xx"
		case httpErr.Status >= 500 && httpErr.Status < 600:
			return "http_5xx"
		}
	}
	return "transport"
}
