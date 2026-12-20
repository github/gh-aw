package workqueue

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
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

// claimAppend appends a commit made at (len(log)+1) seconds.
func claimAppend(t testing.TB, log []protocol.QueueCommit, actor protocol.Actor, kind string, parameters any, operations ...any) []protocol.QueueCommit {
	t.Helper()
	return appendTestCommitAt(t, log, actor, kind, parameters, mustOps(t, operations...), int64(len(log)+1)*1000)
}

// newClaimScenarioFixture builds the fixture; payload extends every Work payload.
func newClaimScenarioFixture(t testing.TB, payload map[string]any) claimScenarioFixture {
	names := []string{"open", "cancelled", "completed", "unbound"}
	works := []any{}
	ids := []string{}
	for _, name := range names {
		content := map[string]any{"task": name}
		maps.Copy(content, payload)
		data, _ := json.Marshal(content)
		work := protocol.WorkDefinition{Kind: "Work", WorkID: protocol.NodeID("graph", name), GraphID: "graph", NodeKey: name, Pool: "default", Priority: 3, WorkerProfile: "worker", Payload: data, DependsOn: []protocol.Dependency{}}
		works, ids = append(works, work), append(ids, work.WorkID)
	}
	log := claimAppend(t, nil, testProducer, "submit", protocol.WorkIDsParameters{WorkIDs: ids}, works...)
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	parameters := protocol.DispatchParameters{Pool: "default", MaxClaims: 16, MaxDispatches: 16, Concurrency: 16, Profiles: testProfiles}
	request, err := protocol.NewRequest("dispatch_next", testDispatcher, parameters)
	require.NoError(t, err)
	decision, err := protocol.PlanDispatch(state, parameters, request.ID)
	require.NoError(t, err)
	claims := []any{}
	for _, operation := range decision.Operations {
		claims = append(claims, operation)
	}
	log = claimAppend(t, log, testDispatcher, "dispatch_next", parameters, claims...)
	state, err = protocol.Replay(log)
	require.NoError(t, err)
	fixture := claimScenarioFixture{assignments: map[string]string{}, runs: map[string]string{}}
	byName := map[string]string{}
	for _, dispatchID := range decision.Dispatches {
		claim := state.OpenClaim(state.Dispatches[dispatchID])
		var task struct {
			Task string `json:"task"`
		}
		require.NoError(t, json.Unmarshal(state.Works[claim.WorkID].Payload, &task))
		byName[task.Task] = dispatchID
	}
	for index, name := range names {
		dispatchID := byName[name]
		runID := strconv.Itoa(100 + index)
		fixture.runs[name] = runID
		actor := testDispatcher
		actor.RunID, actor.RunAttempt = state.Dispatches[dispatchID].ReservedBy.RunID, state.Dispatches[dispatchID].ReservedBy.RunAttempt
		log = claimAppend(t, log, actor, "launch", protocol.DispatchIDParameters{DispatchID: dispatchID}, protocol.DispatchOperation{Kind: "Dispatch", DispatchID: dispatchID, State: "started", RunID: runID, Revision: testRevision})
		current, err := protocol.Replay(log)
		require.NoError(t, err)
		assignment, err := protocol.AssignmentForDispatch(current, dispatchID)
		require.NoError(t, err)
		data, err := json.Marshal(assignment)
		require.NoError(t, err)
		fixture.assignments[name] = string(data)
		if name == "unbound" {
			continue
		}
		worker := testWorker(runID, 1)
		log = claimAppend(t, log, worker, "bind", protocol.DispatchIDParameters{DispatchID: dispatchID}, protocol.BoundOperation{Kind: "Bound", DispatchID: dispatchID, RunID: runID, RunAttempt: 1})
		current, err = protocol.Replay(log)
		require.NoError(t, err)
		claim := current.OpenClaim(current.Dispatches[dispatchID])
		switch name {
		case "cancelled":
			log = claimAppend(t, log, testReconciler, "release", protocol.ReleaseParameters{DispatchID: dispatchID, Reason: "operator"}, protocol.ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: "operator"})
		case "completed":
			log = claimAppend(t, log, worker, "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, protocol.CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: json.RawMessage("[]")})
		}
	}
	data, err := protocol.Serialize(log)
	require.NoError(t, err)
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
func (fixture claimScenarioFixture) step(t testing.TB, entry, name string, options map[string]any, env map[string]string, files map[string]string) scenarioStep {
	var assignment map[string]any
	require.NoError(t, json.Unmarshal([]byte(fixture.assignments[name]), &assignment))
	snapshot, err := json.Marshal(map[string]any{"version": 6, "sha": nil, "transactionLog": fixture.ledger, "origin": map[string]any{}, "role": "worker", "worker": assignment})
	require.NoError(t, err)
	stepEnv := map[string]string{
		"GH_AW_WORK_QUEUE_ENABLED":       "true",
		"GH_AW_WORK_QUEUE_ROLE":          "worker",
		"GH_AW_WORK_QUEUE_SNAPSHOT":      "$DIR/claim/snapshot.json",
		"GH_AW_WORK_QUEUE_FINISH_INTENT": "$DIR/claim/finish.jsonl",
		"GH_AW_WORK_QUEUE_EFFECTS":       "$DIR/claim/effects.jsonl",
		"GITHUB_RUN_ID":                  fixture.runs[name],
	}
	maps.Copy(stepEnv, env)
	handle := assignment["claims"].([]any)[0].(map[string]any)["handle"].(string)
	stepFiles := map[string]string{
		"claim/snapshot.json": string(snapshot),
		"claim/finish.jsonl":  `{"version":6,"claim_handle":"` + handle + `","outcome":"completed"}` + "\n",
		"claim/effects.jsonl": "",
	}
	maps.Copy(stepFiles, files)
	inbound, _ := json.Marshal(map[string]any{"version": 6, "dispatch_id": assignment["dispatch_id"]})
	return scenarioStep{Entry: entry, Now: 50000, Options: options, Env: stepEnv, Files: stepFiles, Event: map[string]any{"inputs": map[string]any{"work_queue_assignment": string(inbound)}}}
}

// handle is the Claim handle of the named Dispatch.
func (fixture claimScenarioFixture) handle(t testing.TB, name string) string {
	var assignment protocol.Assignment
	require.NoError(t, json.Unmarshal([]byte(fixture.assignments[name]), &assignment))
	return assignment.Claims[0].Handle
}

// claimScenarioFailure is a Claim library failure as both sides report it.
func claimScenarioFailure(err error) map[string]any {
	result := map[string]any{"ok": false, "code": nil, "message": err.Error()}
	if code := protocol.ErrorCode(err); code != "" {
		result["code"] = code
	}
	if status := httpStatus(err); status != 0 {
		result["message"] = fmt.Sprintf("HTTP %d", status)
	}
	var denied *claimDeniedError
	if ok := asClaimDenied(err, &denied); ok {
		result["state"], result["suppressed"] = denied.State, denied.Suppressed
	}
	return result
}

func asClaimDenied(err error, target **claimDeniedError) bool {
	return errors.As(err, target)
}

// runClaimScenario runs fn in the snapshot Claim's execution, publishing output
// "result" and appending the recorded effects.
func runClaimScenario(ctx context.Context, rt *runtime, step scenarioStep, fn func(x *claimExecution) map[string]any) error {
	payload, present, err := runEventPayload(rt)
	if err != nil {
		return err
	}
	scope, err := readClaimScopeContext(rt, payload, present)
	if err != nil {
		return err
	}
	client, err := rt.GitHub(tokenQueue)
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
	data, err := protocol.CanonicalValue(result)
	if err != nil {
		return err
	}
	if err := rt.SetOutput("result", string(data)); err != nil {
		return err
	}
	_, err = appendClaimEffects(x.effectRecords(), effectsFilePath(rt.Env))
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
	scenarioEntries["claim_authorize"] = func(ctx context.Context, rt *runtime, step scenarioStep) error {
		options, err := claimDirOptions(rt, step.Options)
		if err != nil {
			return err
		}
		step.Options = options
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
	scenarioEntries["claim_effect"] = func(ctx context.Context, rt *runtime, step scenarioStep) error {
		options, err := claimDirOptions(rt, step.Options)
		if err != nil {
			return err
		}
		step.Options = options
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
	scenarioEntries["effect_execute"] = func(ctx context.Context, rt *runtime, step scenarioStep) error {
		options, err := claimDirOptions(rt, step.Options)
		if err != nil {
			return err
		}
		step.Options = options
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
		maps.Copy(data, f.object("issues", number))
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
		maps.Copy(copied, params)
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

	scenarios["S14"] = func(t testing.TB) scenario {
		fixture := newClaimScenarioFixture(t, nil)
		open := fixture.handle(t, "open")
		message := map[string]any{"type": "add_comment", "body": "hi"}
		return scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy(), Steps: []scenarioStep{
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message}, nil, map[string]string{"claim/finish.jsonl": ""}),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message, "require_completion": false}, nil, map[string]string{"claim/finish.jsonl": ""}),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message, "effect": true, "resource": map[string]any{"repository": scenarioRepository}}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message, "effect": true}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message, "effect": true, "resource": map[string]any{"repository": "other/repo"}}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": map[string]any{"type": "add_comment", "repo": "other/repo"}}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message, "effect": true, "resource": map[string]any{"repository": scenarioRepository}}, map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": map[string]any{"type": "noop", "claim_handle": "h-foreign"}}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": map[string]any{"type": "noop", "claim_handle": open}}, map[string]string{"GH_AW_WORK_QUEUE_POLICY": mustJSON(t, claimScenarioPolicy("other"))}, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message}, map[string]string{"GITHUB_RUN_ATTEMPT": "2"}, nil),
			fixture.step(t, "claim_authorize", "cancelled", map[string]any{"message": message}, nil, nil),
			fixture.step(t, "claim_authorize", "completed", map[string]any{"message": message}, nil, nil),
			fixture.step(t, "claim_authorize", "unbound", map[string]any{"message": message}, nil, nil),
			fixture.step(t, "claim_authorize", "open", map[string]any{"message": message}, nil, map[string]string{"claim/finish.jsonl": "not json\n"}),
		}}
	}
	scenarios["S15"] = func(t testing.TB) scenario {
		fixture := newClaimScenarioFixture(t, nil)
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
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "issues", "createComment"}, []any{comment}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", comment), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "issues", "update"}, []any{update}, "PATCH", "/repos/{owner}/{repo}/issues/{issue_number}", update), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "issues", "updateComment"}, []any{commentUpdate}, "PATCH", "/repos/{owner}/{repo}/issues/comments/{comment_id}", commentUpdate), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "checks", "create"}, []any{checkRun}, "POST", "/repos/{owner}/{repo}/check-runs", checkRun), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"request"}, []any{"POST /repos/{owner}/{repo}/issues/{issue_number}/comments", comment}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", comment), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "issues", "createComment"}, []any{foreign}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", foreign), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "issues", "get"}, []any{read}, "GET", "/repos/{owner}/{repo}/issues/{issue_number}", read), nil, nil),
			fixture.step(t, "claim_effect", "open", withResources(rest([]string{"rest", "git", "createTree"}, []any{tree("a.txt", "b.txt")}, "POST", "/repos/{owner}/{repo}/git/trees", tree("a.txt", "b.txt"))), nil, nil),
			fixture.step(t, "claim_effect", "open", withResources(rest([]string{"rest", "git", "createTree"}, []any{tree("a.txt", "c.txt")}, "POST", "/repos/{owner}/{repo}/git/trees", tree("a.txt", "c.txt"))), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "git", "createTree"}, []any{tree("a.txt")}, "POST", "/repos/{owner}/{repo}/git/trees", tree("a.txt")), nil, nil),
			fixture.step(t, "claim_effect", "open", graph("mutation($id: ID!) { addComment(input: {subjectId: $id, body: \"x\"}) { clientMutationId } }", map[string]any{"id": "I_7"}), nil, nil),
			fixture.step(t, "claim_effect", "open", graph("mutation($id: ID!) { addComment(input: {subjectId: $id, body: \"x\"}) { clientMutationId } }", map[string]any{"id": "I_9"}), nil, nil),
			fixture.step(t, "claim_effect", "open", graph("mutation { addComment(input: {subjectId: \"I_7\"}) { clientMutationId } }", map[string]any{}), nil, nil),
			fixture.step(t, "claim_effect", "open", graph("mutation($r: String!) { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: $r, branchName: \"main\"}, fileChanges: {additions: [{path: \"a.txt\", contents: \"eA==\"}]}, expectedHeadOid: \"abc\"}) { commit { oid } } }", map[string]any{"r": scenarioRepository}), nil, nil),
			fixture.step(t, "claim_effect", "open", rest([]string{"rest", "issues", "createComment"}, []any{comment}, "POST", "/repos/{owner}/{repo}/issues/{issue_number}/comments", comment), map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}, nil),
		}}
	}
	scenarios["S16"] = func(t testing.TB) scenario {
		fixture := newClaimScenarioFixture(t, nil)
		handle := fixture.handle(t, "open")
		var assignment map[string]any
		require.NoError(t, json.Unmarshal([]byte(fixture.assignments["open"]), &assignment))
		identity, err := claimIdentityOf(handle, assignment)
		require.NoError(t, err)
		namespace := claimNamespace(identity)
		restAdapter := map[string]any{"mode": "prepared", "effect-type": "github_rest", "target-repo": scenarioRepository, "field-map": map[string]any{"issue_number": "issue", "body": "text"}, "request": map[string]any{"method": "POST", "route": "/repos/{owner}/{repo}/issues/{issue_number}/comments", "permission": "issues"}}
		graphAdapter := map[string]any{"mode": "prepared", "effect-type": "github_graphql", "target-repo": scenarioRepository, "field-map": map[string]any{"body": "text"}, "graphql": map[string]any{"mutation": "addThing", "input-type": "AddThingInput", "response-field": "thing", "resource-type": "Thing", "repository-field": "repository.nameWithOwner", "repository-input": "repositoryId", "permission": "issues"}}
		memoryAdapter := map[string]any{"mode": "script", "effect-type": "git_tree", "target-repo": scenarioRepository, "field-map": map[string]any{"files": "files"}, "git-tree": map[string]any{"orphan-memory-path": "memory.json", "branch-prefix": "memory/claims-test"}}
		coverageFile := "coverage/claims/" + namespace + "/lcov.info"
		assetSource := "/tmp/chart.png"
		assetFile := "assets/claims/" + namespace + "/" + protocol.Sha256Text(assetSource) + ".png"
		return scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy(), Steps: []scenarioStep{
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "github_rest", "output_type": "custom_comment", "adapter": restAdapter, "message": map[string]any{"type": "github_rest", "issue_number": "7", "body": "from adapter"}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "github_rest", "adapter": restAdapter, "message": map[string]any{"type": "github_rest", "issue_number": "../x", "body": "x"}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "github_rest", "adapter": restAdapter, "message": map[string]any{"type": "github_rest", "issue_number": "7", "body": "x"}}, map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "github_graphql", "output_type": "custom_thing", "adapter": graphAdapter, "message": map[string]any{"type": "github_graphql", "body": "thing"}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "git_tree", "output_type": "persist_memory", "adapter": memoryAdapter, "message": map[string]any{"type": "git_tree", "files": []any{map[string]any{"path": "memory.json", "content": "{\"notes\":[]}\n"}}}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "git_tree", "adapter": memoryAdapter, "message": map[string]any{"type": "git_tree", "files": []any{map[string]any{"path": "other.json", "content": "{}"}}}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "sarif", "output_type": "create_code_scanning_alert", "config": map[string]any{"target-ref": "refs/heads/main", "workflow_filename": "scan"}, "message": map[string]any{"type": "create_code_scanning_alert", "file": "src/a.go", "line": 3, "severity": "info", "message": "finding <x> & y"}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "sarif", "config": map[string]any{"target-ref": "refs/heads/main"}, "message": map[string]any{"type": "create_code_scanning_alert", "file": "../a.go", "line": 3, "severity": "info", "message": "m"}}, nil, nil),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "code_coverage", "output_type": "upload_code_coverage", "config": map[string]any{"target-ref": "refs/heads/main", "coverage-dir": "$DIR/coverage"}, "message": map[string]any{"type": "upload_code_coverage", "file": "lcov.info", "language": "go", "label": "unit"}}, nil, map[string]string{coverageFile: "TN:\nend_of_record\n"}),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "upload_asset", "output_type": "upload_asset", "config": map[string]any{"assets-dir": "$DIR/assets"}, "message": map[string]any{"type": "upload_asset", "path": assetSource}}, map[string]string{"GH_AW_WORKFLOW_ID": "scenario"}, map[string]string{assetFile: "PNGDATA"}),
			fixture.step(t, "effect_execute", "open", map[string]any{"kind": "upload_asset", "config": map[string]any{"assets-dir": "$DIR/assets"}, "message": map[string]any{"type": "upload_asset", "path": "/tmp/chart.gif"}}, nil, nil),
		}}
	}
}

func mustJSON(t testing.TB, value any) string {
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}

// claimDirOptions substitutes the step directory for $DIR in step options.
func claimDirOptions(rt *runtime, options map[string]any) (map[string]any, error) {
	data, _ := json.Marshal(options)
	dir, _ := json.Marshal(filepath.Dir(rt.Getenv("RUNNER_TEMP")))
	var substituted map[string]any
	err := json.Unmarshal([]byte(strings.ReplaceAll(string(data), "$DIR", strings.Trim(string(dir), `"`))), &substituted)
	return substituted, err
}
