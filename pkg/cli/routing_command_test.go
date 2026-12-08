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
	files                          []routingFileChange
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

func (f *fakeRoutingAPI) CommitFiles(_ context.Context, branch, expectedHead string, files []routingFileChange, headline string) (string, error) {
	f.commits = append(f.commits, fakeRoutingCommit{branch: branch, expectedHead: expectedHead, files: files, headline: headline})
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

func TestRoutingStatusReportsEachPairsEvidence(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), exampleRoutingAPI(), "pr-sous-chef", &out, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))

	assert.Equal(t, "memory/adaptive-routing/pr-sous-chef", status.Branch)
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

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "copilot/cost/shared (observe: ordinary pick)")
	assert.Contains(t, text.String(), "Last OK")
	assert.NotContains(t, text.String(), "Suspended")
	assert.NotContains(t, text.String(), "Streak")
	assert.Contains(t, text.String(), routingObserveOnlyNote)
	assert.Contains(t, text.String(), "Recent runs (last 3): 1 counted; did not count: infrastructure 1, no_agent 1")
}

func TestRoutingStatusShowsRecentJudgeAnswers(t *testing.T) {
	t.Parallel()

	api := exampleRoutingAPI()
	api.files["abc123:runs.jsonl"] = `{"run":"1","number":810,"outcome":"success","counted":true,"quality":"NO"}
{"run":"2","number":811,"outcome":"failure","counted":true,"environment":"YES","errors":["invocation_cap_exceeded"]}
{"run":"3","number":812,"outcome":"success","counted":true,"quality":"UNKNOWN"}
`
	var text, data bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "pr-sous-chef", &data, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(data.Bytes(), &status))
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "judge: quality NO 1 (counted as failures), UNKNOWN 1; environment YES 1")
	require.Len(t, status.Recent.Lines, 3)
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
	require.NoError(t, runRoutingStatus(context.Background(), mixedAPI, "pr-sous-chef", &mixedData, true))
	var mixedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(mixedData.Bytes(), &mixedStatus))
	require.NoError(t, printRoutingStatus(&mixedText, mixedStatus))
	assert.Contains(t, mixedText.String(), "judge: quality NO 2 (1 counted as failures)")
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
	require.NoError(t, runRoutingStatus(context.Background(), api, "pr-finisher", &out, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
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
	require.NoError(t, runRoutingStatus(context.Background(), rollbackAPI, "pr-finisher", &out, true))
	var rollbackStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &rollbackStatus))
	assert.Nil(t, rollbackStatus.Recommendation)
	assert.Equal(t, routingObserveOnlyNote, rollbackStatus.Note)
	for _, sc := range rollbackStatus.Scopes {
		assert.Equal(t, "observe mode (ordinary pick runs)", sc.NextAction)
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
	require.NoError(t, runRoutingStatus(context.Background(), sameGenAPI, "pr-finisher", &out, true))
	var sameGenStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &sameGenStatus))
	assert.Nil(t, sameGenStatus.Recommendation)
	assert.Equal(t, routingObserveOnlyNote, sameGenStatus.Note)
	assert.Equal(t, "observe mode (ordinary pick runs)", sameGenStatus.Scopes[0].NextAction)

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
	require.NoError(t, runRoutingStatus(context.Background(), promotedAPI, "pr-finisher", &out, true))
	var promotedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &promotedStatus))
	require.NotNil(t, promotedStatus.Recommendation)
	require.Len(t, promotedStatus.Scopes, 2)
	assert.Equal(t, "choose initial incumbent from eligible router picks", promotedStatus.Scopes[1].NextAction)
}

