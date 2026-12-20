package cli

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// workQueueFixtureAppend commits one request to ledger through the Go engine and
// returns the extended ledger, the commit and, when plan is set, the planned
// dispatch_next Claims' Dispatch IDs.
func workQueueFixtureAppend(ledger string, actor protocol.Actor, kind string, parameters any, values []any, plan bool, at int64) (string, protocol.QueueCommit, []string, error) {
	state, err := workQueueFixtureReplay(ledger)
	if err != nil {
		return "", protocol.QueueCommit{}, nil, err
	}
	request, err := protocol.NewRequest(kind, actor, parameters)
	if err != nil {
		return "", protocol.QueueCommit{}, nil, err
	}
	var dispatches []string
	if plan {
		decision, err := protocol.PlanDispatch(state, parameters.(protocol.DispatchParameters), request.ID)
		if err != nil {
			return "", protocol.QueueCommit{}, nil, err
		}
		values = values[:0]
		for _, claim := range decision.Operations {
			values = append(values, claim)
		}
		dispatches = decision.Dispatches
	}
	operations := make([]protocol.Operation, 0, len(values))
	for _, value := range values {
		operation, err := protocol.Op(value)
		if err != nil {
			return "", protocol.QueueCommit{}, nil, err
		}
		operations = append(operations, operation)
	}
	commit := protocol.BuildCommit(state, actor, request, operations, at)
	if _, err := protocol.AppendCommit(state, commit); err != nil {
		return "", protocol.QueueCommit{}, nil, err
	}
	line, err := protocol.CanonicalValue(commit)
	if err != nil {
		return "", protocol.QueueCommit{}, nil, err
	}
	return ledger + string(line) + "\n", commit, dispatches, nil
}

func workQueueFixtureReplay(ledger string) (protocol.Projection, error) {
	if ledger == "" {
		return protocol.NewProjection(), nil
	}
	return protocol.ReplayLedger([]byte(ledger))
}

func workQueueTestNodeID(_ testing.TB, graphID, nodeKey string) string {
	return protocol.NodeID(graphID, nodeKey)
}

// workQueueSerialized is the canonical projection, for immutability assertions.
func workQueueSerialized(t testing.TB, state protocol.Projection) string {
	t.Helper()
	data, err := protocol.SerializeProjection(state)
	require.NoError(t, err)
	return string(data)
}

