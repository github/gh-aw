package cli

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	nativeRetryMaxAttempts       = 101
	nativeRetryMaxDecisions      = 1024
	nativeRetryMaxFailureClasses = 16
	nativeRetryMaxQuestions      = 400
)

// Keep these in sync with the producer's harness_retry_record.cjs allowlists.
var nativeRetryFailureClasses = strings.Fields(`
	cancelled runtime_guard watchdog unknown_error no_output content_filter
	model_endpoint_mismatch model_routing_failed invocation_cap_exceeded ai_credits_exhausted
	api_proxy_guard_rejected capi_quota_exceeded capi_server_error mcp_policy_blocked
	model_not_supported tool_call_id_schema_error incomplete_tool_call_stream http_400_response_error
	null_type_tool_call no_auth_info authentication_failed transient_error sdk_session_idle_timeout
	mcp_gateway_shutdown permission_denied capi_error_400 long_run_exit partial_execution
	copilot_model_verification overloaded_error rate_limit_error rate_limit_wait_exceeded max_turns
	no_deferred_marker invalid_model invalid_json_body connection_refused sandbox_runtime_crash
	cancelled_or_timed_out token_per_minute_rate_limit missing_api_key server_error
	unsupported_model_tools invalid_request startup_error agent_time_limit_exceeded
`)

var nativeRetryDecisionErrors = strings.Fields(`
	invalid_configuration sandbox_unavailable proxy_unavailable invalid_proxy_endpoint model_unavailable
	timeout evaluation_failed file_reference_failed sensitive_content_blocked
`)

type nativeRetryClock struct {
	ms        int64
	set, null bool
}

type nativeRetryAttempt struct {
	ordinal                    int
	exitCode                   int64
	hasExitCode                bool
	id, scope                  string
	started, finished, backoff nativeRetryClock
	strategy, outcome, reason  string
	failureClasses             string
}

func (attempt nativeRetryAttempt) fingerprint() nativeRetryAttempt {
	attempt.id = "" // The ordinal and normalized scope already identify the process.
	return attempt
}

type nativeRetryManifest struct {
	exitCode          int64
	children, parents []nativeRetryAttempt
}

func nativeRetryField(record map[string]any, snake, camel string) (any, bool) {
	if raw, present := record[snake]; present {
		return raw, true
	}
	raw, present := record[camel]
	return raw, present
}

func nativeRetryNumber(raw any) (float64, bool) {
	number, ok := raw.(json.Number)
	if !ok {
		return 0, false
	}
	// JSON.parse produces an infinity for an overflowing token. It is not a
	// decoding error, but its consumers will reject it as numeric evidence.
	value, _ := number.Float64()
	return value, true
}

func nativeRetrySafeInteger(raw any) (int64, bool) {
	number, numeric := nativeRetryNumber(raw)
	if !numeric || math.Trunc(number) != number || math.Abs(number) > nativeMaxSafeCount {
		return 0, false
	}
	return int64(number), true
}

func nativeRetryExactStartupID(id string) bool {
	suffix, ok := strings.CutPrefix(id, "startup:")
	ordinal, err := strconv.Atoi(suffix)
	return ok && err == nil && ordinal >= 1 && ordinal <= nativeRetryMaxAttempts && suffix == strconv.Itoa(ordinal)
}

func nativeRetryNormalizeAttempt(data map[string]any, layer string) (nativeRetryAttempt, bool) {
	var attempt nativeRetryAttempt
	ordinal, ok := nativeRetrySafeInteger(data["attempt"])
	if !ok || ordinal < 1 || ordinal > nativeRetryMaxAttempts {
		return attempt, false
	}
	attempt.ordinal = int(ordinal)

	rawExit, present := nativeRetryField(data, "exit_code", "exitCode")
	attempt.exitCode, attempt.hasExitCode = nativeRetrySafeInteger(rawExit)
	if !present || (rawExit != nil && !attempt.hasExitCode) {
		return attempt, false
	}
	rawClasses, _ := nativeRetryField(data, "failure_classes", "failureClasses")
	classes, ok := rawClasses.([]any)
	if !ok || len(classes) > nativeRetryMaxFailureClasses {
		return attempt, false
	}
	signature := make([]string, 0, len(classes))
	for _, raw := range classes {
		class := nativeString(raw)
		if !slices.Contains(nativeRetryFailureClasses, class) {
			return attempt, false
		}
		signature = append(signature, class)
	}
	slices.Sort(signature)
	attempt.failureClasses = strings.Join(slices.Compact(signature), ",")

	if raw, present := nativeRetryField(data, "startup_attempt_id", "startupAttemptId"); present {
		attempt.scope = nativeString(raw)
		if layer != "harness" || !nativeRetryExactStartupID(attempt.scope) {
			return attempt, false
		}
	}
	if raw, present := nativeRetryField(data, "attempt_id", "attemptId"); present {
		localID := layer + ":" + strconv.Itoa(attempt.ordinal)
		attempt.id = nativeString(raw)
		if attempt.id != localID {
			scope, ok := strings.CutSuffix(attempt.id, ":"+localID)
			if layer != "harness" || !ok || !nativeRetryExactStartupID(scope) || (attempt.scope != "" && attempt.scope != scope) {
				return attempt, false
			}
			attempt.scope = scope
		}
	}
	for _, field := range []struct {
		snake, camel string
		clock        *nativeRetryClock
	}{
		{"started_at", "startedAt", &attempt.started},
		{"finished_at", "finishedAt", &attempt.finished},
		{"backoff_ms", "backoffMs", &attempt.backoff},
	} {
		raw, present := nativeRetryField(data, field.snake, field.camel)
		if !present {
			continue
		}
		if field.clock == &attempt.finished && raw == nil {
			field.clock.null = true
			continue
		}
		n, ok := nativeRetrySafeInteger(raw)
		if !ok || n < 0 {
			return attempt, false
		}
		*field.clock = nativeRetryClock{ms: n, set: true}
	}
	if attempt.started.set && attempt.finished.set && attempt.finished.ms < attempt.started.ms {
		return attempt, false
	}
	if raw, present := data["strategy"]; present {
		attempt.strategy = nativeString(raw)
		if attempt.strategy != "restart" && attempt.strategy != "resume" {
			return attempt, false
		}
	}
	if raw, present := data["outcome"]; present {
		attempt.outcome = nativeString(raw)
		switch attempt.outcome {
		case "running", "success", "failure", "cancelled", "interrupted":
		default:
			return attempt, false
		}
	}
	if raw, present := data["reason"]; present {
		attempt.reason = nativeString(raw)
		if !slices.Contains(nativeRetryFailureClasses, attempt.reason) {
			return attempt, false
		}
	}
	return attempt, true
}

