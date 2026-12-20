package workqueue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Differential control plane (D4): staged intents, control receipts, producer
// backoff, dependency predicates and keys, garbage collection and launch
// provenance against work_queue_{intents,control_receipts,backoff,
// dependency_resolver,scheduler,native}.cjs.

// controlInputs decodes JSON case literals with JavaScript number semantics.
func controlInputs(t *testing.T, texts []string) []any {
	t.Helper()
	inputs := make([]any, len(texts))
	for index, text := range texts {
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		require.NoError(t, decoder.Decode(&inputs[index]), text)
	}
	return inputs
}

// requireControlOp compares compute over every case with the oracle.
func requireControlOp(t *testing.T, op string, texts []string, compute func(t *testing.T, input object) (any, error)) {
	t.Helper()
	inputs := controlInputs(t, texts)
	actual := make([]string, len(inputs))
	for index, input := range inputs {
		record, _ := input.(object)
		value, err := compute(t, record)
		actual[index] = strings.ReplaceAll(oracleResult(t, value, err), "DEBUG=workqueue:*", "DEBUG=work-queue:*")
	}
	requireOracle(t, texts, readGolden(t, op, "cases", len(inputs)), actual)
}

// withControlFile runs fn on a temporary file holding content (absent when nil).
func withControlFile(t *testing.T, content any, fn func(path string) (any, error)) (any, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "work-queue.jsonl")
	if text, ok := content.(string); ok {
		require.NoError(t, os.WriteFile(path, []byte(text), 0o644))
	}
	return fn(path)
}

const controlTestPolicy = `{"version":6,"pending_limit":8,"issues":false,"effect_scope":"owner/repo","workers":["alpha","worker"],"pools":{"default":{"concurrency":2,"max_attempts":3},"timed":{"concurrency":1,"max_attempts":2,"deadline":60}}}`

func controlPolicy(t *testing.T, value any) (*PolicyEnv, error) {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return readPolicyEnv(map[string]string{"GH_AW_WORK_QUEUE_POLICY": string(data)})
}