func workQueueParseCommits(t testing.TB, ledger string) []protocol.QueueCommit {
	t.Helper()
	var commits []protocol.QueueCommit
	for line := range strings.SplitSeq(strings.TrimSpace(ledger), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var commit protocol.QueueCommit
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
	workQueueTestProducer   = protocol.Actor{Role: "producer", Repository: workQueueTestRepository, Workflow: ".github/workflows/producer.lock.yml", RunID: "10", RunAttempt: 1}
	workQueueTestDispatcher = protocol.Actor{Role: "dispatcher", Repository: workQueueTestRepository, Workflow: ".github/workflows/dispatcher.lock.yml", RunID: "100", RunAttempt: 1}
	workQueueTestAdmin      = protocol.Actor{Role: "administrator", Repository: workQueueTestRepository}
)

func workQueueTestWorker(runID string) protocol.Actor {
	return protocol.Actor{Role: "worker", Repository: workQueueTestRepository, Workflow: workQueueTestWorkerWorkflow, RunID: runID, RunAttempt: 1}
}

func newWorkQueueTestLog(t testing.TB) *workQueueTestLog {
	t.Helper()
	return &workQueueTestLog{t: t, at: 1000}
}

// work returns a default-pool Work definition for key; mutate may adjust it.
func (l *workQueueTestLog) work(key string, mutate func(*protocol.WorkDefinition)) protocol.WorkDefinition {
	l.t.Helper()
	payload, err := json.Marshal(map[string]string{"task": key})
	require.NoError(l.t, err)
	work := protocol.WorkDefinition{Kind: "Work", GraphID: "graph", NodeKey: key, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []protocol.Dependency{}}
	if mutate != nil {
		mutate(&work)
	}
	work.WorkID = workQueueTestNodeID(l.t, work.GraphID, work.NodeKey)
	return work
}

func (l *workQueueTestLog) state() protocol.Projection {
	l.t.Helper()
	if l.ledger == "" {
		return protocol.Projection{}
	}
	state, err := workqueue.ReplayLog(l.t.Context(), []byte(l.ledger))
	require.NoError(l.t, err)
	return state
}

// append commits one request with the given operations and returns its commit.
func (l *workQueueTestLog) append(actor protocol.Actor, kind string, parameters any, values ...any) protocol.QueueCommit {
	l.t.Helper()
	l.at += 1000
	ledger, commit, _, err := workQueueFixtureAppend(l.ledger, actor, kind, parameters, values, false, l.at)
	require.NoError(l.t, err)
	l.ledger = ledger
	l.count++
	return commit
}

func (l *workQueueTestLog) submit(works ...protocol.WorkDefinition) []string {
	l.t.Helper()
	ids := make([]string, 0, len(works))
	values := make([]any, 0, len(works))
	for _, work := range works {
		ids = append(ids, work.WorkID)
		values = append(values, work)
	}
	l.append(workQueueTestProducer, "submit", protocol.WorkIDsParameters{WorkIDs: ids}, values...)
	return ids
}

// dispatch plans and commits one dispatch_next for the default pool as a new
// dispatcher run; it returns the created dispatch IDs in creation order.
func (l *workQueueTestLog) dispatch(maxClaims int) []string {
	l.t.Helper()
	parameters := protocol.DispatchParameters{Pool: "default", MaxClaims: maxClaims, MaxDispatches: maxClaims, Concurrency: 16,
		Profiles: map[string]protocol.DispatchProfile{"worker": {Workflow: workQueueTestWorkerWorkflow}}}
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
	l.append(dispatcher, "launch", protocol.DispatchIDParameters{DispatchID: dispatchID},
		protocol.DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: strings.Repeat("c", 40)})
}

func (l *workQueueTestLog) bind(dispatchID string, worker protocol.Actor) {
	l.t.Helper()
	l.append(worker, "bind", protocol.DispatchIDParameters{DispatchID: dispatchID},
		protocol.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: worker.RunID, RunAttempt: worker.RunAttempt})
}

// finish completes the open Claim of a bound dispatch.
func (l *workQueueTestLog) finish(dispatchID string, worker protocol.Actor) {
	l.t.Helper()
	state := l.state()
	values := []any{}
	if dispatch := state.Dispatches[dispatchID]; dispatch != nil {
		if claim := state.Claims[dispatch.Claims[0]]; claim != nil && claim.State == "open" {
			values = append(values, protocol.CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
		}
	}
	l.append(worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, values...)
}

func (l *workQueueTestLog) release(dispatchID, reason string) {
	l.t.Helper()
	l.append(workQueueTestAdmin, "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: reason},
		protocol.ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: reason})
}

func (l *workQueueTestLog) cancel(workIDs ...string) {
	l.t.Helper()
	values := make([]any, 0, len(workIDs))
	for _, id := range workIDs {
		values = append(values, protocol.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: "operator"})
	}
	l.append(workQueueTestAdmin, "cancel_work", protocol.CancelWorkParameters{WorkIDs: workIDs, Reason: "operator"}, values...)
}

func (l *workQueueTestLog) assignment(dispatchID string) protocol.Assignment {
	l.t.Helper()
	assignment, err := protocol.AssignmentForDispatch(l.state(), dispatchID)
	require.NoError(l.t, err)
	return assignment
}

