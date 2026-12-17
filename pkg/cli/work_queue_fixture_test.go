package cli

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/stretchr/testify/require"
)

// workQueueFixtureAppend commits one request to ledger through the Go engine and
// returns the extended ledger, the commit and, when plan is set, the planned
// dispatch_next Claims' Dispatch IDs.
func workQueueFixtureAppend(ledger string, actor workqueue.Actor, kind string, parameters any, values []any, plan bool, at int64) (string, workqueue.QueueCommit, []string, error) {
	state, err := workQueueFixtureReplay(ledger)
	if err != nil {
		return "", workqueue.QueueCommit{}, nil, err
	}
	request, err := workqueue.NewRequest(kind, actor, parameters)
	if err != nil {
		return "", workqueue.QueueCommit{}, nil, err
	}
	var dispatches []string
	if plan {
		decision, err := workqueue.PlanDispatch(state, parameters.(workqueue.DispatchParameters), request.ID)
		if err != nil {
			return "", workqueue.QueueCommit{}, nil, err
		}
		values = values[:0]
		for _, claim := range decision.Operations {
			values = append(values, claim)
		}
		dispatches = decision.Dispatches
	}
	operations := make([]workqueue.Operation, 0, len(values))
	for _, value := range values {
		operation, err := workqueue.Op(value)
		if err != nil {
			return "", workqueue.QueueCommit{}, nil, err
		}
		operations = append(operations, operation)
	}
	commit := workqueue.BuildCommit(state, actor, request, operations, at)
	if _, err := workqueue.AppendCommit(state, commit); err != nil {
		return "", workqueue.QueueCommit{}, nil, err
	}
	line, err := workqueue.CanonicalValue(commit)
	if err != nil {
		return "", workqueue.QueueCommit{}, nil, err
	}
	return ledger + string(line) + "\n", commit, dispatches, nil
}

func workQueueFixtureReplay(ledger string) (workqueue.Projection, error) {
	if ledger == "" {
		return workqueue.NewProjection(), nil
	}
	return workqueue.ReplayLedger([]byte(ledger))
}

func workQueueTestNodeID(_ testing.TB, graphID, nodeKey string) string {
	return workqueue.NodeID(graphID, nodeKey)
}

// workQueueSerialized is the canonical projection, for immutability assertions.
func workQueueSerialized(t testing.TB, state workqueue.Projection) string {
	t.Helper()
	data, err := workqueue.SerializeProjection(state)
	require.NoError(t, err)
	return string(data)
}

func workQueueParseCommits(t testing.TB, ledger string) []workqueue.QueueCommit {
	t.Helper()
	var commits []workqueue.QueueCommit
	for line := range strings.SplitSeq(strings.TrimSpace(ledger), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var commit workqueue.QueueCommit
		require.NoError(t, json.Unmarshal([]byte(line), &commit))
		commits = append(commits, commit)
	}
	return commits
}

// workQueueTestLog builds valid ledgers for CLI tests through the protocol
// engine, so every fixture replays exactly like a published branch.
type workQueueTestLog struct {
	t      testing.TB
	ledger string
	count  int
	at     int64
}

const workQueueTestRepository = "owner/repo"
const workQueueTestWorkerWorkflow = ".github/workflows/worker.lock.yml"

var (
	workQueueTestProducer   = workqueue.Actor{Role: "producer", Repository: workQueueTestRepository, Workflow: ".github/workflows/producer.lock.yml", RunID: "10", RunAttempt: 1}
	workQueueTestDispatcher = workqueue.Actor{Role: "dispatcher", Repository: workQueueTestRepository, Workflow: ".github/workflows/dispatcher.lock.yml", RunID: "100", RunAttempt: 1}
	workQueueTestAdmin      = workqueue.Actor{Role: "administrator", Repository: workQueueTestRepository}
)

func workQueueTestWorker(runID string) workqueue.Actor {
	return workqueue.Actor{Role: "worker", Repository: workQueueTestRepository, Workflow: workQueueTestWorkerWorkflow, RunID: runID, RunAttempt: 1}
}