func TestDifferentialControlIntents(t *testing.T) {
	t.Run("normalizeSubmitParameters", func(t *testing.T) {
		nodes := func(values ...string) string {
			return `{"policy":` + controlTestPolicy + `,"parameters":{"nodes":[` + strings.Join(values, ",") + `]}}`
		}
		many := make([]string, 257)
		for index := range many {
			many[index] = fmt.Sprintf(`{"payload":{"n":%d}}`, index)
		}
		blockers := make([]string, protocol.Predecessors+1)
		for index := range blockers {
			blockers[index] = fmt.Sprintf(`"b%d"`, index)
		}
		cases := []string{
			nodes(`{"payload":{"task":"one"}}`),
			nodes(`{"payload":{"task":"one"},"graph_id":"g","node_key":"a","priority":1,"worker_profile":"worker"}`),
			nodes(`{"payload":{"task":"one"},"priority":null,"depends_on":null}`),
			nodes(`{"payload":{"task":"one"},"subject":null,"tracker":null,"replacement_of":null}`),
			nodes(`{"payload":{"task":"one"},"pool":"timed"}`),
			nodes(`{"payload":{"task":"one"},"pool":"missing"}`),
			nodes(`{"payload":{"task":"one"},"worker_profile":"stranger"}`),
			nodes(`{"payload":{"task":"one"},"graph_id":"g","node_key":"a","work_id":"wrong"}`),
			nodes(`{"payload":{"task":"one"},"graph_id":"g","node_key":"a","work_id":"` + protocol.NodeID("g", "a") + `"}`),
			nodes(`{"payload":[1]}`),
			nodes(`{"task":"one"}`),
			nodes(`{"payload":{},"extra":true}`),
			nodes(`{"payload":{},"graph_id":7}`),
			nodes(`{"payload":{},"node_key":""}`),
			nodes(`{"payload":{},"depends_on":[{"kind":"work","work_id":"w"}],"subject":{"kind":"issue"}}`),
			nodes(`{"payload":{"a":1}}`, `{"payload":{"b":2},"node_key":"b"}`),
			nodes(),
			nodes(many...),
			`{"policy":` + controlTestPolicy + `,"parameters":{"nodes":{}}}`,
			`{"policy":` + controlTestPolicy + `,"parameters":{"nodes":[],"extra":1}}`,
			`{"policy":` + controlTestPolicy + `,"parameters":[]}`,
			`{"policy":` + controlTestPolicy + `,"parameters":null}`,
			nodes(`{"payload":{"task":"one"},"blocked_by":["w1","w2"]}`),
			nodes(`{"payload":{},"depends_on":[{"kind":"work","work_id":"w"}],"blocked_by":["x"]}`),
			nodes(`{"payload":{"task":"one"},"blocked_by":null}`),
			nodes(`{"payload":{"task":"one"},"blocked_by":[]}`),
			nodes(`{"payload":{},"blocked_by":"w1"}`),
			nodes(`{"payload":{},"blocked_by":[7]}`),
			nodes(`{"payload":{},"blocked_by":[""]}`),
			nodes(`{"payload":{},"blocked_by":[` + strings.Join(blockers, ",") + `]}`),
			nodes(`{"payload":{},"depends_on":{},"blocked_by":["x"]}`),
		}
		requireControlOp(t, "normalizeSubmitParameters", cases, func(t *testing.T, input object) (any, error) {
			policy, err := controlPolicy(t, input["policy"])
			require.NoError(t, err)
			return normalizeSubmitParameters(input["parameters"], policy)
		})
	})

	t.Run("normalizeDispatchParameters", func(t *testing.T) {
		cases := []string{
			`{"parameters":{"pool":"default","max_claims":2,"max_dispatches":1}}`,
			`{"parameters":{"pool":"default","max_claims":256,"max_dispatches":256}}`,
			`{"parameters":{"pool":"default","max_claims":0,"max_dispatches":1}}`,
			`{"parameters":{"pool":"default","max_claims":257,"max_dispatches":1}}`,
			`{"parameters":{"pool":"default","max_claims":"2","max_dispatches":1}}`,
			`{"parameters":{"pool":"","max_claims":1,"max_dispatches":1}}`,
			`{"parameters":{"pool":3,"max_claims":1,"max_dispatches":1}}`,
			`{"parameters":{"pool":"default","max_claims":1}}`,
			`{"parameters":{"pool":"default","max_claims":1,"max_dispatches":1,"concurrency":2}}`,
			`{"parameters":[]}`,
			`{"parameters":"default"}`,
		}
		requireControlOp(t, "normalizeDispatchParameters", cases, func(t *testing.T, input object) (any, error) {
			return normalizeDispatchParameters(input["parameters"])
		})
	})

	submit := `{"version":6,"intent_id":"intent:a","kind":"submit","parameters":{"nodes":[{"payload":{"a":1}}]}}`
	dispatch := `{"version":6,"intent_id":"intent:b","kind":"dispatch_next","parameters":{"pool":"default","max_claims":1,"max_dispatches":1},"claim_handle":"h"}`
	manyIntents := strings.Repeat(dispatch+"\n", 257)
	quoted := func(text string) string {
		data, _ := json.Marshal(text)
		return string(data)
	}

	t.Run("readIntents", func(t *testing.T) {
		contents := []string{
			"", "\n \n", submit, submit + "\n" + dispatch + "\n", submit + "\r\n" + submit + "\n",
			submit + "\n" + strings.Replace(submit, `"a":1`, `"a":2`, 1) + "\n" + submit,
			"{not json\n" + dispatch,
			strings.Replace(submit, `"version":6`, `"version":5`, 1),
			strings.Replace(submit, `"version":6`, `"version":6.0`, 1),
			strings.Replace(submit, `"submit"`, `"cancel"`, 1),
			strings.Replace(dispatch, `"claim_handle":"h"`, `"claim_handle":""`, 1),
			strings.Replace(submit, `"intent_id":"intent:a",`, "", 1),
			strings.Replace(submit, `"kind"`, `"extra":1,"kind"`, 1),
			`[1,2]`, `"text"`, `{"intent_id":"x"}` + "\n" + `{"intent_id":"x"}`,
			manyIntents,
		}
		cases := []string{`{"content":null}`}
		for _, content := range contents {
			cases = append(cases, `{"content":`+quoted(content)+`}`)
		}
		requireControlOp(t, "readIntents", cases, func(t *testing.T, input object) (any, error) {
			return withControlFile(t, input["content"], func(path string) (any, error) {
				batch, err := readStagedIntentBatch(path)
				if err != nil {
					return nil, err
				}
				return object{"intents": batch.Intents, "errors": batch.Errors}, nil
			})
		})
	})

	t.Run("readFinishIntents", func(t *testing.T) {
		completed := `{"version":6,"claim_handle":"h1","outcome":"completed"}`
		contents := []string{
			"", completed, completed + "\n" + completed + "\n",
			completed + "\n" + `{"version":6,"claim_handle":"h2","outcome":"failed"}`,
			completed + "\n" + `{"version":6,"claim_handle":"h1","outcome":"failed"}`,
			`{"version":6,"claim_handle":"h1","outcome":"done"}`,
			`{"version":5,"claim_handle":"h1","outcome":"failed"}`,
			`{"version":6,"claim_handle":"","outcome":"failed"}`,
			`{"version":6,"claim_handle":"h1","outcome":"failed","extra":1}`,
			"not json", strings.Repeat(completed+"\n", 257),
		}
		cases := []string{`{"content":null}`}
		for _, content := range contents {
			cases = append(cases, `{"content":`+quoted(content)+`}`)
		}
		requireControlOp(t, "readFinishIntents", cases, func(t *testing.T, input object) (any, error) {
			return withControlFile(t, input["content"], func(path string) (any, error) {
				intents, err := readFinishIntents(path)
				if err != nil {
					return nil, err
				}
				pairs := []any{}
				for _, intent := range intents {
					pairs = append(pairs, []any{intent.ClaimHandle, intent.Outcome})
				}
				return pairs, nil
			})
		})
	})

	t.Run("stagePlanIntents", func(t *testing.T) {
		plan := `{"version":1,"nodes":[{"payload":{"task":"a"},"node_key":"a"},{"payload":{"task":"b"},"node_key":"b","depends_on":[{"kind":"work","work_id":"w"}]}]}`
		id, err := planSubmitIntentID(controlInputs(t, []string{`{"nodes":` + plan[strings.Index(plan, "["):len(plan)-1] + `}`})[0])
		require.NoError(t, err)
		staged := `{"intent_id":"` + id + `","kind":"submit","parameters":{"nodes":[{"node_key":"a","payload":{"task":"a"}},{"depends_on":[{"kind":"work","work_id":"w"}],"node_key":"b","payload":{"task":"b"}}]},"version":6}` + "\n"
		cases := []string{
			`{"existing":null,"plan":` + plan + `}`,
			`{"existing":` + quoted(staged) + `,"plan":` + plan + `}`,
			`{"existing":` + quoted(submit+"\n") + `,"plan":` + plan + `}`,
			`{"existing":` + quoted(staged+submit+"\n") + `,"plan":` + plan + `}`,
			`{"existing":` + quoted("garbage\n") + `,"plan":` + plan + `}`,
			`{"existing":null,"plan":{"version":2,"nodes":[{"payload":{}}]}}`,
			`{"existing":null,"plan":{"version":1,"nodes":[]}}`,
			`{"existing":null,"plan":{"version":1,"nodes":[{"payload":{},"pool":""}]}}`,
			`{"existing":null,"plan":{"version":1,"nodes":[{"task":"x"}]}}`,
			`{"existing":null,"plan":null}`,
		}
		requireControlOp(t, "stagePlanIntents", cases, func(t *testing.T, input object) (any, error) {
			return withControlFile(t, input["existing"], func(path string) (any, error) {
				intents, err := stagePlanIntents(path, input["plan"])
				if err != nil {
					return nil, err
				}
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				return object{"intents": intents, "file": string(data)}, nil
			})
		})
	})
}

