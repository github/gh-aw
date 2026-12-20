package workqueue

import (
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"testing"

	"github.com/stretchr/testify/require"
)

// Ledger and fixture builders shared by the package tests.

const testRepository = "owner/repo"
const testWorkerWorkflow = ".github/workflows/worker.lock.yml"

// replayRaw replays JSON commit records (one per element) in order.
func replayRaw(records []json.RawMessage) (protocol.Projection, error) {
	values := make([]any, 0, len(records))
	for _, record := range records {
		value, err := protocol.DecodeStrict(record)
		if err != nil {
			return protocol.Projection{}, err
		}
		values = append(values, value)
	}
	return protocol.ReplayValues(values)
}

var (
	testAdministrator = protocol.Actor{Role: "administrator", Repository: testRepository}
	testProducer      = protocol.Actor{Role: "producer", Repository: testRepository, Workflow: ".github/workflows/producer.lock.yml", RunID: "10", RunAttempt: 1}
	testDispatcher    = protocol.Actor{Role: "dispatcher", Repository: testRepository, Workflow: ".github/workflows/dispatcher.lock.yml", RunID: "100", RunAttempt: 1}
	testReconciler    = protocol.Actor{Role: "reconciler", Repository: testRepository, Workflow: ".github/workflows/agentics-maintenance.yml", RunID: "300", RunAttempt: 1}
	testProfiles      = map[string]protocol.DispatchProfile{"worker": {Workflow: testWorkerWorkflow}}
)

func testWorker(runID string, attempt int) protocol.Actor {
	return protocol.Actor{Role: "worker", Repository: testRepository, Workflow: testWorkerWorkflow, RunID: runID, RunAttempt: attempt}
}

func testWork(t testing.TB, key string, mutate func(*protocol.WorkDefinition)) protocol.WorkDefinition {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"task": key})
	require.NoError(t, err)
	work := protocol.WorkDefinition{Kind: "Work", WorkID: protocol.NodeID("graph", key), GraphID: "graph", NodeKey: key, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []protocol.Dependency{}}
	if mutate != nil {
		mutate(&work)
		work.WorkID = protocol.NodeID(work.GraphID, work.NodeKey)
	}
	return work
}

func mustOps(t testing.TB, values ...any) []protocol.Operation {
	t.Helper()
	operations := make([]protocol.Operation, 0, len(values))
	for _, value := range values {
		operation, err := protocol.Op(value)
		require.NoError(t, err)
		operations = append(operations, operation)
	}
	return operations
}

func buildTestCommit(t testing.TB, log []protocol.QueueCommit, actor protocol.Actor, kind string, parameters any, operations []protocol.Operation) protocol.QueueCommit {
	t.Helper()
	return buildTestCommitAt(t, log, actor, kind, parameters, operations, 1)
}

func buildTestCommitAt(t testing.TB, log []protocol.QueueCommit, actor protocol.Actor, kind string, parameters any, operations []protocol.Operation, at int64) protocol.QueueCommit {
	t.Helper()
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	request, err := protocol.NewRequest(kind, actor, parameters)
	require.NoError(t, err)
	return protocol.BuildCommit(state, actor, request, operations, at)
}

func appendTestCommit(t testing.TB, log []protocol.QueueCommit, actor protocol.Actor, kind string, parameters any, operations []protocol.Operation) []protocol.QueueCommit {
	t.Helper()
	return appendTestCommitAt(t, log, actor, kind, parameters, operations, 1)
}

// appendTestCommitAt appends a commit made at time at (milliseconds).
func appendTestCommitAt(t testing.TB, log []protocol.QueueCommit, actor protocol.Actor, kind string, parameters any, operations []protocol.Operation, at int64) []protocol.QueueCommit {
	t.Helper()
	commit := buildTestCommitAt(t, log, actor, kind, parameters, operations, at)
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	_, err = protocol.AppendCommit(state, commit)
	require.NoError(t, err)
	return append(append([]protocol.QueueCommit{}, log...), commit)
}

func testSubmit(t testing.TB, log []protocol.QueueCommit, works ...protocol.WorkDefinition) []protocol.QueueCommit {
	t.Helper()
	ids := []string{}
	values := []any{}
	for _, work := range works {
		ids = append(ids, work.WorkID)
		values = append(values, work)
	}
	return appendTestCommit(t, log, testProducer, "submit", protocol.WorkIDsParameters{WorkIDs: ids}, mustOps(t, values...))
}

func testDispatchParameters(mutate func(*protocol.DispatchParameters)) protocol.DispatchParameters {
	parameters := protocol.DispatchParameters{Pool: "default", MaxClaims: 16, MaxDispatches: 16, Concurrency: 16, Profiles: testProfiles}
	if mutate != nil {
		mutate(&parameters)
	}
	return parameters
}

func testDispatchNext(t testing.TB, log []protocol.QueueCommit, parameters protocol.DispatchParameters) ([]protocol.QueueCommit, protocol.Decision) {
	t.Helper()
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	request, err := protocol.NewRequest("dispatch_next", testDispatcher, parameters)
	require.NoError(t, err)
	decision, err := protocol.PlanDispatch(state, parameters, request.ID)
	require.NoError(t, err)
	if len(decision.Operations) == 0 {
		return log, decision
	}
	values := []any{}
	for _, operation := range decision.Operations {
		values = append(values, operation)
	}
	commit := protocol.BuildCommit(state, testDispatcher, request, mustOps(t, values...), 1)
	_, err = protocol.AppendCommit(state, commit)
	require.NoError(t, err)
	return append(append([]protocol.QueueCommit{}, log...), commit), decision
}

// testRevision is the head revision of every launched test worker run.
const testRevision = "cccccccccccccccccccccccccccccccccccccccc"

// testLaunch records the launch of worker run runID for a Dispatch by the dispatcher
// attempt that reserved it, the only actor replay lets record it.
func testLaunch(t testing.TB, log []protocol.QueueCommit, dispatchID, runID string) []protocol.QueueCommit {
	t.Helper()
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	require.Contains(t, state.Dispatches, dispatchID)
	actor := testDispatcher
	actor.RunID, actor.RunAttempt = state.Dispatches[dispatchID].ReservedBy.RunID, state.Dispatches[dispatchID].ReservedBy.RunAttempt
	return appendTestCommit(t, log, actor, "launch", protocol.DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, protocol.DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: testRevision}))
}

func testBind(t testing.TB, log []protocol.QueueCommit, dispatchID string, worker protocol.Actor) []protocol.QueueCommit {
	t.Helper()
	return appendTestCommit(t, log, worker, "bind", protocol.DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, protocol.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: worker.RunID, RunAttempt: worker.RunAttempt}))
}

func testFinishOperations(t testing.TB, log []protocol.QueueCommit, dispatchID string) []protocol.Operation {
	t.Helper()
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	values := []any{}
	if claim := state.OpenClaim(state.Dispatches[dispatchID]); claim != nil {
		values = append(values, protocol.CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
	}
	return mustOps(t, values...)
}

func requireCode(t testing.TB, err error, code string) {
	t.Helper()
	require.Error(t, err)
	var protocolErr *protocol.ProtocolError
	require.ErrorAs(t, err, &protocolErr, "expected ProtocolError, got %v", err)
	require.Equal(t, code, protocolErr.Code, err.Error())
}
