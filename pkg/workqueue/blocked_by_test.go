//go:build !integration

package workqueue

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// blockedByReports runs sc and returns each step's report and replayed ledger.
func blockedByReports(t *testing.T, sc scenario) ([]scenarioReport, []protocol.Projection) {
	t.Helper()
	lines := runGoScenario(t, sc)
	reports := make([]scenarioReport, len(lines))
	states := make([]protocol.Projection, len(lines))
	for index, line := range lines {
		require.NoError(t, json.Unmarshal([]byte(line), &reports[index]))
		state, err := protocol.ReplayLedger([]byte(reports[index].Ledger))
		require.NoError(t, err)
		states[index] = state
	}
	return reports, states
}

func TestDispatcherTickDispatchesBlockerFirst(t *testing.T) {
	ledger := newControlLedger(t)
	a := testWork(t, "a", func(work *protocol.WorkDefinition) { work.Priority = 3 })
	c := testWork(t, "c", func(work *protocol.WorkDefinition) { work.Priority = 5 })
	b := testWork(t, "b", func(work *protocol.WorkDefinition) {
		work.Priority = 1
		work.DependsOn = []protocol.Dependency{{Kind: "work", WorkID: c.WorkID}}
	})
	ledger.submit(testProducer, 1000, a, c, b)
	sc := scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(16, 4), Steps: []scenarioStep{dispatchTick(200000, 1, 2)}, scope: "control"}
	_, states := blockedByReports(t, sc)
	claims := states[0].Claims
	require.Len(t, claims, 1, "the tick claims exactly one Work")
	for _, claim := range claims {
		require.Equal(t, c.WorkID, claim.WorkID, "the blocker c takes its dependent b's turn ahead of a")
	}
}

// TestDispatcherTickRefreshesBlockerGateFirst fills the 128-edge refresh budget
// with better-placed gates; the blocker's gate is still read first because it
// takes its dependent's turn.
func TestDispatcherTickRefreshesBlockerGateFirst(t *testing.T) {
	gate := func(number int) []protocol.Dependency {
		id, key := strconv.Itoa(1000+number), strconv.Itoa(number)
		return []protocol.Dependency{{Kind: "issue", Resource: &protocol.Resource{Kind: "issue", Host: "github.com", Repository: testRepository, RepositoryID: "1", ResourceID: id, Number: key}, Condition: "completed"}}
	}
	issues := map[string]any{"200": map[string]any{"id": 1200, "number": 200, "state": "closed", "state_reason": "completed"}}
	works := []any{}
	for number := 1; number <= 128; number++ {
		works = append(works, testWork(t, "gated-"+strconv.Itoa(number), func(work *protocol.WorkDefinition) { work.DependsOn = gate(number) }))
		issues[strconv.Itoa(number)] = map[string]any{"id": 1000 + number, "number": number, "state": "open"}
	}
	c := testWork(t, "c", func(work *protocol.WorkDefinition) {
		work.Priority = 5
		work.DependsOn = gate(200)
	})
	b := testWork(t, "b", func(work *protocol.WorkDefinition) {
		work.Priority = 1
		work.DependsOn = []protocol.Dependency{{Kind: "work", WorkID: c.WorkID}}
	})
	ledger := newControlLedger(t)
	ledger.submit(testProducer, 1000, append(works, c, b)...)
	sc := scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(256, 4), GitHub: map[string]any{"issues": issues}, Steps: []scenarioStep{dispatchTick(200000, 1, 2)}, scope: "control"}
	_, states := blockedByReports(t, sc)
	claims := states[0].Claims
	require.Len(t, claims, 1, "the tick claims exactly one Work")
	for _, claim := range claims {
		require.Equal(t, c.WorkID, claim.WorkID, "the blocker's gate is refreshed within the budget")
	}
}

func TestControlsSubmitBlockedBy(t *testing.T) {
	ledger := newControlLedger(t)
	existing := testWork(t, "existing", nil)
	ledger.submit(testProducer, 1000, existing)
	intent := stagedIntent("intent:sub", "submit", map[string]any{"nodes": []any{map[string]any{"payload": map[string]any{"task": "sub"}, "blocked_by": []any{existing.WorkID}}}})
	sc := scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(5, 4), Steps: []scenarioStep{controlsStep(10000, "dispatcher", 1, intent)}, scope: "control"}
	_, states := blockedByReports(t, sc)
	state := states[0]
	sub := state.Works[protocol.NodeID("graph", protocol.HashBytes([]byte(`{"task":"sub"}`)))]
	require.NotNil(t, sub, "the staged node joins the blocker's graph with the payload digest as node key")
	require.Equal(t, "graph", sub.GraphID)
	require.Equal(t, "default", sub.Pool)
	require.Equal(t, []protocol.Dependency{{Kind: "work", WorkID: existing.WorkID}}, sub.DependsOn)
	require.Equal(t, "available", sub.State)
	eligible := state.EligibleWork("default")
	require.Len(t, eligible, 1, "only the blocker is eligible")
	require.Equal(t, existing.WorkID, eligible[0].WorkID, "only the blocker is eligible")
}

