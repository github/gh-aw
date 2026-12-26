package protocol

import (
	"bytes"
	"strconv"
)

// MaxAttempts is the attempt limit of a pool: Default unless the pool is listed in Pools.
type MaxAttempts struct {
	Default int
	Pools   map[string]int
}

// For returns the attempt limit of pool.
func (m MaxAttempts) For(pool string) int {
	if limit, ok := m.Pools[pool]; ok {
		return limit
	}
	return m.Default
}

// PlacedByBlocker reports whether request takes its placement from its first
// blocker: it lists blockers and no graph.
func (request NewWorkRequest) PlacedByBlocker() bool {
	return len(request.BlockedBy) > 0 && request.GraphID == nil
}

// PlaceBlockedWork places a request that is PlacedByBlocker beside its first
// blocker in state: that blocker's graph, its pool unless Pool is set, and the
// canonical payload digest as node key unless NodeKey is set.
func PlaceBlockedWork(state Projection, request NewWorkRequest) (NewWorkRequest, error) {
	payload, err := Canonical(request.Payload)
	if err != nil {
		return NewWorkRequest{}, err
	}
	blocker := state.Works[request.BlockedBy[0]]
	if blocker == nil {
		return NewWorkRequest{}, QueueError("dependency_invalid", "unknown blocker Work %s", strconv.Quote(request.BlockedBy[0]))
	}
	graphID := blocker.GraphID
	request.GraphID = &graphID
	if request.Pool == "" {
		request.Pool = blocker.Pool
	}
	if request.NodeKey == "" {
		request.NodeKey = HashBytes(payload)
	}
	request.Payload = payload
	return request, nil
}

// BuildWork canonicalizes the payload and builds the Work definition of request.
func BuildWork(request NewWorkRequest) (WorkDefinition, error) {
	payload, err := Canonical(request.Payload)
	if err != nil {
		return WorkDefinition{}, err
	}
	graphID := HashBytes(payload)
	if request.GraphID != nil {
		graphID = *request.GraphID
	}
	dependsOn := make([]Dependency, len(request.BlockedBy))
	for index, id := range request.BlockedBy {
		dependsOn[index] = Dependency{Kind: "work", WorkID: id}
	}
	return NewWork(graphID, request.NodeKey, request.Pool, request.WorkerProfile, request.Priority, payload, dependsOn)
}

// SubmitOperations returns the Work operations whose Work is not in the ledger yet.
func SubmitOperations(state Projection, workIDs []string, operations []Operation) []Operation {
	fresh := []Operation{}
	for index, id := range workIDs {
		if _, ok := state.Works[id]; !ok {
			fresh = append(fresh, operations[index])
		}
	}
	return fresh
}

// CancelOperations cancels Work as operator. availableOnly skips Work that is
// absent or not available instead of rejecting the request.
func CancelOperations(state Projection, workIDs []string, reason string, availableOnly bool) ([]Operation, error) {
	operations := []Operation{}
	for _, id := range workIDs {
		work := state.Works[id]
		if availableOnly {
			if work == nil || work.State != "available" {
				continue
			}
		} else {
			if work == nil {
				return nil, QueueError("work_missing", "unknown Work %s", strconv.Quote(id))
			}
			if work.State == "cancelled" && work.CancellationReason == reason {
				continue
			}
			if work.State == "claimed" {
				dispatchID := ""
				if claim := state.Claims[work.ClaimID]; claim != nil {
					dispatchID = claim.DispatchID
				}
				return nil, QueueError("ownership_conflict", "Work %s is claimed; release dispatch %s first", id, dispatchID)
			}
			if work.State != "available" {
				return nil, QueueError("work_terminal", "Work %s is %s", id, work.State)
			}
		}
		operation, err := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: reason})
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, nil
}

// PlanDispatchWithObservations plans a dispatch_next commit: changed
// Observations, then the Claims planned with them. A new ready approval grants
// one pinned successor, so it is committed only with that Claim.
func PlanDispatchWithObservations(state Projection, parameters DispatchParameters, requestID string, observations []ObservationOperation) ([]Operation, error) {
	changed := []ObservationOperation{}
	for _, observation := range observations {
		next, err := CanonicalValue(observation)
		if err != nil {
			return nil, err
		}
		current := []byte("null")
		if existing, ok := state.Observations[GateKey(observation.Resource, observation.Condition)]; ok {
			if current, err = CanonicalValue(existing); err != nil {
				return nil, err
			}
		}
		if !bytes.Equal(current, next) {
			changed = append(changed, observation)
		}
	}
	plan := func(overlay []ObservationOperation) (Decision, error) {
		observed := state.Clone()
		for _, observation := range overlay {
			observed.Observations[GateKey(observation.Resource, observation.Condition)] = observation
		}
		return PlanDispatch(observed, parameters, requestID)
	}
	decision, err := plan(changed)
	if err != nil {
		return nil, err
	}
	granted := map[string]struct{}{}
	for _, claim := range decision.Operations {
		if work := state.Works[claim.WorkID]; work != nil {
			if gate := ApprovalGate(work.WorkDefinition); gate != nil {
				granted[GateKey(*gate.Resource, gate.Condition)] = struct{}{}
			}
		}
	}
	fresh := []ObservationOperation{}
	for _, observation := range changed {
		_, isGranted := granted[GateKey(observation.Resource, observation.Condition)]
		if observation.Condition != "approved" || observation.State != "ready" || isGranted {
			fresh = append(fresh, observation)
		}
	}
	if len(fresh) != len(changed) {
		if decision, err = plan(fresh); err != nil {
			return nil, err
		}
	}
	operations := make([]Operation, 0, len(fresh)+len(decision.Operations))
	for _, observation := range fresh {
		operation, err := Op(observation)
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	for _, claim := range decision.Operations {
		operation, err := Op(claim)
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, nil
}

// LaunchOperations records the launch of a reserved Dispatch: the started run,
// or for a failed launch (nil) its release. None unless the Dispatch is reserved.
func LaunchOperations(state Projection, dispatchID string, launch *LaunchRecord, attempts MaxAttempts) ([]Operation, error) {
	current := state.Dispatches[dispatchID]
	if current == nil || current.State != "reserved" {
		return nil, nil
	}
	if launch == nil {
		return ReleaseOperations(state, dispatchID, "launch_failed", attempts), nil
	}
	operation, err := Op(DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: launch.RunID, Revision: launch.Revision})
	return []Operation{operation}, err
}

// BindOperations binds a Dispatch with an open Claim to this run attempt; none
// when it has no open Claim or is already bound to this attempt.
func BindOperations(state Projection, dispatchID string, run RunBinding) []Operation {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil || state.OpenClaim(dispatch) == nil {
		return nil
	}
	if dispatch.State == "bound" && dispatch.Run != nil && dispatch.Run.RunID == run.RunID && dispatch.Run.RunAttempt == run.RunAttempt {
		return nil
	}
	operation, _ := Op(BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: run.RunID, RunAttempt: run.RunAttempt})
	return []Operation{operation}
}

