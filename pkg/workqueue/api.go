package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"
)

// maxInputJSONBytes bounds operator-supplied payload and graph files.
const maxInputJSONBytes = 4 * 1024 * 1024

// MaxAttempts is the operator release attempt limit: Default unless the Work's
// pool is listed in Pools.
type MaxAttempts struct {
	Default int
	Pools   map[string]int
}

// NewWorkRequest describes one independent Work submitted by an operator.
// A nil GraphID derives the graph from the canonical payload.
type NewWorkRequest struct {
	Payload       []byte
	GraphID       *string
	NodeKey       string
	Pool          string
	WorkerProfile string
	Priority      int
	// BlockedBy lists Work IDs the Work waits for. With a nil GraphID the Work joins the first blocker's graph, and an empty Pool and an empty NodeKey default to that blocker's pool and the canonical payload digest.
	BlockedBy []string
}

// readBoundedInput applies the operator input bounds: size first, then fatal UTF-8.
func readBoundedInput(data []byte, limit int, limitCode, invalidCode string) error {
	if len(data) > limit {
		return queueError(limitCode, "input exceeds %d bytes", limit)
	}
	if !utf8.Valid(data) {
		return queueError(invalidCode, "input must be valid UTF-8")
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
func (b Branch) submit(ctx context.Context, actor Actor, works []any) (Publication, error) {
	if len(works) == 0 || len(works) > OperationsPerCommit {
		return Publication{}, queueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations")
	}
	workIDs := make([]string, len(works))
	operations := make([]Operation, len(works))
	for index, value := range works {
		node, err := validateWorkValue(value)
		if err != nil {
			return Publication{}, err
		}
		workID, ok := node["work_id"].(string)
		if !ok {
			return Publication{}, plainError("work_id_invalid")
		}
		workIDs[index] = workID
		data, err := canonicalGeneric(value)
		if err != nil {
			return Publication{}, err
		}
		operations[index] = data
	}
	publication, err := b.Publish(ctx, actor, "submit", WorkIDsParameters{WorkIDs: workIDs}, func(state Projection, _ Request) ([]Operation, error) {
		fresh := []Operation{}
		for index, id := range workIDs {
			if _, ok := state.Works[id]; !ok {
				fresh = append(fresh, operations[index])
			}
		}
		return fresh, nil
	})
	if err != nil {
		return Publication{}, err
	}
	publication.WorkIDs = workIDs
	return publication, nil
}

// SubmitWork publishes one independent Work built from a JSON payload.
func (b Branch) SubmitWork(ctx context.Context, actor Actor, request NewWorkRequest) (Publication, error) {
	if err := readBoundedInput(request.Payload, maxInputJSONBytes, "resource_limit", "request_invalid"); err != nil {
		return Publication{}, err
	}
	payload, err := canonical(request.Payload)
	if err != nil {
		return Publication{}, err
	}
	var graphID string
	if request.GraphID != nil {
		graphID = *request.GraphID
	} else {
		graphID = hashBytes(payload)
	}
	var dependsOn []Dependency
	if len(request.BlockedBy) > 0 {
		if request.GraphID == nil {
			snapshot, err := b.Read(ctx)
			if err != nil {
				return Publication{}, err
			}
			blocker := snapshot.State.Works[request.BlockedBy[0]]
			if blocker == nil {
				return Publication{}, queueError("dependency_invalid", "unknown blocker Work %s", strconv.Quote(request.BlockedBy[0]))
			}
			graphID = blocker.GraphID
			if request.Pool == "" {
				request.Pool = blocker.Pool
			}
			if request.NodeKey == "" {
				request.NodeKey = hashBytes(payload)
			}
		}
		dependsOn = make([]Dependency, len(request.BlockedBy))
		for index, id := range request.BlockedBy {
			dependsOn[index] = Dependency{Kind: "work", WorkID: id}
		}
	}
	work, err := newWork(graphID, request.NodeKey, request.Pool, request.WorkerProfile, request.Priority, payload, dependsOn)
	if err != nil {
		return Publication{}, err
	}
	value, err := genericValue(work)
	if err != nil {
		return Publication{}, err
	}
	return b.submit(ctx, actor, []any{value})
}

// SubmitGraph publishes a JSON array of 1..256 complete Work operations.
func (b Branch) SubmitGraph(ctx context.Context, actor Actor, works []byte) (Publication, error) {
	if err := readBoundedInput(works, maxInputJSONBytes, "resource_limit", "graph_invalid"); err != nil {
		return Publication{}, err
	}
	value, err := decodeStrict(works)
	if err != nil {
		return Publication{}, err
	}
	nodes, ok := value.([]any)
	if !ok {
		return Publication{}, queueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations")
	}
	return b.submit(ctx, actor, nodes)
}

// CancelWork cancels Work as operator. availableOnly skips Work that is absent or
// not available instead of rejecting the request.
func (b Branch) CancelWork(ctx context.Context, actor Actor, workIDs []string, reason string, availableOnly bool) (Publication, error) {
	if workIDs == nil {
		workIDs = []string{}
	}
	return b.Publish(ctx, actor, "cancel_work", CancelWorkParameters{WorkIDs: workIDs, Reason: reason}, func(state Projection, _ Request) ([]Operation, error) {
		operations := []Operation{}
		for _, id := range workIDs {
			work := state.Works[id]
			if availableOnly {
				if work == nil || work.State != "available" {
					continue
				}
			} else {
				if work == nil {
					return nil, queueError("work_missing", "unknown Work %s", strconv.Quote(id))
				}
				if work.State == "cancelled" && work.CancellationReason == reason {
					continue
				}
				if work.State == "claimed" {
					dispatchID := ""
					if claim := state.Claims[work.ClaimID]; claim != nil {
						dispatchID = claim.DispatchID
					}
					return nil, queueError("ownership_conflict", "Work %s is claimed; release dispatch %s first", id, dispatchID)
				}
				if work.State != "available" {
					return nil, queueError("work_terminal", "Work %s is %s", id, work.State)
				}
			}
			operation, err := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: reason})
			if err != nil {
				return nil, err
			}
			operations = append(operations, operation)
		}
		return operations, nil
	})
}

