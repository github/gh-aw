package workqueue

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Differential rendering (D7): Issue titles, card, board and comment bodies,
// footer and provenance, on the benign corpus (^[A-Za-z0-9 _.,:;/()\[\]-]*$) where
// the Go sanitizer and sanitize_content.cjs agree.

// issueTestEnv is a complete publication environment.
func issueTestEnv(t *testing.T, overrides map[string]string) map[string]string {
	t.Helper()
	env := map[string]string{
		"GITHUB_REPOSITORY":      "owner/repo",
		"GITHUB_SERVER_URL":      "https://github.com",
		"GITHUB_API_URL":         "https://api.github.com",
		"GITHUB_RUN_ID":          "100",
		"GITHUB_RUN_ATTEMPT":     "2",
		"GITHUB_REPOSITORY_ID":   "1",
		"GITHUB_WORKFLOW":        "Queue events",
		"GITHUB_JOB":             "issue_events",
		"GH_AW_WORKFLOW_ID":      "queue-events",
		"GH_AW_JOB_CHECK_RUN_ID": "7",
	}
	for key, value := range overrides {
		if value == "" {
			delete(env, key)
		} else {
			env[key] = value
		}
	}
	return env
}

func issueTestEnviron(env map[string]string) []string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func issueTestDocuments(env map[string]string) issueDocuments {
	return newIssueDocuments(func(name string) string { return env[name] }, issueTestEnviron(env))
}

func issueTestWork(mutate func(*protocol.WorkState)) *protocol.WorkState {
	work := &protocol.WorkState{
		WorkDefinition: protocol.WorkDefinition{Kind: "Work", WorkID: protocol.NodeID("graph", "alpha"), GraphID: "graph", NodeKey: "alpha", Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: json.RawMessage(`{"task":"Rebuild the index"}`), DependsOn: []protocol.Dependency{}},
		State:          "available",
		Position:       protocol.Position{Commit: 1, Operation: 0},
	}
	if mutate != nil {
		mutate(work)
	}
	return work
}

var issueTestConfig = IssuesEnv{Label: "wq", TitlePrefix: "[wq]"}

type issueCardCase struct {
	Work    *protocol.WorkState `json:"work"`
	View    issueCardView       `json:"view"`
	Config  IssuesEnv           `json:"config"`
	Env     map[string]string   `json:"env"`
	Context issueFooterContext  `json:"context"`
}

