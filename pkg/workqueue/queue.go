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
}

// Load reads the replayed ledger.
func (q queue) Load(ctx context.Context) (Snapshot, error) {
	b, cleanup, err := q.Branch.open(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	return b.snapshot(ctx)
}

// Publish publishes one request as the queue's actor; operationsFor is re-planned
// on every compare-and-swap retry and returning none commits nothing.
func (q queue) Publish(ctx context.Context, kind string, parameters any, operationsFor OperationsFor) (Publication, error) {
	return q.Branch.Publish(ctx, q.Actor, kind, parameters, operationsFor)
}
