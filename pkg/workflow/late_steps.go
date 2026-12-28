package workflow

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

type jobChanges struct {
	steps          workflowyaml.StepChanges
	stripTelemetry bool
}

func (c jobChanges) apply(job *Job) error {
	if c.stripTelemetry {
		job.Env = maps.Clone(job.Env)
		for name := range job.Env {
			if value, ok := dryRunTelemetryOptOuts[name]; ok {
				job.Env[name] = strconv.Quote(value)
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
		changes := c.steps
		changes.Retention = !job.steps.FixedRetention(i)
		if err := changes.Apply(fields); err != nil {
			return err
		}
		if c.stripTelemetry {
			return stripTelemetryFields(fields)
		}
		return nil
	}, renderGeneratedStep)
	if err != nil {
		return err
	}
	job.steps = steps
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
	if !present {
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
		return fmt.Errorf("dry-run telemetry filtering requires an env mapping")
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