func issueCardCases(t *testing.T) ([]string, []issueCardCase) {
	env := issueTestEnv(t, nil)
	long := strings.Repeat("Rebuild the search index for every shard, ", 12)
	view := func(mutate func(*issueCardView)) issueCardView {
		value := issueCardView{Repository: "owner/repo", Branch: "work-queue", MaxAttempts: 3}
		if mutate != nil {
			mutate(&value)
		}
		return value
	}
	board := 12
	other := protocol.Resource{Kind: "issue", Host: "github.com", Repository: "other/repo", RepositoryID: "2", ResourceID: "900", Number: "44"}
	local := protocol.Resource{Kind: "issue", Host: "github.com", Repository: "owner/repo", RepositoryID: "1", ResourceID: "901", Number: "45"}
	parent := protocol.NodeID("graph", "alpha")
	type entry struct {
		label string
		work  *protocol.WorkState
		view  issueCardView
		env   map[string]string
	}
	entries := []entry{
		{"queued next", issueTestWork(nil), view(func(v *issueCardView) { v.Position = 1; v.Board = &board }), nil},
		{"queued 2nd", issueTestWork(nil), view(func(v *issueCardView) { v.Position = 2 }), nil},
		{"queued 3rd retry", issueTestWork(func(w *protocol.WorkState) { w.Attempts = 1 }), view(func(v *issueCardView) { v.Position = 3; v.PoolLabel = "wq:default" }), nil},
		{"queued 11th", issueTestWork(nil), view(func(v *issueCardView) { v.Position = 11 }), nil},
		{"queued 22nd", issueTestWork(nil), view(func(v *issueCardView) { v.Position = 22 }), nil},
		{"queued 113th", issueTestWork(nil), view(func(v *issueCardView) { v.Position = 113 }), nil},
		{"unplaced", issueTestWork(nil), view(nil), nil},
		{"waiting pending local", issueTestWork(nil), view(func(v *issueCardView) {
			v.Blocker = &issueBlocker{Reason: "dependency_pending", WorkID: new(parent), Issue: new("7")}
		}), nil},
		{"waiting pending task", issueTestWork(nil), view(func(v *issueCardView) {
			v.Blocker = &issueBlocker{Reason: "dependency_pending", WorkID: new(parent)}
		}), nil},
		{"waiting failed", issueTestWork(nil), view(func(v *issueCardView) {
			v.Blocker = &issueBlocker{Reason: "dependency_failed", WorkID: new(parent)}
		}), nil},
		{"waiting approval", issueTestWork(nil), view(func(v *issueCardView) {
			v.Blocker = &issueBlocker{Reason: "external_unobserved", Resource: &local, Condition: "approved"}
		}), nil},
		{"waiting other repository", issueTestWork(nil), view(func(v *issueCardView) {
			v.Blocker = &issueBlocker{Reason: "external_waiting", Resource: &other, Condition: "completed"}
		}), nil},
		{"payload title and description", issueTestWork(func(w *protocol.WorkState) {
			w.Payload = json.RawMessage(`{"title":"Fix the parser","description":"Make the parser accept trailing commas, then rerun the suite.","task":"ignored"}`)
		}), view(nil), nil},
		{"long title and intent", issueTestWork(func(w *protocol.WorkState) {
			payload, _ := json.Marshal(map[string]string{"title": long, "plan": long})
			w.Payload = payload
		}), view(nil), nil},
		{"subject local", issueTestWork(func(w *protocol.WorkState) { w.Subject = &local }), view(nil), nil},
		{"subject root", issueTestWork(func(w *protocol.WorkState) { w.NodeKey = "root"; w.Payload = json.RawMessage(`{}`) }), view(nil), nil},
		{"named node", issueTestWork(func(w *protocol.WorkState) { w.Payload = json.RawMessage(`{"count":3}`) }), view(nil), nil},
		{"continuation with handoff", issueTestWork(func(w *protocol.WorkState) {
			w.NodeKey = issueContinuation + parent
			w.Continuation = &protocol.WorkContinuation{Route: "workqueue", Message: "Finish the remaining shards (3 of 8 done).\nThen report.", Remaining: 2}
			w.Payload = json.RawMessage(`{"title":"Rebuild the index"}`)
		}), view(func(v *issueCardView) { v.ParentIssue = new("5") }), nil},
		{"continuation untitled", issueTestWork(func(w *protocol.WorkState) {
			w.NodeKey = issueContinuation + parent
			w.Payload = json.RawMessage(`{}`)
		}), view(nil), nil},
		{"steering and attempts", issueTestWork(func(w *protocol.WorkState) {
			w.Attempts = 2
			w.Steering = []protocol.WorkSteering{{CommentID: "1", Message: "Prefer the smaller shards first."}, {CommentID: "2", Message: "Skip shard 4."}}
		}), view(func(v *issueCardView) {
			v.Attempts = []issueEndedAttempt{
				{Number: 1, Reason: "worker_failed", Message: new("The build timed out (exit 124)."), Run: &issueRun{RunID: "300", RunAttempt: 1}},
				{Number: 2, Reason: "launch_failed", Run: &issueRun{RunID: "301"}},
				{Number: 3, Reason: "custom_reason"},
			}
		}), nil},
		{"running bound", issueTestWork(func(w *protocol.WorkState) { w.State = "claimed"; w.Attempts = 1 }), view(func(v *issueCardView) {
			v.Run = &issueRun{RunID: "400", RunAttempt: 2}
			v.Creator = &protocol.Actor{Role: "producer", Repository: "owner/repo", Workflow: ".github/workflows/producer.lock.yml", RunID: "10", RunAttempt: 1}
		}), nil},
		{"running unbound", issueTestWork(func(w *protocol.WorkState) { w.State = "claimed" }), view(func(v *issueCardView) {
			v.Creator = &protocol.Actor{Role: "administrator", Repository: "owner/repo"}
		}), nil},
		{"done first try", issueTestWork(func(w *protocol.WorkState) { w.State = "completed" }), view(nil), nil},
		{"done retry", issueTestWork(func(w *protocol.WorkState) { w.State = "completed"; w.Attempts = 2 }), view(nil), nil},
		{"not planned", issueTestWork(func(w *protocol.WorkState) { w.State = "cancelled"; w.CancellationReason = "tracker_closed" }), view(nil), nil},
		{"not planned unknown", issueTestWork(func(w *protocol.WorkState) { w.State = "cancelled"; w.CancellationReason = "operator_cleanup" }), view(nil), nil},
		{"engine attribution", issueTestWork(nil), view(nil), map[string]string{"GH_AW_ENGINE_ID": "copilot", "GH_AW_ENGINE_VERSION": "1.2.3", "GH_AW_ENGINE_MODEL": "gpt-5", "GH_AW_TRACKER_ID": "tracker-1", "GH_AW_WORKFLOW_NAME": "Queue projector"}},
		{"routed attribution", issueTestWork(nil), view(nil), map[string]string{"GH_AW_MODEL_ROUTING_STATUS": "selected", "GH_AW_ENGINE_MODEL": "gpt-5", "GH_AW_ENGINE_MODEL_EFFORT": "high"}},
		{"pending routing", issueTestWork(nil), view(nil), map[string]string{"GH_AW_MODEL_ROUTING_STATUS": "pending", "GH_AW_INFO_MODEL": "auto"}},
		{"missing check run", issueTestWork(nil), view(nil), map[string]string{"GH_AW_JOB_CHECK_RUN_ID": ""}},
		{"invalid run id", issueTestWork(nil), view(nil), map[string]string{"GITHUB_RUN_ID": "x1"}},
		{"server with path", issueTestWork(nil), view(nil), map[string]string{"GITHUB_SERVER_URL": "https://github.com/x"}},
		{"other branch", issueTestWork(nil), view(func(v *issueCardView) { v.Branch = "queues/main" }), nil},
		{"blocked by list", issueTestWork(nil), view(func(v *issueCardView) {
			v.Blocker = &issueBlocker{Reason: "dependency_pending", WorkID: new(parent), Issue: new("7")}
			v.BlockedBy = []issueCardBlocker{
				{WorkID: parent, Issue: new("7"), State: "available"},
				{WorkID: parent, State: "claimed"},
				{WorkID: parent, Issue: new("9"), State: "completed"},
				{WorkID: parent, State: "cancelled"},
				{WorkID: parent},
			}
		}), nil},
		{"blocked by done while running", issueTestWork(func(w *protocol.WorkState) { w.State = "claimed" }), view(func(v *issueCardView) {
			v.BlockedBy = []issueCardBlocker{{WorkID: parent, Issue: new("7"), State: "completed"}}
		}), nil},
	}
	labels := make([]string, len(entries))
	cases := make([]issueCardCase, len(entries))
	for index, entry := range entries {
		caseEnv := env
		if entry.env != nil {
			caseEnv = issueTestEnv(t, entry.env)
		}
		labels[index] = entry.label
		cases[index] = issueCardCase{Work: entry.work, View: entry.view, Config: issueTestConfig, Env: caseEnv, Context: issueFooterContextOf(func(name string) string { return caseEnv[name] })}
	}
	return labels, cases
}

