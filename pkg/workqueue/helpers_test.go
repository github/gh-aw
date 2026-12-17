package workqueue

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// Ledger and fixture builders shared by the package tests.

const testRepository = "owner/repo"
const testWorkerWorkflow = ".github/workflows/worker.lock.yml"

// replayRaw replays JSON commit records (one per element) in order.
func replayRaw(records []json.RawMessage) (Projection, error) {
	values := make([]any, 0, len(records))
	for _, record := range records {
		value, err := decodeStrict(record)
		if err != nil {
			return Projection{}, err
		}
		values = append(values, value)
	}
	return replayValues(values)
}

var (
	testAdministrator = Actor{Role: "administrator", Repository: testRepository}
	testProducer      = Actor{Role: "producer", Repository: testRepository, Workflow: ".github/workflows/producer.lock.yml", RunID: "10", RunAttempt: 1}
	testDispatcher    = Actor{Role: "dispatcher", Repository: testRepository, Workflow: ".github/workflows/dispatcher.lock.yml", RunID: "100", RunAttempt: 1}
	testReconciler    = Actor{Role: "reconciler", Repository: testRepository, Workflow: ".github/workflows/agentics-maintenance.yml", RunID: "300", RunAttempt: 1}
	testProfiles      = map[string]DispatchProfile{"worker": {Workflow: testWorkerWorkflow}}
)

func testWorker(runID string, attempt int) Actor {
	return Actor{Role: "worker", Repository: testRepository, Workflow: testWorkerWorkflow, RunID: runID, RunAttempt: attempt}
}

func testWork(t testing.TB, key string, mutate func(*WorkDefinition)) WorkDefinition {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"task": key})
	require.NoError(t, err)
	work := WorkDefinition{Kind: "Work", WorkID: NodeID("graph", key), GraphID: "graph", NodeKey: key, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []Dependency{}}
	if mutate != nil {
		mutate(&work)
		work.WorkID = NodeID(work.GraphID, work.NodeKey)
	}
	return work
}

func mustOps(t testing.TB, values ...any) []Operation {
	t.Helper()
	operations := make([]Operation, 0, len(values))
	for _, value := range values {
		operation, err := Op(value)
		require.NoError(t, err)
		operations = append(operations, operation)
	}
	return operations
}

func buildTestCommit(t testing.TB, log []QueueCommit, actor Actor, kind string, parameters any, operations []Operation) QueueCommit {
	t.Helper()
	return buildTestCommitAt(t, log, actor, kind, parameters, operations, 1)
}

func buildTestCommitAt(t testing.TB, log []QueueCommit, actor Actor, kind string, parameters any, operations []Operation, at int64) QueueCommit {
	t.Helper()
	state, err := replay(log)
	require.NoError(t, err)
	request, err := NewRequest(kind, actor, parameters)
	require.NoError(t, err)
	return BuildCommit(state, actor, request, operations, at)
}

func appendTestCommit(t testing.TB, log []QueueCommit, actor Actor, kind string, parameters any, operations []Operation) []QueueCommit {
	t.Helper()
	return appendTestCommitAt(t, log, actor, kind, parameters, operations, 1)
}

// appendTestCommitAt appends a commit made at time at (milliseconds).
func appendTestCommitAt(t testing.TB, log []QueueCommit, actor Actor, kind string, parameters any, operations []Operation, at int64) []QueueCommit {
	t.Helper()
	commit := buildTestCommitAt(t, log, actor, kind, parameters, operations, at)
	state, err := replay(log)
	require.NoError(t, err)
	_, err = AppendCommit(state, commit)
	require.NoError(t, err)
	return append(append([]QueueCommit{}, log...), commit)
}

func testSubmit(t testing.TB, log []QueueCommit, works ...WorkDefinition) []QueueCommit {
	t.Helper()
	ids := []string{}
	values := []any{}
	for _, work := range works {
		ids = append(ids, work.WorkID)
		values = append(values, work)
	}
	return appendTestCommit(t, log, testProducer, "submit", WorkIDsParameters{WorkIDs: ids}, mustOps(t, values...))
}

func testDispatchParameters(mutate func(*DispatchParameters)) DispatchParameters {
	parameters := DispatchParameters{Pool: "default", MaxClaims: 16, MaxDispatches: 16, Concurrency: 16, Profiles: testProfiles}
	if mutate != nil {
		mutate(&parameters)
	}
	return parameters
}

func testDispatchNext(t testing.TB, log []QueueCommit, parameters DispatchParameters) ([]QueueCommit, Decision) {
	t.Helper()
	state, err := replay(log)
	require.NoError(t, err)
	request, err := NewRequest("dispatch_next", testDispatcher, parameters)
	require.NoError(t, err)
	decision, err := PlanDispatch(state, parameters, request.ID)
	require.NoError(t, err)
	if len(decision.Operations) == 0 {
		return log, decision
	}
	values := []any{}
	for _, operation := range decision.Operations {
		values = append(values, operation)
	}
	commit := BuildCommit(state, testDispatcher, request, mustOps(t, values...), 1)
	_, err = AppendCommit(state, commit)
	require.NoError(t, err)
	return append(append([]QueueCommit{}, log...), commit), decision
}

// testRevision is the head revision of every launched test worker run.
const testRevision = "cccccccccccccccccccccccccccccccccccccccc"

// testLaunch records the launch of worker run runID for a Dispatch by the dispatcher
// attempt that reserved it, the only actor replay lets record it.
func testLaunch(t testing.TB, log []QueueCommit, dispatchID, runID string) []QueueCommit {
	t.Helper()
	state, err := replay(log)
	require.NoError(t, err)
	require.Contains(t, state.Dispatches, dispatchID)
	actor := testDispatcher
	actor.RunID, actor.RunAttempt = state.Dispatches[dispatchID].ReservedBy.RunID, state.Dispatches[dispatchID].ReservedBy.RunAttempt
	return appendTestCommit(t, log, actor, "launch", DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: testRevision}))
}

func testBind(t testing.TB, log []QueueCommit, dispatchID string, worker Actor) []QueueCommit {
	t.Helper()
	return appendTestCommit(t, log, worker, "bind", DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: worker.RunID, RunAttempt: worker.RunAttempt}))
}

func testFinishOperations(t testing.TB, log []QueueCommit, dispatchID string) []Operation {
	t.Helper()
	state, err := replay(log)
	require.NoError(t, err)
	values := []any{}
	if claim := state.OpenClaim(state.Dispatches[dispatchID]); claim != nil {
		values = append(values, CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
	}
	return mustOps(t, values...)
}

func requireCode(t testing.TB, err error, code string) {
	t.Helper()
	require.Error(t, err)
	var protocol *ProtocolError
	require.ErrorAs(t, err, &protocol, "expected ProtocolError, got %v", err)
	require.Equal(t, code, protocol.Code, err.Error())
}
