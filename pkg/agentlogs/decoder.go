// Package agentlogs decodes runtime agent logs independently of workflow compilation.
package agentlogs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var decoderLog = logger.New("agentlogs:decoder")

// Decoder extracts metrics from the contents of a single agent log.
type Decoder func(logContent string, verbose bool) LogMetrics

var decoders = map[string]Decoder{
	"claude":  parseClaude,
	"codex":   parseCodex,
	"copilot": parseCopilot,
	"gemini":  parseGemini,
	"pi":      parsePi,
}

// Lookup returns nil for engines without a native log decoder.
func Lookup(engineID string) Decoder {
	decoder := decoders[engineID]
	if decoder == nil {
		decoderLog.Printf("No native log decoder for engine: %s", engineID)
	}
	return decoder
}

// EngineIDs preserves the alphabetical tie-break used by audit when inferring an engine.
func EngineIDs() []string {
	return sliceutil.SortedKeys(decoders)
}
