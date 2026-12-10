//go:build !integration

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

// Native graders must be a deterministic function of the payload bytes and data-only definition.
// These guards exercise repeated, interleaved and map-heavy replays; they do not prove purity.
func TestNativeBuiltinGradersAreDeterministicAndDoNotMutatePayload(t *testing.T) {
	definitions := nativeDefaultGraderDefinitions(t)
	for _, meta := range workflow.BuiltinGraderRegistry {
		if isNativeFirewallGrader(meta.ID) {
			definitions = append(definitions, graderRunDefinition{ID: meta.ID, Name: meta.Name, Source: "builtin", Unit: meta.Unit, Direction: meta.Direction, Threshold: meta.Threshold})
		}
	}

	var payloads [][]byte
	for _, fixture := range nativeGraderParityFixtures() {
		payloads = append(payloads, []byte(fixture.session))
	}
	for _, c := range firewallNativeTestCases(t) {
		payloads = append(payloads, []byte(c.session))
	}
	payloads = append(payloads, manyNativeFirewallRequests(500))

	grade := func(definition graderRunDefinition, payload []byte) string {
		var output bytes.Buffer
		handled, err := runNativeBuiltinGrader(definition, payload, &output)
		require.True(t, handled, definition.ID)
		if err != nil {
			return "error: " + err.Error()
		}
		return output.String()
	}
	originals := make([][]byte, len(payloads))
	expected := make([][]string, len(payloads))
	for i, payload := range payloads {
		originals[i] = slices.Clone(payload)
		for _, definition := range definitions {
			expected[i] = append(expected[i], grade(definition, payload))
		}
	}
	for j, definition := range definitions {
		if isNativeFirewallGrader(definition.ID) && definition.ID != "network-denial-count" {
			require.NotContains(t, expected[len(payloads)-1][j], `"value": null`, definition.ID)
		}
	}
	// Interleave in reverse order, repeatedly, so map iteration order and prior calls vary.
	for range 5 {
		for i, payload := range slices.Backward(payloads) {
			for j, definition := range slices.Backward(definitions) {
				require.Equal(t, expected[i][j], grade(definition, payload), "payload %d grader %s", i, definition.ID)
			}
		}
	}
	for i := range payloads {
		require.Equal(t, originals[i], payloads[i], "payload %d mutated", i)
	}
}

// Many distinct request IDs populate the per-call request map, whose iteration order Go randomizes.
func manyNativeFirewallRequests(count int) []byte {
	const proxy = "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl"
	events := []string{fmt.Sprintf(`{"type":"session.collection","data":{"sources":[{"component":"firewall","phase":"agent","path":%q,"events":%d}]},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl"}}`, proxy, count)}
	for index := range count {
		purpose, caller := "agent", "caller_header"
		switch index % 3 {
		case 1:
			purpose = "subagent"
		case 2:
			purpose, caller = "routing_classification", "awf"
		}
		data, _ := json.Marshal(map[string]any{
			"requestId": fmt.Sprintf("r%d", index), "purpose": purpose, "callerSource": caller,
			"usage": map[string]any{"inputTokens": index*7 + 1, "outputTokens": index%11 + 1, "inputTokensIncludeCache": true},
		})
		events = append(events, fmt.Sprintf(`{"type":"firewall.token_usage","data":%s,"provenance":{"component":"firewall","phase":"agent","path":%q,"index":%d}}`, data, proxy, index))
	}
	return []byte("[" + strings.Join(events, ",") + "]")
}
