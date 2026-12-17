package workqueue

import (
	"cmp"
	"slices"
)

// garbageWork plans the garbage of one pool at now (ms): available Work past its
// deadline, then available Work with a cancelled Work predecessor, counting earlier
// dependency cancellations in this plan. Expired Work is not a failed predecessor
// until its cancellation is committed. A non-nil candidates set restricts the plan
// to those Work IDs. Both lists are in causal admission order.
func garbageWork(state Projection, pool string, now int64, candidates map[string]struct{}) (expired, unreachable []string) {
	available := []*WorkState{}
	for _, work := range state.Works {
		if work.Pool != pool || work.State != "available" {
			continue
		}
		if candidates != nil {
			if _, ok := candidates[work.WorkID]; !ok {
				continue
			}
		}
		available = append(available, work)
	}
	slices.SortFunc(available, func(a, b *WorkState) int { return FIFOCompare(a.Position, b.Position) })
	expired = []string{}
	expiredIDs := map[string]struct{}{}
	for _, work := range available {
		if work.Deadline != 0 && now >= work.AdmittedAt+int64(work.Deadline)*60000 {
			expired = append(expired, work.WorkID)
			expiredIDs[work.WorkID] = struct{}{}
		}
	}
	unreachable = []string{}
	dead := map[string]struct{}{}
	for added := true; added; {
		added = false
		for _, work := range available {
			if _, ok := expiredIDs[work.WorkID]; ok {
				continue
			}
			if _, ok := dead[work.WorkID]; ok {
				continue
			}
			if !state.HasFailedDependency(work) && !slices.ContainsFunc(work.DependsOn, func(edge Dependency) bool {
				_, gone := dead[edge.WorkID]
				return edge.Kind == "work" && gone
			}) {
				continue
			}
			unreachable = append(unreachable, work.WorkID)
			dead[work.WorkID] = struct{}{}
			added = true
		}
	}
	return expired, unreachable
}

// overflowWork plans the max_count garbage of one pool at now (ms): while its
// pending Work (available or claimed) exceeds maxCount, the excess available Work,
// lowest priority (largest number) first, then causal admission order (oldest first).
// Claimed Work counts but is never planned; maxCount 0 plans nothing. Expired and
// unreachable Work (garbageWork) is neither counted nor planned: its own collection
// frees its slot, so live Work is never evicted to make room for it. A non-nil
// candidates set restricts the plan, not the count.
func overflowWork(state Projection, pool string, maxCount int, now int64, candidates map[string]struct{}) []string {
	overflow := []string{}
	if maxCount == 0 {
		return overflow
	}
	expired, unreachable := garbageWork(state, pool, now, nil)
	dead := make(map[string]struct{}, len(expired)+len(unreachable))
	for _, id := range slices.Concat(expired, unreachable) {
		dead[id] = struct{}{}
	}
	available := []*WorkState{}
	pending := 0
	for _, work := range state.Works {
		if work.Pool != pool || work.State != "available" && work.State != "claimed" {
			continue
		}
		if _, gone := dead[work.WorkID]; gone {
			continue
		}
		pending++
		if work.State == "available" {
			available = append(available, work)
		}
	}
	excess := min(pending-maxCount, len(available))
	if excess <= 0 {
		return overflow
	}
	slices.SortFunc(available, func(a, b *WorkState) int {
		return cmp.Or(cmp.Compare(b.Priority, a.Priority), FIFOCompare(a.Position, b.Position))
	})
	for _, work := range available[:excess] {
		if candidates != nil {
			if _, ok := candidates[work.WorkID]; !ok {
				continue
			}
		}
		overflow = append(overflow, work.WorkID)
	}
	return overflow
}
