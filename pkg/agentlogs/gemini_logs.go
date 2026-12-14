package agentlogs

import (
	"github.com/github/gh-aw/pkg/logger"
)

var geminiLogsLog = logger.New("agentlogs:gemini_logs")

// parseGemini parses Gemini CLI log output and extracts metrics.
// Gemini CLI outputs a single JSON response when using --output-format json.
// We parse the last valid JSON line (most complete response) and aggregate stats.
func parseGemini(logContent string, verbose bool) LogMetrics {
	return parseStatsJSONLMetrics(logContent, verbose, "Gemini", geminiLogsLog)
}
