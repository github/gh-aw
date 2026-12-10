//go:build !integration

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type trajectoryStatsFixture struct {
	name    string
	session string
}

func trajectoryStatsEvent(eventType, component, phase string, data string) string {
	return fmt.Sprintf(`{"type":%q,"data":%s,"provenance":{"component":%q,"phase":%q,"path":"agent-stdio.log"}}`, eventType, data, component, phase)
}

func trajectoryStatsSession(events ...string) string {
	return "[" + strings.Join(events, ",") + "]"
}

func trajectoryStatsIR(ir string) string {
	return trajectoryStatsEvent("trajectory.ir", "agent", "agent", ir)
}

func trajectoryStatsFixtures() []trajectoryStatsFixture {
	repeat := func(item string, count int) string {
		items := make([]string, count)
		for index := range items {
			items[index] = item
		}
		return "[" + strings.Join(items, ",") + "]"
	}
	fixtures := []trajectoryStatsFixture{
		{name: "empty", session: "[]"},
		{name: "coerced-state-order", session: trajectoryStatsSession(trajectoryStatsIR(`{
			"events":[{"index":"4"},{"index":null},{"index":[2]},{"index":" 0x3 "},{"index":{}},{"index":"1e0"},"bad",{"index":true}],
			"states":["a",{"id":"b","firstEventIndex":"4"},{"id":"a","firstEventIndex":null},{"id":"c","firstEventIndex":[2]},
				{"id":"b","firstEventIndex":"0x3"},{"id":""},{"id":7},{"id":"a","firstEventIndex":"Infinity"},{"id":"d","firstEventIndex":1e400},
				"",{"id":"c","firstEventIndex":"1e0"},{"id":"a","firstEventIndex":-0},{"id":"b","firstEventIndex":"0b11"},{"id":"a","firstEventIndex":"  12  "}]
		}`))},
		{name: "recurrence-lines", session: trajectoryStatsSession(trajectoryStatsIR(`{"states":["a","b","a","b","c","c","c","a","b","a","b","d","d","a"]}`))},
		{name: "no-recurrence", session: trajectoryStatsSession(trajectoryStatsIR(`{"states":["a","b","c","d","e"]}`))},
		{name: "two-states", session: trajectoryStatsSession(trajectoryStatsIR(`{"states":["a","a"]}`))},
		{name: "event-symbols", session: trajectoryStatsSession(trajectoryStatsIR(`{"events":[
			{"kind":"tool_call","ref":"read","index":5},{"kind":"tool_call","ref":"","index":"2"},{"kind":"message","index":null},
			{"kind":"tool_call","ref":"read"},{"kind":"tool_call","ref":7,"index":1},{"kind":""},{"kind":"message","index":"x"},
			{"kind":"observation","index":3},{"kind":"tool_call","ref":"write","index":3},{"kind":"message","index":4}]}`))},
		{name: "single-symbol", session: trajectoryStatsSession(trajectoryStatsIR(`{"events":[{"kind":"a"},{"kind":"a"},{"kind":"a"}]}`))},
		{name: "oversized-states", session: trajectoryStatsSession(trajectoryStatsIR(`{"states":` + repeat(`"s"`, nativeMaxTrajectoryItems+1) + `}`))},
		{name: "oversized-reference", session: trajectoryStatsSession(trajectoryStatsIR(`{"states":["a","b"],"reference":{"steps":` + repeat(`1`, nativeMaxTrajectoryItems+1) + `,"other":[1]}}`))},
		{name: "oversized-patch-files", session: trajectoryStatsSession(trajectoryStatsIR(`{"states":["a","b"],"reference":{"patch":{"files":` + repeat(`1`, nativeMaxTrajectoryItems+1) + `}}}`))},
		{name: "oversized-session-tool-calls", session: func() string {
			events := make([]string, 0, nativeMaxTrajectoryItems+1)
			for range nativeMaxTrajectoryItems + 1 {
				events = append(events, trajectoryStatsEvent("tool.execution_start", "agent", "agent", `{"toolName":"x"}`))
			}
			return trajectoryStatsSession(events...)
		}()},
		{name: "explicit-null-tool-calls", session: trajectoryStatsSession(
			trajectoryStatsEvent("tool.execution_start", "agent", "agent", `{"toolName":"x","toolCallId":"1","input":{"b":1}}`),
			trajectoryStatsIR(`{"toolCalls":null,"events":null,"states":["a","b","a","b"]}`))},
		{name: "session-events-and-checkpoints", session: trajectoryStatsSession(
			`{"type":"session.checkpoint","data":{},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl"}}`,
			trajectoryStatsEvent("session.checkpoint", "agent", "agent", `{}`),
			trajectoryStatsEvent("session.checkpoint", "agent", "agent", `{"step_type":"other"}`),
			trajectoryStatsEvent("tool.execution_start", "agent", "agent", `{"toolName":"bash","toolCallId":"1","command":"ls"}`),
			trajectoryStatsEvent("tool.execution_complete", "agent", "agent", `{"toolName":"bash","toolCallId":"1","success":true}`),
			trajectoryStatsEvent("assistant.message", "agent", "agent", `{}`),
			trajectoryStatsEvent("assistant.message", "harness", "agent", `{}`),
			trajectoryStatsEvent("assistant.message", "agent", "detection", `{}`),
			trajectoryStatsEvent("tool.execution_start", "agent", "agent", `{"toolName":"bash","toolCallId":"2"}`),
			trajectoryStatsEvent("assistant.message", "agent", "agent", `{}`),
			trajectoryStatsEvent("tool.execution_start", "agent", "agent", `{"toolName":"bash","toolCallId":"3"}`),
		)},
		{name: "gateway-reconciliation", session: trajectoryStatsSession(
			`{"type":"harness.attempt","data":{"attemptId":"startup:1:harness:1","attempt":1,"layer":"harness"},"provenance":{"component":"harness","phase":"agent","path":"h.jsonl"}}`,
			`{"type":"harness.attempt","data":{"attemptId":"startup:1:harness:2","attempt":2,"layer":"harness","strategy":"resume"},"provenance":{"component":"harness","phase":"agent","path":"h.jsonl"}}`,
			`{"type":"harness.retry","data":{"attemptResults":[{"attemptId":"r1","attempt":1},{"attempt":0},"x"],"startupAttemptResults":[{"attemptId":"s1","attempt":2,"startedAt":5}]},"provenance":{"component":"harness","phase":"agent","path":"h.jsonl"}}`,
			`{"type":"tool.execution_start","data":{"toolName":"github-get_issue","toolCallId":"7","mcpServerName":"github","sessionId":"s","input":{"n":1}},"provenance":{"component":"agent","phase":"agent","path":"events.jsonl","attemptId":"startup:1:harness:2"}}`,
			`{"type":"tool.execution_complete","data":{"toolName":"github-get_issue","toolCallId":"7","sessionId":"s","isError":false,"name":"renamed"},"provenance":{"component":"agent","phase":"agent","path":"events.jsonl","attemptId":"startup:1:harness:2"}}`,
			`{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"get_issue","rpcId":7,"sessionId":"s"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl","attemptId":"startup:1:harness:2"}}`,
			`{"type":"mcp.rpc.response","data":{"serverName":"github","rpcId":7,"sessionId":"s"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl","attemptId":"startup:1:harness:2"}}`,
			`{"type":"mcp.rpc.request","data":{"serverName":"github","method":"tools/list","rpcId":8},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.rpc.response","data":{"serverName":"github","rpcId":8},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"search"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.rpc.request","data":{"serverName":"github","toolName":"list"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.rpc.response","data":{"serverName":"github","toolName":"list","result":1},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.rpc.response","data":{"serverName":"github"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.tool_call","data":{"serverName":"other","toolName":"go","toolCallId":"9"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
			`{"type":"mcp.tool_call","data":{"serverName":"other","toolName":"go","toolCallId":"9","status":"error"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`,
		)},
	}
	random := rand.New(rand.NewSource(7))
	for index := range 40 {
		var events []string
		alphabet := 1 + random.Intn(5)
		for range random.Intn(30) {
			switch random.Intn(6) {
			case 0:
				events = append(events, trajectoryStatsEvent("tool.execution_start", "agent", "agent", fmt.Sprintf(`{"toolName":"t%d","toolCallId":"%d"}`, random.Intn(3), random.Intn(4))))
			case 1:
				events = append(events, trajectoryStatsEvent("tool.execution_complete", "agent", "agent", fmt.Sprintf(`{"toolName":"t%d","toolCallId":"%d"}`, random.Intn(3), random.Intn(4))))
			case 2:
				events = append(events, fmt.Sprintf(`{"type":"mcp.tool_call","data":{"serverName":"s","toolName":"t%d","toolCallId":"%d"},"provenance":{"component":"gateway","phase":"agent","path":"rpc.jsonl"}}`, random.Intn(3), random.Intn(4)))
			default:
				events = append(events, trajectoryStatsEvent(fmt.Sprintf("kind.%d", random.Intn(alphabet)), "agent", "agent", `{}`))
			}
		}
		if random.Intn(3) > 0 {
			var states, irEvents []string
			for position := range random.Intn(60) {
				state := fmt.Sprintf(`"s%d"`, random.Intn(alphabet+1))
				if random.Intn(2) == 0 {
					state = fmt.Sprintf(`{"id":"s%d","firstEventIndex":%d}`, random.Intn(alphabet+1), random.Intn(40))
				}
				states = append(states, state)
				irEvents = append(irEvents, fmt.Sprintf(`{"index":%d,"kind":"tool_call","ref":"r%d"}`, (position*7)%40, random.Intn(alphabet+1)))
			}
			events = append(events, trajectoryStatsIR(fmt.Sprintf(`{"states":[%s],"events":[%s]}`, strings.Join(states, ","), strings.Join(irEvents, ","))))
		}
		fixtures = append(fixtures, trajectoryStatsFixture{name: fmt.Sprintf("random-%d", index), session: trajectoryStatsSession(events...)})
	}
	return fixtures
}

func TestNativeTrajectoryStatsMatchJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	if err != nil {
		t.Skip(err.Error())
	}
	runtimeDir, err := stageGraderRuntime(t.TempDir())
	require.NoError(t, err)
	fixtures := trajectoryStatsFixtures()
	sessions := make([]json.RawMessage, len(fixtures))
	for index, fixture := range fixtures {
		require.True(t, json.Valid([]byte(fixture.session)), fixture.name)
		sessions[index] = json.RawMessage(fixture.session)
	}
	input, err := json.Marshal(map[string]any{"sessions": sessions, "graders": nativeTrajectoryStatsGraderIDs})
	require.NoError(t, err)
	oracle := `
const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { TRAJECTORY_GRADERS } = require(path.join(root, "trajectory_graders.cjs"));
const input = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(input.sessions.map(session => {
  const { trace } = createSessionLookups(session);
  return {
    trace: { toolCalls: trace.toolCalls, trajectoryIR: trace.trajectoryIR },
    results: input.graders.map(id => TRAJECTORY_GRADERS[id](trace, {})),
  };
})));
`
	command := exec.Command(node, flag, "--allow-fs-read="+runtimeDir, "--eval", oracle, runtimeDir)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var expected []struct {
		Trace   json.RawMessage   `json:"trace"`
		Results []json.RawMessage `json:"results"`
	}
	require.NoError(t, json.Unmarshal(output, &expected))
	require.Len(t, expected, len(fixtures))

	canonical := func(raw []byte) string {
		decoded, err := nativeTrajStatsDecode(raw)
		require.NoError(t, err)
		return nativeTrajStatsStringify(decoded)
	}
	for index, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			trace, err := nativeTrajectoryTraceFromSession(sessions[index])
			require.NoError(t, err)
			require.Equal(t, canonical(expected[index].Trace), nativeTrajStatsStringify(trace), "trace projection")
			for graderIndex, id := range nativeTrajectoryStatsGraderIDs {
				result, err := gradeNativeTrajectoryStats(graderRunDefinition{ID: id, Source: "builtin"}, sessions[index])
				require.NoError(t, err)
				encoded, err := json.Marshal(result)
				require.NoError(t, err)
				require.Equal(t, canonical(expected[index].Results[graderIndex]), canonical(encoded), id)
			}
		})
	}
}

func TestNativeTrajectoryStatsUnsupportedInputs(t *testing.T) {
	for name, session := range map[string]string{
		"lone-surrogate":            trajectoryStatsSession(trajectoryStatsIR(`{"states":["\ud800","\ud801","\ud800","\ud801"]}`)),
		"ambiguous-reference-order": trajectoryStatsSession(trajectoryStatsIR(`{"reference":{"a":` + "[" + strings.Repeat("1,", nativeMaxTrajectoryItems) + `1],"b":[` + strings.Repeat("1,", nativeMaxTrajectoryItems) + "1]}}")),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := gradeNativeTrajectoryStats(graderRunDefinition{ID: "recurrence-rate", Source: "builtin"}, json.RawMessage(session))
			require.ErrorIs(t, err, errNativeTrajectoryUnsupported)
		})
	}
	_, err := gradeNativeTrajectoryStats(graderRunDefinition{ID: "recurrence-rate", Source: "builtin"}, json.RawMessage(`[{"type":"x","data":{}}]`))
	require.ErrorContains(t, err, "ERR_GRADER_SESSION_INVALID")
}

func TestNativeTrajectoryStatsNumericHelpersMatchJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	values := []float64{0, 0.03125, 0.00005, 1.00005, 2.5, 0.99995, 1234.56785, 1e-7, 1e21, 123.456e20}
	ratios := make([]float64, 0, 4000)
	for total := 1; total <= 60; total++ {
		for count := 1; count <= total; count++ {
			ratios = append(ratios, float64(total)/float64(count))
		}
	}
	for n := 2; n <= nativeMaxTrajectoryItems; n += 7 {
		ratios = append(ratios, float64(n))
	}
	texts := []string{"", " 12 ", "0x1F", "0b101", "0o17", "-0x1", "1e3", ".5", "5.", "+.5e-1", "Infinity", "-Infinity", "infinity", "1_0", "\u00a07\ufeff", "1 2", "0x", "12abc"}
	input, err := json.Marshal(map[string]any{"values": values, "ratios": ratios, "strings": texts, "arrays": []any{[]any{}, []any{"3"}, []any{nil}, []any{1, 2}, []any{[]any{4}}}})
	require.NoError(t, err)
	command := exec.Command(node, "--eval", `
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify({
  fixed: input.values.map(value => value.toFixed(4)),
  log: input.ratios.map(value => [Math.log(value), Math.log2(value)]),
  strings: input.strings.map(value => String(Number(value))),
  arrays: input.arrays.map(value => String(Number(value))),
  numbers: input.values.concat(input.ratios.slice(0, 50)).map(value => String(value)),
}));
`)
	command.Stdin = bytes.NewReader(input)
	output, err := command.Output()
	require.NoError(t, err)
	var expected struct {
		Fixed   []string     `json:"fixed"`
		Log     [][2]float64 `json:"log"`
		Strings []string     `json:"strings"`
		Arrays  []string     `json:"arrays"`
		Numbers []string     `json:"numbers"`
	}
	require.NoError(t, json.Unmarshal(output, &expected))
	for index, value := range values {
		require.Equal(t, expected.Fixed[index], nativeTrajStatsToFixed4(value), "toFixed(%v)", value)
	}
	for index, value := range ratios {
		require.Equal(t, math.Float64bits(expected.Log[index][0]), math.Float64bits(nativeTrajStatsLog(value)), "log(%v)", value)
		require.Equal(t, math.Float64bits(expected.Log[index][1]), math.Float64bits(nativeTrajStatsLog2(value)), "log2(%v)", value)
	}
	for index, value := range texts {
		require.Equal(t, expected.Strings[index], nativeTrajStatsNumberString(nativeTrajStatsNumber(value, true)), "Number(%q)", value)
	}
	for index, value := range []any{[]any{}, []any{"3"}, []any{nil}, []any{1.0, 2.0}, []any{[]any{4.0}}} {
		require.Equal(t, expected.Arrays[index], nativeTrajStatsNumberString(nativeTrajStatsNumber(value, true)), "Number(%v)", value)
	}
	for index, value := range append(values, ratios[:50]...) {
		require.Equal(t, expected.Numbers[index], nativeTrajStatsNumberString(value), "String(%v)", value)
	}
}
