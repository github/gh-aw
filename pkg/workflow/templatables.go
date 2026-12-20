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

package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type TemplatableInt32 = model.TemplatableInt32

type TemplatableBool = model.TemplatableBool

// templatableBoolEnvVarValue returns only staged values that must be preserved
// in env vars at runtime. Literal false is treated the same as unset, while
// literal true and GitHub Actions expressions must be propagated.
func templatableBoolEnvVarValue(value *TemplatableBool) *string {
	if value == nil {
		return nil
	}
	s := value.String()
	if s == "true" || conditions.IsExpression(s) {
		return &s
	}
	return nil
}

func resolveSafeOutputsStagedValue(trialMode bool, staged *TemplatableBool) *string {
	if trialMode {
		s := "true"
		return &s
	}
	return templatableBoolEnvVarValue(staged)
}

// buildTemplatableEnvVar returns a YAML environment variable entry for a
// templatable field. If value is a GitHub Actions expression it is
// embedded unquoted so that GitHub Actions can evaluate it at runtime;
// otherwise the literal string is quoted. Returns nil if value is nil.
func buildTemplatableEnvVar(envVarName string, value *string) []string {
	if value == nil {
		return nil
	}
	v := *value
	if conditions.IsExpression(v) {
		return []string{fmt.Sprintf("          %s: %s\n", envVarName, v)}
	}
	return []string{fmt.Sprintf("          %s: %q\n", envVarName, v)}
}

// buildTemplatableBoolEnvVar returns a YAML environment variable entry for a
// templatable boolean field. If value is a GitHub Actions expression it is
// embedded unquoted so that GitHub Actions can evaluate it at runtime;
// otherwise the literal string is quoted. Returns nil if value is nil.
func buildTemplatableBoolEnvVar(envVarName string, value *string) []string {
	return buildTemplatableEnvVar(envVarName, value)
}

// buildTemplatableIntEnvVar returns a YAML environment variable entry for a
// templatable integer field. If value is a GitHub Actions expression it is
// embedded unquoted so that GitHub Actions can evaluate it at runtime;
// otherwise the literal string is quoted. Returns nil if value is nil.
func buildTemplatableIntEnvVar(envVarName string, value *string) []string {
	return buildTemplatableEnvVar(envVarName, value)
}

type TemplatableBoolOrInt = model.TemplatableBoolOrInt
