package workqueue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// PolicyEnvVersion is the protocol version of the compiled policy environment.
const PolicyEnvVersion = 6

// PolicyEnv is the compiled per-invocation queue policy carried in
// GH_AW_WORK_QUEUE_POLICY. It replaces any installed ledger Policy: pool limits
// take effect on the next run that carries them.
//
// Every pool routes to every approved worker, so the environment lists each worker
// once instead of repeating a profile map per pool. Worker profile <id> runs
// .github/workflows/<id>.lock.yml within EffectScope; submissions default to the
// first (smallest) worker ID.
type PolicyEnv struct {
	Version      int
	PendingLimit int
	// Issues is nil when Issue projection is disabled (encoded as false).
	Issues *IssuesEnv
	// EffectScope is the owner/name repository every worker's effects stay in. The
	// compiler emits an Actions expression that is bound at run time.
	EffectScope string
	// Workers are the approved worker workflow IDs, sorted and unique.
	Workers []string
	Pools   map[string]PoolEnv
	// PruneClaimBranches applies only to trusted maintenance.
	PruneClaimBranches bool
}

// IssuesEnv configures the best-effort Issue projection.
type IssuesEnv struct {
	Label             string `json:"label"`
	TitlePrefix       string `json:"title_prefix"`
	OrphanedAfterDays int    `json:"orphaned_after_days,omitempty"`
}

// PoolEnv holds one pool's scheduling limits.
type PoolEnv struct {
	Concurrency int    `json:"concurrency"`
	MaxAttempts int    `json:"max_attempts"`
	Mode        string `json:"mode,omitempty"`
	Deadline    int    `json:"deadline,omitempty"`
	MaxCount    int    `json:"max_count,omitempty"`
}

type policyEnvWire struct {
	Version      int                          `json:"version"`
	PendingLimit int                          `json:"pending_limit"`
	Issues       json.RawMessage              `json:"issues"`
	EffectScope  string                       `json:"effect_scope"`
	Workers      []string                     `json:"workers"`
	Pools        map[string]policyEnvPoolWire `json:"pools"`

	PruneClaimBranches bool `json:"prune_claim_branches,omitempty"`
}

type policyEnvPoolWire struct {
	Concurrency int             `json:"concurrency"`
	MaxAttempts int             `json:"max_attempts"`
	Mode        string          `json:"mode,omitempty"`
	Deadline    json.RawMessage `json:"deadline,omitempty"`
	MaxCount    json.RawMessage `json:"max_count,omitempty"`
}

// MarshalJSON encodes disabled Issues as false.
func (env PolicyEnv) MarshalJSON() ([]byte, error) {
	issues := json.RawMessage("false")
	if env.Issues != nil {
		encoded, err := json.Marshal(env.Issues)
		if err != nil {
			return nil, err
		}
		issues = encoded
	}
	var pools map[string]policyEnvPoolWire
	if env.Pools != nil {
		pools = make(map[string]policyEnvPoolWire, len(env.Pools))
		for name, pool := range env.Pools {
			wirePool := policyEnvPoolWire{Concurrency: pool.Concurrency, MaxAttempts: pool.MaxAttempts, Mode: pool.Mode}
			if pool.Deadline != 0 {
				deadline, err := json.Marshal(pool.Deadline)
				if err != nil {
					return nil, err
				}
				wirePool.Deadline = deadline
			}
			if pool.MaxCount != 0 {
				maxCount, err := json.Marshal(pool.MaxCount)
				if err != nil {
					return nil, err
				}
				wirePool.MaxCount = maxCount
			}
			pools[name] = wirePool
		}
	}
	return json.Marshal(policyEnvWire{Version: env.Version, PendingLimit: env.PendingLimit, Issues: issues, EffectScope: env.EffectScope, Workers: env.Workers, Pools: pools, PruneClaimBranches: env.PruneClaimBranches})
}

// ParsePolicyEnv decodes and validates a closed v6 policy environment.
func ParsePolicyEnv(data []byte) (PolicyEnv, error) {
	var wire policyEnvWire
	if err := decodeClosedJSON(data, &wire); err != nil {
		return PolicyEnv{}, fmt.Errorf("policy_invalid: %w", err)
	}
	pools := make(map[string]PoolEnv, len(wire.Pools))
	for name, pool := range wire.Pools {
		decoded := PoolEnv{Concurrency: pool.Concurrency, MaxAttempts: pool.MaxAttempts, Mode: pool.Mode}
		if len(pool.Deadline) > 0 {
			if err := json.Unmarshal(pool.Deadline, &decoded.Deadline); err != nil || decoded.Deadline < 1 || decoded.Deadline > deadlineMinutesMax {
				return PolicyEnv{}, fmt.Errorf("policy_invalid: pool %s deadline must be an integer in 1..%d", name, deadlineMinutesMax)
			}
		}
		if len(pool.MaxCount) > 0 {
			if err := json.Unmarshal(pool.MaxCount, &decoded.MaxCount); err != nil || decoded.MaxCount < 1 || decoded.MaxCount > maxPendingWork {
				return PolicyEnv{}, fmt.Errorf("policy_invalid: pool %s max_count must be an integer in 1..%d", name, maxPendingWork)
			}
		}
		pools[name] = decoded
	}
	env := PolicyEnv{Version: wire.Version, PendingLimit: wire.PendingLimit, EffectScope: wire.EffectScope, Workers: wire.Workers, Pools: pools, PruneClaimBranches: wire.PruneClaimBranches}
	if trimmed := bytes.TrimSpace(wire.Issues); !bytes.Equal(trimmed, []byte("false")) {
		issues := &IssuesEnv{}
		if err := decodeClosedJSON(trimmed, issues); err != nil {
			return PolicyEnv{}, fmt.Errorf("policy_invalid: issues: %w", err)
		}
		env.Issues = issues
	}
	return env, ValidatePolicyEnv(env)
}

