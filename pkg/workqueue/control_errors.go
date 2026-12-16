//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

// controlErrorExplanations are the operator explanations of queue control
// failure codes, shown in step summaries and diagnostics.
var controlErrorExplanations = map[string]string{
	"request_invalid":                            "The queue request or one of its operations is malformed. Inspect the staged intent and the compiled policy environment; replay rejects requests outside the closed v6 shapes. A ledger written before fairness_key and per_account_limit were removed must be reset (work-queue reference, Version 5 ledgers with fairness_key).",
	"unauthorized_operation":                     "This job's queue role cannot publish the requested operation. Check the workflow's tools.work-queue role; dispatchers claim Work, workers settle only their own bound Claims.",
	"actor_unauthorized":                         "The publishing job belongs to another repository than the queue. Queue writes come only from workflows of the queue's own repository.",
	"unsupported_protocol":                       "The queue ledger is not protocol v6. A v3 or settled v5 ledger is converted by the next dispatcher, producer or maintenance run. Drain active v5 Claims and Dispatches with v5 workers or maintenance first; a v4 ledger must be archived and its branch deleted.",
	"ledger_invalid":                             "The queue ledger failed validation. Inspect the work-queue branch history; do not delete the queue.",
	"checkpoint_invalid":                         "The queue checkpoint failed validation. Inspect the work-queue branch history and restore the prior content from Git; do not delete the queue. A checkpoint written before fairness_key was removed cannot be restored; reset the queue instead (work-queue reference, Version 5 ledgers with fairness_key).",
	"cas_exhausted":                              "The queue branch changed on every publication attempt. Concurrent writers are active; the next run re-plans against the new head.",
	"ledger_limit":                               "The ledger reached its byte bound. Run agentics-maintenance to checkpoint the queue.",
	"repository_unavailable":                     "The queue repository could not be read with the selected token. Check the token's contents permission on this repository.",
	"policy_missing":                             "The compiled work queue policy environment is missing. Recompile the workflow so GH_AW_WORK_QUEUE_POLICY is emitted.",
	"policy_invalid":                             "The compiled work queue policy environment is invalid. Fix .github/workflows/aw.json work_queue settings and recompile.",
	"pool_invalid":                               "The requested pool is not configured. Declare it in .github/workflows/aw.json work_queue.pools and recompile.",
	"work_queue_profile_not_approved":            "The requested worker profile is not configured for the pool. Mark the worker workflow with tools.work-queue.worker: true and recompile.",
	"work_queue_pending_limit":                   "The pool already holds its configured pending_limit of available and claimed Work. Let workers drain the pool or raise work_queue.pending_limit in aw.json.",
	"work_queue_graph_limit":                     "The submission exceeds the bounded number of Work nodes per request. Split the graph into smaller submissions.",
	"work_queue_intent_invalid":                  "A staged queue intent is malformed. Inspect the work_queue_* tool calls of the agent run.",
	"work_queue_plan_intent_batch_invalid":       "The staged plan is incomplete or mixed with other intents. Stage exactly one submit and one dispatch_next from the plan.",
	"work_queue_dispatch_budget_exceeded":        "The dispatch request exceeds this run's dispatch budget. Lower max_dispatches or raise safe-outputs.dispatch-workflow.max.",
	"work_queue_dispatcher_intents_missing":      "The dispatcher staged no queue intents. Inspect the preparation step and tool-denial logs.",
	"work_queue_control_claim_not_authorized":    "The worker has no open Claim bound to this run, so it cannot submit child Work.",
	"work_queue_worker_dispatch_unsupported":     "Workers cannot claim Work; only dispatcher workflows publish dispatch_next.",
	"work_queue_worker_submit_disabled":          "This worker cannot submit child Work because tools.work-queue.allow-submit is false.",
	"work_queue_dispatch_ref_missing":            "No dispatch ref is configured. Set safe-outputs.dispatch-workflow target-ref or run the dispatcher on a branch.",
	"work_queue_worker_not_allowlisted":          "No worker profile of the pool is in this dispatcher's compiled safe-outputs.dispatch-workflow allowlist. Add the worker to dispatch-workflow workflows and recompile; other profiles are never claimed or launched.",
	"work_queue_launch_unverified":               "This run is not the exact worker run its dispatcher recorded launching (run, workflow, event or revision differ, or no launch is recorded yet). It neither binds the Dispatch nor receives its Claims; maintenance releases an unbound Dispatch.",
	"external_admission_unverified":              "An external dependency, subject or backing Issue could not be identified. Check the reference and the dependency read credentials.",
	"work_missing":                               "The request references Work that is not in the queue.",
	"ownership_conflict":                         "The Work is no longer available; another dispatch claimed or settled it first.",
	"dispatch_state_conflict":                    "The Dispatch already advanced past this transition.",
	"run_binding_conflict":                       "The Dispatch is bound to another run. Only the bound run may settle its Claims.",
	"claim_scope_invalid":                        "The operation is outside the bound run's Claim scope.",
	"resource_limit":                             "The queue operation exceeded a bounded protocol limit. Reduce the batch or payload size.",
	"assignment_limit":                           "The Work payload plus predecessor effects cannot fit one worker assignment. Reduce the payload or the number of predecessors.",
	"dependency_invalid":                         "A Work dependency is invalid: predecessors must already exist in the same graph and pool.",
	"dependency_cycle":                           "The submitted Work graph contains a cycle.",
	"graph_invalid":                              "The submitted graph is invalid: node keys must be unique and a graph stays in one pool.",
	"resource_invalid":                           "A GitHub resource reference is not fully identified.",
	"issue_binding_conflict":                     "The approval Issue already has a successor.",
	"tracker_binding_conflict":                   "The tracker already belongs to other Work.",
	"work_identity_invalid":                      "The Work identity does not match its graph_id and node_key.",
	"work_invalid":                               "The Work payload or replacement reference is invalid.",
	"staged_queue_intents_invalid":               "The staged queue intents could not be read. Inspect the work_queue_* tool calls of the agent run.",
	"queue_control_github_access_denied":         "GitHub denied the queue API request (HTTP 403). Inspect the rate-limit and SSO diagnostics before changing token permissions.",
	"queue_control_github_authentication_failed": "GitHub rejected the credential (HTTP 401). Check that the selected token is present and valid; never print the token.",
	"queue_control_github_not_found":             "GitHub could not find the requested queue resource (HTTP 404). Check the repository and the selected token's access.",
	"queue_control_github_rate_limited":          "GitHub rate-limited the queue request. The next scheduled run retries against the current ledger.",
	"queue_control_github_api_unavailable":       "GitHub returned a server error. The next run re-reads the ledger before retrying.",
	"queue_control_github_transport_failed":      "The GitHub client failed before receiving an HTTP response. The next run re-reads the ledger before retrying.",
	"queue_control_github_request_rejected":      "GitHub rejected the queue API request (HTTP 422). Verify the worker workflow, ref and input schema.",
	"queue_control_dispatch_ref_missing":         "GitHub could not find the dispatch ref. Check safe-outputs.dispatch-workflow target-ref.",
	"queue_control_dispatch_inputs_mismatch":     "The worker workflow does not accept the work_queue_assignment input. Recompile and publish the worker.",
	"queue_control_dispatch_trigger_missing":     "The worker workflow has no workflow_dispatch trigger. Recompile and publish the queue worker.",
}

