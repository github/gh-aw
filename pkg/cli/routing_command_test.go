//go:build !integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRoutingCommit struct {
	branch, expectedHead, headline string
	content                        []byte
}

type fakeRoutingAPI struct {
	heads   map[string]string
	files   map[string]string // "<ref>:<path>" -> content
	latest  int64
	commits []fakeRoutingCommit
}

func (f *fakeRoutingAPI) BranchHead(_ context.Context, branch string) (string, error) {
	return f.heads[branch], nil
}

func (f *fakeRoutingAPI) ReadFile(_ context.Context, ref, path string) ([]byte, error) {
	content, ok := f.files[ref+":"+path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(content), nil
}

func (f *fakeRoutingAPI) HistoryBranches(context.Context) ([]string, error) {
	var branches []string
	for branch := range f.heads {
		branches = append(branches, branch)
	}
	return branches, nil
}

func (f *fakeRoutingAPI) LatestRunNumber(context.Context, string) (int64, error) {
	return f.latest, nil
}

func (f *fakeRoutingAPI) CommitState(_ context.Context, branch, expectedHead string, content []byte, headline string) (string, error) {
	f.commits = append(f.commits, fakeRoutingCommit{branch: branch, expectedHead: expectedHead, content: content, headline: headline})
	return "c0ffee", nil
}

// The contract's example history (v3): proven model B and model A after one failed test.
const routingExampleState = `{"v": 3, "workflow": "pr-sous-chef", "seq": 412,
  "generation": {"hash": "9f2c41d0", "since_run": 731}, "reset_after_run": 0, "last_run": 812, "unexplained": 0,
  "scopes": {"copilot/cost/shared": {"incumbent": "github-copilot/model-b@high", "seq": 412,
    "pairs": {
      "github-copilot/model-a@high": {"history": [[412, "2026-11-19T17:02:40Z", false, 12.0, 9.0, null]], "credits": 12.0, "model_credits": 9.0,
        "bills": 1, "tests": 1, "seen": "2026-11-19T17:02:40Z", "summary": {"runs": 1, "rate": 0.75, "hopeful": 0.914, "last_ok": false}},
      "github-copilot/model-b@high": {"history": [[411, "2026-11-19T16:40:02Z", true, 28.0, 24.0, null]], "credits": 28.0, "model_credits": 24.0,
        "bills": 40, "tests": 0, "seen": "2026-11-19T16:40:02Z", "summary": {"runs": 40, "rate": 0.985, "hopeful": 0.999, "last_ok": true}}}}},
  "updated": {"run": "44156334376", "at": "2026-11-19T17:02:40Z"}}`

const routingExampleRuns = `{"run": "44156334300", "number": 810, "attempt": 1, "at": "2026-11-19T16:40:02Z", "generation": "9f2c41d0", "scope": "copilot/cost/shared", "mode": "observe", "role": "observe", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 28.0, "counted": true, "note": null}
{"run": "44156334350", "number": 811, "attempt": 1, "at": "2026-11-19T16:50:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/shared", "mode": "observe", "role": "observe", "pair": "github-copilot/model-b@high", "outcome": "skip", "credits": 3.0, "counted": false, "note": "infrastructure"}
{"run": "44156334376", "number": 812, "attempt": 1, "at": "2026-11-19T17:02:40Z", "generation": null, "scope": null, "mode": null, "role": null, "pair": null, "outcome": null, "credits": null, "counted": false, "note": "no_agent"}
`

func exampleRoutingAPI() *fakeRoutingAPI {
	return &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-sous-chef": "abc123"},
		files: map[string]string{"abc123:state.json": routingExampleState, "abc123:runs.jsonl": routingExampleRuns},
	}
}

func TestRoutingStatusLastFailure(t *testing.T) {
	t.Parallel()
	api := exampleRoutingAPI()
	const pair = "github-copilot/model-a@high"
	for _, age := range []time.Duration{time.Hour, 60 * 24 * time.Hour} {
		at := time.Now().UTC().Add(-age).Format(time.RFC3339)
		api.files["abc123:state.json"] = strings.Replace(routingExampleState, `"pairs":`, fmt.Sprintf(`"last_failure":{"pair":%q,"limit":"other","repeated":true,"at":%q},"pairs":`, pair, at), 1)
		var out, text bytes.Buffer
		require.NoError(t, runRoutingStatus(context.Background(), api, "pr-sous-chef", &out, routingStatusOptions{JSON: true}))
		var status RoutingStatus
		require.NoError(t, json.Unmarshal(out.Bytes(), &status))
		require.NoError(t, printRoutingStatus(&text, status))
		if age == time.Hour {
			assert.Contains(t, text.String(), "Last failure: "+pair+", limit: other, repeated: true")
		} else {
			assert.Nil(t, status.Scopes[0].LastFailure)
			assert.NotContains(t, text.String(), "Last failure:")
		}
	}
}

func TestRoutingStatusReportsEachPairsEvidence(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), exampleRoutingAPI(), "pr-sous-chef", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))

	assert.Equal(t, "memory/adaptive-routing/pr-sous-chef", status.Branch)
	assert.Equal(t, "observe", status.Mode)
	assert.False(t, status.UnexplainedPaused)
	assert.True(t, status.SaveCoveragePending)
	assert.Empty(t, status.LatestSelectionReason)
	assert.Nil(t, status.Recommendation, "observe mode makes no recommendation")
	assert.Equal(t, routingObserveOnlyNote, status.Note)
	require.Len(t, status.Scopes, 1)
	pairs := status.Scopes[0].Pairs
	require.Len(t, pairs, 2)
	assert.Equal(t, "github-copilot/model-b@high", pairs[0].Pair, "the pair with the most runs comes first")
	assert.Equal(t, int64(40), pairs[0].Runs)
	assert.InDelta(t, 0.985, *pairs[0].Rate, 1e-12)
	assert.InDelta(t, 0.914, *pairs[1].Hopeful, 1e-12)
	require.NotNil(t, pairs[0].LastOK)
	assert.True(t, *pairs[0].LastOK)
	require.NotNil(t, pairs[1].LastOK)
	assert.False(t, *pairs[1].LastOK)
	assert.Equal(t, RoutingRecentRuns{Runs: 3, Counted: 1, NotCounted: map[string]int{"infrastructure": 1, "no_agent": 1}, Lines: status.Recent.Lines}, status.Recent)
	require.NotNil(t, status.Window)
	assert.Nil(t, status.Window.Since)
	assert.Equal(t, 3, status.Window.Runs)
	assert.Equal(t, 1, status.Window.Counted)
	assert.Equal(t, 1, status.Window.Wins)
	assert.Equal(t, 0, status.Window.Losses)
	require.NotNil(t, status.Window.EffectiveSuccessRate)
	assert.InDelta(t, 1.0, *status.Window.EffectiveSuccessRate, 1e-12)
	assert.Equal(t, 0, status.Window.ExcusedEnvironment)
	assert.Equal(t, 2, status.Window.OtherUncounted)
	require.Len(t, status.Window.Records, 3)
	require.NotNil(t, status.Window.Records[0].Attempt)
	assert.Equal(t, int64(1), *status.Window.Records[0].Attempt)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "copilot/cost/shared (historical observe: ordinary pick)")
	assert.Contains(t, text.String(), "Last OK")
	assert.NotContains(t, text.String(), "Suspended")
	assert.NotContains(t, text.String(), "Streak")
	assert.NotContains(t, text.String(), "Window (since")
	assert.Contains(t, text.String(), routingObserveOnlyNote)
	assert.Contains(t, text.String(), "Recent runs (last 3): 1 counted; did not count: infrastructure 1, no_agent 1")
	assert.NotContains(t, text.String(), "Observations")
	assert.NotContains(t, out.String(), `"observations"`)
}