func TestDifferentialControlReceipts(t *testing.T) {
	cases := []string{
		`{"receipts":[],"remaining":1}`,
		`{"receipts":[{"intent_id":"i1","request_id":"r1","commit_id":"c1","status":"committed"}],"remaining":0}`,
		`{"receipts":[{"status":"blocked","reason":"work_queue_dispatcher_intents_missing"}],"remaining":1}`,
		`{"receipts":[{"intent_id":"i1","status":"blocked","reason":"work_queue_pending_limit"},{"intent_id":"i2","status":"blocked","reason":"queue_control_authority_or_publication_failed"}],"remaining":2}`,
		`{"receipts":[{"intent_id":"i3","request_id":"r3","status":"committed","dispatches":2,"launches":[{"dispatch_id":"d1","state":"started"},{"dispatch_id":"d2","state":"launch_failed","reason":"http_5xx"}]}],"remaining":0}`,
		`{"receipts":[{"request_id":"r4","status":"committed","dispatches":0,"launches":[]},{"intent_id":"i5","status":"blocked","reason":"staged_queue_intents_invalid"}],"remaining":4}`,
	}
	requireControlOp(t, "controlResult", cases, func(t *testing.T, input object) (any, error) {
		var receipts []controlReceipt
		require.NoError(t, protocol.DecodeInto(input["receipts"], &receipts))
		remaining, err := protocol.Integer(input["remaining"], 0, 4096, "remaining")
		require.NoError(t, err)
		return newControlResult(receipts, int(remaining)), nil
	})
}

