package cli

import (
	"encoding/json"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestNativeBuiltinGradersMatchJavaScriptRetry(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	require.NoError(t, err)

	var definitions []graderRunDefinition
	for _, id := range nativeRetryGraderIDs {
		index := slices.IndexFunc(workflow.BuiltinGraderRegistry, func(meta workflow.BuiltinGraderMeta) bool { return meta.ID == id })
		require.NotEqual(t, -1, index)
		meta := workflow.BuiltinGraderRegistry[index]
		definitions = append(definitions, graderRunDefinition{
			ID: id, Source: "builtin", Name: meta.Name, Description: meta.Description,
			Unit: meta.Unit, Direction: meta.Direction, Threshold: meta.Threshold,
		})
	}
	definitions[1].Threshold = new(0.5)
	cases := nativeRetryCases()
	fixtures := make([]nativeGraderParityFixture, 0, len(cases))
	for _, c := range cases {
		payload, err := json.Marshal(c.events)
		require.NoError(t, err)
		fixtures = append(fixtures, nativeGraderParityFixture{name: c.name, session: string(payload)})
	}
	results := runJavaScriptBuiltinGraders(t, node, flag, fixtures, definitions)
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for j, def := range definitions {
				t.Run(def.ID, func(t *testing.T) {
					actual, err := gradeNativeRetry(def, json.RawMessage(fixtures[i].session))
					require.NoError(t, err)
					var expected map[string]any
					require.NoError(t, json.Unmarshal(results[i][j], &expected))
					// The dispatch layer owns schema/threshold normalization; test every
					// retry-family field as it appears in the final JavaScript result.
					oracle := map[string]any{"value": expected["value"], "diagnostics": expected["diagnostics"]}
					if message, ok := expected["message"]; ok {
						oracle["message"] = message
					}
					require.JSONEq(t, canonicalJSON(oracle), canonicalJSON(actual))
					if want := c.values[j]; want == nil {
						require.Nil(t, actual["value"])
						require.Equal(t, "unavailable", expected["status"])
						require.Nil(t, expected["passed"])
					} else {
						require.InDelta(t, *want, actual["value"], 0)
					}
					if c.message != "" {
						require.Equal(t, "unavailable: "+c.message, actual["message"])
					}
				})
			}
		})
	}
}

func TestNativeRetryGraderRejectsInvalidSession(t *testing.T) {
	for _, payload := range []string{`null`, `[null]`, `[{`, `[] {}`, `[{"type":"harness.retry","data":null,"provenance":{}}]`} {
		result, err := gradeNativeRetry(graderRunDefinition{ID: "retry-recovery-rate"}, json.RawMessage(payload))
		require.Error(t, err, payload)
		require.Nil(t, result)
	}
}

type nativeRetryTestCase struct {
	name    string
	events  []nativeSessionEvent
	values  [3]*float64
	message string
}

