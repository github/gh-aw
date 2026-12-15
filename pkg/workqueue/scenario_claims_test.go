package workqueue

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// Claim plane scenarios (S14-S16): library calls of the per-Claim execution
// (authorization, the effect gate, adapters) against a ledger with one bound,
// one released, one finished and one unbound Dispatch.

// claimScenarioFixture is a ledger and the assignments of its four Dispatches
// (open, cancelled, completed, unbound) with their worker run IDs.
type claimScenarioFixture struct {
	ledger      string
	assignments map[string]string
	runs        map[string]string
}

func claimMust(err error) {
	if err != nil {
		panic(err)
	}
}

func claimAppend(log []QueueCommit, actor Actor, kind string, parameters any, operations ...any) []QueueCommit {
	state, err := Replay(log)
	claimMust(err)
	request, err := NewRequest(kind, actor, parameters)
	claimMust(err)
	ops := []Operation{}
	for _, operation := range operations {
		op, err := Op(operation)
		claimMust(err)
		ops = append(ops, op)
	}
	commit := BuildCommit(state, actor, request, ops, int64(len(log)+1)*1000)
	_, err = AppendCommit(state, commit)
	claimMust(err)
	return append(log, commit)
}

// newClaimScenarioFixture builds the fixture; payload extends every Work payload.
func newClaimScenarioFixture(payload map[string]any) claimScenarioFixture {
	names := []string{"open", "cancelled", "completed", "unbound"}
	works := []any{}
	ids := []string{}
	for _, name := range names {
		content := map[string]any{"task": name}
		for key, value := range payload {
			content[key] = value
		}
		data, _ := json.Marshal(content)
		work := WorkDefinition{Kind: "Work", WorkID: NodeID("graph", name), GraphID: "graph", NodeKey: name, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: data, DependsOn: []Dependency{}}
		works, ids = append(works, work), append(ids, work.WorkID)
	}
	log := claimAppend(nil, testProducer, "submit", WorkIDsParameters{WorkIDs: ids}, works...)
	state, err := Replay(log)
	claimMust(err)
	parameters := DispatchParameters{Pool: "default", MaxClaims: 16, MaxDispatches: 16, Concurrency: 16, Profiles: testProfiles}
	request, err := NewRequest("dispatch_next", testDispatcher, parameters)
	claimMust(err)
	decision, err := PlanDispatch(state, parameters, request.ID)
	claimMust(err)
	claims := []any{}
	for _, operation := range decision.Operations {
		claims = append(claims, operation)
	}
	log = claimAppend(log, testDispatcher, "dispatch_next", parameters, claims...)
	state, err = Replay(log)
	claimMust(err)
	fixture := claimScenarioFixture{assignments: map[string]string{}, runs: map[string]string{}}
	byName := map[string]string{}
	for _, dispatchID := range decision.Dispatches {
		claim := state.OpenClaim(state.Dispatches[dispatchID])
		var task struct {
			Task string `json:"task"`
		}
		claimMust(json.Unmarshal(state.Works[claim.WorkID].Payload, &task))
		byName[task.Task] = dispatchID
	}
	for index, name := range names {
		dispatchID := byName[name]
		runID := fmt.Sprintf("%d", 100+index)
		fixture.runs[name] = runID
		actor := testDispatcher
		actor.RunID, actor.RunAttempt = state.Dispatches[dispatchID].ReservedBy.RunID, state.Dispatches[dispatchID].ReservedBy.RunAttempt
		log = claimAppend(log, actor, "launch", DispatchIDParameters{DispatchID: dispatchID}, DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: testRevision})
		current, err := Replay(log)
		claimMust(err)
		assignment, err := AssignmentForDispatch(current, dispatchID)
		claimMust(err)
		data, err := json.Marshal(assignment)
		claimMust(err)
		fixture.assignments[name] = string(data)
		if name == "unbound" {
			continue
		}
		worker := testWorker(runID, 1)
		log = claimAppend(log, worker, "bind", DispatchIDParameters{DispatchID: dispatchID}, BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: runID, RunAttempt: 1})
		current, err = Replay(log)
		claimMust(err)
		claim := current.OpenClaim(current.Dispatches[dispatchID])
		switch name {
		case "cancelled":
			log = claimAppend(log, testReconciler, "release", ReleaseParameters{DispatchID: dispatchID, Reason: "operator"}, ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: "operator"})
		case "completed":
			log = claimAppend(log, worker, "finish", DispatchIDParameters{DispatchID: dispatchID}, CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
		}
	}
	data, err := Serialize(log)
	claimMust(err)
	fixture.ledger = string(data)
	return fixture
}

