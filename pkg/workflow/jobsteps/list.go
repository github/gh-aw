// Package jobsteps owns the ordered steps and insertion points of a generated job.
package jobsteps

import (
	"fmt"
	"io"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

type List struct {
	steps []step
	slots []Slot
	err   error
}

type step struct {
	legacy   *legacyStep
	fields   map[string]any
	order    []string
	render   Renderer
	checkout bool
}

type Slot struct {
	Name       string
	Before     int
	Steps      []actions.Step
	FieldOrder []string
	err        error
}

func (job *List) Len() int              { return len(job.steps) }
func (job *List) Err() error            { return job.err }
func (job *List) Reserve(slots ...Slot) { job.slots = append(job.slots, slots...) }

func (job *List) Append(other List) {
	if job.err != nil {
		return
	}
	job.err = other.err
	for _, slot := range other.slots {
		slot.Before += job.Len()
		job.Reserve(slot)
	}
	job.steps = append(job.steps, other.steps...)
}

func (job *List) WriteYAML(out io.StringWriter) error {
	return job.WriteWithOrigins(out, nil)
}

func (job *List) WriteWithOrigins(out io.StringWriter, origins []int) error {
	if job.err != nil {
		return job.err
	}
	line := 1
	for i, s := range job.steps {
		var text string
		if s.legacy != nil {
			text = s.legacy.yaml()
		} else {
			var err error
			text, err = s.render(s.fields, s.order)
			if err != nil {
				return err
			}
		}
		if origins != nil {
			if s.checkout {
				origins[i] = line
			}
			line += LineBreaks(text)
		}
		if _, err := out.WriteString(text); err != nil {
			return err
		}
	}
	return nil
}

func (job *List) Position(name string) int {
	for _, slot := range job.slots {
		if slot.Name == name && slot.err == nil {
			return slot.Before
		}
	}
	return -1
}

func (job *List) Fill(name, slotName string, steps List) error {
	at := -1
	for _, slot := range job.slots {
		if slot.Name != slotName {
			continue
		}
		if slot.err != nil {
			return fmt.Errorf("job %q step slot %q: %w", name, slotName, slot.err)
		}
		if at >= 0 {
			return fmt.Errorf("job %q has duplicate step slot %q", name, slotName)
		}
		at = slot.Before
	}
	if at < 0 {
		return fmt.Errorf("job %q is missing step slot %q", name, slotName)
	}
	return job.Insert(name, at, steps)
}

func (job *List) Insert(name string, at int, steps List) error {
	if steps.err != nil {
		return fmt.Errorf("cannot wire create-token in job %q: %w", name, steps.err)
	}
	if at < 0 || at > job.Len() {
		return fmt.Errorf("job %q has invalid insertion position %d", name, at)
	}
	if len(steps.slots) != 0 {
		return fmt.Errorf("job %q cannot insert unresolved step slots", name)
	}
	job.steps = slices.Insert(job.steps, at, steps.steps...)
	for i := range job.slots {
		if job.slots[i].Before >= at {
			job.slots[i].Before += steps.Len()
		}
	}
	return nil
}
