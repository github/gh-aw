// Package workflow – templatable field helpers
//
// A "templatable" field is a safe-output config field that:
//   - Does NOT affect the generated .lock.yml file (i.e. it carries no
//     compile-time information that changes the workflow YAML structure).
//   - CAN be supplied as a literal value (bool/string/int …) OR as a
//     GitHub Actions expression ("${{ inputs.foo }}") that is evaluated at
//     runtime when the env var containing the JSON config is expanded.
//
// # Go side
//
// TemplatableInt32 is a named type that handles JSON unmarshaling of both
// integer literals and GitHub Actions expression strings transparently.
// Use it for any frontmatter field that accepts "${{ inputs.N }}" alongside
// plain integers (e.g. timeout-minutes).
//
// preprocessBoolFieldAsString and preprocessIntFieldAsString live in
// config_preprocessing.go. They must be called before YAML unmarshaling so
// *string fields can accept both literal values and GitHub Actions expressions.
//
// # JS side
//
// parseBoolTemplatable and parseIntTemplatable (in templatable.cjs) are
// the counterparts used by safe-output handlers when reading the JSON
// config at runtime.

package safeoutputs

import (
	"strconv"

	"github.com/github/gh-aw/pkg/workflow/model"
)

func TemplatableBoolPtrToStringPtr(value *model.TemplatableBool) *string {
	if value == nil {
		return nil
	}
	s := value.String()
	return &s
}

func TemplatableBoolIsTrue(value *model.TemplatableBool) bool {
	return value != nil && value.String() == "true"
}

// AddTemplatableBool adds a templatable boolean field to the handler config.
//
// The stored JSON value depends on the content of *value:
//   - "true"  → JSON boolean true   (backward-compatible with existing handlers)
//   - "false" → JSON boolean false
//   - any other string (GitHub Actions expression) → stored as a JSON string so
//     that GitHub Actions can evaluate it at runtime when the env var that
//     contains the JSON config is expanded
//   - nil → field is omitted
func (b *handlerConfigBuilder) AddTemplatableBool(key string, value *string) *handlerConfigBuilder {
	if value == nil {
		return b
	}
	switch *value {
	case "true":
		b.config[key] = true
	case "false":
		b.config[key] = false
	default:
		b.config[key] = *value // expression string – evaluated at runtime
	}
	return b
}

// AddTemplatableInt adds a templatable integer field to the handler config.
//
// The stored JSON value depends on the content of *value:
//   - a numeric string (e.g. "5") → JSON number (backward-compatible with existing handlers)
//   - any other string (GitHub Actions expression) → stored as a JSON string so
//     that GitHub Actions can evaluate it at runtime when the env var that
//     contains the JSON config is expanded
//   - nil → field is omitted
func (b *handlerConfigBuilder) AddTemplatableInt(key string, value *string) *handlerConfigBuilder {
	if value == nil {
		return b
	}
	v := *value
	// If it parses as an integer, store as JSON number for backward compatibility
	if n, err := strconv.Atoi(v); err == nil {
		if n > 0 {
			b.config[key] = n
		}
		return b
	}
	// Otherwise it's a GitHub Actions expression – store as string
	b.config[key] = v
	return b
}

// DefaultIntStr returns a pointer to the string representation of n.
// Used to set default values for templatable integer fields when the field is nil.
func DefaultIntStr(n int) *string {
	s := strconv.Itoa(n)
	return &s
}

// TemplatableIntValue parses a *string templatable integer value to int.
// Returns 0 if value is nil or is a GitHub Actions expression (not evaluable at compile time).
// Returns the parsed integer for literal numeric strings.
func TemplatableIntValue(value *string) int {
	if value == nil {
		return 0
	}
	if n, err := strconv.Atoi(*value); err == nil {
		return n
	}
	return 0 // expression strings are not evaluable at compile time
}
