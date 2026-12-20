//go:build !js && !wasm

package workqueue

import (
	"context"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// queue is one job's view of the queue branch, publishing as one role.
type queue struct {
	Branch Branch
	Actor  protocol.Actor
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
		b.info = q.runtime.Info
	}
	return b
}

// Load reads the replayed ledger.
func (q queue) Load(ctx context.Context) (Snapshot, error) {
	b, cleanup, err := q.branch().open(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	return b.snapshot(ctx)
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
func (q queue) ReleaseAssignment(ctx context.Context, dispatchID, reason string, stillApplies func(protocol.Projection) bool) (Publication, error) {
	reconciler := q
	reconciler.Actor.Role = "reconciler"
	return reconciler.Publish(ctx, "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: reason}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		if stillApplies != nil && !stillApplies(state) {
			return nil, nil
		}
		return protocol.ReleaseOperations(state, dispatchID, reason, attemptsOf(q.Policy)), nil
	})
}
