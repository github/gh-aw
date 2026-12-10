package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

type nativeInvocationFixture struct {
	name   string
	events []any
	// Independent expectations by grader ID: value (nil for unavailable) and message ("" means omitted).
	expect map[string]nativeInvocationExpectation
}

type nativeInvocationExpectation struct {
	value   any
	message string
}

type invocationEventOption func(map[string]any)

func withEnvelope(agentID any) invocationEventOption {
	return func(event map[string]any) { event["agentId"] = agentID }
}

func withRecordID(id any) invocationEventOption {
	return func(event map[string]any) { event["id"] = id }
}

func withProvenance(key string, value any) invocationEventOption {
	return func(event map[string]any) { event["provenance"].(map[string]any)[key] = value }
}

func invocationEvent(eventType string, index any, data map[string]any, options ...invocationEventOption) any {
	event := map[string]any{
		"type":       eventType,
		"data":       data,
		"provenance": map[string]any{"component": "agent", "phase": "agent", "path": "agent-stdio.log", "index": index},
	}
	if index == nil {
		delete(event["provenance"].(map[string]any), "index")
	}
	for _, option := range options {
		option(event)
	}
	return event
}

func collectionEvent(data map[string]any) any {
	return map[string]any{"type": "session.collection", "data": data, "provenance": map[string]any{"component": "collector", "phase": "conclusion", "path": "usage/aw_session.jsonl", "index": 0}}
}

func agentInventory(events any) map[string]any {
	return map[string]any{"sources": []any{map[string]any{"component": "agent", "phase": "agent", "path": "agent-stdio.log", "events": events}}}
}

func subagentStart(index int, invocation, target string, depth any, parent any, options ...invocationEventOption) any {
	data := map[string]any{"invocationId": invocation, "agentName": "worker", "toolCallId": "call-" + invocation, "spawnDepth": depth, "parentId": parent}
	if depth == nil {
		delete(data, "spawnDepth")
	}
	return invocationEvent("subagent.started", index, data, append([]invocationEventOption{withEnvelope(target)}, options...)...)
}

