//go:build !integration

package uasdtw

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/dtw"
	"github.com/github/gh-aw/pkg/uas"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T, name string) []uas.Event {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".jsonl")
	require.NoError(t, err)
	var events []uas.Event
	for line := range bytes.Lines(data) {
		var e uas.Event
		require.NoError(t, json.Unmarshal(line, &e))
		events = append(events, e)
	}
	return events
}

func TestConformance(t *testing.T) {
	a, b := fixture(t, "base"), fixture(t, "compare")
	schemaBytes, err := os.ReadFile("../../schemas/uas-dtw.schema.json")
	require.NoError(t, err)
	var schema jsonschema.Schema
	require.NoError(t, json.Unmarshal(schemaBytes, &schema))
	resolved, err := schema.Resolve(nil)
	require.NoError(t, err)
	var golden []byte
	for range 3 {
		r, err := Compare(t.Context(), a, b, "full", Options{IncludePath: true})
		require.NoError(t, err)
		require.Equal(t, "123", r.Left.RunID)
		require.Equal(t, "changed", r.Configuration["engineId"])
		require.Equal(t, 1, *r.Right.Retries)
		require.Equal(t, 1, r.Channels["behavior"].RightRepeats)
		require.Equal(t, []dtw.Pair{{Left: 2, Right: 2}, {Left: 2, Right: 4}}, r.Channels["behavior"].Path)
		require.Equal(t, 1, *r.AdditionalDenials)
		require.Equal(t, []Change{{"network.denied", "right", 7}, {"mcp.guard.blocked", "right", 9}}, r.Changes)
		for k, want := range map[string]float64{"behavior": 0, "model": 0.5, "network": 0, "resources": 1.0 / 6, "security": 0} {
			c := r.Channels[k]
			require.Equal(t, Available, c.Status, k)
			require.InDelta(t, want, *c.Distance, 1e-12, k)
		}
		require.InDelta(t, 200.0, r.Right.Totals["inputTokens"], 1e-12)
		require.Nil(t, r.Channels["execution"].Distance)
		encoded, err := json.Marshal(r)
		require.NoError(t, err)
		var doc any
		require.NoError(t, json.Unmarshal(encoded, &doc))
		require.NoError(t, resolved.Validate(doc))
		if golden == nil {
			golden = encoded
		}
		require.Equal(t, golden, encoded)
	}
	for _, profile := range Profiles() {
		r, err := Compare(t.Context(), b, b, profile, Options{})
		require.NoError(t, err)
		require.Empty(t, r.Changes)
		for _, c := range r.Channels {
			if c.Distance != nil {
				require.Zero(t, *c.Distance)
			}
			require.Empty(t, c.Path)
		}
	}
}

func agent(kind string, d map[string]any) uas.Event {
	return uas.Event{Type: kind, Data: d, Provenance: map[string]any{"component": "agent", "phase": "agent", "path": "agent-session.jsonl"}}
}
func tool(name string) uas.Event {
	return agent("tool.execution_start", map[string]any{"toolName": name})
}

func TestDivergenceAndRecovery(t *testing.T) {
	a := []uas.Event{tool("read"), tool("write"), tool("grep")}
	b := []uas.Event{tool("edit"), tool("view"), tool("rg")}
	r, err := Compare(t.Context(), a, b, "behavior", Options{})
	require.NoError(t, err)
	c := r.Channels["behavior"]
	require.Positive(t, *c.Distance)
	require.Equal(t, "file.read", c.Regions[0].Left)
	require.Equal(t, "file.write", c.Regions[0].Right)
	require.True(t, c.Regions[0].Reconverged)
}

