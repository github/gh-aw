// Package jobsteps owns the ordered steps and insertion points of a generated job.
package jobsteps

import (
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

type List struct {
	steps []step
	slots []Slot
	err   error
}

type step struct {
	legacy         *legacyStep
	fields         map[string]any
	typed          actions.Step
	render         Renderer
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
	aliasedSource
)

type Slot struct {
	Name           string
	Before         int
	Offset         int // Within a legacy fragment, at a complete step boundary.
	Steps          []actions.Step
	StartsFragment bool // This slot replaces the original first step of a legacy fragment.
	internal       bool
	err            error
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
		var text string
		if s.legacy != nil {
			text = s.legacy.yaml()
		} else {
			if s.render == nil {
				return fmt.Errorf("step %d has not been lowered for rendering", i)
			}
			var err error
			text, err = s.render(s.typed, s.fields)
			if err != nil {
				return err
			}
			if s.blankLineAfter {
				text += "\n"
			}
		}
		if origins != nil {
			if s.checkout {
				origins[i] = line
				if s.legacy != nil {
					origins[i] += s.legacy.leadingLines
				}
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

// Fields exposes lowered values for a read-only runner pass. Only producers
// still behind LegacyText need decoding during the migration.
func (job *List) Fields() ([]map[string]any, error) {
	return job.fields(nil)
}

func (job *List) fields(layout map[int]actions.StepOptions) ([]map[string]any, error) {
	fields := make([]map[string]any, len(job.steps))
	var source strings.Builder
	var indexes []int
	for i, s := range job.steps {
		if s.legacy == nil {
			fields[i] = s.fields
			continue
		}
		// Aliases can reference anchors in an earlier contribution.
		indexes = append(indexes, i)
		text := s.legacy.yaml()
		source.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			source.WriteByte('\n')
		}
	}
	if len(indexes) == 0 {
		return fields, nil
	}
	var steps []yaml.Node
	if err := yaml.Unmarshal([]byte(source.String()), &steps); err != nil {
		return nil, err
	}
	if len(steps) != len(indexes) {
		return nil, fmt.Errorf("expected %d legacy steps, got %d", len(indexes), len(steps))
	}
	for i, index := range indexes {
		node := &steps[i]
		if err := node.Decode(&fields[index]); err != nil {
			return nil, err
		}
		opts := actions.StepOptions{Comment: node.HeadComment}
		for k := 0; k+1 < len(node.Content); k += 2 {
			key, value := node.Content[k], node.Content[k+1]
			if key.Value == "uses" && value.LineComment != "" {
				note := strings.TrimLeft(strings.TrimPrefix(value.LineComment, "#"), " \t")
				fields[index]["uses"] = value.Value + " # " + note
			}
			if layout == nil {
				continue
			}
			if key.HeadComment != "" {
				if opts.Before == nil {
					opts.Before = make(map[string]string)
				}
				opts.Before[key.Value] = key.HeadComment
			}
			if _, mapping := fields[index]["env"].(map[string]any); key.Value == "env" && mapping {
				// Environment scalars are strings, even when YAML infers a
				// number. Decode from the source node before losing its spelling.
				var values map[string]string
				if err := value.Decode(&values); err != nil {
					return nil, fmt.Errorf("reading step environment: %w", err)
				}
				env := make(map[string]any, len(values))
				for name, item := range values {
					env[name] = item
				}
				fields[index]["env"] = env
			}
		}
		if layout != nil && (opts.Comment != "" || len(opts.Before) > 0) {
			layout[index] = opts
		}
	}

	return fields, nil
}

func (job *List) FixedRetention(i int) bool {
	action, _ := job.steps[i].typed.(actions.ActionStep)
	return action.FixedRetention
}

func (job *List) Transform(change func(int, map[string]any) error, render Renderer) (List, error) {
	if job.err != nil {
		return List{}, job.err
	}
	layout := make(map[int]actions.StepOptions)
	fields, err := job.fields(layout)
	if err != nil {
		return List{}, err
	}
	out := *job
	out.steps = slices.Clone(job.steps)
	for i, original := range fields {
		updated := maps.Clone(original)
		if err := change(i, updated); err != nil {
			return List{}, err
		}
		legacy := job.steps[i].legacy
		if (legacy == nil || legacy.node == nil) && reflect.DeepEqual(original, updated) {
			continue
		}
		changed := job.WithFields(i, original, updated, render)
		s := changed.steps[0]
		s.blankLineAfter = job.steps[i].blankLineAfter
		if legacy != nil {
			s.blankLineAfter = strings.HasSuffix(legacy.yaml(), "\n\n")
			if opts, ok := layout[i]; ok {
				if run, ok := updated["run"].(string); ok {
					s.typed = actions.RunStep{StepOptions: opts, Run: run}
				} else if uses, ok := updated["uses"].(string); ok {
					s.typed = actions.ActionStep{StepOptions: opts, Uses: uses}
				}
			}
		}
		if s.render == nil {
			s.render = render
		}
		out.steps[i] = s
	}
	return out, nil
}

// WithFields preserves the step's renderer, spacing and checkout provenance.
func (job *List) WithFields(i int, original, fields map[string]any, render Renderer) List {
	s := job.steps[i]
	if s.legacy != nil || s.sourceLayout != noSource {
		// Preserve comments and scalar layout unless an alias may depend on
		// an anchor removed by another step's rewrite.
		if s.sourceLayout != aliasedSource && (s.legacy == nil || s.legacy.node == nil) && reflect.DeepEqual(original, fields) {
			return List{steps: []step{s}}
		}
		env, present := fields["env"]
		_, mapping := env.(map[string]any)
		if script, run := fields["run"].(string); run && (!present || mapping) {
			s.typed = actions.RunStep{Run: script}
		} else {
			adapted := Authored(fields)
			adapted.steps[0].checkout = s.checkout
			adapted.steps[0].render = render
			return adapted
		}
		s.legacy = nil
		s.blankLineAfter = false
		s.sourceLayout = noSource
		s.render = render
	}
	if run, ok := s.typed.(actions.RunStep); ok && fields["shell"] == "pwsh" && run.Shell != "pwsh" {
		run.RunComment = ""
		s.typed = run
	}
	s.fields = fields
	return List{steps: []step{s}}
}
