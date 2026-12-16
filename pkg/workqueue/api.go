package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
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
}

// quoteASCII quotes value as JSON.stringify does, then escapes every UTF-16 code
// unit at or above U+007F as \uXXXX.
func quoteASCII(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, unit := range utf16.Encode([]rune(value)) {
		switch {
		case unit == '"':
			out.WriteString(`\"`)
		case unit == '\\':
			out.WriteString(`\\`)
		case unit == '\b':
			out.WriteString(`\b`)
		case unit == '\f':
			out.WriteString(`\f`)
		case unit == '\n':
			out.WriteString(`\n`)
		case unit == '\r':
			out.WriteString(`\r`)
		case unit == '\t':
			out.WriteString(`\t`)
		case unit < 0x20 || unit >= 0x7f:
			fmt.Fprintf(&out, `\u%04x`, unit)
		default:
			out.WriteByte(byte(unit))
		}
	}
	out.WriteByte('"')
	return out.String()
}

// readBoundedInput applies the operator input bounds: size first, then fatal UTF-8.
func readBoundedInput(data []byte, limit int, limitCode, invalidCode string) error {
	if len(data) > limit {
		return queueError(limitCode, "input exceeds %d bytes", limit)
	}
	if !utf8.Valid(data) {
		return queueError(invalidCode, "input is not valid UTF-8: The encoded data was not valid for encoding utf-8")
	}
	return nil
}

// Render returns the kanban board of one pool of the queue branch.
func (b Branch) Render(ctx context.Context, pool string) (string, error) {
	snapshot, err := b.Read(ctx)
	if err != nil {
		return "", err
	}
	return RenderPool(snapshot.State, pool), nil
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
	payload, err := Canonical(request.Payload)
	if err != nil {
		return Publication{}, err
	}
	var graphID string
	if request.GraphID != nil {
		graphID = *request.GraphID
	} else {
		graphID = hashBytes(payload)
	}
	work, err := NewWork(graphID, request.NodeKey, request.Pool, request.WorkerProfile, request.Priority, payload, nil)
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
					return nil, queueError("work_missing", "unknown Work %s", quoteASCII(id))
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
			return nil, queueError("dispatch_missing", "unknown dispatch %s", quoteASCII(dispatchID))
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
		return ReleaseOperations(state, dispatchID, reason, &PolicyEnv{Pools: map[string]PoolEnv{pool: {MaxAttempts: limit}}}), nil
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
	return RenderPool(state, pool), nil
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

// FinishIntent is one staged Claim outcome of work-queue.finish.jsonl.
type FinishIntent struct {
	Version     int    `json:"version"`
	ClaimHandle string `json:"claim_handle"`
	Outcome     string `json:"outcome"`
}

// PredictDispatch plans dispatch_next over every worker profile present in the pool.
func PredictDispatch(state Projection, request PredictionRequest) (Prediction, error) {
	profiles := map[string]DispatchProfile{}
	for _, work := range state.Works {
		if work.Pool == request.Pool {
			profiles[work.WorkerProfile] = DispatchProfile{Workflow: WorkerWorkflow(work.WorkerProfile)}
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

// WorkerWorkflow is the lock file of worker profile id.
func WorkerWorkflow(id string) string {
	return ".github/workflows/" + id + ".lock.yml"
}

// ReplaySnapshot validates and replays a captured activation snapshot, reads the
// finish intents at finishIntentsPath (when non-empty) and optionally predicts dispatch.
func ReplaySnapshot(_ context.Context, data []byte, finishIntentsPath string, prediction *PredictionRequest) (SnapshotReplay, error) {
	if err := readBoundedInput(data, MaxSnapshotParseBytes, "snapshot_invalid", "snapshot_invalid"); err != nil {
		return SnapshotReplay{}, err
	}
	envelope, err := ParseSnapshotEnvelope(data)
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
	intents := []FinishIntent{}
	if finishIntentsPath != "" {
		outcomes, err := ReadFinishIntents(finishIntentsPath)
		if err != nil {
			return SnapshotReplay{}, queueError("finish_intents_invalid", "%s", strippedMessage(err))
		}
		for _, outcome := range outcomes {
			intents = append(intents, FinishIntent{Version: IntentVersion, ClaimHandle: outcome.ClaimHandle, Outcome: outcome.Outcome})
		}
	}
	if replay.FinishIntents, err = json.Marshal(intents); err != nil {
		return SnapshotReplay{}, err
	}
	if prediction != nil && prediction.Pool != "" {
		predicted, err := PredictDispatch(state, *prediction)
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
