package workqueue

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Differential Claim plane (D4): assignment and message normalization, the
// snapshot Claim context, REST route repositories, GraphQL mutation arguments,
// effects-file lines, effect targets, git push targets, memory snapshots and
// adapter validation.

// claimJSON decodes a JSON literal into a generic value with exact numbers.
func claimJSON(t *testing.T, text string) any {
	t.Helper()
	var value any
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&value), text)
	return value
}

const (
	claimTestAssignment = `{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{"task":"x"},"result_refs":[]}]}`
	claimTestInbound    = `{"inputs":{"work_queue_assignment":"{\"version\":6,\"dispatch_id\":\"d1\"}"}}`
)

func claimTestSnapshot(role, worker, log string) string {
	return `{"version":6,"sha":"abc","transactionLog":` + jsonInt0(log) + `,"origin":{},"role":"` + role + `","worker":` + worker + `}`
}

func jsonInt0(text string) string {
	data, _ := json.Marshal(text)
	return string(data)
}

// claimCase is one table case: a label and its oracle input.
type claimCase struct {
	label string
	input map[string]any
}

// runClaimCases compares fn over cases with the oracle op.
func runClaimCases(t *testing.T, op string, cases []claimCase, fn func(input map[string]any) (any, error)) {
	t.Helper()
	labels := make([]string, len(cases))
	inputs := make([]map[string]any, len(cases))
	actual := make([]string, len(cases))
	for index, entry := range cases {
		labels[index], inputs[index] = entry.label, entry.input
		// Round-trip through JSON: the oracle sees exactly this value.
		data, err := json.Marshal(entry.input)
		require.NoError(t, err)
		decoded := claimJSON(t, string(data)).(map[string]any)
		value, err := fn(decoded)
		actual[index] = oracleResult(t, value, err)
	}
	requireOracle(t, labels, oracleBatch(t, op, "cases", inputs), actual)
}

// claimTestEnv is a case environment: only the listed variables are set.
func claimTestEnv(input map[string]any) map[string]string {
	env := map[string]string{}
	if values, ok := input["env"].(map[string]any); ok {
		for key, value := range values {
			env[key] = value.(string)
		}
	}
	return env
}

