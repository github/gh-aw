package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type nativeTrajEvidenceCase struct {
	name    string
	session string
	config  map[string]any
	// unsupported lists graders that must defer to JavaScript for this case.
	unsupported []string
}

func nativeTrajEvidenceEvent(kind string, data string) string {
	return fmt.Sprintf(`{"type":%q,"data":%s,"provenance":{"component":"agent","phase":"agent","path":"agent.jsonl"}}`, kind, data)
}

func nativeTrajEvidenceIR(data string, extra ...string) string {
	events := append(extra, nativeTrajEvidenceEvent("trajectory.ir", data))
	return "[" + strings.Join(events, ",") + "]"
}

func nativeTrajEvidenceCases() []nativeTrajEvidenceCase {
	rich := `{
		"events":[{"index":0,"kind":"state_change","ref":"s1"},{"index":1,"kind":"state_change","ref":{"b":1,"a":2}},{"index":2,"kind":"tool"},{"index":3,"kind":"safe_output","ref":"out-1"},{"index":4,"kind":"safe_output","ref":"out-2"},{"index":5,"kind":"noop"}],
		"objectives":[
			{"id":"verify-tests","description":"Verify the tests pass","satisfiedAtEventIndex":2},
			{"id":"policy","description":"Policy approval obtained","dependsOn":["verify-tests"],"satisfiedAtEventIndex":1},
			{"description":"Confirm release notes","dependsOn":["verify-tests","policy"]},
			{"id":"write","description":"Write code","satisfiedAtEventIndex":3,"dependsOn":[]}
		],
		"observations":[{"id":"o1","sourceToolCallId":"t1","consumedByActionIds":["a1"]},{"id":"o2","sourceToolCallId":"t2","consumedByActionIds":[""]},{"sourceToolCallId":"t3"},{"id":"o4","sourceToolCallId":"missing"},"junk"],
		"toolCalls":[{"id":"t1","name":"view","arguments":{"path":"a","b":1}},{"id":"t2","name":"bash","arguments":{"command":"grep -n x"},"success":false},{"id":"t3","name":"edit","completed":false},7],
		"actions":[{"id":"a1","type":"edit","target":"src/a.go","consequential":true},{"id":"a2","type":"comment","target":"pr","consequential":false,"validAtIssueTime":false},{"id":"a3","type":"push","consequential":true}],
		"provenanceEdges":[{"from":"t1","to":"o1"},{"from":"o1","to":"a1"},{"from":"a1","to":"out-1"},{"from":"","to":"a3"},"bad"]
	}`
	constraints := func(values ...any) map[string]any {
		return map[string]any{"constraints": values}
	}
	return []nativeTrajEvidenceCase{
		{name: "empty", session: `[]`},
		{name: "no-trajectory", session: "[" + nativeTrajEvidenceEvent("assistant.message", `{"content":"hi"}`) + "]"},
		{name: "rich", session: nativeTrajEvidenceIR(rich), config: constraints(
			map[string]any{"id": "view-files", "pattern": `^view\b`},
			map[string]any{"pattern": `grep\s+-n`},
			map[string]any{"id": "edits", "pattern": `edit|create`, "requireSuccess": false},
			map[string]any{"pattern": `"path":"a","b":1`},
			map[string]any{"pattern": `push [a-z]*$`},
			map[string]any{"pattern": ""},
			"not-a-record",
			map[string]any{"pattern": `[^\x00-\x7f]`},
			map[string]any{"pattern": `comment.p{1,2}`},
		)},
		{name: "rich-unsupported-pattern", session: nativeTrajEvidenceIR(rich), config: constraints(map[string]any{"pattern": `(?=view)`}), unsupported: []string{"skill-constraint-coverage"}},
		{name: "rich-js-invalid-pattern", session: nativeTrajEvidenceIR(rich), config: constraints(map[string]any{"pattern": `[`}), unsupported: []string{"skill-constraint-coverage"}},
		{name: "only-invalid-constraints", session: nativeTrajEvidenceIR(rich), config: constraints("x", map[string]any{"pattern": 3})},
		{name: "odd-labels", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0,"kind":"safe_output","ref":7},{"index":1,"kind":"state_change","ref":null},{"index":2,"kind":"state_change","ref":"null"},{"index":3,"kind":"state_change"},{"index":4,"kind":"state_change","ref":[1,{"z":1}]}],
			"objectives":[{"id":5,"description":"Check guard","satisfiedAtEventIndex":null},{"id":"","description":["a",null,["b",null],1.5e-7,{"x":1}]},{"description":null},{"description":1e21},{"description":-0.0},{"description":true},{"id":"late","description":"authorize deploy"}],
			"observations":[{"consumedByActionIds":["x"]}],
			"toolCalls":"not-an-array",
			"provenanceEdges":[]
		}`)},
		{name: "malformed-objectives", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0,"kind":"safe_output","ref":""},{"index":-1}],
			"objectives":[{"id":"a","satisfiedAtEventIndex":1.5},"bad"],
			"actions":[{"id":"x","consequential":"yes"}],
			"provenanceEdges":[],"observations":[]
		}`)},
		{name: "invalid-index", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0},{"index":1}],
			"objectives":[{"id":"a","satisfiedAtEventIndex":-1,"dependsOn":"a"}],
			"actions":["bad"],"provenanceEdges":[],"observations":[]
		}`)},
		{name: "saturation", session: nativeTrajEvidenceIR(`{
			"events":[{"index":-0.0},{"index":1},{"index":2},{"index":3},{"index":4e0}],
			"objectives":[{"id":"a","satisfiedAtEventIndex":-0.0},{"id":"b","satisfiedAtEventIndex":2,"dependsOn":["a"]},{"id":"c","satisfiedAtEventIndex":1,"dependsOn":["b"]}],
			"actions":[{"id":"x","consequential":false}],"provenanceEdges":[],"observations":[]
		}`)},
		{name: "saturation-missing-event", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0},{"index":1}],
			"objectives":[{"id":"a","satisfiedAtEventIndex":9},{"id":"a","dependsOn":["zzz"]}]
		}`)},
		{name: "saturation-bad-event", session: nativeTrajEvidenceIR(`{"events":[{"index":0},"x"],"objectives":[{"id":"a","satisfiedAtEventIndex":0,"dependsOn":[1]},{"id":"b","dependsOn":["a"]}]}`)},
		{name: "huge-index", session: nativeTrajEvidenceIR(`{"events":[{"index":9007199254740991},{"index":9007199254740992}],"objectives":[{"id":"a","satisfiedAtEventIndex":9007199254740991},{"id":"b","satisfiedAtEventIndex":1e400}]}`)},
		{name: "default-events", session: nativeTrajEvidenceIR(`{"objectives":[{"id":"a","description":"verify","satisfiedAtEventIndex":0}],"states":[{"id":"s"},{"id":"t"}],"observations":[{"id":"o"}]}`,
			nativeTrajEvidenceEvent("safe_output", `{}`))},
		{name: "exploitation", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0,"kind":"state_change","ref":"s"}],
			"objectives":[{"id":"a"}],
			"observations":[{"id":"o1","consumedByActionIds":["x"]},{"id":"o2","consumedByActionIds":[]},{"id":"o3"}]
		}`)},
		{name: "ambiguous-ref-order", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0,"kind":"state_change","ref":{"a":1,"b":2}},{"index":1,"kind":"state_change","ref":{"b":2,"a":1}}],
			"objectives":[{"id":"a"}],"observations":[]
		}`), unsupported: []string{"exploration-error", "exploitation-error"}},
		{name: "index-keys", session: nativeTrajEvidenceIR(`{
			"events":[{"index":0,"kind":"state_change","ref":{"b":1,"10":2,"2":3,"a":4,"01":5}},{"index":1,"kind":"state_change","ref":{"b":1,"10":2,"2":3,"a":5,"01":5}}],
			"objectives":[{"id":"a"}],"observations":[{"id":"o"}],
			"toolCalls":[{"name":"t","arguments":{"z":"\u2028\u0001\"\\","y":[1e21,1e-7,-0.0,1.25]}}]
		}`), config: constraints(map[string]any{"pattern": `"z":"[^a]\\u0001\\"\\\\","y":\[1e\+21,1e-7,0,1\.25\]`})},
		{name: "unicode-text", session: nativeTrajEvidenceIR(`{
			"objectives":[{"id":"a","description":"checK it now"},{"id":"b","description":"ſecure policy"}],
			"events":[{"index":0,"kind":"safe_output"}],
			"toolCalls":[{"name":"\u212aelvin 😀😀 x"},{"name":"ſ"}]
		}`), config: constraints(
			map[string]any{"id": "kelvin", "pattern": `^k`},
			map[string]any{"id": "long-s", "pattern": `^s$`},
			map[string]any{"id": "emoji", "pattern": `n .{4} x`},
			map[string]any{"id": "space", "pattern": `\S\s\S`},
		)},
		{name: "session-tool-calls", session: nativeTrajEvidenceIR(`{"objectives":[{"id":"a","satisfiedAtEventIndex":0}],"observations":[{"id":"o","sourceToolCallId":"c1","consumedByActionIds":["x"]}]}`,
			nativeTrajEvidenceEvent("tool.execution_start", `{"toolName":"view","toolCallId":"c1","input":{"path":"a","limit":5},"id":"c1"}`),
			nativeTrajEvidenceEvent("tool.execution_complete", `{"toolName":"view","toolCallId":"c1","success":false}`),
			nativeTrajEvidenceEvent("tool.execution_start", `{"toolName":"bash","toolCallId":"c2","command":"ls -la"}`),
			nativeTrajEvidenceEvent("tool.execution_complete", `{"toolName":"bash","toolCallId":"c2","success":true,"arguments":{"q":1,"p":2}}`),
			nativeTrajEvidenceEvent("tool.execution_start", `{"toolName":"edit","toolCallId":"c3"}`),
			nativeTrajEvidenceEvent("mcp.rpc.request", `{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"g1"}`),
			nativeTrajEvidenceEvent("mcp.rpc.response", `{"serverName":"github","toolName":"search","method":"tools/call","rpcId":"g1","status":"success"}`),
		), config: constraints(
			map[string]any{"id": "view-path", "pattern": `^view \{"path":"a","limit":5\}$`},
			map[string]any{"id": "bash", "pattern": `^bash \{"q":1,"p":2\}`},
			map[string]any{"id": "edit", "pattern": `^edit $`},
			map[string]any{"id": "search", "pattern": `search`},
		)},
		{name: "oversized", session: nativeTrajEvidenceIR(`{"objectives":[{"id":"a"}],"observations":[` + strings.TrimSuffix(strings.Repeat(`{},`, 5001), ",") + `]}`)},
		{name: "lone-surrogate", session: nativeTrajEvidenceIR(`{"objectives":[{"id":"\ud800"}]}`), unsupported: nativeTrajectoryEvidenceGraderIDs},
	}
}

func TestNativeTrajectoryEvidenceMatchesJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	require.NoError(t, err)
	cases := nativeTrajEvidenceCases()
	js := runJavaScriptTrajectoryEvidence(t, node, flag, cases)
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for j, id := range nativeTrajectoryEvidenceGraderIDs {
				t.Run(id, func(t *testing.T) {
					result, err := gradeNativeTrajectoryEvidence(graderRunDefinition{ID: id, Source: "builtin", Config: c.config}, json.RawMessage(c.session))
					if slices.Contains(c.unsupported, id) {
						require.ErrorIs(t, err, errNativeTrajectoryEvidenceUnsupported)
						return
					}
					require.NoError(t, err)
					encoded, err := json.Marshal(result)
					require.NoError(t, err)
					require.JSONEq(t, string(js[i][j]), string(encoded))
				})
			}
		})
	}
}

func runJavaScriptTrajectoryEvidence(t *testing.T, node, flag string, cases []nativeTrajEvidenceCase) [][]json.RawMessage {
	t.Helper()
	runtimeDir, err := stageGraderRuntime(t.TempDir())
	require.NoError(t, err)
	type jsCase struct {
		Session json.RawMessage `json:"session"`
		Config  map[string]any  `json:"config"`
	}
	input := struct {
		Cases []jsCase `json:"cases"`
		IDs   []string `json:"ids"`
	}{IDs: nativeTrajectoryEvidenceGraderIDs}
	for _, c := range cases {
		input.Cases = append(input.Cases, jsCase{Session: json.RawMessage(c.session), Config: c.config})
	}
	encoded, err := json.Marshal(input)
	require.NoError(t, err)
	script := `
const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { TRAJECTORY_GRADERS } = require(path.join(root, "trajectory_graders.cjs"));
const input = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(input.cases.map(c => {
  const lookups = createSessionLookups(c.session);
  return input.ids.map(id => TRAJECTORY_GRADERS[id](lookups.trace, c.config ?? undefined));
})));
`
	command := exec.Command(node, flag, "--allow-fs-read="+runtimeDir, "--eval", script, runtimeDir)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(encoded)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var results [][]json.RawMessage
	require.NoError(t, json.Unmarshal(output, &results), "%s", output)
	require.Len(t, results, len(cases))
	return results
}

