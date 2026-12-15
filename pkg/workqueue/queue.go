//go:build !js && !wasm

package workqueue

import (
	"context"
	"slices"
)

// Queue is one job's view of the queue branch, publishing as one role.
type Queue struct {
	Branch Branch
	Actor  Actor
	Policy *PolicyEnv
}

// OpenQueue binds the runtime's queue branch to an actor of role.
func (r *Runtime) OpenQueue(role string, policy *PolicyEnv) (Queue, error) {
	branch, err := r.Branch()
	if err != nil {
		return Queue{}, err
	}
	actor, err := r.Actor(role)
	if err != nil {
		return Queue{}, err
	}
	return Queue{Branch: branch, Actor: actor, Policy: policy}, nil
}

// Load reads the replayed ledger. A v3 or v5 head is converted first when the
// role may write the ledger; other roles get unsupported_protocol.
func (q Queue) Load(ctx context.Context) (Snapshot, error) {
	b, cleanup, err := q.Branch.open(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	current, err := b.readLedger(ctx, true)
	if err != nil {
		return Snapshot{}, err
	}
	if current.Protocol == 3 || current.Protocol == 5 {
		if !slices.Contains(ConvertingRoles, q.Actor.Role) {
			return Snapshot{}, queueError("unsupported_protocol", "work queue protocol v6 required; the next dispatcher, producer or maintenance run converts the ledger")
		}
		administrator := q.Actor
		administrator.Role = "administrator"
		if err := convertLedger(ctx, b, current, administrator, q.Policy); err != nil {
			return Snapshot{}, err
		}
		if current, err = b.snapshot(ctx); err != nil {
			return Snapshot{}, err
		}
	}
	return current, nil
}

// Publish publishes one request as the queue's actor; operationsFor is re-planned
// on every compare-and-swap retry and returning none commits nothing.
func (q Queue) Publish(ctx context.Context, kind string, parameters any, operationsFor OperationsFor) (Publication, error) {
	return q.Branch.Publish(ctx, q.Actor, kind, parameters, operationsFor)
}

// ReleaseAssignment releases a non-closed Dispatch as reconciler while stillApplies
// holds (re-checked on every retry); replay cancels its open Claim with reason and
// Work whose attempts are exhausted is cancelled in the same commit.
func (q Queue) ReleaseAssignment(ctx context.Context, dispatchID, reason string, stillApplies func(Projection) bool) (Publication, error) {
	reconciler := q
	reconciler.Actor.Role = "reconciler"
	return reconciler.Publish(ctx, "release", ReleaseParameters{DispatchID: dispatchID, Reason: reason}, func(state Projection, _ Request) ([]Operation, error) {
		if stillApplies != nil && !stillApplies(state) {
			return nil, nil
		}
		return ReleaseOperations(state, dispatchID, reason, q.Policy), nil
	})
}