// ControlErrorExplanation explains a control error code.
func ControlErrorExplanation(code string) string {
	if explanation, ok := controlErrorExplanations[code]; ok {
		return explanation
	}
	return "The queue control failed for an unclassified reason. Inspect the ledger with DEBUG=workqueue:*; raw exception details are withheld to protect credentials and task data."
}

var gitHubRequestIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{1,16}(?::[0-9a-f]{1,16}){4}$`)

// GitHubRequestID is the validated x-github-request-id of an API error, or "".
func GitHubRequestID(err error) string {
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.Headers == nil {
		return ""
	}
	id := httpErr.Headers.Get("X-GitHub-Request-Id")
	if len(id) > 84 || strings.ContainsAny(id, " \t\r\n") || !gitHubRequestIDPattern.MatchString(id) {
		return ""
	}
	return id
}

// ControlErrorCode classifies a queue control failure.
func ControlErrorCode(err error) string {
	if code := ErrorCode(err); code != "" {
		if _, ok := controlErrorExplanations[code]; ok {
			return code
		}
	}
	var script *ScriptError
	if errors.As(err, &script) {
		if _, ok := controlErrorExplanations[script.Message]; ok {
			return script.Message
		}
	}
	if _, ok := controlErrorExplanations[err.Error()]; ok {
		return err.Error()
	}
	var graphQL *GraphQLError
	if errors.As(err, &graphQL) {
		for _, item := range graphQL.Errors {
			if len(graphQL.Errors) > 50 {
				break
			}
			if item.Type == "RATE_LIMITED" {
				return "queue_control_github_rate_limited"
			}
		}
	}
	var transport *TransportError
	if errors.As(err, &transport) {
		return "queue_control_github_transport_failed"
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		return "queue_control_authority_or_publication_failed"
	}
	status, message := httpErr.Status, httpErr.Message
	if len(message) > 8192 {
		message = ""
	}
	if status == http.StatusUnauthorized {
		return "queue_control_github_authentication_failed"
	}
	if status == http.StatusForbidden {
		notAccessible := message == "Resource not accessible by integration" || message == "Resource not accessible by personal access token"
		remaining, limited := controlHeaderInteger(httpErr.Headers.Get("X-RateLimit-Remaining"))
		rateLimited := limited && remaining == 0 && !notAccessible
		_, retryAfter := controlHeaderInteger(httpErr.Headers.Get("Retry-After"))
		if rateLimited || retryAfter || strings.HasPrefix(message, "API rate limit exceeded") ||
			strings.HasPrefix(message, "You have exceeded a secondary rate limit") || strings.HasPrefix(message, "You have triggered an abuse detection mechanism") {
			return "queue_control_github_rate_limited"
		}
		return "queue_control_github_access_denied"
	}
	switch {
	case status == http.StatusNotFound:
		return "queue_control_github_not_found"
	case status == http.StatusTooManyRequests:
		return "queue_control_github_rate_limited"
	case status >= 500 && status <= 599:
		return "queue_control_github_api_unavailable"
	case status == http.StatusUnprocessableEntity:
		switch {
		case strings.HasPrefix(message, "No ref found for:"):
			return "queue_control_dispatch_ref_missing"
		case strings.HasPrefix(message, "Unexpected inputs provided:"):
			return "queue_control_dispatch_inputs_mismatch"
		case message == "Workflow does not have 'workflow_dispatch' trigger":
			return "queue_control_dispatch_trigger_missing"
		}
		return "queue_control_github_request_rejected"
	}
	return "queue_control_authority_or_publication_failed"
}

// logFailure records a classified failure: counts and flags only, never raw
// error text, which may carry request bodies or credentials.
func logFailure(log *logger.Logger, event string, err error) {
	code := ControlErrorCode(err)
	status := HTTPStatus(err)
	requestID := ""
	if status != 0 {
		requestID = " GitHub request ID: " + cmp.Or(GitHubRequestID(err), "unknown") + "."
	}
	log.Printf("%s failed=true http_status=%d %s=true -- %s%s", event, status, code, ControlErrorExplanation(code), requestID)
}

var controlHeaderIntegerPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,15})$`)

// controlHeaderInteger parses a rate-limit header as a nonnegative safe integer.
func controlHeaderInteger(value string) (int64, bool) {
	if !controlHeaderIntegerPattern.MatchString(value) {
		return 0, false
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	return parsed, err == nil && parsed <= maxSafeInteger
}