func TestDifferentialIssueTitle(t *testing.T) {
	labels, cases := issueCardCases(t)
	expected := readGolden(t, "issueTitle", "cards", len(cases))
	actual := make([]string, len(cases))
	for index, item := range cases {
		documents := issueTestDocuments(item.Env)
		title, err := documents.text.issueTitle(item.Work, item.Config, documents.report)
		actual[index] = oracleResult(t, title, err)
	}
	requireOracle(t, labels, expected, actual)
}

func TestDifferentialIssueCardBody(t *testing.T) {
	labels, cases := issueCardCases(t)
	expected := readGolden(t, "cardBody", "cards", len(cases))
	actual := make([]string, len(cases))
	for index, item := range cases {
		documents := issueTestDocuments(item.Env)
		title, body, err := documents.card(item.Work, item.View, item.Config)
		var value any
		if err == nil {
			rawTitle, _ := documents.text.issueTitle(item.Work, item.Config, documents.report)
			value = map[string]string{"digest": documents.cardDigest(item.Work, item.View, rawTitle), "title": title, "body": body}
		}
		actual[index] = issueOracleResult(t, value, err)
	}
	requireOracle(t, labels, expected, actual)
}

// issueOracleResult renders a Go result; an error without a code is the
// JavaScript `Error: <message>` form.
func issueOracleResult(t *testing.T, value any, err error) string {
	t.Helper()
	if err != nil && protocol.ErrorCode(err) == "" {
		data, marshalErr := protocol.CanonicalValue(map[string]any{"ok": false, "code": "Error: " + err.Error()})
		require.NoError(t, marshalErr)
		return string(data)
	}
	return oracleResult(t, value, err)
}

