// Package jobsteps owns the ordered fragments and insertion points of a generated job.
package jobsteps

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

// List owns the ordered YAML fragments and every position that moves on insertion.
type List struct {
	fragments          []string
	slots              []Slot
	checkoutStepStarts []CheckoutStart
	checkoutOrigins    []int
	tokenFields        []TokenField
	tokenMints         []tokenMint
}

func New(fragments []string, slots ...Slot) List {
	return NewWithTokens(fragments, nil, slots...)
}

func NewWithTokens(fragments []string, fields []TokenField, slots ...Slot) List {
	return List{fragments: slices.Clone(fragments), tokenFields: slices.Clone(fields), slots: slices.Clone(slots)}
}

// Append builds the initial job. After IndexMints, use Insert or Fill.
func (job *List) Append(steps ...string) { job.fragments = append(job.fragments, steps...) }
func (job *List) Len() int               { return len(job.fragments) }
func (job *List) Reserve(slots ...Slot)  { job.slots = append(job.slots, slots...) }
func (job *List) WriteYAML(out io.StringWriter) error {
	for _, fragment := range job.fragments {
		if _, err := out.WriteString(fragment); err != nil {
			return err
		}
	}
	return nil
}

func (job *List) Position(name string) int {
	for _, slot := range job.slots {
		if slot.Name == name {
			return slot.Before
		}
	}
	return -1
}

func (job *List) FillEnv(slotName, env string, missingStep, missingEnv error) error {
	for _, slot := range job.slots {
		if slot.Name != slotName {
			continue
		}
		if slot.Before < 0 || slot.Before >= len(job.fragments) {
			return missingStep
		}
		step := job.fragments[slot.Before]
		if slot.EnvStart <= 0 || slot.EnvStart > len(step) {
			return missingEnv
		}
		job.fragments[slot.Before] = step[:slot.EnvStart] + env + step[slot.EnvStart:]
		return nil
	}
	return missingStep
}

// Slots are declared in emission order at boundaries in the list, which can
// contain several fragments per step. Unplaced Actions.Steps still come last.
type Slot struct {
	Name       string
	Before     int
	EnvStart   int // Byte offset within the following step for late env entries.
	Steps      []actions.Step
	FieldOrder []string
}

func (job *List) Fill(name, slotName string, steps []string) error {
	var target *Slot
	for i := range job.slots {
		if job.slots[i].Name != slotName {
			continue
		}
		if target != nil {
			return fmt.Errorf("job %q has duplicate step slot %q", name, slotName)
		}
		target = &job.slots[i]
	}
	if target == nil {
		return fmt.Errorf("job %q is missing step slot %q", name, slotName)
	}
	at := target.Before
	if at < 0 || at > len(job.fragments) {
		return fmt.Errorf("job %q has invalid step slot %q at fragment %d", name, slotName, at)
	}
	prefix := strings.Join(job.fragments[:at], "")
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		return fmt.Errorf("job %q step slot %q is not at a line boundary", name, slotName)
	}
	if at > 0 && at < len(job.fragments) {
		// Parse together so aliases can refer to anchors across the boundary.
		sequence, err := parseLegacyStepSequence(job.fragments)
		if err != nil {
			return fmt.Errorf("checking job %q step slot %q: %w", name, slotName, err)
		}
		line := LineBreaks(prefix) + 1
		valid := false
		if sequence != nil {
			for _, entry := range sequence.Entries {
				if entry.GetToken().Position.Line == line {
					valid = true
					break
				}
			}
		}
		if !valid {
			return fmt.Errorf("job %q step slot %q is not between complete steps", name, slotName)
		}
	}
	return job.Insert(name, at, steps)
}

func (job *List) Insert(name string, at int, steps []string) error {
	if at < 0 || at > len(job.fragments) {
		return fmt.Errorf("job %q has invalid insertion position %d", name, at)
	}
	if len(steps) == 0 {
		return nil
	}
	mints, err := acceptedTokenMints(steps, at)
	if err != nil {
		return fmt.Errorf("cannot wire create-token in job %q: %w", name, err)
	}
	for i, mint := range job.tokenMints {
		if at <= mint.Fragment {
			job.tokenMints[i].Fragment += len(steps)
		}
	}
	job.tokenMints = append(job.tokenMints, mints...)
	for i, field := range job.tokenFields {
		if at <= field.Fragment {
			job.tokenFields[i].Fragment += len(steps)
		}
	}
	job.fragments = slices.Insert(job.fragments, at, steps...)
	for i := range job.slots {
		if job.slots[i].Before >= at {
			job.slots[i].Before += len(steps)
		}
	}
	for i, start := range job.checkoutStepStarts {
		if at <= start.Fragment {
			job.checkoutStepStarts[i].Fragment += len(steps)
		}
	}
	return nil
}
