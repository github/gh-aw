// This file provides automatic sanitization of GitHub Actions expressions in run: steps.
//
// # Shell Injection Prevention
//
// When a workflow step's run: field contains GitHub Actions expressions like
// ${{ github.event.issue.title }} or ${{ steps.foo.outputs.bar }}, an attacker
// who controls those values can inject arbitrary shell commands — a technique known
// as template injection or script injection.
//
// The safe pattern is to bind the expression to an environment variable in the
// step's env: block and then reference the variable as $VAR_NAME in the shell
// script.  The environment variable assignment is handled by the GitHub Actions
// runner and the value is treated as data, not code.
//
// # What this file does
//
// sanitizeRunStepExpressions inspects a step map and, for every ${{ ... }}
// expression that appears directly in the run: field (outside quoted heredoc bodies),
// it:
//   1. Generates a deterministic GH_AW_ environment variable name for the expression.
//   2. Adds the expression as a value under env: for that step.
//   3. Replaces the inline ${{ ... }} occurrence in the run: script with the
//      corresponding $GH_AW_... shell variable reference.
//
// The function returns the sanitized step map, a slice of human-readable
// descriptions of every substitution made (one entry per unique expression), and
// a boolean indicating whether any changes were made.
//
// # Warning behaviour
//
// Callers are expected to emit one compiler warning per unique expression that was
// extracted, describing what was changed and why, so that workflow authors are aware
// that their shell script was modified by the compiler.
//
// # Edge cases
//
// Shell comments and expanding heredoc bodies are sanitized because GitHub
// evaluates expressions before Bash sees them. Expressions in quoted heredocs
// cannot be rewritten without changing literal output, so validation rejects
// unsafe expressions that remain there.
// Scripts with unproven heredoc boundaries are left intact for validation to
// reject, rather than risking destructive replacements inside quoted data.

package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/shelltext"
)

var runStepSanitizerLog = logger.New("workflow:run_step_sanitizer")

// sanitizedExpression holds the details of one expression extracted from a run: step.
type sanitizedExpression struct {
	// Original is the full ${{ ... }} expression as it appeared in the run: script.
	Original string
	// EnvVar is the generated GH_AW_… environment variable name.
	EnvVar string
	// Content is the trimmed expression body (without the ${{ }} wrapper).
	Content string
}

