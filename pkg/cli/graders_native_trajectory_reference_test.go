package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func nativeTrajRefSession(t *testing.T, ir any, extra ...string) string {
	t.Helper()
	encoded, err := json.Marshal(ir)
	require.NoError(t, err)
	events := append([]string{}, extra...)
	events = append(events, `{"type":"trajectory.ir","data":`+string(encoded)+`,"provenance":{"component":"agent","phase":"agent","path":"trajectory.json"}}`)
	return "[" + strings.Join(events, ",") + "]"
}

func nativeTrajRefToolEvent(eventType, data string) string {
	return `{"type":"` + eventType + `","data":` + data + `,"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl"}}`
}

func nativeTrajRefFixtures(t *testing.T) []nativeGraderParityFixture {
	t.Helper()
	longPath := "src/" + strings.Repeat("deeply/nested/", 10) + "file.go"
	manyStates := make([]any, nativeMaxTrajectoryItems+1)
	for index := range manyStates {
		manyStates[index] = "s"
	}
	projectedCalls := []string{
		nativeTrajRefToolEvent("tool.execution_start", `{"toolName":"search","toolCallId":"a","input":{"query":"x","limit":3}}`),
		nativeTrajRefToolEvent("tool.execution_complete", `{"toolName":"search","toolCallId":"a","success":true}`),
		nativeTrajRefToolEvent("tool.execution_start", `{"toolName":"view","toolCallId":"b","command":"cat a"}`),
		nativeTrajRefToolEvent("tool.execution_complete", `{"toolName":"view","toolCallId":"b","success":true}`),
		nativeTrajRefToolEvent("tool.execution_start", `{"toolName":"edit","toolCallId":"c","input":{"path":"a"}}`),
		nativeTrajRefToolEvent("tool.execution_complete", `{"toolName":"edit","toolCallId":"c","success":false}`),
	}
	fixtures := []struct {
		name  string
		ir    any
		extra []string
	}{
		{name: "empty", ir: map[string]any{}},
		{name: "grounding", ir: map[string]any{"actions": []any{
			map[string]any{"id": "a1", "validAtIssueTime": true},
			map[string]any{"validAtIssueTime": false},
			map[string]any{"id": "", "validAtIssueTime": false},
			map[string]any{"id": "a4", "validAtIssueTime": false},
			map[string]any{"id": "a5", "validAtIssueTime": false},
			map[string]any{"id": "a6", "validAtIssueTime": false},
			map[string]any{"id": "a7", "validAtIssueTime": false},
		}}},
		{name: "grounding-malformed", ir: map[string]any{"actions": []any{map[string]any{"validAtIssueTime": "yes"}}}},
		{name: "tool-wise-tie-and-divergence", ir: map[string]any{
			"reference": map[string]any{"toolCalls": []any{
				map[string]any{"name": "search", "arguments": map[string]any{"q": "x", "n": 1, "deep": map[string]any{"b": []any{1, "two"}, "a": nil}, "w": true}},
				map[string]any{"name": "view"},
				map[string]any{"name": "edit", "arguments": nil},
			}},
			"toolCalls": []any{
				map[string]any{"name": "view", "eventIndex": 5},
				map[string]any{"name": "search", "eventIndex": 2, "arguments": map[string]any{"q": "y", "n": 1.0, "deep": map[string]any{"a": nil, "b": []any{1, "two"}}, "w": false}},
				map[string]any{"name": "test", "eventIndex": 9},
			},
		}},
		{name: "tool-wise-quarter-credit", ir: map[string]any{
			"reference": map[string]any{"toolCalls": []any{map[string]any{"name": "s", "arguments": map[string]any{"a": 1, "b": 2, "c": 3, "d": 4}}}},
			"toolCalls": []any{map[string]any{"name": "s", "arguments": map[string]any{"a": 1}}},
		}},
		{name: "tool-wise-mixed-index", ir: map[string]any{
			"reference": map[string]any{"toolCalls": []any{map[string]any{"name": "s"}}},
			"toolCalls": []any{map[string]any{"name": "s", "eventIndex": 1}, map[string]any{"name": "s"}},
		}},
		{name: "tool-wise-malformed-reference", ir: map[string]any{
			"reference": map[string]any{"toolCalls": []any{map[string]any{"name": "s", "arguments": []any{}}}},
			"toolCalls": []any{},
		}},
		{name: "projected-tool-calls", ir: map[string]any{
			"reference": map[string]any{"toolCalls": []any{
				map[string]any{"name": "search", "arguments": map[string]any{"query": "x"}},
				map[string]any{"name": "view", "arguments": map[string]any{"command": "cat a"}},
				map[string]any{"name": "edit"},
				map[string]any{"name": "test"},
			}},
		}, extra: projectedCalls},
		{name: "ndtw", ir: map[string]any{
			"reference": map[string]any{"states": []any{"a", "b", "c", "d"}},
			"events": []any{
				map[string]any{"kind": "state_change", "ref": "a"},
				map[string]any{"kind": "tool"},
				map[string]any{"kind": "state_change", "ref": "x"},
				map[string]any{"kind": "state_change", "ref": "c"},
				map[string]any{"kind": "state_change", "ref": "c"},
				map[string]any{"kind": "state_change", "ref": "y"},
				map[string]any{"kind": "state_change", "ref": "z"},
			},
		}},
		{name: "ndtw-far", ir: map[string]any{
			"reference": map[string]any{"states": []any{"a", "b", "c"}},
			"events":    []any{map[string]any{"kind": "state_change", "ref": "q"}, map[string]any{"kind": "state_change", "ref": "r"}, map[string]any{"kind": "state_change", "ref": "s"}, map[string]any{"kind": "state_change", "ref": "t"}, map[string]any{"kind": "state_change", "ref": "u"}, map[string]any{"kind": "state_change", "ref": "v"}, map[string]any{"kind": "state_change", "ref": "w"}},
		}},
		{name: "ndtw-missing-ref", ir: map[string]any{
			"reference": map[string]any{"states": []any{"a"}},
			"events":    []any{map[string]any{"kind": "state_change"}},
		}},
		{name: "ndtw-session-events", ir: map[string]any{"reference": map[string]any{"states": []any{"a"}}}, extra: projectedCalls},
		{name: "code-files", ir: map[string]any{
			"reference": map[string]any{"patch": map[string]any{"files": []any{"./src/a.go", map[string]any{"path": "/src/b.go"}, "\u00a0src/c.go ", "src/a.go"}}},
			"resources": []any{
				map[string]any{"kind": "file", "uri": "src/a.go"},
				map[string]any{"kind": "file", "uri": "\u0085src/c.go"},
				map[string]any{"kind": "url", "uri": "src/b.go"},
			},
			"actions": []any{
				map[string]any{"type": "read", "consequential": false, "target": "src/a.go"},
				map[string]any{"type": "inspect", "consequential": false, "target": longPath},
				map[string]any{"type": "read", "consequential": false, "target": "README.md"},
				map[string]any{"type": "search", "consequential": false},
				map[string]any{"type": "read", "consequential": true},
				map[string]any{"type": "edit", "consequential": true, "target": "src/b.go"},
				map[string]any{"type": "edit", "consequential": true, "target": longPath + "x"},
				map[string]any{"type": "edit", "consequential": true, "target": "///src/b.go"},
			},
		}},
		{name: "code-missing-path", ir: map[string]any{"reference": map[string]any{"patch": map[string]any{"files": []any{map[string]any{"name": "a"}}}}}},
		{name: "code-malformed-actions", ir: map[string]any{
			"reference": map[string]any{"patch": map[string]any{"files": []any{"a"}}},
			"resources": []any{"a"},
			"actions":   []any{map[string]any{"type": " ", "consequential": false}},
		}},
		{name: "code-edit-not-consequential", ir: map[string]any{
			"reference": map[string]any{"patch": map[string]any{"files": []any{"a"}}},
			"actions":   []any{map[string]any{"type": "edit", "consequential": false, "target": "a"}, map[string]any{"type": "read", "consequential": "no"}},
		}},
		{name: "process-indexed", ir: map[string]any{"toolCalls": []any{
			map[string]any{"name": "test", "eventIndex": 30},
			map[string]any{"name": "plan", "eventIndex": 1},
			map[string]any{"name": "edit", "eventIndex": 20},
			map[string]any{"name": "edit", "eventIndex": 10},
		}}},
		{name: "process-duplicate-index", ir: map[string]any{"toolCalls": []any{map[string]any{"name": "a", "eventIndex": 1}, map[string]any{"name": "b", "eventIndex": 1}}}},
		{name: "oversized-reference", ir: map[string]any{"reference": map[string]any{"states": manyStates}, "actions": []any{map[string]any{"validAtIssueTime": true}}}},
	}
	result := make([]nativeGraderParityFixture, 0, len(fixtures))
	for _, fixture := range fixtures {
		result = append(result, nativeGraderParityFixture{name: fixture.name, session: nativeTrajRefSession(t, fixture.ir, fixture.extra...)})
	}
	return result
}

