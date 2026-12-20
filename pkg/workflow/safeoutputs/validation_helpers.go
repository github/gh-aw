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

package safeoutputs

import (
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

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
