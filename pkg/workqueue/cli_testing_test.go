//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBuildLedgerRPCBuildsAWorkerSnapshot builds submit → dispatch_next → launch →
// bind through the rpc and checks the ledger replays to a bound Dispatch whose
// worker snapshot assigns the claimed Work.
func TestBuildLedgerRPCBuildsAWorkerSnapshot(t *testing.T) {
	workID := NodeID("graph", "n1")
	worker := map[string]any{"role": "worker", "repository": testRepository, "workflow": testWorkerWorkflow, "run_id": "200", "run_attempt": 1}
	steps := []map[string]any{
		{"actor": testProducer, "kind": "submit", "parameters": map[string]any{"work_ids": []string{workID}},
			"operations": []any{map[string]any{"kind": "Work", "work_id": workID, "graph_id": "graph", "node_key": "n1", "pool": "default", "priority": 3, "worker_profile": "worker", "payload": map[string]any{"task": "n1"}, "depends_on": []any{}}}},
		{"actor": testDispatcher, "kind": "dispatch_next", "plan": true,
			"parameters": map[string]any{"pool": "default", "max_claims": 1, "max_dispatches": 1, "concurrency": 16, "profiles": map[string]any{"worker": map[string]any{"workflow": testWorkerWorkflow}}}},
	}
	request := func(input any) map[string]any {
		data, err := json.Marshal(input)
		require.NoError(t, err)
		response := serveRPC(context.Background(), NewRuntime(nil, nil), "testing.build-ledger", data)
		require.Equal(t, true, response["ok"], "%v", response["error"])
		return response["result"].(map[string]any)
	}
	planned := request(map[string]any{"steps": steps})
	ids := planned["ids"].([]buildLedgerIDs)
	require.Len(t, ids, 2)
	require.Empty(t, ids[0].Dispatches)
	require.Len(t, ids[1].Dispatches, 1)
	dispatchID := ids[1].Dispatches[0]

	bound := request(map[string]any{"ledger": planned["ledger"], "snapshot": map[string]any{"dispatch_id": dispatchID}, "steps": []map[string]any{
		{"actor": testDispatcher, "kind": "launch", "parameters": map[string]any{"dispatch_id": dispatchID},
			"operations": []any{map[string]any{"kind": "Dispatch", "dispatch_id": dispatchID, "state": "started", "run_id": "200", "revision": "cccccccccccccccccccccccccccccccccccccccc"}}},
		{"actor": worker, "kind": "bind", "parameters": map[string]any{"dispatch_id": dispatchID},
			"operations": []any{map[string]any{"kind": "Bound", "dispatch_id": dispatchID, "run_id": "200", "run_attempt": 1}}},
	}})
	state, err := ReplayLedger([]byte(bound["ledger"].(string)))
	require.NoError(t, err)
	require.Equal(t, "bound", state.Dispatches[dispatchID].State)

	encoded, err := json.Marshal(bound["snapshot"])
	require.NoError(t, err)
	envelope, err := ParseSnapshotEnvelope(encoded)
	require.NoError(t, err)
	require.Equal(t, dispatchID, envelope.Worker["dispatch_id"])
	claims := envelope.Worker["claims"].([]any)
	require.Len(t, claims, 1)
	require.Equal(t, workID, claims[0].(object)["work_id"])
}
