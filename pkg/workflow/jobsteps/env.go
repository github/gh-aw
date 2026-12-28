package jobsteps

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

type EnvEntry struct{ Key, Value, Before, StepID string }

func (job *List) FillEnv(slotName string, entry EnvEntry, missingStep, missingEnv error) error {
	at := job.Position(slotName)
	if entry.StepID != "" {
		for i, s := range job.steps {
			if s.sourceLayout == noSource && s.fields["id"] == entry.StepID {
				at = i
				break
			}
		}
	}
	if at < 0 || at >= job.Len() {
		return missingStep
	}
	s := &job.steps[at]

	env, _ := s.fields["env"].(map[string]any)
	updated, err := actions.InsertStepEnv(s.typed, env, entry.Key, entry.Value, entry.Before)
	if err != nil {
		return fmt.Errorf("%w: %w", missingEnv, err)
	}
	s.typed = updated
	return nil
}