// decodeClosedJSON decodes exactly one JSON value without unknown fields.
func decodeClosedJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON data")
	}
	return nil
}

// ValidatePolicyEnv checks the closed v6 shape and bounds; repository-bound
// templates must already be bound.
func ValidatePolicyEnv(env PolicyEnv) error {
	if env.Version != PolicyEnvVersion {
		return errors.New("unsupported_protocol: work queue policy environment v6 required")
	}
	if env.PendingLimit < 1 || env.PendingLimit > 4096 {
		return errors.New("policy_invalid: pending_limit must be an integer in 1..4096")
	}
	if env.Issues != nil {
		if env.Issues.Label == "" || len(env.Issues.Label) > 64 || env.Issues.TitlePrefix == "" || len(env.Issues.TitlePrefix) > 128 {
			return errors.New("policy_invalid: issues require a label and title_prefix")
		}
		if env.Issues.OrphanedAfterDays < 0 || env.Issues.OrphanedAfterDays > 3650 {
			return errors.New("policy_invalid: orphaned_after_days must be an integer in 1..3650")
		}
	}
	if !repositoryPattern.MatchString(env.EffectScope) {
		return errors.New("policy_invalid: effect_scope must be owner/name")
	}
	if len(env.Workers) == 0 || len(env.Workers) > 256 {
		return errors.New("policy_invalid: policy must approve 1..256 workers")
	}
	previous := ""
	for _, worker := range env.Workers {
		if !workerIDPattern.MatchString(worker) || strings.Contains(worker, "..") || !validIdentity(worker, false, 256) {
			return fmt.Errorf("policy_invalid: invalid worker %q", worker)
		}
		// Worker IDs are nonempty, so the first always sorts after "".
		if worker <= previous {
			return errors.New("policy_invalid: workers must be sorted and unique")
		}
		previous = worker
	}
	if len(env.Pools) == 0 || len(env.Pools) > 64 {
		return errors.New("policy_invalid: policy must define 1..64 pools")
	}
	for name, pool := range env.Pools {
		if !validIdentity(name, false, 256) {
			return fmt.Errorf("policy_invalid: invalid pool %q", name)
		}
		if pool.Concurrency < 1 || pool.Concurrency > 4096 || pool.MaxAttempts < 1 || pool.MaxAttempts > 16 {
			return fmt.Errorf("policy_invalid: pool %s limits are out of range", name)
		}
		if pool.Mode != "" && pool.Mode != ModeProject {
			return fmt.Errorf("policy_invalid: pool %s mode must be project when set", name)
		}
		if pool.Deadline < 0 || pool.Deadline > deadlineMinutesMax {
			return fmt.Errorf("policy_invalid: pool %s deadline must be in 0..%d", name, deadlineMinutesMax)
		}
		if pool.MaxCount < 0 || pool.MaxCount > maxPendingWork {
			return fmt.Errorf("policy_invalid: pool %s max_count must be in 0..%d", name, maxPendingWork)
		}
		if pool.MaxCount != 0 && pool.MaxCount <= pool.Concurrency {
			return fmt.Errorf("policy_invalid: pool %s max_count must exceed its concurrency", name)
		}
	}
	return nil
}

// BuildPolicyEnv derives the v6 environment from aw.json preferences and the
// approved AW worker workflow IDs. Every pool ("default" plus each configured
// pool) may route to every worker. repository may be an Actions expression that
// is bound at run time; callers validate after binding it.
func BuildPolicyEnv(settings Settings, repository string, workflows []string) (PolicyEnv, error) {
	names := slices.Clone(workflows)
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 || len(names) > 256 {
		return PolicyEnv{}, errors.New("work_queue.pools: AW must approve 1..256 worker workflows; update .github/workflows/aw.json")
	}
	for _, name := range names {
		if !workerIDPattern.MatchString(name) || strings.Contains(name, "..") {
			return PolicyEnv{}, fmt.Errorf("work_queue.pools: AW worker target %q must be a workflow ID, not a path", name)
		}
	}
	pool := func(preferences PoolSettings) PoolEnv {
		env := PoolEnv{Concurrency: preferences.Concurrency, MaxAttempts: preferences.Retry.MaxAttempts, Deadline: preferences.Deadline, MaxCount: preferences.MaxCount}
		if preferences.Mode == ModeProject {
			env.Mode = ModeProject
		}
		return env
	}
	env := PolicyEnv{Version: PolicyEnvVersion, PendingLimit: settings.PendingLimit, EffectScope: repository, Workers: names, Pools: map[string]PoolEnv{}, PruneClaimBranches: settings.PruneClaimBranches}
	for name, preferences := range settings.ResolvedPools() {
		env.Pools[name] = pool(preferences)
	}
	if settings.Issues != nil {
		env.Issues = &IssuesEnv{Label: settings.Issues.Label, TitlePrefix: settings.Issues.TitlePrefix, OrphanedAfterDays: settings.Issues.OrphanedAfterDays}
	}
	return env, nil
}

// poolEnvOf returns the configured pool of policy.
func poolEnvOf(policy *PolicyEnv, name string) (PoolEnv, error) {
	if policy != nil {
		if pool, ok := policy.Pools[name]; ok {
			return pool, nil
		}
	}
	return PoolEnv{}, queueError("pool_invalid", "pool %s is not configured", name)
}

// policyAllowsWorker reports whether policy still routes pool to worker id.
func policyAllowsWorker(policy *PolicyEnv, pool, id string) bool {
	if policy == nil {
		return false
	}
	if _, ok := policy.Pools[pool]; !ok {
		return false
	}
	return slices.Contains(policy.Workers, id)
}
