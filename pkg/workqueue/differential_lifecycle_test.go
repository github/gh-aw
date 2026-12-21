//go:build !js && !wasm

package workqueue

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Differential tests (D4, D6) of the worker lifecycle against the goldens in
// specs/work-queue/fixtures/golden.

// lifecycleFixture is a ledger with four Work in pool default: d[0] bound to
// worker run 500, d[1] launched as run 501, d[2] launched as run 502 and d[3]
// reserved; plus a completed Work with an issue-free continuation child.
type lifecycleFixture struct {
	log        []protocol.QueueCommit
	ledger     string
	dispatches []string
	handles    []string
	claims     []string
}

func buildLifecycleFixture(t testing.TB) lifecycleFixture {
	works := []protocol.WorkDefinition{testWork(t, "a", nil), testWork(t, "b", nil), testWork(t, "c", nil), testWork(t, "d", nil)}
	log := testSubmit(t, nil, works...)
	log, decision := testDispatchNext(t, log, testDispatchParameters(nil))
	log = testLaunch(t, log, decision.Dispatches[0], "500")
	log = testLaunch(t, log, decision.Dispatches[1], "501")
	log = testLaunch(t, log, decision.Dispatches[2], "502")
	log = testBind(t, log, decision.Dispatches[0], testWorker("500", 1))
	return newLifecycleFixture(t, log, decision.Dispatches)
}

func newLifecycleFixture(t testing.TB, log []protocol.QueueCommit, dispatches []string) lifecycleFixture {
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	data, err := protocol.Serialize(log)
	require.NoError(t, err)
	fixture := lifecycleFixture{log: log, ledger: string(data), dispatches: dispatches}
	for _, id := range dispatches {
		claim := state.Claims[state.Dispatches[id].Claims[0]]
		fixture.handles = append(fixture.handles, claim.Handle)
		fixture.claims = append(fixture.claims, claim.ClaimID)
	}
	return fixture
}

func lifecycleReplay(t *testing.T, ledger string) protocol.Projection {
	t.Helper()
	if ledger == "" {
		return protocol.NewProjection()
	}
	state, err := protocol.ReplayLedger([]byte(ledger))
	require.NoError(t, err)
	return state
}

// genericOf round-trips a value through JSON into generic decoded form.
func genericOf(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	generic, err := protocol.DecodeStrict(data)
	require.NoError(t, err)
	return generic
}

func runLifecycleDifferential[T any](t *testing.T, op, golden string, labels []string, inputs []T, run func(T) (any, error)) {
	t.Helper()
	expected := readGolden(t, op, golden, len(inputs))
	actual := make([]string, len(inputs))
	for index, input := range inputs {
		value, err := run(input)
		actual[index] = oracleResult(t, value, err)
	}
	requireOracle(t, labels, expected, actual)
}

func TestDifferentialLifecycleSnapshotEnvelope(t *testing.T) {
	fixture := buildLifecycleFixture(t)
	state := lifecycleReplay(t, fixture.ledger)
	assignment, err := protocol.AssignmentForDispatch(state, fixture.dispatches[0])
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
		envelope, err := parseSnapshotEnvelope([]byte(input["text"]))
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
	labels := slices.Sorted(maps.Keys(cases))
	inputs := make([]map[string]string, len(labels))
	for index, label := range labels {
		inputs[index] = map[string]string{"text": cases[label]}
	}
	return labels, inputs
}
