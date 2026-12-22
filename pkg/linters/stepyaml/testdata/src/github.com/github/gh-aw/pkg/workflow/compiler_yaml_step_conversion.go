package workflow // want "remove 1 stale.*job removed.go"

import "github.com/github/gh-aw/pkg/workflow/actions"

func renderStepFromMap(fields map[string]any) actions.RawStep {
	return actions.AuthoredStep(fields)
}