func TestRoutingStatusCountsOnlyRecordedObservations(t *testing.T) {
	t.Parallel()

	const answers = `{"access":"YES","prereq":"NO","policy":"UNKNOWN","delivery":"UNAVAILABLE","recovered":"NO","gap":"YES","progress":"YES","limit":"NO","noop":"NO"}`
	var runs strings.Builder
	for number := 792; number <= 812; number++ {
		fields := `"outcome":"skip","counted":false,"note":"infrastructure"`
		switch number {
		case 792, 810: // The first run falls outside recent.lines; both precede --since.
			fields = `"outcome":"success","counted":true,"quality":"YES","observations":` + answers
		case 811:
			fields = `"outcome":"success","counted":true,"quality":"NO","observations":` + strings.Replace(answers, `"progress":"YES"`, `"progress":"NO"`, 1)
		case 812:
			fields = `"outcome":"failure","counted":false,"note":"environment_failure","environment":"YES","observations":` + answers
		}
		fmt.Fprintf(&runs, `{"run":"%d","number":%d,"at":"2026-12-01T00:00:%02dZ",%s}`+"\n", 9000+number, number, number-792, fields)
	}
	api := exampleRoutingAPI()
	api.files["abc123:runs.jsonl"] = runs.String()
	since, err := parseRoutingSince("2026-12-01T00:00:19Z", true)
	require.NoError(t, err)
	var data, text bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "pr-sous-chef", &data, routingStatusOptions{JSON: true, Since: since}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(data.Bytes(), &status))
	require.Len(t, status.Recent.Lines, 20)
	require.NotNil(t, status.Window)
	require.Len(t, status.Window.Records, 2)
	assert.Equal(t, 0, status.Window.Wins)
	assert.Equal(t, 1, status.Window.Losses)
	assert.Equal(t, 1, status.Window.ExcusedEnvironment)
	assert.Equal(t, "NO", status.Window.Records[0].Observations["progress"])
	assert.Equal(t, status.Recent.Lines[19].Observations, status.Window.Records[1].Observations)
	assert.Equal(t, "UNAVAILABLE", status.Window.Records[1].Observations["delivery"])
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Observations (not graded): access YES 3; prereq NO 3; policy UNKNOWN 3; delivery UNAVAILABLE 3; recovered NO 3; gap YES 3; progress YES 2, NO 1; limit NO 3; noop NO 3")
}

func TestRoutingStatusShowsRecentJudgeAnswers(t *testing.T) {
	t.Parallel()

	api := exampleRoutingAPI()
	api.files["abc123:runs.jsonl"] = `{"run":"1","number":810,"outcome":"success","counted":true,"quality":"NO"}
{"run":"2","number":811,"outcome":"failure","counted":false,"environment":"YES","note":"environment_failure","errors":["invocation_cap_exceeded"]}
{"run":"3","number":812,"outcome":"success","counted":true,"quality":"UNKNOWN"}
{"run":"4","number":813,"outcome":"failure","counted":false,"note":"no_verdict"}
`
	var text, data bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "pr-sous-chef", &data, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(data.Bytes(), &status))
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "grades: quality NO 1 (counted as failures), UNKNOWN 1; environment YES 1")
	assert.Contains(t, text.String(), "did not count: environment_failure 1, no_verdict 1")
	require.Len(t, status.Recent.Lines, 4)
	for _, line := range status.Recent.Lines {
		switch line.Number {
		case 811:
			require.NotNil(t, line.Environment)
			assert.Equal(t, "YES", *line.Environment)
			assert.Equal(t, []string{"invocation_cap_exceeded"}, line.Errors)
		case 812:
			require.NotNil(t, line.Quality)
			assert.Equal(t, "UNKNOWN", *line.Quality)
		}
	}

	// Mixed counted and uncounted quality NO runs only label the counted ones as failures.
	mixedAPI := exampleRoutingAPI()
	mixedAPI.files["abc123:runs.jsonl"] = `{"run":"1","number":810,"outcome":"success","counted":true,"quality":"NO"}
{"run":"2","number":811,"outcome":"success","counted":false,"note":"receipt_missing","quality":"NO"}
`
	var mixedText, mixedData bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), mixedAPI, "pr-sous-chef", &mixedData, routingStatusOptions{JSON: true}))
	var mixedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(mixedData.Bytes(), &mixedStatus))
	require.NoError(t, printRoutingStatus(&mixedText, mixedStatus))
	assert.Contains(t, mixedText.String(), "grades: quality NO 2 (1 counted as failures)")
}

