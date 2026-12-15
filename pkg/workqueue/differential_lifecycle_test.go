//go:build !js && !wasm

package workqueue

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Differential tests (D4, D6) of the worker lifecycle against the JavaScript
// oracle ops in testdata/nodejs/oracle_ops_lifecycle.cjs.

// lifecycleFixture is a ledger with four Work in pool default: d[0] bound to
// worker run 500, d[1] launched as run 501, d[2] launched as run 502 and d[3]
// reserved; plus a completed Work with an issue-free continuation child.
type lifecycleFixture struct {
	log        []QueueCommit
	ledger     string
	dispatches []string
	handles    []string
	claims     []string
}

func buildLifecycleFixture() lifecycleFixture {
	works := []WorkDefinition{lcWork("a"), lcWork("b"), lcWork("c"), lcWork("d")}
	log := lcSubmit(nil, works...)
	log, decision := lcDispatchNext(log, testDispatchParameters(nil))
	log = lcLaunch(log, decision.Dispatches[0], "500")
	log = lcLaunch(log, decision.Dispatches[1], "501")
	log = lcLaunch(log, decision.Dispatches[2], "502")
	log = lcBind(log, decision.Dispatches[0], testWorker("500", 1))
	return newLifecycleFixture(log, decision.Dispatches)
}

func newLifecycleFixture(log []QueueCommit, dispatches []string) lifecycleFixture {
	state, err := Replay(log)
	lcMust(err)
	data, err := Serialize(log)
	lcMust(err)
	fixture := lifecycleFixture{log: log, ledger: string(data), dispatches: dispatches}
	for _, id := range dispatches {
		claim := state.Claims[state.Dispatches[id].Claims[0]]
		fixture.handles = append(fixture.handles, claim.Handle)
		fixture.claims = append(fixture.claims, claim.ClaimID)
	}
	return fixture
}

// Fixture builders panic on error: scenario builders run without a *testing.T.

func lcMust(err error) {
	if err != nil {
		panic(err)
	}
}

func lcWork(key string) WorkDefinition {
	payload, err := json.Marshal(map[string]string{"task": key})
	lcMust(err)
	return WorkDefinition{Kind: "Work", WorkID: NodeID("graph", key), GraphID: "graph", NodeKey: key, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []Dependency{}}
}

func lcOps(values ...any) []Operation {
	operations := make([]Operation, 0, len(values))
	for _, value := range values {
		operation, err := Op(value)
		lcMust(err)
		operations = append(operations, operation)
	}
	return operations
}

func lcAppend(log []QueueCommit, actor Actor, kind string, parameters any, operations []Operation) []QueueCommit {
	state, err := Replay(log)
	lcMust(err)
	request, err := NewRequest(kind, actor, parameters)
	lcMust(err)
	commit := BuildCommit(state, actor, request, operations, 1)
	_, err = AppendCommit(state, commit)
	lcMust(err)
	return append(append([]QueueCommit{}, log...), commit)
}

func lcSubmit(log []QueueCommit, works ...WorkDefinition) []QueueCommit {
	ids := []string{}
	values := []any{}
	for _, work := range works {
		ids = append(ids, work.WorkID)
		values = append(values, work)
	}
	return lcAppend(log, testProducer, "submit", WorkIDsParameters{WorkIDs: ids}, lcOps(values...))
}

func lcDispatchNext(log []QueueCommit, parameters DispatchParameters) ([]QueueCommit, Decision) {
	state, err := Replay(log)
	lcMust(err)
	request, err := NewRequest("dispatch_next", testDispatcher, parameters)
	lcMust(err)
	decision, err := PlanDispatch(state, parameters, request.ID)
	lcMust(err)
	values := []any{}
	for _, operation := range decision.Operations {
		values = append(values, operation)
	}
	return lcAppend(log, testDispatcher, "dispatch_next", parameters, lcOps(values...)), decision
}

func lcLaunch(log []QueueCommit, dispatchID, runID string) []QueueCommit {
	state, err := Replay(log)
	lcMust(err)
	actor := testDispatcher
	actor.RunID, actor.RunAttempt = state.Dispatches[dispatchID].ReservedBy.RunID, state.Dispatches[dispatchID].ReservedBy.RunAttempt
	return lcAppend(log, actor, "launch", DispatchIDParameters{DispatchID: dispatchID}, lcOps(DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: testRevision}))
}

func lcBind(log []QueueCommit, dispatchID string, worker Actor) []QueueCommit {
	return lcAppend(log, worker, "bind", DispatchIDParameters{DispatchID: dispatchID}, lcOps(BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: worker.RunID, RunAttempt: worker.RunAttempt}))
}