func TestDifferentialClaimNormalization(t *testing.T) {
	assignment := claimJSON(t, claimTestAssignment)
	t.Run("normalizeAssignment", func(t *testing.T) {
		values := []string{
			claimTestAssignment,
			`null`, `{"claims":[]}`, `{"dispatch_id":"d1","claims":[{},{}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[]}],"extra":1}`,
			`{"claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[]}]}`,
			`{"dispatch_id":"","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":[],"result_refs":[]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":{}}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[],"other":1}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[],"continuation":{}}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[],"steering":{}}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":5,"claim_id":"c1","work_id":"w1","work":{},"result_refs":[]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[{"work_id":"a","result_commit_id":"r","descriptor":[]}]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[{"work_id":"a","result_commit_id":"r"}]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[{"work_id":"a","result_commit_id":"r","descriptor":{}}]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{},"result_refs":[{"work_id":"a","result_commit_id":"r","descriptor":[]},{"work_id":"a","result_commit_id":"s","descriptor":[]}]}]}`,
			`{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{"big":"` + strings.Repeat("x", 70000) + `"},"result_refs":[]}]}`,
		}
		cases := []claimCase{}
		for _, value := range values {
			cases = append(cases, claimCase{label: value[:min(len(value), 80)], input: map[string]any{"value": claimJSON(t, value)}})
		}
		runClaimCases(t, "normalizeAssignment", cases, func(input map[string]any) (any, error) { return NormalizeAssignment(input["value"]) })
	})
	t.Run("normalizeClaimScope", func(t *testing.T) {
		messages := []string{
			`{"type":"noop"}`, `{"type":"noop","claim_handle":"h1"}`, `{"type":"noop","claim_handle":"h2"}`, `{"type":"noop","claim_handle":7}`,
			`{"type":"noop","claim_id":"c1","work_id":"w1"}`, `{"type":"noop","claim_id":"c2"}`, `{"type":"noop","work_id":{}}`,
			`{"type":"noop","run_id":"1"}`, `{"type":"approve_workflow_run","run_id":"1"}`, `{"type":"noop","authorized":true}`,
			`{"type":"noop","assignment":{}}`, `{"type":"noop","work_queue_claim":"x"}`, `{"type":"noop","run_attempt":1}`, `[]`, `"text"`,
		}
		cases := []claimCase{}
		for _, message := range messages {
			cases = append(cases, claimCase{label: message, input: map[string]any{"message": claimJSON(t, message), "assignment": assignment}})
		}
		cases = append(cases, claimCase{label: "invalid assignment", input: map[string]any{"message": map[string]any{}, "assignment": map[string]any{}}})
		runClaimCases(t, "normalizeClaimScope", cases, func(input map[string]any) (any, error) {
			return NormalizeClaimScope(input["message"], input["assignment"])
		})
	})
	worker := claimTestSnapshot("worker", claimTestAssignment, "")
	enabled := map[string]any{"GH_AW_WORK_QUEUE_ENABLED": "true"}
	contextCases := []claimCase{
		{"disabled", map[string]any{"snapshot": worker}},
		{"worker", map[string]any{"env": enabled, "snapshot": worker, "event": claimJSON(t, claimTestInbound)}},
		{"worker without event", map[string]any{"env": enabled, "snapshot": worker}},
		{"worker foreign dispatch", map[string]any{"env": enabled, "snapshot": worker, "event": claimJSON(t, `{"inputs":{"work_queue_assignment":"{\"version\":6,\"dispatch_id\":\"d2\"}"}}`)}},
		{"worker without inbound", map[string]any{"env": enabled, "snapshot": worker, "event": map[string]any{}}},
		{"missing snapshot", map[string]any{"env": enabled}},
		{"missing observer snapshot", map[string]any{"env": map[string]any{"GH_AW_WORK_QUEUE_ENABLED": "true", "GH_AW_WORK_QUEUE_ROLE": "observer"}}},
		{"invalid role", map[string]any{"env": map[string]any{"GH_AW_WORK_QUEUE_ENABLED": "true", "GH_AW_WORK_QUEUE_ROLE": "admin"}, "snapshot": worker}},
		{"role conflict", map[string]any{"env": map[string]any{"GH_AW_WORK_QUEUE_ENABLED": "true", "GH_AW_WORK_QUEUE_ROLE": "dispatcher"}, "snapshot": worker}},
		{"dispatcher", map[string]any{"env": enabled, "snapshot": `{"version":6,"sha":null,"transactionLog":"","origin":{},"role":"dispatcher","worker":null}`}},
		{"dispatcher with worker", map[string]any{"env": enabled, "snapshot": claimTestSnapshot("dispatcher", claimTestAssignment, "")}},
		{"observer snapshot", map[string]any{"env": enabled, "snapshot": claimTestSnapshot("observer", "null", "")}},
		{"observer configured", map[string]any{"env": map[string]any{"GH_AW_WORK_QUEUE_ENABLED": "true", "GH_AW_WORK_QUEUE_ROLE": "observer"}, "snapshot": claimTestSnapshot("observer", "null", "")}},
		{"settled worker", map[string]any{"env": enabled, "snapshot": claimTestSnapshot("worker", "null", ""), "event": claimJSON(t, claimTestInbound)}},
		{"visible ids", map[string]any{"env": enabled, "snapshot": `{"version":6,"sha":null,"transactionLog":"","origin":{},"role":"dispatcher","worker":null,"visible_work_ids":["a","b"]}`}},
		{"invalid visible id", map[string]any{"env": enabled, "snapshot": `{"version":6,"sha":null,"transactionLog":"","origin":{},"role":"dispatcher","worker":null,"visible_work_ids":[""]}`}},
		{"version 5", map[string]any{"env": enabled, "snapshot": `{"version":5,"sha":null,"transactionLog":"","origin":{},"role":"dispatcher","worker":null}`}},
		{"unknown field", map[string]any{"env": enabled, "snapshot": `{"version":6,"sha":null,"transactionLog":"","origin":{},"role":"dispatcher","worker":null,"x":1}`}},
		{"malformed", map[string]any{"env": enabled, "snapshot": `{`}},
	}
	t.Run("claimContext", func(t *testing.T) {
		runClaimCases(t, "claimContext", contextCases, func(input map[string]any) (any, error) {
			scope, err := readClaimTestScope(t, input)
			if err != nil {
				return nil, err
			}
			result, err := claimContextResult(scope)
			if err != nil {
				return nil, err
			}
			return remarshalCanonical(t, result), nil
		})
	})
	t.Run("normalizeRuntimeMessage", func(t *testing.T) {
		cases := []claimCase{}
		for _, message := range []string{`{"type":"noop"}`, `{"type":"missing_tool","claim_handle":"h1"}`, `{"type":"add_comment","claim_handle":"h2"}`, `{"type":"work_queue_submit"}`} {
			for _, base := range contextCases {
				input := map[string]any{"message": claimJSON(t, message)}
				maps.Copy(input, base.input)
				cases = append(cases, claimCase{label: base.label + " " + message, input: input})
			}
		}
		observer := map[string]any{"GH_AW_WORK_QUEUE_ENABLED": "true", "GH_AW_WORK_QUEUE_ROLE": "observer"}
		for _, message := range []string{`{"type":"work_queue_submit"}`, `{"type":"noop"}`} {
			cases = append(cases, claimCase{label: "observer without snapshot " + message, input: map[string]any{"env": observer, "message": claimJSON(t, message)}})
		}
		runClaimCases(t, "normalizeRuntimeMessage", cases, func(input map[string]any) (any, error) {
			scope, err := readClaimTestScope(t, input)
			if err != nil {
				return nil, err
			}
			env := claimTestEnv(input)
			return NormalizeRuntimeMessage(input["message"], scope, "", queueEnabled(env), env["GH_AW_WORK_QUEUE_ROLE"])
		})
	})
}