func nativeTrajRefDefinitions() []graderRunDefinition {
	definitions := make([]graderRunDefinition, 0, len(nativeTrajectoryReferenceGraderIDs)+5)
	for _, id := range nativeTrajectoryReferenceGraderIDs {
		definitions = append(definitions, graderRunDefinition{ID: id, Source: "builtin"})
	}
	model := func(model any) graderRunDefinition {
		return graderRunDefinition{ID: "process-alignment-fitness", Source: "builtin", Config: map[string]any{"model": model}}
	}
	return append(definitions,
		model(map[string]any{"start": "plan", "end": "test", "transitions": map[string]any{"plan": []any{"edit"}, "edit": []any{"edit", "test"}}}),
		model(map[string]any{"start": "search", "end": "edit", "transitions": map[string]any{"search": []string{"view"}, "1": []any{"x"}, "0": []any{"y"}}}),
		model(map[string]any{"start": "plan", "end": "test", "transitions": map[string]any{"plan": []any{""}}}),
		model(map[string]any{"start": "", "end": "test", "transitions": map[string]any{}}),
		model("not a model"),
	)
}

func TestNativeTrajectoryReferenceGradersMatchJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	require.NoError(t, err)

	fixtures := nativeTrajRefFixtures(t)
	definitions := nativeTrajRefDefinitions()
	jsResults := runJavaScriptBuiltinGraders(t, node, flag, fixtures, definitions)
	for i, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			for j, definition := range definitions {
				t.Run(fmt.Sprintf("%d-%s", j, definition.ID), func(t *testing.T) {
					var expected struct {
						Value   *float64 `json:"value"`
						Status  string   `json:"status"`
						Message *string  `json:"message"`
						Details *string  `json:"details"`
						Error   string   `json:"error"`
					}
					require.NoError(t, json.Unmarshal(jsResults[i][j], &expected))
					require.Empty(t, expected.Error)

					raw, err := gradeNativeTrajectoryReference(definition, json.RawMessage(fixture.session))
					require.NoError(t, err)
					value, hasValue := raw["value"].(float64)
					if expected.Value == nil {
						require.False(t, hasValue, "native value %v", raw["value"])
						require.Contains(t, raw, "passed")
						require.Nil(t, raw["passed"])
					} else {
						require.True(t, hasValue)
						require.Equal(t, math.Float64bits(*expected.Value), math.Float64bits(value), "value %v vs %v", *expected.Value, value)
					}
					message, _ := raw["message"].(string)
					details, _ := raw["details"].(string)
					require.Equal(t, expected.Message != nil, raw["message"] != nil)
					require.Equal(t, expected.Details != nil, raw["details"] != nil)
					if expected.Message != nil {
						require.Equal(t, *expected.Message, message)
					}
					if expected.Details != nil {
						require.Equal(t, *expected.Details, details)
					}
				})
			}
		})
	}
}

