package workqueue

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSettingsMode(t *testing.T) {
	settings, err := ParseSettings([]byte(`{"pools":{"a":{}}}`))
	require.NoError(t, err)
	assert.Equal(t, ModeIssue, settings.Pools["a"].Mode)
	assert.Equal(t, ModeIssue, settings.ResolvedPools()["default"].Mode)

	settings, err = ParseSettings([]byte(`{"pools":{"a":{},"b":{"mode":"issue"}},"mode":"project"}`))
	require.NoError(t, err)
	pools := settings.ResolvedPools()
	assert.Equal(t, ModeProject, pools["a"].Mode, "pools inherit the repository mode even when declared before it")
	assert.Equal(t, ModeIssue, pools["b"].Mode)
	assert.Equal(t, ModeProject, pools["default"].Mode)

	settings, err = ParseSettings([]byte(`{"pools":{"a":{"mode":"project"}}}`))
	require.NoError(t, err)
	assert.Equal(t, ModeProject, settings.Pools["a"].Mode)
	assert.Equal(t, &IssuesSettings{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30}, settings.Issues, "project mode tracks Work with task Issues")

	settings, err = ParseSettings([]byte(`{"pools":{"a":{"mode":"project"}},"issues":{"label":"tasks"}}`))
	require.NoError(t, err)
	assert.Equal(t, "tasks", settings.Issues.Label)

	_, err = ParseSettings([]byte(`{"pools":{"a":{"mode":"project"}},"issues":false}`))
	require.ErrorContains(t, err, "work_queue.issues: must not be false: project-mode pool a tracks its Work with task Issues")

	settings, err = ParseSettings([]byte(`{"pools":{"a":{}}}`))
	require.NoError(t, err)
	assert.Nil(t, settings.Issues, "issue mode leaves Issues projection off unless configured")

	long := strings.Repeat("p", 46)
	_, err = ParseSettings([]byte(`{"pools":{"` + long + `":{"mode":"project"}}}`))
	require.ErrorContains(t, err, `work_queue.pools.`+long+`.mode: project mode labels task Issues "work:`+long+`"`)
	_, err = ParseSettings([]byte(`{"pools":{"` + long[:45] + `":{"mode":"project"}}}`))
	require.NoError(t, err, "a 50-character pool label fits")

	for _, input := range []string{`{"mode":"kanban"}`, `{"pools":{"a":{"mode":"kanban"}}}`, `{"mode":1}`} {
		_, err := ParseSettings([]byte(input))
		require.Error(t, err, input)
		assert.Contains(t, err.Error(), `must be "issue" or "project"`)
	}
}

func TestPolicyEnvMode(t *testing.T) {
	settings, err := ParseSettings([]byte(`{"pools":{"board":{"mode":"project"}}}`))
	require.NoError(t, err)
	env, err := BuildPolicyEnv(settings, "owner/repo", []string{"worker"})
	require.NoError(t, err)
	assert.Equal(t, ModeProject, env.Pools["board"].Mode)
	assert.Empty(t, env.Pools["default"].Mode)
	require.NoError(t, ValidatePolicyEnv(env))
	encoded, err := env.MarshalJSON()
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"board":{"concurrency":16,"max_attempts":3,"mode":"project"}`)
	assert.Contains(t, string(encoded), `"default":{"concurrency":16,"max_attempts":3}`)

	pool := env.Pools["board"]
	pool.Mode = ModeIssue
	env.Pools["board"] = pool
	require.ErrorContains(t, ValidatePolicyEnv(env), "policy_invalid: pool board mode must be project when set")
}

func TestPolicyEnvDeadline(t *testing.T) {
	settings, err := ParseSettings([]byte(`{"pools":{"daily":{"frequency":"daily"},"hourly":{"frequency":"every 1h"}}}`))
	require.NoError(t, err)
	env, err := BuildPolicyEnv(settings, "owner/repo", []string{"worker"})
	require.NoError(t, err)
	assert.Equal(t, 4320, env.Pools["daily"].Deadline)
	assert.Zero(t, env.Pools["hourly"].Deadline)
	require.NoError(t, ValidatePolicyEnv(env))
	encoded, err := env.MarshalJSON()
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"daily":{"concurrency":16,"max_attempts":3,"deadline":4320}`)
	assert.Contains(t, string(encoded), `"hourly":{"concurrency":16,"max_attempts":3}`)
}

func TestParsePolicyEnvDeadline(t *testing.T) {
	base := `{"version":6,"pending_limit":4096,"issues":false,"effect_scope":"owner/repo","workers":["worker"],"pools":{"default":{"concurrency":16,"max_attempts":3`
	for _, tc := range []struct {
		name      string
		deadline  string
		wantError bool
	}{
		{name: "omitted"},
		{name: "positive", deadline: `,"deadline":30`},
		{name: "null", deadline: `,"deadline":null`, wantError: true},
		{name: "zero", deadline: `,"deadline":0`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte(base + tc.deadline + `}}}`)
			env, err := ParsePolicyEnv(input)
			if tc.wantError {
				require.ErrorContains(t, err, "policy_invalid: pool default deadline")
				return
			}
			require.NoError(t, err)
			if tc.name == "positive" {
				assert.Equal(t, 30, env.Pools["default"].Deadline)
			} else {
				assert.Zero(t, env.Pools["default"].Deadline)
			}
		})
	}
}

func TestPolicyEnvMarshalPreservesNilPools(t *testing.T) {
	nilPools, err := (PolicyEnv{}).MarshalJSON()
	require.NoError(t, err)
	emptyPools, err := (PolicyEnv{Pools: map[string]PoolEnv{}}).MarshalJSON()
	require.NoError(t, err)

	assert.Contains(t, string(nilPools), `"pools":null`)
	assert.Contains(t, string(emptyPools), `"pools":{}`)
}
