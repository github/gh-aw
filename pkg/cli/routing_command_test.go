//go:build !integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRoutingCommit struct {
	branch, expectedHead, path, headline string
	content                              []byte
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

func (f *fakeRoutingAPI) CommitFile(_ context.Context, branch, expectedHead, path string, content []byte, headline string) (string, error) {
	f.commits = append(f.commits, fakeRoutingCommit{branch: branch, expectedHead: expectedHead, path: path, headline: headline, content: content})
	return "c0ffee", nil
}

// The contract's example history: proven model B and model A after one failed test.
const routingExampleState = `{"v": 2, "workflow": "pr-sous-chef", "seq": 412,
  "generation": {"hash": "9f2c41d0", "since_run": 731}, "reset_after_run": 0, "last_run": 812, "unexplained": 0,
  "scopes": {"copilot/cost/shared": {"incumbent": "github-copilot/model-b@high", "last_role": "observe", "last_success_seq": 411,
    "pairs": {
      "github-copilot/model-a@high": {"history": [[412, "2026-11-19T17:02:40Z", false, 12.0, 9.0, null]], "credits": 12.0, "model_credits": 9.0,
        "bills": 1, "streak": 1, "tests": 1, "suspended": null, "seen": "2026-11-19T17:02:40Z", "summary": {"runs": 1, "rate": 0.75, "hopeful": 0.914}},
      "github-copilot/model-b@high": {"history": [[411, "2026-11-19T16:40:02Z", true, 28.0, 24.0, null]], "credits": 28.0, "model_credits": 24.0,
        "bills": 40, "streak": 0, "tests": 0, "suspended": null, "seen": "2026-11-19T16:40:02Z", "summary": {"runs": 40, "rate": 0.985, "hopeful": 0.999}}}}},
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
	assert.Equal(t, int64(1), pairs[1].Streak)
	assert.Equal(t, RoutingRecentRuns{Runs: 3, Counted: 1, NotCounted: map[string]int{"infrastructure": 1, "no_agent": 1}, Lines: status.Recent.Lines}, status.Recent)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "copilot/cost/shared (observe: ordinary pick)")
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

func TestRoutingStatusLiveShowsIncumbentNoTurnAndAllSuspended(t *testing.T) {
	t.Parallel()

	liveState := `{"v": 2, "workflow": "pr-finisher", "seq": 10,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 25, "reconciled_through": 25, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "last_role": "serve", "last_reason": "no_turn", "last_success_seq": 9,
	      "pairs": {"github-copilot/model-b@high": {"history": [], "credits": 20.0, "model_credits": 18.0, "bills": 8, "streak": 0, "tests": 0, "suspended": null, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 8, "rate": 0.95, "hopeful": 0.99}}}},
	    "copilot/cost/economy": {"incumbent": null, "last_role": "serve", "last_reason": "all_suspended", "last_success_seq": 2,
	      "pairs": {"github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 3, "streak": 3, "tests": 3, "suspended": {"since_seq": 5, "pending": 3}, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 3, "rate": 0.5, "hopeful": 0.7}}}}
	  },
	  "updated": {"run": "9025", "at": "2026-11-27T10:05:00Z"}}`
	liveRuns := `{"run": "9023", "number": 23, "at": "2026-11-27T10:01:00Z", "scope": "copilot/cost/balanced", "mode": "live", "role": "serve", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null, "reason": "no_turn", "capacity": 0}
{"run": "9024", "number": 24, "at": "2026-11-27T10:02:00Z", "scope": "copilot/cost/balanced", "mode": "live", "role": "serve", "pair": "github-copilot/model-b@high", "outcome": "success", "credits": 20.0, "counted": true, "note": null, "reason": "no_turn", "capacity": 2}
{"run": "9025", "number": 25, "at": "2026-11-27T10:05:00Z", "scope": "copilot/cost/economy", "mode": "live", "role": "serve", "pair": "github-copilot/model-a@low", "outcome": "failure", "credits": 5.0, "counted": false, "note": "awaiting_success", "reason": "all_suspended"}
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
	assert.Equal(t, map[string]int{"0": 1, "2": 1}, status.NoTurnCapacities)
	require.Len(t, status.Scopes, 2)
	assert.False(t, status.Scopes[0].AllSuspended)
	assert.True(t, status.Scopes[1].AllSuspended)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "No-turn skips: 2 (capacity 0: 1, capacity 2: 1)")
	assert.Contains(t, text.String(), "copilot/cost/economy [ALL SUSPENDED]")
	assert.Contains(t, text.String(), "Warning: at least one scope served all_suspended")

	// A generation edit clears suspensions and last_reason on state.json; CLI must not resurrect stale all_suspended from old runs.jsonl.
	clearedState := `{"v": 2, "workflow": "pr-finisher", "seq": 11,
	  "generation": {"hash": "newgen", "since_run": 26}, "reset_after_run": 0, "last_run": 26, "reconciled_through": 26, "unexplained": 0,
	  "scopes": {"copilot/cost/economy": {"incumbent": null, "last_role": "test", "last_success_seq": 2, "pairs": {}}},
	  "updated": {"run": "9026", "at": "2026-11-27T10:10:00Z"}}`
	clearedAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "ghi789"},
		files: map[string]string{"ghi789:state.json": clearedState, "ghi789:runs.jsonl": liveRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), clearedAPI, "pr-finisher", &out, true))
	var clearedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &clearedStatus))
	require.Len(t, clearedStatus.Scopes, 1)
	assert.False(t, clearedStatus.Scopes[0].AllSuspended)
	assert.Contains(t, clearedStatus.Scopes[0].NextAction, "choose initial incumbent")

	// When model A succeeds on an all_suspended run, restoring A and making B's probe due,
	// next_action reports the due probe rather than telling the operator to reset.
	recoveredState := `{"v": 2, "workflow": "pr-finisher", "seq": 12,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 27, "reconciled_through": 27, "unexplained": 0,
	  "scopes": {"copilot/cost/economy": {"incumbent": null, "last_role": "serve", "last_reason": "all_suspended", "last_success_seq": 12,
	    "pairs": {
	      "github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 4, "streak": 0, "tests": 0, "suspended": null, "seen": "2026-11-27T10:15:00Z", "summary": {"runs": 4, "rate": 0.8, "hopeful": 0.9}},
	      "github-copilot/model-b@low": {"history": [], "credits": 4.0, "model_credits": 4.0, "bills": 3, "streak": 3, "tests": 3, "suspended": {"since_seq": 5, "pending": 3}, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 3, "rate": 0.5, "hopeful": 0.7}}
	    }}},
	  "updated": {"run": "9027", "at": "2026-11-27T10:15:00Z"}}`
	recoveredAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "rec123"},
		files: map[string]string{"rec123:state.json": recoveredState, "rec123:runs.jsonl": liveRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), recoveredAPI, "pr-finisher", &out, true))
	var recoveredStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &recoveredStatus))
	assert.True(t, recoveredStatus.Scopes[0].AllSuspended)
	assert.Contains(t, recoveredStatus.Scopes[0].NextAction, "probe due for github-copilot/model-b@low")

	// Rolling back to observe in the current generation reports observe mode even if an untouched
	// scope has an older live role AND a late older-definition writer appends a lower run number afterward.
	rollbackState := `{"v": 2, "workflow": "pr-finisher", "seq": 13,
	  "generation": {"hash": "obsgen", "since_run": 28}, "reset_after_run": 0, "last_run": 28, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "last_role": "observe", "last_success_seq": 13, "pairs": {}},
	    "copilot/cost/economy": {"incumbent": "github-copilot/model-a@low", "last_role": "serve", "last_success_seq": 9, "pairs": {}}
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
	sameGenRollbackState := `{"v": 2, "workflow": "pr-finisher", "seq": 14,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 21, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "last_role": "serve", "last_success_seq": 14, "pairs": {}}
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

	// Opposite transition (observe -> live): an untouched scope whose last_role is still "observe"
	// reports its live next action once the workflow's latest recorded mode is live.
	promotedState := `{"v": 2, "workflow": "pr-finisher", "seq": 15,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 22, "reconciled_through": 22, "unexplained": 0,
	  "scopes": {
	    "copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "last_role": "serve", "last_success_seq": 15, "pairs": {}},
	    "copilot/cost/economy": {"incumbent": null, "last_role": "observe", "last_success_seq": 10, "pairs": {}}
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

	// When last_role is "test" (share taken) and a probe is due, next_action reports serving
	// with the probe pending rather than promising an immediate probe on the next run.
	shareTakenState := `{"v": 2, "workflow": "pr-finisher", "seq": 16,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 29, "reconciled_through": 29, "unexplained": 0,
	  "scopes": {"copilot/cost/balanced": {"incumbent": "github-copilot/model-b@high", "last_role": "test", "last_success_seq": 16,
	    "pairs": {
	      "github-copilot/model-b@high": {"history": [], "credits": 20.0, "model_credits": 18.0, "bills": 8, "streak": 0, "tests": 0, "suspended": null, "seen": "2026-11-27T10:35:00Z", "summary": {"runs": 8, "rate": 0.95, "hopeful": 0.99}},
	      "github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 3, "streak": 3, "tests": 3, "suspended": {"since_seq": 10, "pending": 3}, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 3, "rate": 0.5, "hopeful": 0.7}}
	    }}},
	  "updated": {"run": "9029", "at": "2026-11-27T10:35:00Z"}}`
	shareTakenRuns := `{"run": "9029", "number": 29, "at": "2026-11-27T10:35:00Z", "generation": "9f2c41d0", "scope": "copilot/cost/balanced", "mode": "live", "role": "test", "pair": "github-copilot/model-c@low", "outcome": "success", "credits": 10.0, "counted": true, "note": null}