// readClaimTestScope reads the Claim context of a case (snapshot text, event).
func readClaimTestScope(t *testing.T, input map[string]any) (*ClaimScope, error) {
	t.Helper()
	env := claimTestEnv(input)
	if snapshot, ok := input["snapshot"].(string); ok {
		path := filepath.Join(t.TempDir(), "snapshot.json")
		require.NoError(t, os.WriteFile(path, []byte(snapshot), 0o644))
		env["GH_AW_WORK_QUEUE_SNAPSHOT"] = path
	} else {
		env["GH_AW_WORK_QUEUE_SNAPSHOT"] = filepath.Join(t.TempDir(), "absent.json")
	}
	event, present := input["event"].(map[string]any)
	return ReadClaimScopeContext(&Runtime{Env: env}, event, present)
}

// remarshalCanonical converts a typed result to its generic JSON form.
func remarshalCanonical(t *testing.T, value any) any {
	t.Helper()
	data, err := CanonicalValue(value)
	require.NoError(t, err)
	return claimJSON(t, string(data))
}

func TestDifferentialClaimEffects(t *testing.T) {
	ghes := map[string]any{"GITHUB_SERVER_URL": "https://ghe.example.com", "GITHUB_API_URL": "https://ghe.example.com/api/v3"}
	t.Run("repositoryFromRoute", func(t *testing.T) {
		routes := []struct {
			route  string
			params string
			env    map[string]any
		}{
			{"/repos/o/r/issues", `{}`, nil},
			{"POST /repos/o/r/issues/1/comments", `{}`, nil},
			{"https://api.github.com/repos/o/r/pulls", `{}`, nil},
			{"https://evil.example/repos/o/r", `{}`, nil},
			{"/repos/{owner}/{repo}/issues", `{"owner":"a","repo":"b"}`, nil},
			{"/repos/{owner}/{repo}/issues", `{"owner":"a"}`, nil},
			{"/user/repos", `{"owner":"a","repo":"b"}`, nil},
			{"", `{"owner":"a","repo":"b"}`, nil},
			{"/repos/o%2Fx/r", `{}`, nil},
			{"/repos/o/r%ZZ", `{}`, nil},
			{"https://ghe.example.com/api/v3/repos/o/r/issues", `{}`, ghes},
			{"/api/v3/repos/o/r/issues", `{}`, ghes},
			{"/repos/o/r?x=1", `{}`, nil},
		}
		cases := []claimCase{}
		for _, entry := range routes {
			cases = append(cases, claimCase{label: entry.route, input: map[string]any{"env": entry.env, "route": entry.route, "params": claimJSON(t, entry.params)}})
		}
		runClaimCases(t, "repositoryFromRoute", cases, func(input map[string]any) (any, error) {
			return RepositoryFromRoute(claimTestEnv(input), input["route"].(string), input["params"].(map[string]any))
		})
	})
	t.Run("mutationArguments", func(t *testing.T) {
		queries := []struct{ query, variables string }{
			{`mutation { addComment(input:{subjectId:$id, body:"hi"}) { clientMutationId } }`, `{"id":"I_1"}`},
			{`mutation M($input: AddCommentInput!) { addComment(input: $input) { commentEdge { node { id } } } }`, `{"input":{"subjectId":"I_1","body":"x"}}`},
			{`mutation { a: closeIssue(input:{issueId:$i}) { issue { id } } reopen: reopenIssue(input:{issueId:$j}) { clientMutationId } }`, `{"i":"I_1","j":"I_2"}`},
			{`mutation { addComment(input:{subjectId:"I_1"}) { clientMutationId } }`, `{}`},
			{`mutation { createCommitOnBranch(input:{branch:{repositoryNameWithOwner:"o/r"}}) { commit { oid } } }`, `{}`},
			{`mutation { x(input:{a:[1, 2.5, -3e2, true, null, ENUM]}) { y } }`, `{}`},
			{`mutation { x(input:$missing) { y } }`, `{}`},
			{`mutation { x(a:1, a:2) { y } }`, `{}`},
			{`query { viewer { login } }`, `{}`},
			{`mutation { }`, `{}`},
			{`mutation { x(input:"""block""") { y } }`, `{}`},
			{`mutation { x @skip(if:true) }`, `{}`},
			{`mutation # comment
 { x(input:{a:"\u0041\n"}) { y } }`, `{}`},
			{`mutation { x { y } } extra`, `{}`},
			{`mutation { x(input:{a:{b:{c:{d:{e:{f:{g:{h:{i:{j:{k:{l:{m:{n:{o:{p:{q:{r:1}}}}}}}}}}}}}}}}}}) { y } }`, `{}`},
			{`mutation { x(input:{a:1) { y } }`, `{}`},
		}
		cases := []claimCase{}
		for _, entry := range queries {
			cases = append(cases, claimCase{label: entry.query, input: map[string]any{"query": entry.query, "variables": claimJSON(t, entry.variables)}})
		}
		runClaimCases(t, "mutationArguments", cases, func(input map[string]any) (any, error) {
			return MutationArguments(input["query"].(string), input["variables"].(map[string]any))
		})
	})
	t.Run("effectLine", func(t *testing.T) {
		effects := []string{
			`{"claim_handle":"h1","kind":"issue","repository":"o/r","number":5,"id":7,"outcome":"succeeded"}`,
			`{"claim_handle":"h1","kind":"git_ref","output_type":"git_tree","repository":"o/r","id":"abc","claim_ref":"refs/heads/x","claim_ref_prefix":"x"}`,
			`{"claim_handle":"h1","kind":"issue","repository":"o/r","claim_ref":"refs/heads/x","commit":"c","status":"unverified"}`,
			`{"claim_handle":"h1","kind":"graphql","repository":null,"output_type":null}`,
			`{"claim_handle":"h1","kind":"issue","number":0,"id":""}`,
			`{"kind":"issue"}`,
			`{"claim_handle":"h1"}`,
		}
		cases := []claimCase{}
		for _, effect := range effects {
			cases = append(cases, claimCase{label: effect, input: map[string]any{"effect": claimJSON(t, effect)}})
		}
		runClaimCases(t, "effectLine", cases, func(input map[string]any) (any, error) {
			line, err := EffectLine(input["effect"].(map[string]any))
			if err != nil {
				return nil, err
			}
			data, err := CanonicalValue(line)
			return string(data), err
		})
	})
	t.Run("graphEffectIdentity", func(t *testing.T) {
		cases := []claimCase{{"identity", map[string]any{"query": "mutation { x }", "variables": map[string]any{"a": 1}, "response": map[string]any{"x": map[string]any{"id": "N"}}}}}
		runClaimCases(t, "graphEffectIdentity", cases, func(input map[string]any) (any, error) {
			return graphEffectIdentity(input["query"].(string), input["variables"], input["response"])
		})
	})
	resources := []struct {
		resource string
		env      map[string]any
	}{
		{`{"repository":"o/r"}`, nil},
		{`{"repository":"o/r","kind":"issue","number":"5","host":"github.com","repository_id":"1","resource_id":"2","comment_id":"3","run_id":"4","ref":"refs/heads/x","path":"a/b.txt"}`, nil},
		{`{"repository":"o"}`, nil},
		{`{"repository":5}`, nil},
		{`[]`, nil},
		{`{"repository":"o/r","other":"x"}`, nil},
		{`{"repository":"o/r","number":5}`, nil},
		{`{"repository":"o/r","number":"05"}`, nil},
		{`{"repository":"o/r","ref":""}`, nil},
		{`{"repository":"o/r","ref":"a\u0001"}`, nil},
		{`{"repository":"o/r","host":"ghe.example.com"}`, nil},
		{`{"repository":"o/r","host":"ghe.example.com"}`, ghes},
		{`{"repository":"o/r","host":"github.com"}`, map[string]any{"GITHUB_SERVER_URL": "http://github.com"}},
		{`{"repository":"o/r","kind":"comment"}`, nil},
		{`{"repository":"o/r","path":"/a"}`, nil},
		{`{"repository":"o/r","path":"a/../b"}`, nil},
		{`{"repository":"o/r","path":"a\\b"}`, nil},
		{`{"repository":"o/r","path":"a//b"}`, nil},
	}
	t.Run("validateEffectResource", func(t *testing.T) {
		cases := []claimCase{}
		for _, entry := range resources {
			cases = append(cases, claimCase{label: entry.resource, input: map[string]any{"env": entry.env, "resource": claimJSON(t, entry.resource)}})
		}
		runClaimCases(t, "validateEffectResource", cases, func(input map[string]any) (any, error) {
			return ValidateEffectResource(claimTestEnv(input), input["resource"])
		})
	})
	t.Run("canonicalResourceTarget", func(t *testing.T) {
		targets := []string{
			`{"repository":"o/r","kind":"issue","id":7,"number":5,"url":"https://x"}`,
			`{"repository":"o/r","kind":"comment","id":"9"}`,
			`{"repository":"o/r","kind":"release","id":3,"resource_id":"4"}`,
			`{"repository":"o/r","kind":"git_ref","target_run_id":12}`,
			`{"repository":"o/r","kind":"unknown"}`,
			`{"repository":"o/r","kind":"widget"}`,
			`{"repository":"o/r","branch":"x"}`,
			`{"repository":"o/r","number":0}`,
			`{"repository":"o/r","number":1.5}`,
			`{"repository":"o/r","kind":"issue","id":"0"}`,
			`null`,
		}
		cases := []claimCase{}
		for _, target := range targets {
			cases = append(cases, claimCase{label: target, input: map[string]any{"resource": claimJSON(t, target)}})
		}
		runClaimCases(t, "canonicalResourceTarget", cases, func(input map[string]any) (any, error) {
			return CanonicalResourceTarget(claimTestEnv(input), input["resource"])
		})
	})
	t.Run("gitPushRepository", func(t *testing.T) {
		remotes := []struct {
			url string
			env map[string]any
		}{
			{"https://github.com/o/r.git", nil},
			{"https://x-access-token:t@github.com/o/r", nil},
			{"ssh://git@github.com/o/r.git", nil},
			{"git@github.com:o/r.git", nil},
			{"github.com:o/r", nil},
			{"https://GitHub.com/o/r", nil},
			{"https://github.com:8443/o/r", nil},
			{"https://github.com:443/o/r", nil},
			{"https://evil.example/o/r", nil},
			{"https://github.com/o", nil},
			{"https://github.com/o/r/extra", nil},
			{"/local/path", nil},
			{"https://ghe.example.com/o/r", ghes},
			{"git@ghe.example.com:o/r.git", ghes},
		}
		cases := []claimCase{}
		for _, entry := range remotes {
			cases = append(cases, claimCase{label: entry.url, input: map[string]any{"env": entry.env, "url": entry.url}})
		}
		runClaimCases(t, "gitPushRepository", cases, func(input map[string]any) (any, error) {
			return GitPushRepository(claimTestEnv(input), input["url"].(string))
		})
	})
}