func TestRoutingStatusLiveShowsIncumbentAndNoTurn(t *testing.T) {
	t.Parallel()

	liveState := `{"v": 3, "workflow": "pr-finisher", "seq": 10,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 25, "reconciled_through": 25, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "seq": 8,
	      "pairs": {"github-copilot/model-b@high": {"history": [], "credits": 20.0, "model_credits": 18.0, "bills": 8, "tests": 0, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 8, "rate": 0.95, "hopeful": 0.99, "last_ok": true}}}},
	    "copilot/cost/economy": {"incumbent": null, "seq": 2,
	      "pairs": {"github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 2, "tests": 2, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 2, "rate": 0.5, "hopeful": 0.7, "last_ok": false}}}}
	  },
	  "updated": {"run": "9025", "at": "2026-11-27T10:05:00Z"}}`
	liveRuns := `{"run": "9023", "number": 23, "at": "2026-11-27T10:01:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/balanced", "mode": "live", "role": "serve", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null, "reason": "no_turn", "capacity": 1}
{"run": "9024", "number": 24, "at": "2026-11-27T10:02:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/balanced", "mode": "live", "role": "serve", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null, "reason": "no_turn", "capacity": 1}
{"run": "9025", "number": 25, "at": "2026-11-27T10:05:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/economy", "mode": "live", "role": "serve", "pair": "github-copilot/model-a@low", "outcome": "failure", "credits": 5.0, "counted": true, "note": null, "reason": "incumbent_chosen"}
`
	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "def456"},
		files: map[string]string{"def456:state.json": liveState, "def456:runs.jsonl": liveRuns},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "pr-finisher", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.Equal(t, "live", status.Mode)
	assert.False(t, status.UnexplainedPaused)
	assert.False(t, status.SaveCoveragePending)
	assert.Equal(t, "incumbent_chosen", status.LatestSelectionReason)
	require.NotNil(t, status.Recommendation)
	assert.Contains(t, *status.Recommendation, "serve incumbent github-copilot/model-b@high")
	assert.Equal(t, 2, status.NoTurnSkips)
	assert.Equal(t, map[string]int{"1": 2}, status.NoTurnCapacities)
	require.Len(t, status.Scopes, 2)
	assert.Equal(t, "serve incumbent github-copilot/model-b@high (test eligible rivals within capacity)", status.Scopes[0].NextAction)
	assert.Equal(t, "choose initial incumbent from eligible router picks", status.Scopes[1].NextAction)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "No-turn skips: 2 (capacity 1: 2)")
	assert.NotContains(t, text.String(), "SUSPENDED")

	// Rolling back to observe in the current generation reports observe mode even if a late
	// older-definition live writer appends a lower run number afterward.
	rollbackState := `{"v": 3, "workflow": "pr-finisher", "seq": 13,
	  "generation": {"hash": "obsgen", "since_run": 28}, "reset_after_run": 0, "last_run": 28, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "seq": 13, "pairs": {}},
	    "copilot/cost/economy": {"incumbent": "github-copilot/model-a@low", "seq": 9, "pairs": {}}
	  },
	  "updated": {"run": "9027", "at": "2026-11-27T10:21:00Z"}}`
	rollbackRuns := liveRuns +
		`{"run": "9028", "number": 28, "at": "2026-11-27T10:20:00Z", "generation": "obsgen", "scope": "copilot/cost/balanced", "mode": "observe", "role": "observe", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null}` + "\n" +
		`{"run": "9027", "number": 27, "at": "2026-11-27T10:21:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/economy", "mode": "live", "role": null, "pair": null, "outcome": null, "credits": null, "counted": false, "note": "older_definition"}` + "\n"
	rollbackAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "rb123"},
		files: map[string]string{"rb123:state.json": rollbackState, "rb123:runs.jsonl": rollbackRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), rollbackAPI, "pr-finisher", &out, routingStatusOptions{JSON: true}))
	var rollbackStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &rollbackStatus))
	assert.Equal(t, "observe", rollbackStatus.Mode)
	assert.Empty(t, rollbackStatus.LatestSelectionReason)
	assert.Nil(t, rollbackStatus.Recommendation)
	assert.Equal(t, routingObserveOnlyNote, rollbackStatus.Note)
	for _, sc := range rollbackStatus.Scopes {
		assert.Equal(t, "historical observe mode (ordinary pick ran)", sc.NextAction)
	}

	// Same-generation repo-default rollback: observe run 21 writes first, then late live run 20
	// appends afterward with the same generation hash. Status must choose run 21 (observe).
	sameGenRollbackState := `{"v": 3, "workflow": "pr-finisher", "seq": 14,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 21, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "seq": 14, "pairs": {}}
	  },
	  "updated": {"run": "9020", "at": "2026-11-27T10:25:00Z"}}`
	sameGenRollbackRuns := `{"run": "9021", "number": 21, "at": "2026-11-27T10:24:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/balanced", "mode": "observe", "role": "observe", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null}
{"run": "9020", "number": 20, "at": "2026-11-27T10:25:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/balanced", "mode": "live", "role": "serve", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null}
`
	sameGenAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "sg123"},
		files: map[string]string{"sg123:state.json": sameGenRollbackState, "sg123:runs.jsonl": sameGenRollbackRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), sameGenAPI, "pr-finisher", &out, routingStatusOptions{JSON: true}))
	var sameGenStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &sameGenStatus))
	assert.Equal(t, "observe", sameGenStatus.Mode)
	assert.Nil(t, sameGenStatus.Recommendation)
	assert.Equal(t, routingObserveOnlyNote, sameGenStatus.Note)
	assert.Equal(t, "historical observe mode (ordinary pick ran)", sameGenStatus.Scopes[0].NextAction)

	// Opposite transition (observe -> live): an untouched scope without an incumbent reports its
	// live next action once the workflow's latest recorded mode is live.
	promotedState := `{"v": 3, "workflow": "pr-finisher", "seq": 15,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 22, "reconciled_through": 22, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "seq": 15, "pairs": {}},
	    "copilot/cost/economy": {"incumbent": null, "seq": 10, "pairs": {}}
	  },
	  "updated": {"run": "9022", "at": "2026-11-27T10:30:00Z"}}`
	promotedRuns := `{"run": "9022", "number": 22, "at": "2026-11-27T10:30:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/balanced", "mode": "live", "role": "serve", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null}
`
	promotedAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "pr123"},
		files: map[string]string{"pr123:state.json": promotedState, "pr123:runs.jsonl": promotedRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), promotedAPI, "pr-finisher", &out, routingStatusOptions{JSON: true}))
	var promotedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &promotedStatus))
	require.NotNil(t, promotedStatus.Recommendation)
	require.Len(t, promotedStatus.Scopes, 2)
	assert.Equal(t, "choose initial incumbent from eligible router picks", promotedStatus.Scopes[1].NextAction)
}

func TestRoutingStatusAndResetRejectLegacyV2Branches(t *testing.T) {
	t.Parallel()

	legacyV2State := `{"v": 2, "workflow": "legacy-wf", "seq": 10,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 80, "reconciled_through": 80, "unexplained": 2,
	  "scopes": {},
	  "updated": {"run": "9080", "at": "2026-11-27T10:00:00Z"}}`
	api := &fakeRoutingAPI{
		heads:  map[string]string{"memory/adaptive-routing/legacy-wf": "v2head"},
		files:  map[string]string{"v2head:state.json": legacyV2State, "v2head:runs.jsonl": `{"run":"9080","number":80}` + "\n"},
		latest: 85,
	}

	require.ErrorContains(t, runRoutingStatus(context.Background(), api, "legacy-wf", &bytes.Buffer{}, routingStatusOptions{JSON: true}), "state.json is not a version 3 routing history for legacy-wf")
	require.ErrorContains(t, runRoutingList(context.Background(), api, &bytes.Buffer{}, true), "memory/adaptive-routing/legacy-wf: state.json is not a version 3 routing history for legacy-wf")
	require.ErrorContains(t, runRoutingReset(context.Background(), api, "legacy-wf", time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)), "state.json is not a version 3 routing history for legacy-wf")
	assert.Empty(t, api.commits)

	// Exact-case key validation: a stray capitalized "V": 3 must not mask "v": 2.
	mixedCaseAPI := &fakeRoutingAPI{
		heads:  map[string]string{"memory/adaptive-routing/legacy-wf": "v2head"},
		files:  map[string]string{"v2head:state.json": `{"v": 2, "V": 3, "workflow": "legacy-wf", "scopes": {}}`},
		latest: 85,
	}
	require.ErrorContains(t, runRoutingReset(context.Background(), mixedCaseAPI, "legacy-wf", time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)), "state.json is not a version 3 routing history for legacy-wf")
	assert.Empty(t, mixedCaseAPI.commits)
}

func TestRoutingStatusListsHistories(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	require.NoError(t, runRoutingList(context.Background(), exampleRoutingAPI(), &out, true))
	var entries []RoutingHistoryListEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))
	assert.Equal(t, []RoutingHistoryListEntry{{Workflow: "pr-sous-chef", Branch: "memory/adaptive-routing/pr-sous-chef", StateVersion: 3, Scopes: 1, Pairs: 2,
		LastRun: 812, UpdatedAt: "2026-11-19T17:02:40Z"}}, entries)
}