func lcFinishOps(log []QueueCommit, dispatchID string) []Operation {
	state, err := Replay(log)
	lcMust(err)
	claim := state.OpenClaim(state.Dispatches[dispatchID])
	return lcOps(CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
}

// lifecyclePolicy is a v6 policy environment for pool default.
func lifecyclePolicy(pendingLimit, maxAttempts int, prune bool) string {
	return fmt.Sprintf(`{"version":6,"pending_limit":%d,"issues":false,"effect_scope":"owner/repo","workers":["worker"],"pools":{"default":{"concurrency":4,"max_attempts":%d}}%s}`, pendingLimit, maxAttempts, map[bool]string{true: `,"prune_claim_branches":true`, false: ""}[prune])
}

func lifecycleReplay(t *testing.T, ledger string) Projection {
	t.Helper()
	if ledger == "" {
		return NewProjection()
	}
	state, err := ReplayLedger([]byte(ledger))
	require.NoError(t, err)
	return state
}

func lifecyclePolicyOf(t *testing.T, text *string) *PolicyEnv {
	t.Helper()
	if text == nil {
		return nil
	}
	policy, err := ReadPolicyEnv(map[string]string{"GH_AW_WORK_QUEUE_POLICY": *text})
	require.NoError(t, err)
	return policy
}

// genericOf round-trips a value through JSON into generic decoded form.
func genericOf(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	generic, err := decodeStrict(data)
	require.NoError(t, err)
	return generic
}

func operationsValue(operations []Operation) []Operation {
	if operations == nil {
		return []Operation{}
	}
	return operations
}

func runLifecycleDifferential[T any](t *testing.T, op, golden string, labels []string, inputs []T, run func(T) (any, error)) {
	t.Helper()
	expected := oracleBatch(t, op, golden, inputs)
	actual := make([]string, len(inputs))
	for index, input := range inputs {
		value, err := run(input)
		actual[index] = oracleResult(t, value, err)
	}
	requireOracle(t, labels, expected, actual)
}

func TestDifferentialLifecycleSnapshotEnvelope(t *testing.T) {
	fixture := buildLifecycleFixture()
	state := lifecycleReplay(t, fixture.ledger)
	assignment, err := AssignmentForDispatch(state, fixture.dispatches[0])
	require.NoError(t, err)
	worker := genericOf(t, assignment)
	origin := map[string]any{"role": "worker", "repository": "owner/repo"}
	envelope := func(mutate func(map[string]any)) string {
		record := map[string]any{"version": 6, "sha": strings.Repeat("a", 40), "transactionLog": fixture.ledger, "origin": origin, "role": "worker", "worker": worker}
		if mutate != nil {
			mutate(record)
		}
		data, err := json.Marshal(record)
		require.NoError(t, err)
		return string(data)
	}
	cases := map[string]string{
		"worker":         envelope(nil),
		"observer":       envelope(func(r map[string]any) { r["role"] = "observer"; r["worker"] = nil }),
		"settled worker": envelope(func(r map[string]any) { r["worker"] = nil }),
		"empty ledger": envelope(func(r map[string]any) {
			r["sha"] = nil
			r["transactionLog"] = ""
			r["role"] = "dispatcher"
			r["worker"] = nil
		}),
		"visible":              envelope(func(r map[string]any) { r["visible_work_ids"] = []string{"w1", "w2"} }),
		"visible empty":        envelope(func(r map[string]any) { r["visible_work_ids"] = []string{} }),
		"visible invalid":      envelope(func(r map[string]any) { r["visible_work_ids"] = []any{"w1", 2} }),
		"visible not array":    envelope(func(r map[string]any) { r["visible_work_ids"] = "w1" }),
		"version 5":            envelope(func(r map[string]any) { r["version"] = 5 }),
		"sha number":           envelope(func(r map[string]any) { r["sha"] = 1 }),
		"log null":             envelope(func(r map[string]any) { r["transactionLog"] = nil }),
		"origin array":         envelope(func(r map[string]any) { r["origin"] = []any{} }),
		"role invalid":         envelope(func(r map[string]any) { r["role"] = "producer" }),
		"observer with worker": envelope(func(r map[string]any) { r["role"] = "observer" }),
		"unknown field":        envelope(func(r map[string]any) { r["extra"] = true }),
		"missing worker":       envelope(func(r map[string]any) { delete(r, "worker") }),
		"worker two claims": envelope(func(r map[string]any) {
			copied := genericOf(t, assignment).(object)
			claims := copied["claims"].([]any)
			copied["claims"] = append(claims, claims[0])
			r["worker"] = copied
		}),
		"not json": "{",
		"array":    "[]",
	}
	labels, inputs := sortedCases(cases)
	runLifecycleDifferential(t, "parseSnapshotEnvelope", "cases", labels, inputs, func(input map[string]string) (any, error) {
		envelope, err := ParseSnapshotEnvelope([]byte(input["text"]))
		if err != nil {
			return nil, err
		}
		record := envelope.withoutLog()
		record["transactionLog"] = envelope.TransactionLog
		return record, nil
	})
}

// sortedCases orders named texts into {"text": …} inputs.
func sortedCases(cases map[string]string) ([]string, []map[string]string) {
	labels := make([]string, 0, len(cases))
	for label := range cases {
		labels = append(labels, label)
	}
	sortStrings(labels)
	inputs := make([]map[string]string, len(labels))
	for index, label := range labels {
		inputs[index] = map[string]string{"text": cases[label]}
	}
	return labels, inputs
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

type lifecycleLedgerInput struct {
	Ledger       string                    `json:"ledger"`
	DispatchID   string                    `json:"dispatch_id"`
	Reason       string                    `json:"reason,omitempty"`
	Policy       *string                   `json:"policy,omitempty"`
	Intents      map[string]string         `json:"intents,omitempty"`
	Effects      map[string][]any          `json:"effects,omitempty"`
	Notes        map[string]string         `json:"notes,omitempty"`
	Continuation *lifecycleContinuationArg `json:"continuation,omitempty"`
}

type lifecycleContinuationArg struct {
	Config continuationConfig `json:"config"`
	Entry  *struct {
		Message       string         `json:"message"`
		MessageSHA256 string         `json:"message_sha256"`
		Index         int            `json:"index"`
		Receipt       map[string]any `json:"receipt"`
	} `json:"entry"`
}

func TestDifferentialLifecycleLedgerOperations(t *testing.T) {
	fixture := buildLifecycleFixture()
	finished := lcAppend(fixture.log, testWorker("500", 1), "finish", DispatchIDParameters{DispatchID: fixture.dispatches[0]}, lcFinishOps(fixture.log, fixture.dispatches[0]))
	closedLedger := newLifecycleFixture(finished, fixture.dispatches).ledger
	policy := lifecyclePolicy(16, 1, false)
	labels := []string{"bound", "launched", "reserved", "unknown", "closed", "empty ledger", "exhausted"}
	inputs := []lifecycleLedgerInput{
		{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Reason: "run_terminal"},
		{Ledger: fixture.ledger, DispatchID: fixture.dispatches[1], Reason: "run_missing"},
		{Ledger: fixture.ledger, DispatchID: fixture.dispatches[3], Reason: "run_missing"},
		{Ledger: fixture.ledger, DispatchID: "d_unknown", Reason: "run_missing"},
		{Ledger: closedLedger, DispatchID: fixture.dispatches[0], Reason: "worker_terminated"},
		{Ledger: "", DispatchID: "d_x", Reason: "worker_terminated"},
		{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Reason: "worker_terminated", Policy: &policy},
	}
	runLifecycleDifferential(t, "releaseOperations", "cases", labels, inputs, func(input lifecycleLedgerInput) (any, error) {
		return operationsValue(ReleaseOperations(lifecycleReplay(t, input.Ledger), input.DispatchID, input.Reason, lifecyclePolicyOf(t, input.Policy))), nil
	})
	runLifecycleDifferential(t, "assignmentForDispatch", "cases", labels, inputs, func(input lifecycleLedgerInput) (any, error) {
		return AssignmentForDispatch(lifecycleReplay(t, input.Ledger), input.DispatchID)
	})
}

func TestDifferentialLifecycleFinishOperations(t *testing.T) {
	fixture := buildLifecycleFixture()
	handle := fixture.handles[0]
	policy := lifecyclePolicy(16, 3, false)
	lastAttempt := lifecyclePolicy(16, 1, false)
	tight := lifecyclePolicy(1, 3, false)
	effect := []any{map[string]any{"kind": "create_issue", "resource": map[string]any{"repository": "owner/repo", "number": "7"}}}
	digest, err := continuationMessageDigest("Audit page 2")
	require.NoError(t, err)
	entry := func(status, claimID string) *lifecycleContinuationArg {
		argument := &lifecycleContinuationArg{Config: continuationConfig{Route: "workqueue", MaxDepth: 1}}
		argument.Entry = &struct {
			Message       string         `json:"message"`
			MessageSHA256 string         `json:"message_sha256"`
			Index         int            `json:"index"`
			Receipt       map[string]any `json:"receipt"`
		}{Message: "Audit page 2", MessageSHA256: digest, Index: 0, Receipt: map[string]any{"claim_handle": handle, "claim_id": claimID, "message_sha256": digest, "status": status}}
		return argument
	}
	cases := []struct {
		label string
		input lifecycleLedgerInput
	}{
		{"completed", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Intents: map[string]string{handle: "completed"}, Effects: map[string][]any{handle: effect}}},
		{"completed no effects", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Intents: map[string]string{handle: "completed"}}},
		{"failed", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Intents: map[string]string{handle: "failed"}}},
		{"missing intent with note", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Notes: map[string]string{handle: "Could not reach the API"}}},
		{"last attempt", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &lastAttempt}},
		{"unknown dispatch", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: "d_unknown"}},
		{"reserved", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[3], Intents: map[string]string{fixture.handles[3]: "completed"}}},
		{"continuation ready", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &policy, Intents: map[string]string{handle: "completed"}, Continuation: entry("ready", fixture.claims[0])}},
		{"continuation without policy", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Intents: map[string]string{handle: "completed"}, Continuation: entry("ready", fixture.claims[0])}},
		{"continuation depth mismatch", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &policy, Intents: map[string]string{handle: "completed"}, Continuation: entry("depth_limit", fixture.claims[0])}},
		{"continuation other claim", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &policy, Intents: map[string]string{handle: "completed"}, Continuation: entry("ready", fixture.claims[1])}},
		{"continuation pending limit", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &tight, Intents: map[string]string{handle: "completed"}, Continuation: entry("ready", fixture.claims[0])}},
		{"continuation receipt missing", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &policy, Intents: map[string]string{handle: "completed"}, Continuation: &lifecycleContinuationArg{Config: continuationConfig{Route: "workqueue", MaxDepth: 1}}}},
		{"continuation failed intent", lifecycleLedgerInput{Ledger: fixture.ledger, DispatchID: fixture.dispatches[0], Policy: &policy, Intents: map[string]string{handle: "failed"}, Continuation: entry("ready", fixture.claims[0])}},
	}
	labels := make([]string, len(cases))
	inputs := make([]lifecycleLedgerInput, len(cases))
	for index, c := range cases {
		labels[index], inputs[index] = c.label, c.input
	}
	runLifecycleDifferential(t, "finishOperations", "cases", labels, inputs, func(input lifecycleLedgerInput) (any, error) {
		effects := map[string][]any{}
		for handle, list := range input.Effects {
			effects[handle] = genericOf(t, list).([]any)
		}
		var continuations *finishContinuations
		if input.Continuation != nil {
			continuations = &finishContinuations{config: input.Continuation.Config, missing: input.Continuation.Entry == nil}
			if input.Continuation.Entry != nil {
				raw, err := json.Marshal([]any{input.Continuation.Entry.Receipt})
				require.NoError(t, err)
				receipt, err := parseContinuationReceipt(string(raw))
				require.NoError(t, err)
				continuations.entry = &continuationEntry{Message: input.Continuation.Entry.Message, MessageSHA256: input.Continuation.Entry.MessageSHA256, Index: input.Continuation.Entry.Index, Receipt: receipt}
			}
		}
		operations, err := finishOperations(lifecycleReplay(t, input.Ledger), input.DispatchID, input.Intents, effects, lifecyclePolicyOf(t, input.Policy), continuations, input.Notes)
		return operationsValue(operations), err
	})
}

