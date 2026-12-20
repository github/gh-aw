package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Differential scenarios of the Issue projection and Issue events: S11 projection
// (create/link/update/close, duplicate cards, orphan and terminal sweep, boards,
// project mode, status sync), S12 Issue closed → cancel, S13 comment → steer.
// Every rendered text stays within the benign corpus.

// issueScenarioViewer is the projector token's account ID.
const issueScenarioViewer = 41898282

// Fake GitHub Issue data: "issues" (number → REST Issue), "comments" (number →
// comments), "planning_statuses", "permissions" (login → permission response),
// "viewer" (account ID).
func init() {
	defer fakeScope("issues")()
	repo := `/repos/([^/]+)/([^/]+)`
	issue := func(f *fakeGitHub, number string) map[string]any {
		issue, _ := f.object("issues")[number].(map[string]any)
		return issue
	}
	comments := func(f *fakeGitHub, number string) []any {
		list, _ := f.object("comments")[number].([]any)
		return list
	}
	withCount := func(f *fakeGitHub, number string, value map[string]any) map[string]any {
		copied := map[string]any{}
		maps.Copy(copied, value)
		copied["comments"] = json.Number(strconv.Itoa(len(comments(f, number))))
		if _, ok := f.data["blocked_by"]; ok {
			list, _ := f.object("blocked_by")[number].([]any)
			count := json.Number(strconv.Itoa(len(list)))
			copied["issue_dependencies_summary"] = map[string]any{"blocked_by": count, "blocking": json.Number("0"), "total_blocked_by": count, "total_blocking": json.Number("0")}
		}
		return copied
	}
	// blockedBy is an Issue's blocked-by list, or false when the dependency API
	// or the Issue is absent.
	blockedBy := func(f *fakeGitHub, number string) ([]any, bool) {
		if _, ok := f.data["blocked_by"]; !ok || issue(f, number) == nil {
			return nil, false
		}
		list, _ := f.object("blocked_by")[number].([]any)
		return list, true
	}
	counter := func(f *fakeGitHub, name string, start int) int {
		counters := f.object("counters")
		next := start
		if value, ok := counters[name].(json.Number); ok {
			parsed, _ := value.Int64()
			next = int(parsed)
		}
		counters[name] = json.Number(strconv.Itoa(next + 1))
		return next
	}
	statusNamed := func(f *fakeGitHub, name string) map[string]any {
		statuses, _ := f.data["planning_statuses"].([]any)
		for _, item := range statuses {
			if status, _ := item.(map[string]any); status["name"] == name {
				return status
			}
		}
		return nil
	}
	labelsOf := func(value any) []any {
		names := []any{}
		items, _ := value.([]any)
		for _, item := range items {
			if name, ok := item.(string); ok {
				names = append(names, map[string]any{"name": name})
			} else {
				names = append(names, item)
			}
		}
		return names
	}
	registerFakeRoute(http.MethodGet, repo+`/issues`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		label, state := request.Query.Get("labels"), request.Query.Get("state")
		perPage, _ := strconv.Atoi(request.Query.Get("per_page"))
		page, _ := strconv.Atoi(request.Query.Get("page"))
		numbers := []int{}
		for key, value := range f.object("issues") {
			item, _ := value.(map[string]any)
			labels := labelsOf(item["labels"])
			if item["state"] != state || !slices.ContainsFunc(labels, func(entry any) bool { object, _ := entry.(map[string]any); return object["name"] == label }) {
				continue
			}
			number, _ := strconv.Atoi(key)
			numbers = append(numbers, number)
		}
		slices.Sort(numbers)
		slices.Reverse(numbers)
		start, end := min(len(numbers), (page-1)*perPage), min(len(numbers), page*perPage)
		list := []any{}
		for _, number := range numbers[start:end] {
			list = append(list, withCount(f, strconv.Itoa(number), issue(f, strconv.Itoa(number))))
		}
		return http.StatusOK, list
	})
	registerFakeRoute(http.MethodPost, repo+`/issues`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		number := counter(f, "issue", 100)
		created := map[string]any{
			"id": json.Number(strconv.Itoa(5000 + number)), "number": json.Number(strconv.Itoa(number)), "title": body["title"], "body": body["body"], "state": "open",
			"labels": labelsOf(body["labels"]), "user": map[string]any{"id": json.Number(strconv.Itoa(issueScenarioViewer)), "type": "Bot", "login": "github-actions[bot]"},
		}
		if statuses, _ := f.data["planning_statuses"].([]any); len(statuses) > 0 {
			created["status"] = statuses[0]
		}
		f.object("issues")[strconv.Itoa(number)] = created
		return http.StatusCreated, withCount(f, strconv.Itoa(number), created)
	})
	registerFakeRoute(http.MethodGet, repo+`/issues/(\d+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		item := issue(f, request.Match[3])
		if item == nil {
			return notFound()
		}
		return http.StatusOK, withCount(f, request.Match[3], item)
	})
	registerFakeRoute(http.MethodPatch, repo+`/issues/(\d+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		item := issue(f, request.Match[3])
		if item == nil {
			return notFound()
		}
		body, _ := request.Body.(map[string]any)
		for _, field := range []string{"title", "body", "state", "state_reason"} {
			if value, ok := body[field]; ok {
				item[field] = value
			}
		}
		if name, ok := body["status"].(string); ok {
			status := statusNamed(f, name)
			if status == nil {
				return http.StatusUnprocessableEntity, map[string]any{"message": "unknown status"}
			}
			item["status"] = status
		}
		return http.StatusOK, withCount(f, request.Match[3], item)
	})
	registerFakeRoute(http.MethodGet, repo+`/issues/(\d+)/dependencies/blocked_by`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		list, ok := blockedBy(f, request.Match[3])
		if !ok {
			return notFound()
		}
		return http.StatusOK, append([]any{}, list...)
	})
	registerFakeRoute(http.MethodPost, repo+`/issues/(\d+)/dependencies/blocked_by`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		list, ok := blockedBy(f, request.Match[3])
		if !ok {
			return notFound()
		}
		body, _ := request.Body.(map[string]any)
		f.object("blocked_by")[request.Match[3]] = append(list, map[string]any{"id": body["issue_id"]})
		return http.StatusCreated, withCount(f, request.Match[3], issue(f, request.Match[3]))
	})
	registerFakeRoute(http.MethodGet, repo+`/issues/(\d+)/comments`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		perPage, _ := strconv.Atoi(request.Query.Get("per_page"))
		page, _ := strconv.Atoi(request.Query.Get("page"))
		list := comments(f, request.Match[3])
		start, end := min(len(list), (page-1)*perPage), min(len(list), page*perPage)
		return http.StatusOK, slices.Clone(list[start:end])
	})
	registerFakeRoute(http.MethodPost, repo+`/issues/(\d+)/comments`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		if issue(f, request.Match[3]) == nil {
			return notFound()
		}
		body, _ := request.Body.(map[string]any)
		comment := map[string]any{"id": json.Number(strconv.Itoa(counter(f, "comment", 9000))), "body": body["body"], "user": map[string]any{"id": json.Number(strconv.Itoa(issueScenarioViewer)), "type": "Bot"}}
		f.object("comments")[request.Match[3]] = append(comments(f, request.Match[3]), comment)
		return http.StatusCreated, comment
	})
	registerFakeRoute(http.MethodPost, repo+`/issues/comments/(\d+)/reactions`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		return http.StatusCreated, map[string]any{"id": json.Number("1"), "content": body["content"]}
	})
	registerFakeRoute(http.MethodGet, repo+`/collaborators/([^/]+)/permission`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		permission, ok := f.object("permissions")[request.Match[3]]
		if !ok {
			return notFound()
		}
		return http.StatusOK, permission
	})
	registerFakeRoute(http.MethodGet, repo+`/planning-statuses`, false, func(f *fakeGitHub, _ fakeRequest) (int, any) {
		statuses, ok := f.data["planning_statuses"]
		if !ok {
			return notFound()
		}
		return http.StatusOK, statuses
	})
	// GraphQL reads (the projector's viewer identity) are not writes.
	registerFakeRoute(http.MethodPost, `/graphql`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		if query, _ := body["query"].(string); !strings.Contains(query, "viewer") {
			return http.StatusOK, map[string]any{"errors": []any{map[string]any{"message": "unsupported fake query"}}}
		}
		viewer, ok := f.data["viewer"]
		if !ok {
			viewer = json.Number(strconv.Itoa(issueScenarioViewer))
		}
		return http.StatusOK, map[string]any{"data": map[string]any{"viewer": map[string]any{"databaseId": viewer}}}
	})

	scenarioEntries["project_issues"] = func(ctx context.Context, runtime *runtime, _ scenarioStep) error {
		policy, err := readPolicyEnv(runtime.Env)
		if err != nil {
			return err
		}
		client, err := runtime.GitHub(tokenQueue)
		if err != nil {
			return err
		}
		var output bytes.Buffer
		encoder := json.NewEncoder(&output)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(projectQueueIssues(ctx, runtime, client, policy, nil)); err != nil {
			return err
		}
		return runtime.SetOutput("projection", strings.TrimSuffix(output.String(), "\n"))
	}
	scenarios["S11"] = issueProjectionScenario
	scenarios["S11-identity"] = issueUnverifiedProjectorScenario
	scenarios["S12"] = issueClosedScenario
	scenarios["S13"] = issueSteerScenario
}

