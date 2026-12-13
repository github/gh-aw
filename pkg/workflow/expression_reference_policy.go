package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

// interpolationReferences ignores quoted data and plain text outside Actions expressions.
func interpolationReferences(source string) [][]string {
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

func referenceHasPrefix(path, prefix []string) bool {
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

func expressionReferencePattern(whole bool, prefix []string, length, capture int) actionslanguageservice.Pattern {
	return actionslanguageservice.ReferencePattern(whole, false, func(path []string) []string {
		if len(path) != length || !referenceHasPrefix(path, prefix) {
			return nil
		}
		if capture >= 0 {
			return []string{path[capture]}
		}
		return []string{}
	})
}

func expressionReferenceAccessPattern(prefix []string) actionslanguageservice.Pattern {
	return actionslanguageservice.Pattern{Filter: func(_ string, expression *actionslanguageservice.Expression) []string {
		for _, path := range actionslanguageservice.References(expression) {
			if referenceHasPrefix(path, prefix) {
				return []string{}
			}
		}
		return nil
	}}
}

func credentialIdentifier(value string, allowHyphen bool) bool {
	return actionslanguageservice.ActionsIdentifier(value, allowHyphen)
}

// Credential policies intentionally permit only named references and, for secrets,
// a disjunction of named secret references, not arbitrary Actions expressions.
func credentialExpressionPattern(allowNeeds, allowSteps, allowEnv bool) actionslanguageservice.Pattern {
	return actionslanguageservice.CredentialExpressionPattern(allowNeeds, allowSteps, allowEnv)
}