func newWorkQueueTestLog(t testing.TB) *workQueueTestLog {
	t.Helper()
	return &workQueueTestLog{t: t, at: 1000}
}

// work returns a default-pool Work definition for key; mutate may adjust it.
func (l *workQueueTestLog) work(key string, mutate func(*workqueue.WorkDefinition)) workqueue.WorkDefinition {
	l.t.Helper()
	payload, err := json.Marshal(map[string]string{"task": key})
	require.NoError(l.t, err)
	work := workqueue.WorkDefinition{Kind: "Work", GraphID: "graph", NodeKey: key, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []workqueue.Dependency{}}
	if mutate != nil {
		mutate(&work)
	}
	work.WorkID = workQueueTestNodeID(l.t, work.GraphID, work.NodeKey)
	return work
}

func (l *workQueueTestLog) state() workqueue.Projection {
	l.t.Helper()
	if l.ledger == "" {
		return workqueue.Projection{}
	}
	state, err := workqueue.ReplayLog(l.t.Context(), []byte(l.ledger))
	require.NoError(l.t, err)
	return state
}

// append commits one request with the given operations and returns its commit.
func (l *workQueueTestLog) append(actor workqueue.Actor, kind string, parameters any, values ...any) workqueue.QueueCommit {
	l.t.Helper()
	l.at += 1000
	ledger, commit, _, err := workQueueFixtureAppend(l.ledger, actor, kind, parameters, values, false, l.at)
	require.NoError(l.t, err)
	l.ledger = ledger
	l.count++
	return commit
}

func (l *workQueueTestLog) submit(works ...workqueue.WorkDefinition) []string {
	l.t.Helper()
	ids := make([]string, 0, len(works))
	values := make([]any, 0, len(works))
	for _, work := range works {
		ids = append(ids, work.WorkID)
		values = append(values, work)
	}
	l.append(workQueueTestProducer, "submit", workqueue.WorkIDsParameters{WorkIDs: ids}, values...)
	return ids
}

// dispatch plans and commits one dispatch_next for the default pool as a new
// dispatcher run; it returns the created dispatch IDs in creation order.
func (l *workQueueTestLog) dispatch(maxClaims int) []string {
	l.t.Helper()
	parameters := workqueue.DispatchParameters{Pool: "default", MaxClaims: maxClaims, MaxDispatches: maxClaims, Concurrency: 16,
		Profiles: map[string]workqueue.DispatchProfile{"worker": {Workflow: workQueueTestWorkerWorkflow}}}
	dispatcher := workQueueTestDispatcher
	dispatcher.RunID = strconv.Itoa(100 + l.count)
	l.at += 1000
	ledger, _, dispatches, err := workQueueFixtureAppend(l.ledger, dispatcher, "dispatch_next", parameters, nil, true, l.at)
	require.NoError(l.t, err)
	require.NotEmpty(l.t, dispatches, "fixture dispatch must claim Work")
	l.ledger = ledger
	l.count++
	return dispatches
}

// launch records the launch of worker run runID for a Dispatch by the dispatcher attempt
// that reserved it, the only actor replay lets record it.
func (l *workQueueTestLog) launch(dispatchID, runID string) {
	l.t.Helper()
	dispatch := l.state().Dispatches[dispatchID]
	require.NotNil(l.t, dispatch)
	dispatcher := workQueueTestDispatcher
	dispatcher.RunID, dispatcher.RunAttempt = dispatch.ReservedBy.RunID, dispatch.ReservedBy.RunAttempt
	l.append(dispatcher, "launch", workqueue.DispatchIDParameters{DispatchID: dispatchID},
		workqueue.DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: strings.Repeat("c", 40)})
}

func (l *workQueueTestLog) bind(dispatchID string, worker workqueue.Actor) {
	l.t.Helper()
	l.append(worker, "bind", workqueue.DispatchIDParameters{DispatchID: dispatchID},
		workqueue.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: worker.RunID, RunAttempt: worker.RunAttempt})
}

