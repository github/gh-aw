package workqueue

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func projectItem(id string) Resource {
	return Resource{Kind: "project_item", Host: "github.com", Repository: testRepository, RepositoryID: "1", ResourceID: id, Number: "7"}
}

func trackerLink(t *testing.T, log []QueueCommit, workID string, tracker Resource) QueueCommit {
	t.Helper()
	ops := mustOps(t, TrackerLinkOperation{Kind: "TrackerLink", WorkID: workID, Tracker: tracker})
	return buildTestCommit(t, log, testProjector, "tracker_link", TrackerLinkParameters{Operations: ops}, ops)
}

func TestTrackerLinkProjectItem(t *testing.T) {
	a, b := testWork(t, "a", nil), testWork(t, "b", nil)
	log := testSubmit(t, nil, a, b)
	ops := mustOps(t, TrackerLinkOperation{Kind: "TrackerLink", WorkID: a.WorkID, Tracker: projectItem("PVTI_card")})
	linked := appendTestCommit(t, log, testProjector, "tracker_link", TrackerLinkParameters{Operations: ops}, ops)
	state, err := Replay(linked)
	require.NoError(t, err)
	require.NotNil(t, state.Works[a.WorkID].Tracker)
	assert.Equal(t, projectItem("PVTI_card"), *state.Works[a.WorkID].Tracker)

	rejectAppend(t, linked, trackerLink(t, linked, b.WorkID, projectItem("PVTI_card")), "tracker_binding_conflict")
	rejectAppend(t, log, trackerLink(t, log, a.WorkID, projectItem("12")), "resource_invalid")
	pullRequest := issueResource("5")
	pullRequest.Kind = "pull_request"
	rejectAppend(t, log, trackerLink(t, log, a.WorkID, pullRequest), "resource_invalid")
	foreign := projectItem("PVTI_card")
	foreign.Host = "example.com"
	rejectAppend(t, log, trackerLink(t, log, a.WorkID, foreign), "resource_unauthorized")
}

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
	assert.Contains(t, string(encoded), `"board":{"concurrency":1,"per_account_limit":0,"max_attempts":1,"mode":"project"}`)
	assert.Contains(t, string(encoded), `"default":{"concurrency":1,"per_account_limit":0,"max_attempts":1}`)

	pool := env.Pools["board"]
	pool.Mode = ModeIssue
	env.Pools["board"] = pool
	require.ErrorContains(t, ValidatePolicyEnv(env), "policy_invalid: pool board mode must be project when set")
}
