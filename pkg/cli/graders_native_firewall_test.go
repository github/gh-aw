package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestNativeBuiltinGradersMatchJavaScriptFirewall(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	require.NoError(t, err)

	// Select this family explicitly: the Lean oracle is scoped to the original ten.
	ids := []string{"peak-context-input-tokens", "token-accounting-coverage", "subagent-token-ratio",
		"model-routing-call-count", "model-routing-input-token-ratio", "network-denial-count"}
	definitions := make([]graderRunDefinition, 0, len(ids))
	for _, id := range ids {
		index := slices.IndexFunc(workflow.BuiltinGraderRegistry, func(meta workflow.BuiltinGraderMeta) bool { return meta.ID == id })
		require.NotEqual(t, -1, index, id)
		meta := workflow.BuiltinGraderRegistry[index]
		definitions = append(definitions, graderRunDefinition{
			ID: id, Source: "builtin", Name: meta.Name, Description: meta.Description,
			Unit: meta.Unit, Direction: meta.Direction, Threshold: meta.Threshold,
		})
	}
	definitions[1].Name = "Configured accounting"
	definitions[1].Threshold = new(1.0)
	definitions[5].Direction, definitions[5].Threshold = "lower_is_better", new(0.0)

	sessionCases := firewallNativeTestCases(t)
	fixtures := make([]nativeGraderParityFixture, 0, len(sessionCases))
	for _, c := range sessionCases {
		fixtures = append(fixtures, nativeGraderParityFixture{name: c.name, session: c.session})
	}
	jsResults := runJavaScriptBuiltinGraders(t, node, flag, fixtures, definitions)
	for i, c := range sessionCases {
		t.Run(c.name, func(t *testing.T) {
			for j, definition := range definitions {
				t.Run(definition.ID, func(t *testing.T) {
					var output bytes.Buffer
					handled, err := runNativeBuiltinGrader(definition, json.RawMessage(c.session), &output)
					require.NoError(t, err)
					require.True(t, handled)
					require.JSONEq(t, string(jsResults[i][j]), output.String())
					var result nativeGraderResult
					require.NoError(t, json.Unmarshal(output.Bytes(), &result))
					require.Equal(t, c.values[j], result.Value)
					if c.values[j] == nil {
						require.Equal(t, "unavailable", result.Status)
						require.Nil(t, result.Passed)
					}
				})
			}
		})
	}
}

type firewallNativeTestCase struct {
	name, session string
	values        [6]*float64
}

