package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// maxInputJSONBytes bounds operator-supplied payload and graph files.
const maxInputJSONBytes = 4 * 1024 * 1024

// readBoundedInput applies the operator input bounds: size first, then fatal UTF-8.
func readBoundedInput(data []byte, limit int, limitCode, invalidCode string) error {
	if len(data) > limit {
		return protocol.QueueError(limitCode, "input exceeds %d bytes", limit)
	}
	if !utf8.Valid(data) {
		return protocol.QueueError(invalidCode, "input must be valid UTF-8")
	}
	return nil
}

// Render returns the kanban board of one pool of the queue branch.
func (b Branch) Render(ctx context.Context, pool string) (string, error) {
	snapshot, err := b.Read(ctx)
	if err != nil {
		return "", err
	}
	return renderPool(snapshot.State, pool), nil
}

// submit publishes complete Work operations; Work already in the ledger is skipped.
func (b Branch) submit(ctx context.Context, actor protocol.Actor, works []any) (Publication, error) {
	if len(works) == 0 || len(works) > protocol.OperationsPerCommit {
		return Publication{}, protocol.QueueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations")
	}
	workIDs := make([]string, len(works))
	operations := make([]protocol.Operation, len(works))
	for index, value := range works {
		node, err := protocol.ValidateWorkValue(value)
		if err != nil {
			return Publication{}, err
		}
		workID, ok := node["work_id"].(string)
		if !ok {
			return Publication{}, protocol.PlainError("work_id_invalid")
		}
		workIDs[index] = workID
		data, err := protocol.CanonicalGeneric(value)
		if err != nil {
			return Publication{}, err
		}
		operations[index] = data
	}
	publication, err := b.Publish(ctx, actor, "submit", protocol.WorkIDsParameters{WorkIDs: workIDs}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		return protocol.SubmitOperations(state, workIDs, operations), nil
	})
	if err != nil {
		return Publication{}, err
	}
	publication.WorkIDs = workIDs
	return publication, nil
}

// SubmitWork publishes one independent Work built from a JSON payload.
func (b Branch) SubmitWork(ctx context.Context, actor protocol.Actor, request protocol.NewWorkRequest) (Publication, error) {
	if err := readBoundedInput(request.Payload, maxInputJSONBytes, "resource_limit", "request_invalid"); err != nil {
		return Publication{}, err
	}
	if len(request.BlockedBy) > 0 && request.GraphID == nil {
		payload, err := protocol.Canonical(request.Payload)
		if err != nil {
			return Publication{}, err
		}
		snapshot, err := b.Read(ctx)
		if err != nil {
			return Publication{}, err
		}
		blocker := snapshot.State.Works[request.BlockedBy[0]]
		if blocker == nil {
			return Publication{}, protocol.QueueError("dependency_invalid", "unknown blocker Work %s", strconv.Quote(request.BlockedBy[0]))
		}
		graphID := blocker.GraphID
		request.GraphID = &graphID
		if request.Pool == "" {
			request.Pool = blocker.Pool
		}
		if request.NodeKey == "" {
			request.NodeKey = protocol.HashBytes(payload)
		}
		request.Payload = payload
	}
	work, err := protocol.BuildWork(request)
	if err != nil {
		return Publication{}, err
	}
	value, err := protocol.GenericValue(work)
	if err != nil {
		return Publication{}, err
	}
	return b.submit(ctx, actor, []any{value})
}

// SubmitGraph publishes a JSON array of 1..256 complete Work operations.
func (b Branch) SubmitGraph(ctx context.Context, actor protocol.Actor, works []byte) (Publication, error) {
	if err := readBoundedInput(works, maxInputJSONBytes, "resource_limit", "graph_invalid"); err != nil {
		return Publication{}, err
	}
	value, err := protocol.DecodeStrict(works)
	if err != nil {
		return Publication{}, err
	}
	nodes, ok := value.([]any)
	if !ok {
		return Publication{}, protocol.QueueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations")
	}
	return b.submit(ctx, actor, nodes)
}

// CancelWork cancels Work as operator. availableOnly skips Work that is absent or
// not available instead of rejecting the request.
func (b Branch) CancelWork(ctx context.Context, actor protocol.Actor, workIDs []string, reason string, availableOnly bool) (Publication, error) {
	if workIDs == nil {
		workIDs = []string{}
	}
	return b.Publish(ctx, actor, "cancel_work", protocol.CancelWorkParameters{WorkIDs: workIDs, Reason: reason}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		return protocol.CancelOperations(state, workIDs, reason, availableOnly)
	})
}

// Release releases one Dispatch as operator, cancelling Work whose attempts are exhausted.
func (b Branch) Release(ctx context.Context, actor protocol.Actor, dispatchID, reason string, attempts protocol.MaxAttempts) (Publication, error) {
	return b.Publish(ctx, actor, "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: reason}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		dispatch := state.Dispatches[dispatchID]
		if dispatch == nil {
			return nil, protocol.QueueError("dispatch_missing", "unknown dispatch %s", strconv.Quote(dispatchID))
		}
		return protocol.ReleaseOperations(state, dispatchID, reason, attempts), nil
	})
}