type issueBoardCase struct {
	Transactions []json.RawMessage  `json:"transactions"`
	Pool         string             `json:"pool"`
	Config       IssuesEnv          `json:"config"`
	Repository   string             `json:"repository"`
	Branch       string             `json:"branch"`
	Env          map[string]string  `json:"env"`
	Context      issueFooterContext `json:"context"`
}

// issueBoardLedger holds every kanban lane: tracked, blocked, claimed, done and
// cancelled Work, plus Work of another pool.
func issueBoardLedger(t *testing.T) []protocol.QueueCommit {
	t.Helper()
	first := testWork(t, "first", func(w *protocol.WorkDefinition) { w.Priority = 1 })
	second := testWork(t, "second", func(w *protocol.WorkDefinition) {
		w.DependsOn = []protocol.Dependency{{Kind: "work", WorkID: protocol.NodeID("graph", "first")}}
	})
	third := testWork(t, "third", nil)
	fourth := testWork(t, "fourth", func(w *protocol.WorkDefinition) { w.Priority = 5 })
	other := testWork(t, "other", func(w *protocol.WorkDefinition) { w.Pool = "batch"; w.GraphID = "batch" })
	log := testSubmit(t, nil, first, second, third, fourth, other)
	tracker := protocol.Resource{Kind: "issue", Host: "github.com", Repository: "owner/repo", RepositoryID: "1", ResourceID: "5001", Number: "12"}
	foreign := protocol.Resource{Kind: "issue", Host: "github.com", Repository: "other_org/repo.js", RepositoryID: "2", ResourceID: "5002", Number: "7"}
	projector := protocol.Actor{Role: "projector", Repository: testRepository}
	link := func(log []protocol.QueueCommit, workID string, resource protocol.Resource) []protocol.QueueCommit {
		op := protocol.TrackerLinkOperation{Kind: "TrackerLink", WorkID: workID, Tracker: resource}
		return appendTestCommit(t, log, projector, "tracker_link", protocol.TrackerLinkParameters{Operations: mustOps(t, op)}, mustOps(t, op))
	}
	log = link(log, third.WorkID, tracker)
	log = link(log, fourth.WorkID, foreign)
	log, decision := testDispatchNext(t, log, testDispatchParameters(func(p *protocol.DispatchParameters) { p.MaxClaims, p.MaxDispatches, p.Concurrency = 3, 3, 3 }))
	require.Len(t, decision.Dispatches, 3)
	_, err := protocol.Replay(log)
	require.NoError(t, err)
	// Complete the first dispatched Work, release the second (run_terminal), keep the third running.
	for index, dispatchID := range decision.Dispatches {
		log = testLaunch(t, log, dispatchID, strconv.Itoa(500+index))
		worker := testWorker(strconv.Itoa(500+index), 1)
		log = testBind(t, log, dispatchID, worker)
		if index == 0 {
			log = appendTestCommit(t, log, worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, testFinishOperations(t, log, dispatchID))
			continue
		}
		if index == 2 {
			continue
		}
		state, err := protocol.Replay(log)
		require.NoError(t, err)
		log = appendTestCommit(t, log, testReconciler, "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: "run_terminal"}, protocol.ReleaseOperations(state, dispatchID, "run_terminal", attemptsOf(nil)))
	}
	cancel := protocol.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: second.WorkID, Reason: "operator"}
	return appendTestCommit(t, log, testAdministrator, "cancel_work", protocol.CancelWorkParameters{WorkIDs: []string{second.WorkID}, Reason: "operator"}, mustOps(t, cancel))
}

func TestDifferentialIssueBoardBody(t *testing.T) {
	env := issueTestEnv(t, nil)
	context := issueFooterContextOf(func(name string) string { return env[name] })
	ledger := rawCommits(t, issueBoardLedger(t))
	labels := []string{"default pool", "batch pool", "empty pool", "other branch"}
	cases := []issueBoardCase{
		{Transactions: ledger, Pool: "default", Config: issueTestConfig, Repository: "owner/repo", Branch: "work-queue", Env: env, Context: context},
		{Transactions: ledger, Pool: "batch", Config: issueTestConfig, Repository: "owner/repo", Branch: "work-queue", Env: env, Context: context},
		{Transactions: ledger, Pool: "idle_pool", Config: issueTestConfig, Repository: "owner/repo", Branch: "work-queue", Env: env, Context: context},
		{Transactions: ledger, Pool: "default", Config: IssuesEnv{Label: "wq", TitlePrefix: "Tasks:"}, Repository: "owner/repo", Branch: "queues/main", Env: env, Context: context},
	}
	expected := readGolden(t, "boardBody", "boards", len(cases))
	actual := make([]string, len(cases))
	for index, item := range cases {
		documents := issueTestDocuments(item.Env)
		state, err := replayRaw(item.Transactions)
		require.NoError(t, err)
		content := documents.text.boardContent(state, item.Pool, item.Config, item.Repository, item.Branch)
		title, body, err := documents.board(content)
		var value any
		if err == nil {
			value = map[string]string{"digest": content.Digest, "title": title, "body": body}
		}
		actual[index] = issueOracleResult(t, value, err)
	}
	requireOracle(t, labels, expected, actual)
}

