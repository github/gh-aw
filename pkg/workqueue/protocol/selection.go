package protocol

import (
	"cmp"
	"slices"
)

// FIFOCompare orders Work by causal admission position.
func FIFOCompare(a, b Position) int {
	if a.Commit != b.Commit {
		return a.Commit - b.Commit
	}
	return a.Operation - b.Operation
}

// ClaimIdentity derives deterministic Claim/Dispatch identities: one Claim per Dispatch.
func ClaimIdentity(requestID, workID string) (claimID, dispatchID, handle string) {
	seed := Sha256Text(requestID + "\n" + workID)
	return "c_" + seed + "_1", "d_" + seed + "_1", "h1"
}

// EligibleWork returns the pool's ready available Work in dispatch order:
// priority ascending, then causal FIFO.
func (state Projection) EligibleWork(pool string) []*WorkState {
	return state.eligibleForProfiles(pool, nil)
}

// eligibleForProfiles is EligibleWork restricted to routed worker profiles.
// A nil profiles map admits every worker profile.
func (state Projection) eligibleForProfiles(pool string, profiles map[string]DispatchProfile) []*WorkState {
	eligible := []*WorkState{}
	for _, work := range state.Works {
		if work.Pool != pool || work.State != "available" {
			continue
		}
		if profiles != nil {
			if _, routed := profiles[work.WorkerProfile]; !routed {
				continue
			}
		}
		if ready, _ := state.DependencyStatus(work); !ready {
			continue
		}
		eligible = append(eligible, work)
	}
	slices.SortStableFunc(eligible, func(a, b *WorkState) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), FIFOCompare(a.Position, b.Position))
	})
	return eligible
}

// PoolOccupancy counts the pool's open Claims. Each open Claim holds exactly one
// non-closed Dispatch, so this is also the pool's occupied slots.
func (state Projection) PoolOccupancy(pool string) int {
	occupied := 0
	for _, claim := range state.Claims {
		if claim.State == "open" && state.Works[claim.WorkID].Pool == pool {
			occupied++
		}
	}
	return occupied
}

// hasAvailableWork reports whether the pool holds any available Work, eligible or not.
func (state Projection) hasAvailableWork(pool string) bool {
	for _, work := range state.Works {
		if work.Pool == pool && work.State == "available" {
			return true
		}
	}
	return false
}

// PlanDispatch plans the Claims of one dispatch_next request without mutating state.
func PlanDispatch(state Projection, parameters DispatchParameters, requestID string) (Decision, error) {
	value, err := GenericValue(parameters)
	if err != nil {
		return Decision{}, err
	}
	record, err := Closed(value, RequestKindTable["dispatch_next"].Parameters, nil, "dispatch_next parameters", "request_invalid")
	if err != nil {
		return Decision{}, err
	}
	if err := validateDispatchNextParameters(record, false); err != nil {
		return Decision{}, err
	}
	if _, err := Identity(requestID, "request ID"); err != nil {
		return Decision{}, err
	}
	limit := min(parameters.MaxClaims, parameters.MaxDispatches)
	dispatches := state.PoolOccupancy(parameters.Pool)
	eligible := state.eligibleForProfiles(parameters.Pool, parameters.Profiles)
	decision := Decision{Operations: []ClaimOperation{}, Dispatches: []string{}}
	switch {
	case len(eligible) > 0:
		decision.Reason = "prefix_complete"
	case state.hasAvailableWork(parameters.Pool):
		decision.Reason = "no_eligible_work"
	default:
		decision.Reason = "no_work"
	}
	for _, work := range eligible {
		if dispatches >= parameters.Concurrency {
			decision.Reason = "capacity_blocked"
			break
		}
		if len(decision.Operations) >= limit {
			decision.Reason = "claim_budget_reached"
			break
		}
		claimID, dispatchID, handle := ClaimIdentity(requestID, work.WorkID)
		decision.Operations = append(decision.Operations, ClaimOperation{Kind: "Claim", WorkID: work.WorkID, ClaimID: claimID, DispatchID: dispatchID, Handle: handle})
		decision.Dispatches = append(decision.Dispatches, dispatchID)
		dispatches++
	}
	return decision, nil
}

// AssignmentForDispatch returns the worker's view of a Dispatch: its open Claims
// with payloads and predecessor effects.
func AssignmentForDispatch(state Projection, dispatchID string) (Assignment, error) {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil {
		return Assignment{}, QueueError("dispatch_missing", "requested Dispatch does not exist")
	}
	return state.assignmentOnly(dispatch)
}

func (state Projection) assignmentOnly(dispatch *DispatchState) (Assignment, error) {
	assignment := Assignment{DispatchID: dispatch.DispatchID, Claims: []AssignmentClaim{}}
	claim := state.OpenClaim(dispatch)
	if claim == nil {
		return assignment, nil
	}
	work := state.Works[claim.WorkID]
	refs, err := state.resultReferences(work)
	if err != nil {
		return Assignment{}, err
	}
	assignment.Claims = append(assignment.Claims, AssignmentClaim{Handle: claim.Handle, ClaimID: claim.ClaimID, WorkID: work.WorkID, Work: work.Payload, ResultRefs: refs, Continuation: work.Continuation, Steering: work.Steering})
	return assignment, nil
}
