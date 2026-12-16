package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

func expressionReferencePattern(whole bool, prefix []string, length, capture int) actionslanguageservice.Pattern {
	return actionslanguageservice.ReferencePattern(whole, false, func(path []string) []string {
		if len(path) != length || !actionslanguageservice.ReferenceHasPrefix(path, prefix) {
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
			if actionslanguageservice.ReferenceHasPrefix(path, prefix) {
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
