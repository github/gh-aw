//go:build !integration

package workqueue

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSettingsMaxCount(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]int{`50`: 50, `false`: 0} {
		settings, err := ParseSettings([]byte(`{"max_count":` + raw + `}`))
		require.NoError(t, err, raw)
		assert.Equal(t, want, settings.MaxCount, raw)
	}
	for _, bad := range []string{`0`, `4097`, `"50"`, `true`, `null`, `1.5`} {
		_, err := ParseSettings([]byte(`{"max_count":` + bad + `}`))
		require.ErrorContains(t, err, "must be false or an integer in 1..4096", bad)
	}
	for config, property := range map[string]string{
		`{"max_count":16}`: "work_queue.max_count",
		`{"concurrency":4,"max_count":50,"pools":{"wide":{"concurrency":64}}}`: "work_queue.pools.wide.max_count",
		`{"pools":{"default":{"concurrency":8,"max_count":8}}}`:                "work_queue.pools.default.max_count",
	} {
		_, err := ParseSettings([]byte(config))
		require.ErrorContains(t, err, property+": must be false or greater than the pool's concurrency", config)
	}
	for _, config := range []string{`{"concurrency":4,"max_count":5}`, `{"max_count":8,"pools":{"default":{"concurrency":4}}}`} {
		_, err := ParseSettings([]byte(config))
		require.NoError(t, err, config)
	}
}

const maxCountSettings = `{"max_count":50,"pools":{"small":{"max_count":20},"open":{"max_count":false},"inherited":{}}}`

func TestResolvePoolMaxCount(t *testing.T) {
	t.Parallel()
	settings, err := ParseSettings([]byte(maxCountSettings))
	require.NoError(t, err)
	pools := settings.ResolvedPools()
	assert.Equal(t, 20, pools["small"].MaxCount)
	assert.Zero(t, pools["open"].MaxCount, "an explicit pool false beats the repository default")
	assert.Equal(t, 50, pools["inherited"].MaxCount)
	assert.Equal(t, 50, pools["default"].MaxCount)
}

