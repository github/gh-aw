package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"sort"
	"strconv"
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

	runtimeDir, err := stageGraderRuntime(t.TempDir())
	require.NoError(t, err)

	fixtures := []struct {
		name    string
		session string
	}{
		{
			name:    "empty",
			session: `[]`,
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
		},
		{
			name: "input-null-and-command-fallback",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"bash","command":"go test"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"bash","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"bash","input":null,"command":"go test"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"tool.execution_complete","data":{"toolName":"bash","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
		},
		{
			name: "idless-native-call-queue",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
		},
		{
			name: "unmatched-gateway-requests",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"r1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"r2"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}}
			]`,
		},
		{
			name: "prefixed-native-and-gateway",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"github-search","toolCallId":"native","input":{"query":"test"},"mcpServerName":"github","sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"github-search","toolCallId":"native","success":true,"sessionId":"s1","agentId":"main"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.tool_call","data":{"serverName":"github","toolName":"search","rpcId":"gateway","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}}
			]`,
		},
		{
			name: "numeric-rpc-id",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call","rpcId":1},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.tool_call","data":{"serverName":"github","toolName":"search","rpcId":1,"status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}}
			]`,
		},
		{
			name: "non-tool-response-and-anonymous-tool-call",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","method":"tools/list","rpcId":"list"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","rpcId":"list","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
		},
		{
			name: "reused-anonymous-response-id",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"search","rpcId":"same","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"search","rpcId":"same","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
		},
		{
			name: "out-of-order-anonymous-responses",
			session: `[
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"view","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"edit","method":"tools/call"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"edit","status":"success"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}},
				{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"view","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3}}
			]`,
		},
		{
			name: "same-name-unrelated-gateway-failure",
			session: `[
				{"type":"tool.execution_start","data":{"toolName":"view","toolCallId":"native","input":{"path":"a"}},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"tool.execution_complete","data":{"toolName":"view","toolCallId":"native","success":true},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"mcp.tool_call","data":{"toolName":"view","toolCallId":"different","status":"error"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2}}
			]`,
		},
		{
			name: "resumed-attempt-correlation-and-loop-scope",
			session: `[
				{"type":"harness.attempt","data":{"attempt":1,"attemptId":"harness:1","layer":"harness","strategy":"restart"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"harness.attempt","data":{"attempt":2,"attemptId":"harness:2","layer":"harness","strategy":"resume"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"},"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2,"attemptId":"harness:1"}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true,"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3,"attemptId":"harness:2"}}
			]`,
		},
		{
			name: "resumed-startup-attempt-correlation",
			session: `[
				{"type":"harness.attempt","data":{"attempt":1,"attemptId":"startup:1:harness:1","layer":"harness","strategy":"restart"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":0}},
				{"type":"harness.attempt","data":{"attempt":2,"attemptId":"startup:1:harness:2","layer":"harness","strategy":"resume"},"provenance":{"component":"harness","phase":"agent","path":"agent.jsonl","index":1}},
				{"type":"tool.execution_start","data":{"toolName":"view","input":{"path":"same"},"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":2,"attemptId":"startup:1:harness:1"}},
				{"type":"tool.execution_complete","data":{"toolName":"view","success":true,"sessionId":"s1"},"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl","index":3,"attemptId":"startup:1:harness:2"}}
			]`,
		},
	}

	definitions := nativeDefaultGraderDefinitions(t)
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

	for fixtureIndex, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			for graderIndex, grader := range definitions {
				t.Run(grader.ID, func(t *testing.T) {
					var nativeOutput bytes.Buffer
					handled, err := runNativeBuiltinGrader(grader, json.RawMessage(fixture.session), &nativeOutput)
					require.NoError(t, err)
					require.True(t, handled)
					require.JSONEq(t, string(jsResults[fixtureIndex].Results[graderIndex]), nativeOutput.String())
				})
			}
		})
	}
}

func TestNativeBuiltinGradersCoverDefaultRegistry(t *testing.T) {
	implemented := make([]string, 0, len(nativeDefaultGraderIDs))
	for id := range nativeDefaultGraderIDs {
		implemented = append(implemented, id)
	}
	require.ElementsMatch(t, workflow.DefaultGraderIDs, implemented)
}

func TestNativeGatewayDeduplicationScalesLinearly(t *testing.T) {
	const callCount = 20_000
	events := make([]nativeSessionEvent, 0, callCount*3)
	for index := 0; index < callCount; index++ {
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