func nativeInvocationFixtures() []nativeInvocationFixture {
	toolStart := func(index any, id string, extra map[string]any) any {
		data := map[string]any{"toolCallId": id, "toolName": "bash", "input": map[string]any{"command": "ls"}}
		for key, value := range extra {
			data[key] = value
		}
		return invocationEvent("tool.execution_start", index, data)
	}
	toolDone := func(index any, id string, extra map[string]any) any {
		data := map[string]any{"toolCallId": id, "toolName": "bash"}
		for key, value := range extra {
			data[key] = value
		}
		return invocationEvent("tool.execution_complete", index, data)
	}
	childDone := func(eventType string, index int, invocation, target string, extra map[string]any) any {
		data := map[string]any{"invocationId": invocation}
		for key, value := range extra {
			data[key] = value
		}
		return invocationEvent(eventType, index, data, withEnvelope(target))
	}
	return []nativeInvocationFixture{
		{
			name: "empty session",
			expect: map[string]nativeInvocationExpectation{
				"tool-result-coverage":    {nil, "not applicable: no native starts observed"},
				"subagent-trace-coverage": {nil, "not applicable: no native starts observed"},
				"subagent-fanout":         {nil, "not applicable: no native starts observed"},
				"recursion-depth":         {nil, "not applicable: no native starts observed"},
			},
		},
		{
			name: "tool results with output exit code and missing terminal",
			events: []any{
				toolStart(1, "a", nil), toolDone(2, "a", map[string]any{"output": "ok"}),
				toolStart(3, "b", nil), toolDone(4, "b", map[string]any{"exitCode": 0}),
				toolStart(5, "c", nil), toolDone(6, "c", map[string]any{"success": true}),
				toolStart(7, "d", nil),
			},
			expect: map[string]nativeInvocationExpectation{"tool-result-coverage": {0.5, ""}},
		},
		{
			name: "orphan and unidentified tool evidence",
			events: []any{
				toolDone(1, "ghost", map[string]any{"output": "x"}),
				toolStart(2, "***", nil),
				toolStart(3, "legacy:1", nil),
				toolStart(4, "   ", nil),
			},
			expect: map[string]nativeInvocationExpectation{"tool-result-coverage": {nil, "unavailable: no identifiable native starts for the observed evidence"}},
		},
		{
			name: "conflicting duplicate tool start",
			events: []any{
				toolStart(1, "a", nil), toolStart(2, "a", map[string]any{"toolName": "python"}), toolDone(3, "a", map[string]any{"output": "ok"}),
			},
			expect: map[string]nativeInvocationExpectation{"tool-result-coverage": {nil, "unavailable: conflicting invocation evidence"}},
		},
		{
			name: "conflicting duplicate tool terminals",
			events: []any{
				toolStart(1, "a", nil), toolDone(2, "a", map[string]any{"output": "ok"}), toolDone(3, "a", map[string]any{"output": "different"}),
				toolStart(4, "b", nil), toolDone(5, "b", map[string]any{"output": "ok"}), toolDone(6, "b", map[string]any{"output": "ok"}),
			},
			expect: map[string]nativeInvocationExpectation{"tool-result-coverage": {nil, "unavailable: conflicting invocation evidence"}},
		},
		{
			name: "terminal before start and envelope mismatch",
			events: []any{
				toolDone(1, "a", map[string]any{"output": "early"}),
				toolStart(2, "a", nil),
				invocationEvent("tool.execution_start", 3, map[string]any{"toolCallId": "b", "toolName": "bash", "agentId": "x"}, withEnvelope("y")),
				invocationEvent("tool.execution_start", 4, map[string]any{"toolCallId": "c", "toolName": "bash"}, withEnvelope("main")),
				invocationEvent("tool.execution_complete", 5, map[string]any{"toolCallId": "c", "result": map[string]any{"content": "x"}}, withEnvelope("main")),
			},
			expect: map[string]nativeInvocationExpectation{"tool-result-coverage": {0.5, ""}},
		},
		{
			name: "malformed source indexes",
			events: []any{
				toolStart(nil, "a", nil), toolDone(1, "a", map[string]any{"output": "ok"}),
				toolStart("10", "b", nil), toolDone("9", "b", map[string]any{"output": "ok"}),
				toolStart("x", "c", nil), toolStart(2, "c", nil), toolDone(-5, "c", map[string]any{"output": "ok"}),
				toolStart([]any{3}, "d", nil), toolDone(2, "d", map[string]any{"output": "ok"}),
				toolStart(json.Number("1e400"), "e", nil), toolDone(true, "e", map[string]any{"output": "ok"}),
				toolStart(nil, "f", nil), toolStart(json.Number("-0"), "f", nil), toolDone(json.Number("0"), "f", map[string]any{"output": "ok"}),
			},
		},
		{
			name: "subagent tree with outcomes",
			events: []any{
				subagentStart(1, "i1", "root-a", 1, nil),
				subagentStart(2, "i2", "child-a", 2, "root-a"),
				subagentStart(3, "i3", "root-b", 1, nil),
				subagentStart(4, "i4", "grandchild", 3, "child-a"),
				childDone("subagent.completed", 5, "i1", "root-a", nil),
				childDone("subagent.completed", 6, "i2", "child-a", map[string]any{"outcome": "completed"}),
				childDone("subagent.completed", 7, "i3", "root-b", map[string]any{"cancelled": true}),
				childDone("subagent.failed", 8, "i4", "grandchild", nil),
				collectionEvent(agentInventory(8)),
			},
			expect: map[string]nativeInvocationExpectation{
				"subagent-trace-coverage": {1.0, ""},
				"subagent-fanout":         {2.0, ""},
				"recursion-depth":         {3.0, ""},
			},
		},
		{
			name: "subagent outcome conflicts and missing terminals",
			events: []any{
				subagentStart(1, "i1", "a", 1, nil),
				subagentStart(2, "i2", "b", 1, nil),
				subagentStart(3, "i3", "c", 1, nil),
				childDone("subagent.completed", 4, "i1", "a", map[string]any{"cancelled": "yes"}),
				childDone("subagent.failed", 5, "i2", "b", map[string]any{"outcome": "completed"}),
			},
			expect: map[string]nativeInvocationExpectation{"subagent-trace-coverage": {nil, "unavailable: conflicting invocation evidence"}},
		},
		{
			name: "subagent target alias terminals",
			events: []any{
				subagentStart(1, "i1", "a", 1, nil),
				subagentStart(2, "i2", "b", 1, nil),
				invocationEvent("subagent.completed", 3, map[string]any{}, withEnvelope("a")),
				invocationEvent("subagent.completed", 4, map[string]any{"invocationId": "other"}, withEnvelope("b")),
			},
			expect: map[string]nativeInvocationExpectation{"subagent-trace-coverage": {0.5, ""}},
		},
		{
			name: "ambiguous target alias",
			events: []any{
				subagentStart(1, "i1", "shared", 1, nil),
				subagentStart(2, "i2", "shared", 1, nil),
				invocationEvent("subagent.completed", 3, map[string]any{}, withEnvelope("shared")),
			},
		},
		{
			name: "dispatch only subagent starts deduplicated by record id",
			events: []any{
				invocationEvent("subagent.started", 1, map[string]any{"toolCallId": "t1", "agentName": "w", "parentId": nil}, withRecordID("r1")),
				invocationEvent("subagent.started", 2, map[string]any{"toolCallId": "t1", "agentName": "w"}, withRecordID("r1")),
				invocationEvent("subagent.started", 3, map[string]any{"toolCallId": "t2", "agentName": "w", "parentId": nil}, withRecordID("r2")),
				invocationEvent("subagent.started", 4, map[string]any{"toolCallId": "t2", "agentName": "w"}, withRecordID("r3")),
				invocationEvent("subagent.completed", 5, map[string]any{"toolCallId": "t1"}),
				invocationEvent("subagent.completed", 6, map[string]any{"toolCallId": "t2"}),
			},
		},
		{
			name: "dispatch alias shared by target and invocation",
			events: []any{
				subagentStart(1, "i1", "a", 1, nil),
				invocationEvent("subagent.started", 2, map[string]any{"toolCallId": "call-i1", "agentName": "worker", "parentId": nil}),
				invocationEvent("subagent.completed", 3, map[string]any{"toolCallId": "call-i1"}),
			},
		},
		{
			name: "subagent topology without depth uses parent relations",
			events: []any{
				invocationEvent("subagent.started", 1, map[string]any{"invocationId": "i1", "toolCallId": "c1", "parentId": nil}, withEnvelope("a")),
				invocationEvent("subagent.started", 2, map[string]any{"invocationId": "i2", "toolCallId": "c2", "parentToolUseId": "c1"}, withEnvelope("b")),
				invocationEvent("subagent.started", 3, map[string]any{"invocationId": "i3", "toolCallId": "c3", "agentId": "a"}, withEnvelope("c")),
				invocationEvent("subagent.started", 4, map[string]any{"invocationId": "i4", "toolCallId": "c4", "parentToolUseId": nil}, withEnvelope("d")),
			},
			expect: map[string]nativeInvocationExpectation{
				"subagent-fanout": {2.0, ""},
				"recursion-depth": {nil, "unavailable: expected an explicit consistent spawnDepth for every distinct native launch"},
			},
		},
		{
			name: "invalid topology edges",
			events: []any{
				subagentStart(1, "i1", "a", 1, nil),
				subagentStart(2, "i2", "b", 3, "a"),
				subagentStart(3, "i3", "c", 2, "c"),
				invocationEvent("subagent.started", 4, map[string]any{"invocationId": "i4", "spawnDepth": 2, "parentId": "a", "agentId": "b"}, withEnvelope("d")),
				subagentStart(5, "i5", "e", json.Number("1.5"), nil),
				subagentStart(6, "i6", "f", "2", nil),
				subagentStart(7, "i7", "g", 1, "a"),
				subagentStart(0, "i8", "h", 2, "a"),
			},
		},
		{
			name: "subagent topology conflict across repeated starts",
			events: []any{
				subagentStart(1, "i1", "a", 1, nil),
				subagentStart(2, "i1", "a", 2, nil),
			},
		},
		{
			name: "inventory matches",
			events: []any{
				toolStart(0, "a", nil), toolDone(1, "a", map[string]any{"output": "ok"}),
				collectionEvent(agentInventory(2)),
			},
			expect: map[string]nativeInvocationExpectation{
				"tool-result-coverage":    {1.0, ""},
				"subagent-trace-coverage": {nil, "not applicable: no native starts observed"},
			},
		},
		{
			name: "inventory mismatch is partial capture",
			events: []any{
				toolStart(0, "a", nil), toolDone(1, "a", map[string]any{"output": "ok"}),
				collectionEvent(agentInventory(5)),
			},
			expect: map[string]nativeInvocationExpectation{
				"tool-result-coverage":    {1.0, "partial capture: coverage of recorded identifiable native starts only"},
				"subagent-trace-coverage": {nil, "unavailable: incomplete native agent evidence"},
				"subagent-fanout":         {nil, "unavailable: incomplete native agent evidence"},
			},
		},
		{
			name: "malformed inventory sources",
			events: []any{
				toolStart(0, "a", nil),
				invocationEvent("agent.message", 1, map[string]any{}, withProvenance("path", ""), withProvenance("attemptId", map[string]any{"b": 1, "a": 2})),
				invocationEvent("agent.message", 2, map[string]any{}, withProvenance("path", 7)),
				collectionEvent(map[string]any{"sources": []any{
					nil, "agent",
					map[string]any{"component": "agent", "phase": "agent", "path": "", "events": 1},
					map[string]any{"component": "agent", "phase": "agent", "path": "agent-stdio.log", "events": json.Number("1.5")},
					map[string]any{"component": "agent", "phase": "agent", "path": "agent-stdio.log", "events": 1},
					map[string]any{"component": "agent", "phase": "agent", "path": "agent-stdio.log", "events": 1},
				}}),
				collectionEvent(map[string]any{"sources": "none"}),
			},
		},
		{
			name: "absent agent component",
			events: []any{
				collectionEvent(map[string]any{"sources": []any{}, "absentComponents": []any{"agent"}}),
			},
			expect: map[string]nativeInvocationExpectation{
				"tool-result-coverage": {nil, "unavailable: native agent source not collected"},
				"recursion-depth":      {nil, "unavailable: native agent source not collected"},
			},
		},
		{
			name: "collection warnings for native path",
			events: []any{
				subagentStart(1, "i1", "a", 1, nil),
				childDone("subagent.completed", 2, "i1", "a", nil),
				map[string]any{"type": "session.collection_warning", "data": map[string]any{"path": "agent-stdio.log"}, "provenance": map[string]any{"component": "collector", "phase": "conclusion", "path": "usage/aw_session.jsonl"}},
				map[string]any{"type": "session.collection_warning", "data": map[string]any{"path": "other.log"}, "provenance": map[string]any{"component": "collector", "phase": "conclusion", "path": "usage/aw_session.jsonl"}},
			},
			expect: map[string]nativeInvocationExpectation{
				"subagent-trace-coverage": {1.0, "partial capture: coverage of recorded identifiable native starts only"},
				"recursion-depth":         {nil, "unavailable: incomplete native agent evidence"},
			},
		},
		{
			name: "scoped identities across attempts and sessions",
			events: []any{
				toolStart(1, "a", map[string]any{"sessionId": "s1"}),
				toolStart(1, "a", map[string]any{"sessionId": "s2"}),
				toolDone(2, "a", map[string]any{"sessionId": "s1", "output": "ok"}),
				invocationEvent("tool.execution_start", 3, map[string]any{"toolCallId": "z", "toolName": "bash"}, withProvenance("attemptId", map[string]any{"n": 1})),
				invocationEvent("tool.execution_start", 4, map[string]any{"toolCallId": "y", "toolName": "bash"}, withProvenance("path", 9)),
				invocationEvent("tool.execution_start", 5, map[string]any{"toolCallId": "x", "toolName": "bash"}, withProvenance("component", "collector")),
			},
		},
	}
}