func TestPolicyEnvMaxCount(t *testing.T) {
	t.Parallel()
	settings, err := ParseSettings([]byte(maxCountSettings))
	require.NoError(t, err)
	env, err := BuildPolicyEnv(settings, "owner/repo", []string{"worker"})
	require.NoError(t, err)
	require.NoError(t, ValidatePolicyEnv(env))
	encoded, err := json.Marshal(env)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"small":{"concurrency":16,"max_attempts":3,"max_count":20}`)
	assert.Contains(t, string(encoded), `"open":{"concurrency":16,"max_attempts":3}`)
	decoded, err := ParsePolicyEnv(encoded)
	require.NoError(t, err)
	assert.Equal(t, env.Pools, decoded.Pools)

	policy := func(maxCount string) []byte {
		return []byte(`{"version":6,"pending_limit":8,"issues":false,"effect_scope":"owner/repo","workers":["worker"],"pools":{"default":{"concurrency":2,"max_attempts":3,"max_count":` + maxCount + `}}}`)
	}
	for _, bad := range []string{`0`, `null`, `4097`} {
		_, err := ParsePolicyEnv(policy(bad))
		require.ErrorContains(t, err, "policy_invalid: pool default max_count", bad)
	}
	_, err = ParsePolicyEnv(policy(`2`))
	require.ErrorContains(t, err, "policy_invalid: pool default max_count must exceed its concurrency")
	require.NoError(t, validatePolicyEnvJSON(policy(`3`)))
	requireCode(t, validatePolicyEnvJSON(policy(`0`)), "policy_invalid")
	requireCode(t, validatePolicyEnvJSON(policy(`2`)), "policy_invalid")
}

func TestOverflowWork(t *testing.T) {
	t.Parallel()
	prioritized := func(key string, priority int) func(*testing.T) WorkDefinition {
		return func(t *testing.T) WorkDefinition {
			return testWork(t, key, func(work *WorkDefinition) { work.Priority = priority })
		}
	}
	mixed := []func(*testing.T) WorkDefinition{prioritized("a", 3), prioritized("b", 5), prioritized("c", 1), prioritized("d", 5), prioritized("e", 3)}
	for _, tc := range []struct {
		name       string
		works      []func(*testing.T) WorkDefinition
		claims     int
		cancelled  []string
		maxCount   int
		candidates []string
		want       []string
	}{
		{name: "unlimited", works: []func(*testing.T) WorkDefinition{prioritized("a", 3), prioritized("b", 3)}, maxCount: 0, want: []string{}},
		{name: "within limit", works: []func(*testing.T) WorkDefinition{prioritized("a", 3), prioritized("b", 3)}, maxCount: 2, want: []string{}},
		{name: "other pools ignored", works: []func(*testing.T) WorkDefinition{prioritized("a", 3), prioritized("b", 3), func(t *testing.T) WorkDefinition {
			return testWork(t, "x", func(work *WorkDefinition) { work.Pool, work.GraphID, work.Priority = "other", "h", 5 })
		}}, maxCount: 1, want: []string{"a"}},
		{name: "claimed counts, never planned", works: []func(*testing.T) WorkDefinition{prioritized("a", 1), prioritized("b", 3), prioritized("c", 3)}, claims: 1, maxCount: 1, want: []string{"b", "c"}},
		{name: "candidates restrict plan, not count", works: mixed, maxCount: 2, candidates: []string{"d", "a"}, want: []string{"d", "a"}},
		{name: "unreachable Work neither counted nor planned", works: []func(*testing.T) WorkDefinition{prioritized("p", 3), prioritized("a", 3), prioritized("b", 3), func(t *testing.T) WorkDefinition {
			return testWork(t, "c", func(work *WorkDefinition) {
				work.Priority = 1
				work.DependsOn = []Dependency{{Kind: "work", WorkID: NodeID("graph", "p")}}
			})
		}}, cancelled: []string{"p"}, maxCount: 2, want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			works := make([]WorkDefinition, len(tc.works))
			for index, build := range tc.works {
				works[index] = build(t)
			}
			log := testSubmit(t, nil, works...)
			if tc.claims > 0 {
				var decision Decision
				log, decision = testDispatchNext(t, log, testDispatchParameters(func(parameters *DispatchParameters) { parameters.MaxClaims = tc.claims }))
				require.NotEmpty(t, decision.Operations)
			}
			for _, key := range tc.cancelled {
				id := NodeID("graph", key)
				log = appendTestCommit(t, log, testProducer, "cancel_work", CancelWorkParameters{WorkIDs: []string{id}, Reason: "operator"}, mustOps(t, WorkCancellationOperation{Kind: "WorkCancellation", WorkID: id, Reason: "operator"}))
			}
			state, err := replay(log)
			require.NoError(t, err)
			var candidates map[string]struct{}
			if tc.candidates != nil {
				candidates = map[string]struct{}{}
				for _, key := range tc.candidates {
					candidates[NodeID("graph", key)] = struct{}{}
				}
			}
			want := make([]string, len(tc.want))
			for index, key := range tc.want {
				want[index] = NodeID("graph", key)
			}
			got := overflowWork(state, "default", tc.maxCount, 1, candidates)
			require.NotNil(t, got)
			assert.Equal(t, want, got)
		})
	}
}

func TestDispatcherTickCollectsOverMaxCount(t *testing.T) {
	ledger := newControlLedger(t)
	prioritized := func(key string, priority int) WorkDefinition {
		return testWork(t, key, func(work *WorkDefinition) { work.Priority = priority })
	}
	child := testWork(t, "child", func(work *WorkDefinition) {
		work.Priority = 1
		work.DependsOn = []Dependency{{Kind: "work", WorkID: NodeID("graph", "w2")}}
	})
	ledger.submit(testProducer, 1000, prioritized("w1", 3), prioritized("w2", 5), prioritized("w3", 1), prioritized("w4", 5), prioritized("w5", 3), child)
	policy := controlScenarioPolicy(16, 2)
	policy["pools"].(map[string]any)["default"].(map[string]any)["max_count"] = 3
	reports := runGoScenario(t, scenario{Ledger: ledger.text(), Policy: policy, Steps: []scenarioStep{dispatchTick(200000, 2, 2)}, scope: "control"})
	var report scenarioReport
	require.NoError(t, json.Unmarshal([]byte(reports[0]), &report))
	assert.Equal(t, 0, report.Exit)
	state, err := ReplayLedger([]byte(report.Ledger))
	require.NoError(t, err)
	for key, reason := range map[string]string{"w1": "max_count_exceeded", "w2": "max_count_exceeded", "w4": "max_count_exceeded", "child": "dependency_failed"} {
		work := state.Works[NodeID("graph", key)]
		assert.Equal(t, "cancelled", work.State, key)
		assert.Equal(t, reason, work.CancellationReason, key)
	}
	for _, key := range []string{"w3", "w5"} {
		assert.NotEqual(t, "cancelled", state.Works[NodeID("graph", key)].State, key)
	}
	assert.Contains(t, report.Summary, "Work queue garbage collection: 0 expired, 1 unreachable, 3 over max_count.")
}

// TestDispatcherTickReplansOverflowAfterConcurrentClaim races the first
// max_count publication with another dispatcher claiming planned Work: the
// retry skips the claimed Work and a further round cancels its replacement.
func TestDispatcherTickReplansOverflowAfterConcurrentClaim(t *testing.T) {
	works := []WorkDefinition{}
	for _, key := range []string{"w1", "w2", "w3", "w4", "w5"} {
		works = append(works, testWork(t, key, nil))
	}
	submitted := testSubmit(t, nil, works...)
	claimed, decision := testDispatchNext(t, submitted, testDispatchParameters(func(parameters *DispatchParameters) { parameters.MaxClaims, parameters.Concurrency = 1, 2 }))
	require.NotEmpty(t, decision.Operations)
	initial, err := Serialize(submitted)
	require.NoError(t, err)
	raced, err := Serialize(claimed)
	require.NoError(t, err)
	policy := controlScenarioPolicy(16, 2)
	policy["pools"].(map[string]any)["default"].(map[string]any)["max_count"] = 3
	reports := runGoScenario(t, scenario{Ledger: string(initial), Policy: policy, GitHub: map[string]any{"race": []any{string(raced)}}, Steps: []scenarioStep{dispatchTick(200000, 2, 2)}, scope: "control"})
	var report scenarioReport
	require.NoError(t, json.Unmarshal([]byte(reports[0]), &report))
	state, err := ReplayLedger([]byte(report.Ledger))
	require.NoError(t, err)
	assert.Equal(t, "claimed", state.Works[NodeID("graph", "w1")].State, "the concurrent claim stands")
	for _, key := range []string{"w2", "w3"} {
		work := state.Works[NodeID("graph", key)]
		assert.Equal(t, "cancelled", work.State, key)
		assert.Equal(t, "max_count_exceeded", work.CancellationReason, key)
	}
	for _, key := range []string{"w4", "w5"} {
		assert.NotEqual(t, "cancelled", state.Works[NodeID("graph", key)].State, key)
	}
	assert.Contains(t, report.Summary, "Work queue garbage collection: 0 expired, 0 unreachable, 2 over max_count.")
}
