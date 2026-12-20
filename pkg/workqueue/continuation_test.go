package workqueue

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

var testApproval = protocol.Resource{Kind: "issue", Host: "github.com", Repository: testRepository, RepositoryID: "1", ResourceID: "55", Number: "5"}

// boundParent submits parent, claims, launches and binds it to worker run "21".
func boundParent(t testing.TB, log []protocol.QueueCommit, parent protocol.WorkDefinition, dispatcherRun string) ([]protocol.QueueCommit, string, protocol.Actor) {
	t.Helper()
	log = testSubmit(t, log, parent)
	return claimAndBind(t, log, dispatcherRun, "21")
}

func claimAndBind(t testing.TB, log []protocol.QueueCommit, dispatcherRun, workerRun string) ([]protocol.QueueCommit, string, protocol.Actor) {
	t.Helper()
	dispatcher := testDispatcher
	dispatcher.RunID = dispatcherRun
	parameters := testDispatchParameters(func(parameters *protocol.DispatchParameters) { parameters.MaxClaims, parameters.MaxDispatches = 1, 1 })
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	request, err := protocol.NewRequest("dispatch_next", dispatcher, parameters)
	require.NoError(t, err)
	decision, err := protocol.PlanDispatch(state, parameters, request.ID)
	require.NoError(t, err)
	require.Len(t, decision.Dispatches, 1)
	commit := protocol.BuildCommit(state, dispatcher, request, mustOps(t, decision.Operations[0]), 1)
	_, err = protocol.AppendCommit(state, commit)
	require.NoError(t, err)
	log = append(append([]protocol.QueueCommit{}, log...), commit)
	dispatchID := decision.Dispatches[0]
	log = appendTestCommit(t, log, dispatcher, "launch", protocol.DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, protocol.DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: workerRun, Revision: testRevision}))
	worker := testWorker(workerRun, 1)
	return testBind(t, log, dispatchID, worker), dispatchID, worker
}

func finishWithChild(t testing.TB, log []protocol.QueueCommit, dispatchID string, worker protocol.Actor, children ...any) (protocol.QueueCommit, error) {
	t.Helper()
	values := []any{}
	for _, operation := range testFinishOperations(t, log, dispatchID) {
		values = append(values, operation)
	}
	values = append(values, children...)
	commit := buildTestCommit(t, log, worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, values...))
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	_, err = protocol.AppendCommit(state, commit)
	return commit, err
}

func auditParent(t *testing.T) protocol.WorkDefinition {
	t.Helper()
	return testWork(t, "p", func(work *protocol.WorkDefinition) {
		work.Payload = json.RawMessage(`{"effect_contract":{"kind":"none"},"task":"audit pages"}`)
		work.Priority = 2
	})
}

func TestContinuationChildShape(t *testing.T) {
	parent := auditParent(t)
	child, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 2", Remaining: 1}, nil)
	require.NoError(t, err)
	require.Equal(t, "continuation:"+parent.WorkID, child.NodeKey)
	require.Equal(t, protocol.NodeID(parent.GraphID, child.NodeKey), child.WorkID)
	require.Equal(t, []protocol.Dependency{{Kind: "work", WorkID: parent.WorkID}}, child.DependsOn)
	require.Equal(t, parent.Priority, child.Priority)
	require.Equal(t, parent.Pool, child.Pool)
	require.JSONEq(t, string(parent.Payload), string(child.Payload))
	require.Nil(t, child.Tracker)
	require.Nil(t, child.ReplacementOf)

	gated, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "issue", Message: "Audit page 2"}, &testApproval)
	require.NoError(t, err)
	require.Equal(t, protocol.Dependency{Kind: "issue", Resource: &testApproval, Condition: "approved"}, gated.DependsOn[1])

	_, err = protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "issue", Message: "Audit page 2"}, nil)
	requireCode(t, err, "request_invalid")
	_, err = protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "issue", Message: "Audit page 2", Remaining: 1}, &testApproval)
	requireCode(t, err, "request_invalid")
}