func (l *workQueueTestLog) checkpoint(actor protocol.Actor, at int64) (string, protocol.QueueCommit) {
	l.t.Helper()
	commit, err := protocol.CheckpointCommit(l.state(), actor, at)
	require.NoError(l.t, err)
	line, err := protocol.CanonicalValue(commit)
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
	buildWork := func(key string) (protocol.WorkDefinition, error) {
		payload, err := json.Marshal(map[string]string{"task": key})
		if err != nil {
			return protocol.WorkDefinition{}, err
		}
		return protocol.WorkDefinition{
			Kind: "Work", WorkID: protocol.NodeID("graph", key), GraphID: "graph", NodeKey: key,
			Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: payload, DependsOn: []protocol.Dependency{},
		}, nil
	}
	ledger := ""
	count := 0
	at := int64(1000)
	appendOp := func(actor protocol.Actor, kind string, params any, ops ...any) error {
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
		parameters := protocol.DispatchParameters{Pool: "default", MaxClaims: 1, MaxDispatches: 1, Concurrency: 16,
			Profiles: map[string]protocol.DispatchProfile{"worker": {Workflow: workQueueTestWorkerWorkflow}}}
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
	works := make([]protocol.WorkDefinition, 0, len(keys))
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
	if err := appendOp(workQueueTestProducer, "submit", protocol.WorkIDsParameters{WorkIDs: workIDs}, ops...); err != nil {
		return workQueueMixedData{}, err
	}
	done, err := dispatchOne()
	if err != nil {
		return workQueueMixedData{}, err
	}
	dispDone := workQueueTestDispatcher
	dispDone.RunID = strconv.Itoa(100 + 1)
	if err := appendOp(dispDone, "launch", protocol.DispatchIDParameters{DispatchID: done},
		protocol.DispatchOperation{Kind: "Dispatch", DispatchID: done, State: "started", RunID: "201", Revision: strings.Repeat("c", 40)}); err != nil {
		return workQueueMixedData{}, err
	}
	w201 := workQueueTestWorker("201")
	if err := appendOp(w201, "bind", protocol.DispatchIDParameters{DispatchID: done},
		protocol.BoundOperation{Kind: "Bound", DispatchID: done, RunID: w201.RunID, RunAttempt: w201.RunAttempt}); err != nil {
		return workQueueMixedData{}, err
	}
	doneState, err := workQueueFixtureReplay(ledger)
	if err != nil {
		return workQueueMixedData{}, err
	}
	doneAssign, err := protocol.AssignmentForDispatch(doneState, done)
	if err != nil {
		return workQueueMixedData{}, err
	}
	doneClaim := doneAssign.Claims[0]
	if err := appendOp(w201, "finish", protocol.DispatchIDParameters{DispatchID: done},
		protocol.CompletionOperation{Kind: "Completion", WorkID: doneClaim.WorkID, ClaimID: doneClaim.ClaimID, DispatchID: done, ClaimHandle: doneClaim.Handle, Effects: json.RawMessage("[]")}); err != nil {
		return workQueueMixedData{}, err
	}
	running, err := dispatchOne()
	if err != nil {
		return workQueueMixedData{}, err
	}
	dispRun := workQueueTestDispatcher
	dispRun.RunID = strconv.Itoa(100 + count - 1)
	if err := appendOp(dispRun, "launch", protocol.DispatchIDParameters{DispatchID: running},
		protocol.DispatchOperation{Kind: "Dispatch", DispatchID: running, State: "started", RunID: "202", Revision: strings.Repeat("c", 40)}); err != nil {
		return workQueueMixedData{}, err
	}
	w202 := workQueueTestWorker("202")
	if err := appendOp(w202, "bind", protocol.DispatchIDParameters{DispatchID: running},
		protocol.BoundOperation{Kind: "Bound", DispatchID: running, RunID: w202.RunID, RunAttempt: w202.RunAttempt}); err != nil {
		return workQueueMixedData{}, err
	}
	if err := appendOp(workQueueTestAdmin, "cancel_work", protocol.CancelWorkParameters{WorkIDs: []string{works[3].WorkID}, Reason: "operator"},
		protocol.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: works[3].WorkID, Reason: "operator"}); err != nil {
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