// issueScenarioPolicy has an issue-mode and a project-mode pool.
func issueScenarioPolicy() map[string]any {
	return map[string]any{
		"version": 6, "pending_limit": 100, "issues": map[string]any{"label": "wq", "title_prefix": "[wq]"}, "effect_scope": scenarioRepository, "workers": []string{"worker"},
		"pools": map[string]any{"default": map[string]any{"concurrency": 4, "max_attempts": 3}, "proj": map[string]any{"concurrency": 2, "max_attempts": 2, "mode": "project"}},
	}
}

// issueScenarioEnv is the publication environment of a projector step.
func issueScenarioEnv(extra map[string]string) map[string]string {
	env := map[string]string{
		"GITHUB_REPOSITORY_ID": "1", "GITHUB_WORKFLOW": "Queue events", "GITHUB_JOB": "issue_events", "GH_AW_WORKFLOW_ID": "queue-events",
		"GH_AW_JOB_CHECK_RUN_ID": "7",
	}
	maps.Copy(env, extra)
	return env
}

// issueScenarioRecord is a fake REST Issue.
func issueScenarioRecord(number int, title, body, state string, labels []string, bot bool) map[string]any {
	user := map[string]any{"id": issueScenarioViewer, "type": "Bot", "login": "github-actions[bot]"}
	if !bot {
		user = map[string]any{"id": 77, "type": "User", "login": "maintainer"}
	}
	return map[string]any{"id": 5000 + number, "number": number, "title": title, "body": body, "state": state, "labels": labels, "user": user}
}

