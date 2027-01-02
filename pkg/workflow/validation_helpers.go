// This file provides validation helper functions for agentic workflow compilation.
//
// This file contains reusable validation helpers for common validation patterns
// such as integer range validation, string validation, and list membership checks.
// These utilities are used across multiple workflow configuration validation functions.
//
// # Available Helper Functions
//
//   - validationerror.ValidateIntRange() - Validates that an integer value is within a specified range (shared)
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
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/triggers"
)

var validationHelpersLog = logger.New("workflow:validation_helpers")

// containsTrigger reports whether the given 'on:' section value includes
// the named trigger. It handles the three GitHub Actions forms:
//   - string:          "on: <triggerName>"
//   - []any:           "on: [push, <triggerName>]"
//   - map[string]any:  "on:\n  <triggerName>: ..."
func containsTrigger(onSection any, triggerName string) bool {
	found := triggers.HasAny(onSection, triggerName)
	validationHelpersLog.Printf("containsTrigger: trigger=%s, found=%t", triggerName, found)
	return found
}