func encodeNativeInvocationFixture(t *testing.T, fixture nativeInvocationFixture) json.RawMessage {
	t.Helper()
	events := fixture.events
	if events == nil {
		events = []any{}
	}
	encoded, err := json.Marshal(events)
	require.NoError(t, err)
	return encoded
}

func runJavaScriptInvocationEvidence(t *testing.T, sessions []json.RawMessage) []json.RawMessage {
	t.Helper()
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
	input, err := json.Marshal(sessions)
	require.NoError(t, err)
	script := `
const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { analyzeInvocationEvidence } = require(path.join(root, "invocation_evidence_graders.cjs"));
const sessions = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(sessions.map(session => {
  try {
    return analyzeInvocationEvidence(createSessionLookups(session));
  } catch (error) {
    return { error: String(error.message) };
  }
})));
`
	command := exec.Command(nodePath, permissionFlag, "--allow-fs-read="+runtimeDir, "--eval", script, runtimeDir)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var results []json.RawMessage
	require.NoError(t, json.Unmarshal(output, &results), "%s", output)
	require.Len(t, results, len(sessions))
	return results
}

func TestNativeInvocationGradersMatchJavaScript(t *testing.T) {
	fixtures := nativeInvocationFixtures()
	sessions := make([]json.RawMessage, len(fixtures))
	for index, fixture := range fixtures {
		sessions[index] = encodeNativeInvocationFixture(t, fixture)
	}
	jsResults := runJavaScriptInvocationEvidence(t, sessions)
	for index, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			var expected map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(jsResults[index], &expected), "%s", jsResults[index])
			require.NotContains(t, expected, "error")
			for _, id := range nativeInvocationGraderIDs {
				actual, err := gradeNativeInvocation(graderRunDefinition{ID: id, Source: "builtin"}, sessions[index])
				require.NoError(t, err)
				encoded, err := json.Marshal(actual)
				require.NoError(t, err)
				require.JSONEq(t, string(expected[id]), string(encoded), id)
			}
		})
	}
}

