package workqueue

import (
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Control-plane differential scenarios: S2 dispatcher tick with garbage
// collection and launches, S3 launch failures and attempts_exhausted, S4
// controls (submit, dispatch_next, pending limit, blocked receipts, staged
// mode) and S4worker (worker child submissions), S5 dependency refresh.

// controlLedger builds a valid ledger commit by commit with explicit times.
type controlLedger struct {
	t       testing.TB
	commits []protocol.QueueCommit
}

func newControlLedger(t testing.TB) *controlLedger { return &controlLedger{t: t} }

func (l *controlLedger) add(actor protocol.Actor, kind string, parameters any, at int64, operations ...any) protocol.QueueCommit {
	l.t.Helper()
	state, err := protocol.Replay(l.commits)
	require.NoError(l.t, err)
	request, err := protocol.NewRequest(kind, actor, parameters)
	require.NoError(l.t, err)
	commit := protocol.BuildCommit(state, actor, request, mustOps(l.t, operations...), at)
	_, err = protocol.AppendCommit(state, commit)
	require.NoError(l.t, err)
	l.commits = append(l.commits, commit)
	return commit
}

func (l *controlLedger) submit(actor protocol.Actor, at int64, works ...any) {
	l.t.Helper()
	ids := make([]string, len(works))
	for index, work := range works {
		ids[index] = work.(protocol.WorkDefinition).WorkID
	}
	l.add(actor, "submit", protocol.WorkIDsParameters{WorkIDs: ids}, at, works...)
}

func (l *controlLedger) text() string {
	l.t.Helper()
	data, err := protocol.Serialize(l.commits)
	require.NoError(l.t, err)
	return string(data)
}

// controlScenarioPolicy is the compiled policy of the control scenarios.
func controlScenarioPolicy(pendingLimit, concurrency int) map[string]any {
	return map[string]any{"version": 6, "pending_limit": pendingLimit, "issues": false, "effect_scope": scenarioRepository, "workers": []string{"worker"}, "pools": map[string]any{"default": map[string]any{"concurrency": concurrency, "max_attempts": 3}}}
}

// dispatchTick is one pool dispatcher tick step of wq-default.yml.
func dispatchTick(now int64, parallel, retry int) scenarioStep {
	config, _ := json.Marshal(map[string]any{"pool": "default", "parallel": parallel, "retry": retry, "frequency": "every 10m"})
	return scenarioStep{Entry: "dispatch", Now: now, Env: map[string]string{
		"GITHUB_WORKFLOW_REF":         scenarioRepository + "/.github/workflows/wq-default.yml@refs/heads/main",
		"GH_AW_WORK_QUEUE_DISPATCHER": string(config),
		// Every tick is its own dispatcher run.
		"GITHUB_RUN_ID": strconv.FormatInt(1000+now/1000, 10),
	}}
}

func (step scenarioStep) withEnv(key, value string) scenarioStep {
	env := map[string]string{}
	maps.Copy(env, step.Env)
	env[key] = value
	step.Env = env
	return step
}

// controlsConfig is the compiled dispatch-workflow configuration of a queue participant.
var controlsConfig = map[string]any{"work_queue_enabled": true, "workflows": []string{"worker"}, "work_queue_workflows": []string{"worker"}, "aw_context_workflows": []string{"worker"}, "workflow_files": map[string]string{"worker": ".lock.yml"}}

// controlsStep is one "Process trusted work queue controls" step over intents.
func controlsStep(now int64, role string, budget int, intents ...string) scenarioStep {
	config, _ := json.Marshal(controlsConfig)
	step := scenarioStep{Entry: "controls", Now: now,
		Env:   map[string]string{"GH_AW_WORK_QUEUE_ROLE": role, "GH_AW_WORK_QUEUE_INTENTS": "$DIR/intents.jsonl", "GH_AW_WORK_QUEUE_CONTROL_CONFIG": string(config), "GH_AW_WORK_QUEUE_DISPATCH_BUDGET": jsonInt(budget)},
		Files: map[string]string{"intents.jsonl": strings.Join(intents, "\n")},
	}
	if role == "" {
		delete(step.Env, "GH_AW_WORK_QUEUE_ROLE")
	}
	return step
}

// stagedIntent is one canonical staged intent line.
func stagedIntent(id, kind string, parameters any) string {
	data, err := protocol.CanonicalValue(map[string]any{"version": 6, "intent_id": id, "kind": kind, "parameters": parameters})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func init() {
	defer fakeScope("control")()
	repo := `/repos/([^/]+)/([^/]+)`
	// Worker launch: the created run is canned under "runs" (read back through
	// the run route of scenario_lifecycle_test.go); "launches" lists
	// per-launch overrides of the created run ({"omit_run_id": true} drops the
	// run identity from the response).
	registerFakeRoute(http.MethodPost, repo+`/actions/workflows/([^/]+)/dispatches`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		overrides := map[string]any{}
		if queue, ok := f.data["launches"].([]any); ok && len(queue) > 0 {
			overrides, _ = queue[0].(map[string]any)
			f.data["launches"] = queue[1:]
		}
		id := f.nextRunID()
		head := fakeString(f.data["head_sha"])
		if head == "" {
			head = strings.Repeat("c", 40)
		}
		run := map[string]any{"id": json.Number(id), "repository": map[string]any{"full_name": f.owner + "/" + f.repo}, "path": ".github/workflows/" + request.Match[3], "event": "workflow_dispatch", "head_sha": head, "status": "queued"}
		for key, value := range overrides {
			if key != "omit_run_id" {
				run[key] = value
			}
		}
		f.object("runs")[id] = run
		if overrides["omit_run_id"] == true {
			return http.StatusOK, map[string]any{}
		}
		return http.StatusOK, map[string]any{"workflow_run_id": json.Number(id), "run_url": "https://api.github.com/repos/" + f.owner + "/" + f.repo + "/actions/runs/" + id, "html_url": "https://github.com/" + f.owner + "/" + f.repo + "/actions/runs/" + id}
	})
	registerFakeRoute(http.MethodGet, repo+`/actions/runs/([0-9]+)/attempts/([0-9]+)/jobs`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		jobs, ok := f.object("jobs")[request.Match[3]+"/"+request.Match[4]]
		if !ok {
			jobs = []any{}
		}
		return http.StatusOK, map[string]any{"total_count": len(jobs.([]any)), "jobs": jobs}
	})
	registerFakeRoute(http.MethodGet, repo+`/actions/workflows/([^/]+)/runs`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		runs, ok := f.object("workflow_runs")[request.Match[3]]
		if !ok {
			runs = []any{}
		}
		return http.StatusOK, map[string]any{"total_count": len(runs.([]any)), "workflow_runs": runs}
	})
	for _, kind := range []string{"issues", "pulls"} {
		registerFakeRoute(http.MethodGet, repo+`/`+kind+`/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
			if item, ok := f.object(kind)[request.Match[3]]; ok {
				return http.StatusOK, item
			}
			return notFound()
		})
	}
	registerFakeRoute(http.MethodGet, repo+`/collaborators/([^/]+)/permission`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		if permission, ok := f.object("permissions")[request.Match[3]]; ok {
			return http.StatusOK, permission
		}
		return notFound()
	})

	scenarios["S2"] = func(t testing.TB) scenario {
		ledger := newControlLedger(t)
		expired := testWork(t, "expired", func(work *protocol.WorkDefinition) { work.Deadline = 1 })
		parent := testWork(t, "parent", nil)
		orphan := testWork(t, "orphan", func(work *protocol.WorkDefinition) {
			work.DependsOn = []protocol.Dependency{{Kind: "work", WorkID: protocol.NodeID("graph", "parent")}}
		})
		ready := []any{testWork(t, "ready-1", nil), testWork(t, "ready-2", func(work *protocol.WorkDefinition) { work.Priority = 2 })}
		ledger.submit(testProducer, 1000, expired, parent, orphan)
		ledger.submit(testProducer, 1500, ready...)
		ledger.add(testProducer, "cancel_work", protocol.CancelWorkParameters{WorkIDs: []string{parent.WorkID}, Reason: "operator"}, 2000, protocol.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: parent.WorkID, Reason: "operator"})
		return scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(16, 4), Steps: []scenarioStep{
			dispatchTick(200000, 2, 2),
			dispatchTick(300000, 2, 2),
		}}
	}

	scenarios["S3"] = func(t testing.TB) scenario {
		ledger := newControlLedger(t)
		works := []any{}
		for _, key := range []string{"w1", "w2", "w3", "w4"} {
			works = append(works, testWork(t, key, nil))
		}
		ledger.submit(testProducer, 1000, works...)
		dispatches := "/repos/" + scenarioRepository + "/actions/workflows/worker.lock.yml/dispatches"
		return scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(16, 4), GitHub: map[string]any{
			"fail": []any{
				map[string]any{"method": "POST", "route": dispatches, "status": 422, "times": 1, "body": map[string]any{"message": "Unexpected inputs provided: [\"work_queue_assignment\"]"}},
				map[string]any{"method": "POST", "route": dispatches, "status": 503, "times": 1},
			},
			"launches": []any{
				map[string]any{"event": "push"},
				map[string]any{},
				map[string]any{"head_sha": "main"},
				map[string]any{"omit_run_id": true},
				map[string]any{"path": ".github/workflows/other.lock.yml"},
			},
		}, Steps: []scenarioStep{
			dispatchTick(200000, 4, 2),
			dispatchTick(300000, 4, 2),
			dispatchTick(400000, 4, 2),
		}}
	}

	scenarios["S4"] = func(t testing.TB) scenario {
		ledger := newControlLedger(t)
		ledger.submit(testProducer, 1000, testWork(t, "existing", nil))
		node := func(task string) map[string]any { return map[string]any{"payload": map[string]any{"task": task}} }
		external := map[string]any{"payload": map[string]any{"task": "external"}, "depends_on": []any{map[string]any{"kind": "issue", "resource": map[string]any{"kind": "issue", "host": "github.com", "repository": "OWNER/repo", "number": "1"}, "condition": "completed"}}}
		missing := map[string]any{"payload": map[string]any{"task": "missing"}, "subject": map[string]any{"kind": "issue", "host": "github.com", "repository": "owner/repo", "number": "404"}}
		dispatchNext := func(maxClaims, maxDispatches int) map[string]any {
			return map[string]any{"pool": "default", "max_claims": maxClaims, "max_dispatches": maxDispatches}
		}
		return scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(5, 4), GitHub: map[string]any{
			"issues": map[string]any{"1": map[string]any{"id": 11, "number": 1, "state": "open"}},
		}, Steps: []scenarioStep{
			controlsStep(10000, "dispatcher", 2,
				stagedIntent("intent:submit", "submit", map[string]any{"nodes": []any{node("a"), node("b"), external}}),
				"{not json",
				stagedIntent("intent:next", "dispatch_next", dispatchNext(2, 1)),
				stagedIntent("intent:over", "dispatch_next", dispatchNext(1, 5)),
				stagedIntent("intent:missing", "submit", map[string]any{"nodes": []any{missing}}),
			),
			controlsStep(20000, "dispatcher", 1,
				stagedIntent("intent:limit", "submit", map[string]any{"nodes": []any{node("c"), node("d")}}),
				stagedIntent("intent:again", "submit", map[string]any{"nodes": []any{node("a")}}),
			),
			controlsStep(30000, "dispatcher", 1,
				stagedIntent("intent:staged-submit", "submit", map[string]any{"nodes": []any{node("e")}}),
				stagedIntent("intent:staged-next", "dispatch_next", dispatchNext(1, 1)),
			).withEnv("GH_AW_SAFE_OUTPUTS_STAGED", "true"),
			controlsStep(40000, "dispatcher", 1),
			controlsStep(50000, "observer", 1, stagedIntent("intent:observer", "submit", map[string]any{"nodes": []any{node("f")}})),
			controlsStep(60000, "dispatcher", 1, stagedIntent("intent:pool", "dispatch_next", map[string]any{"pool": "other", "max_claims": 1, "max_dispatches": 1})),
			controlsStep(70000, "dispatcher", 1, `{"version":6,"intent_id":"plan:x:submit","kind":"submit","parameters":{"nodes":[{"payload":{}}]}}`),
		}}
	}

	// An idle marker ends a dispatcher tick only when it stands alone.
	scenarios["S4idle"] = func(t testing.TB) scenario {
		ledger := newControlLedger(t)
		ledger.submit(testProducer, 1000, testWork(t, "existing", nil))
		idle := stagedIntent("intent:idle", "idle", map[string]any{})
		submit := stagedIntent("intent:submit", "submit", map[string]any{"nodes": []any{map[string]any{"payload": map[string]any{"task": "a"}}}})
		withHandle := `{"claim_handle":"h1","intent_id":"intent:idle-handle","kind":"idle","parameters":{},"version":6}`
		return scenario{Ledger: ledger.text(), Policy: controlScenarioPolicy(5, 4), Steps: []scenarioStep{
			controlsStep(10000, "dispatcher", 1, idle),
			controlsStep(20000, "dispatcher", 1, idle, submit),
			controlsStep(30000, "dispatcher", 1, idle, "{not json"),
			controlsStep(40000, "dispatcher", 1, stagedIntent("intent:idle-reason", "idle", map[string]any{"reason": "nothing to do"})),
			controlsStep(50000, "dispatcher", 1, stagedIntent("intent:idle-array", "idle", []any{})),
			controlsStep(60000, "dispatcher", 1, withHandle),
			controlsStep(70000, "observer", 1, idle),
		}}
	}

	scenarios["S4worker"] = func(t testing.TB) scenario {
		log := testSubmit(t, nil, testWork(t, "parent", func(work *protocol.WorkDefinition) { work.Priority = 2 }))
		log, dispatchID, _ := claimAndBind(t, log, "201", "100")
		data, err := protocol.Serialize(log)
		require.NoError(t, err)
		assignment := `{"version":6,"dispatch_id":"` + dispatchID + `"}`
		event := map[string]any{"inputs": map[string]any{"work_queue_assignment": assignment}}
		worker := func(now int64, intents ...string) scenarioStep {
			step := controlsStep(now, "worker", 1, intents...)
			step.Event, step.Args = event, []string{"--require-assignment"}
			return step.withEnv("GITHUB_WORKFLOW_REF", scenarioRepository+"/.github/workflows/worker.lock.yml@refs/heads/main")
		}
		children := map[string]any{"nodes": []any{map[string]any{"payload": map[string]any{"task": "child"}, "node_key": "child"}, map[string]any{"payload": map[string]any{"task": "elsewhere"}, "node_key": "elsewhere", "pool": "default", "priority": 1}}}
		return scenario{Ledger: string(data), Policy: controlScenarioPolicy(16, 4), Steps: []scenarioStep{
			worker(10000, stagedIntent("intent:children", "submit", children)),
			worker(20000, stagedIntent("intent:disabled", "submit", children)).withEnv("GH_AW_WORK_QUEUE_ALLOW_SUBMIT", "false"),
			worker(30000, stagedIntent("intent:next", "dispatch_next", map[string]any{"pool": "default", "max_claims": 1, "max_dispatches": 1})),
			worker(40000, stagedIntent("intent:foreign", "submit", children)).withEnv("GITHUB_RUN_ID", "101"),
		}}
	}

	scenarios["S4schedule"] = func(t testing.TB) scenario {
		schedule := func(now int64, env map[string]string) scenarioStep {
			step := scenarioStep{Entry: "schedule", Now: now, Event: map[string]any{"schedule": "0 * * * *"}, Env: map[string]string{"GH_AW_WORKFLOW_ID": "worker", "GH_AW_WORK_QUEUE_SCHEDULE_POOL": "default", "GITHUB_EVENT_NAME": "schedule"}}
			for key, value := range env {
				step = step.withEnv(key, value)
			}
			return step
		}
		backoff := `{"size":1,"schedules":["0 */4 * * *"]}`
		return scenario{Policy: controlScenarioPolicy(16, 4), GitHub: map[string]any{
			"runs":          map[string]any{"100": map[string]any{"id": 100, "workflow_id": 7, "created_at": "2026-01-01T02:00:30Z"}},
			"workflow_runs": map[string]any{"7": []any{map[string]any{"id": 100, "created_at": "2026-01-01T02:00:30Z"}, map[string]any{"id": 90, "created_at": "2026-01-01T01:30:00Z"}}},
			"jobs": map[string]any{
				"100/1": []any{map[string]any{"name": "work_queue_schedule", "conclusion": "failure"}},
				"101/1": []any{map[string]any{"name": "work_queue_schedule", "conclusion": "success"}},
			},
		}, Steps: []scenarioStep{
			schedule(10000, map[string]string{"GITHUB_RUN_ATTEMPT": "2"}),
			{Entry: "backoff", Now: 20000, Env: map[string]string{"GITHUB_EVENT_NAME": "schedule", "GH_AW_WORK_QUEUE_BACKOFF": backoff}},
			{Entry: "backoff", Now: 25000, Env: map[string]string{"GITHUB_EVENT_NAME": "workflow_dispatch", "GH_AW_WORK_QUEUE_BACKOFF": backoff}},
			schedule(30000, map[string]string{"GITHUB_RUN_ID": "100", "GH_AW_WORK_QUEUE_BACKOFF": backoff}),
			schedule(40000, map[string]string{"GITHUB_RUN_ID": "101", "GITHUB_RUN_ATTEMPT": "2"}),
			schedule(50000, map[string]string{"GITHUB_RUN_ID": "102", "GH_AW_SAFE_OUTPUTS_STAGED": "true"}),
			schedule(60000, map[string]string{"GH_AW_WORK_QUEUE_SCHEDULE_POOL": ""}),
			{Entry: "backoff", Now: 70000, Env: map[string]string{"GH_AW_WORK_QUEUE_BACKOFF": "{}"}},
		}}
	}

	scenarios["S5"] = func(t testing.TB) scenario { return dependencyRefreshScenario(t, 2) }
	// S5approval: with free capacity the approved continuation successor is
	// claimed, so its ready approval is committed with that Claim.
	scenarios["S5approval"] = func(t testing.TB) scenario { return dependencyRefreshScenario(t, 4) }
}

// dependencyRefreshScenario refreshes Issue, pull request and approval gates
// at pool concurrency: 2 defers the approval of an unclaimed successor.
func dependencyRefreshScenario(t testing.TB, concurrency int) scenario {
	parent := testWork(t, "p", func(work *protocol.WorkDefinition) {
		work.Payload = json.RawMessage(`{"effect_contract":{"kind":"none"},"task":"audit pages"}`)
		work.Priority = 4
	})
	log, dispatchID, worker := boundParent(t, nil, parent, "201")
	child, err := protocol.ContinuationChild(parent, protocol.WorkContinuation{Route: "issue", Message: "Audit page 2"}, &testApproval)
	require.NoError(t, err)
	commit, err := finishWithChild(t, log, dispatchID, worker, child)
	require.NoError(t, err)
	log = append(log, commit)
	resource := func(kind, id, number string) *protocol.Resource {
		return &protocol.Resource{Kind: kind, Host: "github.com", Repository: testRepository, RepositoryID: "1", ResourceID: id, Number: number}
	}
	gated := func(key, kind, id, number, condition string) protocol.WorkDefinition {
		return testWork(t, key, func(work *protocol.WorkDefinition) {
			work.DependsOn = []protocol.Dependency{{Kind: kind, Resource: resource(kind, id, number), Condition: condition}}
		})
	}
	log = testSubmit(t, log, gated("closed", "issue", "11", "1", "completed"), gated("not-planned", "issue", "12", "2", "completed"), gated("merged", "pull_request", "13", "3", "merged"), gated("open", "issue", "16", "6", "completed"), gated("renamed", "issue", "17", "7", "closed"))
	data, err := protocol.Serialize(log)
	require.NoError(t, err)
	return scenario{Ledger: string(data), Policy: controlScenarioPolicy(16, concurrency), GitHub: map[string]any{
		"issues": map[string]any{
			"1": map[string]any{"id": 11, "number": 1, "state": "closed", "state_reason": "completed"},
			"2": map[string]any{"id": 12, "number": 2, "state": "closed", "state_reason": "not_planned"},
			"5": map[string]any{"id": 55, "number": 5, "state": "closed", "state_reason": "completed", "closed_by": map[string]any{"type": "User", "id": 583231, "login": "maintainer"}},
			"6": map[string]any{"id": 16, "number": 6, "state": "open"},
			"7": map[string]any{"id": 99, "number": 7, "state": "closed", "state_reason": "completed"},
		},
		"pulls":       map[string]any{"3": map[string]any{"id": 13, "number": 3, "state": "closed", "merged": true, "merge_commit_sha": strings.Repeat("e", 40), "base": map[string]any{"repo": map[string]any{"id": 1}}}},
		"permissions": map[string]any{"maintainer": map[string]any{"permission": "write", "role_name": "write", "user": map[string]any{"id": 583231, "login": "maintainer"}}},
	}, Steps: []scenarioStep{
		dispatchTick(200000, 8, 3),
		dispatchTick(300000, 8, 3),
	}}
}
