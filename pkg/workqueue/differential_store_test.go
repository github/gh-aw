package workqueue

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Differential store layer (D4): v3/v5 conversion, policy reading, actor
// context and control error classification.

var storeTestPolicy = map[string]any{
	"version": 6, "pending_limit": 64, "issues": false, "effect_scope": testRepository, "workers": []string{"worker"},
	"pools": map[string]any{"default": map[string]any{"concurrency": 2, "max_attempts": 3}},
}

// v3Line builds one v3 commit line extending previous.
func v3Line(id string, previous any, operations ...map[string]any) string {
	data, err := json.Marshal(map[string]any{"version": 3, "id": id, "previous": previous, "operations": operations})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func v3Work(key string, extra map[string]any) map[string]any {
	work := map[string]any{"kind": "Work", "work_id": NodeID("g", key), "graph_id": "g", "node_key": key, "pool": "default", "priority": 3, "worker_profile": "worker", "payload": map[string]any{"task": key}, "depends_on": []any{}}
	for field, value := range extra {
		if value == nil {
			delete(work, field)
		} else {
			work[field] = value
		}
	}
	return work
}

func v3Event(kind, key string, extra map[string]any) map[string]any {
	event := map[string]any{"kind": kind, "work_id": NodeID("g", key)}
	for field, value := range extra {
		event[field] = value
	}
	return event
}

func v3Ledger(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

func v3Cases() map[string]string {
	workEdge := func(key string) []any { return []any{map[string]any{"kind": "work", "work_id": NodeID("g", key)}} }
	genesis := v3Line("c1", nil,
		v3Work("a", nil), v3Work("b", nil), v3Work("c", nil), v3Work("d", map[string]any{"depends_on": workEdge("c")}),
		v3Work("e", map[string]any{"depends_on": workEdge("b")}), v3Work("f", map[string]any{"pool": "other"}),
		v3Work("g", map[string]any{"fairness_key": "k"}), v3Work("h", map[string]any{"expires_at": 5}), v3Work("i", nil),
		v3Work("j", nil), v3Work("k", nil), v3Work("l", nil), v3Work("m", map[string]any{"graph_id": nil}),
		v3Work("n", map[string]any{"depends_on": workEdge("e")}), v3Work("o", map[string]any{"depends_on": workEdge("p")}),
		v3Work("p", nil), v3Work("q", map[string]any{"worker_profile": "unknown"}))
	events := v3Line("c2", "c1",
		v3Event("Claim", "b", nil), v3Event("Claim", "c", nil), v3Event("Completion", "c", nil), v3Event("Result", "c", nil),
		v3Event("WorkPriority", "i", map[string]any{"priority": 5}), v3Event("IssueLink", "j", map[string]any{"resource": map[string]any{"repository": testRepository, "number": 7, "kind": "issue"}}),
		v3Event("Claim", "k", nil), v3Event("ClaimCancellation", "k", nil), v3Event("Claim", "l", nil), v3Event("Completion", "l", map[string]any{"keep_open": true}),
		v3Event("Claim", "p", nil), v3Event("Completion", "p", nil), v3Event("DeliveryFailure", "p", nil), map[string]any{"kind": "Unrelated"})
	checkpoint := v3Line("k1", nil, map[string]any{"kind": "Checkpoint", "state": map[string]any{"works": map[string]any{
		"z": map[string]any{"work_id": NodeID("g", "z"), "graph_id": "g", "node_key": "z", "pool": "default", "priority": 2, "worker_profile": "worker", "payload": map[string]any{}, "depends_on": []any{}, "state": "available", "position": map[string]any{"commit": 4, "operation": 1}},
		"y": map[string]any{"work_id": NodeID("g", "y"), "graph_id": "g", "node_key": "y", "pool": "default", "priority": 1, "worker_profile": "worker", "payload": map[string]any{}, "depends_on": []any{}, "state": "claimed", "position": map[string]any{"commit": 2, "operation": 0}},
		"x": map[string]any{"work_id": NodeID("g", "x"), "graph_id": "g", "node_key": "x", "pool": "default", "priority": 4, "worker_profile": "worker", "payload": map[string]any{}, "depends_on": []any{}, "state": "available", "position": map[string]any{"commit": 4, "operation": 0}, "barrier": "none"},
	}}})
	return map[string]string{
		"genesis":               v3Ledger(genesis),
		"events":                v3Ledger(genesis, events),
		"checkpoint":            v3Ledger(checkpoint),
		"checkpoint_then_work":  v3Ledger(checkpoint, v3Line("k2", "k1", v3Work("w", nil), v3Event("Claim", "y", nil))),
		"no_pending":            v3Ledger(v3Line("c1", nil, v3Work("a", nil)), v3Line("c2", "c1", v3Event("WorkCancellation", "a", nil))),
		"empty":                 "\n\n",
		"unreadable":            "{not json}\n",
		"not_v3":                `{"version":5,"id":"c1","previous":null,"operations":[]}` + "\n",
		"broken_chain":          v3Ledger(genesis, v3Line("c3", "c9")),
		"genesis_with_previous": v3Ledger(v3Line("c1", "c0")),
		"no_operations":         v3Ledger(`{"version":3,"id":"c1","previous":null}`),
		"late_checkpoint":       v3Ledger(genesis, v3Line("c2", "c1", map[string]any{"kind": "Checkpoint"})),
		"unknown_work":          v3Ledger(genesis, v3Line("c2", "c1", v3Event("Claim", "zz", nil))),
		"work_without_id":       v3Ledger(v3Line("c1", nil, map[string]any{"kind": "Work"})),
		"event_without_id":      v3Ledger(genesis, v3Line("c2", "c1", map[string]any{"kind": "Claim"})),
		"checkpoint_previous":   v3Ledger(v3Line("k1", "k0", map[string]any{"kind": "Checkpoint", "state": map[string]any{"works": map[string]any{}}})),
		"checkpoint_no_works":   v3Ledger(v3Line("k1", nil, map[string]any{"kind": "Checkpoint", "state": map[string]any{}})),
		"checkpoint_bad_record": v3Ledger(v3Line("k1", nil, map[string]any{"kind": "Checkpoint", "state": map[string]any{"works": map[string]any{"a": map[string]any{"state": "available"}}}})),
		"crlf_lines":            strings.ReplaceAll(v3Ledger(genesis), "\n", "\r\n"),
	}
}

// v5Ledger rewrites a v6 log as protocol v5 (v5 checkpoints carry no admitted_at).
func v5Ledger(t *testing.T, log []QueueCommit) string {
	t.Helper()
	data := string(ledgerBytes(t, log))
	data = strings.ReplaceAll(data, `,"version":6}`+"\n", `,"version":5}`+"\n")
	for _, admitted := range []string{`"admitted_at":1,`, `"admitted_at":2,`, `"admitted_at":3,`} {
		data = strings.ReplaceAll(data, admitted, "")
	}
	return data
}

func v5Cases(t *testing.T) map[string]string {
	submitted := testSubmit(t, nil, testWork(t, "a", nil), testWork(t, "b", nil))
	claimed, _ := testDispatchNext(t, submitted, testDispatchParameters(nil))
	cancelled := appendTestCommit(t, submitted, testAdministrator, "cancel_work", map[string]any{"work_ids": []string{testWork(t, "a", nil).WorkID}, "reason": "operator"},
		mustOps(t, map[string]any{"kind": "WorkCancellation", "work_id": testWork(t, "a", nil).WorkID, "reason": "operator"}))
	state, err := Replay(submitted)
	require.NoError(t, err)
	checkpoint, err := CheckpointCommit(state, testReconciler, 2)
	require.NoError(t, err)
	return map[string]string{
		"submitted":  v5Ledger(t, submitted),
		"cancelled":  v5Ledger(t, cancelled),
		"claimed":    v5Ledger(t, claimed),
		"checkpoint": v5Ledger(t, []QueueCommit{checkpoint}),
		"v6":         string(ledgerBytes(t, submitted)),
		"malformed":  "not a ledger",
	}
}

func sortedCaseNames(cases map[string]string) []string {
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestDifferentialStore(t *testing.T) {
	policyData, err := json.Marshal(storeTestPolicy)
	require.NoError(t, err)
	policy, err := ParsePolicyEnv(policyData)
	require.NoError(t, err)

	t.Run("convertV3Contents", func(t *testing.T) {
		cases := v3Cases()
		names := sortedCaseNames(cases)
		inputs := make([]map[string]any, len(names))
		actual := make([]string, len(names))
		for index, name := range names {
			inputs[index] = map[string]any{"contents": cases[name], "actor": testAdministrator, "policy": storeTestPolicy, "at": 1234}
			warnings := []string{}
			conversion, err := ConvertV3Contents(cases[name], testAdministrator, &policy, func(message string) { warnings = append(warnings, message) }, 1234)
			actual[index] = oracleResult(t, map[string]any{"content": string(conversion.Content), "commits": len(conversion.Commits), "warnings": warnings}, err)
		}
		requireOracle(t, names, oracleBatch(t, "convertV3Contents", "cases", inputs), actual)
	})

	t.Run("convertV5Contents", func(t *testing.T) {
		cases := v5Cases(t)
		names := sortedCaseNames(cases)
		inputs := make([]map[string]any, len(names))
		actual := make([]string, len(names))
		for index, name := range names {
			inputs[index] = map[string]any{"contents": cases[name], "actor": testAdministrator, "at": 5000}
			content, err := ConvertV5Contents([]byte(cases[name]), testAdministrator, 5000)
			actual[index] = oracleResult(t, string(content), err)
		}
		requireOracle(t, names, oracleBatch(t, "convertV5Contents", "cases", inputs), actual)
	})

	t.Run("validatePolicyEnv", func(t *testing.T) {
		valid := string(policyData)
		replace := func(old, replacement string) string { return strings.Replace(valid, old, replacement, 1) }
		texts := []string{
			valid,
			`[]`, `"x"`, `{"version":5}`, `{"version":"6"}`,
			replace(`"version":6`, `"version":6,"extra":1`),
			replace(`"pending_limit":64`, `"pending_limit":0`), replace(`"pending_limit":64`, `"pending_limit":4097`), replace(`"pending_limit":64`, `"pending_limit":1.5`),
			replace(`"version":6`, `"version":6,"prune_claim_branches":"yes"`), replace(`"version":6`, `"version":6,"prune_claim_branches":true`),
			replace(`"issues":false`, `"issues":true`), replace(`"issues":false`, `"issues":{"label":"q"}`),
			replace(`"issues":false`, `"issues":{"label":"q","title_prefix":"[q] "}`), replace(`"issues":false`, `"issues":{"label":"","title_prefix":"[q] "}`),
			replace(`"issues":false`, `"issues":{"label":"`+strings.Repeat("l", 65)+`","title_prefix":"p"}`), replace(`"issues":false`, `"issues":{"label":"q","title_prefix":7}`),
			replace(`"issues":false`, `"issues":{"label":"q","title_prefix":"p","orphaned_after_days":0}`), replace(`"issues":false`, `"issues":{"label":"q","title_prefix":"p","orphaned_after_days":30}`),
			replace(`"effect_scope":"owner/repo"`, `"effect_scope":"owner"`), replace(`"effect_scope":"owner/repo"`, `"effect_scope":""`),
			replace(`"workers":["worker"]`, `"workers":[]`), replace(`"workers":["worker"]`, `"workers":"worker"`), replace(`"workers":["worker"]`, `"workers":["-bad"]`),
			replace(`"workers":["worker"]`, `"workers":["a..b"]`), replace(`"workers":["worker"]`, `"workers":["b","a"]`), replace(`"workers":["worker"]`, `"workers":["a","a"]`),
			replace(`"workers":["worker"]`, `"workers":[1]`), replace(`"workers":["worker"]`, `"workers":["`+strings.Repeat("w", 240)+`"]`),
			replace(`"pools":{"default":{"concurrency":2,"max_attempts":3}}`, `"pools":{}`), replace(`"pools":{"default":{"concurrency":2,"max_attempts":3}}`, `"pools":[]`),
			replace(`"max_attempts":3`, `"max_attempts":17`), replace(`"concurrency":2`, `"concurrency":0`), replace(`"max_attempts":3`, `"max_attempts":3,"mode":"queue"`),
			replace(`"max_attempts":3`, `"max_attempts":3,"mode":"project"`), replace(`"max_attempts":3`, `"max_attempts":3,"deadline":0`), replace(`"max_attempts":3`, `"max_attempts":3,"deadline":60`),
			replace(`"max_attempts":3`, `"max_attempts":3,"other":1`), replace(`"default":{"concurrency":2,"max_attempts":3}`, `"default":5`),
			replace(`"default":{"concurrency":2,"max_attempts":3}`, `"default":{"concurrency":2,"max_attempts":3},"bad\u0001":{"concurrency":2,"max_attempts":3}`),
		}
		inputs := make([]map[string]any, len(texts))
		actual := make([]string, len(texts))
		for index, text := range texts {
			inputs[index] = map[string]any{"text": text}
			err := validatePolicyEnvJSON([]byte(text))
			actual[index] = oracleResult(t, true, err)
		}
		requireOracle(t, texts, oracleBatch(t, "validatePolicyEnv", "cases", inputs), actual)
	})

	t.Run("readPolicyConfig", func(t *testing.T) {
		valid := string(policyData)
		envs := []map[string]string{
			{}, {"GH_AW_WORK_QUEUE_POLICY": valid}, {"GH_AW_WORK_QUEUE_POLICY": ""},
			{"GH_AW_WORK_QUEUE_POLICY_0": "x"}, {"GH_AW_WORK_QUEUE_POLICY": valid, "GH_AW_WORK_QUEUE_POLICY_PARTS": "1", "GH_AW_WORK_QUEUE_POLICY_0": valid},
			{"GH_AW_WORK_QUEUE_POLICY_PARTS": "0"}, {"GH_AW_WORK_QUEUE_POLICY_PARTS": "257"}, {"GH_AW_WORK_QUEUE_POLICY_PARTS": "x"},
			{"GH_AW_WORK_QUEUE_POLICY_PARTS": "2", "GH_AW_WORK_QUEUE_POLICY_0": valid[:10]},
			{"GH_AW_WORK_QUEUE_POLICY_PARTS": "2", "GH_AW_WORK_QUEUE_POLICY_0": valid[:10], "GH_AW_WORK_QUEUE_POLICY_1": valid[10:]},
			{"GH_AW_WORK_QUEUE_POLICY_PARTS": "2", "GH_AW_WORK_QUEUE_POLICY_0": valid[:10], "GH_AW_WORK_QUEUE_POLICY_2": valid[10:]},
			{"GH_AW_WORK_QUEUE_POLICY_PARTS": "1", "GH_AW_WORK_QUEUE_POLICY_0": ""},
			{"GH_AW_WORK_QUEUE_POLICY": "{"}, {"GH_AW_WORK_QUEUE_POLICY": `{"version":6}`},
		}
		labels := make([]string, len(envs))
		configInputs := make([]map[string]any, len(envs))
		configActual := make([]string, len(envs))
		envActual := make([]string, len(envs))
		for index, env := range envs {
			labels[index] = fmt.Sprint(env)
			configInputs[index] = map[string]any{"env": env}
			raw, err := ReadPolicyConfig(env)
			configActual[index] = oracleResult(t, raw, err)
			read, err := ReadPolicyEnv(env)
			envActual[index] = oracleResult(t, read != nil, err)
		}
		requireOracle(t, labels, oracleBatch(t, "readPolicyConfig", "cases", configInputs), configActual)
		requireOracle(t, labels, oracleBatch(t, "readPolicyEnv", "cases", configInputs), envActual)
	})

	t.Run("actorFromContext", func(t *testing.T) {
		base := map[string]string{"GITHUB_REPOSITORY": testRepository, "GITHUB_RUN_ID": "100", "GITHUB_RUN_ATTEMPT": "2", "GITHUB_WORKFLOW_REF": "owner/repo/.github/workflows/dispatcher.lock.yml@refs/heads/main"}
		with := func(changes map[string]string) map[string]string {
			env := map[string]string{}
			for key, value := range base {
				env[key] = value
			}
			for key, value := range changes {
				if value == "<unset>" {
					delete(env, key)
				} else {
					env[key] = value
				}
			}
			return env
		}
		type actorCase struct {
			Env  map[string]string `json:"env"`
			Role string            `json:"role"`
		}
		cases := []actorCase{
			{base, "dispatcher"}, {base, "worker"}, {base, "nobody"},
			{with(map[string]string{"GITHUB_WORKFLOW_REF": "OWNER/REPO/.github/workflows/x.yml@v1"}), "producer"},
			{with(map[string]string{"GITHUB_WORKFLOW_REF": "other/repo/.github/workflows/x.yml@v1"}), "producer"},
			{with(map[string]string{"GITHUB_WORKFLOW_REF": "<unset>"}), "worker"},
			{with(map[string]string{"GITHUB_WORKFLOW_REF": "owner/repo/docs/x.md@v1"}), "producer"},
			{with(map[string]string{"GITHUB_RUN_ID": "<unset>"}), "reconciler"},
			{with(map[string]string{"GITHUB_RUN_ID": "0"}), "reconciler"},
			{with(map[string]string{"GITHUB_RUN_ID": "  42abc"}), "reconciler"},
			{with(map[string]string{"GITHUB_RUN_ATTEMPT": "<unset>"}), "reconciler"},
			{with(map[string]string{"GITHUB_RUN_ATTEMPT": "4097"}), "reconciler"},
			{with(map[string]string{"GITHUB_RUN_ATTEMPT": "3x"}), "reconciler"},
			{with(map[string]string{"GITHUB_REPOSITORY": "owner"}), "observer"},
			{with(map[string]string{"GITHUB_REPOSITORY": "owner/repo/extra"}), "observer"},
			{with(map[string]string{"GITHUB_REPOSITORY": "<unset>"}), "observer"},
		}
		labels := make([]string, len(cases))
		actual := make([]string, len(cases))
		for index, actorCase := range cases {
			labels[index] = fmt.Sprint(actorCase)
			actor, err := (&Runtime{Env: actorCase.Env}).Actor(actorCase.Role)
			actual[index] = oracleResult(t, actor, err)
		}
		requireOracle(t, labels, oracleBatch(t, "actorFromContext", "cases", cases), actual)
	})

	t.Run("queueControlErrorCode", func(t *testing.T) {
		type description struct {
			Code         string            `json:"code,omitempty"`
			Message      string            `json:"message,omitempty"`
			Status       int               `json:"status,omitempty"`
			Headers      map[string]string `json:"headers,omitempty"`
			DataMessage  string            `json:"data_message,omitempty"`
			Transport    bool              `json:"transport,omitempty"`
			GraphQLTypes []string          `json:"graphql_types,omitempty"`
		}
		cases := []description{{Message: "boom"}, {Message: "work_missing"}, {Transport: true},
			{GraphQLTypes: []string{"NOT_FOUND", "RATE_LIMITED"}}, {GraphQLTypes: []string{"FORBIDDEN"}}}
		for _, code := range slices.Sorted(maps.Keys(controlErrorExplanations)) {
			cases = append(cases, description{Code: code, Message: code + ": x"})
		}
		cases = append(cases, description{Code: "git_transport_failed", Message: "git_transport_failed: x"})
		for _, status := range []int{400, 401, 403, 404, 408, 409, 422, 429, 500, 502, 599, 600} {
			cases = append(cases, description{Status: status, DataMessage: "x"})
		}
		for _, headers := range []map[string]string{{"x-ratelimit-remaining": "0"}, {"x-ratelimit-remaining": "00"}, {"x-ratelimit-remaining": "5"}, {"retry-after": "30"}, {"retry-after": "soon"}} {
			cases = append(cases, description{Status: 403, Headers: headers})
		}
		for _, message := range []string{"API rate limit exceeded for installation", "You have exceeded a secondary rate limit", "You have triggered an abuse detection mechanism", "Resource not accessible by integration"} {
			cases = append(cases, description{Status: 403, DataMessage: message}, description{Status: 403, DataMessage: message, Headers: map[string]string{"x-ratelimit-remaining": "0"}})
		}
		for _, message := range []string{"No ref found for: main", "Unexpected inputs provided: [\"x\"]", "Workflow does not have 'workflow_dispatch' trigger", "Validation Failed", strings.Repeat("No ref found for:", 500)} {
			cases = append(cases, description{Status: 422, DataMessage: message})
		}
		labels := make([]string, len(cases))
		actual := make([]string, len(cases))
		for index, item := range cases {
			labels[index] = fmt.Sprintf("%+v", item)
			var err error
			switch {
			case len(item.GraphQLTypes) > 0:
				graphQL := &GraphQLError{}
				for _, kind := range item.GraphQLTypes {
					graphQL.Errors = append(graphQL.Errors, GraphQLErrorItem{Type: kind, Message: "x"})
				}
				err = graphQL
			case item.Code != "":
				err = &ProtocolError{Code: item.Code, Message: strings.TrimPrefix(item.Message, item.Code+": ")}
			case item.Transport:
				err = &TransportError{Method: http.MethodGet, Path: "/x"}
			case item.Status != 0:
				headers := http.Header{}
				for key, value := range item.Headers {
					headers.Set(key, value)
				}
				err = &HTTPError{Method: http.MethodGet, Path: "/x", Status: item.Status, Message: item.DataMessage, Headers: headers}
			default:
				err = plainError(item.Message)
			}
			actual[index] = oracleResult(t, ControlErrorCode(err), nil)
		}
		requireOracle(t, labels, oracleBatch(t, "queueControlErrorCode", "cases", cases), actual)
	})
}
