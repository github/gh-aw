package workqueue

// convertingRoles are the roles whose jobs may write the ledger and therefore
// convert a v3 or v5 head before reading it.
var convertingRoles = []string{"dispatcher", "producer", "administrator", "reconciler"}

// defaultMaxAttempts applies to a pool the policy does not configure.
const defaultMaxAttempts = 3

// maxAttemptsFor returns the configured attempt limit of a pool.
func maxAttemptsFor(policy *PolicyEnv, pool string) int {
	if policy != nil {
		if entry, ok := policy.Pools[pool]; ok {
			return entry.MaxAttempts
		}
	}
	return defaultMaxAttempts
}

// exhaustedCancellation returns WorkCancellation{attempts_exhausted} for a cancelled
// Claim whose Work has used its last attempt (the cancellation itself increments
// attempts), or nil.
func exhaustedCancellation(state Projection, claim *ClaimState, policy *PolicyEnv) []Operation {
	work := state.Works[claim.WorkID]
	if work.Attempts+1 < maxAttemptsFor(policy, work.Pool) {
		return nil
	}
	operation, _ := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: work.WorkID, Reason: "attempts_exhausted", ClaimID: claim.ClaimID})
	return []Operation{operation}
}

// releaseOperations releases a non-closed Dispatch: Release (replay cancels its open
// Claim) plus the attempts rule for that Work. Nil when nothing is open.
func releaseOperations(state Projection, dispatchID, reason string, policy *PolicyEnv) []Operation {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil {
		return nil
	}
	claim := state.OpenClaim(dispatch)
	if claim == nil {
		return nil
	}
	release, _ := Op(ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: reason})
	return append([]Operation{release}, exhaustedCancellation(state, claim, policy)...)
}
