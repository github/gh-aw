package jobsteps

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	yamlparser "github.com/goccy/go-yaml/parser"
)

func (list *List) Index(job *actions.Job) error {
	legacy, slots := list.fragments, list.slots
	// Decode the complete legacy sequence so aliases can cross slot boundaries.
	var steps []map[string]any
	if err := yaml.Unmarshal([]byte(strings.Join(legacy, "")), &steps); err != nil {
		return fmt.Errorf("indexing legacy steps in job %q: %w", job.ID, err)
	}
	appendLegacy := func(segment []map[string]any) {
		for _, fields := range segment {
			// Keep raw IDs (including invalid types) for graph validation. No other
			// legacy fields participate in reference resolution.
			var raw actions.RawStep
			if id, ok := fields["id"]; ok {
				raw.Fields = map[string]any{"id": id}
			}
			job.Steps = append(job.Steps, raw)
		}
	}
	fragment := 0
	for _, slot := range slots {
		if len(slot.Steps) == 0 {
			continue
		}
		if slot.Before < fragment || slot.Before > len(legacy) {
			return fmt.Errorf("job %q has invalid step slot %q at fragment %d", job.ID, slot.Name, slot.Before)
		}
		count, err := countLegacySteps(legacy[fragment:slot.Before])
		if err != nil {
			return fmt.Errorf("job %q has invalid legacy steps before slot %q: %w", job.ID, slot.Name, err)
		}
		if count > len(steps) {
			return fmt.Errorf("job %q step slot %q is not between complete legacy steps", job.ID, slot.Name)
		}
		appendLegacy(steps[:count])
		job.Steps = append(job.Steps, slot.Steps...)
		fragment, steps = slot.Before, steps[count:]
	}
	if fragment > 0 && fragment < len(legacy) {
		count, err := countLegacySteps(legacy[fragment:])
		if err != nil {
			return fmt.Errorf("job %q has invalid legacy steps after the last slot: %w", job.ID, err)
		}
		if count != len(steps) {
			return fmt.Errorf("job %q last step slot is not between complete legacy steps", job.ID)
		}
	}
	appendLegacy(steps)
	return nil
}

// Parse only the syntax of a segment; decoding it would lose shared anchors.
func countLegacySteps(legacy []string) (int, error) {
	sequence, err := parseLegacyStepSequence(legacy)
	if err != nil || sequence == nil {
		return 0, err
	}
	return len(sequence.Values), nil
}

func parseLegacyStepSequence(legacy []string) (*ast.SequenceNode, error) {
	if len(legacy) == 0 {
		return nil, nil
	}
	source, err := yamlparser.ParseBytes([]byte(strings.Join(legacy, "")), 0)
	if err != nil {
		return nil, err
	}
	if len(source.Docs) == 0 || source.Docs[0].Body == nil {
		return nil, nil
	}
	sequence, ok := source.Docs[0].Body.(*ast.SequenceNode)
	if !ok {
		return nil, errors.New("expected a sequence of complete legacy steps")
	}
	return sequence, nil
}

func (job *List) HasTypedSteps() bool {
	for _, slot := range job.slots {
		if len(slot.Steps) > 0 {
			return true
		}
	}
	return false
}

type Renderer func(map[string]any, []string) (string, error)

// Lower detaches the shallow job copy before inserting typed contributions.
func (job *List) Lower(name string, trailing []actions.Step, resolved *actions.Workflow, render Renderer) error {
	job.fragments = slices.Clone(job.fragments)
	job.slots = slices.Clone(job.slots)
	job.tokenFields = slices.Clone(job.tokenFields)
	job.tokenMints = slices.Clone(job.tokenMints)
	job.checkoutStepStarts = slices.Clone(job.checkoutStepStarts)
	for i, slot := range job.slots {
		if err := job.LowerSlot(name, slot, resolved, render); err != nil {
			return err
		}
		job.slots[i].Steps = nil
	}
	return job.LowerSlot(name, Slot{Before: len(job.fragments), Steps: trailing}, resolved, render)
}

func (job *List) LowerSlot(name string, slot Slot, resolved *actions.Workflow, render Renderer) error {
	var steps []string
	for _, step := range slot.Steps {
		fields, err := actions.LowerStep(step, actions.JobID(name), resolved)
		if err != nil {
			return err
		}
		rendered, err := render(fields, slot.FieldOrder)
		if err != nil {
			return err
		}
		steps = append(steps, rendered)
	}
	return job.Insert(name, slot.Before, steps)
}