`
	shareTakenAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "st123"},
		files: map[string]string{"st123:state.json": shareTakenState, "st123:runs.jsonl": shareTakenRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), shareTakenAPI, "pr-finisher", &out, true))
	var shareTakenStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &shareTakenStatus))
	require.Len(t, shareTakenStatus.Scopes, 1)
	assert.Contains(t, shareTakenStatus.Scopes[0].NextAction, "serve incumbent github-copilot/model-b@high (share taken; probe pending for github-copilot/model-a@low)")
	assert.Contains(t, shareTakenStatus.Note, "Last recorded run used live routing learning")

	// When A is suspended (since_seq 5), B succeeds (last_success_seq 6), and then B is ALSO suspended
	// (since_seq 9), every candidate is suspended: next_action must report all suspended, not probe due.
	bothSuspendedState := `{"v": 2, "workflow": "pr-finisher", "seq": 17,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 30, "reconciled_through": 30, "unexplained": 0,
	  "scopes": {"copilot/cost/economy": {"incumbent": null, "last_role": "serve", "last_reason": "all_suspended", "last_success_seq": 6,
	    "pairs": {
	      "github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 3, "streak": 3, "tests": 3, "suspended": {"since_seq": 5, "pending": 3}, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 3, "rate": 0.5, "hopeful": 0.7}},
	      "github-copilot/model-b@low": {"history": [], "credits": 6.0, "model_credits": 6.0, "bills": 4, "streak": 3, "tests": 3, "suspended": {"since_seq": 9, "pending": 3}, "seen": "2026-11-27T10:40:00Z", "summary": {"runs": 4, "rate": 0.5, "hopeful": 0.7}}
	    }}},
	  "updated": {"run": "9030", "at": "2026-11-27T10:40:00Z"}}`
	bothSuspendedAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "bs123"},
		files: map[string]string{"bs123:state.json": bothSuspendedState, "bs123:runs.jsonl": liveRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), bothSuspendedAPI, "pr-finisher", &out, true))
	var bothSuspendedStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &bothSuspendedStatus))
	require.Len(t, bothSuspendedStatus.Scopes, 1)
	assert.Equal(t, "all candidates suspended; check workflow health before resetting", bothSuspendedStatus.Scopes[0].NextAction)

	// When the stored incumbent's base is suspended (e.g. a@low suspended base a while a@high is stored
	// as incumbent) and b@low is usable, next_action reports choosing a replacement rather than serving a@high.
	suspendedIncumbentState := `{"v": 2, "workflow": "pr-finisher", "seq": 18,
	  "generation": {"hash": "9f2c41d0", "since_run": 1}, "reset_after_run": 0, "last_run": 31, "reconciled_through": 31, "unexplained": 0,
	  "scopes": {"copilot/cost/balanced": {"incumbent": "github-copilot/model-a@high", "last_role": "serve", "last_success_seq": 15,
	    "pairs": {
	      "github-copilot/model-a@high": {"history": [], "credits": 15.0, "model_credits": 15.0, "bills": 5, "streak": 0, "tests": 0, "suspended": null, "seen": "2026-11-27T10:00:00Z", "summary": {"runs": 5, "rate": 0.9, "hopeful": 0.95}},
	      "github-copilot/model-a@low": {"history": [], "credits": 5.0, "model_credits": 5.0, "bills": 3, "streak": 3, "tests": 3, "suspended": {"since_seq": 18, "pending": 3}, "seen": "2026-11-27T10:45:00Z", "summary": {"runs": 3, "rate": 0.5, "hopeful": 0.7}},
	      "github-copilot/model-b@low": {"history": [], "credits": 10.0, "model_credits": 10.0, "bills": 2, "streak": 0, "tests": 0, "suspended": null, "seen": "2026-11-27T10:30:00Z", "summary": {"runs": 2, "rate": 0.8, "hopeful": 0.9}}
	    }}},
	  "updated": {"run": "9031", "at": "2026-11-27T10:45:00Z"}}`
	suspendedIncAPI := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/pr-finisher": "si123"},
		files: map[string]string{"si123:state.json": suspendedIncumbentState, "si123:runs.jsonl": liveRuns},
	}
	out.Reset()
	require.NoError(t, runRoutingStatus(context.Background(), suspendedIncAPI, "pr-finisher", &out, true))
	var suspendedIncStatus RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &suspendedIncStatus))
	require.Len(t, suspendedIncStatus.Scopes, 1)
	assert.Contains(t, suspendedIncStatus.Scopes[0].NextAction, "choose replacement incumbent from usable router picks")
	assert.NotContains(t, suspendedIncStatus.Scopes[0].NextAction, "serve incumbent github-copilot/model-a@high")
}

func TestRoutingStatusListsHistories(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	require.NoError(t, runRoutingList(context.Background(), exampleRoutingAPI(), &out, true))
	var entries []RoutingHistoryListEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))
	assert.Equal(t, []RoutingHistoryListEntry{{Workflow: "pr-sous-chef", Branch: "memory/adaptive-routing/pr-sous-chef", Scopes: 1, Pairs: 2,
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
	assert.JSONEq(t, `[{"workflow": "triage", "branch": "memory/adaptive-routing/triage", "scopes": 0, "pairs": 0, "last_run": 0, "unexplained": 0, "updated_at": ""}]`, out.String())
}

func TestRoutingStatusListReportsHistoriesItCannotRead(t *testing.T) {
	t.Parallel()

	api := exampleRoutingAPI()
	api.files["abc123:state.json"] = `{"v": 3, "workflow": "pr-sous-chef"}`
	require.ErrorContains(t, runRoutingList(context.Background(), api, &bytes.Buffer{}, true), "memory/adaptive-routing/pr-sous-chef: state.json is not a version 2 routing history")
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
		assert.Equal(t, fakeRoutingCommit{branch: "memory/adaptive-routing/" + input.Workflow, expectedHead: "abc123", path: "state.json",
			headline: "Reset the routing history after run 9", content: commit.content}, commit)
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

		stateJSON := `{"v":2,"workflow":"triage","seq":5,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":85,"first_write_run":12,"reconciled_through":80,"unresolved_runs":[75,80],"unresolved_run_ids":{"75":"9075","80":"9080"},"unresolved_lookup_cursor":75,"unexplained":2,"unexplained_window":{"runs":[80,81,82],"charged":[80,82]},"scopes":{},"updated":{"run":"9085","at":"2026-11-24T09:00:00Z"}}`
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

		stateJSON := `{"v":2,"workflow":"triage","seq":5,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":105,"first_write_run":12,"reconciled_through":105,"unresolved_runs":[104,98,100,102,102],"unresolved_run_ids":{"98":"9098","100":"9100","102":"9102","104":"9104"},"unresolved_lookup_cursor":102,"unexplained":1,"scopes":{},"updated":{"run":"9105","at":"2026-11-24T09:00:00Z"}}`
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

	stateJSON := `{"v":2,"workflow":"triage","seq":1,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":105,"reconciled_through":105,"unresolved_runs":[102],"unexplained":0,"scopes":{},"updated":{"run":"9105","at":"2026-11-24T10:00:00Z"}}`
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

	obsRole := "observe"
	inc := "github-copilot/model-b@high"
	scope := RoutingScopeStatus{Scope: "copilot/cost/economy", Incumbent: &inc, LastRole: &obsRole}
	assert.Contains(t, routingScopeTable(scope, false), "(observe: ordinary pick)")
	assert.Contains(t, routingScopeTable(scope, true), "(incumbent github-copilot/model-b@high)")
	assert.NotContains(t, routingScopeTable(scope, true), "(observe: ordinary pick)")
}