func TestDifferentialControlBackoff(t *testing.T) {
	t.Run("backoffLevel", func(t *testing.T) {
		cases := []string{}
		for _, config := range []string{`{"size":4,"schedules":["0 */2 * * *"]}`, `{"size":4,"step":2,"schedules":["0 */2 * * *","0 */4 * * *","0 0 * * *"]}`, `{"size":1,"step":1,"schedules":["0 0 * * *","0 0 */2 * *"]}`} {
			for _, pending := range []int{0, 1, 3, 4, 5, 6, 8, 40} {
				cases = append(cases, fmt.Sprintf(`{"pending":%d,"config":%s}`, pending, config))
			}
		}
		requireControlOp(t, "backoffLevel", cases, func(t *testing.T, input object) (any, error) {
			var config BackoffConfig
			require.NoError(t, protocol.DecodeInto(input["config"], &config))
			pending, err := protocol.Integer(input["pending"], 0, 1<<20, "pending")
			require.NoError(t, err)
			return backoffLevel(int(pending), config), nil
		})
	})

	t.Run("parseBackoffConfig", func(t *testing.T) {
		raws := []string{
			"", "x", "[]", `{"size":4,"schedules":["0 */2 * * *"]}`, `{"size":4,"step":3,"schedules":["0 */2 * * *","5 1/3 * 2 *"]}`,
			`{"schedules":["0 0 * * *"]}`, `{"size":0,"schedules":["0 0 * * *"]}`, `{"size":4097,"schedules":["0 0 * * *"]}`, `{"size":"4","schedules":["0 0 * * *"]}`,
			`{"size":4,"step":0,"schedules":["0 0 * * *"]}`, `{"size":4,"schedules":[]}`, `{"size":4,"schedules":"0 0 * * *"}`,
			`{"size":4,"schedules":["0 0 * *"]}`, `{"size":4,"schedules":["0 0 * * 1"]}`, `{"size":4,"schedules":["1-5 0 * * *"]}`,
			`{"size":4,"schedules":[` + strings.TrimSuffix(strings.Repeat(`"0 0 * * *",`, 17), ",") + `]}`,
			`{"size":4,"schedules":["0 0 * * *"],"extra":true}`,
		}
		cases := []string{}
		for _, raw := range raws {
			data, _ := json.Marshal(raw)
			cases = append(cases, `{"raw":`+string(data)+`}`)
		}
		requireControlOp(t, "parseBackoffConfig", cases, func(t *testing.T, input object) (any, error) {
			return parseBackoffConfig(input["raw"].(string))
		})
	})

	t.Run("cronFiresWithin", func(t *testing.T) {
		hour := int64(3600000)
		day := 24 * hour
		base := int64(1767225600000) // 2026-01-01T00:00:00Z
		windows := [][2]int64{{base, base + hour}, {base - 1, base}, {base, base + 59999}, {base + 1, base + 2*hour}, {base, base + 3*day}, {base, base + 40*day}, {base, base + 400*day}, {base + day, base}, {-day, 0}}
		crons := []string{"0 */2 * * *", "30 1 * * *", "0 0 */2 * *", "15 3 1 2 *", "0 0 29 2 *", "*/7 */5 * * *", "59 23 31 12 *"}
		cases := []string{}
		for _, cron := range crons {
			for _, window := range windows {
				cases = append(cases, fmt.Sprintf(`{"cron":%q,"after":%d,"until":%d}`, cron, window[0], window[1]))
			}
		}
		for _, cron := range []string{"* * * *", "0 0 * * 1", "60 0 * * *", "0 24 * * *", "0 0 0 * *", "0 0 * 13 *", "0 0 * 0 *", "*/0 0 * * *", "1-5 0 * * *", "0 0 * * * *", "99999999999999999999 0 * * *", "0/99999999999999999999 0 * * *"} {
			cases = append(cases, fmt.Sprintf(`{"cron":%q,"after":%d,"until":%d}`, cron, base, base+day))
		}
		requireControlOp(t, "cronFiresWithin", cases, func(t *testing.T, input object) (any, error) {
			after, _ := input["after"].(json.Number).Float64()
			until, _ := input["until"].(json.Number).Float64()
			return cronFiresWithin(input["cron"].(string), after, until)
		})
	})
}

