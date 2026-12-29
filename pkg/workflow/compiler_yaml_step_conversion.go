package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func authoredStep(fields map[string]any) jobsteps.List {
	return jobsteps.Indexed(fields)
}

// ConvertStepToYAML converts a step map to YAML string with proper indentation.
// This is a shared utility function used by all engines and the compiler.
func ConvertStepToYAML(stepMap map[string]any) (string, error) {
	return jobsteps.RenderGeneratedStep(actions.IndexedStep{}, stepMap)
}
