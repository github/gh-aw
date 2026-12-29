package customwriter

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func customWriter(actions.Step, map[string]any) (string, error) {
	return "invalid step", nil
}

var _ = jobsteps.SourceStep(nil, false, customWriter)