// ReplayLog replays operator-supplied ledger bytes.
func ReplayLog(_ context.Context, data []byte) (protocol.Projection, error) {
	if err := readBoundedInput(data, protocol.LedgerBytes, "resource_limit", "ledger_invalid"); err != nil {
		return protocol.Projection{}, err
	}
	return protocol.ReplayLedger(data)
}

// RenderLog renders one pool of operator-supplied ledger bytes.
func RenderLog(ctx context.Context, data []byte, pool string) (string, error) {
	state, err := ReplayLog(ctx, data)
	if err != nil {
		return "", err
	}
	return renderPool(state, pool), nil
}

// PredictionRequest bounds a dispatch prediction over a captured snapshot.
type PredictionRequest struct {
	Pool          string
	MaxClaims     int
	MaxDispatches int
	Concurrency   int
}

// Prediction is the dispatch_next decision a captured snapshot implies; it is
// never a grant.
type Prediction struct {
	Reason     string   `json:"reason"`
	WorkIDs    []string `json:"work_ids"`
	Dispatches []string `json:"dispatches"`
}

// SnapshotReplay is a captured activation snapshot replayed: the envelope without
// its transaction log, the projection, staged finish intents and a prediction.
type SnapshotReplay struct {
	Envelope      json.RawMessage
	State         protocol.Projection
	FinishIntents json.RawMessage
	Prediction    *Prediction
}

// finishIntent is one staged Claim outcome of work-queue.finish.jsonl.
type finishIntent struct {
	Version     int    `json:"version"`
	ClaimHandle string `json:"claim_handle"`
	Outcome     string `json:"outcome"`
}

// predictDispatch plans dispatch_next over every worker profile present in the pool.
func predictDispatch(state protocol.Projection, request PredictionRequest) (Prediction, error) {
	profiles := map[string]protocol.DispatchProfile{}
	for _, work := range state.Works {
		if work.Pool == request.Pool {
			profiles[work.WorkerProfile] = protocol.DispatchProfile{Workflow: workerWorkflow(work.WorkerProfile)}
		}
	}
	decision, err := protocol.PlanDispatch(state, protocol.DispatchParameters{Pool: request.Pool, MaxClaims: request.MaxClaims, MaxDispatches: request.MaxDispatches, Concurrency: request.Concurrency, Profiles: profiles}, "request:artifact_prediction")
	if err != nil {
		return Prediction{}, err
	}
	prediction := Prediction{Reason: decision.Reason, WorkIDs: make([]string, len(decision.Operations)), Dispatches: decision.Dispatches}
	for index, operation := range decision.Operations {
		prediction.WorkIDs[index] = operation.WorkID
	}
	if prediction.Dispatches == nil {
		prediction.Dispatches = []string{}
	}
	return prediction, nil
}

// workerWorkflow is the lock file of worker profile id.
func workerWorkflow(id string) string {
	return ".github/workflows/" + id + ".lock.yml"
}

// ReplaySnapshot validates and replays a captured activation snapshot, reads the
// finish intents at finishIntentsPath (when non-empty) and optionally predicts dispatch.
func ReplaySnapshot(_ context.Context, data []byte, finishIntentsPath string, prediction *PredictionRequest) (SnapshotReplay, error) {
	if err := readBoundedInput(data, maxSnapshotParseBytes, "snapshot_invalid", "snapshot_invalid"); err != nil {
		return SnapshotReplay{}, err
	}
	envelope, err := parseSnapshotEnvelope(data)
	if err == nil {
		_, _, err = protocol.ValidateActorValue(envelope.Origin)
		if err == nil && envelope.Origin["role"] != envelope.Role {
			err = errors.New("snapshot origin role does not match snapshot role")
		}
	}
	if err != nil {
		return SnapshotReplay{}, protocol.QueueError("snapshot_invalid", "%s", strippedMessage(err))
	}
	var state protocol.Projection
	if envelope.TransactionLog == "" {
		state = protocol.NewProjection()
		state.Repository, _ = envelope.Origin["repository"].(string)
	} else if state, err = protocol.ReplayLedger([]byte(envelope.TransactionLog)); err != nil {
		return SnapshotReplay{}, err
	}
	replay := SnapshotReplay{State: state}
	if replay.Envelope, err = protocol.CanonicalGeneric(envelope.withoutLog()); err != nil {
		return SnapshotReplay{}, err
	}
	intents := []finishIntent{}
	if finishIntentsPath != "" {
		outcomes, err := readFinishIntents(finishIntentsPath)
		if err != nil {
			return SnapshotReplay{}, protocol.QueueError("finish_intents_invalid", "%s", strippedMessage(err))
		}
		for _, outcome := range outcomes {
			intents = append(intents, finishIntent{Version: intentVersion, ClaimHandle: outcome.ClaimHandle, Outcome: outcome.Outcome})
		}
	}
	if replay.FinishIntents, err = json.Marshal(intents); err != nil {
		return SnapshotReplay{}, err
	}
	if prediction != nil && prediction.Pool != "" {
		predicted, err := predictDispatch(state, *prediction)
		if err != nil {
			return SnapshotReplay{}, err
		}
		replay.Prediction = &predicted
	}
	return replay, nil
}

// strippedMessage is an error's message without its leading "<code>: ".
func strippedMessage(err error) string {
	var protocolErr *protocol.ProtocolError
	if errors.As(err, &protocolErr) {
		return protocolErr.Message
	}
	return err.Error()
}