func nativeRetryCases() []nativeRetryTestCase {
	const primary = "agent/harness_retry.json"
	const alias = "usage/agent/harness_retry.json"
	const independent = "agent/other.json"
	event := func(kind, path string, data map[string]any) nativeSessionEvent {
		return nativeSessionEvent{Type: kind, Data: data, Provenance: map[string]any{"component": "harness", "phase": "agent", "path": path, "index": 0}}
	}
	attempt := func(ordinal, exit int, changed ...map[string]any) map[string]any {
		outcome, classes := "failure", []string{"server_error"}
		if exit == 0 {
			outcome, classes = "success", []string{}
		}
		data := map[string]any{"attempt": ordinal, "attemptId": "harness:" + strconv.Itoa(ordinal), "exitCode": exit,
			"outcome": outcome, "failureClasses": classes, "startedAt": ordinal * 100, "finishedAt": ordinal*100 + 10}
		for _, fields := range changed {
			maps.Copy(data, fields)
		}
		return data
	}
	wrapper := func(ordinal, exit, start, end int) map[string]any {
		return attempt(ordinal, exit, map[string]any{"attemptId": "startup:" + strconv.Itoa(ordinal),
			"startedAt": start, "finishedAt": end, "failureClasses": []string{}})
	}
	manifest := func(path string, exit int, rows ...map[string]any) nativeSessionEvent {
		if rows == nil {
			rows = []map[string]any{}
		}
		return event("harness.retry", path, map[string]any{"attempts": len(rows), "exitCode": exit, "attemptResults": rows})
	}
	projection := func(path string, row map[string]any) nativeSessionEvent {
		data := maps.Clone(row)
		data["layer"] = "harness"
		return event("harness.attempt", path, data)
	}
	closed := func(path string, exit int, rows ...map[string]any) nativeSessionEvent {
		scoped := make([]map[string]any, len(rows))
		for i, row := range rows {
			scoped[i] = maps.Clone(row)
			scoped[i]["startupAttemptId"] = "startup:1"
		}
		entry := manifest(path, exit, scoped...)
		entry.Data["startupAttemptResults"] = []any{wrapper(1, exit, 0, 1000)}
		return entry
	}

	first := attempt(1, -8, map[string]any{"failureClasses": []string{"watchdog", "server_error"}, "startupAttemptId": "startup:1"})
	second := attempt(2, -8, map[string]any{"failureClasses": []string{"server_error", "watchdog", "watchdog"}, "startupAttemptId": "startup:1"})
	failedChain := manifest(primary, 1, first, second)
	failedChain.Data["startupAttemptResults"] = []any{wrapper(1, 1, 0, 300)}
	startup2Failure := attempt(1, 3, map[string]any{"startedAt": 400, "finishedAt": 410, "startupAttemptId": "startup:2"})
	startup2Success := attempt(2, 0, map[string]any{"startedAt": 415, "finishedAt": 422, "startupAttemptId": "startup:2", "backoffMs": 900})
	recoveredChain := manifest(primary, 0, startup2Failure, startup2Success)
	recoveredChain.Data["startupAttemptResults"] = []any{wrapper(1, 1, 0, 300), wrapper(2, 0, 350, 500)}
	compatibleCopy := manifest(alias, 1, first, second)
	compatibleCopy.Data["startupAttemptResults"] = failedChain.Data["startupAttemptResults"]
	compoundProjection := projection(primary, startup2Success)
	compoundProjection.Data["attemptId"] = "startup:2:harness:2"
	compoundProjection.Provenance["startupAttemptId"] = "startup:2"
	compoundProjection.Provenance["attemptId"] = "startup:2:harness:2"

	recovered := manifest(primary, 0, attempt(1, 1), attempt(2, 0))
	censored := manifest(independent, 130, attempt(1, 1), attempt(2, 130, map[string]any{"outcome": "cancelled"}))
	interruptedFirst := manifest(independent, 1, attempt(1, 1, map[string]any{"exitCode": nil, "outcome": "interrupted"}))
	ignoredPhase := manifest(primary, 0, attempt(1, 0, map[string]any{"finishedAt": "bad time"}))
	ignoredPhase.Provenance["phase"] = "detection"
	withoutTime := attempt(2, 0)
	delete(withoutTime, "startedAt")
	overflowRows := []map[string]any{attempt(1, 1, map[string]any{"startedAt": 0, "finishedAt": 0}), attempt(2, 0, map[string]any{"startedAt": 0, "finishedAt": 9007199254740991})}
	legacy := manifest(primary, 0, attempt(1, 1), attempt(2, 0))
	legacy.Data["attempt_results"] = legacy.Data["attemptResults"]
	delete(legacy.Data, "attemptResults")
	validDecision := map[string]any{"proposedAttempt": 2, "timestamp": 110, "latencyMs": 0, "outcome": "allow", "avoidedInvocation": false,
		"questions": []any{map[string]any{"question": 1, "outcome": "allow"}}}
	withDecision := manifest(primary, 0, attempt(1, 1), attempt(2, 0))
	withDecision.Data["decisionResults"] = []any{validDecision}
	invalidDecision := maps.Clone(validDecision)
	invalidDecision["questions"] = []any{map[string]any{"question": 1, "outcome": "unknown", "error": "timeout"}}
	badDecision := manifest(primary, 0, attempt(1, 0))
	badDecision.Data["decisionResults"] = []any{invalidDecision}
	foreignProjection := projection(primary, attempt(1, 1))
	foreignProjection.Provenance["attemptId"] = "harness:2"
	childBeforeParent := attempt(1, 0, map[string]any{"startedAt": 0, "finishedAt": 9, "startupAttemptId": "startup:1"})
	badParentClock := manifest(primary, 0, childBeforeParent)
	badParentClock.Data["startupAttemptResults"] = []any{wrapper(1, 0, 1, 10)}
	childSecondScope := attempt(1, 0, map[string]any{"startedAt": 10, "finishedAt": 40, "startupAttemptId": "startup:2"})
	accountedStartup := manifest(primary, 0, childSecondScope)
	unaccountedStartup := manifest(primary, 0, childSecondScope)
	earlyFailure := wrapper(1, 1, 1, 9)
	unaccountedStartup.Data["startupAttemptResults"] = []any{earlyFailure, wrapper(2, 0, 10, 40)}
	earlyFailure = maps.Clone(earlyFailure)
	earlyFailure["failureClasses"] = []string{"startup_error"}
	accountedStartup.Data["startupAttemptResults"] = []any{earlyFailure, wrapper(2, 0, 10, 40)}
	beforePreviousScopeEnded := maps.Clone(childSecondScope)
	beforePreviousScopeEnded["startedAt"] = 8
	overlappingScopes := manifest(primary, 0, beforePreviousScopeEnded)
	overlappingScopes.Data["startupAttemptResults"] = []any{earlyFailure, wrapper(2, 0, 8, 40)}
	unnormalizedCamel := manifest(primary, 0, attempt(1, 1), attempt(2, 0))
	unnormalizedCamel.Data["attempt_results"] = unnormalizedCamel.Data["attemptResults"]
	unnormalizedCamel.Data["attemptResults"] = []any{attempt(1, 2), attempt(2, 0)}

	return []nativeRetryTestCase{
		{name: "missing", events: []nativeSessionEvent{}, message: "no main-agent harness manifest"},
		{name: "empty-manifest", events: []nativeSessionEvent{manifest(primary, 1)}, message: "no reached harness process"},
		{name: "no-retry", events: []nativeSessionEvent{ignoredPhase, manifest(primary, 0, attempt(1, 0))}, values: [3]*float64{new(0.0), nil, new(0.0)}},
		{name: "nested-scopes-and-duplicates", events: []nativeSessionEvent{compoundProjection, recoveredChain, compatibleCopy, failedChain, projection(primary, first), projection(primary, second), projection(primary, first)}, values: [3]*float64{new(17.0), new(0.5), new(1.0)}},
		{name: "no-cross-chain-repeats", events: []nativeSessionEvent{closed(primary, 1, attempt(1, 1)), closed(independent, 1, attempt(1, 1))}, values: [3]*float64{new(0.0), nil, new(0.0)}},
		{name: "unsealed-failed-chain", events: []nativeSessionEvent{manifest(primary, 1, attempt(1, 1), attempt(2, 1)), closed(independent, 1, attempt(1, 1), attempt(2, 1))}, message: "failure-ending harness manifest lacks a completed enclosing wrapper"},
		{name: "untimed-retry", events: []nativeSessionEvent{manifest(primary, 0, attempt(1, 1), withoutTime)}, values: [3]*float64{nil, new(1.0), new(0.0)}},
		{name: "unsigned-failure", events: []nativeSessionEvent{closed(primary, 1, attempt(1, 1, map[string]any{"failureClasses": []string{}, "reason": "watchdog"}), attempt(2, 1))}, values: [3]*float64{new(10.0), new(0.0), nil}},
		{name: "censored-retry", events: []nativeSessionEvent{censored, recovered}, values: [3]*float64{new(20.0), nil, nil}},
		{name: "censored-no-retry", events: []nativeSessionEvent{interruptedFirst, recovered}, values: [3]*float64{new(10.0), new(1.0), nil}},
		{name: "overflowing-duration", events: []nativeSessionEvent{manifest(primary, 0, overflowRows...), manifest(independent, 0, overflowRows...)}, values: [3]*float64{nil, new(1.0), new(0.0)}},
		{name: "last-safe-duration", events: []nativeSessionEvent{manifest(primary, 0, overflowRows...)}, values: [3]*float64{new(9007199254740991.0), new(1.0), new(0.0)}},
		{name: "snake-case-list-without-projection", events: []nativeSessionEvent{legacy}, message: "incomplete harness attempt projection"},
		{name: "snake-case-list-with-canonical-events", events: []nativeSessionEvent{legacy, projection(primary, attempt(1, 1)), projection(primary, attempt(2, 0))}, values: [3]*float64{new(10.0), new(1.0), new(0.0)}},
		{name: "camel-case-list-conflicts-with-snake-case-manifest", events: []nativeSessionEvent{unnormalizedCamel}, message: "attempt index disagrees with manifest"},
		{name: "valid-decision-does-not-affect-process-metrics", events: []nativeSessionEvent{withDecision}, values: [3]*float64{new(10.0), new(1.0), new(0.0)}},
		{name: "malformed-decision", events: []nativeSessionEvent{badDecision}, message: "missing or malformed harness manifest"},
		{name: "out-of-range-numeric-evidence", events: []nativeSessionEvent{manifest(primary, 0, attempt(1, 0, map[string]any{"startedAt": json.Number("1e309")}))}, message: "missing or malformed harness manifest"},
		{name: "manifest-id-required", events: []nativeSessionEvent{manifest(primary, 0, map[string]any{"attempt": 1, "exitCode": 0, "failureClasses": []string{}, "outcome": "success"})}, message: "manifest lacks explicit attempt identity"},
		{name: "conflicting-compatibility-copy", events: []nativeSessionEvent{recovered, manifest(alias, 0, attempt(1, 0))}, message: "conflicting harness manifests"},
		{name: "projection-provenance-disagrees", events: []nativeSessionEvent{recovered, foreignProjection}, message: "attempt conflicts with or lacks its complete manifest"},
		{name: "parent-clock-conflict", events: []nativeSessionEvent{badParentClock}, message: "harness attempt contradicts its enclosing startup"},
		{name: "early-startup-failure", events: []nativeSessionEvent{accountedStartup}, values: [3]*float64{new(0.0), nil, new(0.0)}},
		{name: "no-earlier-harness-invocation-receipt", events: []nativeSessionEvent{unaccountedStartup}, message: "unaccounted startup invocation"},
		{name: "overlapping-startup-scopes", events: []nativeSessionEvent{overlappingScopes}, message: "overlapping or reversed startup invocations"},
		{name: "attempt-after-success", events: []nativeSessionEvent{manifest(primary, 0, attempt(1, 0), attempt(2, 0))}, message: "gapped or noncausal process sequence"},
		{name: "retry-overlaps", events: []nativeSessionEvent{manifest(primary, 0, attempt(1, 1), attempt(2, 0, map[string]any{"startedAt": 109}))}, message: "conflicting process timestamps"},
		{name: "null-finish-is-not-omission", events: []nativeSessionEvent{manifest(primary, 0, attempt(1, 0, map[string]any{"finishedAt": nil}))}, message: "conflicting process timestamps"},
	}
}