func issueScenarioTracker(number int) protocol.Resource {
	return protocol.Resource{Kind: "issue", Host: "github.com", Repository: scenarioRepository, RepositoryID: "1", ResourceID: strconv.Itoa(5000 + number), Number: strconv.Itoa(number)}
}

func issueScenarioLink(t testing.TB, log []protocol.QueueCommit, workID string, tracker protocol.Resource) []protocol.QueueCommit {
	t.Helper()
	op := protocol.TrackerLinkOperation{Kind: "TrackerLink", WorkID: workID, Tracker: tracker}
	projector := protocol.Actor{Role: "projector", Repository: testRepository}
	return appendTestCommit(t, log, projector, "tracker_link", protocol.TrackerLinkParameters{Operations: mustOps(t, op)}, mustOps(t, op))
}

func issueScenarioLedger(t testing.TB, log []protocol.QueueCommit) string {
	t.Helper()
	data, err := protocol.Serialize(log)
	require.NoError(t, err)
	return string(data)
}

func issueScenarioWork(t testing.TB, key, pool string, mutate func(*protocol.WorkDefinition)) protocol.WorkDefinition {
	return testWork(t, key, func(work *protocol.WorkDefinition) {
		work.Pool, work.GraphID = pool, pool+"-graph"
		payload, _ := json.Marshal(map[string]string{"title": "Task " + key, "task": "Handle the " + key + " shard."})
		work.Payload = payload
		if mutate != nil {
			mutate(work)
		}
	})
}

// issueScenarioDispatch claims every eligible Work of pool and binds each run.
func issueScenarioDispatch(t testing.TB, log []protocol.QueueCommit, pool string, limit int) ([]protocol.QueueCommit, []string) {
	t.Helper()
	log, decision := testDispatchNext(t, log, testDispatchParameters(func(p *protocol.DispatchParameters) {
		p.Pool, p.MaxClaims, p.MaxDispatches, p.Concurrency = pool, limit, limit, limit
	}))
	for index, dispatchID := range decision.Dispatches {
		runID := strconv.Itoa(700 + len(log)*10 + index)
		log = testLaunch(t, log, dispatchID, runID)
		log = testBind(t, log, dispatchID, testWorker(runID, 1))
	}
	return log, decision.Dispatches
}