func TestDifferentialControlDependencies(t *testing.T) {
	t.Run("dependencyPredicate", func(t *testing.T) {
		issue := func(condition, data string) string {
			return `{"resource":{"kind":"issue","condition":"` + condition + `"},"data":` + data + `}`
		}
		pull := func(data string) string {
			return `{"resource":{"kind":"pull_request","condition":"merged"},"data":` + data + `}`
		}
		sha := strings.Repeat("a", 40)
		cases := []string{
			issue("completed", `{"state":"open"}`), issue("completed", `{"state":"closed","state_reason":"completed"}`),
			issue("completed", `{"state":"closed","state_reason":"not_planned"}`), issue("closed", `{"state":"closed","state_reason":null}`),
			issue("closed", `{"state":"closed","state_reason":"not_planned"}`), issue("completed", `{"state":"closed","state_reason":"duplicate"}`),
			issue("completed", `{"state":"closed"}`), issue("completed", `{"state":"locked"}`), issue("completed", `{"state":"open","pull_request":null}`),
			pull(`{"merged":true,"merge_commit_sha":"` + sha + `"}`), pull(`{"merged":true,"merge_commit_sha":"` + strings.Repeat("A", 40) + `"}`),
			pull(`{"merged":true}`), pull(`{"merged":false,"state":"closed"}`), pull(`{"merged":false,"state":"open"}`),
			pull(`{"merged":false,"state":"draft"}`), pull(`{"merged":"true","state":"closed"}`), pull(`{"state":"open"}`),
		}
		requireControlOp(t, "dependencyPredicate", cases, func(t *testing.T, input object) (any, error) {
			resource, _ := input["resource"].(object)
			data, _ := input["data"].(object)
			return dependencyPredicate(resource, data)
		})
	})

	t.Run("dependencyKey", func(t *testing.T) {
		cases := []string{
			`{"resource":{"kind":"issue","host":"github.com","repository":"Owner/Repo","number":"5","condition":"completed"}}`,
			`{"resource":{"kind":"issue","host":"github.com","repository":"owner/repo","number":5,"condition":"completed"}}`,
			`{"resource":{"kind":"pull_request","host":"github.com","repository":"owner/repo","repository_id":"1","resource_id":"77","number":"9","condition":"merged"}}`,
			`{"resource":{"kind":"issue","host":"github.com","repository_id":12,"resource_id":13,"condition":"approved"}}`,
			`{"resource":{"kind":"issue","host":"github.com","repository_id":"0","resource_id":"13","condition":"approved"}}`,
			`{"resource":{"kind":"issue","repository_id":"1","resource_id":"13","condition":"approved"}}`,
			`{"resource":{"kind":"issue","host":"github.com","repository":"owner/repo","number":"05","condition":"completed"}}`,
			`{"resource":{"kind":"issue","host":"github.com","number":"5","condition":"completed"}}`,
			`{"resource":{"kind":"issue","host":"github.com","repository":null,"number":"5","condition":"completed"}}`,
			`{"resource":{"kind":"issue","host":"github.com","repository":7,"number":"5","condition":"completed"}}`,
			`{"resource":{"kind":"issue","repository":"owner/repo","number":"5","condition":"completed"}}`,
		}
		requireControlOp(t, "dependencyKey", cases, func(t *testing.T, input object) (any, error) {
			resource, _ := input["resource"].(object)
			return dependencyKey(resource)
		})
	})

	t.Run("dependencyScope", func(t *testing.T) {
		scopes := `[{"host":"github.com","repository":"Owner/Repo"},{"host":"github.com","repository":"other/lib"}]`
		resource := func(fields string) string { return `{"scopes":` + scopes + `,"resource":{` + fields + `}}` }
		cases := []string{
			resource(`"kind":"issue","host":"github.com","repository":"owner/repo","number":"5","condition":"completed"`),
			resource(`"kind":"pull_request","host":"github.com","repository":"OTHER/lib","number":5,"condition":"merged"`),
			resource(`"kind":"issue","host":"github.com","repository":"elsewhere/repo","number":"5","condition":"closed"`),
			resource(`"kind":"issue","host":"ghe.example","repository":"owner/repo","number":"5","condition":"approved"`),
			resource(`"kind":"discussion","host":"github.com","repository":"owner/repo","number":"5","condition":"completed"`),
			resource(`"kind":"issue","host":"GitHub.com","repository":"owner/repo","number":"5","condition":"completed"`),
			resource(`"kind":"issue","host":"github.com","repository":"owner","number":"5","condition":"completed"`),
			resource(`"kind":"issue","host":"github.com","repository":["owner/repo"],"number":"5","condition":"completed"`),
			resource(`"kind":"issue","host":"github.com","repository":"owner/repo","number":"0","condition":"completed"`),
			resource(`"kind":"issue","host":"github.com","repository":"owner/repo","number":"5","condition":"merged"`),
			resource(`"kind":"pull_request","host":"github.com","repository":"owner/repo","number":"5","condition":"completed"`),
			resource(`"kind":"issue","host":7,"repository":"owner/repo","number":"5","condition":"completed"`),
		}
		requireControlOp(t, "dependencyScope", cases, func(t *testing.T, input object) (any, error) {
			var scopes []dependencyScope
			require.NoError(t, protocol.DecodeInto(input["scopes"], &scopes))
			resource, _ := input["resource"].(object)
			return (&dependencyResolver{scopes: scopes}).allowedScope(resource)
		})
	})

	t.Run("credentialBindings", func(t *testing.T) {
		entries := make([]string, 65)
		for index := range entries {
			entries[index] = fmt.Sprintf(`"o/r%d":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_%d"`, index, index)
		}
		raws := []string{
			"", "{}", "x", "[]", "null", `{` + strings.Join(entries, ",") + `}`, `{` + strings.Join(entries[:64], ",") + `}`,
			`{"o/r":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0","other/lib":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_1"}`,
			`{"o/r":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_01"}`, `{"o/r":"TOKEN"}`, `{"o/r":1}`, `{"o":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0"}`,
			`{"O/R":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0","o/r":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_1"}`,
			`{"O/R":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0","o/r":"bad"}`,
		}
		cases := []string{}
		for _, raw := range raws {
			data, _ := json.Marshal(raw)
			cases = append(cases, `{"raw":`+string(data)+`}`)
		}
		requireControlOp(t, "credentialBindings", cases, func(t *testing.T, input object) (any, error) {
			bindings, err := dependencyCredentialBindings(input["raw"].(string))
			if err != nil {
				return nil, err
			}
			keys := []string{}
			for key := range bindings {
				keys = append(keys, key)
			}
			values := []any{}
			for _, key := range sortedStrings(keys, func(key string) string { return bindings[key].repository }) {
				values = append(values, object{"repository": bindings[key].repository, "variable": bindings[key].variable})
			}
			return values, nil
		})
	})
}