func nativeRetryNormalizeManifest(data map[string]any) (nativeRetryManifest, bool) {
	var manifest nativeRetryManifest
	count, validCount := nativeRetrySafeInteger(data["attempts"])
	rawExit, _ := nativeRetryField(data, "exit_code", "exitCode")
	exitCode, validExit := nativeRetrySafeInteger(rawExit)
	rawChildren, _ := nativeRetryField(data, "attempt_results", "attemptResults")
	children, ok := rawChildren.([]any)
	if !validCount || count < 0 || count > nativeRetryMaxAttempts || !validExit || !ok || int64(len(children)) != count {
		return manifest, false
	}
	manifest.exitCode = exitCode
	manifest.children, ok = nativeRetryNormalizeAttempts(children, "harness")
	if !ok {
		return manifest, false
	}
	if raw, present := nativeRetryField(data, "startup_attempt_results", "startupAttemptResults"); present {
		parents, ok := raw.([]any)
		if !ok || len(parents) > nativeRetryMaxAttempts {
			return manifest, false
		}
		manifest.parents, ok = nativeRetryNormalizeAttempts(parents, "startup")
		if !ok {
			return manifest, false
		}
	}
	if raw, present := nativeRetryField(data, "decision_results", "decisionResults"); present {
		decisions, ok := raw.([]any)
		if !ok || len(decisions) > nativeRetryMaxDecisions {
			return manifest, false
		}
		for _, raw := range decisions {
			decision, _ := raw.(map[string]any)
			if !nativeRetryValidDecision(decision) {
				return manifest, false
			}
		}
	}
	return manifest, true
}

func nativeRetryNormalizeAttempts(rows []any, layer string) ([]nativeRetryAttempt, bool) {
	attempts := make([]nativeRetryAttempt, 0, len(rows))
	for index, raw := range rows {
		data, _ := raw.(map[string]any)
		row, ok := nativeRetryNormalizeAttempt(data, layer)
		if !ok || row.ordinal != index+1 {
			return nil, false
		}
		attempts = append(attempts, row)
	}
	return attempts, true
}

func nativeRetryValidDecision(data map[string]any) bool {
	proposed, validProposed := nativeRetrySafeInteger(data["proposedAttempt"])
	latency, validLatency := nativeRetrySafeInteger(data["latencyMs"])
	timestamp, validTimestamp := nativeRetrySafeInteger(data["timestamp"])
	outcome := nativeString(data["outcome"])
	questions, validQuestions := data["questions"].([]any)
	if !validProposed || proposed < 1 || proposed > nativeRetryMaxAttempts ||
		!validLatency || latency < 0 || !validTimestamp || timestamp < 0 ||
		data["avoidedInvocation"] != (outcome == "deny") ||
		!validQuestions || len(questions) > nativeRetryMaxQuestions || !nativeRetryValidDecisionError(data) {
		return false
	}
	if raw, present := data["startupAttemptId"]; present && !nativeRetryExactStartupID(nativeString(raw)) {
		return false
	}
	aggregate := "unknown"
	for index, raw := range questions {
		question, _ := raw.(map[string]any)
		ordinal, validOrdinal := nativeRetrySafeInteger(question["question"])
		if !validOrdinal || ordinal != int64(index+1) || !nativeRetryValidDecisionError(question) {
			return false
		}
		switch question["outcome"] {
		case "deny":
			aggregate = "deny"
		case "allow":
			if aggregate == "unknown" {
				aggregate = "allow"
			}
		case "unknown":
		default:
			return false
		}
	}
	return outcome == aggregate
}

func nativeRetryValidDecisionError(data map[string]any) bool {
	raw, present := data["error"]
	return !present || slices.Contains(nativeRetryDecisionErrors, nativeString(raw))
}
