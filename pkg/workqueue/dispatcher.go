//go:build !js && !wasm

package workqueue

import (
	"context"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// garbageCounts are the Work one garbage collection cancelled per reason.
type garbageCounts struct {
	DeadlineExceeded int `json:"deadline_exceeded"`
	DependencyFailed int `json:"dependency_failed"`
}

// collectGarbageWith runs one garbage collection of pool at cutoff on q.
func collectGarbageWith(ctx context.Context, q queue, pool string, cutoff int64) (garbageCounts, error) {
	loaded, err := q.Load(ctx)
	if err != nil {
		return garbageCounts{}, err
	}
	latest := loaded.State
	counts := garbageCounts{}
	cancelBatch := func(workIDs []string, reason string) error {
		for offset := 0; offset < len(workIDs); offset += protocol.OperationsPerCommit {
			ids := workIDs[offset:min(offset+protocol.OperationsPerCommit, len(workIDs))]
			candidates := map[string]struct{}{}
			for _, id := range ids {
				candidates[id] = struct{}{}
			}
			published, err := q.Publish(ctx, "cancel_work", protocol.CancelWorkParameters{WorkIDs: ids, Reason: reason}, func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
				return protocol.GarbageOperations(state, pool, cutoff, candidates, reason)
			})
			if err != nil {
				return err
			}
			latest = published.State
			if published.Commit != nil {
				if reason == "deadline_exceeded" {
					counts.DeadlineExceeded += len(published.Commit.Operations)
				} else {
					counts.DependencyFailed += len(published.Commit.Operations)
				}
			}
		}
		return nil
	}
	expired, _ := protocol.GarbageWork(latest, pool, cutoff, nil)
	if err := cancelBatch(expired, "deadline_exceeded"); err != nil {
		return counts, err
	}
	_, unreachable := protocol.GarbageWork(latest, pool, cutoff, nil)
	if err := cancelBatch(unreachable, "dependency_failed"); err != nil {
		return counts, err
	}
	return counts, nil
}
