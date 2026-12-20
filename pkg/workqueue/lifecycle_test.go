package workqueue

import (
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func releaseCommit(t *testing.T, log []protocol.QueueCommit, dispatchID, reason string, extra ...any) []protocol.QueueCommit {
	t.Helper()
	values := append([]any{protocol.ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: reason}}, extra...)
	return appendTestCommit(t, log, testReconciler, "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: reason}, mustOps(t, values...))
}

func rejectAppend(t *testing.T, log []protocol.QueueCommit, commit protocol.QueueCommit, code string) {
	t.Helper()
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	_, err = protocol.AppendCommit(state, commit)
	requireCode(t, err, code)
}

func TestLifecycleSubmitDispatchBindFinishRelease(t *testing.T) {
	a := testWork(t, "a", nil)
	b := testWork(t, "b", nil)
	log := testSubmit(t, nil, a, b)
	log, decision := testDispatchNext(t, log, testDispatchParameters(func(parameters *protocol.DispatchParameters) { parameters.Concurrency = 1 }))
	require.Equal(t, "capacity_blocked", decision.Reason)
	require.Len(t, decision.Operations, 1)
	require.Equal(t, a.WorkID, decision.Operations[0].WorkID)
	first := decision.Dispatches[0]
	launched := testLaunch(t, log, first, "7")

	other := protocol.Actor{Role: "worker", Repository: testRepository, Workflow: ".github/workflows/other.lock.yml", RunID: "9", RunAttempt: 1}
	foreignBind := buildTestCommit(t, launched, other, "bind", protocol.DispatchIDParameters{DispatchID: first}, mustOps(t, protocol.BoundOperation{Kind: "Bound", DispatchID: first, RunID: "9", RunAttempt: 1}))
	rejectAppend(t, launched, foreignBind, "run_binding_conflict")

	worker := testWorker("7", 1)
	bound := testBind(t, launched, first, worker)
	foreignFinish := buildTestCommit(t, bound, testWorker("8", 1), "finish", protocol.DispatchIDParameters{DispatchID: first}, testFinishOperations(t, bound, first))
	rejectAppend(t, bound, foreignFinish, "claim_scope_invalid")

	finished := appendTestCommit(t, bound, worker, "finish", protocol.DispatchIDParameters{DispatchID: first}, testFinishOperations(t, bound, first))
	state, err := protocol.Replay(finished)
	require.NoError(t, err)
	require.Equal(t, "completed", state.Works[a.WorkID].State)
	require.Equal(t, "available", state.Works[b.WorkID].State)
	require.Equal(t, "closed", state.Dispatches[first].State)
	require.JSONEq(t, "[]", string(state.Works[a.WorkID].Effects))

	log, decision = testDispatchNext(t, finished, testDispatchParameters(nil))
	require.Len(t, decision.Operations, 1)
	require.Equal(t, b.WorkID, decision.Operations[0].WorkID)
	second := decision.Dispatches[0]
	claimID := decision.Operations[0].ClaimID
	state, err = protocol.Replay(releaseCommit(t, log, second, "run_missing"))
	require.NoError(t, err)
	require.Equal(t, "available", state.Works[b.WorkID].State)
	require.Equal(t, 1, state.Works[b.WorkID].Attempts)
	require.Equal(t, "closed", state.Dispatches[second].State)
	require.Equal(t, "run_missing", state.Claims[claimID].CancellationReason)

	// With max_attempts 1 the publisher appends WorkCancellation attempts_exhausted.
	exhausted := releaseCommit(t, log, second, "run_missing", protocol.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: b.WorkID, Reason: "attempts_exhausted", ClaimID: claimID})
	state, err = protocol.Replay(exhausted)
	require.NoError(t, err)
	require.Equal(t, "cancelled", state.Works[b.WorkID].State)
	require.Equal(t, "attempts_exhausted", state.Works[b.WorkID].CancellationReason)
	require.Equal(t, protocol.Stats{Work: 2, Completed: 1, Cancelled: 1, Claims: 2, Transactions: len(exhausted), Nodes: 2}, state.Stats)
}

