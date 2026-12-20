package slicedecode

import (
	"github.com/github/gh-aw/pkg/logger"
)

var parseHelpersLog = logger.New("workflow:parse_helpers")

// ParseStringSliceAny coerces a raw any value into a []string.
// It accepts a []string (returned as-is), []any (string elements extracted),
// or nil (returns nil). Non-string elements inside a []any are skipped.
// The log parameter is optional; nil logs a summary instead of individual skips.
//
// Bare string scalars are intentionally NOT wrapped — this preserves the existing
// contract for callers (e.g. ParseStringArrayFromConfig) that treat a scalar string
// as a type error rather than a single-element list.
//
// When GitHub Actions syntax allows a scalar as shorthand for a single-element list
// (e.g. `needs: "job-name"`, `state: "failure"`), handle the string case explicitly
// before calling this function:
//
//	if s, ok := raw.(string); ok { return []string{s} }
//	return ParseStringSliceAny(raw, debugLog)
func ParseStringSliceAny(raw any, debugLog *logger.Logger) []string {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		// Already the right type — return directly without copying.
		return v
	case []any:
		result := make([]string, 0, len(v))
		skipped := 0
		for _, item := range v {
			if s, ok := item.(string); ok {
				result = append(result, s)
			} else {
				skipped++
				if debugLog != nil {
					debugLog.Printf("parseStringSliceAny: skipping non-string item: %T", item)
				}
			}
		}
		if skipped > 0 && debugLog == nil {
			parseHelpersLog.Printf("parseStringSliceAny: skipped %d non-string item(s) from []any of length %d", skipped, len(v))
		}
		return result
	default:
		if debugLog != nil {
			debugLog.Printf("parseStringSliceAny: unexpected type %T, ignoring", raw)
		} else {
			parseHelpersLog.Printf("parseStringSliceAny: unexpected type %T, returning nil", raw)
		}
		return nil
	}
}