func TestDifferentialLifecycleFailureNote(t *testing.T) {
	note := func(kind, field string, value any) map[string]any { return map[string]any{"type": kind, field: value} }
	cases := []struct {
		label    string
		messages []any
	}{
		{"none", []any{}},
		{"noop", []any{note("noop", "message", "  Nothing   to\tdo here \n")}},
		{"incomplete", []any{note("report_incomplete", "reason", "Blocked on review")}},
		{"missing tool", []any{note("report_missing_tool", "reason", "needs jq")}},
		{"missing data", []any{note("report_missing_data", "reason", "no logs")}},
		{"last wins", []any{note("noop", "message", "first"), note("create_issue", "title", "x"), note("report_incomplete", "reason", "second")}},
		{"non-string", []any{note("noop", "message", "earlier"), note("noop", "message", 7)}},
		{"blank", []any{note("noop", "message", " \n\t ")}},
		{"other types", []any{note("create_issue", "title", "x"), note("report-incomplete", "reason", "dashed")}},
		{"long", []any{note("noop", "message", strings.Repeat("word ", 400))}},
		{"long escaped", []any{note("noop", "message", strings.Repeat(`"q" `, 300))}},
		{"long multibyte", []any{note("noop", "message", strings.Repeat("é ü ", 300))}},
		{"exact", []any{note("noop", "message", strings.Repeat("x", 1022))}},
		{"just over", []any{note("noop", "message", strings.Repeat("x", 1023))}},
		{"unicode spaces", []any{note("noop", "message", "a\u00a0\u2003b\u2028c\u0085d")}},
	}
	labels := make([]string, len(cases))
	inputs := make([]map[string]any, len(cases))
	for index, c := range cases {
		labels[index], inputs[index] = c.label, map[string]any{"messages": c.messages}
	}
	runLifecycleDifferential(t, "failureNote", "cases", labels, inputs, func(input map[string]any) (any, error) {
		message, ok := failureNote(genericOf(t, input["messages"]).([]any))
		if !ok {
			return nil, nil
		}
		return message, nil
	})
}