func TestContinuationValidation(t *testing.T) {
	parent := auditParent(t)
	for _, tc := range []struct {
		name         string
		continuation protocol.WorkContinuation
		code         string
	}{
		{"blank message", protocol.WorkContinuation{Route: "workqueue", Message: " \t\u00a0\ufeff"}, "request_invalid"},
		{"unknown route", protocol.WorkContinuation{Route: "dispatch", Message: "next"}, "request_invalid"},
		{"remaining above bound", protocol.WorkContinuation{Route: "workqueue", Message: "next", Remaining: protocol.ContinuationRemainingMax + 1}, "request_invalid"},
		{"negative remaining", protocol.WorkContinuation{Route: "workqueue", Message: "next", Remaining: -1}, "request_invalid"},
		{"oversized Unicode message", protocol.WorkContinuation{Route: "workqueue", Message: strings.Repeat("é", protocol.ContinuationMessageBytes/2+1)}, "resource_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := protocol.ContinuationChild(parent, tc.continuation, nil)
			requireCode(t, err, tc.code)
		})
	}
	t.Run("payload and continuation share the payload budget", func(t *testing.T) {
		big := testWork(t, "big", func(work *protocol.WorkDefinition) {
			work.Payload = json.RawMessage(fmt.Sprintf(`{"task":%q}`, strings.Repeat("x", protocol.PayloadBytes-64)))
		})
		require.NoError(t, protocol.ValidateWork(big))
		_, err := protocol.ContinuationChild(big, protocol.WorkContinuation{Route: "workqueue", Message: strings.Repeat("y", 128)}, nil)
		requireCode(t, err, "resource_limit")
	})
	t.Run("a NEL-only message is nonblank as in JavaScript", func(t *testing.T) {
		_, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "workqueue", Message: "\u0085"}, nil)
		require.NoError(t, err)
	})
}