func TestInheritBlockerPlacement(t *testing.T) {
	blocker := testWork(t, "report", func(work *protocol.WorkDefinition) { work.GraphID, work.Pool = "reports-graph", "reports" })
	state, err := protocol.Replay(testSubmit(t, nil, blocker))
	require.NoError(t, err)
	payload := object{"task": "sub"}
	digest := protocol.HashBytes([]byte(`{"task":"sub"}`))
	nodes := func(node object) object { return object{"nodes": []any{node}} }
	cases := []struct {
		name     string
		input    any
		expected any
	}{
		{"blocker placement", nodes(object{"payload": payload, "blocked_by": []any{blocker.WorkID}}),
			nodes(object{"payload": payload, "blocked_by": []any{blocker.WorkID}, "graph_id": "reports-graph", "pool": "reports", "node_key": digest})},
		{"explicit graph", nodes(object{"payload": payload, "blocked_by": []any{blocker.WorkID}, "graph_id": "own"}),
			nodes(object{"payload": payload, "blocked_by": []any{blocker.WorkID}, "graph_id": "own"})},
		{"explicit pool and node key", nodes(object{"payload": payload, "blocked_by": []any{blocker.WorkID}, "pool": "other", "node_key": "k"}),
			nodes(object{"payload": payload, "blocked_by": []any{blocker.WorkID}, "graph_id": "reports-graph", "pool": "other", "node_key": "k"})},
		{"unknown blocker", nodes(object{"payload": payload, "blocked_by": []any{"missing", blocker.WorkID}}),
			nodes(object{"payload": payload, "blocked_by": []any{"missing", blocker.WorkID}})},
		{"nil parameters", nil, nil},
		{"array parameters", []any{}, []any{}},
		{"object nodes", object{"nodes": object{}}, object{"nodes": object{}}},
		{"non-object node", object{"nodes": []any{"node"}}, object{"nodes": []any{"node"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expected, inheritBlockerPlacement(state, tc.input), "case %q", tc.name)
		})
	}
}

