package workqueue

import "github.com/github/gh-aw/pkg/workqueue/protocol"

// defaultMaxAttempts applies to a pool the policy does not configure.
const defaultMaxAttempts = 3

// attemptsOf returns the attempt limits of the compiled policy; pools it does
// not configure get defaultMaxAttempts.
func attemptsOf(policy *PolicyEnv) protocol.MaxAttempts {
	attempts := protocol.MaxAttempts{Default: defaultMaxAttempts}
	if policy != nil {
		attempts.Pools = make(map[string]int, len(policy.Pools))
		for pool, entry := range policy.Pools {
			attempts.Pools[pool] = entry.MaxAttempts
		}
	}
	return attempts
}
