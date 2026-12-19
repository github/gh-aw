package conditions

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

var secretLog = logger.New("workflow:secret_extraction")

func VisitValueExpressions(value string, visit func(string, *actionslanguageservice.Expression)) {
	spans, err := actionslanguageservice.ExtractExpressions(value)
	if err != nil {
		secretLog.Printf("Cannot scan complete expression value: %v", err)
	}
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil || expression == nil {
			secretLog.Printf("Cannot inspect expression %q: %v", span.Content, err)
			continue
		}
		visit(value[span.Start:span.End], expression)
	}
}

// ExtractSecretsFromValue finds actual named references, including those in
// function arguments and fallbacks, but not reference-like string literals.
func ExtractSecretsFromValue(value string) map[string]string {
	secrets := make(map[string]string)
	VisitValueExpressions(value, func(full string, expression *actionslanguageservice.Expression) {
		for _, path := range actionslanguageservice.References(expression) {
			if len(path) >= 2 && strings.EqualFold(path[0], "secrets") && SecretIdentifier(path[1]) {
				secrets[path[1]] = full
			}
		}
	})
	return secrets
}

func ExtractEnvExpressionsFromValue(value string) map[string]string {
	result := make(map[string]string)
	VisitValueExpressions(value, func(full string, expression *actionslanguageservice.Expression) {
		path, ok := LeadingValueReference(expression)
		if ok && len(path) == 2 && path[0] == "env" && SecretIdentifier(path[1]) {
			existing, exists := result[path[1]]
			if !exists || (!strings.Contains(existing, "||") && strings.Contains(full, "||")) {
				result[path[1]] = full
			}
		}
	})
	return result
}

func LeadingValueReference(expression *actionslanguageservice.Expression) ([]string, bool) {
	for expression.Kind == "logical" || expression.Kind == "binary" || expression.Kind == "group" {
		expression = expression.Child(0)
	}
	return actionslanguageservice.Reference(expression)
}

func ReplaceSecretsWithPrefix(value string, secrets map[string]string, prefix string) string {
	// Shared fallback expressions can name multiple secrets. Sort so the selected
	// environment variable is deterministic.
	for _, name := range sliceutil.SortedKeys(secrets) {
		value = strings.ReplaceAll(value, secrets[name], prefix+name+"}")
	}
	return value
}

func ReplaceEnvExpressionsWithPrefix(value string, prefix string) string {
	return ExpressionPattern.ReplaceAllStringFunc(value, func(full string) string {
		expression, ok := actionslanguageservice.WrappedExpression(full)
		if !ok {
			return full
		}
		path, ok := LeadingValueReference(expression)
		if ok && len(path) == 2 && path[0] == "env" && SecretIdentifier(path[1]) {
			return prefix + path[1] + "}"
		}
		return full
	})
}