func TestRoutingStatusAndResetHandleLegacyV2Branches(t *testing.T) {
	t.Parallel()

	legacyV2State := `{"v": 2, "workflow": "legacy-wf", "seq": 10,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 80, "reconciled_through": 80, "unexplained": 2,
	  "scopes": {"copilot/cost/economy": {"incumbent": null, "last_role": "serve", "last_reason": "all_suspended", "last_success_seq": 2,
	    "pairs": {"github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 3, "streak": 3, "tests": 3, "suspended": {"since_seq": 5, "pending": 3}, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 3, "rate": 0.5, "hopeful": 0.7}}}}},
	  "updated": {"run": "9080", "at": "2026-11-27T10:00:00Z"}}`
	api := &fakeRoutingAPI{
		heads:  map[string]string{"memory/adaptive-routing/legacy-wf": "v2head"},
		files:  map[string]string{"v2head:state.json": legacyV2State, "v2head:runs.jsonl": `{"run":"9080","number":80}` + "\n"},
		latest: 85,
	}

	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "legacy-wf", &out, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.Equal(t, 2, status.StateVersion)
	assert.Empty(t, status.Scopes)
	assert.Nil(t, status.Recommendation)
	assert.Contains(t, status.Note, "legacy format v2")
	assert.Contains(t, status.Note, "Live exploration is skipped and post-run saves fail")
	assert.Contains(t, status.Note, "drain all active and queued v2 runs")
	assert.Contains(t, status.Note, "gh aw routing reset legacy-wf")

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Format:      v2 (un-upgraded)\n")
	assert.Contains(t, text.String(), "gh aw routing reset legacy-wf")
	assert.NotContains(t, text.String(), "suspended")
	assert.NotContains(t, text.String(), "probe")

	// List command reports the un-upgraded v2 branch without failing.
	out.Reset()
	require.NoError(t, runRoutingList(context.Background(), api, &out, true))
	var listEntries []RoutingHistoryListEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &listEntries))
	assert.Equal(t, []RoutingHistoryListEntry{{
		Workflow: "legacy-wf", Branch: "memory/adaptive-routing/legacy-wf", StateVersion: 2, LastRun: 80, UpdatedAt: "2026-11-27T10:00:00Z",
	}}, listEntries)

	// Reset upgrades v2 to clean v3 and clears runs.jsonl in one atomic commit.
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	require.NoError(t, runRoutingReset(context.Background(), api, "legacy-wf", at))
	require.Len(t, api.commits, 1)
	commit := api.commits[0]
	assert.Equal(t, "memory/adaptive-routing/legacy-wf", commit.branch)
	assert.Equal(t, "v2head", commit.expectedHead)
	require.Len(t, commit.files, 2)
	assert.Equal(t, "state.json", commit.files[0].Path)
	assert.Equal(t, "runs.jsonl", commit.files[1].Path)
	assert.Empty(t, commit.files[1].Content)

	var upgraded routingHistoryState
	require.NoError(t, json.Unmarshal(commit.files[0].Content, &upgraded))
	assert.Equal(t, 3, upgraded.V)
	assert.Equal(t, "legacy-wf", upgraded.Workflow)
	assert.Nil(t, upgraded.Generation)
	assert.Equal(t, int64(85), upgraded.ResetAfterRun)
	assert.Equal(t, int64(0), upgraded.LastRun)
	require.NotNil(t, upgraded.ReconciledThrough)
	assert.Equal(t, int64(85), *upgraded.ReconciledThrough)
	require.NotNil(t, upgraded.UnresolvedRuns)
	assert.Empty(t, *upgraded.UnresolvedRuns)
	assert.Equal(t, int64(0), upgraded.Unexplained)
	assert.Empty(t, upgraded.Scopes)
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
	require.ErrorContains(t, runRoutingStatus(context.Background(), api, "triage", &bytes.Buffer{}, false), "no routing history for triage")
	require.ErrorContains(t, runRoutingReset(context.Background(), api, "triage", time.Now()), "no routing history for triage")
	require.ErrorContains(t, runRoutingStatus(context.Background(), api, "../main", &bytes.Buffer{}, false), "is not a workflow ID")
	assert.Empty(t, api.commits)
}

func TestRoutingStatusReadsABranchWhoseFirstSaveNeverLanded(t *testing.T) {
	t.Parallel()

	// The writer creates the branch from an empty root commit before its first save.
	api := &fakeRoutingAPI{heads: map[string]string{"memory/adaptive-routing/triage": "root01"}}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	assert.Empty(t, status.Scopes)
	assert.Zero(t, status.Recent.Runs)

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
		require.Len(t, commit.files, 1)
		assert.Equal(t, "memory/adaptive-routing/"+input.Workflow, commit.branch)
		assert.Equal(t, "abc123", commit.expectedHead)
		assert.Equal(t, "Reset the routing history after run 9", commit.headline)
		assert.Equal(t, "state.json", commit.files[0].Path)
		var written, expected any
		require.NoError(t, json.Unmarshal(commit.files[0].Content, &written))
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
		require.Len(t, api.commits[0].files, 1)

		raw := decodeRaw(t, api.commits[0].files[0].Content)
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
		require.Len(t, api.commits[0].files, 1)

		raw := decodeRaw(t, api.commits[0].files[0].Content)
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
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.NotNil(t, status.ReconciledThrough)
	assert.Equal(t, int64(105), *status.ReconciledThrough)
	require.NotNil(t, status.UnresolvedRuns)
	assert.Equal(t, []int64{102}, *status.UnresolvedRuns)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Reconciled:  through run 105 (1 unresolved)")
}

func TestRoutingScopeTableShowsIncumbentWhenLiveModeActive(t *testing.T) {
	t.Parallel()

	inc := "github-copilot/model-b@high"
	scope := RoutingScopeStatus{Scope: "copilot/cost/economy", Incumbent: &inc}
	assert.Contains(t, routingScopeTable(scope, false), "(observe: ordinary pick)")
	assert.Contains(t, routingScopeTable(scope, true), "(incumbent github-copilot/model-b@high)")
	assert.NotContains(t, routingScopeTable(scope, true), "(observe: ordinary pick)")
}

