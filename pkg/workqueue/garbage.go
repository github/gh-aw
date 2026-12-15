package workqueue

import "slices"

// GarbageWork plans the garbage of one pool at now (ms): available Work past its
// deadline, then available Work with a cancelled Work predecessor, counting earlier
// dependency cancellations in this plan. Expired Work is not a failed predecessor
// until its cancellation is committed. A non-nil candidates set restricts the plan
// to those Work IDs. Both lists are in causal admission order.
func GarbageWork(state Projection, pool string, now int64, candidates map[string]struct{}) (expired, unreachable []string) {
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