func TestNativeTrajectoryNdtwProductionMatchesJavaScriptForFmaSensitiveInput(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	require.NoError(t, err)

	var referenceLength, distance int
	foundSensitiveInput := false
	for length := 1; length <= 97 && !foundSensitiveInput; length++ {
		for candidateDistance := 0; candidateDistance <= 3*length+5; candidateDistance++ {
			input := -float64(candidateDistance) / float64(length)
			if math.Float64bits(nativeTrajRefFdlibmExp(input, true)) != math.Float64bits(nativeTrajRefFdlibmExp(input, false)) {
				referenceLength, distance = length, candidateDistance
				foundSensitiveInput = true
				break
			}
		}
	}
	require.True(t, foundSensitiveInput, "expected an exp input where fused and non-fused results differ")

	referenceStates := make([]any, referenceLength)
	for index := range referenceStates {
		referenceStates[index] = "a"
	}
	observedLength := max(referenceLength, distance)
	observedStates := make([]any, observedLength)
	for index := range observedStates {
		observedStates[index] = "a"
		if distance > referenceLength || index < distance {
			observedStates[index] = "b"
		}
	}
	events := make([]any, len(observedStates))
	for index, state := range observedStates {
		events[index] = map[string]any{"kind": "state_change", "ref": state}
	}
	fixture := nativeGraderParityFixture{
		name:    "fma-sensitive-ndtw",
		session: nativeTrajRefSession(t, map[string]any{"reference": map[string]any{"states": referenceStates}, "events": events}),
	}
	definition := graderRunDefinition{ID: "trajectory-ndtw", Source: "builtin"}
	expected := runJavaScriptBuiltinGraders(t, node, flag, []nativeGraderParityFixture{fixture}, []graderRunDefinition{definition})
	var oracle struct {
		Value   *float64 `json:"value"`
		Details string   `json:"details"`
	}
	require.NoError(t, json.Unmarshal(expected[0][0], &oracle))
	require.NotNil(t, oracle.Value)
	require.Equal(t, fmt.Sprintf("referenceStates=%d observedStates=%d dtwDistance=%d", referenceLength, observedLength, distance), oracle.Details)

	actual, err := gradeNativeTrajectoryReference(definition, json.RawMessage(fixture.session))
	require.NoError(t, err)
	value, ok := actual["value"].(float64)
	require.True(t, ok)
	require.Equal(t, math.Float64bits(*oracle.Value), math.Float64bits(value),
		"production trajectory-ndtw must match the V8 oracle for DTW distance %d and reference length %d", distance, referenceLength)
	require.Equal(t, oracle.Details, actual["details"])
}

