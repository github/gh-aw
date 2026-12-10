package cli

import (
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNativeBuiltinGradersMatchJavaScriptContextEfficiency(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	permissionFlag, err := graderNodePermissionFlag(context.Background(), nodePath)
	if err != nil {
		t.Skipf("Node.js permission support unavailable: %v", err)
	}
	fixtures := nativeContextEfficiencyFixtures(t)
	var definitions []graderRunDefinition
	for _, id := range nativeContextEfficiencyGraderIDs {
		definitions = append(definitions, graderRunDefinition{ID: id, Source: "builtin"})
		if id != "total-conversation-tokens" && id != "context-growth-rate" {
			for _, mode := range []string{"observed", "whole-run"} {
				definitions = append(definitions, graderRunDefinition{ID: id, Source: "builtin", Config: map[string]any{"evidence-mode": mode}})
			}
		}
	}
	jsResults := runJavaScriptBuiltinGraders(t, nodePath, permissionFlag, fixtures, definitions)
	for i, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			for j, definition := range definitions {
				name := definition.ID + "-" + nativeString(definition.Config["evidence-mode"])
				t.Run(strings.TrimSuffix(name, "-"), func(t *testing.T) {
					native, err := gradeNativeContextEfficiency(definition, json.RawMessage(fixture.session))
					require.NoError(t, err)
					actual, err := json.Marshal(native)
					require.NoError(t, err)
					var expected map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(jsResults[i][j], &expected))
					for _, field := range []string{"id", "name", "unit", "status", "passed", "source", "implementation"} {
						delete(expected, field)
					}
					expectedJSON, err := json.Marshal(expected)
					require.NoError(t, err)
					require.JSONEq(t, string(expectedJSON), string(actual))
				})
			}
		})
	}
}

func TestNativeContextEfficiencyMeasurements(t *testing.T) {
	fixtures := nativeContextEfficiencyFixtures(t)
	for _, test := range []struct {
		fixture, id, mode string
		want              string
	}{
		{"complete-with-compaction", "peak-context-tokens", "", `{"value":140}`},
		{"complete-with-compaction", "mean-context-tokens", "", `{"value":66.25}`},
		{"complete-with-compaction", "p95-context-tokens", "", `{"value":120}`},
		{"complete-with-compaction", "total-conversation-tokens", "", `{"value":190}`},
		{"complete-with-compaction", "context-depth-work", "", `{"value":3720}`},
		{"complete-with-compaction", "output-weighted-context-depth", "", `{"value":106.28571428571429}`},
		{"complete-with-compaction", "context-window-utilization", "whole-run", `{"value":0.5}`},
		{"complete-with-compaction", "context-growth-rate", "", `{"value":20}`},
		{"nearest-rank", "p95-context-tokens", "", `{"value":19}`},
		{"task-only", "context-growth-rate", "", `{"value":-15}`},
		{"partial-conflicting", "mean-context-tokens", "observed", `{"value":12,"evidence":{"mode":"observed","sampleSize":1,"interpretation":"sample-statistic"}}`},
		{"partial-conflicting", "mean-context-tokens", "", `{"value":null,"message":"Complete, nonconflicting inference telemetry is unavailable."}`},
		{"inventory-missing-row", "peak-context-tokens", "observed", `{"value":null,"evidence":{"mode":"observed","sampleSize":0,"interpretation":"lower-bound"},"message":"No usable observations were recorded."}`},
		{"empty-covered", "context-depth-work", "", `{"value":0}`},
		{"empty-covered", "peak-context-tokens", "", `{"value":null,"message":"No inference calls were recorded."}`},
		{"work-outside-safe-integer", "context-depth-work", "", `{"value":null,"message":"The integer work total exceeds safe JSON numeric precision."}`},
		{"work-outside-safe-integer", "output-weighted-context-depth", "", `{"value":9007199254740992}`},
	} {
		t.Run(test.fixture+"/"+test.id+"/"+test.mode, func(t *testing.T) {
			var payload string
			for _, fixture := range fixtures {
				if fixture.name == test.fixture {
					payload = fixture.session
					break
				}
			}
			require.NotEmpty(t, payload)
			definition := graderRunDefinition{ID: test.id}
			if test.mode != "" {
				definition.Config = map[string]any{"evidence-mode": test.mode}
			}
			actual, err := gradeNativeContextEfficiency(definition, json.RawMessage(payload))
			require.NoError(t, err)
			encoded, err := json.Marshal(actual)
			require.NoError(t, err)
			require.JSONEq(t, test.want, string(encoded))
		})
	}
}

func TestNativeContextEfficiencyMalformedSession(t *testing.T) {
	definition := graderRunDefinition{ID: "mean-context-tokens"}
	for _, payload := range []string{`null`, `{}`, `[null]`, `[{"type":[],"data":{},"provenance":{}}]`, `[{"type":"context.inference","data":[],"provenance":{}}]`, `[] {}`, `[`} {
		t.Run(payload, func(t *testing.T) {
			result, err := gradeNativeContextEfficiency(definition, json.RawMessage(payload))
			require.Error(t, err)
			require.Nil(t, result)
		})
	}
}

