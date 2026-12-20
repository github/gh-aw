package protocol

import (
	"encoding/json"
	"maps"
	"slices"
)

// Operation is the canonical JSON of one closed ledger operation.
type Operation = json.RawMessage

// Projection is the state derived by replaying the ledger in file order.
type Projection struct {
	Repository string
	Tip        string
	// Commits is the ordinal of the next commit, including history folded into a checkpoint.
	Commits      int
	Works        map[string]*WorkState
	Claims       map[string]*ClaimState
	Dispatches   map[string]*DispatchState
	Observations map[string]ObservationOperation
	Requests     map[string]struct{}
	WorkCreators map[string]Actor
	Transactions []QueueCommit
	Stats        Stats

	dispatchOrder []string
	admission     *admissionIndex
}

// NewProjection returns the empty queue projection.
func NewProjection() Projection {
	return Projection{
		Works:        map[string]*WorkState{},
		Claims:       map[string]*ClaimState{},
		Dispatches:   map[string]*DispatchState{},
		Observations: map[string]ObservationOperation{},
		Requests:     map[string]struct{}{},
		WorkCreators: map[string]Actor{},
		Transactions: []QueueCommit{},
	}
}

// Clone copies a projection for a speculative append.
func (state Projection) Clone() Projection {
	copied := NewProjection()
	copied.Repository, copied.Tip, copied.Commits, copied.Stats = state.Repository, state.Tip, state.Commits, state.Stats
	for id, work := range state.Works {
		value := *work
		copied.Works[id] = &value
	}
	for id, claim := range state.Claims {
		value := *claim
		copied.Claims[id] = &value
	}
	for id, dispatch := range state.Dispatches {
		value := *dispatch
		if dispatch.Run != nil {
			run := *dispatch.Run
			value.Run = &run
		}
		copied.Dispatches[id] = &value
	}
	maps.Copy(copied.Observations, state.Observations)
	for id := range state.Requests {
		copied.Requests[id] = struct{}{}
	}
	maps.Copy(copied.WorkCreators, state.WorkCreators)
	copied.Transactions = slices.Clone(state.Transactions)
	copied.dispatchOrder = slices.Clone(state.dispatchOrder)
	return copied
}

// ProjectStats recomputes the summary counters of state.
func (state *Projection) ProjectStats() {
	stats := Stats{Work: len(state.Works), Claims: len(state.Claims), Transactions: state.Commits, Nodes: len(state.Works)}
	gates := map[string]struct{}{}
	for _, work := range state.Works {
		switch work.State {
		case "available":
			stats.Available++
		case "claimed":
			stats.Claimed++
		case "completed":
			stats.Completed++
		case "cancelled":
			stats.Cancelled++
		}
		for _, edge := range work.DependsOn {
			if edge.Kind != "work" {
				gates[work.GraphID+"\n"+GateKey(*edge.Resource, edge.Condition)] = struct{}{}
			}
		}
	}
	for _, dispatch := range state.Dispatches {
		if dispatch.State != "closed" {
			stats.Dispatches++
		}
	}
	stats.Nodes += len(gates)
	state.Stats = stats
}

// CommittedRequest returns the commit that carried requestID; ok reports
// whether the request is committed (commit is nil when folded into a checkpoint).
func (state Projection) CommittedRequest(requestID string) (*QueueCommit, bool) {
	if _, ok := state.Requests[requestID]; !ok {
		return nil, false
	}
	for index := range state.Transactions {
		if state.Transactions[index].Request.ID == requestID {
			return &state.Transactions[index], true
		}
	}
	return nil, true
}

// OpenClaim returns a Dispatch's sole Claim while it is open, or nil once settled.
func (state Projection) OpenClaim(dispatch *DispatchState) *ClaimState {
	if claim := state.Claims[dispatch.Claims[0]]; claim != nil && claim.State == "open" {
		return claim
	}
	return nil
}

// DispatchOrder returns Dispatch identities in creation order.
func (state Projection) DispatchOrder() []string {
	return slices.Clone(state.dispatchOrder)
}
