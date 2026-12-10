package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func nativeContextMemoryEvent(eventType, data string) string {
	return `{"type":"` + eventType + `","data":{"agentId":"a","conversationId":"c",` + data + `},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl"}}`
}

// nativeContextMemoryRichEvents is annotated with each event's session index.
func nativeContextMemoryRichEvents() []string {
	inference := func(id, purpose string, input, output string) string {
		return nativeContextMemoryEvent("context.inference", `"callId":"`+id+`","purpose":"`+purpose+`","status":"completed","usage":{"inputTokens":`+input+`,"outputTokens":`+output+`,"inputTokensIncludeCache":true}`)
	}
	return []string{
		/* 0 */ `{"type":"context.coverage","data":{"inference":true,"taskInference":true,"compaction":true,"history":true,"actions":true},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl"}}`,
		/* 1 */ inference("c1", "task", "100", "10"),
		/* 2 */ nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t1","toolName":"read","input":{"path":"A"},"contextActionKind":"task"`),
		/* 3 */ nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t1","toolName":"read"`),
		/* 4 */ nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t2","toolName":"read","input":{"path":"B"},"contextActionKind":"task"`),
		/* 5 */ nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t2","toolName":"read"`),
		/* 6 */ nativeContextMemoryEvent("session.compaction_start", `"compactionId":"k1","preContextTokens":1000`),
		/* 7 */ inference("c2", "compaction", "900", "50"),
		/* 8 */ nativeContextMemoryEvent("session.compaction_end", `"compactionId":"k1","status":"success","postContextTokens":200,"summaryTokens":50,"durationMs":12.5`),
		/* 9 */ nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"h1","toolName":"history_search","input":{"q":"A"}`),
		/* 10 */ nativeContextMemoryEvent("history.retrieval", `"retrievalId":"r1","toolCallId":"h1","status":"success","mechanism":"search","matchCount":2,"returnedTokens":30,"durationMs":3,"truncated":false,"attributions":[{"callId":"c3","tokens":20}],"evidence":[{"id":"e1","sourceId":"s","sequence":2}],"sourceId":"s","sourceSequence":10`),
		/* 11 */ nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"h1","toolName":"history_search"`),
		/* 12 */ nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t3","toolName":"read","input":{"path":"A"},"contextActionKind":"task"`),
		/* 13 */ nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t3","toolName":"read"`),
		/* 14 */ nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t4","toolName":"read","input":{"path":"C"},"contextActionKind":"task"`),
		/* 15 */ nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t4","toolName":"read"`),
		/* 16 */ inference("c3", "task", "500", "5"),
		/* 17 */ nativeContextMemoryEvent("session.compaction_start", `"compactionId":"k2","preContextTokens":600`),
		/* 18 */ nativeContextMemoryEvent("session.compaction_end", `"compactionId":"k2","status":"failed","durationMs":4`),
		/* 19 */ nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"h2","toolName":"history_search","input":{"q":"B"}`),
		/* 20 */ nativeContextMemoryEvent("history.retrieval", `"retrievalId":"r2","toolCallId":"h2","status":"failed","mechanism":"search","returnedTokens":0,"durationMs":1,"truncated":true,"attributions":[],"evidence":[{"id":"e1","sourceId":"s","sequence":2},{"id":"e2","sourceId":"s","sequence":7}],"sourceId":"s","sourceSequence":12`),
		/* 21 */ nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"h2","toolName":"history_search"`),
	}
}

func nativeContextMemorySession(events []string) string {
	return "[" + strings.Join(events, ",") + "]"
}

