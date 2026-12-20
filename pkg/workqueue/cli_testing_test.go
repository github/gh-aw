//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBuildLedgerRPCBuildsAWorkerSnapshot builds submit → dispatch_next → launch →
// bind through the rpc and checks the ledger replays to a bound Dispatch whose
// worker snapshot assigns the claimed Work.
func TestBuildLedgerRPCBuildsAWorkerSnapshot(t *testing.T) {
	workID := protocol.NodeID("graph", "n1")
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
		response := serveRPC(context.Background(), newRuntime(nil, nil), "testing.build-ledger", data)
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
	state, err := protocol.ReplayLedger([]byte(bound["ledger"].(string)))
	require.NoError(t, err)
	require.Equal(t, "bound", state.Dispatches[dispatchID].State)

	encoded, err := json.Marshal(bound["snapshot"])
	require.NoError(t, err)
	envelope, err := parseSnapshotEnvelope(encoded)
	require.NoError(t, err)
	require.Equal(t, dispatchID, envelope.Worker["dispatch_id"])
	claims := envelope.Worker["claims"].([]any)
	require.Len(t, claims, 1)
	require.Equal(t, workID, claims[0].(object)["work_id"])
}

// TestBuildLedgerRPCCheckpointReplacesTheLedger checks that a checkpoint step
// replaces the built ledger with one checkpoint commit that later steps extend.
func TestBuildLedgerRPCCheckpointReplacesTheLedger(t *testing.T) {
	work := func(key string) map[string]any {
		return map[string]any{"kind": "Work", "work_id": protocol.NodeID("graph", key), "graph_id": "graph", "node_key": key, "pool": "default", "priority": 3, "worker_profile": "worker", "payload": map[string]any{"task": key}, "depends_on": []any{}}
	}
	submit := func(key string, runID string) map[string]any {
		actor := testProducer
		actor.RunID = runID
		return map[string]any{"actor": actor, "kind": "submit", "parameters": map[string]any{"work_ids": []string{protocol.NodeID("graph", key)}}, "operations": []any{work(key)}}
	}
	data, err := json.Marshal(map[string]any{"steps": []map[string]any{
		submit("n1", "10"),
		{"actor": testReconciler, "kind": "checkpoint", "at": 1},
		submit("n2", "11"),
	}})
	require.NoError(t, err)
	response := serveRPC(context.Background(), newRuntime(nil, nil), "testing.build-ledger", data)
	require.Equal(t, true, response["ok"], "%v", response["error"])
	result := response["result"].(map[string]any)
	ids := result["ids"].([]buildLedgerIDs)
	require.Len(t, ids, 3)

	ledger := result["ledger"].(string)
	lines := strings.Split(strings.TrimSuffix(ledger, "\n"), "\n")
	require.Len(t, lines, 2, "the checkpoint replaces the submit commit before it")
	var first protocol.QueueCommit
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &first))
	require.Equal(t, ids[1].CommitID, first.ID)
	require.Equal(t, "checkpoint", first.Request.Kind)
	state, err := protocol.ReplayLedger([]byte(ledger))
	require.NoError(t, err)
	require.Contains(t, state.Works, protocol.NodeID("graph", "n1"))
	require.Contains(t, state.Works, protocol.NodeID("graph", "n2"))
	require.Equal(t, ids[2].CommitID, state.Tip)
}