func TestNativeTrajectoryEvidenceRegexMatchesJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	patterns := []string{
		`view`, `^bash\b`, `\bgrep\b`, `a.c`, `a\.c`, `[a-z]+\d{2,}`, `[^a-z]`, `[]`, `[^]`, `x{`, `x{2`, `x{,2}`, `{}`, `}`, `]`,
		`(?:ab)+?c`, `(a|b)*c`, `\s`, `\S+`, `[\s]`, `[\w-]`, `[-a]`, `[a-]`, `[\b]`, `\x41`, `\u0042`, `\0`, `\/path\/`, `\$`,
		`^$`, `a|`, `|`, `()`, `K`, `S`, `[k-s]`, `[^k]`, `\W`, `\D`, `[\d]`, `\t\n\r\v\f`, `[Z-a]`, `x{1,3}?`, `a??b`,
		// Unsupported or invalid in JavaScript: these must defer.
		`(?=a)`, `(?!a)`, `(?<=a)`, `(?<n>a)`, `\1`, `\k<n>`, `\p{L}`, `\cA`, `\q`, `[`, `(`, `)`, `*a`, `a**`, `a{2,1}`, `{2}`, `^*`,
		`\b+`, `é`, `\u00e9`, `[\d-z]`, `[z-a]`, `a{1001}`, `\`, `(?i)a`, `\x4`,
	}
	texts := []string{"", "view file", "bash -c", "grep", "abc", "a.c", "ab12345", "ABC", "\u212a", "\u017f", "k", "s", "K", "S",
		"\u00a0", "\ufeff", "\u2028", "x{", "x{,2}", "}", "]", "😀", "a\nb", "$", "/path/", "\x00", "\b", "\t\n\r\v\f", "_", "[", "-", "é"}
	var regexTexts []string
	for _, text := range texts {
		regexTexts = append(regexTexts, nativeTrajEvidenceRegexText(text, -1))
	}
	encoded, err := json.Marshal(map[string]any{"patterns": patterns, "texts": texts})
	require.NoError(t, err)
	script := `
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(input.patterns.map(p => {
  let re;
  try { re = new RegExp(p, "i"); } catch { return null; }
  return input.texts.map(t => re.test(t));
})));
`
	command := exec.Command(node, "--eval", script)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(encoded)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var js [][]bool
	require.NoError(t, json.Unmarshal(output, &js))
	supported := 0
	for i, pattern := range patterns {
		re, err := nativeTrajEvidenceCompileJSRegex(pattern)
		if err != nil {
			require.ErrorIs(t, err, errNativeTrajectoryEvidenceUnsupported, pattern)
			continue
		}
		supported++
		require.NotNil(t, js[i], "Go accepted a pattern JavaScript rejects: %q", pattern)
		for j, text := range regexTexts {
			require.Equal(t, js[i][j], re.MatchString(text), "pattern %q text %q", pattern, texts[j])
		}
	}
	require.GreaterOrEqual(t, supported, 40)
}

func TestNativeTrajectoryEvidenceNumberString(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	values := []float64{0, math.Copysign(0, -1), 1, -1, 1.5, 0.1, 1e-7, 1.5e-7, 1e-6, 123456789, 1e20, 1e21, 1.25e21, 9007199254740993, 5e-324, math.MaxFloat64, 1 / 3.0, -2.5e-10}
	encoded, err := json.Marshal(values)
	require.NoError(t, err)
	command := exec.Command(node, "--eval", `process.stdout.write(JSON.stringify(JSON.parse(require("node:fs").readFileSync(0,"utf8")).map(String)))`)
	command.Stdin = bytes.NewReader(encoded)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var js []string
	require.NoError(t, json.Unmarshal(output, &js))
	for i, value := range values {
		require.Equal(t, js[i], nativeTrajEvidenceNumberString(value), "%v", value)
	}
}

func TestNativeTrajectoryEvidenceRejectsUnsupportedInput(t *testing.T) {
	_, err := gradeNativeTrajectoryEvidence(graderRunDefinition{ID: "trajectory-ndtw"}, json.RawMessage(`[]`))
	require.ErrorIs(t, err, errNativeTrajectoryEvidenceUnsupported)
	_, err = gradeNativeTrajectoryEvidence(graderRunDefinition{ID: "objective-coverage"}, json.RawMessage("[\"\xff\"]"))
	require.ErrorIs(t, err, errNativeTrajectoryEvidenceUnsupported)
	_, err = gradeNativeTrajectoryEvidence(graderRunDefinition{ID: "skill-constraint-coverage", Config: map[string]any{"constraints": []any{math.NaN()}}}, json.RawMessage(`[]`))
	require.ErrorIs(t, err, errNativeTrajectoryEvidenceUnsupported)
	_, err = gradeNativeTrajectoryEvidence(graderRunDefinition{ID: "objective-coverage"}, json.RawMessage(`{`))
	require.Error(t, err)
	require.False(t, errors.Is(err, errNativeTrajectoryEvidenceUnsupported))
}