func TestDifferentialLifecycleResolveRuntime(t *testing.T) {
	assignment := `{"version":6,"dispatch_id":"d_1"}`
	inputs := []map[string]any{
		{"payload": map[string]any{}},
		{"payload": map[string]any{}, "require_assignment": true},
		{"payload": map[string]any{"inputs": map[string]any{"work_queue_assignment": assignment}}},
		{"payload": map[string]any{"inputs": map[string]any{"work_queue_assignment": assignment}}, "role": "observer"},
		{"payload": map[string]any{"inputs": map[string]any{"work_queue_assignment": assignment}}, "role": "dispatcher"},
		{"payload": map[string]any{"inputs": map[string]any{"work_queue_assignment": assignment}}, "env": map[string]string{"GH_AW_WORK_QUEUE_ROLE": "worker"}},
		{"payload": map[string]any{}, "env": map[string]string{"GH_AW_WORK_QUEUE_ROLE": "observer"}},
		{"payload": map[string]any{}, "env": map[string]string{"GH_AW_WORK_QUEUE_ROLE": "producer"}},
		{"payload": map[string]any{}, "env": map[string]string{"GH_AW_WORK_QUEUE_ROLE": ""}},
		{"payload": map[string]any{}, "role": "dispatcher", "require_assignment": true},
		{"payload": map[string]any{}, "role": "worker"},
		{"payload": map[string]any{"inputs": map[string]any{"work_queue_assignment": `{"version":5,"dispatch_id":"d_1"}`}}},
		{"payload": map[string]any{"inputs": map[string]any{"work_queue_claim": "x"}}},
		{"payload": map[string]any{"client_payload": map[string]any{"aw_context": map[string]any{"work_queue_assignment": map[string]any{"version": 6, "dispatch_id": "d_2"}}}}},
	}
	labels := make([]string, len(inputs))
	for index := range inputs {
		labels[index] = fmt.Sprint(index)
	}
	runLifecycleDifferential(t, "resolveWorkQueueRuntime", "cases", labels, inputs, func(input map[string]any) (any, error) {
		env, _ := input["env"].(map[string]string)
		request := map[string]any{"payload": input["payload"]}
		for _, key := range []string{"role", "require_assignment"} {
			if value, ok := input[key]; ok {
				request[key] = value
			}
		}
		data, err := json.Marshal(request)
		require.NoError(t, err)
		return rpcRuntimeResolve(t.Context(), &Runtime{Env: env}, data)
	})
}