func TestIssueProjectionBlockedBy(t *testing.T) {
	const dependencies = "/dependencies/blocked_by"
	blocker := issueScenarioWork(t, "blocker", "default", nil)
	blocked := issueScenarioWork(t, "blocked", "default", func(w *protocol.WorkDefinition) {
		w.DependsOn = []protocol.Dependency{{Kind: "work", WorkID: blocker.WorkID}}
	})
	ledger := issueScenarioLedger(t, testSubmit(t, nil, blocker, blocked))
	marker := "<!-- gh-aw-work-queue-issue:" + blocked.WorkID + " -->"
	body := func(write fakeWrite) string {
		params, _ := write.Params.(map[string]any)
		text, _ := params["body"].(string)
		return text
	}
	dependencyWrites := func(report scenarioReport) []fakeWrite {
		writes := []fakeWrite{}
		for _, write := range report.APIWrites {
			if strings.HasSuffix(write.Route, dependencies) {
				writes = append(writes, write)
			}
		}
		return writes
	}
	cardWrites := func(report scenarioReport) []fakeWrite {
		writes := []fakeWrite{}
		for _, write := range report.APIWrites {
			if strings.Contains(body(write), marker) {
				writes = append(writes, write)
			}
		}
		return writes
	}
	run := func(t *testing.T, github map[string]any) ([]scenarioReport, protocol.Projection) {
		t.Helper()
		env := issueScenarioEnv(nil)
		sc := scenario{Ledger: ledger, Policy: issueScenarioPolicy(), GitHub: github, scope: "issues", Steps: []scenarioStep{
			{Entry: "project_issues", Now: 1_000_000, Env: env},
			{Entry: "project_issues", Now: 2_000_000, Env: env},
		}}
		reports, states := blockedByReports(t, sc)
		final := states[len(states)-1]
		require.NotNil(t, final.Works[blocker.WorkID].Tracker, "the blocker has a task Issue after step 2")
		require.NotNil(t, final.Works[blocked.WorkID].Tracker, "the blocked Work has a task Issue after step 2")
		return reports, final
	}
	requireCreatedBody := func(t *testing.T, report scenarioReport, text string) {
		t.Helper()
		writes := cardWrites(report)
		require.NotEmpty(t, writes, "step 1 writes the blocked card")
		require.Equal(t, "/repos/owner/repo/issues", writes[0].Route, "step 1 creates the blocked card")
		require.Contains(t, body(writes[0]), text, "created blocked card body")
	}

	t.Run("dependency API", func(t *testing.T) {
		reports, state := run(t, map[string]any{"blocked_by": map[string]any{}})
		blockerTracker, blockedTracker := state.Works[blocker.WorkID].Tracker, state.Works[blocked.WorkID].Tracker
		writes := dependencyWrites(reports[0])
		require.Len(t, writes, 1, "step 1 dependency writes: %v", writes)
		require.Equal(t, "/repos/owner/repo/issues/"+blockedTracker.Number+dependencies, writes[0].Route, "step 1 marks the blocked card")
		params, _ := writes[0].Params.(map[string]any)
		require.Equal(t, blockerTracker.ResourceID, fmt.Sprint(params["issue_id"]), "step 1 links the blocker card's Issue ID")
		require.Empty(t, dependencyWrites(reports[1]), "step 2 finds the link already present")
		requireCreatedBody(t, reports[0], "### Blocked by\n\n- #"+blockerTracker.Number+" · pending")
	})

	t.Run("no dependency API", func(t *testing.T) {
		reports, state := run(t, map[string]any{})
		require.Empty(t, dependencyWrites(reports[0]), "step 1 without dependency summaries")
		require.Empty(t, dependencyWrites(reports[1]), "step 2 without dependency summaries")
		requireCreatedBody(t, reports[0], "### Blocked by\n\n- #"+state.Works[blocker.WorkID].Tracker.Number+" · pending")
	})

	t.Run("blocker card created later", func(t *testing.T) {
		reports, state := run(t, map[string]any{"blocked_by": map[string]any{}, "fail": []any{
			map[string]any{"method": "POST", "route": "/repos/owner/repo/issues", "status": 502, "times": 2},
		}})
		blockerNumber, blockedNumber := state.Works[blocker.WorkID].Tracker.Number, state.Works[blocked.WorkID].Tracker.Number
		require.Empty(t, dependencyWrites(reports[0]), "step 1: the blocker has no card yet")
		writes := dependencyWrites(reports[1])
		require.Len(t, writes, 1, "step 2 dependency writes: %v", writes)
		require.Equal(t, "/repos/owner/repo/issues/"+blockedNumber+dependencies, writes[0].Route, "step 2 marks the blocked card")
		requireCreatedBody(t, reports[0], "- task `"+blocker.WorkID[:8]+"` · pending")
		rewritten := false
		for _, write := range cardWrites(reports[1]) {
			if write.Route == "/repos/owner/repo/issues/"+blockedNumber && strings.Contains(body(write), "- #"+blockerNumber+" · pending") {
				rewritten = true
			}
		}
		require.True(t, rewritten, "blocked card body was not rewritten with its blocker's Issue")
	})

	t.Run("tracker ID that does not match its Issue", func(t *testing.T) {
		forged := protocol.Resource{Kind: "issue", Host: "github.com", Repository: scenarioRepository, RepositoryID: "1", ResourceID: "999", Number: "10"}
		log := issueScenarioLink(t, testSubmit(t, nil, blocker, blocked), blocker.WorkID, forged)
		sc := scenario{Ledger: issueScenarioLedger(t, log), Policy: issueScenarioPolicy(), scope: "issues",
			GitHub: map[string]any{"blocked_by": map[string]any{}, "issues": map[string]any{
				"10": issueScenarioRecord(10, "Filed by hand", "A maintainer filed this Issue.", "open", nil, false),
			}},
			Steps: []scenarioStep{{Entry: "project_issues", Now: 1_000_000, Env: issueScenarioEnv(nil)}},
		}
		reports, states := blockedByReports(t, sc)
		require.NotNil(t, states[0].Works[blocked.WorkID].Tracker, "the blocked card is created")
		require.Empty(t, dependencyWrites(reports[0]), "a tracker whose ID is not its Issue's ID is never linked")
	})
}
