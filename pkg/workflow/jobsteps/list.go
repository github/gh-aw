// Package jobsteps owns the ordered steps and insertion points of a generated job.
package jobsteps

import (
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

type List struct {
	steps []step
	slots []Slot
	err   error
}

type step struct {
	fields         map[string]any
	typed          actions.Step
	render         renderer
	checkout       bool
	agentUpload    bool
	redaction      bool
	tokens         map[string]TokenField
	internal       bool
	blankLineAfter bool
	sourceLayout   sourceLayout
}

type sourceLayout uint8

const (
	noSource sourceLayout = iota
	originalSource
	externalSource
	aliasedSource
)

type Slot struct {
	Name   string
	Before int

	Steps []actions.Step

	internal bool
	err      error
}

func (job *List) Len() int   { return len(job.steps) }
func (job *List) Err() error { return job.err }

// MarkRedaction includes custom masking steps, not just the built-in action.
func (job *List) MarkRedaction() {
	for i := range job.steps {
		job.steps[i].redaction = true
	}
}

// AsFragment keeps duplicate-name diagnostics on the first step of a producer
// block, including when that block starts at offset zero in the agent job.
func (job List) AsFragment() List {
	if len(job.steps) > 1 {
		job.steps = slices.Clone(job.steps)
		for i := 1; i < len(job.steps); i++ {
			job.steps[i].internal = true
		}
	}
	return job
}

func (job *List) Reserve(slots ...Slot) {
	start := len(job.slots)
	job.slots = append(job.slots, slots...)
	for i := start; i < len(job.slots); i++ {
		slot := &job.slots[i]
		if len(slot.Steps) == 0 || slot.err != nil {
			continue
		}
		var steps List
		for _, input := range slot.Steps {
			steps.Append(Generated(input, nil))
		}
		if steps.err != nil {
			slot.err = fmt.Errorf("step slot %q: %w", slot.Name, steps.err)
			continue
		}
		for j := range steps.steps {
			steps.steps[j].internal = slot.internal
		}
		if err := job.insert("", slot.Before, steps, i); err != nil {
			slot.err = err
			continue
		}
		slot.Steps = nil
	}
}

func (job *List) Append(other List) {
	if job.err != nil {
		return
	}
	job.err = other.err
	for _, slot := range other.slots {
		slot.Before += job.Len()
		job.slots = append(job.slots, slot)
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
		if s.render == nil {
			return fmt.Errorf("step %d has not been lowered for rendering", i)
		}
		text, err := s.render(s.typed, s.fields)
		if err != nil {
			return err
		}
		if s.blankLineAfter {
			text += "\n"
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
	if job.err != nil {
		return job.err
	}
	at := -1
	internal := false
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
		internal = slot.internal
	}
	if at < 0 {
		return fmt.Errorf("job %q is missing step slot %q", name, slotName)
	}
	if at > job.Len() {
		return fmt.Errorf("job %q has invalid step slot %q", name, slotName)
	}
	if err := job.Insert(name, at, steps); err != nil {
		return err
	}
	if internal {
		for i := at; i < at+steps.Len(); i++ {
			job.steps[i].internal = true
		}
	}
	return nil
}

func (job *List) Insert(name string, at int, steps List) error {
	return job.insert(name, at, steps, 0)
}

func (job *List) insert(name string, at int, steps List, firstCoincident int) error {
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
		if job.slots[i].Before > at || (job.slots[i].Before == at && i >= firstCoincident) {
			job.slots[i].Before += steps.Len()
		}
	}
	return nil
}

// Fields exposes lowered values for a read-only runner pass.
func (job *List) Fields() ([]map[string]any, error) {
	if job.err != nil {
		return nil, job.err
	}
	fields := make([]map[string]any, len(job.steps))
	for i, s := range job.steps {
		fields[i] = s.fields
	}
	return fields, nil
}

func (job *List) ExporterEnv(i int) []string {
	run, _ := job.steps[i].typed.(actions.RunStep)
	return run.ExporterEnv
}

func (job *List) FixedRetention(i int) bool {
	action, _ := job.steps[i].typed.(actions.ActionStep)
	return action.FixedRetention
}

func (job *List) Transform(change func(int, map[string]any) error) (List, error) {
	if job.err != nil {
		return List{}, job.err
	}
	out := *job
	out.steps = slices.Clone(job.steps)
	for i, input := range job.steps {
		original := input.fields
		updated := maps.Clone(original)
		if err := change(i, updated); err != nil {
			return List{}, err
		}
		if input.sourceLayout != aliasedSource && reflect.DeepEqual(original, updated) {
			continue
		}
		if input.sourceLayout == externalSource {
			out.steps[i].fields = updated
			continue
		}
		changed := job.WithFields(i, original, updated)
		s := changed.steps[0]
		s.blankLineAfter = job.steps[i].blankLineAfter
		if s.render == nil {
			s.render = RenderGeneratedStep
		}
		out.steps[i] = s
	}
	return out, nil
}

// WithFields preserves the step's renderer, spacing and checkout provenance.
func (job *List) WithFields(i int, original, fields map[string]any) List {
	s := job.steps[i]
	if s.sourceLayout != noSource {
		// Preserve comments and scalar layout unless an alias may depend on
		// an anchor removed by another step's rewrite.
		if s.sourceLayout != aliasedSource && reflect.DeepEqual(original, fields) {
			return List{steps: []step{s}}
		}
		env, present := fields["env"]
		_, mapping := env.(map[string]any)
		if script, run := fields["run"].(string); run && (!present || mapping) {
			s.typed = actions.RunStep{Run: script}
		} else {
			adapted := Authored(fields)
			adapted.steps[0].checkout = s.checkout
			adapted.steps[0].render = RenderGeneratedStep
			return adapted
		}

		s.blankLineAfter = false
		s.sourceLayout = noSource
		s.render = RenderGeneratedStep
	}
	if run, ok := s.typed.(actions.RunStep); ok && fields["shell"] == "pwsh" && run.Shell != "pwsh" {
		run.RunComment = ""
		s.typed = run
	}
	s.fields = fields
	return List{steps: []step{s}}
}