// Release releases one Dispatch as operator, cancelling Work whose attempts are exhausted.
func (b Branch) Release(ctx context.Context, actor Actor, dispatchID, reason string, attempts MaxAttempts) (Publication, error) {
	return b.Publish(ctx, actor, "release", ReleaseParameters{DispatchID: dispatchID, Reason: reason}, func(state Projection, _ Request) ([]Operation, error) {
		dispatch := state.Dispatches[dispatchID]
		if dispatch == nil {
			return nil, queueError("dispatch_missing", "unknown dispatch %s", strconv.Quote(dispatchID))
		}
		claim := state.OpenClaim(dispatch)
		if claim == nil {
			return nil, nil
		}
		pool := state.Works[claim.WorkID].Pool
		limit, ok := attempts.Pools[pool]
		if !ok {
			limit = attempts.Default
		}
		return releaseOperations(state, dispatchID, reason, &PolicyEnv{Pools: map[string]PoolEnv{pool: {MaxAttempts: limit}}}), nil
	})
}

// ReplayLog replays operator-supplied ledger bytes.
func ReplayLog(_ context.Context, data []byte) (Projection, error) {
	if err := readBoundedInput(data, LedgerBytes, "resource_limit", "ledger_invalid"); err != nil {
		return Projection{}, err
	}
	return ReplayLedger(data)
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
	State         Projection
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
func predictDispatch(state Projection, request PredictionRequest) (Prediction, error) {
	profiles := map[string]DispatchProfile{}
	for _, work := range state.Works {
		if work.Pool == request.Pool {
			profiles[work.WorkerProfile] = DispatchProfile{Workflow: workerWorkflow(work.WorkerProfile)}
		}
	}
	decision, err := PlanDispatch(state, DispatchParameters{Pool: request.Pool, MaxClaims: request.MaxClaims, MaxDispatches: request.MaxDispatches, Concurrency: request.Concurrency, Profiles: profiles}, "request:artifact_prediction")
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
		_, _, err = validateActorValue(envelope.Origin)
		if err == nil && envelope.Origin["role"] != envelope.Role {
			err = errors.New("snapshot origin role does not match snapshot role")
		}
	}
	if err != nil {
		return SnapshotReplay{}, queueError("snapshot_invalid", "%s", strippedMessage(err))
	}
	var state Projection
	if envelope.TransactionLog == "" {
		state = NewProjection()
		state.Repository, _ = envelope.Origin["repository"].(string)
	} else if state, err = ReplayLedger([]byte(envelope.TransactionLog)); err != nil {
		return SnapshotReplay{}, err
	}
	replay := SnapshotReplay{State: state}
	if replay.Envelope, err = canonicalGeneric(envelope.withoutLog()); err != nil {
		return SnapshotReplay{}, err
	}
	intents := []finishIntent{}
	if finishIntentsPath != "" {
		outcomes, err := readFinishIntents(finishIntentsPath)
		if err != nil {
			return SnapshotReplay{}, queueError("finish_intents_invalid", "%s", strippedMessage(err))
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
	var protocol *ProtocolError
	if errors.As(err, &protocol) {
		return protocol.Message
	}
	return err.Error()
}