func TestShellProjection(t *testing.T) {
	for command, want := range map[string]string{
		"git diff --stat": "vcs.diff", "git status": "vcs.status", "rg word": "code.search",
		"gh pr create": "pull_request.create", "go test": "test.execute", "npm test": "test.execute",
		"git status && npm test": "shell.sequence", "'git' diff": "vcs.diff",
		`/bin/bash -lc 'rg "a|b" src'`: "code.search", `/bin/sh -c "cat a"`: "file.read",
		`bash -c 'sed -n "1,20p" src'`: "file.range", `sh -c 'safeoutputs noop --help'`: "safe_output.help",
		`safeoutputs noop '{"message":"ok"}'`:       "safe_output.noop",
		`bash -lc 'cd repo && git diff | head -10'`: "shell.sequence",
		`cat a; echo separator; cat b`:              "shell.sequence",
		`ls 2>/dev/null || echo unavailable`:        "shell.sequence",
	} {
		require.Equal(t, want, shellOperation(command).label, command)
	}
	for _, command := range []string{
		`$dynamic test`, `rg word file "$(date)"`, `rg term <(cat hidden)`, `X=1 git status`,
		`bash -lc "$dynamic"`, `bash -lc 'rg word file "$(date)"'`, `sh -c 'git status' extra`,
		`cat file > output`, `rg --pre=helper word`, `sed -n '1e date' file`, `sed -i 's/a/b/' file`,
		`git diff --output=patch`, `rg word &`, `cat x | bash`, `bash -c 'unterminated`,
		`bash -c "bash -c 'bash -c pwd'"`, strings.Repeat("ls;", 33), strings.Repeat(" ", 8192) + "ls",
	} {
		require.Equal(t, "unknown", shellOperation(command).label, command)
	}
}

func TestShellAlignment(t *testing.T) {
	shell := func(command string) uas.Event {
		return agent("tool.execution_start", map[string]any{"toolName": "bash", "command": command})
	}
	left := []uas.Event{shell(`/bin/bash -lc 'rg needle private'`), shell(`rg private | head`), shell(`$dynamic`)}
	right := []uas.Event{shell(`grep needle elsewhere`), shell(`head | rg private`), shell(`$dynamic`)}
	r, err := Compare(t.Context(), left, right, "full", Options{IncludePath: true})
	require.NoError(t, err)
	c := r.Channels["behavior"]
	require.Equal(t, Partial, c.Status)
	require.Equal(t, 1, c.LeftUnknown)
	require.Equal(t, 1, c.RightUnknown)
	require.Len(t, c.Path, 3)
	require.InDelta(t, 1.0/6, *c.Distance, 1e-12)
	require.Equal(t, dtw.Pair{Left: 1, Right: 1}, c.Regions[0].Start)
	require.Equal(t, "code.search", c.Regions[0].Left)
	require.Equal(t, "file.head", c.Regions[0].Right)
	data, err := json.Marshal(r)
	require.NoError(t, err)
	require.NotContains(t, string(data), "private")
	require.NotContains(t, string(data), "needle")
	require.NotContains(t, string(data), "dynamic")
	for _, pair := range [][2]string{
		{"work-queue work_queue_read '{}'", "work-queue work_queue_claim_finish '{}'"},
		{"cat a | head", "cat a && head"},
		{"git status; custom", "git diff; custom"},
	} {
		r, err := Compare(t.Context(), []uas.Event{shell(pair[0])}, []uas.Event{shell(pair[1])}, "behavior", Options{})
		require.NoError(t, err)
		require.Positive(t, *r.Channels["behavior"].Distance)
	}
	r, err = Compare(t.Context(), []uas.Event{shell(`bash -lc 'cat a | head'`), shell("$dynamic")}, []uas.Event{shell("cat b | head"), shell("$dynamic"), shell("$dynamic")}, "behavior", Options{})
	require.NoError(t, err)
	require.Zero(t, *r.Channels["behavior"].Distance)
	require.Equal(t, 1, r.Channels["behavior"].LeftUnknown)
	require.Equal(t, 2, r.Channels["behavior"].RightUnknown)
}

