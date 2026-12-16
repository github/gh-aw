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

// launchUnverified is the code of a run that is not the dispatcher's recorded launch.
const launchUnverified = "work_queue_launch_unverified"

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

// nativeID returns a lossless positive canonical integer identity as a string.
func nativeID(value any, name string) (string, error) {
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

// queueDestination is the repository, worker workflow and ref of a launch.
type queueDestination struct {
	Owner, Repo, Workflow, Ref string
}

// postQueueDispatch posts one worker launch as workflow_dispatch at ref, asking
// GitHub to return the created run. It never retries.
func postQueueDispatch(ctx context.Context, client gitHub, destination queueDestination, inputs map[string]string) (map[string]any, error) {
	if destination.Ref == "" {
		return nil, plainError("work_queue_dispatch_ref_missing")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	route := "/repos/" + url.PathEscape(destination.Owner) + "/" + url.PathEscape(destination.Repo) + "/actions/workflows/" + url.PathEscape(path.Base(destination.Workflow)) + "/dispatches"
	nativeLog.Printf("dispatch.post.start named_ref=%t input_count=%d", strings.HasPrefix(destination.Ref, "refs/"), len(inputs))
	response := map[string]any{}
	if _, err := restjson(ctx, client, http.MethodPost, route, map[string]any{"ref": destination.Ref, "inputs": inputs, "return_run_details": true}, &response, "X-GitHub-Api-Version", apiVersion); err != nil {
		logFailure(nativeLog, "dispatch.post.failed", err)
		return nil, err
	}
	nativeLog.Printf("dispatch.post.accepted")
	return response, nil
}

// readWorkflowRun reads one workflow run of owner/repo.
func readWorkflowRun(ctx context.Context, client gitHub, owner, repo, runID string) (map[string]any, error) {
	id, err := nativeID(runID, "workflow run ID")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	run := map[string]any{}
	_, err = restjson(ctx, client, http.MethodGet, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/actions/runs/"+id, nil, &run, "X-GitHub-Api-Version", apiVersion)
	return run, err
}

// launchExpectation is the provenance a launched run must match; an empty
// Revision accepts any full commit revision.
type launchExpectation struct {
	Owner, Repo, RunID, Workflow, Revision string
}

// verifyLaunchedRun checks a run against launch provenance and returns its head
// revision: the exact run, in this repository, of the workflow, started by
// workflow_dispatch at a full commit revision.
func verifyLaunchedRun(run map[string]any, expected launchExpectation) (string, error) {
	mismatch := func(field string) error {
		nativeLog.Printf("launch.provenance.mismatch %s_mismatch=true", field)
		return queueError(launchUnverified, "the workflow run's %s does not match the dispatcher's launch", field)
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

// launchEvidence is the verified run of an accepted launch.
type launchEvidence struct {
	RunID    string
	Revision string
}

// launchedRunEvidence reads back the run an accepted POST reported creating and
// verifies it. Only a 404 on that run's own read is retried, after each of
// launchReadRetryDelays.
func launchedRunEvidence(ctx context.Context, client gitHub, destination queueDestination, response map[string]any) (launchEvidence, error) {
	runID, err := nativeID(response["workflow_run_id"], "workflow_run_id")
	if err != nil {
		return launchEvidence{}, queueError(launchUnverified, "the launch response did not identify the created run")
	}
	var run map[string]any
	for retry := 0; ; retry++ {
		run, err = readWorkflowRun(ctx, client, destination.Owner, destination.Repo, runID)
		if err == nil {
			break
		}
		if httpStatus(err) != http.StatusNotFound || retry >= len(launchReadRetryDelays) {
			logFailure(nativeLog, "launch.run.read_failed", err)
			return launchEvidence{}, queueError(launchUnverified, "the launched run could not be read back")
		}
		nativeLog.Printf("launch.run.read_retry http_status=404 retry=%d delay_ms=%d", retry+1, launchReadRetryDelays[retry].Milliseconds())
		launchSleep(ctx, launchReadRetryDelays[retry])
	}
	revision, err := verifyLaunchedRun(run, launchExpectation{Owner: destination.Owner, Repo: destination.Repo, RunID: runID, Workflow: destination.Workflow})
	if err != nil {
		return launchEvidence{}, err
	}
	return launchEvidence{RunID: runID, Revision: revision}, nil
}

// launchFailureReason is the receipt reason of a failed launch.
func launchFailureReason(err error) string {
	if ErrorCode(err) == launchUnverified {
		return "unverified"
	}
	var httpErr *httpError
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
