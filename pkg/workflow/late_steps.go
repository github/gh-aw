package workflow

import (
	"errors"
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

type jobChanges struct {
	workflowEnv    map[string]any
	steps          workflowyaml.StepChanges
	stripTelemetry bool
}

func (c jobChanges) apply(job *Job) error {
	if c.stripTelemetry {
		job.Env = maps.Clone(job.Env)
		for name := range job.Env {
			if value, ok := dryRunTelemetryOptOuts[name]; ok {
				job.Env[name] = value
			} else if isDryRunTelemetryEnv(name) {
				delete(job.Env, name)
			}
		}
		var err error
		job.Container, err = dryRunContainer(job.Container)
		if err != nil {
			return err
		}
		job.Services = maps.Clone(job.Services)
		for name, service := range job.Services {
			job.Services[name], err = dryRunContainer(service)
			if err != nil {
				return err
			}
		}
	}
	steps, err := job.steps.Transform(func(i int, fields map[string]any) error {
		c.steps.Retention = !job.steps.FixedRetention(i)
		return c.applyStep(fields, false)
	})
	if err != nil {
		return err
	}
	job.steps = steps
	return nil
}

func (c jobChanges) applyStep(fields map[string]any, parallel bool) error {
	if children, ok := fields["parallel"].([]any); ok {
		updated := slices.Clone(children)
		for i, child := range children {
			if step, ok := child.(map[string]any); ok {
				nested := maps.Clone(step)
				if err := c.applyStep(nested, true); err != nil {
					return err
				}
				updated[i] = nested
			}
		}
		fields["parallel"] = updated
	}
	// Parallel children already received their pins during authoring.
	if parallel {
		if pins := c.steps.Pins; pins != nil && (len(pins.Mappings) > 0 || len(pins.PrefixMappings) > 0) {
			actionrefs.ClearExactPinMarker(fields)
		}
		c.steps = workflowyaml.StepChanges{}
	}
	if err := c.steps.Apply(fields); err != nil {
		return err
	}
	if c.stripTelemetry {
		return stripTelemetryFields(fields)
	}
	return nil
}

func dryRunContainer(value any) (any, error) {
	fields, ok := value.(map[string]any)
	if !ok {
		return value, nil
	}
	out := maps.Clone(fields)
	return out, stripTelemetryFields(out)
}

func stripTelemetryFields(fields map[string]any) error {
	value, present := fields["env"]
	if !present || value == nil {
		return nil
	}
	var env map[string]any
	switch v := value.(type) {
	case map[string]any:
		env = maps.Clone(v)
	case map[string]string:
		env = make(map[string]any, len(v))
		for name, item := range v {
			env[name] = item
		}
	default:
		return errors.New("dry-run telemetry filtering requires an env mapping")
	}
	changed := false
	for name, current := range env {
		if optOut, ok := dryRunTelemetryOptOuts[name]; ok {
			if current != optOut {
				env[name] = optOut
				changed = true
			}
		} else if isDryRunTelemetryEnv(name) {
			delete(env, name)
			changed = true
		}
	}
	if changed {
		if len(env) == 0 {
			delete(fields, "env")
		} else {
			fields["env"] = env
		}
	}
	return nil
}
