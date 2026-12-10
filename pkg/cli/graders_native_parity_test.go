package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestNativeBuiltinGradersMatchJavaScript(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	permissionFlag, err := graderNodePermissionFlag(context.Background(), nodePath)
	if err != nil {
		t.Skipf("Node.js permission support unavailable: %v", err)
	}

	fixtures := nativeGraderParityFixtures()
	definitions := nativeDefaultGraderDefinitions(t)
	jsResults := runJavaScriptBuiltinGraders(t, nodePath, permissionFlag, fixtures, definitions)

	for fixtureIndex, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			for graderIndex, grader := range definitions {
				t.Run(grader.ID, func(t *testing.T) {
					var nativeOutput bytes.Buffer
					handled, err := runNativeBuiltinGrader(grader, json.RawMessage(fixture.session), &nativeOutput)
					require.NoError(t, err)
					require.True(t, handled)
					require.JSONEq(t, string(jsResults[fixtureIndex][graderIndex]), nativeOutput.String())
				})
			}
		})
	}
}

func TestNativeBuiltinGradersRemainEnabledByDefault(t *testing.T) {
	for id := range nativeDefaultGraderIDs {
		require.Contains(t, workflow.DefaultGraderIDs, id)
	}
}

func TestNativeGatewayDeduplicationScalesLinearly(t *testing.T) {
	const callCount = 20_000
	events := make([]nativeSessionEvent, 0, callCount*3)
	for index := range callCount {
		id := strconv.Itoa(index)
		provenance := map[string]any{"component": "agent", "phase": "agent", "path": "agent.jsonl"}
		events = append(events,
			nativeSessionEvent{
				Type:       "tool.execution_start",
				Data:       map[string]any{"toolName": "github-search", "toolCallId": id, "input": map[string]any{}, "mcpServerName": "github"},
				Provenance: provenance,
			},
			nativeSessionEvent{
				Type:       "tool.execution_complete",
				Data:       map[string]any{"toolName": "github-search", "toolCallId": id, "success": true, "mcpServerName": "github"},
				Provenance: provenance,
			},
			nativeSessionEvent{
				Type:       "mcp.tool_call",
				Data:       map[string]any{"serverName": "github", "toolName": "search", "rpcId": id, "status": "success"},
				Provenance: provenance,
			},
		)
	}
	require.Len(t, nativeToolCalls(events), callCount)
}

func nativeDefaultGraderDefinitions(t *testing.T) []graderRunDefinition {
	t.Helper()
	definitions := make([]graderRunDefinition, 0, len(nativeDefaultGraderIDs))
	for _, meta := range workflow.BuiltinGraderRegistry {
		if _, ok := nativeDefaultGraderIDs[meta.ID]; !ok {
			continue
		}
		definitions = append(definitions, graderRunDefinition{
			ID: meta.ID, Name: meta.Name, Description: meta.Description,
			Source: "builtin", Unit: meta.Unit, Direction: meta.Direction, Threshold: meta.Threshold,
		})
	}
	sort.Slice(definitions, func(i, j int) bool { return definitions[i].ID < definitions[j].ID })
	require.Len(t, definitions, len(nativeDefaultGraderIDs))
	return definitions
}

type nativeGraderParityFixture struct {
	name    string
	session string
	// evidence is the hand-written canonical projection consumed by the Lean
	// grader model. It is derived from the session by reading it, never by
	// running either runtime implementation.
	evidence *leanGraderEvidence
}