func TestRoutingCommandsRefuseMissingHistoriesAndBadIDs(t *testing.T) {
	t.Parallel()

	api := &fakeRoutingAPI{}
	require.ErrorContains(t, runRoutingStatus(context.Background(), api, "triage", &bytes.Buffer{}, routingStatusOptions{}), "Set adaptive: true under model-routing")
	require.ErrorContains(t, runRoutingReset(context.Background(), api, "triage", time.Now()), "Set adaptive: true under model-routing")
	require.ErrorContains(t, runRoutingStatus(context.Background(), api, "../main", &bytes.Buffer{}, routingStatusOptions{}), "is not a workflow ID")
	assert.Empty(t, api.commits)
}

func TestRoutingStatusReadsABranchWhoseFirstSaveNeverLanded(t *testing.T) {
	t.Parallel()

	// The writer creates the branch from an empty root commit before its first save.
	api := &fakeRoutingAPI{heads: map[string]string{"memory/adaptive-routing/triage": "root01"}}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.Empty(t, status.Mode)
	assert.False(t, status.UnexplainedPaused)
	assert.False(t, status.SaveCoveragePending)
	assert.Empty(t, status.Scopes)
	assert.Zero(t, status.Recent.Runs)
	require.NotNil(t, status.Window)
	assert.Zero(t, status.Window.Runs)
	assert.Nil(t, status.Window.EffectiveSuccessRate)
	assert.Empty(t, status.Window.Pairs)
	assert.Empty(t, status.Window.Records)

	out.Reset()
	require.NoError(t, runRoutingList(context.Background(), api, &out, true))
	assert.JSONEq(t, `[{"workflow": "triage", "branch": "memory/adaptive-routing/triage", "state_version": 3, "scopes": 0, "pairs": 0, "last_run": 0, "unexplained": 0, "updated_at": ""}]`, out.String())
}

func TestRoutingStatusListReportsHistoriesItCannotRead(t *testing.T) {
	t.Parallel()

	api := exampleRoutingAPI()
	api.files["abc123:state.json"] = `{"v": 4, "workflow": "pr-sous-chef"}`
	require.ErrorContains(t, runRoutingList(context.Background(), api, &bytes.Buffer{}, true), "memory/adaptive-routing/pr-sous-chef: state.json is not a version 3 routing history")
}

