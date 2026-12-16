package workqueue

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Store scenarios (S17): v3 and v5 ledgers converted by a converting role while
// a concurrent writer wins the first compare-and-swap.

func init() {
	scenarioEntries["operator_convert"] = func(ctx context.Context, runtime *runtime, _ scenarioStep) error {
		queue, err := runtime.OpenQueue("administrator", nil)
		if err != nil {
			return err
		}
		snapshot, err := queue.Load(ctx)
		if err != nil {
			return err
		}
		data, err := SerializeProjection(snapshot.State)
		if err != nil {
			return err
		}
		return runtime.SetOutput("projection", string(data))
	}
	v3Genesis := v3Line("c1", nil, v3Work("a", nil), v3Work("b", nil))
	v3Raced := v3Ledger(v3Genesis, v3Line("c2", "c1", v3Work("c", nil), v3Event("Claim", "a", nil)))
	scenarios["S17_v3"] = func(t testing.TB) scenario {
		return scenario{Ledger: v3Ledger(v3Genesis), Policy: storeTestPolicy, GitHub: map[string]any{"race": []any{v3Raced}}, Steps: []scenarioStep{
			{Entry: "operator_convert", Now: 10_000},
			{Entry: "operator_read", Now: 11_000},
		}}
	}
	scenarios["S17_v3_without_policy"] = func(t testing.TB) scenario {
		return scenario{Ledger: v3Ledger(v3Genesis), Steps: []scenarioStep{{Entry: "operator_convert", Now: 10_000}}}
	}
	scenarios["S17_v3_non_converting_role"] = func(t testing.TB) scenario {
		return scenario{Ledger: v3Ledger(v3Genesis), Policy: storeTestPolicy, Steps: []scenarioStep{{Entry: "operator_read", Now: 10_000}}}
	}
	scenarios["S17_v5"] = func(t testing.TB) scenario {
		submitted := storeScenarioSubmit("a", "b")
		// The racing writer extends the v5 log; the retry converts the longer log.
		raced := append(append([]QueueCommit{}, submitted...), storeScenarioSubmitOn(submitted, "c")...)
		return scenario{Ledger: storeScenarioV5(submitted), Policy: storeTestPolicy, GitHub: map[string]any{"race": []any{storeScenarioV5(raced)}}, Steps: []scenarioStep{
			{Entry: "operator_convert", Now: 20_000},
			{Entry: "operator_read", Now: 21_000},
		}}
	}
	// A dispatcher's activation snapshot previews the conversion at the legacy
	// head and writes nothing; the next writer converts the ledger.
	scenarios["S17_v3_snapshot_preview"] = func(t testing.TB) scenario {
		return scenario{Ledger: v3Ledger(v3Genesis), Policy: storeTestPolicy, Steps: []scenarioStep{
			{Entry: "snapshot", Now: 10_000, Env: map[string]string{"GH_AW_WORK_QUEUE_ROLE": "dispatcher", "GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/dispatcher.snapshot.json"}},
			{Entry: "operator_convert", Now: 11_000},
		}}
	}
	scenarios["S17_v5_snapshot_preview"] = func(t testing.TB) scenario {
		return scenario{Ledger: storeScenarioV5(storeScenarioSubmit("a", "b")), Policy: storeTestPolicy, Steps: []scenarioStep{
			{Entry: "snapshot", Now: 20_000, Env: map[string]string{"GH_AW_WORK_QUEUE_ROLE": "dispatcher", "GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/dispatcher.snapshot.json"}},
			{Entry: "snapshot", Now: 20_500, Env: map[string]string{"GH_AW_WORK_QUEUE_ROLE": "observer", "GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/observer.snapshot.json"}},
			{Entry: "operator_convert", Now: 21_000},
		}}
	}
	scenarios["S17_v5_converted_concurrently"] = func(t testing.TB) scenario {
		submitted := storeScenarioSubmit("a")
		converted, err := convertV5Contents([]byte(storeScenarioV5(submitted)), testAdministrator, 15_000)
		if err != nil {
			panic(err)
		}
		return scenario{Ledger: storeScenarioV5(submitted), GitHub: map[string]any{"race": []any{string(converted)}}, Steps: []scenarioStep{
			{Entry: "operator_convert", Now: 20_000},
		}}
	}
}

func storeScenarioSubmit(keys ...string) []QueueCommit {
	return storeScenarioSubmitOn(nil, keys...)
}

// storeScenarioSubmitOn returns the submit commit of keys extending log.
func storeScenarioSubmitOn(log []QueueCommit, keys ...string) []QueueCommit {
	state, err := replay(log)
	if err != nil {
		panic(err)
	}
	ids := []string{}
	operations := []Operation{}
	for _, key := range keys {
		payload, _ := json.Marshal(map[string]string{"task": key})
		work := WorkDefinition{Kind: "Work", WorkID: NodeID("graph", key), GraphID: "graph", NodeKey: key, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []Dependency{}}
		operation, err := Op(work)
		if err != nil {
			panic(err)
		}
		ids = append(ids, work.WorkID)
		operations = append(operations, operation)
	}
	request, err := NewRequest("submit", testProducer, WorkIDsParameters{WorkIDs: ids})
	if err != nil {
		panic(err)
	}
	return []QueueCommit{BuildCommit(state, testProducer, request, operations, int64(len(log)+1))}
}

// storeScenarioV5 renders commits as a v5 log.
func storeScenarioV5(log []QueueCommit) string {
	data, err := Serialize(log)
	if err != nil {
		panic(err)
	}
	return strings.ReplaceAll(string(data), `,"version":6}`+"\n", `,"version":5}`+"\n")
}