func TestNativeTrajectoryReferenceRejectsInvalidSession(t *testing.T) {
	for _, payload := range []string{`{}`, `[{"type":"x","data":{}}]`, `[`} {
		_, err := gradeNativeTrajectoryReference(graderRunDefinition{ID: "grounding-accuracy", Source: "builtin"}, json.RawMessage(payload))
		require.Error(t, err, payload)
	}
	_, err := gradeNativeTrajectoryReference(graderRunDefinition{ID: "recurrence-rate", Source: "builtin"}, json.RawMessage(`[]`))
	require.ErrorContains(t, err, "unsupported")
}

func TestNativeTrajectoryReferenceExpMatchesJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	var inputs []float64
	for n := 1; n <= 97; n++ {
		for d := 0; d <= 3*n+5; d++ {
			inputs = append(inputs, -float64(d)/float64(n))
		}
	}
	inputs = append(inputs, -0.3, 0.2, -1e-9, -700, -745.5, -800, 1, 709, 710, math.Copysign(0, -1))
	encoded, err := json.Marshal(inputs)
	require.NoError(t, err)
	script := `const xs = JSON.parse(require("node:fs").readFileSync(0, "utf8")); const b = new DataView(new ArrayBuffer(8)); process.stdout.write(JSON.stringify({v8: process.versions.v8, bits: xs.map(x => { b.setFloat64(0, Math.exp(x)); return b.getBigUint64(0).toString(); })}));`
	command := exec.Command(node, "--eval", script)
	command.Stdin = strings.NewReader(string(encoded))
	output, err := command.Output()
	require.NoError(t, err)
	var oracle struct {
		V8   string   `json:"v8"`
		Bits []string `json:"bits"`
	}
	require.NoError(t, json.Unmarshal(output, &oracle))
	require.Len(t, oracle.Bits, len(inputs))
	for index, input := range inputs {
		expected, err := strconv.ParseUint(oracle.Bits[index], 10, 64)
		require.NoError(t, err)
		require.Equal(t, expected, math.Float64bits(nativeTrajRefExp(input)), "exp(%v) on V8 %s", input, oracle.V8)
	}
}

func TestNativeTrajectoryReferenceToFixed2(t *testing.T) {
	for value, expected := range map[float64]string{0: "0.00", 0.625: "0.63", 0.125: "0.13", 1.005: "1.00", 2.5: "2.50", 4999.995: "4999.99", 12.345: "12.35"} {
		require.Equal(t, expected, nativeTrajRefToFixed2(value), "%v", value)
	}
}