func TestDifferentialLifecycleContinuationRoutes(t *testing.T) {
	inputs := []map[string]any{
		{"compiled_max_depth": 1}, {"compiled_max_depth": 16, "inbound_remaining": 3}, {"compiled_max_depth": 2, "inbound_remaining": 9},
		{"compiled_max_depth": 0}, {"compiled_max_depth": 17}, {"compiled_max_depth": "2"}, {"compiled_max_depth": 3, "inbound_remaining": 16},
		{"compiled_max_depth": 3, "inbound_remaining": -1}, {"compiled_max_depth": 3, "inbound_remaining": nil}, {"compiled_max_depth": 3, "inbound_remaining": 0},
	}
	runLifecycleDifferential(t, "continuation.availableDepth", "cases", indexLabels(len(inputs)), inputs, func(input map[string]any) (any, error) {
		generic := genericOf(t, input).(object)
		inbound, present := generic["inbound_remaining"]
		return availableDepth(generic["compiled_max_depth"], inbound, present)
	})

	request := func(fields map[string]any) map[string]any {
		item := map[string]any{"type": "request_continuation", "message": "Audit page 2"}
		for key, value := range fields {
			item[key] = value
		}
		return item
	}
	worker := map[string]any{"claims": []any{map[string]any{"handle": "h1"}}}
	collect := []map[string]any{
		{"items": []any{}},
		{"items": []any{map[string]any{"type": "noop", "message": "x"}, request(nil)}},
		{"items": []any{request(map[string]any{"type": "request-continuation", "timestamp": "t", "output_id": "o"})}},
		{"items": []any{request(nil)}, "assignment": worker},
		{"items": []any{request(map[string]any{"claim_handle": "h1"})}, "assignment": worker},
		{"items": []any{request(map[string]any{"claim_handle": "h2"})}, "assignment": worker},
		{"items": []any{request(map[string]any{"claim_handle": "h1"})}},
		{"items": []any{request(nil), request(nil)}},
		{"items": []any{request(map[string]any{"route": "dispatch"})}},
		{"items": []any{request(map[string]any{"message": "   "})}},
		{"items": []any{request(map[string]any{"message": strings.Repeat("x", 16385)})}},
		{"items": []any{request(nil)}, "assignment": map[string]any{"claims": []any{}}},
		{"items": []any{request(nil)}, "assignment": nil},
		{"items": "x"},
	}
	runLifecycleDifferential(t, "continuation.collectRoutedRequest", "cases", indexLabels(len(collect)), collect, func(input map[string]any) (any, error) {
		generic := genericOf(t, input).(object)
		assignment, present := generic["assignment"]
		routed, err := collectRoutedRequest(generic["items"], assignment, present)
		if err != nil || routed == nil {
			return nil, err
		}
		return routed, nil
	})

	digests := []map[string]any{{"message": "Audit page 2"}, {"message": "é"}, {"message": 3}}
	runLifecycleDifferential(t, "continuation.messageDigest", "cases", indexLabels(len(digests)), digests, func(input map[string]any) (any, error) {
		return continuationMessageDigest(genericOf(t, input).(object)["message"])
	})

	sha := strings.Repeat("ab", 32)
	evidence := []map[string]any{{"value": "500:1:" + sha}, {"value": "500:0:" + sha}, {"value": "0500:1:" + sha}, {"value": "500:1:" + strings.ToUpper(sha)}, {"value": 500}, {"value": "123456789012345678901:1:" + sha}}
	runLifecycleDifferential(t, "continuation.parseEvidence", "cases", indexLabels(len(evidence)), evidence, func(input map[string]any) (any, error) {
		return parseContinuationEvidence(genericOf(t, input).(object)["value"])
	})

	output := `{"items":[{"type":"request_continuation","message":"Audit page 2"}],"errors":[]}`
	outputSHA := sha256Text(output)
	reads := []map[string]any{
		{"content": output, "evidence": "500:1:" + outputSHA, "run_id": "500", "run_attempt": 1},
		{"content": output, "evidence": "500:2:" + outputSHA, "run_id": "500", "run_attempt": 1},
		{"content": output, "evidence": "501:1:" + outputSHA, "run_id": "500", "run_attempt": 1},
		{"content": output, "evidence": "500:1:" + sha, "run_id": "500", "run_attempt": 1},
		{"evidence": "500:1:" + outputSHA, "run_id": "500", "run_attempt": 1},
		{"content": `{"items":[],"errors":["x"]}`, "evidence": "500:1:" + sha256Text(`{"items":[],"errors":["x"]}`), "run_id": "500", "run_attempt": 1},
		{"content": `{"items":{}}`, "evidence": "500:1:" + sha256Text(`{"items":{}}`), "run_id": "500", "run_attempt": 1},
		{"content": `nope`, "evidence": "500:1:" + sha256Text(`nope`), "run_id": "500", "run_attempt": 1},
	}
	runLifecycleDifferential(t, "continuation.readBoundAgentOutput", "cases", indexLabels(len(reads)), reads, func(input map[string]any) (any, error) {
		path := filepath.Join(t.TempDir(), "agent_output.json")
		if content, ok := input["content"].(string); ok {
			require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
		}
		env := map[string]string{"GITHUB_RUN_ID": input["run_id"].(string), "GITHUB_RUN_ATTEMPT": fmt.Sprint(input["run_attempt"])}
		record, digest, err := readBoundAgentOutput(env, path, input["evidence"])
		if err != nil {
			return nil, err
		}
		return object{"output": record, "sha256": digest}, nil
	})

	sanitize := []map[string]any{{"message": "Audit page 2 of the docs, then report back."}, {"message": "Fix lint in pkg/workqueue (step 3; part B)."}}
	runLifecycleDifferential(t, "continuation.sanitizeMessage", "cases", indexLabels(len(sanitize)), sanitize, func(input map[string]any) (any, error) {
		return sanitizeContinuationMessage(input["message"].(string)), nil
	})

	budgets := []map[string]any{
		{"payload": map[string]any{"task": "x"}, "continuation": map[string]any{"route": "workqueue", "message": "m", "remaining": 0}},
		{"payload": map[string]any{"task": strings.Repeat("x", 16000)}, "continuation": map[string]any{"route": "workqueue", "message": strings.Repeat("m", 1000), "remaining": 0}},
	}
	runLifecycleDifferential(t, "continuation.assertBudget", "cases", indexLabels(len(budgets)), budgets, func(input map[string]any) (any, error) {
		generic := genericOf(t, input).(object)
		return nil, assertContinuationBudget(generic["payload"], generic["continuation"])
	})

	receipt := map[string]any{"claim_handle": "h1", "claim_id": "c1", "message_sha256": sha, "status": "ready"}
	issue := map[string]any{"kind": "issue", "host": "github.com", "repository": "owner/repo", "repository_id": "1", "resource_id": "9", "number": "4"}
	withField := func(key string, value any) map[string]any {
		copied := map[string]any{}
		for k, v := range receipt {
			copied[k] = v
		}
		if value == nil {
			delete(copied, key)
		} else {
			copied[key] = value
		}
		return copied
	}
	encode := func(value any) string {
		data, err := json.Marshal(value)
		require.NoError(t, err)
		return string(data)
	}
	receipts := []map[string]any{
		{"raw": ""}, {"raw": "[]"}, {"raw": encode([]any{receipt})}, {"raw": encode([]any{receipt, receipt})}, {"raw": "{"},
		{"raw": encode([]any{withField("status", "depth_limit")})}, {"raw": encode([]any{withField("status", "other")})},
		{"raw": encode([]any{withField("extra", true)})}, {"raw": encode([]any{withField("claim_id", nil)})}, {"raw": encode([]any{withField("claim_handle", "")})},
		{"raw": encode([]any{withField("message_sha256", "x")})}, {"raw": encode([]any{withField("issue", issue)})},
		{"raw": encode([]any{withField("issue", map[string]any{"kind": "pull_request"})})}, {"raw": encode([]any{nil})}, {"raw": encode(map[string]any{})},
	}
	runLifecycleDifferential(t, "continuation.parseReceipt", "cases", indexLabels(len(receipts)), receipts, func(input map[string]any) (any, error) {
		parsed, err := parseContinuationReceipt(input["raw"].(string))
		if err != nil || parsed == nil {
			return nil, err
		}
		return parsed.record, nil
	})

	configs := []map[string]any{
		{"env": map[string]string{}}, {"env": map[string]string{"GH_AW_CONTINUATION_ROUTE": "workqueue"}}, {"env": map[string]string{"GH_AW_CONTINUATION_ROUTE": "issue", "GH_AW_CONTINUATION_MAX_DEPTH": "16"}},
		{"env": map[string]string{"GH_AW_CONTINUATION_ROUTE": "dispatch"}}, {"env": map[string]string{"GH_AW_CONTINUATION_ROUTE": "workqueue", "GH_AW_CONTINUATION_MAX_DEPTH": "17"}},
		{"env": map[string]string{"GH_AW_CONTINUATION_ROUTE": "workqueue", "GH_AW_CONTINUATION_MAX_DEPTH": "03"}},
	}
	runLifecycleDifferential(t, "continuation.readConfig", "cases", indexLabels(len(configs)), configs, func(input map[string]any) (any, error) {
		config, err := readContinuationConfig(input["env"].(map[string]string))
		if err != nil || config == nil {
			return nil, err
		}
		return config, nil
	})
}

