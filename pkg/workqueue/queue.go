//go:build !js && !wasm

package workqueue

import (
	"context"
	"slices"
)

// queue is one job's view of the queue branch, publishing as one role.
type queue struct {
	Branch Branch
	Actor  Actor
	Policy *PolicyEnv
	// runtime prints the store's step-visible lines (JS core); nil prints none.
	runtime *runtime
}

// OpenQueue binds the runtime's queue branch to an actor of role.
func (r *runtime) OpenQueue(role string, policy *PolicyEnv) (queue, error) {
	branch, err := r.Branch()
	if err != nil {
		return queue{}, err
	}
	actor, err := r.Actor(role)
	if err != nil {
		return queue{}, err
	}
	return queue{Branch: branch, Actor: actor, Policy: policy, runtime: r}, nil
}

// branch is the queue branch printing through the queue's runtime.
func (q queue) branch() Branch {
	b := q.Branch
	if q.runtime != nil {
		b.info, b.warn = q.runtime.Info, q.runtime.Warning
	}
	return b
}

// Load reads the replayed ledger. A v3 or v5 head is converted first when the
// role may write the ledger; other roles get unsupported_protocol.
func (q queue) Load(ctx context.Context) (Snapshot, error) { return q.load(ctx, false) }

// Preview is Load for a read-only activation: a v3 or v5 head is converted in
// memory at its Git head and nothing is written. The writer converts the latest
// head itself before it publishes.
func (q queue) Preview(ctx context.Context) (Snapshot, error) { return q.load(ctx, true) }

func (q queue) load(ctx context.Context, readOnly bool) (Snapshot, error) {
	b, cleanup, err := q.branch().open(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	current, err := b.readLedger(ctx, true)
	if err != nil {
		return Snapshot{}, err
	}
	if current.Protocol == 3 || current.Protocol == 5 {
		if !slices.Contains(convertingRoles, q.Actor.Role) {
			return Snapshot{}, queueError("unsupported_protocol", "work queue protocol v6 required; the next dispatcher, producer or maintenance run converts the ledger")
		}
		administrator := q.Actor
		administrator.Role = "administrator"
		policy := q.Policy
		if current.Protocol == 3 && policy == nil && q.runtime != nil {
			if policy, err = readPolicyEnv(q.runtime.Env); err != nil {
				return Snapshot{}, err
			}
		}
		if readOnly {
			return previewConversion(b, current, administrator, policy)
		}
		if err := convertLedger(ctx, b, current, administrator, policy); err != nil {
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
func (q queue) Publish(ctx context.Context, kind string, parameters any, operationsFor OperationsFor) (Publication, error) {
	publication, err := q.branch().Publish(ctx, q.Actor, kind, parameters, operationsFor)
	if err == nil && q.runtime != nil && publication.Committed && !publication.Recovered && publication.Commit != nil {
		writeWorkQueueUpdateSummary(q.runtime, publication.State, *publication.Commit, publication.Head, q.Branch.Name)
	}
	return publication, err
}

// Checkpoint checkpoints the ledger as the queue's actor (see Branch.CheckpointWith).
func (q queue) Checkpoint(ctx context.Context, minimumLines int, before BeforeCheckpoint) (CheckpointResult, error) {
	return q.branch().CheckpointWith(ctx, q.Actor, minimumLines, before)
}

// ReleaseAssignment releases a non-closed Dispatch as reconciler while stillApplies
// holds (re-checked on every retry); replay cancels its open Claim with reason and
// Work whose attempts are exhausted is cancelled in the same commit.
func (q queue) ReleaseAssignment(ctx context.Context, dispatchID, reason string, stillApplies func(Projection) bool) (Publication, error) {
	reconciler := q
	reconciler.Actor.Role = "reconciler"
	return reconciler.Publish(ctx, "release", ReleaseParameters{DispatchID: dispatchID, Reason: reason}, func(state Projection, _ Request) ([]Operation, error) {
		if stillApplies != nil && !stillApplies(state) {
			return nil, nil
		}
		return releaseOperations(state, dispatchID, reason, q.Policy), nil
	})
}