func nativeGraderParityFixtures() []nativeGraderParityFixture {
	return []nativeGraderParityFixture{
		{
			name:     "empty",
			session:  `[]`,
			evidence: &leanGraderEvidence{},
		},
		{
			name: "measured-session",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"t1","input":{"path":"a"},"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"t1","success":true,"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"t2","input":{"path":"a"},"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"t2","success":true,"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}},
				{"type":"tool.execution_start","data":{"toolName":"search","toolCallId":"g1","input":{"query":"test"},"mcpServerName":"github","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":4}},
				{"type":"tool.execution_complete","data":{"toolName":"search","toolCallId":"g1","success":true,"mcpServerName":"github","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":5}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"g1","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":6}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"g1","status":"success","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":7}},
				{"type":"mcp.tool_call","data":{"serverName":"github","toolName":"search","rpcId":"g1","status":"success","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":8}},
				{"type":"mcp.event","data":{"message":"retrying request"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":9}},
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":10,"outputTokens":2},"durationMs":3},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":0}},
				{"type":"usage.report","data":{"usage":{"inputTokens":500,"outputTokens":500},"durationMs":500},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":10}},
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":20,"outputTokens":4},"durationMs":5},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":1}},
				{"type":"safe_output.result","data":{"type":"create_issue","status":"success"},"provenance":{"component":"safe_output","phase":"safe_outputs","path":"usage/aw_session.jsonl","index":0}},
				{"type":"safe_output.result","data":{"type":"create_issue"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":11}},
				{"type":"safe_output.result","data":{"type":"add_comment"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":12}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("view", "s1/main/agent.jsonl/|view|{path:a}", false),
					leanCompletedTool("view", "s1/main/agent.jsonl/|view|{path:a}", false),
					leanCompletedTool("search", "s1/main/agent.jsonl/|search|{query:test}", false),
				},
				Retries:   []bool{true},
				Usage:     []leanUsageEvidence{leanUsage(10, 2, 3), leanUsage(20, 4, 5)},
				Artifacts: []bool{true, false, true},
			},
		},
		{
			name: "incomplete-evidence",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"bash","toolCallId":"unfinished","command":"go test"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"unanswered"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"harness.attempt","data":{"attempt":2,"layer":"harness"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"harness.retry","data":{"attemptResults":[{"attempt":2,"layer":"harness"},{"attempt":3,"attemptId":"retry-3","startedAt":20}]},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":3}},
				{"type":"usage.report","data":{"usage":{"inputTokens":50}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":4}},
				{"type":"execution.result","data":{"durationMs":12},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":5}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					{Name: "bash", Key: "//agent.jsonl/|bash|{command:go test}"},
					{Name: "search", Key: "//agent.jsonl/|search|"},
				},
				Retries:           []bool{true, true},
				Usage:             []leanUsageEvidence{{Input: new(50.0)}},
				FallbackDurations: []*float64{new(12.0)},
			},
		},
		{
			name: "scoped-calls-and-explicit-failure",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"one","input":{"path":"same"},"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0,"attemptId":"a1"}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"one","success":true,"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1,"attemptId":"a1"}},
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"two","input":{"path":"same"},"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2,"attemptId":"a2"}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"two","isError":true,"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3,"attemptId":"a2"}},
				{"type":"engine.retry","data":{"attempt":1},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":4}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("view", "s1/main/agent.jsonl/a1|view|{path:same}", false),
					leanCompletedTool("view", "s1/main/agent.jsonl/a2|view|{path:same}", true),
				},
			},
		},
		{
			name: "input-null-and-command-fallback",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"bash","command":"go test"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"bash","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"bash","input":null,"command":"go test"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"tool.execution_complete","data":{"toolName":"bash","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("bash", "//agent.jsonl/|bash|{command:go test}", false),
					leanCompletedTool("bash", "//agent.jsonl/|bash|{command:go test}", false),
				},
			},
		},
		{
			name: "idless-native-call-queue",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("view", "//agent.jsonl/|view|{path:same}", false),
					leanCompletedTool("view", "//agent.jsonl/|view|{path:same}", false),
				},
			},
		},
		{
			name: "unmatched-gateway-requests",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"r1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"r2"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					{Name: "search", Key: "//agent.jsonl/|search|"},
					{Name: "search", Key: "//agent.jsonl/|search|"},
				},
			},
		},
		{
			name: "prefixed-native-and-gateway",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"github-search","toolCallId":"native","input":{"query":"test"},"mcpServerName":"github","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"github-search","toolCallId":"native","success":true,"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.tool_call","data":{"serverName":"github","toolName":"search","rpcId":"gateway","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{leanCompletedTool("github-search", "s1/main/agent.jsonl/|github-search|{query:test}", false)},
			},
		},
		{
			name: "numeric-rpc-id",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":1},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.tool_call","data":{"serverName":"github","toolName":"search","rpcId":1,"status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{leanCompletedTool("search", "//agent.jsonl/|search|", false)},
			},
		},
		{
			name: "non-tool-response-and-anonymous-tool-call",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","method":"tools/list","rpcId":"list"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","rpcId":"list","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{leanCompletedTool("search", "//agent.jsonl/|search|", true)},
			},
		},
		{
			name: "reused-anonymous-response-id",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"search","rpcId":"same","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"search","rpcId":"same","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("search", "//agent.jsonl/|search|", false),
					leanCompletedTool("search", "//agent.jsonl/|search|", true),
				},
			},
		},
		{
			name: "out-of-order-anonymous-responses",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"view","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"edit","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"edit","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"view","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("view", "//agent.jsonl/|view|", true),
					leanCompletedTool("edit", "//agent.jsonl/|edit|", false),
				},
			},
		},
		{
			name: "same-name-unrelated-gateway-failure",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"native","input":{"path":"a"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"native","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.tool_call","data":{"toolName":"view","toolCallId":"different","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("view", "//agent.jsonl/|view|{path:a}", false),
					leanCompletedTool("view", "//agent.jsonl/|view|", true),
				},
			},
		},
		{
			name: "resumed-attempt-correlation-and-loop-scope",
			session: `[
				{"type":"harness.attempt","data":{"attempt":1,"attemptId":"harness:1","layer":"harness","strategy":"restart"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"harness.attempt","data":{"attempt":2,"attemptId":"harness:2","layer":"harness","strategy":"resume"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"},"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2,"attemptId":"harness:1"}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true,"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3,"attemptId":"harness:2"}}
			]`,
			evidence: &leanGraderEvidence{
				Tools:   []leanToolEvidence{leanCompletedTool("view", "s1//agent.jsonl/harness:1|view|{path:same}", false)},
				Retries: []bool{false, true},
			},
		},
		{
			name: "resumed-startup-attempt-correlation",
			session: `[
				{"type":"harness.attempt","data":{"attempt":1,"attemptId":"startup:1:harness:1","layer":"harness","strategy":"restart"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"harness.attempt","data":{"attempt":2,"attemptId":"startup:1:harness:2","layer":"harness","strategy":"resume"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"},"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2,"attemptId":"startup:1:harness:1"}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true,"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3,"attemptId":"startup:1:harness:2"}}
			]`,
			evidence: &leanGraderEvidence{
				Tools:   []leanToolEvidence{leanCompletedTool("view", "s1//agent.jsonl/startup:1:harness:1|view|{path:same}", false)},
				Retries: []bool{false, true},
			},
		},
		{
			name: "usage-invalid-and-fallback-duration",
			session: `[
				{"type":"usage.report","data":{"usage":{"inputTokens":1.5,"outputTokens":2},"durationMs":-1},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"usage.report","data":{"usage":{"inputTokens":4,"outputTokens":1},"durationMs":2},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"execution.result","data":{"durationMs":-5},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"execution.result","data":{"durationMs":7},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
			evidence: &leanGraderEvidence{
				Usage:             []leanUsageEvidence{leanUsage(1.5, 2, -1), leanUsage(4, 1, 2)},
				FallbackDurations: []*float64{new(-5.0), new(7.0)},
			},
		},
		{
			name: "zero-first-tokens-and-peak",
			session: `[
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":0,"outputTokens":0},"durationMs":0},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":0}},
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":0,"outputTokens":3},"durationMs":1},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":1}},
				{"type":"usage.report","data":{"usage":{"inputTokens":100,"outputTokens":100},"durationMs":100},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}}
			]`,
			evidence: &leanGraderEvidence{
				Usage: []leanUsageEvidence{leanUsage(0, 0, 0), leanUsage(0, 3, 1)},
			},
		},
		{
			name: "safe-integer-boundary-totals",
			session: `[
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":9007199254740991,"outputTokens":0},"durationMs":9007199254740991},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":0}},
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":1,"outputTokens":0},"durationMs":1},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":1}}
			]`,
			evidence: &leanGraderEvidence{
				Usage: []leanUsageEvidence{leanUsage(9007199254740991, 0, 9007199254740991), leanUsage(1, 0, 1)},
			},
		},
		{
			name: "working-set-exact-input-total",
			session: `[
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":9007199254740991,"outputTokens":0},"durationMs":1},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":0}},
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":2,"outputTokens":0},"durationMs":1},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":1}},
				{"type":"firewall.token_usage","data":{"usage":{"inputTokens":1,"outputTokens":0},"durationMs":1},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":2}}
			]`,
			evidence: &leanGraderEvidence{
				Usage: []leanUsageEvidence{leanUsage(9007199254740991, 0, 1), leanUsage(2, 0, 1), leanUsage(1, 0, 1)},
			},
		},
		{
			name: "artifact-outcome-suppression",
			session: `[
				{"type":"safe_output.result","data":{"type":"create_issue","status":"failed"},"provenance":{"component":"safe_output","phase":"safe_outputs","path":"usage/aw_session.jsonl","index":0}},
				{"type":"safe_output.result","data":{"type":"create_issue"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"safe_output.result","data":{"type":"add_comment","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"safe_output.result","data":{"type":"push_to_pull_request_branch"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"safe_output.result","data":{"type":"update_issue","status":"success"},"provenance":{"component":"safe_output","phase":"safe_outputs","path":"other.jsonl","index":1}},
				{"type":"safe_output.result","data":{"type":"update_issue"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}},
				{"type":"safe_output.result","data":{"type":"","status":"success"},"provenance":{"component":"safe_output","phase":"safe_outputs","path":"usage/aw_session.jsonl","index":2}}
			]`,
			evidence: &leanGraderEvidence{
				Artifacts: []bool{false, false, true, true, true, true, true},
			},
		},
		{
			name: "retry-signal-eligibility",
			session: `[
				{"type":"mcp.event","data":{"event":"retry"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.event","data":{"retryHint":5},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.event","data":{"message":"Retry later"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.event","data":{"message":"retryable error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}},
				{"type":"mcp.event","data":{"retryHint":null},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":4}},
				{"type":"mcp.event","data":{"message":"retrying"},"provenance":{"component":"agent","phase":"safe_outputs","path":"agent.jsonl","index":0}},
				{"type":"harness.attempt","data":{"attempt":1,"layer":"harness"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":5}},
				{"type":"harness.attempt","data":{"attempt":3,"layer":"startup"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":6}},
				{"type":"harness.attempt","data":{"attempt":2,"layer":"harness"},"provenance":{"component":"harness","phase":"pre_agent","path":"agent.jsonl","index":0}},
				{"type":"harness.attempt","data":{"attempt":2.5,"layer":"harness"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":7}}
			]`,
			evidence: &leanGraderEvidence{
				Retries: []bool{true, true, true, false, false, false, false, true, false, false},
			},
		},
		{
			name: "threshold-boundaries",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"c0","input":{"path":"x"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"c0","success":false},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"c1","input":{"path":"x"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"c1","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}},
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"c2","input":{"path":"x"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":4}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"c2","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":5}},
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"c3","input":{"path":"x"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":6}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"c3","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":7}},
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"c4","input":{"path":"y"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":8}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"c4","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":9}}
			]`,
			evidence: &leanGraderEvidence{
				Tools: []leanToolEvidence{
					leanCompletedTool("view", "//agent.jsonl/|view|{path:x}", true),
					leanCompletedTool("view", "//agent.jsonl/|view|{path:x}", false),
					leanCompletedTool("view", "//agent.jsonl/|view|{path:x}", false),
					leanCompletedTool("view", "//agent.jsonl/|view|{path:x}", false),
					leanCompletedTool("view", "//agent.jsonl/|view|{path:y}", false),
				},
			},
		},
		largeWorkingSetFixture(),
	}
}

// largeWorkingSetFixture sums input tokens to 2^64+2049, beyond both float64
// exactness and UInt64, so the working-set ratio depends on rounding the exact
// total once.
func largeWorkingSetFixture() nativeGraderParityFixture {
	const maxSafe = 9007199254740991
	inputs := make([]float64, 0, 2049)
	for range 2048 {
		inputs = append(inputs, maxSafe)
	}
	inputs = append(inputs, 4097)
	var session strings.Builder
	evidence := &leanGraderEvidence{}
	session.WriteString("[")
	for index, input := range inputs {
		if index > 0 {
			session.WriteString(",")
		}
		fmt.Fprintf(&session, `{"type":"firewall.token_usage","data":{"usage":{"inputTokens":%s,"outputTokens":0},"durationMs":1},"provenance":{"component":"firewall","phase":"agent","path":"token-usage.jsonl","index":%d}}`,
			strconv.FormatFloat(input, 'f', -1, 64), index)
		evidence.Usage = append(evidence.Usage, leanUsage(input, 0, 1))
	}
	session.WriteString("]")
	return nativeGraderParityFixture{name: "working-set-input-total-beyond-uint64", session: session.String(), evidence: evidence}
}

func runJavaScriptBuiltinGraders(t *testing.T, nodePath, permissionFlag string, fixtures []nativeGraderParityFixture, definitions []graderRunDefinition) [][]json.RawMessage {
	t.Helper()
	runtimeDir, err := stageGraderRuntime(t.TempDir())
	require.NoError(t, err)
	type jsFixture struct {
		Name    string          `json:"name"`
		Session json.RawMessage `json:"session"`
	}
	type jsOracleInput struct {
		Fixtures []jsFixture           `json:"fixtures"`
		Graders  []graderRunDefinition `json:"graders"`
	}
	input := jsOracleInput{Graders: definitions}
	for _, fixture := range fixtures {
		input.Fixtures = append(input.Fixtures, jsFixture{Name: fixture.name, Session: json.RawMessage(fixture.session)})
	}
	encodedInput, err := json.Marshal(input)
	require.NoError(t, err)

	oracleScript := `
const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { runBuiltinGrader } = require(path.join(root, "trace_graders.cjs"));
const input = JSON.parse(fs.readFileSync(0, "utf8"));
const output = input.fixtures.map(fixture => ({
  name: fixture.name,
  results: input.graders.map(grader => runBuiltinGrader(grader.id, fixture.session, grader)),
}));
process.stdout.write(JSON.stringify(output));
`
	command := exec.Command(nodePath, permissionFlag, "--allow-fs-read="+runtimeDir, "--eval", oracleScript, runtimeDir)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(encodedInput)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)

	var jsResults []struct {
		Name    string            `json:"name"`
		Results []json.RawMessage `json:"results"`
	}
	require.NoError(t, json.Unmarshal(output, &jsResults))
	require.Len(t, jsResults, len(fixtures))

	results := make([][]json.RawMessage, len(jsResults))
	for index, fixture := range jsResults {
		require.Equal(t, fixtures[index].name, fixture.Name)
		require.Len(t, fixture.Results, len(definitions))
		results[index] = fixture.Results
	}
	return results
}