func TestRoutingStatusSurfacesSlidingUnexplainedWindow(t *testing.T) {
	t.Parallel()

	// Legacy v3 state with `unverified` entries normalizes consistently: merges into runs and charged,
	// omits `unverified` from JSON, and prints plain run counts without unverified-definition details.
	stateJSON := `{"v":3,"workflow":"triage","seq":10,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":52,"reconciled_through":52,"unresolved_runs":[],"unexplained":2,"unexplained_window":{"runs":[10,11,12],"charged":[11],"unverified":[13]},"scopes":{"copilot/cost/shared":{"incumbent":"github-copilot/model-b@high","seq":10,"pairs":{}}},"updated":{"run":"9052","at":"2026-11-24T10:00:00Z"}}`
	runsJSONL := "{\"run\":\"9011\",\"number\":11,\"attempt\":1,\"at\":\"2026-11-24T10:00:00Z\",\"generation\":\"9f2c41d0\",\"mode\":\"live\",\"counted\":false,\"unexplained\":true,\"note\":\"receipt_missing\"}\n"
	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head4"},
		files: map[string]string{"head4:state.json": stateJSON, "head4:runs.jsonl": runsJSONL},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, true))
	assert.NotContains(t, out.String(), `"unverified"`)
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.NotNil(t, status.UnexplainedWindow)
	assert.Equal(t, []int64{10, 11, 12, 13}, status.UnexplainedWindow.Runs)
	assert.Equal(t, []int64{11, 13}, status.UnexplainedWindow.Charged)
	assert.Nil(t, status.UnexplainedWindow.Unverified)
	assert.Equal(t, int64(2), status.Unexplained)
	require.Len(t, status.Recent.Lines, 1)
	require.NotNil(t, status.Recent.Lines[0].Unexplained)
	assert.True(t, *status.Recent.Lines[0].Unexplained)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Unexplained: 2 in last 50 runs (4/50 runs tracked)")
	assert.NotContains(t, text.String(), "unverified-definition")
	assert.Contains(t, text.String(), "50-run sliding window")
	assert.Contains(t, text.String(), "pause clears automatically once fewer than 2 remain")
	assert.Contains(t, text.String(), "Exploration also requires verified save coverage")

	// When merging legacy `unverified` into a full 50-run window displaces the oldest charge,
	// status derives unexplained=1 from surviving charges and drops the displaced charge.
	fullRuns := make([]string, 50)
	for i := range 50 {
		fullRuns[i] = strconv.Itoa(2 + i)
	}
	overflowJSON := fmt.Sprintf(
		`{"v":3,"workflow":"triage","generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":52,"reconciled_through":52,"unresolved_runs":[],"unexplained":2,"unexplained_window":{"runs":[%s],"charged":[2],"unverified":[52]},"scopes":{"copilot/cost/shared":{"incumbent":"github-copilot/model-b@high","seq":10,"pairs":{}}},"updated":{"run":"9052","at":"2026-11-24T10:00:00Z"}}`,
		strings.Join(fullRuns, ","),
	)
	overflowAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head5"},
		files: map[string]string{"head5:state.json": overflowJSON},
	}
	var overflowOut bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), overflowAPI, "triage", &overflowOut, true))
	var overflowStatus RoutingStatus
	require.NoError(t, json.Unmarshal(overflowOut.Bytes(), &overflowStatus))
	require.NotNil(t, overflowStatus.UnexplainedWindow)
	assert.Len(t, overflowStatus.UnexplainedWindow.Runs, 50)
	assert.Equal(t, int64(3), overflowStatus.UnexplainedWindow.Runs[0])
	assert.Equal(t, int64(52), overflowStatus.UnexplainedWindow.Runs[49])
	assert.Equal(t, []int64{52}, overflowStatus.UnexplainedWindow.Charged)
	assert.Equal(t, int64(1), overflowStatus.Unexplained)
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
		status := buildRoutingStatus("triage", "branch", "head", state, nil)
		assert.Contains(t, status.Note, "save reconciliation is incomplete")
		assert.NotContains(t, status.Note, "exploration resumes")
	}
	floor = state.LastRun
	pending := []int64{100}
	state.UnresolvedRuns = &pending
	status := buildRoutingStatus("triage", "branch", "head", state, nil)
	assert.Contains(t, status.Note, "save reconciliation is incomplete")
	state.UnresolvedRuns = nil
	status = buildRoutingStatus("triage", "branch", "head", state, nil)
	assert.NotContains(t, status.Note, "save reconciliation is incomplete")
	state.ResetAfterRun = state.LastRun
	state.ReconciledThrough = nil
	status = buildRoutingStatus("triage", "branch", "head", state, nil)
	assert.Contains(t, status.Note, "save reconciliation is incomplete")
}
