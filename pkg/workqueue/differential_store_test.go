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

// Differential store layer (D4): policy reading, actor context
// and control error classification.

var storeTestPolicy = map[string]any{
	"version": 6, "pending_limit": 64, "issues": false, "effect_scope": testRepository, "workers": []string{"worker"},
	"pools": map[string]any{"default": map[string]any{"concurrency": 2, "max_attempts": 3}},
}

func TestDifferentialStore(t *testing.T) {
	policyData, err := json.Marshal(storeTestPolicy)
	require.NoError(t, err)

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
			raw, err := readPolicyConfig(env)
			configActual[index] = oracleResult(t, raw, err)
			read, err := readPolicyEnv(env)
			envActual[index] = oracleResult(t, read != nil, err)
		}
		requireOracle(t, labels, oracleBatch(t, "readPolicyConfig", "cases", configInputs), configActual)
		requireOracle(t, labels, oracleBatch(t, "readPolicyEnv", "cases", configInputs), envActual)
	})

	t.Run("actorFromContext", func(t *testing.T) {
		base := map[string]string{"GITHUB_REPOSITORY": testRepository, "GITHUB_RUN_ID": "100", "GITHUB_RUN_ATTEMPT": "2", "GITHUB_WORKFLOW_REF": "owner/repo/.github/workflows/dispatcher.lock.yml@refs/heads/main"}
		with := func(changes map[string]string) map[string]string {
			env := map[string]string{}
			maps.Copy(env, base)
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
			actor, err := (&runtime{Env: actorCase.Env}).Actor(actorCase.Role)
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
				graphQL := &graphQLError{}
				for _, kind := range item.GraphQLTypes {
					graphQL.Errors = append(graphQL.Errors, graphQLErrorItem{Type: kind, Message: "x"})
				}
				err = graphQL
			case item.Code != "":
				err = &ProtocolError{Code: item.Code, Message: strings.TrimPrefix(item.Message, item.Code+": ")}
			case item.Transport:
				err = &transportError{Method: http.MethodGet, Path: "/x"}
			case item.Status != 0:
				headers := http.Header{}
				for key, value := range item.Headers {
					headers.Set(key, value)
				}
				err = &httpError{Method: http.MethodGet, Path: "/x", Status: item.Status, Message: item.DataMessage, Headers: headers}
			default:
				err = plainError(item.Message)
			}
			actual[index] = oracleResult(t, controlErrorCode(err), nil)
		}
		requireOracle(t, labels, oracleBatch(t, "queueControlErrorCode", "cases", cases), actual)
	})
}