// sanitizeRunStepExpressions extracts unsafe ${{ ... }} expressions from the
// run: field of a step map and moves them into the step's env: block.
//
// Expressions in comments and expanding heredocs are extracted. Expressions in
// quoted heredocs are left in place because replacing them with shell variables
// would change their literal output; validation rejects unsafe expressions that remain.
//
// The returned step map is a shallow copy of the input with updated run: and env:
// fields.  The input map is not modified.
//
// Returns:
//   - the sanitized step map
//   - a slice of human-readable substitution descriptions (one per unique expression)
//   - true when at least one expression was extracted, false otherwise
func sanitizeRunStepExpressions(step map[string]any) (map[string]any, []string, bool) {
	if children, ok := step["parallel"].([]any); ok {
		sanitizedChildren := slices.Clone(children)
		var warnings []string
		for i, raw := range children {
			if child, ok := raw.(map[string]any); ok {
				sanitized, childWarnings, changed := sanitizeRunStepExpressions(child)
				if changed {
					sanitizedChildren[i] = sanitized
					warnings = append(warnings, childWarnings...)
				}
			}
		}
		if len(warnings) > 0 {
			sanitized := maps.Clone(step)
			sanitized["parallel"] = sanitizedChildren
			return sanitized, warnings, true
		}
	}
	// A whole-environment expression cannot be merged with generated bindings.
	// Leave the script intact for the run-expression validator to check.
	if _, expressionEnv := step["env"].(string); expressionEnv {
		return step, nil, false
	}
	runVal, ok := step["run"].(string)
	if !ok || !conditions.HasExpressionMarker(runVal) {
		return step, nil, false
	}
	scanContent, parsed := shelltext.WithoutQuotedHeredocs(runVal)
	if !parsed {
		// Without reliable boundaries, rewriting could corrupt quoted data.
		// Leave the script intact for the fail-closed expression validators.
		return step, nil, false
	}

	// GitHub evaluates expressions before the shell sees comments or heredoc
	// bodies. Scan comments and expanding heredocs as well as executable code,
	// but leave quoted heredocs for validation to reject without rewriting them.
	if !conditions.HasExpressionMarker(scanContent) {
		return step, nil, false
	}

	ordered := runStepExpressionsToExtract(scanContent)
	if len(ordered) == 0 {
		return step, nil, false
	}

	// Environment-variable expansion is not safe when its result is subsequently
	// parsed as shell code (for example, by eval or bash -c). Leave these expressions
	// intact so the compiler's raw run-expression validator rejects the step.
	if shelltext.UsesCodeEvaluation(runVal) {
		return step, nil, false
	}

	newEnv := mergeSanitizedRunStepEnv(step, ordered)

	// Replace every occurrence of each expression in the run: script.
	// Replacements are limited to non-quoted-heredoc regions: quoted heredocs
	// (e.g. << 'EOF') suppress shell variable expansion, so replacing
	// ${{ expr }} with $GH_AW_VAR inside them would write the literal variable
	// name to the output file instead of the expression value. Expressions
	// that appear exclusively inside quoted heredocs are never added to `ordered` (see
	// the scanContent check above), so they are left intact regardless.
	newRun := runVal
	for _, s := range ordered {
		newRun = replaceSanitizedRunStepExpression(newRun, s, step["shell"])
	}

	// Build the sanitized step as a shallow copy.
	sanitized := make(map[string]any, len(step))
	maps.Copy(sanitized, step)
	sanitized["run"] = newRun
	sanitized["env"] = newEnv

	return sanitized, sanitizedRunStepDescriptions(step, ordered), true
}

func runStepExpressionsToExtract(scanContent string) []sanitizedExpression {
	// Find all distinct ${{ ... }} expressions in the expandable portions and comments.
	matches := conditions.ExpressionPattern.FindAllStringSubmatch(scanContent, -1)

	// Build a deduplicated, ordered list of expressions to extract.
	extractor := NewExpressionExtractor()
	seen := make(map[string]struct{})
	var ordered []sanitizedExpression

	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		original := match[0] //nolint:uncheckedsliceindex // The submatch length is checked above.
		if setutil.Contains(seen, original) {
			continue
		}
		seen[original] = struct{}{}
		content := strings.TrimSpace(match[1]) //nolint:uncheckedsliceindex // The submatch length is checked above.
		envVar := extractor.generateEnvVarName(content)
		ordered = append(ordered, sanitizedExpression{
			Original: original,
			EnvVar:   envVar,
			Content:  content,
		})
	}

	// Sort longest expressions first to avoid partial replacements when one
	// expression is a substring of another.
	slices.SortFunc(ordered, func(a, b sanitizedExpression) int {
		switch {
		case len(a.Original) > len(b.Original):
			return -1
		case len(a.Original) < len(b.Original):
			return 1
		default:
			return 0
		}
	})
	return ordered
}