func TestRoutingResetCommitsWhatTheWriterWould(t *testing.T) {
	t.Parallel()

	// The reducer's reset vector pins the state gh aw routing reset writes.
	data, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", "js", "fixtures", "routing-history", "aw2-reducer.json"))
	require.NoError(t, err)
	var vectors struct {
		Cases []struct {
			Name  string          `json:"name"`
			State json.RawMessage `json:"state"`
			Reset struct {
				LatestRun int64  `json:"latest_run"`
				At        string `json:"at"`
			} `json:"reset"`
			Expect struct {
				State json.RawMessage `json:"state"`
			} `json:"expect"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(data, &vectors))
	for _, vector := range vectors.Cases {
		if vector.Name != "reset" {
			continue
		}
		var input routingHistoryState
		require.NoError(t, json.Unmarshal(vector.State, &input))
		api := &fakeRoutingAPI{
			heads:  map[string]string{"memory/adaptive-routing/" + input.Workflow: "abc123"},
			files:  map[string]string{"abc123:state.json": string(vector.State)},
			latest: vector.Reset.LatestRun,
		}
		at, err := time.Parse(time.RFC3339, vector.Reset.At)
		require.NoError(t, err)
		require.NoError(t, runRoutingReset(context.Background(), api, input.Workflow, at))

		require.Len(t, api.commits, 1)
		commit := api.commits[0]
		assert.Equal(t, "memory/adaptive-routing/"+input.Workflow, commit.branch)
		assert.Equal(t, "abc123", commit.expectedHead)
		assert.Equal(t, "Reset the routing history after run 9", commit.headline)
		var written, expected any
		require.NoError(t, json.Unmarshal(commit.content, &written))
		require.NoError(t, json.Unmarshal(vector.Expect.State, &expected))
		assert.Equal(t, expected, written)
		return
	}
	t.Fatal("the reducer vectors have no reset case")
}

func TestRoutingResetPreservesReconciliationCoverage(t *testing.T) {
	t.Parallel()

	decodeRaw := func(t *testing.T, data []byte) map[string]any {
		t.Helper()
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var raw map[string]any
		require.NoError(t, dec.Decode(&raw))
		return raw
	}

	t.Run("raises reconciled_through to reset_after_run, clears unresolved runs at or below it, and strips legacy fields", func(t *testing.T) {
		t.Parallel()

		stateJSON := `{"v":3,"workflow":"triage","seq":5,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":85,"first_write_run":12,"reconciled_through":80,"unresolved_runs":[75,80],"unresolved_run_ids":{"75":"9075","80":"9080"},"unresolved_lookup_cursor":75,"unexplained":2,"unexplained_window":{"runs":[80,81,82],"charged":[80,82]},"scopes":{},"updated":{"run":"9085","at":"2026-11-24T09:00:00Z"}}`
		api := &fakeRoutingAPI{
			heads:  map[string]string{"memory/adaptive-routing/triage": "head1"},
			files:  map[string]string{"head1:state.json": stateJSON},
			latest: 100,
		}
		at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
		require.NoError(t, runRoutingReset(context.Background(), api, "triage", at))
		require.Len(t, api.commits, 1)

		raw := decodeRaw(t, api.commits[0].content)
		assert.Equal(t, json.Number("100"), raw["reset_after_run"])
		assert.Equal(t, json.Number("85"), raw["last_run"])
		assert.Equal(t, json.Number("100"), raw["reconciled_through"])
		assert.Equal(t, []any{}, raw["unresolved_runs"], "unresolved_runs field must be preserved as an empty array")
		assert.NotContains(t, raw, "first_write_run")
		assert.NotContains(t, raw, "unresolved_run_ids")
		assert.NotContains(t, raw, "unresolved_lookup_cursor")
		assert.NotContains(t, raw, "unexplained_window")
		assert.Equal(t, json.Number("0"), raw["unexplained"])
	})

	t.Run("preserves reconciliation obligations above reset_after_run while stripping legacy ID fields", func(t *testing.T) {
		t.Parallel()

		stateJSON := `{"v":3,"workflow":"triage","seq":5,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":105,"first_write_run":12,"reconciled_through":105,"unresolved_runs":[104,98,100,102,102],"unresolved_run_ids":{"98":"9098","100":"9100","102":"9102","104":"9104"},"unresolved_lookup_cursor":102,"unexplained":1,"scopes":{},"updated":{"run":"9105","at":"2026-11-24T09:00:00Z"}}`
		api := &fakeRoutingAPI{
			heads:  map[string]string{"memory/adaptive-routing/triage": "head2"},
			files:  map[string]string{"head2:state.json": stateJSON},
			latest: 100,
		}
		at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
		require.NoError(t, runRoutingReset(context.Background(), api, "triage", at))
		require.Len(t, api.commits, 1)

		raw := decodeRaw(t, api.commits[0].content)
		assert.Equal(t, json.Number("100"), raw["reset_after_run"])
		assert.Equal(t, json.Number("105"), raw["reconciled_through"])
		assert.Equal(t, []any{json.Number("102"), json.Number("104")}, raw["unresolved_runs"])
		assert.NotContains(t, raw, "first_write_run")
		assert.NotContains(t, raw, "unresolved_run_ids")
		assert.NotContains(t, raw, "unresolved_lookup_cursor")
	})
}

func TestRoutingStatusSurfacesReconciliationCoverage(t *testing.T) {
	t.Parallel()

	stateJSON := `{"v":3,"workflow":"triage","seq":1,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":105,"reconciled_through":105,"unresolved_runs":[102],"unexplained":0,"scopes":{},"updated":{"run":"9105","at":"2026-11-24T10:00:00Z"}}`
	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head3"},
		files: map[string]string{"head3:state.json": stateJSON},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.NotNil(t, status.ReconciledThrough)
	assert.Equal(t, int64(105), *status.ReconciledThrough)
	require.NotNil(t, status.UnresolvedRuns)
	assert.Equal(t, []int64{102}, *status.UnresolvedRuns)
	assert.True(t, status.SaveCoveragePending)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Reconciled:  through run 105 (1 unresolved)")
}

func TestRoutingScopeTableShowsIncumbentWhenLiveModeActive(t *testing.T) {
	t.Parallel()

	inc := "github-copilot/model-b@high"
	scope := RoutingScopeStatus{Scope: "copilot/cost/economy", Incumbent: &inc}
	assert.Contains(t, routingScopeTable(scope, true), "(historical observe: ordinary pick)")
	assert.Contains(t, routingScopeTable(scope, false), "(incumbent github-copilot/model-b@high)")
}

func TestRoutingStatusSurfacesSlidingUnexplainedWindow(t *testing.T) {
	t.Parallel()

	stateJSON := `{"v":3,"workflow":"triage","generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":52,"reconciled_through":52,"unresolved_runs":[],"unexplained":2,"unexplained_window":{"runs":[10,11,12,13],"charged":[11,13]},"scopes":{"copilot/cost/shared":{"incumbent":"github-copilot/model-b@high","seq":10,"pairs":{}}},"updated":{"run":"9052","at":"2026-11-24T10:00:00Z"}}`
	runsJSONL := "{\"run\":\"9011\",\"number\":11,\"attempt\":1,\"at\":\"2026-11-24T10:00:00Z\",\"generation\":\"9f2c41d0\",\"mode\":\"live\",\"counted\":false,\"unexplained\":true,\"note\":\"receipt_missing\"}\n"
	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head4"},
		files: map[string]string{"head4:state.json": stateJSON, "head4:runs.jsonl": runsJSONL},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, routingStatusOptions{JSON: true}))
	assert.NotContains(t, out.String(), `"unverified"`)
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.True(t, status.UnexplainedPaused)
	assert.False(t, status.SaveCoveragePending)
	require.NotNil(t, status.UnexplainedWindow)
	assert.Equal(t, []int64{10, 11, 12, 13}, status.UnexplainedWindow.Runs)
	assert.Equal(t, []int64{11, 13}, status.UnexplainedWindow.Charged)
	assert.Equal(t, int64(2), status.Unexplained)
	require.Len(t, status.Recent.Lines, 1)
	require.NotNil(t, status.Recent.Lines[0].Unexplained)
	assert.True(t, *status.Recent.Lines[0].Unexplained)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Unexplained: 2 in last 10 runs (4/10 runs tracked)")
	assert.NotContains(t, text.String(), "unverified-definition")
	assert.Contains(t, text.String(), "10-run sliding window")
	assert.Contains(t, text.String(), "pause clears automatically once fewer than 2 remain")
	assert.Contains(t, text.String(), "Exploration also requires verified save coverage")

	// Persisted states carrying the retired unexplained_window.unverified key fail closed.
	for _, unverifiedValue := range []string{`[13]`, `[]`, `null`} {
		retiredJSON := fmt.Sprintf(
			`{"v":3,"workflow":"triage","generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":52,"reconciled_through":52,"unresolved_runs":[],"unexplained":2,"unexplained_window":{"runs":[10,11,12],"charged":[11],"unverified":%s},"scopes":{},"updated":{"run":"9052","at":"2026-11-24T10:00:00Z"}}`,
			unverifiedValue,
		)
		retiredAPI := &fakeRoutingAPI{
			heads: map[string]string{"memory/adaptive-routing/triage": "head5"},
			files: map[string]string{"head5:state.json": retiredJSON},
		}
		require.ErrorContains(t, runRoutingStatus(context.Background(), retiredAPI, "triage", &bytes.Buffer{}, routingStatusOptions{JSON: true}), "retired unexplained_window.unverified")
		require.ErrorContains(t, runRoutingList(context.Background(), retiredAPI, &bytes.Buffer{}, true), "retired unexplained_window.unverified")
		require.ErrorContains(t, runRoutingReset(context.Background(), retiredAPI, "triage", time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)), "retired unexplained_window.unverified")
		assert.Empty(t, retiredAPI.commits)
	}

	// Exact-case check: a non-matching capitalized key does not trip the retired check,
	// and unexplained is derived from unexplained_window.charged when present.
	recoveredAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head6"},
		files: map[string]string{"head6:state.json": `{"v":3,"workflow":"triage","generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":52,"reconciled_through":52,"unresolved_runs":[],"unexplained":2,"unexplained_window":{"runs":[10,11,12],"charged":[11],"Unverified":[]},"scopes":{},"updated":{"run":"9052","at":"2026-11-24T10:00:00Z"}}`},
	}
	var recoveredOut bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), recoveredAPI, "triage", &recoveredOut, routingStatusOptions{JSON: true}))
	var recoveredStatus RoutingStatus
	require.NoError(t, json.Unmarshal(recoveredOut.Bytes(), &recoveredStatus))
	assert.Equal(t, int64(1), recoveredStatus.Unexplained)
	assert.False(t, recoveredStatus.UnexplainedPaused)
}

