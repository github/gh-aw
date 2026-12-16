//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
)

// rpc testing.build-ledger: valid ledgers for the JavaScript residue tests,
// built in memory by the engine (no I/O).

func init() {
	registerRPC("testing.build-ledger", rpcBuildLedger)
}

// buildLedgerStep is one commit of testing.build-ledger: a request with explicit
// operations, a planned dispatch_next when plan is set, or (kind "checkpoint")
// a checkpoint commit that replaces the ledger built so far.
type buildLedgerStep struct {
	Actor      Actor             `json:"actor"`
	Kind       string            `json:"kind"`
	Parameters json.RawMessage   `json:"parameters"`
	Operations []json.RawMessage `json:"operations"`
	Plan       bool              `json:"plan"`
	At         int64             `json:"at"`
}

// buildLedgerIDs are the identities one step committed.
type buildLedgerIDs struct {
	CommitID   string   `json:"commit_id"`
	RequestID  string   `json:"request_id"`
	Dispatches []string `json:"dispatches"`
}

// buildLedgerSnapshot requests the worker activation snapshot of one Dispatch.
type buildLedgerSnapshot struct {
	DispatchID string `json:"dispatch_id"`
	Origin     object `json:"origin"`
}

// rpcBuildLedger builds a valid ledger: {ledger?, steps, snapshot?} →
// {ledger, ids, snapshot?}. The snapshot is the worker activation snapshot of
// snapshot.dispatch_id over the built ledger.
func rpcBuildLedger(_ context.Context, _ *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Ledger   string               `json:"ledger"`
		Steps    []buildLedgerStep    `json:"steps"`
		Snapshot *buildLedgerSnapshot `json:"snapshot"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	state := NewProjection()
	if input.Ledger != "" {
		var err error
		if state, err = ReplayLedger([]byte(input.Ledger)); err != nil {
			return nil, err
		}
	}
	ledger := []byte(input.Ledger)
	ids := make([]buildLedgerIDs, 0, len(input.Steps))
	for _, step := range input.Steps {
		if step.Kind == "checkpoint" {
			commit, err := CheckpointCommit(state, step.Actor, step.At)
			if err != nil {
				return nil, err
			}
			line, err := CanonicalValue(commit)
			if err != nil {
				return nil, err
			}
			ledger = append(line, '\n')
			if state, err = ReplayLedger(ledger); err != nil {
				return nil, err
			}
			ids = append(ids, buildLedgerIDs{CommitID: commit.ID, RequestID: commit.Request.ID, Dispatches: []string{}})
			continue
		}
		request, err := NewRequest(step.Kind, step.Actor, step.Parameters)
		if err != nil {
			return nil, err
		}
		operations := make([]Operation, 0, len(step.Operations))
		for _, operation := range step.Operations {
			operations = append(operations, Operation(operation))
		}
		planned := []string{}
		if step.Plan {
			var dispatch DispatchParameters
			if err := json.Unmarshal(step.Parameters, &dispatch); err != nil {
				return nil, queueError("request_invalid", "invalid dispatch_next parameters")
			}
			decision, err := PlanDispatch(state, dispatch, request.ID)
			if err != nil {
				return nil, err
			}
			for _, claim := range decision.Operations {
				operation, err := Op(claim)
				if err != nil {
					return nil, err
				}
				operations = append(operations, operation)
			}
			planned = append(planned, decision.Dispatches...)
		}
		commit := BuildCommit(state, step.Actor, request, operations, step.At)
		if state, err = AppendCommit(state, commit); err != nil {
			return nil, err
		}
		line, err := CanonicalValue(commit)
		if err != nil {
			return nil, err
		}
		ledger = append(append(ledger, line...), '\n')
		ids = append(ids, buildLedgerIDs{CommitID: commit.ID, RequestID: request.ID, Dispatches: planned})
	}
	result := map[string]any{"ledger": string(ledger), "ids": ids}
	if input.Snapshot != nil {
		assignment, err := AssignmentForDispatch(state, input.Snapshot.DispatchID)
		if err != nil {
			return nil, err
		}
		origin := input.Snapshot.Origin
		if origin == nil {
			origin = object{"role": "worker", "repository": state.Repository}
		}
		head := commitHead(state)
		result["snapshot"] = map[string]any{"version": Version, "sha": head, "transactionLog": string(ledger), "origin": origin, "role": "worker", "worker": assignment}
	}
	return result, nil
}

// commitHead is the ledger tip a built snapshot names (nil for an empty ledger).
func commitHead(state Projection) any {
	if state.Tip == "" {
		return nil
	}
	return state.Tip
}