func indexLabels(count int) []string {
	labels := make([]string, count)
	for index := range labels {
		labels[index] = fmt.Sprint(index)
	}
	return labels
}

// mcpCallInput is one D6 tool call over a fixed snapshot.
type mcpCallInput struct {
	Snapshot string            `json:"snapshot"`
	Env      map[string]string `json:"env,omitempty"`
	Finish   *string           `json:"finish,omitempty"`
	Tool     string            `json:"tool"`
	Args     any               `json:"args"`
	IDs      []string          `json:"ids"`
}

func runMCPCall(t *testing.T, input mcpCallInput) any {
	t.Helper()
	directory := t.TempDir()
	snapshotPath := filepath.Join(directory, "snapshot.json")
	intentPath := filepath.Join(directory, "intents.jsonl")
	finishPath := filepath.Join(directory, "finish.jsonl")
	require.NoError(t, os.WriteFile(snapshotPath, []byte(input.Snapshot), 0o644))
	if input.Finish != nil {
		require.NoError(t, os.WriteFile(finishPath, []byte(*input.Finish), 0o644))
	}
	env := input.Env
	if env == nil {
		env = map[string]string{}
	}
	snapshot, err := loadActivationSnapshot(env, snapshotPath)
	if err != nil {
		return object{"load_error": ErrorKey(err)}
	}
	next := 0
	tools := workQueueTools(snapshot, workQueueToolOptions{env: env, intentPath: intentPath, finishIntentPath: finishPath, newIntentID: func() string { next++; return input.IDs[next-1] }})
	names := []any{}
	output := object{}
	for _, tool := range tools {
		names = append(names, tool.name)
		if tool.name != input.Tool {
			continue
		}
		args := object{}
		if input.Args != nil {
			args = genericOf(t, input.Args).(object)
		}
		result, err := tool.handler(args)
		if err != nil {
			output["error"] = ErrorKey(err)
		} else {
			output["result"] = genericOf(t, result)
		}
	}
	output["tools"] = names
	for key, path := range map[string]string{"intents": intentPath, "finish": finishPath} {
		if data, err := os.ReadFile(path); err == nil {
			output[key] = string(data)
		} else {
			output[key] = nil
		}
	}
	return output
}

// lifecycleSnapshots are the activation snapshots of the D6 MCP calls by name.
func lifecycleSnapshots(t *testing.T) map[string]string {
	t.Helper()
	fixture := buildLifecycleFixture()
	state := lifecycleReplay(t, fixture.ledger)
	assignment, err := AssignmentForDispatch(state, fixture.dispatches[0])
	require.NoError(t, err)
	parent := continuationParentFixture()
	childState := lifecycleReplay(t, parent.ledger)
	childAssignment, err := AssignmentForDispatch(childState, parent.dispatches[0])
	require.NoError(t, err)
	envelope := func(role, ledger string, worker any, visible []string) string {
		record := map[string]any{"version": 6, "sha": strings.Repeat("a", 40), "transactionLog": ledger, "origin": map[string]any{"role": role, "repository": "owner/repo"}, "role": role, "worker": worker}
		if visible != nil {
			record["visible_work_ids"] = visible
		}
		data, err := json.Marshal(record)
		require.NoError(t, err)
		return string(data)
	}
	return map[string]string{
		"observer":   envelope("observer", fixture.ledger, nil, nil),
		"visible":    envelope("observer", fixture.ledger, nil, []string{NodeID("graph", "b"), NodeID("graph", "d")}),
		"dispatcher": envelope("dispatcher", fixture.ledger, nil, nil),
		"worker":     envelope("worker", fixture.ledger, assignment, nil),
		"child":      envelope("worker", parent.ledger, childAssignment, nil),
		"settled":    envelope("worker", fixture.ledger, nil, nil),
		"empty":      `{"version":6,"sha":null,"transactionLog":"","origin":{"role":"observer","repository":"owner/repo"},"role":"observer","worker":null}`,
	}
}