// finish completes the open Claim of a bound dispatch.
func (l *workQueueTestLog) finish(dispatchID string, worker workqueue.Actor) {
	l.t.Helper()
	state := l.state()
	values := []any{}
	if dispatch := state.Dispatches[dispatchID]; dispatch != nil {
		if claim := state.Claims[dispatch.Claims[0]]; claim != nil && claim.State == "open" {
			values = append(values, workqueue.CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
		}
	}
	l.append(worker, "finish", workqueue.DispatchIDParameters{DispatchID: dispatchID}, values...)
}

func (l *workQueueTestLog) release(dispatchID, reason string) {
	l.t.Helper()
	l.append(workQueueTestAdmin, "release", workqueue.ReleaseParameters{DispatchID: dispatchID, Reason: reason},
		workqueue.ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: reason})
}

func (l *workQueueTestLog) cancel(workIDs ...string) {
	l.t.Helper()
	values := make([]any, 0, len(workIDs))
	for _, id := range workIDs {
		values = append(values, workqueue.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: "operator"})
	}
	l.append(workQueueTestAdmin, "cancel_work", workqueue.CancelWorkParameters{WorkIDs: workIDs, Reason: "operator"}, values...)
}

func (l *workQueueTestLog) assignment(dispatchID string) workqueue.Assignment {
	l.t.Helper()
	assignment, err := workqueue.AssignmentForDispatch(l.state(), dispatchID)
	require.NoError(l.t, err)
	return assignment
}

func (l *workQueueTestLog) checkpoint(actor workqueue.Actor, at int64) (string, workqueue.QueueCommit) {
	l.t.Helper()
	commit, err := workqueue.CheckpointCommit(l.state(), actor, at)
	require.NoError(l.t, err)
	line, err := workqueue.CanonicalValue(commit)
	require.NoError(l.t, err)
	return string(line) + "\n", commit
}

func (l *workQueueTestLog) jsonl() string {
	return l.ledger
}

type workQueueMixedData struct {
	ledger string
	count  int
	ids    map[string]string
}

