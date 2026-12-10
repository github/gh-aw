package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type nativeRevisionCase struct {
	name    string
	session string
	// Independently derived expectations: nil means an unavailable (null) value.
	memory, publication *float64
	invalid             bool
	diagnostics         [2]map[string]any
}

func nativeRevisionCases() []nativeRevisionCase {
	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const other = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	event := func(kind, component, phase, path, index, data string) string {
		return fmt.Sprintf(`{"type":%q,"data":%s,"provenance":{"component":%q,"phase":%q,"path":%q%s}}`, kind, data, component, phase, path, index)
	}
	memory := func(index int, data string) string {
		return event("memory.push", "memory", "conclusion", "usage/aw_session.jsonl", fmt.Sprintf(`,"index":%d`, index), data)
	}
	item := func(index string, data string) string {
		return event("safe_output.result", "safe_output", "safe_outputs", "safe-output-items.jsonl", `,"index":`+index, data)
	}
	collector := func(kind, data string) string {
		return event(kind, "collector", "conclusion", "usage/aw_session.jsonl", "", data)
	}
	inventory := func(component, phase, path string, count int) string {
		return collector("session.collection", fmt.Sprintf(`{"sources":[{"component":%q,"phase":%q,"path":%q,"events":%d}]}`, component, phase, path, count))
	}
	session := func(events ...string) string { return "[" + strings.Join(events, ",") + "]" }
	saved := func(id, branch, commit string) string {
		return fmt.Sprintf(`{"memoryId":%q,"status":"saved","branch":%s,"commit":%s}`, id, branch, commit)
	}
	pr := func(fields string) string {
		return `{"type":"push_to_pull_request_branch","status":"success",` + fields + `}`
	}
	missing := func(head string) string { return pr(`"headSha":` + head) }
	ratio := func(v float64) *float64 { return &v }
	quoted := func(s string) string { return fmt.Sprintf("%q", s) }

	return []nativeRevisionCase{
		{name: "empty", session: `[]`},
		{
			name: "memory-coverage",
			session: session(
				inventory("memory", "conclusion", "usage/aw_session.jsonl", 6),
				memory(0, saved("default", `"memory/default"`, quoted(sha))),
				memory(1, saved("wiki", `"master"`, quoted(strings.ToUpper(sha)))),
				memory(2, `{"memoryId":"unchanged","status":"unchanged"}`),
				memory(3, saved("bad-ref", `"memory/no..ref"`, quoted(sha))),
				memory(4, saved("lock", `"a/b.lock"`, quoted(other))),
				memory(0, saved("default", `"memory/default"`, quoted(sha))),
				memory(5, `{"memoryId":"zero","status":"saved","branch":"main","commit":"0000000000000000000000000000000000000000"}`),
				event("memory.push", "agent", "conclusion", "usage/aw_session.jsonl", `,"index":9`, saved("spoof", `"main"`, quoted(sha))),
			),
			memory:      ratio(1.0 / 5),
			diagnostics: [2]map[string]any{{"savedMemories": 5, "versionedMemories": 1, "excludedMemories": 1, "excludedSourceRecords": 1}},
		},
		{
			// JSON.stringify keeps property order, collapses -0, Infinity and missing values,
			// and sorts array-index keys first; duplicate keys keep their first position.
			name: "memory-fingerprints",
			session: session(
				memory(0, saved("order", `{"a":1,"b":2}`, `null`)),
				memory(1, saved("order", `{"b":2,"a":1}`, `null`)),
				memory(2, saved("index", `{"2":1,"x":0,"1":1}`, `1e400`)),
				memory(3, saved("index", `{"x":0,"1":1,"2":1}`, `null`)),
				memory(4, saved("zero", `-0`, `9007199254740993`)),
				memory(5, `{"memoryId":"zero","status":"saved","branch":0,"commit":9007199254740992}`),
				memory(6, `{"memoryId":"dup","status":"saved","branch":"main","commit":"x","commit":"`+sha+`"}`),
				memory(7, saved("dup", `"main"`, quoted(sha))),
			),
			diagnostics: [2]map[string]any{{"savedMemories": 3, "versionedMemories": 1, "conflictingMemories": 1}},
		},
		{
			name: "memory-malformed-and-status-conflict",
			session: session(
				memory(0, saved("a", `"main"`, quoted(sha))),
				memory(1, `{"memoryId":"a","status":"unchanged"}`),
				memory(2, saved("bad id", `"main"`, quoted(sha))),
				memory(3, saved("", `"main"`, quoted(sha))),
			),
			diagnostics: [2]map[string]any{{"conflictingMemories": 1, "malformedRecords": 2}},
		},
		{
			name: "memory-inventory-issues",
			session: session(
				inventory("memory", "conclusion", "usage/aw_session.jsonl", 2),
				memory(0, saved("a", `"main"`, quoted(sha))),
				memory(0, saved("a", `"main"`, `"`+sha+`"`)+` `),
				memory(1, `{"memoryId":"b","status":"unchanged","n":0}`),
				memory(1, `{"status":"unchanged","n":-0,"memoryId":"b"}`),
			),
			diagnostics: [2]map[string]any{{"incompleteInventory": true}},
		},
		{
			name: "memory-collection-warning",
			session: session(
				collector("session.collection_warning", `{"path":"usage/aw_session.jsonl"}`),
				memory(0, saved("a", `"main"`, quoted(sha))),
			),
			diagnostics: [2]map[string]any{{"incompleteInventory": true, "savedMemories": 1}},
		},
		{
			name: "publication-rate",
			session: session(
				inventory("safe_output", "safe_outputs", "safe-output-items.jsonl", 7),
				item("0", pr(`"revisionStatus":"confirmed","headSha":"`+strings.ToUpper(other)+`"`)),
				item("1", pr(`"revisionStatus":"unavailable","messageIndex":1`)),
				item("1.0", pr(`"revisionStatus":"unavailable","messageIndex":1e0`)),
				item("2", pr(`"headSha":"`+sha+`"`)),
				item("3", pr(`"staged":true,"revisionStatus":"confirmed","headSha":"`+sha+`"`)),
				item("4", `{"type":"create_pull_request","status":"success","operation_outcome":"indeterminate"}`),
				item("5", `{"type":"create_issue","status":"success"}`),
				item("6", `{"type":"create_pull_request","status":"failed"}`),
				event("safe_output.result", "safe_output", "agent", "safe-output-items.jsonl", `,"index":0`, pr(`"revisionStatus":"unavailable"`)),
			),
			publication: ratio(1.0 / 2),
			diagnostics: [2]map[string]any{nil, {"confirmed": 1, "unavailable": 1, "missing": 1, "excluded": 3, "excludedSourceRecords": 1}},
		},
		{
			name: "publication-malformed",
			session: session(
				item("0", pr(`"revisionStatus":"confirmed","headSha":"`+sha+`"`)),
				item("1", pr(`"revisionStatus":"unavailable","headSha":null`)),
				item("-1", pr(`"revisionStatus":"unavailable"`)),
				item("1.5", pr(`"revisionStatus":"unavailable"`)),
				item("9007199254740992", pr(`"revisionStatus":"unavailable"`)),
			),
			diagnostics: [2]map[string]any{nil, {"confirmed": 1, "malformed": 4}},
		},
		{
			// JavaScript toLowerCase expands U+0130 and applies Final_Sigma.
			name: "publication-lowercase",
			session: session(
				item("0", missing(`"\u0130"`)),
				item("0", missing(`"i\u0307"`)),
				item("1", missing(`"A\u03a3"`)),
				item("1", missing(`"a\u03c2"`)),
				item("2", missing(`"\u03a3A"`)),
				item("2", missing(`"\u03c3a"`)),
				item("3", missing(`"A\u03a3"`)),
				item("3", missing(`"a\u03c3"`)),
				item("4", missing(`"A'\u03a3'"`)),
				item("4", missing(`"a'\u03c2'"`)),
			),
			diagnostics: [2]map[string]any{nil, {"missing": 4, "conflicting": 1}},
		},
		{
			// Lone surrogates stay distinct; escaped pairs equal raw characters;
			// invalid UTF-8 is replaced per maximal subpart.
			name: "publication-strings",
			session: session(
				item("0", missing(`null,"headRepo":"\ud800"`)),
				item("0", missing(`null,"headRepo":"\ud801"`)),
				item("1", missing(`null,"headRepo":"\ud83d\ude00"`)),
				item("1", missing(`null,"headRepo":"😀"`)),
				item("2", missing(`null,"headRepo":`+"\"\xe2\x82\"")),
				item("2", missing(`null,"headRepo":"\ufffd"`)),
				item("3", missing(`null,"headRepo":`+"\"\xf0\x9f\x98\"")),
				item("3", missing(`null,"headRepo":`+"\"\xef\xbf\xbd\"")),
				item("4", missing(`null,"headRepo":`+"\"\xc0\xc1\"")),
				item("4", missing(`null,"headRepo":"\ufffd\ufffd"`)),
			),
			diagnostics: [2]map[string]any{nil, {"missing": 4, "conflicting": 1}},
		},
		{
			name: "publication-inventory-mismatch",
			session: session(
				inventory("safe_output", "safe_outputs", "safe-output-items.jsonl", 1),
				item("0", pr(`"revisionStatus":"unavailable"`)),
				item("1", `{"type":"create_issue","status":"success"}`),
			),
			diagnostics: [2]map[string]any{nil, {"unavailable": 1, "incompleteManifest": true}},
		},
		{
			name: "publication-missing-inventory",
			session: session(
				collector("session.collection", `{"sources":{}}`),
				item("0", pr(`"revisionStatus":"unavailable"`)),
			),
			diagnostics: [2]map[string]any{nil, {"incompleteManifest": true}},
		},
		{name: "not-array", session: `{}`, invalid: true},
		{name: "null", session: `null`, invalid: true},
		{name: "non-record-event", session: `[1]`, invalid: true},
		{name: "event-without-data", session: `[{"type":"x","provenance":{}}]`, invalid: true},
		{name: "non-string-type", session: `[{"type":1,"data":{},"provenance":{}}]`, invalid: true},
		{name: "truncated", session: `[{"type":"x"`, invalid: true},
		{name: "trailing", session: `[] []`, invalid: true},
		{name: "leading-zero", session: `[01]`, invalid: true},
		{name: "bad-escape", session: `["\x"]`, invalid: true},
		{name: "control-character", session: "[\"\t\"]", invalid: true},
	}
}

func TestNativeRevisionGradersMatchJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	flag, err := graderNodePermissionFlag(t.Context(), node)
	require.NoError(t, err)
	runtimeDir, err := stageGraderRuntime(t.TempDir())
	require.NoError(t, err)

	cases := nativeRevisionCases()
	sessions := make([]string, len(cases))
	for i, c := range cases {
		sessions[i] = base64.StdEncoding.EncodeToString([]byte(c.session))
	}
	input, err := json.Marshal(sessions)
	require.NoError(t, err)
	const oracle = `
const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { analyzeRevisionEvidence } = require(path.join(root, "revision_evidence_graders.cjs"));
const sessions = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(sessions.map(encoded => {
  try {
    return analyzeRevisionEvidence(createSessionLookups(JSON.parse(new TextDecoder().decode(Buffer.from(encoded, "base64")))));
  } catch (error) {
    return { error: String(error) };
  }
})));
`
	command := exec.Command(node, flag, "--allow-fs-read="+runtimeDir, "--eval", oracle, runtimeDir)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var jsResults []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(output, &jsResults))
	require.Len(t, jsResults, len(cases))

	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for j, id := range nativeRevisionGraderIDs {
				result, err := gradeNativeRevision(graderRunDefinition{ID: id, Source: "builtin"}, json.RawMessage(c.session))
				if c.invalid {
					require.Error(t, err)
					require.Contains(t, jsResults[i], "error", "JavaScript must reject the session too")
					continue
				}
				require.NoError(t, err)
				encoded, err := json.Marshal(result)
				require.NoError(t, err)
				require.JSONEq(t, string(jsResults[i][id]), string(encoded))

				expected := [2]*float64{c.memory, c.publication}[j]
				if expected == nil {
					require.Nil(t, result["value"])
					require.NotEmpty(t, result["message"])
				} else {
					require.InDelta(t, *expected, result["value"], 0)
					require.NotContains(t, result, "message")
				}
				for key, value := range c.diagnostics[j] {
					require.Equal(t, value, result["diagnostics"].(map[string]any)[key], key)
				}
			}
		})
	}
}

func TestNativeRevisionGraderRejectsUnknownID(t *testing.T) {
	_, err := gradeNativeRevision(graderRunDefinition{ID: "tool-success-rate"}, json.RawMessage(`[]`))
	require.ErrorContains(t, err, "unsupported native revision grader")
}