// continuationParentFixture is a ledger whose completed Work admitted a
// continuation child with no hops left; the child is dispatched to run 600 and bound.
func continuationParentFixture() lifecycleFixture {
	parent := lcWork("parent")
	log := lcSubmit(nil, parent)
	log, decision := lcDispatchNext(log, testDispatchParameters(nil))
	log = lcLaunch(log, decision.Dispatches[0], "590")
	log = lcBind(log, decision.Dispatches[0], testWorker("590", 1))
	child, err := ContinuationChild(parent, WorkContinuation{Route: "workqueue", Message: "Audit page 2 of the docs", Remaining: 0}, nil)
	lcMust(err)
	operations := append(lcFinishOps(log, decision.Dispatches[0]), lcOps(child)...)
	log = lcAppend(log, testWorker("590", 1), "finish", DispatchIDParameters{DispatchID: decision.Dispatches[0]}, operations)
	log, next := lcDispatchNext(log, testDispatchParameters(func(parameters *DispatchParameters) { parameters.MaxClaims = 15 }))
	log = lcLaunch(log, next.Dispatches[0], "600")
	log = lcBind(log, next.Dispatches[0], testWorker("600", 1))
	return newLifecycleFixture(log, next.Dispatches)
}

func TestDifferentialLifecycleMCP(t *testing.T) {
	snapshots := lifecycleSnapshots(t)
	ids := []string{"intent:00000000-0000-4000-8000-000000000001", "intent:00000000-0000-4000-8000-000000000002"}
	node := map[string]any{"payload": map[string]any{"task": "child"}}
	completed := `{"claim_handle":"` + mcpWorkerHandle(t, snapshots["worker"]) + `","outcome":"completed","version":6}` + "\n"
	type call struct {
		label    string
		snapshot string
		env      map[string]string
		finish   *string
		tool     string
		args     any
	}
	calls := []call{
		{"observer read", "observer", nil, nil, "work_queue_read", map[string]any{}},
		{"observer read page", "observer", nil, nil, "work_queue_read", map[string]any{"limit": 1, "offset": 1}},
		{"observer read sorted", "observer", nil, nil, "work_queue_read", map[string]any{"sort": []any{map[string]any{"key": "priority", "direction": "desc"}, map[string]any{"key": "id", "direction": "asc"}}}},
		{"observer read position desc", "observer", nil, nil, "work_queue_read", map[string]any{"sort": []any{map[string]any{"key": "position", "direction": "desc"}}}},
		{"observer read work", "observer", nil, nil, "work_queue_read", map[string]any{"work": NodeID("graph", "c")}},
		{"observer read absent work", "observer", nil, nil, "work_queue_read", map[string]any{"work": "w_missing"}},
		{"observer read other pool", "observer", nil, nil, "work_queue_read", map[string]any{"pool": "other"}},
		{"observer read null pool", "observer", nil, nil, "work_queue_read", map[string]any{"pool": nil, "limit": nil}},
		{"observer read unknown field", "observer", nil, nil, "work_queue_read", map[string]any{"extra": 1}},
		{"observer read limit 0", "observer", nil, nil, "work_queue_read", map[string]any{"limit": 0}},
		{"observer read limit 129", "observer", nil, nil, "work_queue_read", map[string]any{"limit": 129}},
		{"observer read offset -1", "observer", nil, nil, "work_queue_read", map[string]any{"offset": -1}},
		{"observer read sort empty", "observer", nil, nil, "work_queue_read", map[string]any{"sort": []any{}}},
		{"observer read sort key", "observer", nil, nil, "work_queue_read", map[string]any{"sort": []any{map[string]any{"key": "x", "direction": "asc"}}}},
		{"observer read sort field", "observer", nil, nil, "work_queue_read", map[string]any{"sort": []any{map[string]any{"key": "id"}}}},
		{"observer read empty pool", "observer", nil, nil, "work_queue_read", map[string]any{"pool": ""}},
		{"observer submit absent", "observer", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}}},
		{"visible read", "visible", nil, nil, "work_queue_read", map[string]any{}},
		{"empty read", "empty", nil, nil, "work_queue_read", map[string]any{}},
		{"dispatcher submit", "dispatcher", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}}},
		{"dispatcher submit empty", "dispatcher", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{}}},
		{"dispatcher submit invalid node", "dispatcher", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{map[string]any{}}}},
		{"dispatcher submit handle", "dispatcher", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}, "claim_handle": "h"}},
		{"dispatcher submit extra", "dispatcher", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}, "pool": "x"}},
		{"dispatcher dispatch", "dispatcher", nil, nil, "work_queue_dispatch_next", map[string]any{"pool": "default", "max_claims": 2, "max_dispatches": 1}},
		{"dispatcher dispatch invalid", "dispatcher", nil, nil, "work_queue_dispatch_next", map[string]any{"pool": "default"}},
		{"dispatcher finish absent", "dispatcher", nil, nil, "work_queue_claim_finish", map[string]any{}},
		{"worker read", "worker", nil, nil, "work_queue_read", map[string]any{}},
		{"worker finish", "worker", nil, nil, "work_queue_claim_finish", map[string]any{}},
		{"worker finish failed", "worker", nil, nil, "work_queue_claim_finish", map[string]any{"outcome": "failed"}},
		{"worker finish restaged", "worker", nil, &completed, "work_queue_claim_finish", map[string]any{"outcome": "completed"}},
		{"worker finish conflict", "worker", nil, &completed, "work_queue_claim_finish", map[string]any{"outcome": "failed"}},
		{"worker finish other handle", "worker", nil, nil, "work_queue_claim_finish", map[string]any{"claim_handle": "other"}},
		{"worker finish invalid outcome", "worker", nil, nil, "work_queue_claim_finish", map[string]any{"outcome": "done"}},
		{"worker finish extra", "worker", nil, nil, "work_queue_claim_finish", map[string]any{"pool": "x"}},
		{"worker submit", "worker", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}}},
		{"worker submit own handle", "worker", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}, "claim_handle": mcpWorkerHandle(t, snapshots["worker"])}},
		{"worker submit disabled", "worker", map[string]string{"GH_AW_WORK_QUEUE_ALLOW_SUBMIT": "false"}, nil, "work_queue_submit", map[string]any{"nodes": []any{node}}},
		{"worker submit enabled", "worker", map[string]string{"GH_AW_WORK_QUEUE_ALLOW_SUBMIT": "true"}, nil, "work_queue_submit", map[string]any{"nodes": []any{node}}},
		{"worker dispatch absent", "worker", nil, nil, "work_queue_dispatch_next", map[string]any{"pool": "default", "max_claims": 1, "max_dispatches": 1}},
		{"child read", "child", nil, nil, "work_queue_read", map[string]any{}},
		{"settled finish", "settled", nil, nil, "work_queue_claim_finish", map[string]any{}},
		{"settled submit handle", "settled", nil, nil, "work_queue_submit", map[string]any{"nodes": []any{node}, "claim_handle": "h"}},
		{"role conflict", "worker", map[string]string{"GH_AW_WORK_QUEUE_ROLE": "observer"}, nil, "work_queue_read", map[string]any{}},
		{"role match", "worker", map[string]string{"GH_AW_WORK_QUEUE_ROLE": "worker"}, nil, "work_queue_read", map[string]any{}},
	}
	labels := make([]string, len(calls))
	inputs := make([]mcpCallInput, len(calls))
	for index, c := range calls {
		labels[index] = c.label
		inputs[index] = mcpCallInput{Snapshot: snapshots[c.snapshot], Env: c.env, Finish: c.finish, Tool: c.tool, Args: c.args, IDs: ids}
	}
	runLifecycleDifferential(t, "mcpCall", "cases", labels, inputs, func(input mcpCallInput) (any, error) {
		return runMCPCall(t, input), nil
	})
}