func TestClaimCancellationMessage(t *testing.T) {
	a := testWork(t, "a", nil)
	log, decision := testDispatchNext(t, testSubmit(t, nil, a), testDispatchParameters(nil))
	dispatchID := decision.Dispatches[0]
	claimID := decision.Operations[0].ClaimID
	worker := testWorker("7", 1)
	bound := testBind(t, testLaunch(t, log, dispatchID, "7"), dispatchID, worker)
	cancel := func(message string) []protocol.Operation {
		return mustOps(t, protocol.ClaimCancellationOperation{Kind: "ClaimCancellation", WorkID: a.WorkID, ClaimID: claimID, Reason: "worker_failed", Message: message})
	}
	finish := func(message string) protocol.QueueCommit {
		return buildTestCommit(t, bound, worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, cancel(message))
	}

	state, err := protocol.Replay(appendTestCommit(t, bound, worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, cancel("Alert details were unavailable")))
	require.NoError(t, err)
	require.Equal(t, "worker_failed", state.Claims[claimID].CancellationReason)
	require.Equal(t, "Alert details were unavailable", state.Claims[claimID].CancellationMessage)
	require.Equal(t, 1, state.Claims[claimID].Attempt)
	checkpoint, err := protocol.CheckpointCommit(state, testReconciler, 1)
	require.NoError(t, err)
	restored, err := protocol.Replay([]protocol.QueueCommit{checkpoint})
	require.NoError(t, err)
	require.Equal(t, "Alert details were unavailable", restored.Claims[claimID].CancellationMessage)
	require.Equal(t, 1, restored.Claims[claimID].Attempt)

	rejectAppend(t, bound, finish(" \n"), "request_invalid")
	rejectAppend(t, bound, finish(strings.Repeat("é", 512)), "resource_limit")
}

func TestReplayRejectsOtherVersionsAndDuplicateRequests(t *testing.T) {
	_, err := protocol.ReplayLedger([]byte(`{"version":3}` + "\n"))
	requireCode(t, err, "unsupported_protocol")
	_, err = protocol.ReplayLedger([]byte(`{"version":4}` + "\n"))
	requireCode(t, err, "unsupported_protocol")
	_, err = protocol.ReplayLedger([]byte(`{"version":5}` + "\n"))
	requireCode(t, err, "unsupported_protocol")
	log := testSubmit(t, nil, testWork(t, "a", nil))
	duplicate := log[0]
	previous := log[0].ID
	duplicate.Previous = &previous
	duplicate.ID = protocol.CommitID(&previous, duplicate.Request.ID)
	_, err = protocol.Replay(append(log, duplicate))
	requireCode(t, err, "request_reused")
}

func TestCheckpointRoundTripPreservesProjection(t *testing.T) {
	log := testSubmit(t, nil, testWork(t, "a", nil), testWork(t, "b", nil))
	log, decision := testDispatchNext(t, log, testDispatchParameters(nil))
	log = testLaunch(t, log, decision.Dispatches[0], "7")
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	commit, err := protocol.CheckpointCommit(state, testReconciler, 5)
	require.NoError(t, err)
	require.Nil(t, commit.Previous)
	restored, err := protocol.Replay([]protocol.QueueCommit{commit})
	require.NoError(t, err)
	require.Equal(t, state.Commits+1, restored.Commits)
	require.Equal(t, commit.ID, restored.Tip)
	original, err := protocol.SerializeProjection(state)
	require.NoError(t, err)
	var before, after map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(original, &before))
	data, err := protocol.SerializeProjection(restored)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &after))
	for _, field := range []string{"repository", "works", "claims", "dispatches", "observations", "work_creators"} {
		require.JSONEq(t, string(before[field]), string(after[field]), field)
	}
	// Lines after a checkpoint replay normally; a checkpoint is only valid as line 1.
	next := testBind(t, []protocol.QueueCommit{commit}, decision.Dispatches[0], testWorker("7", 1))
	_, err = protocol.Replay(append(next, commit))
	require.Error(t, err)
}

func TestPlanDispatchCountsOpenClaimsPerPool(t *testing.T) {
	otherPool := func(work *protocol.WorkDefinition) {
		work.GraphID = "other"
		work.Pool = "other"
	}
	log := testSubmit(t, nil, testWork(t, "a", nil), testWork(t, "b", nil), testWork(t, "o", otherPool))
	log, decision := testDispatchNext(t, log, testDispatchParameters(func(parameters *protocol.DispatchParameters) { parameters.Concurrency = 1 }))
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, nodeKeys(state, decision))
	other, err := protocol.PlanDispatch(state, testDispatchParameters(func(parameters *protocol.DispatchParameters) {
		parameters.Pool = "other"
		parameters.Concurrency = 1
	}), "request:other")
	require.NoError(t, err)
	require.Equal(t, []string{"o"}, nodeKeys(state, other))
	more, err := protocol.PlanDispatch(state, testDispatchParameters(func(parameters *protocol.DispatchParameters) { parameters.Concurrency = 1 }), "request:more")
	require.NoError(t, err)
	require.Empty(t, more.Operations)
	require.Equal(t, "capacity_blocked", more.Reason)
}