func firewallNativeTestCases(t *testing.T) []firewallNativeTestCase {
	t.Helper()
	const proxy = "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl"
	const proxyReplica = "sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl"
	const audit = "sandbox/firewall/logs/audit.jsonl"
	const auditReplica = "sandbox/firewall/audit/audit.jsonl"
	row := func(kind, path string, index int, data string) string {
		return fmt.Sprintf(`{"type":%q,"data":%s,"provenance":{"component":"firewall","phase":"agent","path":%q,"index":%d}}`, kind, data, path, index)
	}
	request := func(path string, index int, data string) string {
		return row("firewall.token_usage", path, index, data)
	}
	access := func(path string, index int, decision string) string {
		return row("firewall.http_access", path, index, decision)
	}
	collector := func(kind, data string) string {
		return fmt.Sprintf(`{"type":%q,"data":%s,"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl"}}`, kind, data)
	}
	inventory := func(entries ...string) string {
		return collector("session.collection", `{"sources":[`+strings.Join(entries, ",")+`]}`)
	}
	source := func(path string, count int) string {
		return fmt.Sprintf(`{"component":"firewall","phase":"agent","path":%q,"events":%d}`, path, count)
	}
	session := func(events ...string) string {
		return "[" + strings.Join(events, ",") + "]"
	}
	const main = `{"requestId":"main","purpose":"agent","callerSource":"caller_header","usage":{"inputTokens":80,"outputTokens":10,"inputTokensIncludeCache":true}}`
	const child = `{"requestId":"child","purpose":"subagent","callerSource":"caller_header","usage":{"inputTokens":3,"outputTokens":5,"inputTokensIncludeCache":false,"cacheReadInputTokens":60,"cacheCreationInputTokens":7}}`
	const router = `{"requestId":"router","purpose":"routing_classification","callerSource":"awf","usage":{"inputTokens":10,"outputTokens":300,"cacheReadInputTokens":0,"cacheCreationInputTokens":0}}`
	deny := access(audit, 0, `{"decision":"TCP_DENIED","status":200}`)
	allow := access(audit, 1, `{"decision":"TCP_TUNNEL","status":403}`)
	ignored := access(audit, 2, `{"decision":"NONE_NONE"}`)
	primary := request(proxy, 0, main)
	spoof := strings.Replace(request(proxy, 20, router), `"phase":"agent"`, `"phase":"detection"`, 1)

	raw, err := os.ReadFile("testdata/model_routing_golden/codex-routed-provider-unavailable/usage/aw_session.jsonl")
	require.NoError(t, err)
	capture, err := readGraderPayload(bytes.NewReader(raw), "retained Codex capture")
	require.NoError(t, err)
	return []firewallNativeTestCase{
		{name: "missing", session: `[]`},
		{
			name: "measured-scoped-and-deduplicated",
			session: session(inventory(source(proxy, 3), source(proxyReplica, 1), source(audit, 4)),
				request(proxyReplica, 0, child), primary, request(proxy, 1, child), request(proxy, 2, router), spoof,
				deny, allow, ignored, deny, access(audit, 3, `{"decision":"TCP_DENIED","status":200}`)),
			values: [6]*float64{new(80.0), new(1.0), new(75.0 / 165), new(1.0), new(10.0 / 160), new(2.0)},
		},
		{
			name: "observed-zero",
			session: session(request(proxy, 0, `{"requestId":"zero","purpose":"agent","callerSource":"caller_header","usage":{"inputTokens":0,"outputTokens":0,"inputTokensIncludeCache":true}}`),
				access(auditReplica, 0, `{"decision":"TCP_REFRESH_HIT"}`)),
			values: [6]*float64{new(0.0), new(1.0), nil, new(0.0), nil, new(0.0)},
		},
		{
			name: "malformed-usage-does-not-remove-request",
			session: session(primary, request(proxy, 1,
				`{"requestId":"other","purpose":"agent","callerSource":"caller_header","usage":{"inputTokens":1e309,"outputTokens":2,"overflowedTokens":[{},["other"]]}}`),
				access(audit, 0, `{"decision":[]}`)),
			values: [6]*float64{nil, new(0.5), nil, new(0.0)},
		},
		{
			name: "only-dependent-fields-conflict",
			session: session(primary, request(proxyReplica, 0, strings.Replace(main, `"outputTokens":10`, `"outputTokens":11`, 1)),
				deny, strings.Replace(deny, `"status":200`, `"status":201`, 1)),
			values: [6]*float64{new(80.0), nil, nil, new(0.0), new(0.0)},
		},
		{
			name: "caller-conflict-without-classifier-conflict",
			session: session(primary, request(proxyReplica, 0, strings.Replace(main, `"purpose":"agent"`, `"purpose":"subagent"`, 1)),
				request(proxy, 1, router), ignored),
			values: [6]*float64{new(80.0), new(1.0), nil, new(1.0), new(10.0 / 90)},
		},
		{
			name: "aggregate-overflow-retains-peak",
			session: session(request(proxy, 0, strings.Replace(main, `"inputTokens":80`, `"inputTokens":9007199254740991`, 1)),
				request(proxy, 1, child)),
			values: [6]*float64{new(9007199254740991.0), new(1.0), nil, new(0.0)},
		},
		{
			name:    "null-cache-flag-is-not-omission",
			session: session(request(proxy, 0, strings.Replace(router, `"outputTokens":300`, `"outputTokens":300,"inputTokensIncludeCache":null`, 1))),
			values:  [6]*float64{nil, new(1.0), nil, new(1.0)},
		},
		{
			name: "malformed-request-id-and-audit-index",
			session: session(primary, request(proxy, 1, strings.Replace(main, `"main"`, `"\ufeffmain"`, 1)),
				strings.Replace(deny, `"index":0`, `"index":"0"`, 1)),
		},
		{
			name: "malformed-active-stream",
			session: session(primary, row("firewall.event", proxy, 1, `{}`), deny,
				row("firewall.steering", audit, 1, `{}`)),
		},
		{
			name: "truncated-inventory",
			session: session(inventory(source(proxy, 2), source(audit, 1)), primary,
				access(audit, 2, `{"decision":"TCP_DENIED"}`)),
		},
		{
			name: "conflicting-full-receipts",
			session: session(inventory(source(proxy, 1), source(audit, 1)), primary,
				strings.Replace(primary, `"data":`, `"timestamp":1,"data":`, 1),
				strings.Replace(deny, `"status":200`, `"status":0`, 1), strings.Replace(deny, `"status":200`, `"status":-0`, 1)),
		},
		{
			name: "distinct-lone-surrogate-hosts",
			session: session(
				access(audit, 0, `{"decision":"TCP_DENIED","host":"\ud800"}`),
				access(audit, 0, `{"decision":"TCP_DENIED","host":"\ud801"}`)),
		},
		{
			name: "distinct-lone-surrogate-keys-in-inventory",
			session: session(inventory(source(audit, 1)),
				access(audit, 0, `{"decision":"TCP_DENIED","\udc00":true}`),
				access(audit, 0, `{"decision":"TCP_DENIED","\udc01":true}`)),
		},
		{
			name: "equivalent-surrogate-pairs-and-literal-escapes",
			session: session(inventory(source(audit, 1)),
				access(audit, 0, `{"decision":"TCP_DENIED","host":"\ud83d\ude00","literal":"\\ud800"}`),
				access(audit, 0, `{"decision":"TCP_DENIED","host":"😀","literal":"\\ud800"}`)),
			values: [6]*float64{nil, nil, nil, nil, nil, new(1.0)},
		},
		{
			name: "distinct-lone-surrogate-request-ids",
			session: session(
				request(proxy, 0, strings.Replace(main, `"main"`, `"\ud800"`, 1)),
				request(proxy, 1, strings.Replace(child, `"child"`, `"\ud801"`, 1))),
			values: [6]*float64{new(80.0), new(1.0), new(75.0 / 165), new(0.0), new(0.0)},
		},
		{
			name: "warning-and-ambiguous-audit-stream",
			session: session(collector("session.collection_warning", fmt.Sprintf(`{"path":%q}`, proxy)),
				primary, deny, access(auditReplica, 0, `{"decision":"TCP_DENIED"}`)),
		},
		{
			name: "retained-codex-capture", session: string(capture),
			values: [6]*float64{new(8742.0), new(1.0)},
		},
	}
}

