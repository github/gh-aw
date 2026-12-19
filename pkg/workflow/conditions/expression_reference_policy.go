package conditions

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

// InterpolationReferences ignores quoted data and plain text outside Actions expressions.
func InterpolationReferences(source string) [][]string {
	var paths [][]string
	spans, _ := actionslanguageservice.ExtractExpressions(source)
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err == nil {
			paths = append(paths, actionslanguageservice.References(expression)...)
		}
	}
	return paths
}

func ReferenceHasPrefix(path, prefix []string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i, part := range prefix {
		if !strings.EqualFold(path[i], part) {
			return false
		}
	}
	return true
}

func ExpressionReferencePattern(whole bool, prefix []string, length, capture int) actionslanguageservice.Pattern {
	return actionslanguageservice.ReferencePattern(whole, false, func(path []string) []string {
		if len(path) != length || !ReferenceHasPrefix(path, prefix) {
			return nil
		}
		if capture >= 0 {
			return []string{path[capture]}
		}
		return []string{}
	})
}

func ExpressionReferenceAccessPattern(prefix []string) actionslanguageservice.Pattern {
	return actionslanguageservice.Pattern{Filter: func(_ string, expression *actionslanguageservice.Expression) []string {
		for _, path := range actionslanguageservice.References(expression) {
			if ReferenceHasPrefix(path, prefix) {
				return []string{}
			}
		}
		return nil
	}}
}

func CredentialIdentifier(value string, allowHyphen bool) bool {
	return actionslanguageservice.ActionsIdentifier(value, allowHyphen)
}

// Credential policies intentionally permit only named references and, for secrets,
// a disjunction of named secret references, not arbitrary Actions expressions.
func CredentialExpressionPattern(allowNeeds, allowSteps, allowEnv bool) actionslanguageservice.Pattern {
	return actionslanguageservice.CredentialExpressionPattern(allowNeeds, allowSteps, allowEnv)
}