func TestRoutingStatusRejectsMalformedUnexplainedWindow(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		window string
	}{
		{"duplicate charge", `{"runs":[10,11],"charged":[11,11]}`},
		{"charge outside window", `{"runs":[10,11],"charged":[11,12]}`},
		{"run at reset fence", `{"runs":[9,10],"charged":[10]}`},
		{"missing charges", `{"runs":[10,11]}`},
		{"non-object window", `[]`},
		{"over legacy read bound", `{"runs":[` + routingRunNumbersJSON(10, 51) + `],"charged":[]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			api := &fakeRoutingAPI{
				heads: map[string]string{"memory/adaptive-routing/triage": "head"},
				files: map[string]string{"head:state.json": `{"v":3,"workflow":"triage","reset_after_run":9,"last_run":12,"unexplained":2,"unexplained_window":` + tt.window + `,"scopes":{}}`},
			}
			require.ErrorContains(t, runRoutingStatus(context.Background(), api, "triage", &bytes.Buffer{}, routingStatusOptions{JSON: true}), "invalid unexplained_window")
		})
	}
}

// routingRunNumbersJSON renders count consecutive run numbers starting just above after.
func routingRunNumbersJSON(after, count int) string {
	numbers := make([]string, count)
	for i := range numbers {
		numbers[i] = strconv.Itoa(after + 1 + i)
	}
	return strings.Join(numbers, ",")
}

func TestRoutingStatusEvaluatesLegacyWindowOverNewestTenRuns(t *testing.T) {
	t.Parallel()

	// A pre-shrink 50-entry window (#1..#50) whose two charges (#5, #6) are older than the newest 10.
	stateJSON := `{"v":3,"workflow":"triage","reset_after_run":0,"last_run":50,"unexplained":3,"unexplained_window":{"runs":[` + routingRunNumbersJSON(0, 50) + `],"charged":[5,6,45]},"scopes":{}}`
	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head"},
		files: map[string]string{"head:state.json": stateJSON},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.Equal(t, int64(1), status.Unexplained)
	assert.False(t, status.UnexplainedPaused)
	require.NotNil(t, status.UnexplainedWindow)
	assert.Equal(t, []int64{41, 42, 43, 44, 45, 46, 47, 48, 49, 50}, status.UnexplainedWindow.Runs)
	assert.Equal(t, []int64{45}, status.UnexplainedWindow.Charged)
}

func TestRoutingStatusKeepsCoverageWarningAfterChargeRecovery(t *testing.T) {
	t.Parallel()
	inc := "github-copilot/model-b@high"
	floor := int64(100)
	state := &routingHistoryState{
		V: 3, LastRun: 350, ReconciledThrough: &floor,
		Scopes: map[string]*routingHistoryScope{"shared": {Incumbent: &inc, Pairs: map[string]*routingHistoryPair{}}},
	}
	for _, count := range []int64{2, 0} {
		state.Unexplained = count
		status, err := buildRoutingStatus("triage", "branch", "head", state, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, count >= 2, status.UnexplainedPaused)
		assert.True(t, status.SaveCoveragePending)
		assert.Contains(t, status.Note, "save reconciliation is incomplete")
		assert.NotContains(t, status.Note, "exploration resumes")
	}
	floor = state.LastRun
	pending := []int64{100}
	state.UnresolvedRuns = &pending
	status, err := buildRoutingStatus("triage", "branch", "head", state, nil, nil)
	require.NoError(t, err)
	assert.True(t, status.SaveCoveragePending)
	assert.Contains(t, status.Note, "save reconciliation is incomplete")
	state.UnresolvedRuns = nil
	status, err = buildRoutingStatus("triage", "branch", "head", state, nil, nil)
	require.NoError(t, err)
	assert.False(t, status.SaveCoveragePending)
	assert.NotContains(t, status.Note, "save reconciliation is incomplete")
	state.ResetAfterRun = state.LastRun
	state.ReconciledThrough = nil
	status, err = buildRoutingStatus("triage", "branch", "head", state, nil, nil)
	require.NoError(t, err)
	assert.True(t, status.SaveCoveragePending)
	assert.Contains(t, status.Note, "save reconciliation is incomplete")
}

func TestRoutingStatusWindowVerdictsSinceAndFullRecords(t *testing.T) {
	t.Parallel()

	stateJSON := `{"v":3,"workflow":"advisor-target","generation":{"hash":"gen2","since_run":105},"reset_after_run":102,"last_run":132,"reconciled_through":132,"unresolved_runs":[],"unexplained":2,"unexplained_window":{"runs":[106,107],"charged":[106,107]},"scopes":{"copilot/cost/economy":{"incumbent":"github-copilot/model-b@high","seq":20,"pairs":{}}},"updated":{"run":"9132","at":"2026-12-03T12:00:00Z"}}`
	var lines []string
	// Runs excluded by reset_after_run, older generation, or before --since.
	lines = append(lines,
		`{"run":"9101","number":101,"attempt":1,"at":"2026-12-02T00:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"observe","role":"observe","pair":"github-copilot/model-a@low","outcome":"success","counted":true,"note":null,"reason":"before_reset_should_ignore"}`,
		`{"run":"9104","number":104,"attempt":1,"at":"2026-12-02T01:00:00Z","generation":"gen1","scope":"copilot/cost/economy","mode":"observe","role":"observe","pair":"github-copilot/model-a@low","outcome":"success","counted":true,"note":null}`,
		`{"run":"9105","number":105,"attempt":1,"at":"2026-12-01T10:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"success","counted":true,"note":null,"reason":"incumbent_chosen"}`,
		`{"run":"9106","number":106,"attempt":1,"at":"2026-12-02T05:00:00Z","generation":"gen1","scope":"copilot/cost/economy","mode":"live","role":null,"pair":null,"outcome":null,"counted":false,"note":"older_definition"}`,
		// Runs at or after --since 2026-12-02T00:00:00Z (inclusive boundary at exact timestamp, plus timezone offset).
		`{"run":"9107","number":107,"attempt":1,"at":"2026-12-02T00:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"success","counted":true,"note":null,"quality":"YES","reason":"incumbent_chosen"}`,
		`{"run":"9108","number":108,"attempt":1,"at":"2026-12-02T02:00:00+02:00","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"success","counted":true,"note":null,"quality":"NO","reason":"incumbent_chosen"}`,
		`{"run":"9109","number":109,"attempt":1,"at":"2026-12-02T03:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"failure","counted":true,"note":null,"environment":"NO","errors":["tool_error"],"reason":"incumbent_chosen"}`,
		`{"run":"9110","number":110,"attempt":1,"at":"2026-12-02T04:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"failure","counted":false,"note":"environment_failure","environment":"YES","errors":["runner_timeout"],"reason":"incumbent_chosen"}`,
		// Uncounted attribution/receipt failure carrying raw environment: YES must classify as other_uncounted, not excused_environment.
		`{"run":"9111","number":111,"attempt":1,"at":"2026-12-02T05:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":null,"pair":"github-copilot/model-a@low","outcome":"failure","counted":false,"unexplained":true,"note":"receipt_missing","environment":"YES","errors":["network_error"]}`,
		// Unpaired excused environment failure counts at window level without creating an empty pair entry.
		`{"run":"9112","number":112,"attempt":1,"at":"2026-12-02T06:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":null,"pair":null,"outcome":"failure","counted":false,"note":"environment_failure","environment":"YES"}`,
		// Uncounted pair-only run (excused) creates a pair entry with nil effective_success_rate.
		`{"run":"9113","number":113,"attempt":1,"at":"2026-12-02T07:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"test","pair":"github-copilot/model-c@low","outcome":"failure","counted":false,"note":"environment_failure","environment":"YES","reason":"test_chosen"}`,
		// Reconciled no_agent line (generation: null) above since_run and reset_after_run counts as other_uncounted.
		`{"run":"9114","number":114,"attempt":1,"at":"2026-12-02T08:00:00Z","generation":null,"scope":null,"mode":null,"role":null,"pair":null,"outcome":null,"counted":false,"note":"no_agent"}`,
	)
	// Add 18 more counted wins on model-b so total window records exceed the 20-line recent cap (26 total).
	for i := range 18 {
		num := 115 + i
		reason := "no_turn"
		if num == 131 {
			reason = "explore_paused"
		}
		// Leave run 132 without a selection reason to confirm latest_selection_reason keeps run 131's reason.
		if num == 132 {
			lines = append(lines, fmt.Sprintf(
				`{"run":"%d","number":%d,"attempt":1,"at":"2026-12-03T12:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":null,"pair":null,"outcome":null,"counted":false,"note":"no_agent"}`,
				9000+num, num,
			))
			continue
		}
		lines = append(lines, fmt.Sprintf(
			`{"run":"%d","number":%d,"attempt":1,"at":"2026-12-03T%02d:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-b@high","outcome":"success","counted":true,"note":null,"reason":"%s"}`,
			9000+num, num, i%12, reason,
		))
	}

	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/advisor-target": "headw"},
		files: map[string]string{
			"headw:state.json": stateJSON,
			"headw:runs.jsonl": strings.Join(lines, "\n") + "\n",
		},
	}

	since, err := parseRoutingSince("2026-12-02T00:00:00Z", true)
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "advisor-target", &out, routingStatusOptions{JSON: true, Since: since}))

	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.Equal(t, "live", status.Mode)
	assert.True(t, status.UnexplainedPaused)
	assert.False(t, status.SaveCoveragePending)
	assert.Equal(t, "explore_paused", status.LatestSelectionReason)
	assert.Len(t, status.Recent.Lines, routingRecentRuns, "recent.lines remains capped at 20")

	require.NotNil(t, status.Window)
	require.NotNil(t, status.Window.Since)
	assert.Equal(t, "2026-12-02T00:00:00Z", *status.Window.Since)
	assert.Len(t, status.Window.Records, 26, "window.records returns all matching runs without 20-line truncation")
	assert.Equal(t, 26, status.Window.Runs)
	assert.Equal(t, 20, status.Window.Counted)
	assert.Equal(t, 18, status.Window.Wins)
	assert.Equal(t, 2, status.Window.Losses)
	require.NotNil(t, status.Window.EffectiveSuccessRate)
	assert.InDelta(t, 0.9, *status.Window.EffectiveSuccessRate, 1e-12)
	assert.Equal(t, 3, status.Window.ExcusedEnvironment)
	assert.Equal(t, 3, status.Window.OtherUncounted)

	verdictByRun := map[string]RoutingWindowRun{}
	for _, rec := range status.Window.Records {
		verdictByRun[rec.Run] = rec
	}
	assert.NotContains(t, verdictByRun, "9101", "before reset_after_run excluded")
	assert.NotContains(t, verdictByRun, "9104", "older generation excluded")
	assert.NotContains(t, verdictByRun, "9105", "before --since excluded")
	assert.NotContains(t, verdictByRun, "9106", "older_definition excluded")
	assert.Equal(t, RoutingVerdictWin, verdictByRun["9107"].EffectiveVerdict)
	assert.Equal(t, RoutingVerdictLoss, verdictByRun["9108"].EffectiveVerdict, "counted quality NO is a loss")
	assert.Equal(t, RoutingVerdictLoss, verdictByRun["9109"].EffectiveVerdict)
	assert.Equal(t, []string{"tool_error"}, verdictByRun["9109"].Errors)
	assert.Equal(t, RoutingVerdictExcusedEnvironment, verdictByRun["9110"].EffectiveVerdict)
	assert.Equal(t, RoutingVerdictOtherUncounted, verdictByRun["9111"].EffectiveVerdict, "receipt_missing with environment YES must not be excused_environment")
	assert.Equal(t, RoutingVerdictExcusedEnvironment, verdictByRun["9112"].EffectiveVerdict)
	assert.Equal(t, RoutingVerdictExcusedEnvironment, verdictByRun["9113"].EffectiveVerdict)
	assert.Equal(t, RoutingVerdictOtherUncounted, verdictByRun["9114"].EffectiveVerdict)
	require.NotNil(t, verdictByRun["9107"].Attempt)
	assert.Equal(t, int64(1), *verdictByRun["9107"].Attempt)
	require.NotNil(t, verdictByRun["9107"].Reason)
	assert.Equal(t, "incumbent_chosen", *verdictByRun["9107"].Reason)

	// Per-pair tallies sorted deterministically by pair name; pair-less runs omitted.
	require.Len(t, status.Window.Pairs, 3)
	assert.Equal(t, "github-copilot/model-a@low", status.Window.Pairs[0].Pair)
	assert.Equal(t, 5, status.Window.Pairs[0].Runs)
	assert.Equal(t, 3, status.Window.Pairs[0].Counted)
	assert.Equal(t, 1, status.Window.Pairs[0].Wins)
	assert.Equal(t, 2, status.Window.Pairs[0].Losses)
	assert.Equal(t, 1, status.Window.Pairs[0].ExcusedEnvironment)
	assert.Equal(t, 1, status.Window.Pairs[0].OtherUncounted)
	require.NotNil(t, status.Window.Pairs[0].EffectiveSuccessRate)
	assert.InDelta(t, 1.0/3.0, *status.Window.Pairs[0].EffectiveSuccessRate, 1e-12)

	assert.Equal(t, "github-copilot/model-b@high", status.Window.Pairs[1].Pair)
	assert.Equal(t, 17, status.Window.Pairs[1].Wins)
	assert.Equal(t, 0, status.Window.Pairs[1].Losses)
	assert.Equal(t, 17, status.Window.Pairs[1].Counted)
	require.NotNil(t, status.Window.Pairs[1].EffectiveSuccessRate)
	assert.InDelta(t, 1.0, *status.Window.Pairs[1].EffectiveSuccessRate, 1e-12)

	assert.Equal(t, "github-copilot/model-c@low", status.Window.Pairs[2].Pair)
	assert.Equal(t, 1, status.Window.Pairs[2].Runs)
	assert.Equal(t, 0, status.Window.Pairs[2].Counted)
	assert.Equal(t, 1, status.Window.Pairs[2].ExcusedEnvironment)
	assert.Nil(t, status.Window.Pairs[2].EffectiveSuccessRate)

	// Omitting --since includes run 9105 (full current generation above reset_after_run).
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), api, "advisor-target", &out, routingStatusOptions{JSON: true}))
	var fullStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &fullStatus))
	require.NotNil(t, fullStatus.Window)
	assert.Nil(t, fullStatus.Window.Since)
	assert.Len(t, fullStatus.Window.Records, 27)
	assert.Equal(t, 19, fullStatus.Window.Wins)

	// Human-readable output includes the window line when --since is set.
	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Window (since 2026-12-02T00:00:00Z): 26 runs, 20 counted (18 wins, 2 losses, 90.0%); excused environment 3, other uncounted 3")
}

