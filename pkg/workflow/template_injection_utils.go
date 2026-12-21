package workflow

import (
	"errors"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/shelltext"
)

// TransformExecutableShellContent preserves the original workflow API for migrations.
//
// Deprecated: use shelltext.TransformExecutable.
func TransformExecutableShellContent(content string, transform func(string) string) (string, error) {
	return shelltext.TransformExecutable(content, transform)
}

// extractRunBlocks walks the YAML tree and extracts all run: field values
func extractRunBlocks(data any) []string {
	var runBlocks []string

	switch v := data.(type) {
	case map[string]any:
		// Check if this map has a "run" key
		if runValue, ok := v["run"]; ok {
			if runStr, ok := runValue.(string); ok {
				runBlocks = append(runBlocks, runStr)
			}
		}
		// Recursively process all values in the map
		for _, value := range v {
			runBlocks = append(runBlocks, extractRunBlocks(value)...)
		}
	case []any:
		// Recursively process all items in the slice
		for _, item := range v {
			runBlocks = append(runBlocks, extractRunBlocks(item)...)
		}
	}

	if len(runBlocks) > 0 {
		templateInjectionValidationLog.Printf("Extracted %d run block(s) from YAML tree", len(runBlocks))
	}
	return runBlocks
}

// TemplateInjectionViolation represents a detected template injection risk
type TemplateInjectionViolation struct {
	Expression string // The unsafe expression (e.g., "${{ github.event.issue.title }}")
	Snippet    string // Code snippet showing the violation context
	Context    string // Expression context (e.g., "github.event", "steps.*.outputs")
}

func writeQuotedHeredocMigrationGuidance(builder *strings.Builder, violations []TemplateInjectionViolation) {
	for _, violation := range violations {
		if strings.HasPrefix(violation.Context, "quoted heredoc") || violation.Context == "unproven heredoc boundary" {
			builder.WriteString("Quoted heredoc contents are still interpolated by GitHub Actions before Bash. Bind dynamic values in the step's env: block, then use an unquoted heredoc or printf '%s\\n' \"$VALUE\" instead.\n\n")
			return
		}
	}
}

// extractRunSnippet extracts a relevant snippet from the run block containing the expression
func extractRunSnippet(runContent string, expression string) string {
	lines := strings.SplitSeq(runContent, "\n")

	for line := range lines {
		if strings.Contains(line, expression) {
			// Return the trimmed line containing the expression
			trimmed := strings.TrimSpace(line)
			// Limit snippet length to avoid overwhelming error messages
			return stringutil.Truncate(trimmed, 100)
		}
	}

	// Fallback: return the expression itself
	return expression
}

// detectExpressionContext identifies what type of expression this is
func detectExpressionContext(expression string) string {
	templateInjectionValidationLog.Printf("Detecting expression context for: %s", expression)
	if strings.Contains(expression, "github.event.") {
		return "github.event"
	}
	if strings.Contains(expression, "steps.") && strings.Contains(expression, ".outputs.") {
		return "steps.*.outputs"
	}
	if strings.Contains(expression, "inputs.") {
		return "workflow inputs"
	}
	return "unknown context"
}

// formatTemplateInjectionError formats a user-friendly error message for template injection violations
func formatTemplateInjectionError(violations []TemplateInjectionViolation) error {
	var builder strings.Builder

	builder.WriteString("template injection: unsafe Actions expressions found in authored run: content\n")
	builder.WriteString("GitHub Actions interpolates expressions before Bash parses shell syntax, including comments and heredoc delimiters.\n")
	builder.WriteString("Remove expressions from comments. For heredoc values, move the expression to a step env: entry and use an unquoted heredoc so Bash can expand the shell variable.\n\n")
	builder.WriteString("Actions expands these expressions before shell execution; attacker-controlled values can become shell input in executable contexts:\n\n")

	// Group violations by context for clearer reporting
	contextGroups := make(map[string][]TemplateInjectionViolation)
	for _, v := range violations {
		contextGroups[v.Context] = append(contextGroups[v.Context], v)
	}

	// Report violations grouped by context
	for context, contextViolations := range contextGroups {
		builder.WriteString("  " + context + " context (" + strconv.Itoa(len(contextViolations)) + " occurrence(s)):\n")

		// Show up to 3 examples per context to keep error message manageable
		maxExamples := 3
		for i, v := range contextViolations {
			if i >= maxExamples {
				builder.WriteString("    ... and " + strconv.Itoa(len(contextViolations)-maxExamples) + " more\n")
				break
			}
			builder.WriteString("    - " + v.Expression + "\n")
			builder.WriteString("      in: " + v.Snippet + "\n")
		}
		builder.WriteString("\n")
	}

	writeQuotedHeredocMigrationGuidance(&builder, violations)

	builder.WriteString("Security Risk:\n")
	builder.WriteString("  Direct interpolation into executable shell syntax can let attacker-controlled text alter commands.\n")
	builder.WriteString("  Comments and quoted heredocs do not prevent Actions substitution; remove comment expressions and\n")
	builder.WriteString("  pass heredoc values through environment data.\n\n")

	builder.WriteString("Safe Pattern - Use environment variables instead:\n")
	builder.WriteString("  env:\n")
	builder.WriteString("    MY_VALUE: ${{ github.event.issue.title }}\n")
	builder.WriteString("  run: |\n")
	builder.WriteString("    echo \"Title: $MY_VALUE\"\n\n")

	builder.WriteString("Unsafe Pattern - Do NOT use expressions directly:\n")
	builder.WriteString("  run: |\n")
	builder.WriteString("    echo \"Title: ${{ github.event.issue.title }}\"  # UNSAFE!\n\n")

	builder.WriteString("References:\n")
	builder.WriteString("  - https://docs.github.com/en/actions/security-guides/security-hardening-for-github-actions\n")
	builder.WriteString("  - https://docs.zizmor.sh/audits/#template-injection\n")
	builder.WriteString("  - scratchpad/template-injection-prevention.md\n")

	return errors.New(builder.String())
}

// formatRunScriptExpressionValidationError explains why Actions expressions are
// prohibited in raw run: content, including shell comments and quoted heredocs.
func formatRunScriptExpressionValidationError(violations []TemplateInjectionViolation) error {
	var builder strings.Builder

	builder.WriteString("template injection: GitHub Actions expressions are not allowed in authored run: content, including shell comments and quoted heredocs.\n")
	builder.WriteString("Actions interpolates ${{ ... }} before Bash parses shell syntax.\n\n")
	builder.WriteString("Remove expressions from comments. For heredoc values, move the expression to a step env: entry and use an unquoted heredoc so Bash can expand the shell variable.\n\n")
	builder.WriteString("Examples found:\n")

	maxExamples := min(5, len(violations))
	for i, violation := range violations {
		if i >= maxExamples {
			break
		}
		builder.WriteString("  - " + violation.Expression + "\n")
		builder.WriteString("    in: " + violation.Snippet + "\n")
	}
	if len(violations) > maxExamples {
		builder.WriteString("  ... and " + strconv.Itoa(len(violations)-maxExamples) + " more\n")
	}

	writeQuotedHeredocMigrationGuidance(&builder, violations)

	builder.WriteString("\nSafe pattern:\n")
	builder.WriteString("  env:\n")
	builder.WriteString("    EXPR_VALUE: ${{ github.event.issue.title }}\n")
	builder.WriteString("  run: |\n")
	builder.WriteString("    printf '%s\\n' \"$EXPR_VALUE\"\n")

	return errors.New(builder.String())
}