func mcpWorkerHandle(t *testing.T, snapshot string) string {
	t.Helper()
	envelope, err := ParseSnapshotEnvelope([]byte(snapshot))
	require.NoError(t, err)
	return envelope.Worker["claims"].([]any)[0].(object)["handle"].(string)
}

// TestWorkQueueMCPServerListsObserverTools drives `work-queue mcp-server` over
// its stdio JSON-RPC stream: an observer is offered exactly work_queue_read.
func TestWorkQueueMCPServerListsObserverTools(t *testing.T) {
	snapshot := lifecycleSnapshots(t)["observer"]
	path := filepath.Join(t.TempDir(), "snapshot.json")
	require.NoError(t, os.WriteFile(path, []byte(snapshot), 0o444))
	t.Setenv("GH_AW_WORK_QUEUE_SNAPSHOT", path)
	t.Setenv("GH_AW_WORK_QUEUE_ROLE", "observer")
	t.Setenv("GH_AW_MCP_LOG_DIR", "")
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"work_queue_read","arguments":{"limit":1}}}`,
	}, "\n") + "\n"
	reader, writer := io.Pipe()
	var stdout bytes.Buffer
	command := mcpServerCommand()
	command.SetIn(reader)
	command.SetOut(&stdout)
	command.SetErr(io.Discard)
	command.SetArgs([]string{})
	done := make(chan error, 1)
	go func() { done <- command.ExecuteContext(t.Context()) }()
	_, err := io.WriteString(writer, input)
	require.NoError(t, err)
	responses := map[float64]map[string]any{}
	require.Eventually(t, func() bool {
		scanner := bufio.NewScanner(bytes.NewReader(stdout.Bytes()))
		for scanner.Scan() {
			var message map[string]any
			if json.Unmarshal(scanner.Bytes(), &message) == nil {
				if id, ok := message["id"].(float64); ok {
					responses[id] = message
				}
			}
		}
		return len(responses) >= 3
	}, 10e9, 10e6)
	require.NoError(t, writer.Close())
	require.NoError(t, <-done)
	tools := responses[2]["result"].(map[string]any)["tools"].([]any)
	names := []string{}
	for _, tool := range tools {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	require.Equal(t, []string{"work_queue_read"}, names)
	content := responses[3]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var view map[string]any
	require.NoError(t, json.Unmarshal([]byte(content), &view))
	require.Equal(t, "activation_snapshot", view["view"])
	require.Len(t, view["works"], 1)
}

// TestWorkQueueMCPServerStartupFailure prints the fixed startup error and exits 1.
func TestWorkQueueMCPServerStartupFailure(t *testing.T) {
	t.Setenv("GH_AW_WORK_QUEUE_SNAPSHOT", filepath.Join(t.TempDir(), "missing.json"))
	var stderr bytes.Buffer
	command := mcpServerCommand()
	command.SetIn(strings.NewReader(""))
	command.SetOut(io.Discard)
	command.SetErr(&stderr)
	command.SetArgs([]string{})
	err := command.Execute()
	var exit *ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 1, exit.Code)
	require.Equal(t, mcpStartupFailure+"\n", stderr.String())
}
