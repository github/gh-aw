// This file provides validation helper functions for agentic workflow compilation.
//
// This file contains reusable validation helpers for common validation patterns
// such as integer range validation, string validation, and list membership checks.
// These utilities are used across multiple workflow configuration validation functions.
//
// # Available Helper Functions
//
//   - validateIntRange() - Validates that an integer value is within a specified range
//   - containsTrigger() - Reports whether an 'on:' section includes a named trigger
//
// # Design Rationale
//
// These helpers consolidate 76+ duplicate validation patterns identified in the
// semantic function clustering analysis. By extracting common patterns, we:
//   - Reduce code duplication across 32 validation files
//   - Provide consistent validation behavior
//   - Make validation code more maintainable and testable
//   - Reduce cognitive overhead when writing new validators
//
// For the validation architecture overview, see validation.go.
// Parse/coercion helpers live in parse_helpers.go and config_preprocessing.go.

package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var validationHelpersLog = logger.New("workflow:validation_helpers")

// nestedYAMLExample renders a dotted field path (e.g. "sandbox.mcp.port") as a
// nested YAML mapping example with the given scalar value on the innermost key
// (e.g. "sandbox:\n  mcp:\n    port: 1"). Fields without dots are rendered as a
// single "field: value" line.
func nestedYAMLExample(fieldName string, value any) string {
	parts := strings.Split(fieldName, ".")
	var b strings.Builder
	for i, part := range parts {
		indent := strings.Repeat("  ", i)
		if i == len(parts)-1 {
			fmt.Fprintf(&b, "%s%s: %v", indent, part, value)
		} else {
			fmt.Fprintf(&b, "%s%s:\n", indent, part)
		}
	}
	return b.String()
}

// validateIntRange validates that a value is within the specified inclusive range [min, max].
// It returns an error if the value is outside the range, with a descriptive message
// including the field name and the actual value.
//
// Parameters:
//   - value: The integer value to validate
//   - min: The minimum allowed value (inclusive)
//   - max: The maximum allowed value (inclusive)
//   - fieldName: A human-readable name for the field being validated (used in error messages)
//
// Returns:
//   - nil if the value is within range
//   - error with a descriptive message if the value is outside the range
//
// Example:
//
//	err := validateIntRange(port, 1, 65535, "port")
//	if err != nil {
//	    return err
//	}
func validateIntRange(value, min, max int, fieldName string) error {
	if value < min || value > max {
		return fmt.Errorf("%s must be between %d and %d, got %d. Expected an integer in this inclusive range. Example:\n%s",
			fieldName, min, max, value, nestedYAMLExample(fieldName, min))
	}
	return nil
}

// validateStringEnumField checks that a config field, if present, contains one
// of the allowed string values. Non-string values and unrecognised strings are
// removed from the map (treated as absent) and a warning is logged. Use this
// for fields that are pure string enums with no boolean shorthand.
//
// GitHub Actions expression strings (e.g. "${{ inputs.policy }}") are accepted
// without enum validation and passed through unchanged; the resolved value is
// validated at runtime by the safe-output handler.
func validateStringEnumField(configData map[string]any, fieldName string, allowed []string, debugLog *logger.Logger) {
	if configData == nil {
		return
	}
	val, exists := configData[fieldName]
	if !exists || val == nil {
		return
	}
	strVal, ok := val.(string)
	if !ok {
		if debugLog != nil {
			debugLog.Printf("Invalid %s value %v (must be one of %v), ignoring", fieldName, val, allowed)
		}
		delete(configData, fieldName)
		return
	}
	// GitHub Actions expressions are validated at runtime by the handler.
	if conditions.ContainsExpression(strVal) {
		if debugLog != nil {
			debugLog.Printf("%s value is a GitHub Actions expression, skipping compile-time enum validation", fieldName)
		}
		return
	}
	if !slices.Contains(allowed, strVal) {
		if debugLog != nil {
			debugLog.Printf("Invalid %s value %v (must be one of %v), ignoring", fieldName, val, allowed)
		}
		delete(configData, fieldName)
	}
}

// containsTrigger reports whether the given 'on:' section value includes
// the named trigger. It handles the three GitHub Actions forms:
//   - string:          "on: <triggerName>"
//   - []any:           "on: [push, <triggerName>]"
//   - map[string]any:  "on:\n  <triggerName>: ..."
func containsTrigger(onSection any, triggerName string) bool {
	found := false
	switch on := onSection.(type) {
	case string:
		found = on == triggerName
	case []any:
		for _, trigger := range on {
			if triggerStr, ok := trigger.(string); ok && triggerStr == triggerName {
				found = true
				break
			}
		}
	case map[string]any:
		_, found = on[triggerName]
	}
	validationHelpersLog.Printf("containsTrigger: trigger=%s, found=%t", triggerName, found)
	return found
}