// claimScenarioPolicy routes pool default to worker within owner/repo.
func claimScenarioPolicy(workers ...string) map[string]any {
	if len(workers) == 0 {
		workers = []string{"worker"}
	}
	return map[string]any{"version": 6, "pending_limit": 10, "issues": false, "effect_scope": scenarioRepository, "workers": workers, "pools": map[string]any{"default": map[string]any{"concurrency": 4, "max_attempts": 3}}}
}

// step runs a Claim library entry as the worker of the named Dispatch.
func (fixture claimScenarioFixture) step(entry, name string, options map[string]any, env map[string]string, files map[string]string) scenarioStep {
	var assignment map[string]any
	claimMust(json.Unmarshal([]byte(fixture.assignments[name]), &assignment))
	snapshot, err := json.Marshal(map[string]any{"version": 6, "sha": nil, "transactionLog": fixture.ledger, "origin": map[string]any{}, "role": "worker", "worker": assignment})
	claimMust(err)
	stepEnv := map[string]string{
		"GH_AW_WORK_QUEUE_ENABLED":       "true",
		"GH_AW_WORK_QUEUE_ROLE":          "worker",
		"GH_AW_WORK_QUEUE_SNAPSHOT":      "$DIR/claim/snapshot.json",
		"GH_AW_WORK_QUEUE_FINISH_INTENT": "$DIR/claim/finish.jsonl",
		"GH_AW_WORK_QUEUE_EFFECTS":       "$DIR/claim/effects.jsonl",
		"GITHUB_RUN_ID":                  fixture.runs[name],
	}
	for key, value := range env {
		stepEnv[key] = value
	}
	handle := assignment["claims"].([]any)[0].(map[string]any)["handle"].(string)
	stepFiles := map[string]string{
		"claim/snapshot.json": string(snapshot),
		"claim/finish.jsonl":  `{"version":6,"claim_handle":"` + handle + `","outcome":"completed"}` + "\n",
		"claim/effects.jsonl": "",
	}
	for key, value := range files {
		stepFiles[key] = value
	}
	inbound, _ := json.Marshal(map[string]any{"version": 6, "dispatch_id": assignment["dispatch_id"]})
	return scenarioStep{Entry: entry, Now: 50000, Options: options, Env: stepEnv, Files: stepFiles, Event: map[string]any{"inputs": map[string]any{"work_queue_assignment": string(inbound)}}}
}

// handle is the Claim handle of the named Dispatch.
func (fixture claimScenarioFixture) handle(name string) string {
	var assignment Assignment
	claimMust(json.Unmarshal([]byte(fixture.assignments[name]), &assignment))
	return assignment.Claims[0].Handle
}

// claimScenarioFailure is a Claim library failure as both sides report it.
func claimScenarioFailure(err error) map[string]any {
	result := map[string]any{"ok": false, "code": nil, "message": err.Error()}
	if code := ErrorCode(err); code != "" {
		result["code"] = code
	}
	if status := HTTPStatus(err); status != 0 {
		result["message"] = fmt.Sprintf("HTTP %d", status)
	}
	var denied *ClaimDeniedError
	if ok := asClaimDenied(err, &denied); ok {
		result["state"], result["suppressed"] = denied.State, denied.Suppressed
	}
	return result
}

func asClaimDenied(err error, target **ClaimDeniedError) bool {
	denied, ok := err.(*ClaimDeniedError)
	*target = denied
	return ok
}

// runClaimScenario runs fn in the snapshot Claim's execution, publishing output
// "result" and appending the recorded effects.
func runClaimScenario(ctx context.Context, rt *Runtime, step scenarioStep, fn func(x *claimExecution) map[string]any) error {
	payload, present, err := runEventPayload(rt)
	if err != nil {
		return err
	}
	scope, err := ReadClaimScopeContext(rt, payload, present)
	if err != nil {
		return err
	}
	client, err := rt.GitHub(TokenQueue)
	if err != nil {
		return err
	}
	x, err := newClaimExecution(rt, scope.Assignment, client)
	if err != nil {
		return err
	}
	x.staged = step.Options["staged"] == true
	x.outputType, _ = step.Options["output_type"].(string)
	result := fn(x)
	data, err := CanonicalValue(result)
	if err != nil {
		return err
	}
	if err := rt.SetOutput("result", string(data)); err != nil {
		return err
	}
	_, err = AppendClaimEffects(x.effectRecords(), effectsFilePath(rt.Env))
	return err
}