func TestRoutingStatusWindowIncludesOutOfOrderCurrentGenerationRuns(t *testing.T) {
	t.Parallel()

	// Run 101 opens gen2 while reconciling unsaved run 100 in the same save; then out-of-order
	// same-generation run 99 finishes and is counted. Both #100 and #99 belong to the current window,
	// while earlier gen1/gen2 runs before the opener are excluded.
	stateJSON := `{"v":3,"workflow":"ooo-wf","generation":{"hash":"gen2","since_run":101},"reset_after_run":0,"last_run":101,"reconciled_through":101,"unresolved_runs":[],"unexplained":1,"scopes":{},"updated":{"run":"9099","at":"2026-12-02T01:05:00Z"}}`
	runsJSONL := strings.Join([]string{
		`{"run":"9090","number":90,"attempt":1,"at":"2026-12-02T00:30:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"success","counted":true,"note":null}`,
		`{"run":"9095","number":95,"attempt":1,"at":"2026-12-02T00:40:00Z","generation":"gen1","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-a@low","outcome":"failure","counted":true,"note":null}`,
		`{"run":"9100","number":100,"attempt":1,"at":"2026-12-02T01:00:00Z","generation":null,"scope":null,"mode":null,"role":null,"pair":null,"outcome":null,"counted":false,"unexplained":true,"note":"unsaved"}`,
		`{"run":"9101","number":101,"attempt":1,"at":"2026-12-02T01:00:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-b@high","outcome":"success","counted":true,"note":null,"reason":"incumbent_chosen"}`,
		`{"run":"9099","number":99,"attempt":1,"at":"2026-12-02T01:05:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-b@high","outcome":"failure","counted":true,"note":null,"reason":"incumbent_chosen"}`,
	}, "\n") + "\n"

	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/ooo-wf": "headooo"},
		files: map[string]string{"headooo:state.json": stateJSON, "headooo:runs.jsonl": runsJSONL},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "ooo-wf", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.NotNil(t, status.Window)
	require.Len(t, status.Window.Records, 3)
	assert.Equal(t, []string{"9100", "9101", "9099"}, []string{
		status.Window.Records[0].Run,
		status.Window.Records[1].Run,
		status.Window.Records[2].Run,
	})
	assert.Equal(t, 1, status.Window.Wins)
	assert.Equal(t, 1, status.Window.Losses)
	assert.Equal(t, 1, status.Window.OtherUncounted)

	// When 500-line retention trims the generation opener (#101) while retaining a reconciliation
	// line (#99) appended by #102, the retained reconciliation record stays in the window.
	trimmedRuns := strings.Join([]string{
		`{"run":"9099","number":99,"attempt":1,"at":"2026-12-02T01:02:00Z","generation":null,"scope":null,"mode":null,"role":null,"pair":null,"outcome":null,"counted":false,"unexplained":true,"note":"unsaved"}`,
		`{"run":"9102","number":102,"attempt":1,"at":"2026-12-02T01:02:00Z","generation":"gen2","scope":"copilot/cost/economy","mode":"live","role":"serve","pair":"github-copilot/model-b@high","outcome":"success","counted":true,"note":null,"reason":"incumbent_chosen"}`,
	}, "\n") + "\n"
	api.files["headooo:runs.jsonl"] = trimmedRuns
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), api, "ooo-wf", &out, routingStatusOptions{JSON: true}))
	var trimmedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &trimmedStatus))
	require.NotNil(t, trimmedStatus.Window)
	require.Len(t, trimmedStatus.Window.Records, 2)
	assert.Equal(t, []string{"9099", "9102"}, []string{trimmedStatus.Window.Records[0].Run, trimmedStatus.Window.Records[1].Run})
	assert.Equal(t, 1, trimmedStatus.Window.Wins)
	assert.Equal(t, 1, trimmedStatus.Window.OtherUncounted)
}