func TestDifferentialClaimMemoryAndAdapters(t *testing.T) {
	assignment := claimJSON(t, claimTestAssignment)
	schema := `{"type":"object","properties":{"work_id":{"type":"string"},"notes":{"type":"array","items":{"type":"string","maxLength":5},"maxItems":2},"count":{"type":"integer","minimum":0,"maximum":10},"mode":{"type":"string","enum":["a","b"]}},"required":["notes"],"additionalProperties":false}`
	t.Run("prepareMemorySnapshot", func(t *testing.T) {
		config := func(mutate string) any {
			text := `{"max_bytes":1024,"path":"memory/state.json","schema":` + schema + `}`
			if mutate != "" {
				text = mutate
			}
			return claimJSON(t, text)
		}
		cases := []struct{ label, message, config string }{
			{"valid", `{"type":"persist","claim_handle":"h1","memory":{"notes":["a"],"count":3,"mode":"a","work_id":"w1"}}`, ""},
			{"foreign work", `{"type":"persist","memory":{"notes":[],"work_id":"w2"}}`, ""},
			{"missing required", `{"type":"persist","memory":{}}`, ""},
			{"undeclared", `{"type":"persist","memory":{"notes":[],"extra":1}}`, ""},
			{"too long", `{"type":"persist","memory":{"notes":["abcdef"]}}`, ""},
			{"too many", `{"type":"persist","memory":{"notes":["a","b","c"]}}`, ""},
			{"below minimum", `{"type":"persist","memory":{"notes":[],"count":-1}}`, ""},
			{"above maximum", `{"type":"persist","memory":{"notes":[],"count":11}}`, ""},
			{"enum", `{"type":"persist","memory":{"notes":[],"mode":"c"}}`, ""},
			{"wrong type", `{"type":"persist","memory":{"notes":"x"}}`, ""},
			{"no memory", `{"type":"persist"}`, ""},
			{"array memory", `{"type":"persist","memory":[]}`, ""},
			{"foreign handle", `{"type":"persist","claim_handle":"h2","memory":{"notes":[]}}`, ""},
			{"max bytes", `{"type":"persist","memory":{"notes":["abcde","abcde"]}}`, `{"max_bytes":10,"path":"m.json","schema":` + schema + `}`},
			{"absolute path", `{"type":"persist","memory":{"notes":[]}}`, `{"max_bytes":10,"path":"/m.json","schema":` + schema + `}`},
			{"git path", `{"type":"persist","memory":{"notes":[]}}`, `{"max_bytes":10,"path":".GIT/m.json","schema":` + schema + `}`},
			{"unnormalized path", `{"type":"persist","memory":{"notes":[]}}`, `{"max_bytes":10,"path":"a/./m.json","schema":` + schema + `}`},
			{"not json", `{"type":"persist","memory":{"notes":[]}}`, `{"max_bytes":10,"path":"m.txt","schema":` + schema + `}`},
			{"max_bytes range", `{"type":"persist","memory":{"notes":[]}}`, `{"max_bytes":0,"path":"m.json","schema":` + schema + `}`},
			{"config field", `{"type":"persist","memory":{"notes":[]}}`, `{"max_bytes":10,"path":"m.json","schema":` + schema + `,"x":1}`},
			{"schema keyword", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","pattern":"x"}}`},
			{"schema type", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"date"}}`},
			{"root array schema", `{"type":"persist","memory":[]}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"array"}}`},
			{"schema enum", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","enum":[]}}`},
			{"schema enum duplicate", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","enum":["a","a"]}}`},
			{"schema required", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","required":["a","a"]}}`},
			{"schema bounds", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","minItems":-1}}`},
			{"schema description", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","description":1}}`},
			{"schema additional", `{"type":"persist","memory":{}}`, `{"max_bytes":10,"path":"m.json","schema":{"type":"object","additionalProperties":"no"}}`},
		}
		inputs := []claimCase{}
		for _, entry := range cases {
			inputs = append(inputs, claimCase{label: entry.label, input: map[string]any{"message": claimJSON(t, entry.message), "config": config(entry.config), "assignment": assignment}})
		}
		inputs = append(inputs, claimCase{label: "no assignment", input: map[string]any{"message": claimJSON(t, `{"type":"persist","memory":{"notes":[]}}`), "config": config("")}})
		runClaimCases(t, "prepareMemorySnapshot", inputs, func(input map[string]any) (any, error) {
			message, err := json.Marshal(input["message"])
			require.NoError(t, err)
			assignment, hasAssignment := input["assignment"]
			return PrepareMemorySnapshot(claimTestEnv(input), message, input["config"], assignment, hasAssignment)
		})
	})
	t.Run("validateAdapter", func(t *testing.T) {
		adapters := []string{
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"body":"text"}}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"title":"text"}}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"body":"1x"}}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"body":"x"},"expected":{"body":"y"}}`,
			`{"mode":"other","effect-type":"add_comment","target-repo":"o/r"}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o"}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","unknown":1}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","request":{}}`,
			`{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":[]}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body","issue_number":"n"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues/{issue_number}/comments","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues/{issue_number}/comments","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"GET","route":"/repos/{owner}/{repo}/issues","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues","permission":"admin"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/orgs/x","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/a/../b","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"owner":"x"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","request":{"method":"POST","route":"/repos/{owner}/{repo}/issues","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/x{","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"addThing","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repository.nameWithOwner","repository-input":"repositoryId","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"query","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repository.nameWithOwner","repository-input":"repositoryId","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"addThing","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repository.nameWithOwner","repository-input":"owner","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"addThing","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repo.owner","repository-input":"none","permission":"issues"}}`,
			`{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"addThing"}}`,
			`{"mode":"script","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"m.json","branch-prefix":"memory/x"}}`,
			`{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"m.json","branch-prefix":"memory/x"}}`,
			`{"mode":"script","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"m.json","branch-prefix":"bad prefix"}}`,
			`{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files","title":"title"},"git-tree":{"base-revision":"` + strings.Repeat("a", 40) + `","branch-prefix":"code","pull-request":true,"base-branch":"main"}}`,
			`{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"base-revision":"` + strings.Repeat("a", 40) + `","branch-prefix":"code","pull-request":true,"base-branch":"main"}}`,
			`{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"base-revision":"main","branch-prefix":"code"}}`,
			`{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"base-revision":"` + strings.Repeat("a", 40) + `","branch-prefix":"code","pull-request":"yes"}}`,
			`{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"title":"title"},"git-tree":{"base-revision":"` + strings.Repeat("a", 40) + `","branch-prefix":"code"}}`,
		}
		cases := []claimCase{}
		for _, adapter := range adapters {
			cases = append(cases, claimCase{label: adapter[:min(len(adapter), 120)], input: map[string]any{"adapter": claimJSON(t, adapter)}})
		}
		runClaimCases(t, "validateAdapter", cases, func(input map[string]any) (any, error) {
			_, err := ValidateClaimAdapter(input["adapter"])
			return true, err
		})
	})
}

// TestClaimOrderedStringify pins JSON.stringify member order of prepared payloads.
func TestClaimOrderedStringify(t *testing.T) {
	value, err := decodeOrdered([]byte(`{"b":1,"a":{"d":"\u0041\n","c":[true,null]}}`))
	require.NoError(t, err)
	text, err := jsStringify(value)
	require.NoError(t, err)
	//nolint:testifylint // asserts exact key order and bytes; JSONEq would ignore order.
	require.Equal(t, `{"b":1,"a":{"d":"A\n","c":[true,null]}}`, text)
}