// FinishIntent is the worker's outcome for the open Claim of one Dispatch.
type FinishIntent struct {
	Completed bool
	// Effects are the Claim's effects; nil is none.
	Effects []any
	// Note is the failure message of a failed Claim.
	Note string
	// Successor, when set, is the continuation Work admitted with the Completion.
	Successor *WorkDefinition
	// PendingLimit bounds the pending Work of the pool when a Successor is admitted.
	PendingLimit int
}

// FinishOperations plans one finish commit for the Dispatch's open Claim:
// Completion for a completed intent, else ClaimCancellation{worker_failed}
// (with the failure note) plus the attempts rule; a Successor adds one Work
// after the Completion.
func FinishOperations(state Projection, dispatchID string, intent FinishIntent, attempts MaxAttempts) ([]Operation, error) {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil {
		return nil, QueueError("dispatch_missing", "the assigned Dispatch is not in the ledger")
	}
	claim := state.OpenClaim(dispatch)
	if claim == nil {
		return nil, nil
	}
	if !intent.Completed {
		cancellation, err := Op(ClaimCancellationOperation{Kind: "ClaimCancellation", WorkID: claim.WorkID, ClaimID: claim.ClaimID, Reason: "worker_failed", Message: intent.Note})
		if err != nil {
			return nil, err
		}
		return append([]Operation{cancellation}, ExhaustedCancellation(state, claim, attempts)...), nil
	}
	effects := intent.Effects
	if effects == nil {
		effects = []any{}
	}
	encoded, err := CanonicalGeneric(effects)
	if err != nil {
		return nil, err
	}
	completion, err := Op(CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: encoded})
	if err != nil {
		return nil, err
	}
	if intent.Successor == nil {
		return []Operation{completion}, nil
	}
	pool := state.Works[claim.WorkID].Pool
	pending := 0
	for _, work := range state.Works {
		if work.Pool == pool && PendingWork(work.State) {
			pending++
		}
	}
	if pending > intent.PendingLimit {
		return nil, QueueError("work_queue_pending_limit", "pool %s would exceed its pending_limit of %d", pool, intent.PendingLimit)
	}
	child, err := Op(*intent.Successor)
	if err != nil {
		return nil, err
	}
	return []Operation{completion, child}, nil
}

// ExhaustedCancellation returns WorkCancellation{attempts_exhausted} for a cancelled
// Claim whose Work has used its last attempt (the cancellation itself increments
// attempts), or nil.
func ExhaustedCancellation(state Projection, claim *ClaimState, attempts MaxAttempts) []Operation {
	work := state.Works[claim.WorkID]
	if work.Attempts+1 < attempts.For(work.Pool) {
		return nil
	}
	operation, _ := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: work.WorkID, Reason: "attempts_exhausted", ClaimID: claim.ClaimID})
	return []Operation{operation}
}

// ReleaseOperations releases a non-closed Dispatch: Release (replay cancels its open
// Claim) plus the attempts rule for that Work. Nil when nothing is open.
func ReleaseOperations(state Projection, dispatchID, reason string, attempts MaxAttempts) []Operation {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil {
		return nil
	}
	claim := state.OpenClaim(dispatch)
	if claim == nil {
		return nil
	}
	release, _ := Op(ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: reason})
	return append([]Operation{release}, ExhaustedCancellation(state, claim, attempts)...)
}

// GarbageOperations cancels the candidate Work of pool that garbage collection
// selects for reason: expired Work for deadline_exceeded, else unreachable Work.
func GarbageOperations(state Projection, pool string, now int64, candidates map[string]struct{}, reason string) ([]Operation, error) {
	expired, unreachable := GarbageWork(state, pool, now, candidates)
	planned := unreachable
	if reason == "deadline_exceeded" {
		planned = expired
	}
	operations := make([]Operation, 0, len(planned))
	for _, id := range planned {
		operation, err := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: reason})
		if err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, nil
}