// sortedStrings orders keys by their projection.
func sortedStrings(keys []string, by func(string) string) []string {
	slices.SortFunc(keys, func(a, b string) int { return strings.Compare(by(a), by(b)) })
	return keys
}

func TestDifferentialControlDispatch(t *testing.T) {
	t.Run("allowedWorkerWorkflows", func(t *testing.T) {
		cases := []string{
			`{"config":{}}`,
			`{"config":{"workflows":["worker","alpha"],"work_queue_workflows":["worker","alpha","beta"],"workflow_files":{"worker":".lock.yml","alpha":".yml","beta":".lock.yml"}}}`,
			`{"config":{"workflows":["worker"],"work_queue_workflows":["worker"],"workflow_files":{"worker":7}}}`,
			`{"config":{"workflows":"worker","work_queue_workflows":["worker"],"workflow_files":{"worker":".lock.yml"}}}`,
			`{"config":{"workflows":["worker",3],"work_queue_workflows":[3,"worker"],"workflow_files":{"worker":".lock.yml","3":".lock.yml"}}}`,
		}
		requireControlOp(t, "allowedWorkerWorkflows", cases, func(t *testing.T, input object) (any, error) {
			config, _ := input["config"].(object)
			paths := []string{}
			for path := range allowedWorkerWorkflows(config) {
				paths = append(paths, path)
			}
			return sortedStrings(paths, func(path string) string { return path }), nil
		})
	})

	t.Run("parseDispatcherConfig", func(t *testing.T) {
		raws := []string{
			"", "x", "[]", `{"pool":"default","parallel":2,"retry":2,"frequency":"every 10m"}`,
			`{"pool":"default","parallel":2,"retry":2}`, `{"pool":"default","parallel":2,"retry":2,"frequency":"every 10m","extra":1}`,
			`{"pool":"","parallel":2,"retry":2,"frequency":"daily"}`, `{"pool":"` + strings.Repeat("p", 257) + `","parallel":2,"retry":2,"frequency":"daily"}`,
			`{"pool":7,"parallel":2,"retry":2,"frequency":"daily"}`, `{"pool":"default","parallel":0,"retry":2,"frequency":"daily"}`,
			`{"pool":"default","parallel":4097,"retry":2,"frequency":"daily"}`, `{"pool":"default","parallel":"2","retry":2,"frequency":"daily"}`,
			`{"pool":"default","parallel":2,"retry":17,"frequency":"daily"}`, `{"pool":"default","parallel":2,"retry":0,"frequency":"daily"}`,
			`{"pool":"default","parallel":2,"retry":2,"frequency":"daily;rm"}`, `{"pool":"default","parallel":2,"retry":2,"frequency":""}`,
			`{"pool":"default","parallel":2,"retry":2,"frequency":"` + strings.Repeat("a", 129) + `"}`, `{"pool":"default","parallel":4096,"retry":16,"frequency":"*/5 * * * *, +1:30"}`,
		}
		cases := []string{}
		for _, raw := range raws {
			data, _ := json.Marshal(raw)
			cases = append(cases, `{"raw":`+string(data)+`}`)
		}
		requireControlOp(t, "parseDispatcherConfig", cases, func(t *testing.T, input object) (any, error) {
			return parseDispatcherConfig(input["raw"].(string))
		})
	})

	t.Run("garbageWork", func(t *testing.T) {
		ledger := garbageTestLedger(t)
		transactions, err := json.Marshal(genericCommits(t, ledger.commits...))
		require.NoError(t, err)
		cases := []string{}
		for _, variant := range []string{`"pool":"default","now":1000`, `"pool":"default","now":60999`, `"pool":"default","now":61000`, `"pool":"default","now":61000,"candidates":["` + protocol.NodeID("g", "c") + `"]`, `"pool":"default","now":61000,"candidates":["` + protocol.NodeID("g", "d") + `","` + protocol.NodeID("g", "a") + `"]`, `"pool":"other","now":999999999`} {
			cases = append(cases, `{"transactions":`+string(transactions)+`,`+variant+`}`)
		}
		requireControlOp(t, "garbageWork", cases, func(t *testing.T, input object) (any, error) {
			state, err := protocol.ReplayLedger([]byte(ledger.text()))
			require.NoError(t, err)
			now, _ := input["now"].(json.Number).Int64()
			var candidates map[string]struct{}
			if values, ok := input["candidates"].([]any); ok {
				candidates = map[string]struct{}{}
				for _, value := range values {
					candidates[value.(string)] = struct{}{}
				}
			}
			expired, unreachable := protocol.GarbageWork(state, input["pool"].(string), now, candidates)
			return object{"expired": expired, "unreachable": unreachable}, nil
		})
	})

	t.Run("verifyLaunchedRun", func(t *testing.T) {
		head := strings.Repeat("b", 40)
		run := func(fields string) string {
			return `{"id":200,"repository":{"full_name":"Owner/Repo"},"path":".github/workflows/worker.lock.yml@refs/heads/main","event":"workflow_dispatch","head_sha":"` + head + `"` + fields + `}`
		}
		expected := `{"owner":"owner","repo":"repo","run_id":"200","workflow":".github/workflows/worker.lock.yml"}`
		pinned := `{"owner":"owner","repo":"repo","run_id":"200","workflow":".github/workflows/worker.lock.yml","revision":"` + head + `"}`
		cases := []string{
			`{"run":` + run("") + `,"expected":` + expected + `}`,
			`{"run":` + run("") + `,"expected":` + pinned + `}`,
			`{"run":` + run("") + `,"expected":` + strings.Replace(pinned, head, strings.Repeat("c", 40), 1) + `}`,
			`{"run":` + strings.Replace(run(""), `"id":200`, `"id":"200"`, 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), `"id":200`, `"id":201`, 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), `"Owner/Repo"`, `"owner/other"`, 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), `"repository":{"full_name":"Owner/Repo"},`, "", 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), "worker.lock.yml@", "other.lock.yml@", 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), "@refs/heads/main", "", 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), `"workflow_dispatch"`, `"push"`, 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), head, "main", 1) + `,"expected":` + expected + `}`,
			`{"run":` + strings.Replace(run(""), head, strings.Repeat("d", 64), 1) + `,"expected":` + expected + `}`,
			`{"run":null,"expected":` + expected + `}`,
			`{"run":"200","expected":` + expected + `}`,
		}
		requireControlOp(t, "verifyLaunchedRun", cases, func(t *testing.T, input object) (any, error) {
			runValue, _ := input["run"].(object)
			var expectation struct {
				Owner    string `json:"owner"`
				Repo     string `json:"repo"`
				RunID    string `json:"run_id"`
				Workflow string `json:"workflow"`
				Revision string `json:"revision"`
			}
			require.NoError(t, protocol.DecodeInto(input["expected"], &expectation))
			return verifyLaunchedRun(runValue, launchExpectation{Owner: expectation.Owner, Repo: expectation.Repo, RunID: expectation.RunID, Workflow: expectation.Workflow, Revision: expectation.Revision})
		})
	})
}