func issueScenarioPlanningStatuses() []any {
	return []any{
		map[string]any{"id": 1, "name": "Backlog", "category": "backlog"},
		map[string]any{"id": 2, "name": "Todo", "category": "planned"},
		map[string]any{"id": 3, "name": "In progress", "category": "started"},
		map[string]any{"id": 4, "name": "Done", "category": "completed"},
		map[string]any{"id": 5, "name": "Won't do", "category": "not_planned"},
	}
}

func TestFinishProjectsTrackedIssue(t *testing.T) {
	work := issueScenarioWork(t, "tracked", "default", nil)
	log := testSubmit(t, nil, work)
	log = issueScenarioLink(t, log, work.WorkID, issueScenarioTracker(10))
	log, dispatches := issueScenarioDispatch(t, log, "default", 1)
	require.Len(t, dispatches, 1)
	dispatchID := dispatches[0]
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	dispatch := state.Dispatches[dispatchID]
	claim := state.OpenClaim(dispatch)
	const finishToken = "finish-job"
	const projectorToken = "projector-job"
	step := scenarioStep{
		Entry: "finish", Args: []string{"--require-assignment"}, Event: assignmentEvent(dispatchID),
		Env: workerStepEnv(dispatch.Run.RunID, "finish", issueScenarioEnv(map[string]string{
			"GH_AW_WORK_QUEUE_TOKEN": finishToken, "GH_AW_WORK_QUEUE_PROJECTOR_TOKEN": projectorToken, "GH_AW_WORKFLOW_ID": "worker",
			"GITHUB_JOB": "safe_outputs", "GITHUB_WORKFLOW": "Queue worker",
		})),
		Files: scenarioPromptFiles(t, map[string]string{"finish.finish.jsonl": finishIntentLine(claim.Handle, "completed")}),
	}
	ledger := issueScenarioLedger(t, log)
	for _, tc := range []struct {
		name        string
		allowed     bool
		mintFailure bool
	}{
		{name: "issues-write=true", allowed: true},
		{name: "issues-write=false"},
		{name: "projector-mint-failure", mintFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issue := issueScenarioRecord(10, "Tracked task", "Task description", "open", []string{"wq"}, false)
			fake := newFakeGitHub(scenarioRepository, protocol.DefaultBranch, cloneData(t, map[string]any{"issues": map[string]any{"10": issue}}), ledger)
			fake.scope = "issues"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/issues") && r.Method != http.MethodGet &&
					(!tc.allowed || r.Header.Get("Authorization") != "token "+projectorToken) {
					http.Error(w, `{"message":"Issues write permission required"}`, http.StatusForbidden)
					return
				}
				var body any
				if r.Method != http.MethodGet {
					decoder := json.NewDecoder(r.Body)
					decoder.UseNumber()
					if err := decoder.Decode(&body); err != nil {
						http.Error(w, "invalid JSON", http.StatusBadRequest)
						return
					}
				}
				status, headers, data := fake.serve(r.Method, r.URL.RequestURI(), body)
				maps.Copy(w.Header(), headers)
				w.WriteHeader(status)
				_, _ = w.Write(data)
			}))
			defer server.Close()
			dir := t.TempDir()
			prepareScenarioStep(t, step, dir)
			var warnings bytes.Buffer
			env := scenarioEnv(t, scenario{Policy: issueScenarioPolicy()}, step, dir)
			if tc.mintFailure {
				env["GH_AW_WORK_QUEUE_PROJECTOR_TOKEN"] = ""
				env["GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED"] = "true"
			}
			uuids := scenarioUUIDs()
			rt := &runtime{
				Env: env, Out: &warnings, Err: io.Discard,
				Now:       func() time.Time { return time.UnixMilli(1_000_000) },
				NewUUID:   func() string { id := uuids[0]; uuids = uuids[1:]; return id },
				NewGitHub: func(token string) (gitHub, error) { return newHTTPGitHub(server.URL, token), nil },
				openStore: func(context.Context, string, string, string) (ledgerStore, error) { return fake.store(), nil },
			}
			require.NoError(t, runScenarioEntry(t.Context(), rt, step))
			output, err := os.ReadFile(env["GITHUB_OUTPUT"])
			require.NoError(t, err)
			require.Equal(t, "completed", parseCommandFile(string(output))["work_queue_outcome"])

			fake.mu.Lock()
			defer fake.mu.Unlock()
			updated := fake.object("issues")["10"].(map[string]any)
			comments, _ := fake.object("comments")["10"].([]any)
			if tc.mintFailure {
				require.Contains(t, warnings.String(), "::warning::Work queue Issue projection failed: repository_unavailable: Work queue Issue projection requires a projector token")
				require.Equal(t, "open", updated["state"])
				require.Empty(t, comments)
				return
			}
			if !tc.allowed {
				require.Contains(t, warnings.String(), "::warning::Work queue Issue projection failed for Work "+work.WorkID)
				require.Contains(t, warnings.String(), "Issues write permission required")
				require.Equal(t, "open", updated["state"])
				require.Empty(t, comments)
				return
			}
			require.Equal(t, "closed", updated["state"], warnings.String())
			require.Equal(t, "completed", updated["state_reason"])
			require.Len(t, comments, 1)
			body := comments[0].(map[string]any)["body"]
			require.Contains(t, body, "Finished on the first try.")
			require.Contains(t, body, issueCommentMarker(work.WorkID, "completed"))
		})
	}
}