func TestCoverageAndLimits(t *testing.T) {
	a := fixture(t, "base")
	for _, state := range []Status{Missing, Redacted, Unsupported, Empty} {
		r, err := Compare(t.Context(), nil, nil, "network", Options{LeftEvidence: map[string]Status{"network": state}, RightEvidence: map[string]Status{"network": state}})
		require.NoError(t, err)
		require.Equal(t, state, r.Channels["network"].Status)
		require.Nil(t, r.Channels["network"].Distance)
		require.Nil(t, r.Right.Retries)
		if state != Empty {
			require.Nil(t, r.AdditionalDenials)
			require.Nil(t, r.Left.Denials)
		}
	}
	r, err := Compare(t.Context(), a, nil, "full", Options{RightEvidence: map[string]Status{"behavior": Empty}})
	require.NoError(t, err)
	require.Equal(t, Incompatible, r.Channels["behavior"].Status)
	require.Nil(t, r.Channels["network"].Distance)
	require.NotEmpty(t, r.Changes)
	long := make([]uas.Event, 10000)
	for i := range long {
		long[i] = tool("read")
	}
	r, err = Compare(t.Context(), long, long, "behavior", Options{})
	require.NoError(t, err)
	require.Equal(t, BudgetExceeded, r.Channels["behavior"].Status)
	require.Nil(t, r.Channels["behavior"].Distance)
	_, err = Compare(t.Context(), make([]uas.Event, MaxEvents+1), nil, "full", Options{})
	require.ErrorContains(t, err, "input exceeds")
	r, err = Compare(t.Context(), a, fixture(t, "compare"), "full", Options{MaxCells: 1})
	require.NoError(t, err)
	require.LessOrEqual(t, r.Cells, 1)
	require.Equal(t, 1, *r.AdditionalDenials)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = Compare(ctx, a, a, "full", Options{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestBranchIsolation(t *testing.T) {
	child := func(id string) uas.Event { e := tool("read"); e.Data["agentId"] = id; return e }
	a := []uas.Event{child("a"), tool("edit"), child("b"), child("a")}
	b := []uas.Event{child("b"), child("a"), child("a"), tool("edit"), child("extra")}
	r, err := Compare(t.Context(), a, b, "full", Options{IncludePath: true})
	require.NoError(t, err)
	require.Len(t, r.Branches, 3)
	require.Equal(t, []dtw.Pair{{Left: 0, Right: 1}, {Left: 3, Right: 2}}, r.Branches[0].Channels["behavior"].Path)
	require.Nil(t, r.Branches[2].LeftEvent)
	require.Equal(t, 1, r.Channels["behavior"].LeftLength)
}

func TestSharedAndRetries(t *testing.T) {
	seq := func(success bool, duration int) []uas.Event {
		return []uas.Event{
			agent("tool.execution_start", map[string]any{"toolCallId": "t", "toolName": "edit", "contextActionKind": "retry"}),
			agent("tool.execution_complete", map[string]any{"toolCallId": "t", "durationMs": duration, "success": success}),
			agent("assistant.message", map[string]any{"model": "unknown"}),
		}
	}
	r, err := Compare(t.Context(), seq(false, 10), seq(true, 20), "full", Options{Shared: true, IncludePath: true})
	require.NoError(t, err)
	require.Equal(t, 1, *r.Left.Retries)
	require.Positive(t, *r.Channels["behavior"].Distance)
	require.Positive(t, *r.Channels["resources"].Distance)
	require.Equal(t, []dtw.Pair{{Left: 1, Right: 1}}, r.Channels["resources"].Path)
	require.Equal(t, []int{2}, r.Channels["model"].UnattributedLeft)
	require.Nil(t, r.Channels["model"].Distance)
}

func TestPrivacyAndProvenance(t *testing.T) {
	a := fixture(t, "base")
	b := fixture(t, "compare")
	const marker = "private-marker"
	b[2].Data["input"] = map[string]any{"command": "git status " + marker}
	b[5].Data["model"] = marker
	b[6].Data = map[string]any{"host": marker, "decision": "TCP_TUNNEL", "url": "https://example.org/?token=" + marker, "headers": marker, "body": marker}
	b[7].Provenance["component"] = "agent"
	b[8].Data["reason"] = marker
	b[9].Data["toolName"] = marker
	r, err := Compare(t.Context(), a, b, "full", Options{IncludePath: true})
	require.NoError(t, err)
	require.Zero(t, *r.Right.Denials)
	require.Positive(t, *r.Channels["network"].Distance)
	encoded, err := json.Marshal(r)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), marker)
	require.NotContains(t, string(encoded), "example.org")
}

func TestObservedPolicySet(t *testing.T) {
	a, b := fixture(t, "base")[4], fixture(t, "base")[4]
	a.Data["policy"] = "one"
	b.Data["policy"] = "two"
	r, err := Compare(t.Context(), []uas.Event{a}, []uas.Event{a, a}, "behavior", Options{})
	require.NoError(t, err)
	require.Empty(t, r.Configuration)
	require.Equal(t, 1, *r.AdditionalDenials)
	r, err = Compare(t.Context(), []uas.Event{a}, []uas.Event{b}, "behavior", Options{})
	require.NoError(t, err)
	require.Equal(t, "changed", r.Configuration["network.accessPolicy"])
}

func TestCollectorEvidence(t *testing.T) {
	base := fixture(t, "base")
	maskedTool := tool("***")
	warning := uas.Event{Type: "session.collection_warning", Provenance: map[string]any{"component": "collector"}, Data: map[string]any{"code": "invalid_source"}}
	for _, tc := range []struct {
		events []uas.Event
		state  Status
	}{
		{[]uas.Event{maskedTool}, Redacted},
		{[]uas.Event{maskedTool, tool("read")}, Partial},
		{[]uas.Event{tool("read"), warning}, Partial},
		{[]uas.Event{}, Missing},
	} {
		r, err := Compare(t.Context(), base, tc.events, "behavior", Options{})
		require.NoError(t, err)
		require.Equal(t, tc.state, r.Channels["behavior"].Status)
		if tc.state != Partial {
			require.Nil(t, r.Channels["behavior"].Distance)
		}
	}
	other := fixture(t, "base")
	other[1].Provenance["path"] = "agent-session.jsonl"
	r, err := Compare(t.Context(), base, other, "model", Options{RightEvidence: map[string]Status{"model": Redacted}})
	require.NoError(t, err)
	require.Empty(t, r.Right.RunID)
	require.Nil(t, r.Channels["model"].Distance)
	require.Equal(t, "left-only", r.Configuration["engineId"])
}

func TestDisjointAndOverlappingResources(t *testing.T) {
	receipt := fixture(t, "base")[3]
	usage := agent("context.inference", map[string]any{"usage": map[string]any{"inputTokens": 100}})
	duration := agent("tool.execution_complete", map[string]any{"durationMs": 10})
	r, err := Compare(t.Context(), []uas.Event{receipt, usage}, []uas.Event{duration}, "efficiency", Options{})
	require.NoError(t, err)
	require.InDelta(t, 100.0, r.Left.Totals["inputTokens"], 1e-12)
	require.Nil(t, r.Channels["resources"].Distance)
	require.Equal(t, Incompatible, r.Channels["resources"].Status)
}

func TestSharedUnpairedEvidence(t *testing.T) {
	a, b := tool("read"), tool("write")
	a.Data["toolCallId"], b.Data["toolCallId"] = "a", "b"
	a.Data["model"], b.Data["model"] = "first", "second"
	r, err := Compare(t.Context(), []uas.Event{a, b}, []uas.Event{a, tool("write")}, "full", Options{Shared: true})
	require.NoError(t, err)
	require.Equal(t, []int{1}, r.Channels["model"].UnattributedLeft)
	require.Equal(t, Partial, r.Channels["model"].Status)
	require.Equal(t, 1, r.Channels["model"].LeftTransitions)
	r, err = Compare(t.Context(), []uas.Event{a, b}, []uas.Event{a, b}, "full", Options{Shared: true, MaxCells: 1})
	require.NoError(t, err)
	require.Equal(t, BudgetExceeded, r.Channels["model"].Status)
	require.Nil(t, r.Channels["model"].Distance)
	require.Equal(t, []int{0, 1}, r.Channels["model"].UnattributedRight)
}

func TestRoutingAndDisposition(t *testing.T) {
	run := func(source, effort, disposition string) []uas.Event {
		return []uas.Event{
			tool("read"),
			{Type: "firewall.model_routing", Provenance: map[string]any{"component": "firewall", "phase": "agent"}, Data: map[string]any{"selected_model": "gpt-a", "selection_source": source, "selected_effort": effort}},
			{Type: "safe_output.result", Provenance: map[string]any{"component": "safe_output", "phase": "safe_outputs"}, Data: map[string]any{"type": "create_issue", "operation_outcome": disposition}},
		}
	}
	r, err := Compare(t.Context(), run("router", "low", ""), run("fallback", "high", "indeterminate"), "full", Options{})
	require.NoError(t, err)
	require.Zero(t, *r.Channels["behavior"].Distance)
	require.Equal(t, "model.fallback", r.Channels["model"].Regions[0].Right)
	require.Positive(t, *r.Channels["outcome"].Distance)
	require.Empty(t, r.Channels["outcome"].Path)
}

func TestAccountingIsNotAnOutcome(t *testing.T) {
	usage := agent("session.result", map[string]any{"usage": map[string]any{"inputTokens": 120}})
	turns := agent("session.result", map[string]any{"numTurns": 4, "durationMs": 480, "errors": []any{}})
	ok := agent("session.result", map[string]any{"status": "success"})
	failure := agent("session.result", map[string]any{"errors": []any{"failed"}})
	r, err := Compare(t.Context(), []uas.Event{usage}, []uas.Event{usage, turns}, "full", Options{})
	require.NoError(t, err)
	require.Equal(t, Missing, r.Channels["outcome"].Status)
	require.Nil(t, r.Channels["outcome"].Distance)
	require.InDelta(t, 480, r.Right.Totals["durationMs"], 1e-12)
	r, err = Compare(t.Context(), []uas.Event{ok}, []uas.Event{usage, turns, ok}, "full", Options{})
	require.NoError(t, err)
	require.Zero(t, *r.Channels["outcome"].Distance)
	r, err = Compare(t.Context(), []uas.Event{ok}, []uas.Event{failure}, "full", Options{})
	require.NoError(t, err)
	require.Positive(t, *r.Channels["outcome"].Distance)
}

func TestNativeUsageReports(t *testing.T) {
	report := agent("usage.report", map[string]any{"model": "gpt-a", "usage": map[string]any{"inputTokens": 120, "outputTokens": 24}, "durationMs": 480})
	receipt := uas.Event{Type: "usage.report", Provenance: map[string]any{"component": "usage", "phase": "agent"}, Data: map[string]any{"model": "gpt-b", "usage": map[string]any{"inputTokens": 140}}}
	r, err := Compare(t.Context(), []uas.Event{report}, []uas.Event{receipt}, "full", Options{})
	require.NoError(t, err)
	require.InDelta(t, 120, r.Left.Totals["inputTokens"], 1e-12)
	require.InDelta(t, 480, r.Left.Totals["requestMs"], 1e-12)
	require.Positive(t, *r.Channels["resources"].Distance)
	require.Positive(t, *r.Channels["model"].Distance)
	r, err = Compare(t.Context(), []uas.Event{report, receipt}, []uas.Event{receipt}, "efficiency", Options{})
	require.NoError(t, err)
	require.Equal(t, r.Right.Totals, r.Left.Totals)
	require.Zero(t, *r.Channels["resources"].Distance)
}

func TestBranchParentEvidence(t *testing.T) {
	start := func(parent, previous string) uas.Event {
		e := agent("subagent.started", map[string]any{"parentId": parent})
		e.AgentID, e.ParentID = "child", previous
		return e
	}
	call := tool("read")
	call.AgentID = "child"
	left := []uas.Event{call, start("a", "previous")}
	r, err := Compare(t.Context(), left, []uas.Event{start("b", "previous"), call}, "behavior", Options{})
	require.NoError(t, err)
	require.Len(t, r.Branches, 2)
	require.Nil(t, r.Branches[0].RightEvent)
	require.Nil(t, r.Branches[1].LeftEvent)
	r, err = Compare(t.Context(), left, []uas.Event{start("a", "unrelated"), call}, "behavior", Options{})
	require.NoError(t, err)
	require.Len(t, r.Branches, 1)
	require.Zero(t, *r.Branches[0].Channels["behavior"].Distance)
	_, err = Compare(t.Context(), append(left, start("b", "other")), nil, "full", Options{})
	require.ErrorContains(t, err, "ambiguous UAS parent")
	conflict := start("a", "previous")
	conflict.Data["agentId"] = "b"
	_, err = Compare(t.Context(), []uas.Event{conflict}, nil, "full", Options{})
	require.ErrorContains(t, err, "ambiguous UAS parent")
}

func TestScopedChildLaunchers(t *testing.T) {
	seq := func(session, caller string) []uas.Event {
		start := agent("subagent.started", map[string]any{"sessionId": session, "toolCallId": "launch", "parentId": caller})
		start.AgentID = "child"
		call := tool("read")
		call.Data["sessionId"], call.Data["parentToolUseId"] = session, "launch"
		return []uas.Event{call, start}
	}
	events := append(seq("first", "a"), seq("second", "b")...)
	r, err := Compare(t.Context(), events, events, "full", Options{IncludePath: true})
	require.NoError(t, err)
	require.Len(t, r.Branches, 2)
	for i, branch := range r.Branches {
		require.Equal(t, 2*i, branch.Channels["behavior"].Path[0].Left)
		require.Equal(t, 2*i+1, branch.Channels["execution"].Path[0].Right)
	}
	a, b := tool("read"), tool("read")
	a.AgentID, b.AgentID = "child", "child"
	a.Data["parentToolCallId"], b.Data["parentToolCallId"] = "launch-a", "launch-b"
	r, err = Compare(t.Context(), []uas.Event{a}, []uas.Event{b}, "behavior", Options{})
	require.NoError(t, err)
	require.Len(t, r.Branches, 2)
	require.Nil(t, r.Branches[0].RightEvent)
}

func TestPortableSecurityEvidence(t *testing.T) {
	denial := func(id string) uas.Event {
		return agent("session.result", map[string]any{"permissionDenials": []any{map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": map[string]any{"command": "cat file"}}}})
	}
	rpc := func(phase, path string) uas.Event {
		return uas.Event{Type: "mcp.rpc.response", Data: map[string]any{"integrityBelowMinimum": true}, Provenance: map[string]any{"component": "mcp", "phase": phase, "path": path}}
	}
	const path = "mcp-logs/rpc-messages.jsonl"
	left := []uas.Event{denial("a")}
	right := []uas.Event{denial("b"), rpc("agent", "other"), rpc("detection", path)}
	r, err := Compare(t.Context(), left, right, "security", Options{})
	require.NoError(t, err)
	require.Zero(t, *r.Channels["security"].Distance)
	require.Empty(t, r.Changes)
	r, err = Compare(t.Context(), left, append(right, rpc("agent", path)), "behavior", Options{})
	require.NoError(t, err)
	require.Equal(t, []Change{{Kind: "mcp.integrity_denied", Side: "right", Event: 3}}, r.Changes)
}

func TestMaskedIdentityNeverCancels(t *testing.T) {
	events := fixture(t, "base")
	events[4].Data["host"] = "[REDACTED]"
	events[5].Data["serverName"] = "***"
	events[2].Data["mcpServerName"] = "<redacted>"
	r, err := Compare(t.Context(), events, events, "full", Options{})
	require.NoError(t, err)
	for _, name := range []string{"network", "security", "behavior"} {
		require.Equal(t, Redacted, r.Channels[name].Status)
		require.Nil(t, r.Channels[name].Distance)
	}
	require.Len(t, r.Changes, 4)
	require.Equal(t, 1, *r.Left.Denials)
	require.Nil(t, r.AdditionalDenials)
}

func TestExecutionConclusion(t *testing.T) {
	run := func(conclusion string) []uas.Event {
		return []uas.Event{{Type: "execution.result", Data: map[string]any{"conclusion": conclusion}, Provenance: map[string]any{"component": "execution"}}}
	}
	r, err := Compare(t.Context(), run("success"), run("failure"), "execution", Options{})
	require.NoError(t, err)
	require.Positive(t, *r.Channels["execution"].Distance)
}

func TestMainInferenceIsRoot(t *testing.T) {
	call := tool("read")
	call.ID = "start"
	inference := agent("context.inference", map[string]any{"agentId": "main", "model": "gpt-a", "usage": map[string]any{"inputTokens": 30}})
	inference.ParentID = "start"
	seq := []uas.Event{call, inference}
	r, err := Compare(t.Context(), seq, seq, "full", Options{Shared: true, IncludePath: true})
	require.NoError(t, err)
	require.Empty(t, r.Branches)
	require.Equal(t, []dtw.Pair{{Left: 1, Right: 1}}, r.Channels["resources"].Path)
	inference.AgentID = "child"
	r, err = Compare(t.Context(), seq, []uas.Event{call, inference}, "full", Options{})
	require.NoError(t, err)
	require.Len(t, r.Branches, 1)
	require.Nil(t, r.Channels["resources"].Distance)
}

func TestPublishedRedactions(t *testing.T) {
	const mask = "***REDACTED***"
	msg := agent("assistant.message", map[string]any{"model": mask})
	r, err := Compare(t.Context(), []uas.Event{msg}, []uas.Event{msg}, "model", Options{})
	require.NoError(t, err)
	require.Equal(t, Redacted, r.Channels["model"].Status)
	require.Nil(t, r.Channels["model"].Distance)
	for _, k := range []string{"toolCallId", "messageId", "turnId", "sessionId", "conversationId"} {
		start := tool("read")
		end := agent("tool.execution_complete", map[string]any{"durationMs": 10, "success": false})
		start.ID, end.ParentID = mask, mask
		start.Data[k], end.Data[k] = mask, mask
		if k == "sessionId" || k == "conversationId" {
			start.Data["toolCallId"], end.Data["toolCallId"] = "visible", "visible"
		}
		seq := []uas.Event{start, end}
		r, err = Compare(t.Context(), seq, seq, "full", Options{Shared: true})
		require.NoError(t, err)
		require.Nil(t, r.Channels["resources"].Distance, k)
		require.Equal(t, []int{1}, r.Channels["resources"].UnattributedLeft, k)
		r, err = Compare(t.Context(), seq, []uas.Event{start}, "behavior", Options{})
		require.NoError(t, err)
		require.Zero(t, *r.Channels["behavior"].Distance, k)
	}
	child := tool("read")
	child.AgentID = mask
	r, err = Compare(t.Context(), []uas.Event{child}, []uas.Event{child}, "behavior", Options{})
	require.NoError(t, err)
	require.Len(t, r.Branches, 2)
	require.Nil(t, r.Branches[0].RightEvent)
}

func TestUpstreamHTTPStatus(t *testing.T) {
	failure := func(d map[string]any) []uas.Event {
		return []uas.Event{{Type: "firewall.upstream_error", Provenance: map[string]any{"component": "firewall", "phase": "agent"}, Data: d}}
	}
	a := failure(map[string]any{"httpStatus": 401})
	r, err := Compare(t.Context(), a, failure(map[string]any{"httpStatus": 503}), "network", Options{})
	require.NoError(t, err)
	require.Positive(t, *r.Channels["network"].Distance)
	require.Len(t, r.Changes, 2)
	a[0].Data["status"] = 503
	r, err = Compare(t.Context(), a, failure(map[string]any{"status": 401}), "network", Options{})
	require.NoError(t, err)
	require.Zero(t, *r.Channels["network"].Distance)
	require.Empty(t, r.Changes)
}

func TestSubagentCacheUnits(t *testing.T) {
	request := func(read, write any) []uas.Event {
		e := agent("subagent.request", map[string]any{"inputTokens": 10, "cacheReadTokens": read, "cacheWriteTokens": write})
		e.AgentID = "reader"
		return []uas.Event{e}
	}
	r, err := Compare(t.Context(), request(3, 4), request(6, 8), "efficiency", Options{})
	require.NoError(t, err)
	require.InDelta(t, 3, r.Left.Totals["cacheReadInputTokens"], 1e-12)
	require.InDelta(t, 4, r.Left.Totals["cacheCreationInputTokens"], 1e-12)
	require.Positive(t, *r.Branches[0].Channels["resources"].Distance)
	r, err = Compare(t.Context(), request("***REDACTED***", 4), request(3, "***"), "efficiency", Options{})
	require.NoError(t, err)
	require.Equal(t, Redacted, r.Branches[0].Channels["resources"].Status)
	require.Nil(t, r.Branches[0].Channels["resources"].Distance)
}

func BenchmarkCompare(b *testing.B) {
	for _, n := range []int{10, 100, 1000, 10000} {
		seq := make([]uas.Event, 0, n)
		for i := range n {
			seq = append(seq, agent("tool.execution_start", map[string]any{"toolCallId": strconv.Itoa(i), "toolName": "read", "model": "gpt-a"}))
		}
		for _, shared := range []bool{false, true} {
			b.Run(fmt.Sprintf("%d/shared=%t", n, shared), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					r, err := Compare(b.Context(), seq, seq, "full", Options{Shared: shared, MaxCells: 200_000_000, MaxBytes: 128 << 20})
					if err != nil || r.Channels["model"].Distance == nil {
						b.Fatal(r.Cells, err)
					}
				}
			})
		}
	}
}
