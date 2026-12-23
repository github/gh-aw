package jobsteps

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

func (list *List) Index(job *actions.Job) error {
	if list.err != nil {
		return fmt.Errorf("indexing legacy steps in job %q: %w", job.ID, list.err)
	}
	// Resolve aliases across contributions without serializing the job.
	var sequence ast.SequenceNode
	for _, s := range list.steps {
		if s.legacy != nil && s.legacy.node != nil {
			sequence.Values = append(sequence.Values, s.legacy.node)
		}
	}
	var decoded []map[string]any
	if len(sequence.Values) > 0 {
		sequence.Start = sequence.Values[0].GetToken()
		if err := yaml.NodeToValue(&sequence, &decoded); err != nil {
			return fmt.Errorf("indexing legacy steps in job %q: %w", job.ID, err)
		}
	}
	next := 0
	index := func(end int) {
		for _, s := range list.steps[next:end] {
			fields := s.fields
			if s.legacy != nil && s.legacy.node != nil {
				fields, decoded = decoded[0], decoded[1:]
			}
			id, ok := fields["id"]
			job.Steps = append(job.Steps, actions.IndexedStep{ID: id, HasID: ok})
		}
		next = end
	}
	for _, slot := range list.slots {
		if len(slot.Steps) == 0 {
			continue
		}
		if slot.err != nil {
			return fmt.Errorf("job %q has invalid legacy steps after the last slot: %w", job.ID, slot.err)
		}
		if slot.Before < next || slot.Before > list.Len() {
			return fmt.Errorf("job %q has invalid step slot %q at step %d", job.ID, slot.Name, slot.Before)
		}
		index(slot.Before)
		job.Steps = append(job.Steps, slot.Steps...)
	}
	index(list.Len())
	return nil
}

func (job *List) HasTypedSteps() bool {
	return slices.ContainsFunc(job.slots, func(s Slot) bool { return len(s.Steps) != 0 })
}

type Renderer func(actions.Step, map[string]any) (string, error)

func (job *List) Lower(name string, trailing []actions.Step, resolved *actions.Workflow, render Renderer) error {
	job.steps = slices.Clone(job.steps)
	job.slots = slices.Clone(job.slots)
	for i, slot := range job.slots {
		if err := job.LowerSlot(name, slot, resolved, render); err != nil {
			return err
		}
		job.slots[i].Steps = nil
	}
	return job.LowerSlot(name, Slot{Before: job.Len(), Steps: trailing}, resolved, render)
}

func (job *List) LowerSlot(name string, slot Slot, resolved *actions.Workflow, render Renderer) error {
	var lowered List
	for _, input := range slot.Steps {
		if _, raw := input.(actions.RawStep); raw {
			return fmt.Errorf("job %q cannot use an authored mapping as a generated step", name)
		}
		fields, err := actions.LowerStep(input, actions.JobID(name), resolved)
		if err != nil {
			return err
		}
		if action, ok := input.(actions.ActionStep); ok {
			slug, _, _ := strings.Cut(action.Uses, "@")
			if strings.EqualFold(slug, "actions/github-script") {
				with, _ := fields["with"].(map[string]any)
				for key, value := range with {
					if strings.EqualFold(key, "script") && strings.Contains(fmt.Sprint(value), "${{") {
						return fmt.Errorf("job %q must pass GitHub script expressions through env", name)
					}
				}
			}
		}
		lowered.steps = append(lowered.steps, step{fields: fields, typed: input, render: render})
	}
	return job.Insert(name, slot.Before, lowered)
}