// claimOption decodes an option as generic JSON with exact numbers.
func claimOption(value any) any {
	data, _ := json.Marshal(value)
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	_ = decoder.Decode(&decoded)
	return decoded
}

func init() {
	defer fakeScope("claims")()
	scenarioEntries["claim_authorize"] = func(ctx context.Context, rt *Runtime, step scenarioStep) error {
		step.Options = claimDirOptions(rt, step.Options)
		return runClaimScenario(ctx, rt, step, func(x *claimExecution) map[string]any {
			resource, hasResource := step.Options["resource"]
			message, proof, err := x.authorize(ctx, claimOption(step.Options["message"]), claimAuthorizeOptions{effect: step.Options["effect"] == true, resource: claimOption(resource), hasResource: hasResource, requireCompletion: step.Options["require_completion"] != false})
			var proofValue any
			if proof.ClaimHandle != "" {
				proofValue = proof
			}
			if err != nil {
				result := claimScenarioFailure(err)
				result["proof"] = proofValue
				return result
			}
			return map[string]any{"ok": true, "message": message, "proof": proofValue}
		})
	}
	scenarioEntries["claim_effect"] = func(ctx context.Context, rt *Runtime, step scenarioStep) error {
		step.Options = claimDirOptions(rt, step.Options)
		return runClaimScenario(ctx, rt, step, func(x *claimExecution) map[string]any {
			x.targetRepository, _ = step.Options["target_repository"].(string)
			var value any
			run := func() error {
				var err error
				if graph, ok := claimOption(step.Options["graphql"]).(map[string]any); ok {
					value, err = x.graphCall(ctx, graph["query"].(string), graph["variables"].(map[string]any))
					return err
				}
				call := claimOption(step.Options["go"]).(map[string]any)
				names := []string{}
				for _, name := range call["names"].([]any) {
					names = append(names, name.(string))
				}
				value, err = x.restCall(ctx, names, call["method"].(string), call["template"].(string), call["params"].(map[string]any))
				return err
			}
			var err error
			if resources, ok := claimOption(step.Options["resources"]).([]any); ok {
				targets := []object{}
				for _, resource := range resources {
					targets = append(targets, resource.(map[string]any))
				}
				operations := []string{}
				for _, operation := range claimOption(step.Options["operations"]).([]any) {
					operations = append(operations, operation.(string))
				}
				err = x.withResourceEffects(ctx, targets, operations, run)
			} else {
				err = run()
			}
			if err != nil {
				return claimScenarioFailure(err)
			}
			return map[string]any{"ok": true, "value": value}
		})
	}
	scenarioEntries["effect_execute"] = func(ctx context.Context, rt *Runtime, step scenarioStep) error {
		step.Options = claimDirOptions(rt, step.Options)
		return runClaimScenario(ctx, rt, step, func(x *claimExecution) map[string]any {
			config, _ := claimOption(step.Options["config"]).(map[string]any)
			if config == nil {
				config = object{}
			}
			message, _ := claimOption(step.Options["message"]).(map[string]any)
			result, err := x.executeClaimEffect(ctx, claimEffectRequest{Kind: step.Options["kind"].(string), Adapter: claimOption(step.Options["adapter"]), Config: config, Message: message})
			if err != nil {
				return claimScenarioFailure(err)
			}
			return map[string]any{"ok": true, "value": result}
		})
	}

	repo := `/repos/([^/]+)/([^/]+)`
	// Git Data writes return native identities: blobs their Git object ID and
	// created refs their object (prepended so they precede the store's routes).
	prepend := func(method, pattern string, ledger bool, serve func(f *fakeGitHub, request fakeRequest) (int, any)) {
		registerFakeRoute(method, pattern, ledger, serve)
		fakeRoutes = append([]fakeRoute{fakeRoutes[len(fakeRoutes)-1]}, fakeRoutes[:len(fakeRoutes)-1]...)
	}
	prepend(http.MethodPost, repo+`/git/blobs`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		content := fakeString(body["content"])
		if body["encoding"] == "base64" {
			decoded, _ := base64.StdEncoding.DecodeString(content)
			content = string(decoded)
		}
		f.id("blob")
		sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(content), content)))
		sha := hex.EncodeToString(sum[:])
		f.blobs[sha] = content
		return http.StatusCreated, map[string]any{"sha": sha}
	})
	prepend(http.MethodPost, repo+`/git/refs`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		ref := strings.TrimPrefix(fakeString(body["ref"]), "refs/")
		if _, exists := f.refs[ref]; exists {
			return http.StatusUnprocessableEntity, map[string]any{"message": "Reference already exists"}
		}
		f.refs[ref] = fakeString(body["sha"])
		return http.StatusCreated, map[string]any{"ref": "refs/" + ref, "object": map[string]any{"sha": f.refs[ref], "type": "commit"}}
	})
	issue := func(f *fakeGitHub, number string) map[string]any {
		data := map[string]any{"id": json.Number("1" + number), "number": json.Number(number)}
		for key, value := range f.object("issues", number) {
			data[key] = value
		}
		return data
	}
	registerFakeRoute(http.MethodGet, repo+`/issues/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusOK, issue(f, request.Match[3])
	})
	registerFakeRoute(http.MethodPatch, repo+`/issues/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusOK, issue(f, request.Match[3])
	})
	registerFakeRoute(http.MethodPost, repo+`/issues/([0-9]+)/comments`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusCreated, map[string]any{"id": json.Number("77"), "issue_url": "https://api.github.com/repos/" + request.Match[1] + "/" + request.Match[2] + "/issues/" + request.Match[3]}
	})
	registerFakeRoute(http.MethodGet, repo+`/issues/comments/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusOK, map[string]any{"id": json.Number(request.Match[3]), "issue_url": "https://api.github.com/repos/" + request.Match[1] + "/" + request.Match[2] + "/issues/7"}
	})
	registerFakeRoute(http.MethodPatch, repo+`/issues/comments/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusOK, map[string]any{"id": json.Number(request.Match[3])}
	})
	registerFakeRoute(http.MethodPost, repo+`/pulls`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusCreated, map[string]any{"id": json.Number("500"), "number": json.Number("5")}
	})
	registerFakeRoute(http.MethodPost, repo+`/check-runs`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusCreated, map[string]any{"id": json.Number("600")}
	})
	registerFakeRoute(http.MethodGet, repo+`/commits/(.+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusOK, map[string]any{"sha": strings.Repeat("c", 40)}
	})
	// Compressed uploads are recorded decompressed: gzip bytes differ between
	// zlib and compress/gzip, their content must not.
	gunzipWrite := func(f *fakeGitHub, field string) {
		write := &f.writes[len(f.writes)-1]
		params, _ := write.Params.(map[string]any)
		data, _ := base64.StdEncoding.DecodeString(fakeString(params[field]))
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return
		}
		content, _ := io.ReadAll(reader)
		copied := map[string]any{}
		for key, value := range params {
			copied[key] = value
		}
		copied[field] = map[string]any{"gunzipped": string(content)}
		write.Params = copied
	}
	registerFakeRoute(http.MethodPost, repo+`/code-scanning/sarifs`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		gunzipWrite(f, "sarif")
		return http.StatusAccepted, map[string]any{"id": "sarif-1"}
	})
	registerFakeRoute(http.MethodGet, repo+`/code-scanning/sarifs/(.+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		status, _ := f.object("sarif")["status"].(string)
		if status == "" {
			status = "complete"
		}
		return http.StatusOK, map[string]any{"processing_status": status}
	})
	registerFakeRoute(http.MethodPut, repo+`/code-coverage/report`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		gunzipWrite(f, "coverage_report")
		return http.StatusCreated, map[string]any{"id": "report-1"}
	})
	registerFakeRoute(http.MethodGet, repo+`/code-coverage/reports/(.+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		return http.StatusOK, map[string]any{"processing_status": "processing"}
	})
	registerFakeRoute(http.MethodPost, `/graphql`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		query := fakeString(body["query"])
		variables, _ := body["variables"].(map[string]any)
		repository := map[string]any{"nameWithOwner": scenarioRepository, "databaseId": json.Number("1")}
		switch {
		case strings.Contains(query, "WorkQueueEffectTargets"):
			nodes := []any{}
			ids, _ := variables["ids"].([]any)
			for _, id := range ids {
				switch fakeString(id) {
				case "R_1":
					nodes = append(nodes, map[string]any{"__typename": "Repository", "id": "R_1", "nameWithOwner": scenarioRepository, "databaseId": json.Number("1")})
				case "I_7":
					nodes = append(nodes, map[string]any{"__typename": "Issue", "id": "I_7", "databaseId": json.Number("17"), "number": json.Number("7"), "repository": repository})
				default:
					nodes = append(nodes, map[string]any{"__typename": "Issue", "id": id, "databaseId": json.Number("9"), "number": json.Number("9"), "repository": map[string]any{"nameWithOwner": "other/repo", "databaseId": json.Number("2")}})
				}
			}
			return http.StatusOK, map[string]any{"data": map[string]any{"nodes": nodes}}
		case strings.Contains(query, "ClaimAdapterRepository"):
			return http.StatusOK, map[string]any{"data": map[string]any{"repository": map[string]any{"id": "R_1", "nameWithOwner": scenarioRepository}}}
		case strings.Contains(query, "ClaimAdapterEffect"):
			return http.StatusOK, map[string]any{"data": map[string]any{"addThing": map[string]any{"thing": map[string]any{"id": "T_1", "__typename": "Thing", "repository": map[string]any{"nameWithOwner": scenarioRepository}}}}}
		}
		return http.StatusOK, map[string]any{"data": map[string]any{"addComment": map[string]any{"clientMutationId": nil}}}
	})

	scenarios["S14"] = func() scenario {
		fixture := newClaimScenarioFixture(nil)
		open := fixture.handle("open")
		message := map[string]any{"type": "add_comment", "body": "hi"}
		return scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy(), Steps: []scenarioStep{
			fixture.step("claim_authorize", "open", map[string]any{"message": message}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": message}, nil, map[string]string{"claim/finish.jsonl": ""}),
			fixture.step("claim_authorize", "open", map[string]any{"message": message, "require_completion": false}, nil, map[string]string{"claim/finish.jsonl": ""}),
			fixture.step("claim_authorize", "open", map[string]any{"message": message, "effect": true, "resource": map[string]any{"repository": scenarioRepository}}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": message, "effect": true}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": message, "effect": true, "resource": map[string]any{"repository": "other/repo"}}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": map[string]any{"type": "add_comment", "repo": "other/repo"}}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": message, "effect": true, "resource": map[string]any{"repository": scenarioRepository}}, map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": map[string]any{"type": "noop", "claim_handle": "h-foreign"}}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": map[string]any{"type": "noop", "claim_handle": open}}, map[string]string{"GH_AW_WORK_QUEUE_POLICY": mustJSON(claimScenarioPolicy("other"))}, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": message}, map[string]string{"GITHUB_RUN_ATTEMPT": "2"}, nil),
			fixture.step("claim_authorize", "cancelled", map[string]any{"message": message}, nil, nil),
			fixture.step("claim_authorize", "completed", map[string]any{"message": message}, nil, nil),
			fixture.step("claim_authorize", "unbound", map[string]any{"message": message}, nil, nil),
			fixture.step("claim_authorize", "open", map[string]any{"message": message}, nil, map[string]string{"claim/finish.jsonl": "not json\n"}),
		}}
	}
	scenarios["S15"] = func() scenario {
		fixture := newClaimScenarioFixture(nil)
		owner, name := splitRepository(scenarioRepository)
		rest := func(names []string, args []any, method, template string, params map[string]any) map[string]any {
			return map[string]any{"output_type": "add_comment", "call": map[string]any{"names": names, "args": args}, "go": map[string]any{"names": names, "method": method, "template": template, "params": params}}
		}
		comment := map[string]any{"owner": owner, "repo": name, "issue_number": 7, "body": "hello"}
		update := map[string]any{"owner": owner, "repo": name, "issue_number": 7, "title": "T", "state": "closed", "labels": []any{"a"}}
		commentUpdate := map[string]any{"owner": owner, "repo": name, "comment_id": 31, "body": "edited"}
		checkRun := map[string]any{"owner": owner, "repo": name, "name": "check", "head_sha": strings.Repeat("c", 40)}
		foreign := map[string]any{"owner": "other", "repo": "repo", "issue_number": 7, "body": "x"}
		read := map[string]any{"owner": owner, "repo": name, "issue_number": 7}
		ref := "refs/heads/feature/claims/x"
		resources := []any{map[string]any{"repository": scenarioRepository, "host": "github.com", "repository_id": "1", "path": "a.txt", "ref": ref}, map[string]any{"repository": scenarioRepository, "host": "github.com", "repository_id": "1", "path": "b.txt", "ref": ref}}
		treeOps := []any{"rest.git.createTree"}
		tree := func(paths ...string) map[string]any {
			entries := []any{}
			for _, path := range paths {
				entries = append(entries, map[string]any{"path": path, "mode": "100644", "type": "blob", "sha": strings.Repeat("b", 40)})
			}
			return map[string]any{"owner": owner, "repo": name, "tree": entries}
		}
		withResources := func(options map[string]any) map[string]any {
			options["resources"], options["operations"] = resources, treeOps
			return options
		}
		graph := func(query string, variables map[string]any) map[string]any {
			return map[string]any{"output_type": "add_comment", "graphql": map[string]any{"query": query, "variables": variables}}
		}
		return scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy(), Steps: []scenarioStep{
			fixture.step("claim_effect", "open", rest([]string{"rest", "issues", "createComment"}, []any{comment}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", comment), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "issues", "update"}, []any{update}, "PATCH", "/repos/{owner}/{repo}/issues/{issue_number}", update), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "issues", "updateComment"}, []any{commentUpdate}, "PATCH", "/repos/{owner}/{repo}/issues/comments/{comment_id}", commentUpdate), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "checks", "create"}, []any{checkRun}, "POST", "/repos/{owner}/{repo}/check-runs", checkRun), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"request"}, []any{"POST /repos/{owner}/{repo}/issues/{issue_number}/comments", comment}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", comment), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "issues", "createComment"}, []any{foreign}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", foreign), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "issues", "get"}, []any{read}, "GET", "/repos/{owner}/{repo}/issues/{issue_number}", read), nil, nil),
			fixture.step("claim_effect", "open", withResources(rest([]string{"rest", "git", "createTree"}, []any{tree("a.txt", "b.txt")}, "POST", "/repos/{owner}/{repo}/git/trees", tree("a.txt", "b.txt"))), nil, nil),
			fixture.step("claim_effect", "open", withResources(rest([]string{"rest", "git", "createTree"}, []any{tree("a.txt", "c.txt")}, "POST", "/repos/{owner}/{repo}/git/trees", tree("a.txt", "c.txt"))), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "git", "createTree"}, []any{tree("a.txt")}, "POST", "/repos/{owner}/{repo}/git/trees", tree("a.txt")), nil, nil),
			fixture.step("claim_effect", "open", graph("mutation($id: ID!) { addComment(input: {subjectId: $id, body: \"x\"}) { clientMutationId } }", map[string]any{"id": "I_7"}), nil, nil),
			fixture.step("claim_effect", "open", graph("mutation($id: ID!) { addComment(input: {subjectId: $id, body: \"x\"}) { clientMutationId } }", map[string]any{"id": "I_9"}), nil, nil),
			fixture.step("claim_effect", "open", graph("mutation { addComment(input: {subjectId: \"I_7\"}) { clientMutationId } }", map[string]any{}), nil, nil),
			fixture.step("claim_effect", "open", graph("mutation($r: String!) { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: $r, branchName: \"main\"}, fileChanges: {additions: [{path: \"a.txt\", contents: \"eA==\"}]}, expectedHeadOid: \"abc\"}) { commit { oid } } }", map[string]any{"r": scenarioRepository}), nil, nil),
			fixture.step("claim_effect", "open", rest([]string{"rest", "issues", "createComment"}, []any{comment}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", comment), map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}, nil),
		}}
	}
	scenarios["S16"] = func() scenario {
		fixture := newClaimScenarioFixture(nil)
		handle := fixture.handle("open")
		var assignment map[string]any
		claimMust(json.Unmarshal([]byte(fixture.assignments["open"]), &assignment))
		identity, err := ClaimIdentityOf(handle, assignment)
		claimMust(err)
		namespace := ClaimNamespace(identity)
		restAdapter := map[string]any{"mode": "prepared", "effect-type": "github_rest", "target-repo": scenarioRepository, "field-map": map[string]any{"issue_number": "issue", "body": "text"}, "request": map[string]any{"method": "POST", "route": "/repos/{owner}/{repo}/issues/{issue_number}/comments", "permission": "issues"}}
		graphAdapter := map[string]any{"mode": "prepared", "effect-type": "github_graphql", "target-repo": scenarioRepository, "field-map": map[string]any{"body": "text"}, "graphql": map[string]any{"mutation": "addThing", "input-type": "AddThingInput", "response-field": "thing", "resource-type": "Thing", "repository-field": "repository.nameWithOwner", "repository-input": "repositoryId", "permission": "issues"}}
		memoryAdapter := map[string]any{"mode": "script", "effect-type": "git_tree", "target-repo": scenarioRepository, "field-map": map[string]any{"files": "files"}, "git-tree": map[string]any{"orphan-memory-path": "memory.json", "branch-prefix": "memory/claims-test"}}
		coverageFile := "coverage/claims/" + namespace + "/lcov.info"
		assetSource := "/tmp/chart.png"
		assetFile := "assets/claims/" + namespace + "/" + sha256Text(assetSource) + ".png"
		return scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy(), Steps: []scenarioStep{
			fixture.step("effect_execute", "open", map[string]any{"kind": "github_rest", "output_type": "custom_comment", "adapter": restAdapter, "message": map[string]any{"type": "github_rest", "issue_number": "7", "body": "from adapter"}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "github_rest", "adapter": restAdapter, "message": map[string]any{"type": "github_rest", "issue_number": "../x", "body": "x"}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "github_rest", "adapter": restAdapter, "message": map[string]any{"type": "github_rest", "issue_number": "7", "body": "x"}}, map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "github_graphql", "output_type": "custom_thing", "adapter": graphAdapter, "message": map[string]any{"type": "github_graphql", "body": "thing"}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "git_tree", "output_type": "persist_memory", "adapter": memoryAdapter, "message": map[string]any{"type": "git_tree", "files": []any{map[string]any{"path": "memory.json", "content": "{\"notes\":[]}\n"}}}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "git_tree", "adapter": memoryAdapter, "message": map[string]any{"type": "git_tree", "files": []any{map[string]any{"path": "other.json", "content": "{}"}}}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "sarif", "output_type": "create_code_scanning_alert", "config": map[string]any{"target-ref": "refs/heads/main", "workflow_filename": "scan"}, "message": map[string]any{"type": "create_code_scanning_alert", "file": "src/a.go", "line": 3, "severity": "info", "message": "finding <x> & y"}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "sarif", "config": map[string]any{"target-ref": "refs/heads/main"}, "message": map[string]any{"type": "create_code_scanning_alert", "file": "../a.go", "line": 3, "severity": "info", "message": "m"}}, nil, nil),
			fixture.step("effect_execute", "open", map[string]any{"kind": "code_coverage", "output_type": "upload_code_coverage", "config": map[string]any{"target-ref": "refs/heads/main", "coverage-dir": "$DIR/coverage"}, "message": map[string]any{"type": "upload_code_coverage", "file": "lcov.info", "language": "go", "label": "unit"}}, nil, map[string]string{coverageFile: "TN:\nend_of_record\n"}),
			fixture.step("effect_execute", "open", map[string]any{"kind": "upload_asset", "output_type": "upload_asset", "config": map[string]any{"assets-dir": "$DIR/assets"}, "message": map[string]any{"type": "upload_asset", "path": assetSource}}, map[string]string{"GH_AW_WORKFLOW_ID": "scenario"}, map[string]string{assetFile: "PNGDATA"}),
			fixture.step("effect_execute", "open", map[string]any{"kind": "upload_asset", "config": map[string]any{"assets-dir": "$DIR/assets"}, "message": map[string]any{"type": "upload_asset", "path": "/tmp/chart.gif"}}, nil, nil),
		}}
	}
}

func mustJSON(value any) string {
	data, err := json.Marshal(value)
	claimMust(err)
	return string(data)
}

// claimDirOptions substitutes the step directory for $DIR in step options.
func claimDirOptions(rt *Runtime, options map[string]any) map[string]any {
	data, _ := json.Marshal(options)
	dir, _ := json.Marshal(filepath.Dir(rt.Getenv("RUNNER_TEMP")))
	var substituted map[string]any
	claimMust(json.Unmarshal([]byte(strings.ReplaceAll(string(data), "$DIR", strings.Trim(string(dir), `"`))), &substituted))
	return substituted
}