func TestNativeInvocationGradersIndependentExpectations(t *testing.T) {
	for _, fixture := range nativeInvocationFixtures() {
		t.Run(fixture.name, func(t *testing.T) {
			session := encodeNativeInvocationFixture(t, fixture)
			for id, want := range fixture.expect {
				actual, err := gradeNativeInvocation(graderRunDefinition{ID: id, Source: "builtin"}, session)
				require.NoError(t, err)
				require.Equal(t, want.value, actual["value"], id)
				message, hasMessage := actual["message"]
				if want.message == "" {
					require.False(t, hasMessage, "%s: unexpected message %v", id, message)
				} else {
					require.Equal(t, want.message, message, id)
				}
			}
		})
	}
}

func TestNativeInvocationGradersRejectMalformedSessions(t *testing.T) {
	payloads := []string{
		``,
		`{}`,
		`[1]`,
		`[{"type":1,"data":{},"provenance":{}}]`,
		`[{"type":"x","data":[],"provenance":{}}]`,
		`[{"type":"x","data":{},"provenance":null}]`,
		`[] []`,
	}
	for _, payload := range payloads {
		_, err := gradeNativeInvocation(graderRunDefinition{ID: "tool-result-coverage", Source: "builtin"}, json.RawMessage(payload))
		require.Error(t, err, payload)
	}
	_, err := gradeNativeInvocation(graderRunDefinition{ID: "tool-call-count", Source: "builtin"}, json.RawMessage(`[]`))
	require.Error(t, err)

	// The JavaScript runtime rejects the same structural failures before grading.
	jsResults := runJavaScriptInvocationEvidence(t, []json.RawMessage{json.RawMessage(`[1]`), json.RawMessage(`[{"type":"x","data":[],"provenance":{}}]`)})
	for _, result := range jsResults {
		require.Contains(t, string(result), "graders require an in-memory unified session event array")
	}
}