// garbageTestLedger holds expired, unreachable and live Work: a (deadline 1
// minute, admitted at 1000), e depending on a, b cancelled, c depending on b
// and d depending on c, plus f in another pool.
func garbageTestLedger(t *testing.T) *controlLedger {
	t.Helper()
	ledger := newControlLedger(t)
	work := func(key, pool string, deadline int, dependsOn ...string) protocol.WorkDefinition {
		return testWork(t, key, func(work *protocol.WorkDefinition) {
			work.GraphID, work.Pool, work.Deadline = "g", pool, deadline
			if pool == "other" {
				work.GraphID = "h"
			}
			for _, parent := range dependsOn {
				work.DependsOn = append(work.DependsOn, protocol.Dependency{Kind: "work", WorkID: protocol.NodeID("g", parent)})
			}
		})
	}
	works := []any{work("a", "default", 1), work("e", "default", 0, "a"), work("b", "default", 0), work("c", "default", 0, "b"), work("d", "default", 0, "c")}
	ledger.submit(testProducer, 1000, works...)
	ledger.submit(testProducer, 1000, work("f", "other", 0))
	ledger.add(testProducer, "cancel_work", protocol.CancelWorkParameters{WorkIDs: []string{protocol.NodeID("g", "b")}, Reason: "operator"}, 2000, protocol.WorkCancellationOperation{Kind: "WorkCancellation", WorkID: protocol.NodeID("g", "b"), Reason: "operator"})
	return ledger
}
