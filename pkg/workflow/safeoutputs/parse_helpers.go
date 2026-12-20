// This file provides parse helper functions for agentic workflow compilation.
//
// These helpers handle coercion and preprocessing of raw configuration data
// before it is passed to validation or generation code.
//
// # Available Helper Functions
//
//   - parseStringSliceAny() - Canonical coercion of []string/[]any to []string; skips non-string items.
//     For GitHub Actions fields where a bare string is valid shorthand for a single-element list
//     (e.g. `needs: job-name`, `state: failure`), handle the string case explicitly at the call site.
//   - coerceStringOrArrayField() - Converts a single string scalar field into a one-element []string
//     for fields that accept either a single value or an array in workflow YAML.
//
// Config normalization helpers such as preprocessProtectedFilesField now live in
// config_preprocessing.go.

package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var parseHelpersLog = logger.New("workflow:parse_helpers")

// coerceStringOrArrayField converts configData[key] from a string to []string{value}
// so YAML unmarshaling into []string fields succeeds for single-value shorthand.
//
// When key is missing, nil, or already a non-string type, this function is a no-op.
// The debugLog parameter is optional; pass nil to suppress debug output.
func coerceStringOrArrayField(configData map[string]any, key string, debugLog *logger.Logger) {
	if configData == nil {
		return
	}

	if value, exists := configData[key]; exists {
		if stringValue, ok := value.(string); ok {
			configData[key] = []string{stringValue}
			if debugLog != nil {
				debugLog.Printf("Converted single %s string to array before unmarshaling", key)
			} else {
				parseHelpersLog.Printf("Coerced %s scalar to single-element array (no caller log provided)", key)
			}
		}
	}
}

// coerceStringOrArrayFields applies coerceStringOrArrayField to multiple keys.
func coerceStringOrArrayFields(configData map[string]any, keys []string, debugLog *logger.Logger) {
	if parseHelpersLog.Enabled() && configData != nil {
		parseHelpersLog.Printf("coerceStringOrArrayFields: keys=%d", len(keys))
	}
	for _, key := range keys {
		coerceStringOrArrayField(configData, key, debugLog)
	}
}

// ParseStringSliceAny keeps only string entries in list values.
func ParseStringSliceAny(raw any, debugLog *logger.Logger) []string {
	return slicedecode.ParseStringSliceAny(raw, debugLog)
}