func nativeContextEfficiencyFixtures(t *testing.T) []nativeGraderParityFixture {
	t.Helper()
	const path = "agent-session.jsonl"
	agent := func(index int, kind string, data map[string]any) nativeSessionEvent {
		return nativeSessionEvent{Type: kind, Data: data, Provenance: map[string]any{"component": "agent", "phase": "agent", "path": path, "index": index}}
	}
	inference := func(index int, callID, segmentID string, input, output any, capacity int64) nativeSessionEvent {
		return agent(index, "context.inference", map[string]any{
			"agentId": "agent", "conversationId": "conversation", "callId": callID,
			"segmentId": segmentID, "purpose": "task", "status": "completed", "contextWindowTokens": capacity,
			"usage": map[string]any{"inputTokens": input, "outputTokens": output, "inputTokensIncludeCache": true},
		})
	}
	coverage := agent(0, "context.coverage", map[string]any{"inference": true, "compaction": true})
	taskCoverage := agent(0, "context.coverage", map[string]any{"taskInference": true, "inference": false})
	first := inference(1, "one", "s0", 100, 10, 1000)
	second := inference(2, "two", "s0", 70, 20, 400)
	second.Data["usage"] = map[string]any{
		"inputTokens": 70, "outputTokens": 20, "inputTokensIncludeCache": false,
		"cacheReadInputTokens": 30, "cacheCreationInputTokens": 20,
	}
	compaction := agent(3, "session.compaction_end", map[string]any{
		"agentId": "agent", "conversationId": "conversation", "status": "success", "beforeSegmentId": "s0", "afterSegmentId": "s1",
	})
	third := inference(4, "three", "s1", 15, 5, 50)
	scoped := inference(5, "one", "s0", 30, 0, 60)
	scoped.Data["conversationId"] = "different"
	scoped.Data["status"] = "failed"
	manifest := func(count int) nativeSessionEvent {
		return nativeSessionEvent{Type: "session.collection", Data: map[string]any{"sources": []map[string]any{
			{"path": path, "events": count, "component": "agent", "phase": "agent"},
		}}, Provenance: map[string]any{"component": "collector", "phase": "conclusion", "path": "usage/aw_session.jsonl", "index": 0}}
	}
	warning := agent(3, "session.collection_warning", map[string]any{"path": path})
	usable := inference(2, "good", "s0", 12, 4, 10)
	usable.Data["usage"] = map[string]any{"inputTokens": 12, "outputTokens": 4, "cacheReadInputTokens": 0, "cacheCreationInputTokens": 0}
	conflict := inference(3, "one", "s0", 110, 10, 1000)
	bad := inference(4, "bad***", "s0", 20, 10, 100)
	bad.Data["purpose"] = "auxiliary"
	overflow := inference(5, "overflow", "s0", 30, 10, 100)
	overflow.Data["usage"] = map[string]any{"inputTokens": 30, "outputTokens": 10, "inputTokensIncludeCache": true, "overflowedTokens": []any{"inputTokens", []int{1}}}
	maxTokens := inference(1, "max", "s0", int64(nativeMaxSafeCount), 3, 100)
	task2 := inference(2, "two", "s0", 85, 10, 1000)
	differentCoordinate := inference(1, "different", "s0", 5, 1, 100)
	reused := inference(6, "reused", "s0", 25, 2, 100)
	reopen := agent(5, "session.compaction_end", map[string]any{
		"agentId": "agent", "conversationId": "conversation", "status": "success", "beforeSegmentId": "s1", "afterSegmentId": "s0",
	})
	empty := inference(1, "zero", "s0", 0, 0, 100)
	signedZero := inference(1, "zero", "s0", json.Number("-0"), 0, 100)
	wideNumeric := inference(2, "numeric", "s0", json.Number("1e400"), 3, 100)
	numericNull := inference(3, "numeric", "s0", nil, 3, 100)
	ranked := []nativeSessionEvent{coverage}
	for i := 1; i <= 20; i++ {
		ranked = append(ranked, inference(i, strconv.Itoa(i), "s0", 21-i, 0, 100))
	}

	fixtures := []struct {
		name   string
		events []nativeSessionEvent
	}{
		{"complete-with-compaction", []nativeSessionEvent{coverage, first, second, compaction, third, scoped, manifest(6)}},
		{"task-only", []nativeSessionEvent{taskCoverage, first, task2, bad}},
		{"partial-conflicting", []nativeSessionEvent{coverage, first, usable, first, conflict, bad, overflow}},
		{"inventory-missing-row", []nativeSessionEvent{coverage, first, manifest(3)}},
		{"inventory-duplicate-identical", []nativeSessionEvent{coverage, first, first, manifest(2)}},
		{"inventory-duplicate-conflicting", []nativeSessionEvent{coverage, first, differentCoordinate, manifest(2)}},
		{"collection-warning", []nativeSessionEvent{coverage, first, warning}},
		{"unlinked-segment-change", []nativeSessionEvent{coverage, first, third}},
		{"reused-segment", []nativeSessionEvent{coverage, first, second, compaction, third, reopen, reused}},
		{"empty-covered", []nativeSessionEvent{coverage}},
		{"empty-without-coverage", []nativeSessionEvent{}},
		{"recorded-zero", []nativeSessionEvent{coverage, empty}},
		{"numeric-fingerprints", []nativeSessionEvent{coverage, empty, signedZero, wideNumeric, numericNull}},
		{"work-outside-safe-integer", []nativeSessionEvent{coverage, maxTokens}},
		{"nearest-rank", ranked},
	}
	results := make([]nativeGraderParityFixture, 0, len(fixtures))
	for _, fixture := range fixtures {
		data, err := json.Marshal(fixture.events)
		require.NoError(t, err)
		results = append(results, nativeGraderParityFixture{name: fixture.name, session: string(data)})
	}
	return results
}
