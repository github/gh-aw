package lint

import "github.com/github/gh-aw/pkg/workflow/actions"

func checkAuthoredTemplateInjection(fields map[string]any) actions.RawStep {
	return actions.AuthoredStep(fields)
}
