package jobsteps

import (
	"errors"
	"fmt"
	"slices"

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
	for _, slot := range list.slots {
		if len(slot.Steps) != 0 && slot.err != nil {
			return fmt.Errorf("job %q has invalid legacy steps after the last slot: %w", job.ID, slot.err)
		}
	}
	for _, s := range list.steps {
		if s.legacy == nil {
			job.Steps = append(job.Steps, s.typed)
			continue
		}
		fields := s.fields
		if s.legacy.node != nil {
			fields, decoded = decoded[0], decoded[1:]
		}
		id, ok := fields["id"]
		job.Steps = append(job.Steps, actions.IndexedStep{ID: id, HasID: ok})
	}
	return nil
}

func (job *List) HasTypedSteps() bool {
	return slices.ContainsFunc(job.steps, func(s step) bool { return s.legacy == nil && s.render == nil }) ||
		slices.ContainsFunc(job.slots, func(s Slot) bool { return len(s.Steps) != 0 })
}

// Authored keeps author and external engine mappings intact, including parallel steps.
func Authored(fields map[string]any) List {
	return List{steps: []step{{typed: actions.AuthoredStep(fields), fields: fields}}}
}

func AuthoredSection(mappings []map[string]any) List {
	var section List
	for _, fields := range mappings {
		section.Append(Authored(fields))
	}
	if section.Len() > 0 {
		section.steps[section.Len()-1].blankLineAfter = true
	}
	return section.AsFragment()
}

type GeneratedOptions struct {
	Checkout    bool
	AgentUpload bool                  // Only compiler-owned post-agent uploads require redaction coverage.
	Tokens      map[string]TokenField // Only producer-owned env keys may be rebound.
}

// AuthoredWithRenderer keeps user fields intact for the authored renderer. Only the ID
// participates in the graph, just as it does for an authored YAML block.
func AuthoredWithRenderer(fields map[string]any, render Renderer) List {
	id, ok := fields["id"]
	return List{steps: []step{{
		typed:  actions.IndexedStep{ID: id, HasID: ok},
		fields: fields, render: render,
	}}}
}

// SourceStep keeps the original layout only until a runner rewrites the fields.
func SourceStep(fields map[string]any, blankLineAfter bool, render Renderer) List {
	list := AuthoredWithRenderer(fields, render)
	list.steps[0].sourceLayout = originalSource
	list.steps[0].blankLineAfter = blankLineAfter
	return list
}

func Generated(input actions.Step, opts *GeneratedOptions) List {
	if _, raw := input.(actions.RawStep); raw {
		return List{err: errors.New("cannot use an authored mapping as a generated step")}
	}
	fields, err := actions.PendingStepFields(input, "")
	if err != nil {
		return List{err: err}
	}
	s := step{typed: input, fields: fields}
	if opts != nil {
		s.checkout, s.tokens = opts.Checkout, opts.Tokens
		s.agentUpload = opts.AgentUpload
		for key, token := range s.tokens {
			env, _ := fields["env"].(map[string]any)
			if env[key] != token.Fallback {
				return List{err: fmt.Errorf("expected default token field %q in step environment", key)}
			}
		}
	}
	return List{steps: []step{s}}
}

// ForInspection distinguishes local step outputs from cross-job references
// once the enclosing job is known, without changing the pending graph.
func (job List) ForInspection(name string, trailing []actions.Step) List {
	if len(trailing) == 0 && !job.HasTypedSteps() {
		return job
	}
	job.steps = slices.Clone(job.steps)
	for _, input := range trailing {
		job.steps = append(job.steps, step{typed: input})
	}
	for i := range job.steps {
		s := &job.steps[i]
		if s.legacy != nil || s.render != nil || job.err != nil {
			continue
		}
		s.fields, job.err = actions.PendingStepFields(s.typed, actions.JobID(name))
	}
	return job
}

type Renderer func(actions.Step, map[string]any) (string, error)

func (job *List) Lower(name string, trailing []actions.Step, resolved *actions.Workflow, render Renderer) error {
	job.steps = slices.Clone(job.steps)
	job.slots = slices.Clone(job.slots)
	for i := range job.steps {
		s := &job.steps[i]
		if s.legacy != nil || s.render != nil {
			continue
		}
		if err := s.lower(name, resolved, render); err != nil {
			return err
		}
	}
	return job.LowerSlot(name, Slot{Before: job.Len(), Steps: trailing}, resolved, render)
}

func (job *List) LowerSlot(name string, slot Slot, resolved *actions.Workflow, render Renderer) error {
	var lowered List
	for _, input := range slot.Steps {
		s := step{typed: input}
		if err := s.lower(name, resolved, render); err != nil {
			return err
		}
		lowered.steps = append(lowered.steps, s)
	}
	return job.Insert(name, slot.Before, lowered)
}

func (s *step) lower(name string, resolved *actions.Workflow, render Renderer) error {
	if _, raw := s.typed.(actions.RawStep); raw && s.fields == nil {
		return fmt.Errorf("job %q cannot use an authored mapping as a generated step", name)
	}
	fields, err := actions.LowerStep(s.typed, actions.JobID(name), resolved)
	if err != nil {
		return err
	}
	s.fields, s.render = fields, render
	return nil
}
