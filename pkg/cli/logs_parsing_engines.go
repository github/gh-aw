// This file provides command-line interface functionality for gh-aw.
// This file (logs_parsing_engines.go) contains engine-specific log parsing
// functionality for various AI engines (Claude, Copilot, Codex, Custom).
//
// Key responsibilities:
//   - Parsing log files using engine-specific parsers
//   - Detecting and parsing GitHub Copilot coding agent logs
//   - Returning empty metrics when no decoder is available

package cli

import (
	"fmt"
	"os"

	"github.com/github/gh-aw/pkg/agentlogs"
	"github.com/github/gh-aw/pkg/logger"
)

var logsParsingEnginesLog = logger.New("cli:logs_parsing_engines")

func parseLogFileWithEngine(filePath string, decode agentlogs.Decoder, isGitHubCopilotCodingAgent bool, verbose bool) (LogMetrics, error) {
	logsParsingEnginesLog.Printf("Parsing log file: %s, isGitHubCopilotCodingAgent=%v", filePath, isGitHubCopilotCodingAgent)
	// Read the entire log file at once to avoid JSON parsing issues from chunked reading
	content, err := os.ReadFile(filePath)
	if err != nil {
		logsParsingEnginesLog.Printf("Failed to read log file: %v", err)
		return LogMetrics{}, fmt.Errorf("error reading log file: %w", err)
	}

	logContent := string(content)
	logsParsingEnginesLog.Printf("Read %d bytes from log file", len(logContent))

	// If this is a GitHub Copilot coding agent run, use the specialized parser
	if isGitHubCopilotCodingAgent {
		logsParsingEnginesLog.Print("Using GitHub Copilot coding agent parser")
		return ParseCopilotCodingAgentLogMetrics(logContent, verbose), nil
	}

	if decode != nil {
		return decode(logContent, verbose), nil
	}

	logsParsingEnginesLog.Print("No native log decoder available")
	return LogMetrics{}, nil
}