func TestNativeFirewallRepeatedInventories(t *testing.T) {
	const path = "sandbox/firewall/logs/audit.jsonl"
	const count = 10000
	rows := make([]nativeFirewallEvent, count)
	manifests := make([]nativeFirewallEvent, count)
	for i := range count {
		rows[i] = nativeFirewallEvent{
			"provenance": map[string]any{"path": path, "index": json.Number(strconv.Itoa(i))},
		}
		manifests[i] = nativeFirewallEvent{
			"data": map[string]any{"sources": []any{
				map[string]any{"component": "firewall", "phase": "agent", "path": path, "events": json.Number("10000")},
			}},
		}
	}
	require.Empty(t, nativeFirewallInventoryIssue(rows, manifests, []string{path}))

	rows[count-1]["provenance"].(map[string]any)["index"] = json.Number("10000")
	require.Equal(t, "Source coordinate exceeds the collector inventory.", nativeFirewallInventoryIssue(rows, manifests, []string{path}))
	require.Empty(t, nativeFirewallInventoryIssue(nil, []nativeFirewallEvent{
		{"data": map[string]any{"sources": []any{
			map[string]any{"component": "firewall", "phase": "agent", "path": path, "events": json.Number("0")},
		}}},
	}, []string{path}))
}

func TestReplayNativeFirewallGraderAndConfigFallback(t *testing.T) {
	workflowID := writeGraderRunWorkflow(t, `---
on: workflow_dispatch
graders:
  peak-context-input-tokens:
    config: {}
  token-accounting-coverage:
    config:
      note: preserved by the JavaScript runtime
  model-routing-call-count:
    enabled: false
---
Test.
`)
	const input = `{"type":"firewall.token_usage","data":{"requestId":"req","usage":{"inputTokens":9,"outputTokens":0,"inputTokensIncludeCache":true}},"provenance":{"component":"firewall","phase":"agent","path":"sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl","index":0}}`
	replay := func(t *testing.T, id string) (string, error) {
		t.Helper()
		var output bytes.Buffer
		err := runGrader(t.Context(), graderRunConfig{
			Workflow: workflowID, GraderID: id, Input: strings.NewReader(input), Output: &output,
		})
		return output.String(), err
	}
	t.Run("with-no-node", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		output, err := replay(t, "peak-context-input-tokens")
		require.NoError(t, err)
		var result nativeGraderResult
		require.NoError(t, json.Unmarshal([]byte(output), &result))
		require.Equal(t, new(9.0), result.Value)
		require.Equal(t, nativeImplementation{ID: "gh-aw/graders", Version: 2}, result.Implementation)

		_, err = replay(t, "token-accounting-coverage")
		require.ErrorContains(t, err, "node is required")
		_, err = replay(t, "model-routing-call-count")
		require.ErrorContains(t, err, "is disabled")
	})
	t.Run("configured-definition-uses-js", func(t *testing.T) {
		if _, err := exec.LookPath("node"); err != nil {
			t.Skip("node unavailable")
		}
		output, err := replay(t, "token-accounting-coverage")
		require.NoError(t, err)
		var result nativeGraderResult
		require.NoError(t, json.Unmarshal([]byte(output), &result))
		require.Equal(t, new(1.0), result.Value)

		// The workflow parser rejects this config. At dispatch, do not swallow
		// the JavaScript runtime's error if such a definition reaches it directly.
		definition := graderRunDefinition{
			ID: "token-accounting-coverage", Source: "builtin", Config: map[string]any{"evidence-mode": "observed"},
		}
		var invalid bytes.Buffer
		err = runSessionGrader(t.Context(), definition, json.RawMessage("["+input+"]"), &invalid)
		require.Error(t, err)
		require.Contains(t, invalid.String(), "config.evidence-mode must be observed or whole-run on a supported context grader")
	})
}
