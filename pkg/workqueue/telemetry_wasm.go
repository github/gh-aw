//go:build js || wasm

package workqueue

import "time"

// WASM builds observe nothing: no span is exported and no failure classified.

func defaultSpanExporter(func(string) string, string, []telemetryAttribute, time.Time, time.Time, bool) {
}

func telemetryControlErrorType(error) string { return "" }