func TestContinuationFinishAdmitsChild(t *testing.T) {
	parent := auditParent(t)
	log, dispatchID, worker := boundParent(t, nil, parent, "201")
	child, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 2", Remaining: 1}, nil)
	require.NoError(t, err)
	commit, err := finishWithChild(t, log, dispatchID, worker, child)
	require.NoError(t, err)
	log = append(log, commit)
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	require.Equal(t, "completed", state.Works[parent.WorkID].State)
	require.Equal(t, "available", state.Works[child.WorkID].State)
	require.Equal(t, protocol.Position{Commit: len(log) - 1, Operation: 1}, state.Works[child.WorkID].Position)

	// The next normal dispatch assigns the successor with its continuation and the parent's results.
	log, childDispatch, _ := claimAndBind(t, log, "202", "22")
	state, err = protocol.Replay(log)
	require.NoError(t, err)
	assignment, err := protocol.AssignmentForDispatch(state, childDispatch)
	require.NoError(t, err)
	require.Len(t, assignment.Claims, 1)
	require.Equal(t, &protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 2", Remaining: 1}, assignment.Claims[0].Continuation)
	require.JSONEq(t, string(parent.Payload), string(assignment.Claims[0].Work))
	require.Equal(t, parent.WorkID, assignment.Claims[0].ResultRefs[0].WorkID)

	// A successor's own automatic hop must spend budget; zero cannot hand off.
	same, err := protocol.ContinuationChild(child, protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 3", Remaining: 1}, nil)
	require.NoError(t, err)
	_, err = finishWithChild(t, log, childDispatch, testWorker("22", 1), same)
	requireCode(t, err, "request_invalid")
	smaller, err := protocol.ContinuationChild(child, protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 3", Remaining: 0}, nil)
	require.NoError(t, err)
	_, err = finishWithChild(t, log, childDispatch, testWorker("22", 1), smaller)
	require.NoError(t, err)

	// Checkpoint restoration preserves the continuation member.
	checkpoint, err := protocol.CheckpointCommit(state, testReconciler, 1)
	require.NoError(t, err)
	restored, err := protocol.Replay([]protocol.QueueCommit{checkpoint})
	require.NoError(t, err)
	require.Equal(t, state.Works[child.WorkID].Continuation, restored.Works[child.WorkID].Continuation)
}

func TestContinuationFinishRejections(t *testing.T) {
	parent := auditParent(t)
	log, dispatchID, worker := boundParent(t, nil, parent, "201")
	child, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 2"}, nil)
	require.NoError(t, err)
	forged := child
	forged.WorkerProfile = "other"
	orphan := child
	orphan.DependsOn = []protocol.Dependency{}

	t.Run("capability widening", func(t *testing.T) {
		_, err := finishWithChild(t, log, dispatchID, worker, forged)
		requireCode(t, err, "request_invalid")
	})
	t.Run("missing predecessor", func(t *testing.T) {
		_, err := finishWithChild(t, log, dispatchID, worker, orphan)
		requireCode(t, err, "request_invalid")
	})
	t.Run("duplicate child", func(t *testing.T) {
		_, err := finishWithChild(t, log, dispatchID, worker, child, child)
		requireCode(t, err, "request_invalid")
	})
	t.Run("unpaired child", func(t *testing.T) {
		values := []any{child}
		for _, operation := range testFinishOperations(t, log, dispatchID) {
			values = append(values, operation)
		}
		commit := buildTestCommit(t, log, worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, mustOps(t, values...))
		state, err := protocol.Replay(log)
		require.NoError(t, err)
		_, err = protocol.AppendCommit(state, commit)
		requireCode(t, err, "request_invalid")
	})
	t.Run("pre-existing deterministic identity", func(t *testing.T) {
		preexisting := testSubmit(t, log, testWork(t, child.NodeKey, nil))
		_, err := finishWithChild(t, preexisting, dispatchID, worker, child)
		requireCode(t, err, "request_invalid")
	})
	t.Run("submit cannot mint a continuation", func(t *testing.T) {
		minted := child
		minted.DependsOn = []protocol.Dependency{}
		commit := buildTestCommit(t, log, testProducer, "submit", protocol.WorkIDsParameters{WorkIDs: []string{minted.WorkID}}, mustOps(t, minted))
		state, err := protocol.Replay(log)
		require.NoError(t, err)
		_, err = protocol.AppendCommit(state, commit)
		requireCode(t, err, "request_invalid")
	})
}

func TestContinuationIssueApproval(t *testing.T) {
	parent := auditParent(t)
	log, dispatchID, worker := boundParent(t, nil, parent, "201")
	child, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "issue", Message: "Audit page 2"}, &testApproval)
	require.NoError(t, err)
	commit, err := finishWithChild(t, log, dispatchID, worker, child)
	require.NoError(t, err)
	log = append(log, commit)
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	decision, err := protocol.PlanDispatch(state, testDispatchParameters(nil), "request:planning")
	require.NoError(t, err)
	require.Empty(t, decision.Operations, "an unapproved successor is not schedulable")

	claim := protocol.ClaimOperation{Kind: "Claim", WorkID: child.WorkID, ClaimID: "c_premature", DispatchID: "d_premature", Handle: "h1"}
	completed := protocol.ObservationOperation{Kind: "Observation", ObservationID: "o-completed", Resource: testApproval, Condition: "completed", State: "ready", StateReason: "completed"}
	approved := protocol.ObservationOperation{Kind: "Observation", ObservationID: "o-approved", Resource: testApproval, Condition: "approved", State: "ready", StateReason: "completed", ApprovedBy: "583231"}
	dispatchNext := func(operations ...any) error {
		_, err := protocol.AppendCommit(state, buildTestCommit(t, log, testDispatcher, "dispatch_next", testDispatchParameters(nil), mustOps(t, operations...)))
		return err
	}
	requireCode(t, dispatchNext(claim), "approval_required")
	requireCode(t, dispatchNext(completed, claim), "approval_required")
	require.NoError(t, dispatchNext(approved, claim))

	for _, tc := range []struct {
		name        string
		observation protocol.ObservationOperation
	}{
		{"approved_by on a completed gate", protocol.ObservationOperation{Kind: "Observation", ObservationID: "o", Resource: testApproval, Condition: "completed", State: "ready", StateReason: "completed", ApprovedBy: "1"}},
		{"approved_by on a waiting approval", protocol.ObservationOperation{Kind: "Observation", ObservationID: "o", Resource: testApproval, Condition: "approved", State: "waiting", ApprovedBy: "1"}},
		{"ready approval without approver", protocol.ObservationOperation{Kind: "Observation", ObservationID: "o", Resource: testApproval, Condition: "approved", State: "ready", StateReason: "completed"}},
		{"ready approval closed as not planned", protocol.ObservationOperation{Kind: "Observation", ObservationID: "o", Resource: testApproval, Condition: "approved", State: "ready", StateReason: "not_planned", ApprovedBy: "1"}},
		{"non-decimal approver", protocol.ObservationOperation{Kind: "Observation", ObservationID: "o", Resource: testApproval, Condition: "approved", State: "ready", StateReason: "completed", ApprovedBy: "octocat"}},
	} {
		t.Run(tc.name, func(t *testing.T) { requireCode(t, dispatchNext(tc.observation), "observation_invalid") })
	}

	t.Run("one successor per approval Issue", func(t *testing.T) {
		other := testWork(t, "q", nil)
		log, dispatchID, worker := boundParent(t, log, other, "203")
		second, err := protocol.ContinuationChild(other, protocol.WorkContinuation{Route: "issue", Message: "again"}, &testApproval)
		require.NoError(t, err)
		_, err = finishWithChild(t, log, dispatchID, worker, second)
		requireCode(t, err, "issue_binding_conflict")
	})
}

// A pool at the hard pending ceiling can still replace a completed parent with its successor.
func TestContinuationReplacesPendingSlot(t *testing.T) {
	parent := auditParent(t)
	fillers := []protocol.WorkDefinition{}
	for index := range protocol.MaxPendingWork - 1 {
		fillers = append(fillers, testWork(t, fmt.Sprintf("filler-%d", index), func(work *protocol.WorkDefinition) { work.GraphID, work.Priority = "fillers", 5 }))
	}
	log := testSubmit(t, nil, parent)
	for start := 0; start < len(fillers); start += protocol.OperationsPerCommit {
		log = testSubmit(t, log, fillers[start:min(start+protocol.OperationsPerCommit, len(fillers))]...)
	}
	full, err := protocol.Replay(log)
	require.NoError(t, err)
	require.Equal(t, protocol.MaxPendingWork, full.Stats.Available)
	overflow := testWork(t, "overflow", nil)
	_, err = protocol.AppendCommit(full, buildTestCommit(t, log, testProducer, "submit", protocol.WorkIDsParameters{WorkIDs: []string{overflow.WorkID}}, mustOps(t, overflow)))
	requireCode(t, err, "resource_limit")

	log, dispatchID, worker := claimAndBind(t, log, "201", "21")
	child, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "workqueue", Message: "Audit page 2"}, nil)
	require.NoError(t, err)
	_, err = finishWithChild(t, log, dispatchID, worker, child)
	require.NoError(t, err, "the Completion frees the slot its successor takes")

	t.Run("continuation child inherits parent deadline", func(t *testing.T) {
		withDeadline := testWork(t, "deadlined", func(w *protocol.WorkDefinition) { w.Deadline = 30 })
		inherited, err := protocol.ContinuationChild(withDeadline, protocol.WorkContinuation{Route: "workqueue", Message: "next", Remaining: 1}, nil)
		require.NoError(t, err)
		require.Equal(t, 30, inherited.Deadline)
	})
}
