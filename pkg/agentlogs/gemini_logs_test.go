//go:build !integration

package agentlogs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGeminiEngineParseLogMetrics(t *testing.T) {
	t.Run("parses metrics from json lines", func(t *testing.T) {
		logContent := `not-json
{"response":"first response","stats":{"models":{"model-a":{"input_tokens":10,"output_tokens":5}},"tools":{"bash":{},"github.search":{}}}}
{"response":"","stats":{"models":{"model-a":{"input_tokens":1,"output_tokens":1}},"tools":{"bash":{}}}}`

		metrics := Lookup("gemini")(logContent, false)

		assert.Equal(t, 1, metrics.Turns)
		assert.Equal(t, 17, metrics.TokenUsage)
		assert.Equal(t, map[string]int{
			"bash":          2,
			"github.search": 1,
		}, toolCallCountsByName(metrics.ToolCalls))
	})

	t.Run("counts responses without stats as turns", func(t *testing.T) {
		logContent := `{"response":"no stats here"}`

		metrics := Lookup("gemini")(logContent, false)

		assert.Equal(t, 1, metrics.Turns)
		assert.Equal(t, 0, metrics.TokenUsage)
		assert.Empty(t, metrics.ToolCalls)
	})

	t.Run("returns zero metrics for empty input", func(t *testing.T) {
		metrics := Lookup("gemini")("", false)
		assert.Equal(t, LogMetrics{
			Turns:      0,
			TokenUsage: 0,
			ToolCalls:  []ToolCallInfo{},
		}, metrics)
	})
}

// toolCallCountsByName converts a slice of ToolCallInfo into a map of tool name to call count.
// Used across engine-level log parsing tests.
func toolCallCountsByName(toolCalls []ToolCallInfo) map[string]int {
	counts := make(map[string]int, len(toolCalls))
	for _, toolCall := range toolCalls {
		counts[toolCall.Name] = toolCall.CallCount
	}

	return counts
}