func nativeContextMemoryFixtures() []nativeGraderParityFixture {
	rich := nativeContextMemoryRichEvents()
	replace := func(index int, event string) []string {
		events := slices.Clone(rich)
		events[index] = event
		return events
	}
	insert := func(index int, event string) []string {
		return slices.Insert(slices.Clone(rich), index, event)
	}
	return []nativeGraderParityFixture{
		{name: "empty", session: `[]`},
		{name: "rich", session: nativeContextMemorySession(rich)},
		{name: "conflicting-compaction-end", session: nativeContextMemorySession(append(slices.Clone(rich),
			nativeContextMemoryEvent("session.compaction_end", `"compactionId":"k1","status":"success","postContextTokens":201`)))},
		{name: "conflicting-compaction-start", session: nativeContextMemorySession(insert(7,
			nativeContextMemoryEvent("session.compaction_start", `"compactionId":"k1","preContextTokens":999`)))},
		{name: "duplicate-equivalent-numbers", session: nativeContextMemorySession(append(slices.Clone(rich),
			nativeContextMemoryEvent("session.compaction_end", `"compactionId":"k1","status":"success","postContextTokens":2e2,"summaryTokens":50.0,"durationMs":12.50`)))},
		{name: "loss-marker-fingerprint", session: nativeContextMemorySession(replace(4,
			nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t2","toolName":"read","input":{"path":"[truncated x"},"contextActionKind":"task"`)))},
		{name: "html-text-fingerprint", session: nativeContextMemorySession(replace(4,
			nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t2","toolName":"read","input":{"path":"<redacted>"},"contextActionKind":"task"`)))},
		{name: "reordered-keys-repeat", session: func() string {
			events := slices.Clone(rich)
			events[4] = nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t2","toolName":"read","input":{"path":"B","z":"\u2028\u0001"},"contextActionKind":"task"`)
			events[14] = nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t4","toolName":"read","input":{"z":"\u2028\u0001","path":"B"},"contextActionKind":"task"`)
			return nativeContextMemorySession(events)
		}()},
		{name: "conflicting-action-kind", session: nativeContextMemorySession(replace(13,
			nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t3","toolName":"read","contextActionKind":"polling"`)))},
		{name: "unclassified-action", session: nativeContextMemorySession(replace(14,
			nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t4","toolName":"read","input":{"path":"C"}`)))},
		{name: "spanning-action", session: func() string {
			events := slices.Insert(slices.Clone(rich), 10, nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t5","toolName":"read"`))
			events = slices.Insert(events, 6, nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t5","toolName":"read","input":{"path":"A"},"contextActionKind":"task"`))
			return nativeContextMemorySession(events)
		}()},
		{name: "spanning-earlier-boundary", session: func() string {
			// t5:D spans k1, so it must not count before k2 when t6:D follows k2.
			events := slices.Clone(rich)
			events[18] = nativeContextMemoryEvent("session.compaction_end", `"compactionId":"k2","status":"success","postContextTokens":100`)
			events = append(events,
				nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t6","toolName":"read","input":{"path":"D"},"contextActionKind":"task"`),
				nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t6","toolName":"read"`))
			events = slices.Insert(events, 9, nativeContextMemoryEvent("tool.execution_complete", `"toolCallId":"t5","toolName":"read"`))
			events = slices.Insert(events, 6, nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t5","toolName":"read","input":{"path":"D"},"contextActionKind":"task"`))
			return nativeContextMemorySession(events)
		}()},
		{name: "command-fingerprint", session: nativeContextMemorySession(replace(12,
			nativeContextMemoryEvent("tool.execution_start", `"toolCallId":"t3","toolName":"read","command":"cat A","mcpServerName":"fs","contextActionKind":"task"`)))},
		{name: "whitespace-identity", session: nativeContextMemorySession(replace(17,
			`{"type":"session.compaction_start","data":{"agentId":"a\u00a0","conversationId":"c","compactionId":"k2"},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl"}}`))},
		{name: "unstarted-compaction-end", session: nativeContextMemorySession(replace(17,
			nativeContextMemoryEvent("session.compaction_start", `"compactionId":"k3","preContextTokens":600`)))},
		{name: "overclaimed-attribution", session: nativeContextMemorySession(replace(10,
			nativeContextMemoryEvent("history.retrieval", `"retrievalId":"r1","toolCallId":"h1","status":"success","mechanism":"search","matchCount":0,"attributions":[{"callId":"c3","tokens":600}],"evidence":[{"id":"e1","sourceId":"t","sequence":2}],"sourceId":"s","sourceSequence":10`)))},
		{name: "missing-history-coverage", session: nativeContextMemorySession(replace(0,
			`{"type":"context.coverage","data":{"inference":true,"compaction":true,"history":false,"actions":true},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl"}}`))},
		{name: "incomplete-source", session: nativeContextMemorySession(append(slices.Clone(rich),
			`{"type":"session.collection_warning","data":{"path":"agent-session.jsonl"},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl"}}`))},
		{name: "large-counts", session: nativeContextMemorySession(replace(8,
			nativeContextMemoryEvent("session.compaction_end", `"compactionId":"k1","status":"success","postContextTokens":9007199254740991,"summaryTokens":9007199254740991,"durationMs":1e400`)))},
	}
}

type nativeContextMemoryConfigCase struct {
	name      string
	ids       []string
	config    map[string]any
	threshold *float64
}

func nativeContextMemoryConfigCases() []nativeContextMemoryConfigCase {
	observedIDs := make([]string, 0, len(nativeObservedContextMemoryIDs))
	for id := range nativeObservedContextMemoryIDs {
		observedIDs = append(observedIDs, id)
	}
	slices.Sort(observedIDs)
	windowIDs := []string{"post-compaction-repetition-rate", "post-compaction-recall-rate"}
	threshold := 0.5
	return []nativeContextMemoryConfigCase{
		{name: "default", ids: nativeContextMemoryGraderIDs},
		{name: "whole-run", ids: observedIDs, config: map[string]any{"evidence-mode": "whole-run"}},
		{name: "observed", ids: observedIDs, config: map[string]any{"evidence-mode": "observed"}},
		{name: "observed-threshold", ids: observedIDs[:1], config: map[string]any{"evidence-mode": "observed"}, threshold: &threshold},
		{name: "observed-unsupported", ids: append([]string{"actions-per-compaction"}, windowIDs...), config: map[string]any{"evidence-mode": "observed"}},
		{name: "invalid-mode", ids: observedIDs[:1], config: map[string]any{"evidence-mode": nil}},
		{name: "window-1", ids: windowIDs, config: map[string]any{"action-window": 1}},
		{name: "window-1000", ids: windowIDs, config: map[string]any{"action-window": 1000.0}},
		{name: "window-0", ids: windowIDs, config: map[string]any{"action-window": 0}},
		{name: "window-fraction", ids: windowIDs, config: map[string]any{"action-window": 1.5}},
		{name: "window-null", ids: windowIDs, config: map[string]any{"action-window": nil}},
		{name: "window-ignored", ids: []string{"compaction-count"}, config: map[string]any{"action-window": 0}},
	}
}

func TestNativeContextMemoryGradersMatchJavaScript(t *testing.T) {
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

	type oracleCase struct {
		Session json.RawMessage     `json:"session"`
		Grader  graderRunDefinition `json:"grader"`
	}
	var cases []oracleCase
	var labels []string
	for _, fixture := range nativeContextMemoryFixtures() {
		for _, configCase := range nativeContextMemoryConfigCases() {
			for _, id := range configCase.ids {
				cases = append(cases, oracleCase{
					Session: json.RawMessage(fixture.session),
					Grader:  graderRunDefinition{ID: id, Name: id, Source: "builtin", Config: configCase.config, Threshold: configCase.threshold},
				})
				labels = append(labels, fixture.name+"/"+configCase.name+"/"+id)
			}
		}
	}
	input, err := json.Marshal(cases)
	require.NoError(t, err)
	oracle := `
const fs = require("node:fs");
const path = require("node:path");
const { runBuiltinGrader } = require(path.join(process.argv[1], "trace_graders.cjs"));
const cases = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(cases.map(({ session, grader }) => runBuiltinGrader(grader.id, session, grader))));
`
	command := exec.Command(nodePath, permissionFlag, "--allow-fs-read="+runtimeDir, "--eval", oracle, runtimeDir)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var jsResults []map[string]any
	require.NoError(t, json.Unmarshal(output, &jsResults))
	require.Len(t, jsResults, len(cases))

	for index, testCase := range cases {
		t.Run(labels[index], func(t *testing.T) {
			js := jsResults[index]
			raw, err := gradeNativeContextMemory(testCase.Grader, testCase.Session)
			if err != nil {
				require.Equal(t, "error", js["status"])
				require.Equal(t, "grader "+testCase.Grader.ID+" runtime error: "+err.Error(), js["error"])
				return
			}
			require.NotEqual(t, "error", js["status"], "JavaScript error: %v", js["error"])
			expected := map[string]any{"value": js["value"]}
			for _, key := range []string{"message", "evidence"} {
				if value, ok := js[key]; ok {
					expected[key] = value
				}
			}
			expectedJSON, err := json.Marshal(expected)
			require.NoError(t, err)
			actualJSON, err := json.Marshal(raw)
			require.NoError(t, err)
			require.JSONEq(t, string(expectedJSON), string(actualJSON))
		})
	}
}

// Expectations below are derived by hand from the annotated rich fixture.
func TestNativeContextMemoryRichFixtureValues(t *testing.T) {
	session := json.RawMessage(nativeContextMemorySession(nativeContextMemoryRichEvents()))
	grade := func(id string, config map[string]any) map[string]any {
		raw, err := gradeNativeContextMemory(graderRunDefinition{ID: id, Source: "builtin", Config: config}, session)
		require.NoError(t, err, id)
		return raw
	}
	expected := map[string]any{
		"compaction-count":                  1.0,
		"compaction-failure-rate":           0.5,
		"compaction-overhead-ratio":         950.0 / 1565.0,
		"compaction-retention-ratio":        0.2,
		"compaction-tokens-reclaimed":       800.0,
		"actions-per-compaction":            4.0,
		"compaction-summary-tokens":         nil,
		"compaction-latency":                16.5,
		"history-retrieval-count":           2.0,
		"history-retrieval-hit-rate":        0.5,
		"history-retrieval-failure-rate":    0.5,
		"history-retrieval-tokens":          30.0,
		"history-retrieval-overhead":        20.0 / 1500.0,
		"history-retrieval-redundancy-rate": 1.0 / 3.0,
		"history-retrieval-latency":         4.0,
		"history-retrieval-truncation-rate": 0.5,
		"history-retrieval-depth":           23.0 / 3.0,
		// Boundary k1 (index 8): before {t2:B, t1:A}; after t3:A repeats, t4:C does not.
		"post-compaction-repetition-rate": 0.5,
		// Retrieval h1 starts at 9, before the last windowed action at 15.
		"post-compaction-recall-rate": 1.0,
	}
	for _, id := range nativeContextMemoryGraderIDs {
		require.Contains(t, expected, id)
		require.Equal(t, expected[id], grade(id, nil)["value"], id)
	}
	require.Equal(t, "Actual summary token counts are unavailable.", grade("compaction-summary-tokens", nil)["message"])
	// With a one-action window, t2:B precedes and t3:A follows: no repetition.
	require.InDelta(t, 0.0, grade("post-compaction-repetition-rate", map[string]any{"action-window": 1})["value"], 0)

	observed := grade("compaction-count", map[string]any{"evidence-mode": "observed"})
	require.Equal(t, map[string]any{
		"value":    1.0,
		"evidence": map[string]any{"mode": "observed", "interpretation": "lower-bound", "sampleSize": 2},
	}, observed)
	observed = grade("compaction-summary-tokens", map[string]any{"evidence-mode": "observed"})
	require.InDelta(t, 50.0, observed["value"], 0)
	require.Equal(t, 1, observed["evidence"].(map[string]any)["sampleSize"])
}