func TestRoutingStatusSinceFlagValidation(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"pr-sous-chef", "--since", "2026-12-01"},
		{"pr-sous-chef", "--since="},
		{"--since="},
		{"pr-sous-chef", "--since=2026-12-01T00:00:00+24:00"},
		{"pr-sous-chef", "--since=2026-12-01T00:00:00-24:00"},
		{"pr-sous-chef", "--since=2026-12-01T00:00:00+01:60"},
	} {
		cmd := newRoutingStatusSubcommand()
		cmd.SetArgs(args)
		require.ErrorContains(t, cmd.Execute(), "invalid --since timestamp", "args=%v", args)
	}

	cmd := newRoutingStatusSubcommand()
	cmd.SetArgs([]string{"--since", "2026-12-01T00:00:00Z"})
	require.ErrorContains(t, cmd.Execute(), "--since requires a workflow argument")

	parsed, err := parseRoutingSince("2026-12-01T02:00:00+02:00", true)
	require.NoError(t, err)
	require.NotNil(t, parsed)
	assert.Equal(t, "2026-12-01T00:00:00Z", parsed.Format(time.RFC3339))
}

func TestRoutingStatusSinceRejectsInvalidSaveTimestamp(t *testing.T) {
	t.Parallel()

	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head"},
		files: map[string]string{
			"head:state.json": `{"v":3,"workflow":"triage","last_run":3,"reset_after_run":1}`,
			"head:runs.jsonl": `{"run":"101","number":1,"at":"bad"}
{"run":"102","number":2,"at":"2026-12-02T00:00:00Z"}
{"run":"103","number":3,"at":"2026-12-02T00:00:00+24:00"}`,
		},
	}
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	err := runRoutingStatus(context.Background(), api, "triage", &out, routingStatusOptions{JSON: true, Since: &since})
	require.ErrorContains(t, err, `run 103 (number 3) has an invalid RFC 3339 save timestamp`)
	require.Empty(t, out.String(), "do not emit a partial JSON report")

	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, routingStatusOptions{JSON: true}))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.NotNil(t, status.Window)
	require.Len(t, status.Window.Records, 2)
	assert.Equal(t, "103", status.Window.Records[1].Run)
}

func TestRoutingStatusResetFencePreservesModeAndMarksEmptyResetCoveragePending(t *testing.T) {
	t.Parallel()

	// Resetting a live v3 history clears window records and latest_selection_reason until a
	// post-reset run arrives, while preserving the recorded live mode and note guidance.
	state := &routingHistoryState{
		V:             3,
		Workflow:      "reset-wf",
		Generation:    &routingGeneration{Hash: "gen1", SinceRun: 1},
		ResetAfterRun: 50,
		LastRun:       50,
		Scopes:        map[string]*routingHistoryScope{},
	}
	mode := "live"
	reason := "no_turn"
	gen := "gen1"
	lines := []RoutingRunLine{{
		Run:        "500",
		Number:     50,
		At:         "2026-12-01T00:00:00Z",
		Generation: &gen,
		Mode:       &mode,
		Reason:     &reason,
		Counted:    true,
	}}
	status, err := buildRoutingStatus("reset-wf", "memory/adaptive-routing/reset-wf", "head", state, lines, nil)
	require.NoError(t, err)
	assert.Equal(t, "live", status.Mode)
	assert.Contains(t, status.Note, "Last recorded run used adaptive routing")
	assert.Empty(t, status.LatestSelectionReason)
	assert.True(t, status.SaveCoveragePending)
	require.NotNil(t, status.Window)
	assert.Empty(t, status.Window.Records)

	// Resetting an empty v3 branch whose first save never landed persists reset_after_run without
	// reconciled_through; prepare's save guard treats that state as pending coverage.
	api := &fakeRoutingAPI{
		heads:  map[string]string{"memory/adaptive-routing/empty-wf": "root01"},
		latest: 12,
	}
	require.NoError(t, runRoutingReset(context.Background(), api, "empty-wf", time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)))
	require.Len(t, api.commits, 1)
	api.heads["memory/adaptive-routing/empty-wf"] = "c0ffee"
	api.files = map[string]string{"c0ffee:state.json": string(api.commits[0].content)}

	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "empty-wf", &out, routingStatusOptions{JSON: true}))
	var resetStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &resetStatus))
	assert.Equal(t, int64(12), resetStatus.ResetAfterRun)
	assert.Zero(t, resetStatus.LastRun)
	assert.Nil(t, resetStatus.ReconciledThrough)
	assert.True(t, resetStatus.SaveCoveragePending)
}