var workQueueMixedFixtureData = sync.OnceValues(func() (workQueueMixedData, error) {
	buildWork := func(key string) (workqueue.WorkDefinition, error) {
		payload, err := json.Marshal(map[string]string{"task": key})
		if err != nil {
			return workqueue.WorkDefinition{}, err
		}
		return workqueue.WorkDefinition{
			Kind: "Work", WorkID: workqueue.NodeID("graph", key), GraphID: "graph", NodeKey: key,
			Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []workqueue.Dependency{},
		}, nil
	}
	ledger := ""
	count := 0
	at := int64(1000)
	appendOp := func(actor workqueue.Actor, kind string, params any, ops ...any) error {
		at += 1000
		next, _, _, err := workQueueFixtureAppend(ledger, actor, kind, params, ops, false, at)
		if err != nil {
			return err
		}
		ledger = next
		count++
		return nil
	}
	dispatchOne := func() (string, error) {
		parameters := workqueue.DispatchParameters{Pool: "default", MaxClaims: 1, MaxDispatches: 1, Concurrency: 16,
			Profiles: map[string]workqueue.DispatchProfile{"worker": {Workflow: workQueueTestWorkerWorkflow}}}
		dispatcher := workQueueTestDispatcher
		dispatcher.RunID = strconv.Itoa(100 + count)
		at += 1000
		next, _, dispatches, err := workQueueFixtureAppend(ledger, dispatcher, "dispatch_next", parameters, nil, true, at)
		if err != nil {
			return "", err
		}
		ledger = next
		count++
		return dispatches[0], nil
	}

	keys := []string{"done", "running", "waiting", "dropped"}
	works := make([]workqueue.WorkDefinition, 0, len(keys))
	workIDs := make([]string, 0, len(keys))
	ops := make([]any, 0, len(keys))
	for _, k := range keys {
		w, err := buildWork(k)
		if err != nil {
			return workQueueMixedData{}, err
		}
		works = append(works, w)
		workIDs = append(workIDs, w.WorkID)
		ops = append(ops, w)
	}
	if err := appendOp(workQueueTestProducer, "submit", workqueue.WorkIDsParameters{WorkIDs: workIDs}, ops...); err != nil {
		return workQueueMixedData{}, err
	}
	done, err := dispatchOne()
	if err != nil {
		return workQueueMixedData{}, err
	}
	dispDone := workQueueTestDispatcher
	dispDone.RunID = strconv.Itoa(100 + 1)
	if err := appendOp(dispDone, "launch", workqueue.DispatchIDParameters{DispatchID: done},
		workqueue.DispatchOperation{Kind: "Dispatch", DispatchID: done, State: "started", RunID: "201", Revision: strings.Repeat("c", 40)}); err != nil {
		return workQueueMixedData{}, err
	}
	w201 := workQueueTestWorker("201")
	if err := appendOp(w201, "bind", workqueue.DispatchIDParameters{DispatchID: done},
		workqueue.BoundOperation{Kind: "Bound", DispatchID: done, RunID: w201.RunID, RunAttempt: w201.RunAttempt}); err != nil {
		return workQueueMixedData{}, err
	}
	doneState, err := workQueueFixtureReplay(ledger)
	if err != nil {
		return workQueueMixedData{}, err
	}
	doneAssign, err := workqueue.AssignmentForDispatch(doneState, done)
	if err != nil {
		return workQueueMixedData{}, err
	}
	doneClaim := doneAssign.Claims[0]
	if err := appendOp(w201, "finish", workqueue.DispatchIDParameters{DispatchID: done},
		workqueue.CompletionOperation{Kind: "Completion", WorkID: doneClaim.WorkID, ClaimID: doneClaim.ClaimID, DispatchID: done, ClaimHandle: doneClaim.Handle, Effects: json.RawMessage("[]")}); err != nil {
		return workQueueMixedData{}, err
	}
	running, err := dispatchOne()
	if err != nil {
		return workQueueMixedData{}, err
	}
	dispRun := workQueueTestDispatcher
	dispRun.RunID = strconv.Itoa(100 + count - 1)
	if err := appendOp(dispRun, "launch", workqueue.DispatchIDParameters{DispatchID: running},
		workqueue.DispatchOperation{Kind: "Dispatch", DispatchID: running, State: "started", RunID: "202", Revision: strings.Repeat("c", 40)}); err != nil {
		return workQueueMixedData{}, err
	}
	w202 := workQueueTestWorker("202")
	if err := appendOp(w202, "bind", workqueue.DispatchIDParameters{DispatchID: running},
		workqueue.BoundOperation{Kind: "Bound", DispatchID: running, RunID: w202.RunID, RunAttempt: w202.RunAttempt}); err != nil {
		return workQueueMixedData{}, err
	}
	if err := appendOp(workQueueTestAdmin, "cancel_work", workqueue.CancelWorkParameters{WorkIDs: []string{works[3].WorkID}, Reason: "operator"},
		workqueue.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: works[3].WorkID, Reason: "operator"}); err != nil {
		return workQueueMixedData{}, err
	}
	return workQueueMixedData{
		ledger: ledger,
		count:  count,
		ids: map[string]string{
			"done": works[0].WorkID, "running": works[1].WorkID, "waiting": works[2].WorkID, "dropped": works[3].WorkID,
			"done_dispatch": done, "running_dispatch": running,
		},
	}, nil
})

// workQueueMixedFixture returns a ledger with Work in every state: one completed,
// one claimed and bound, one available, and one cancelled.
func workQueueMixedFixture(t testing.TB) (*workQueueTestLog, map[string]string) {
	t.Helper()
	data, err := workQueueMixedFixtureData()
	require.NoError(t, err)
	return &workQueueTestLog{t: t, ledger: data.ledger, count: data.count, at: 1000 + int64(data.count)*1000}, maps.Clone(data.ids)
}