func issueProjectionScenario(t testing.TB) scenario {
	marker := func(workID string) string { return "<!-- gh-aw-work-queue-issue:" + workID + " -->" }
	fresh := issueScenarioWork(t, "fresh", "default", nil)
	running := issueScenarioWork(t, "running", "default", func(w *protocol.WorkDefinition) { w.Priority = 1 })
	blocked := issueScenarioWork(t, "blocked", "default", func(w *protocol.WorkDefinition) {
		w.DependsOn = []protocol.Dependency{{Kind: "work", WorkID: protocol.NodeID("default-graph", "fresh")}}
	})
	reused := issueScenarioWork(t, "reused", "default", func(w *protocol.WorkDefinition) { w.Priority = 5 })
	project := issueScenarioWork(t, "project", "proj", nil)
	tracked := issueScenarioWork(t, "tracked", "default", func(w *protocol.WorkDefinition) { w.Priority = 4 })
	finished := issueScenarioWork(t, "finished", "default", func(w *protocol.WorkDefinition) { w.Priority = 1 })
	unlinked := issueScenarioWork(t, "unlinked", "default", func(w *protocol.WorkDefinition) { w.Priority = 1 })
	duplicated := issueScenarioWork(t, "duplicated", "default", func(w *protocol.WorkDefinition) { w.Priority = 5 })
	foreign := issueScenarioWork(t, "foreign", "default", func(w *protocol.WorkDefinition) { w.Priority = 5 })
	log := testSubmit(t, nil, running, finished, unlinked, fresh, blocked, reused, tracked, duplicated, foreign)
	log = testSubmit(t, log, project)
	log = issueScenarioLink(t, log, tracked.WorkID, issueScenarioTracker(10))
	log = issueScenarioLink(t, log, finished.WorkID, issueScenarioTracker(11))
	log = issueScenarioLink(t, log, duplicated.WorkID, issueScenarioTracker(12))
	log = issueScenarioLink(t, log, foreign.WorkID, protocol.Resource{Kind: "issue", Host: "github.com", Repository: "other/repo", RepositoryID: "2", ResourceID: "6001", Number: "3"})
	// running, finished and unlinked (priority 1) are claimed; finished and unlinked complete.
	log, dispatches := issueScenarioDispatch(t, log, "default", 3)
	state, _ := protocol.Replay(log)
	for _, dispatchID := range dispatches {
		claim := state.OpenClaim(state.Dispatches[dispatchID])
		if claim.WorkID == running.WorkID {
			continue
		}
		run := state.Dispatches[dispatchID].Run
		log = appendTestCommit(t, log, testWorker(run.RunID, run.RunAttempt), "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, testFinishOperations(t, log, dispatchID))
	}
	orphanID := protocol.NodeID("default-graph", "gone")
	issues := map[string]any{
		"10": issueScenarioRecord(10, "[wq] Task tracked", marker(tracked.WorkID)+"\n<!-- gh-aw-work-queue-render:0000000000000000 -->", "open", []string{"wq"}, true),
		"11": issueScenarioRecord(11, "[wq] Task finished", marker(finished.WorkID), "open", []string{"wq"}, true),
		"12": issueScenarioRecord(12, "Tracked by hand", "A maintainer filed this Issue.", "open", []string{"wq"}, false),
		"13": issueScenarioRecord(13, "[wq] Task duplicated", marker(duplicated.WorkID), "open", []string{"wq"}, true),
		"14": issueScenarioRecord(14, "[wq] Task reused", marker(reused.WorkID), "open", []string{"wq"}, true),
		"15": issueScenarioRecord(15, "[wq] Task gone", marker(orphanID), "open", []string{"wq"}, true),
		"16": issueScenarioRecord(16, "[wq] Task unlinked", marker(unlinked.WorkID), "open", []string{"wq"}, true),
		"20": issueScenarioRecord(20, "[wq] default board", "<!-- gh-aw-work-queue-board:default -->", "open", []string{"wq", "wq-board"}, true),
		"21": issueScenarioRecord(21, "[wq] default board", "<!-- gh-aw-work-queue-board:default -->", "open", []string{"wq-board"}, true),
		"22": issueScenarioRecord(22, "[wq] proj board", "<!-- gh-aw-work-queue-board:proj -->", "open", []string{"wq-board"}, true),
	}
	issues["10"].(map[string]any)["status"] = map[string]any{"id": 1, "name": "Backlog", "category": "backlog"}
	comments := map[string]any{"11": []any{map[string]any{"id": 8000, "body": "Hand-written note.", "user": map[string]any{"id": 77}}}}
	env := issueScenarioEnv(nil)
	return scenario{
		Ledger: issueScenarioLedger(t, log),
		Policy: issueScenarioPolicy(),
		GitHub: map[string]any{
			"issues": issues, "comments": comments, "planning_statuses": issueScenarioPlanningStatuses(),
			"fail": []any{
				map[string]any{"method": "GET", "route": "/repos/owner/repo/planning-statuses", "status": 503, "times": 1},
				map[string]any{"method": "POST", "route": "/repos/owner/repo/issues", "status": 502, "times": 1, "body": map[string]any{"message": "Server Error", "documentation_url": "https://docs.github.com/rest"}},
			},
		},
		Steps: []scenarioStep{
			{Entry: "project_issues", Now: 1_000_000, Env: env},
			{Entry: "project_issues", Now: 2_000_000, Env: env},
			{Entry: "project_issues", Now: 3_000_000, Env: issueScenarioEnv(map[string]string{"GH_AW_JOB_CHECK_RUN_ID": "8", "GITHUB_RUN_ID": "101"})},
		},
	}
}

// issueUnverifiedProjectorScenario: without a verified projector identity no
// marked Issue is reused, so the Work gets a new card.
func issueUnverifiedProjectorScenario(t testing.TB) scenario {
	work := issueScenarioWork(t, "lost", "default", nil)
	log := testSubmit(t, nil, work)
	marked := issueScenarioRecord(30, "[wq] Task lost", "<!-- gh-aw-work-queue-issue:"+work.WorkID+" -->", "open", []string{"wq"}, true)
	return scenario{
		Ledger: issueScenarioLedger(t, log),
		Policy: issueScenarioPolicy(),
		GitHub: map[string]any{"issues": map[string]any{"30": marked}, "viewer": 0},
		Steps:  []scenarioStep{{Entry: "project_issues", Now: 1_000_000, Env: issueScenarioEnv(nil)}},
	}
}

func issueClosedScenario(t testing.TB) scenario {
	marker := func(workID string) string { return "<!-- gh-aw-work-queue-issue:" + workID + " -->" }
	available := issueScenarioWork(t, "available", "default", func(w *protocol.WorkDefinition) { w.Priority = 5 })
	claimed := issueScenarioWork(t, "claimed", "default", func(w *protocol.WorkDefinition) { w.Priority = 1 })
	done := issueScenarioWork(t, "done", "default", func(w *protocol.WorkDefinition) { w.Priority = 2 })
	reopened := issueScenarioWork(t, "reopened", "default", func(w *protocol.WorkDefinition) { w.Priority = 5 })
	log := testSubmit(t, nil, available, claimed, done, reopened)
	log = issueScenarioLink(t, log, available.WorkID, issueScenarioTracker(1))
	log = issueScenarioLink(t, log, claimed.WorkID, issueScenarioTracker(2))
	log = issueScenarioLink(t, log, done.WorkID, issueScenarioTracker(3))
	log = issueScenarioLink(t, log, reopened.WorkID, issueScenarioTracker(4))
	log, dispatches := issueScenarioDispatch(t, log, "default", 2)
	state, _ := protocol.Replay(log)
	for _, dispatchID := range dispatches {
		claim := state.OpenClaim(state.Dispatches[dispatchID])
		if claim.WorkID == done.WorkID {
			run := state.Dispatches[dispatchID].Run
			log = appendTestCommit(t, log, testWorker(run.RunID, run.RunAttempt), "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, testFinishOperations(t, log, dispatchID))
		}
	}
	issues := map[string]any{
		"1": issueScenarioRecord(1, "[wq] Task available", marker(available.WorkID), "closed", []string{"wq"}, true),
		"2": issueScenarioRecord(2, "[wq] Task claimed", marker(claimed.WorkID), "closed", []string{"wq"}, true),
		"3": issueScenarioRecord(3, "[wq] Task done", marker(done.WorkID), "closed", []string{"wq"}, true),
		"4": issueScenarioRecord(4, "[wq] Task reopened", marker(reopened.WorkID), "open", []string{"wq"}, true),
		"9": issueScenarioRecord(9, "Unrelated", "No queue marker.", "closed", []string{}, false),
	}
	closed := func(number int, extra map[string]any) map[string]any {
		issue := map[string]any{"id": 5000 + number, "number": number, "state": "closed"}
		maps.Copy(issue, extra)
		return map[string]any{"action": "closed", "issue": issue}
	}
	env := func(name string) map[string]string {
		return issueScenarioEnv(map[string]string{"GITHUB_EVENT_NAME": name})
	}
	return scenario{
		Ledger: issueScenarioLedger(t, log),
		Policy: issueScenarioPolicy(),
		GitHub: map[string]any{"issues": issues},
		Steps: []scenarioStep{
			{Entry: "issue_event", Now: 1_000_000, Env: env("issues"), Event: closed(1, nil)},
			{Entry: "issue_event", Now: 1_100_000, Env: env("issues"), Event: closed(2, nil)},
			{Entry: "issue_event", Now: 1_200_000, Env: env("issues"), Event: closed(3, nil)},
			{Entry: "issue_event", Now: 1_300_000, Env: env("issues"), Event: closed(4, nil)},
			{Entry: "issue_event", Now: 1_400_000, Env: env("issues"), Event: closed(9, nil)},
			{Entry: "issue_event", Now: 1_500_000, Env: env("issues"), Event: closed(2, map[string]any{"pull_request": map[string]any{"url": "x"}})},
			{Entry: "issue_event", Now: 1_600_000, Env: env("issues"), Event: map[string]any{"action": "closed"}},
			{Entry: "issue_event", Now: 1_700_000, Env: env("issues"), Event: map[string]any{"action": "reopened", "issue": map[string]any{"id": 5001, "number": 1}}},
			{Entry: "issue_event", Now: 1_800_000, Env: env("push"), Event: closed(1, nil)},
		},
	}
}

func issueSteerScenario(t testing.TB) scenario {
	marker := func(workID string) string { return "<!-- gh-aw-work-queue-issue:" + workID + " -->" }
	steered := issueScenarioWork(t, "steered", "default", nil)
	full := issueScenarioWork(t, "full", "default", nil)
	done := issueScenarioWork(t, "done", "default", func(w *protocol.WorkDefinition) { w.Priority = 1 })
	log := testSubmit(t, nil, steered, full, done)
	log = issueScenarioLink(t, log, steered.WorkID, issueScenarioTracker(1))
	log = issueScenarioLink(t, log, full.WorkID, issueScenarioTracker(2))
	log = issueScenarioLink(t, log, done.WorkID, issueScenarioTracker(3))
	projector := protocol.Actor{Role: "projector", Repository: testRepository}
	for index := range protocol.SteerMessages {
		op := protocol.WorkSteerOperation{Kind: "WorkSteer", WorkID: full.WorkID, CommentID: strconv.Itoa(100 + index), Message: fmt.Sprintf("Step %d first.", index+1)}
		log = appendTestCommit(t, log, projector, "tracker_link", protocol.TrackerLinkParameters{Operations: mustOps(t, op)}, mustOps(t, op))
	}
	log, dispatches := issueScenarioDispatch(t, log, "default", 1)
	state, _ := protocol.Replay(log)
	run := state.Dispatches[dispatches[0]].Run
	log = appendTestCommit(t, log, testWorker(run.RunID, run.RunAttempt), "finish", protocol.DispatchIDParameters{DispatchID: dispatches[0]}, testFinishOperations(t, log, dispatches[0]))
	issues := map[string]any{
		"1": issueScenarioRecord(1, "[wq] Task steered", marker(steered.WorkID), "open", []string{"wq"}, true),
		"2": issueScenarioRecord(2, "[wq] Task full", marker(full.WorkID), "open", []string{"wq"}, true),
		"3": issueScenarioRecord(3, "[wq] Task done", marker(done.WorkID), "closed", []string{"wq"}, true),
	}
	permissions := map[string]any{
		"writer":  map[string]any{"permission": "write", "role_name": "write"},
		"reader":  map[string]any{"permission": "read", "role_name": "read"},
		"custom":  map[string]any{"permission": "write", "role_name": "release-manager"},
		"admin":   map[string]any{"permission": "admin", "role_name": "admin"},
		"triager": map[string]any{"permission": "triage", "role_name": "maintainer-lite"},
	}
	comment := func(number, id int, login, body string, bot bool) map[string]any {
		user := map[string]any{"login": login, "id": 70 + id, "type": "User"}
		if bot {
			user["type"] = "Bot"
		}
		return map[string]any{"action": "created", "issue": map[string]any{"id": 5000 + number, "number": number}, "comment": map[string]any{"id": id, "body": body, "user": user}}
	}
	env := issueScenarioEnv(map[string]string{"GITHUB_EVENT_NAME": "issue_comment"})
	return scenario{
		Ledger: issueScenarioLedger(t, log),
		Policy: issueScenarioPolicy(),
		GitHub: map[string]any{
			"issues": issues, "permissions": permissions,
			"fail": []any{map[string]any{"method": "POST", "route": "/repos/owner/repo/issues/comments/205/reactions", "status": 500, "times": 1}},
		},
		Steps: []scenarioStep{
			{Entry: "issue_event", Now: 1_000_000, Env: env, Event: comment(1, 201, "writer", "Prefer the smaller shards first.\r\nThen rebuild.", false)},
			{Entry: "issue_event", Now: 1_100_000, Env: env, Event: comment(1, 201, "writer", "Prefer the smaller shards first.\r\nThen rebuild.", false)},
			{Entry: "issue_event", Now: 1_200_000, Env: env, Event: comment(1, 202, "reader", "Skip shard 4.", false)},
			{Entry: "issue_event", Now: 1_300_000, Env: env, Event: comment(1, 203, "stranger", "Skip shard 4.", false)},
			{Entry: "issue_event", Now: 1_400_000, Env: env, Event: comment(1, 204, "bot", "Skip shard 4.", true)},
			{Entry: "issue_event", Now: 1_500_000, Env: env, Event: comment(1, 205, "custom", "Skip shard 5 (it is empty).", false)},
			{Entry: "issue_event", Now: 1_600_000, Env: env, Event: comment(1, 206, "writer", "   \r\n  ", false)},
			{Entry: "issue_event", Now: 1_700_000, Env: env, Event: comment(1, 207, "admin", strings.Repeat("Rebuild everything again. ", 45), false)},
			{Entry: "issue_event", Now: 1_800_000, Env: env, Event: comment(2, 208, "writer", "One more step.", false)},
			{Entry: "issue_event", Now: 1_900_000, Env: env, Event: comment(3, 209, "writer", "Too late.", false)},
			{Entry: "issue_event", Now: 2_000_000, Env: env, Event: comment(9, 210, "writer", "Unbound.", false)},
			{Entry: "issue_event", Now: 2_100_000, Env: env, Event: comment(1, 211, "triager", "Triage note.", false)},
			{Entry: "issue_event", Now: 2_200_000, Env: env, Event: map[string]any{"action": "created", "issue": map[string]any{"id": 5001, "number": 1, "pull_request": map[string]any{"url": "x"}}, "comment": map[string]any{"id": 212, "body": "On a PR.", "user": map[string]any{"login": "writer"}}}},
			{Entry: "issue_event", Now: 2_300_000, Env: env, Event: map[string]any{"action": "edited", "issue": map[string]any{"id": 5001, "number": 1}, "comment": map[string]any{"id": 213, "body": "Edited.", "user": map[string]any{"login": "writer"}}}},
		},
	}
}