type issueCommentCase struct {
	Kind         string              `json:"kind"`
	Transactions []json.RawMessage   `json:"transactions,omitempty"`
	WorkID       string              `json:"work_id,omitempty"`
	Work         *protocol.WorkState `json:"work,omitempty"`
	Card         string              `json:"card,omitempty"`
	Repository   string              `json:"repository,omitempty"`
	MaxAttempts  int                 `json:"max_attempts,omitempty"`
	Env          map[string]string   `json:"env"`
	Context      issueFooterContext  `json:"context"`
}

func TestDifferentialIssueComments(t *testing.T) {
	env := issueTestEnv(t, nil)
	context := issueFooterContextOf(func(name string) string { return env[name] })
	work := testWork(t, "claimed", nil)
	log := testSubmit(t, nil, work)
	log, decision := testDispatchNext(t, log, testDispatchParameters(nil))
	log = testLaunch(t, log, decision.Dispatches[0], "600")
	log = testBind(t, log, decision.Dispatches[0], testWorker("600", 3))
	ledger := rawCommits(t, log)
	attributed := issueTestEnv(t, map[string]string{"GH_AW_WORKFLOW_NAME": "Nightly queue", "GITHUB_RUN_ATTEMPT": "1"})
	attributedContext := issueFooterContextOf(func(name string) string { return attributed[name] })
	labels := []string{"claim", "terminal done", "terminal retry", "terminal not planned", "terminal unknown", "orphan", "duplicate", "footer", "footer attributed", "footer missing provenance"}
	cases := []issueCommentCase{
		{Kind: "claim", Transactions: ledger, WorkID: work.WorkID, Repository: "owner/repo", MaxAttempts: 4, Env: env, Context: context},
		{Kind: "terminal", Work: issueTestWork(func(w *protocol.WorkState) { w.State = "completed" }), Env: env, Context: context},
		{Kind: "terminal", Work: issueTestWork(func(w *protocol.WorkState) { w.State = "completed"; w.Attempts = 1 }), Env: env, Context: context},
		{Kind: "terminal", Work: issueTestWork(func(w *protocol.WorkState) { w.State = "cancelled"; w.CancellationReason = "attempts_exhausted" }), Env: env, Context: context},
		{Kind: "terminal", Work: issueTestWork(func(w *protocol.WorkState) { w.State = "cancelled" }), Env: env, Context: context},
		{Kind: "orphan", WorkID: work.WorkID, Env: env, Context: context},
		{Kind: "duplicate", WorkID: work.WorkID, Card: "41", Env: env, Context: context},
		{Kind: "footer", Env: env, Context: context},
		{Kind: "footer", Env: attributed, Context: attributedContext},
		{Kind: "footer", Env: issueTestEnv(t, map[string]string{"GITHUB_REPOSITORY_ID": ""}), Context: context},
	}
	expected := readGolden(t, "issueComment", "comments", len(cases))
	actual := make([]string, len(cases))
	for index, item := range cases {
		documents := issueTestDocuments(item.Env)
		documents.context = item.Context
		blocks := func(*markdown) {}
		switch item.Kind {
		case "claim":
			state, err := replayRaw(item.Transactions)
			require.NoError(t, err)
			claimed := state.Works[item.WorkID]
			claim := state.Claims[claimed.ClaimID]
			blocks = claimComment(claimed, claim, state.Dispatches[claim.DispatchID], item.Repository, item.MaxAttempts)
		case "terminal":
			blocks = documents.text.terminalComment(item.Work)
		case "orphan":
			blocks = orphanComment(item.WorkID)
		case "duplicate":
			blocks = duplicateComment(item.WorkID, item.Card)
		}
		body, err := documents.comment(blocks)
		actual[index] = issueOracleResult(t, body, err)
	}
	requireOracle(t, labels, expected, actual)
}