func TestRoutingStatusSurfacesSlidingUnexplainedWindow(t *testing.T) {
	t.Parallel()

	stateJSON := `{"v":2,"workflow":"triage","seq":10,"generation":{"hash":"9f2c41d0","since_run":1},"reset_after_run":0,"last_run":52,"reconciled_through":52,"unresolved_runs":[],"unexplained":3,"unexplained_window":{"runs":[10,11,12],"charged":[11],"unverified":[13],"legacy":{"count":1,"through":9}},"scopes":{"copilot/cost/shared":{"incumbent":"github-copilot/model-b@high","last_role":"serve","last_success_seq":10,"pairs":{}}},"updated":{"run":"9052","at":"2026-11-24T10:00:00Z"}}`
	runsJSONL := "{\"run\":\"9011\",\"number\":11,\"attempt\":1,\"at\":\"2026-11-24T10:00:00Z\",\"generation\":\"9f2c41d0\",\"mode\":\"live\",\"counted\":false,\"unexplained\":true,\"note\":\"receipt_missing\"}\n"
	api := &fakeRoutingAPI{
		heads: map[string]string{"memory/adaptive-routing/triage": "head4"},
		files: map[string]string{"head4:state.json": stateJSON, "head4:runs.jsonl": runsJSONL},
	}
	var out bytes.Buffer
	require.NoError(t, runRoutingStatus(context.Background(), api, "triage", &out, true))
	var status RoutingStatus
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.NotNil(t, status.UnexplainedWindow)
	assert.Equal(t, []int64{10, 11, 12}, status.UnexplainedWindow.Runs)
	assert.Equal(t, []int64{11}, status.UnexplainedWindow.Charged)
	assert.Equal(t, []int64{13}, status.UnexplainedWindow.Unverified)
	require.NotNil(t, status.UnexplainedWindow.Legacy)
	assert.Equal(t, int64(1), status.UnexplainedWindow.Legacy.Count)
	require.Len(t, status.Recent.Lines, 1)
	require.NotNil(t, status.Recent.Lines[0].Unexplained)
	assert.True(t, *status.Recent.Lines[0].Unexplained)

	var text bytes.Buffer
	require.NoError(t, printRoutingStatus(&text, status))
	assert.Contains(t, text.String(), "Unexplained: 3 in last 50 runs (3/50 verified runs tracked, 1 unverified-definition, 1 carried forward)")
	assert.Contains(t, text.String(), "50-run sliding window")
	assert.Contains(t, text.String(), "pause clears automatically once fewer than 2 remain")
	assert.Contains(t, text.String(), "Exploration also requires verified save coverage")
}

func TestRoutingStatusKeepsCoverageWarningAfterChargeRecovery(t *testing.T) {
	t.Parallel()
	role := "serve"
	floor := int64(100)
	state := &routingHistoryState{
		LastRun: 350, ReconciledThrough: &floor,
		Scopes: map[string]*routingHistoryScope{"shared": {LastRole: &role, Pairs: map[string]*routingHistoryPair{}}},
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