func mergeSanitizedRunStepEnv(step map[string]any, ordered []sanitizedExpression) map[string]any {
	// Merge extracted env vars into a copy of the existing env: map.
	// Collision handling:
	//   - If the generated key already exists with the same value → reuse as-is.
	//   - If it exists with a different value → pick an alternate name by appending
	//     a numeric suffix (_2, _3, …) so the original user-defined value is preserved.
	existingEnv, ok := step["env"].(map[string]any)
	if !ok {
		existingEnv = nil
	}
	newEnv := make(map[string]any, typeutil.SafeAllocationCapacity(len(existingEnv), len(ordered)))
	maps.Copy(newEnv, existingEnv)

	for i := range ordered {
		s := &ordered[i]
		if existingVal, exists := newEnv[s.EnvVar]; exists {
			if existingVal == s.Original {
				// Same expression already bound to this name — nothing to do.
				continue
			}
			// Collision with a different value: find the next available name.
			// Bound to 100 iterations to avoid any pathological infinite loop;
			// in practice a workflow will never have more than a handful of
			// GH_AW_ variables.
			const maxSuffixes = 100
			base := s.EnvVar
			resolved := false
			for suffix := 2; suffix <= maxSuffixes; suffix++ {
				candidate := fmt.Sprintf("%s_%d", base, suffix)
				if _, taken := newEnv[candidate]; !taken {
					s.EnvVar = candidate
					resolved = true
					break
				}
			}
			if !resolved {
				// Extremely unlikely: all 100 numeric suffixes are taken.
				// Log and skip this expression to avoid corrupting the env block.
				runStepSanitizerLog.Printf(
					"skipping extraction of %q: too many name collisions for %s",
					s.Original, base,
				)
				continue
			}
		}
		newEnv[s.EnvVar] = s.Original
	}
	return newEnv
}

func sanitizedRunStepDescriptions(step map[string]any, ordered []sanitizedExpression) []string {
	// Build human-readable descriptions for caller warnings.
	stepName, ok := step["name"].(string)
	if !ok {
		stepName = ""
	}
	var descriptions []string
	for _, s := range ordered {
		var msg string
		if stepName != "" {
			msg = fmt.Sprintf(
				"extracted ${{ %s }} from run: script in step %q into env var %s to prevent shell injection",
				s.Content, stepName, s.EnvVar,
			)
		} else {
			msg = fmt.Sprintf(
				"extracted ${{ %s }} from run: script into env var %s to prevent shell injection",
				s.Content, s.EnvVar,
			)
		}
		descriptions = append(descriptions, msg)
	}
	return descriptions
}

func replaceSanitizedRunStepExpression(run string, expression sanitizedExpression, shellValue any) string {
	shell, shellIsString := shellValue.(string)
	powershell := shellIsString && (strings.EqualFold(shell, "pwsh") || strings.EqualFold(shell, "powershell"))
	var unquoted map[int]struct{}
	if !powershell {
		unquoted = shelltext.UnquotedExpressionStarts(run)
	}
	return shelltext.TransformOutsideQuotedAt(run, func(segment string, offset int) string {
		var result strings.Builder
		for {
			before, after, found := strings.Cut(segment, expression.Original)
			if !found {
				result.WriteString(segment)
				break
			}
			result.WriteString(before)
			reference := "$" + expression.EnvVar
			_, bare := unquoted[offset+len(before)]
			first, _ := utf8.DecodeRuneInString(after)
			switch {
			case bare:
				// An unquoted expansion would be word-split and globbed, letting
				// attacker-controlled data add arguments to the command.
				reference = `"` + shellSafeReference(reference) + `"`
			case !powershell && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_", first):
				// Bash otherwise consumes the adjacent suffix as part of the name.
				reference = "${" + expression.EnvVar + "}"
			}
			result.WriteString(reference)
			offset += len(before) + len(expression.Original)
			segment = after
		}
		return result.String()
	})
}

// shellSafeReference keeps only characters valid in a shell variable reference
// so the value cannot terminate the enclosing double quotes.
func shellSafeReference(reference string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '$', r == '_', r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			return r
		}
		return -1
	}, reference)
}

func sanitizeCustomSteps(steps stepList) (stepList, []string) {
	var warnings []string
	result := slices.Clone(steps)
	for i, step := range steps {
		sanitized, messages, changed := sanitizeRunStepExpressions(step)
		if changed {
			result[i] = sanitized
			warnings = append(warnings, messages...)
		}
	}
	return result, warnings
}
