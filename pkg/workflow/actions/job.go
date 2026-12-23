package actions

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func validateJob(job *Job) error {
	if job.TimeoutMinutes < 0 {
		return errors.New("job timeout-minutes cannot be negative")
	}
	if (job.TimeoutMinutes != 0 || job.TimeoutMinutesSet) && job.TimeoutMinutesExpression != nil {
		return errors.New("job cannot combine a literal and expression timeout-minutes")
	}
	if job.SecretsInherit && len(job.Secrets) > 0 {
		return errors.New("reusable workflow job cannot combine inherited and explicit secrets")
	}
	if job.Uses == "" {
		if len(job.With) > 0 || len(job.Secrets) > 0 || job.SecretsInherit || len(job.CallOutputs) > 0 {
			return errors.New("with, secrets, and call outputs require a reusable workflow uses reference")
		}
		if job.RunsOn == nil {
			return errors.New("runner job requires runs-on")
		}
		if len(job.Steps) == 0 {
			return errors.New("runner job requires steps")
		}
		return nil
	}
	if len(job.Steps) > 0 || job.RunsOn != nil || len(job.Env) > 0 || len(job.Outputs) > 0 ||
		job.Defaults != nil || job.Environment != nil || job.Container != nil || job.Services != nil ||
		job.TimeoutMinutes != 0 || job.TimeoutMinutesSet || job.TimeoutMinutesExpression != nil || job.ContinueOnError != nil {
		return errors.New("reusable workflow job cannot declare runner properties such as steps, runs-on, env, or outputs")
	}
	return nil
}

// ValidateJob validates the runner or reusable-workflow shape of a job.
func ValidateJob(job *Job) error {
	if job == nil {
		return errors.New("workflow job cannot be nil")
	}
	return validateJob(job)
}

func lowerJobExpressions(fields map[string]any, job *Job, resolved *Workflow) error {
	if job.TimeoutMinutesExpression != nil {
		value, err := RenderExpression(job.TimeoutMinutesExpression, job.ID, resolved, true)
		if err != nil {
			return err
		}
		fields["timeout-minutes"] = value
	}
	if job.ContinueOnError != nil {
		value, err := RenderExpression(job.ContinueOnError, job.ID, resolved, true)
		if err != nil {
			return err
		}
		fields["continue-on-error"] = value
	}
	for key, values := range map[string]map[string]Expression{"with": job.With, "secrets": job.Secrets} {
		if len(values) == 0 {
			continue
		}
		ctx := resolvedExpressions(job.ID, resolved)
		lower := ctx.lowerValues
		if key == "with" {
			lower = ctx.lowerInputs
		}
		value, err := lower(values)
		if err != nil {
			return err
		}
		fields[key] = value
	}
	if job.SecretsInherit {
		fields["secrets"] = "inherit"
	}
	return nil
}

func (ctx expressionContext) lowerInputs(values map[string]Expression) (map[string]any, error) {
	result, err := ctx.lowerValues(values)
	if err != nil {
		return nil, err
	}
	for key, value := range values {
		switch literal := value.(type) {
		case Boolean:
			result[key] = bool(literal)
		case Number:
			result[key] = float64(literal)
		}
	}
	return result, nil
}

// ValidateRawStep checks the shape of an Actions step, including parallel children.
func ValidateRawStep(fields map[string]any) error {
	if len(fields) == 0 {
		return errors.New("raw Actions step cannot be empty")
	}
	for _, key := range sortedKeys(fields) {
		switch key {
		case "id", "name", "if", "env", "continue-on-error", "timeout-minutes",
			"run", "shell", "working-directory", "uses", "with",
			"background", "wait", "wait-all", "cancel", "parallel":
		default:
			return fmt.Errorf("unsupported GitHub Actions step property %q", key)
		}
	}
	kind := ""
	const kindError = "step requires exactly one of run or uses, wait, wait-all, cancel, or parallel"
	for _, key := range []string{"run", "uses", "wait", "wait-all", "cancel", "parallel"} {
		if _, exists := fields[key]; exists {
			if kind != "" {
				return errors.New(kindError)
			}
			kind = key
		}
	}
	if kind == "" {
		return errors.New(kindError)
	}
	if kind != "run" && kind != "uses" {
		return validateConcurrentControlStep(kind, fields)
	}
	if raw, exists := fields["background"]; exists {
		if _, ok := raw.(bool); !ok {
			return errors.New("background must be a boolean")
		}
	}
	if raw, exists := fields["env"]; exists {
		if err := ValidateStepEnv(raw); err != nil {
			return err
		}
		if _, opaque := raw.(string); opaque {
			if run, ok := fields["run"].(string); ok {
				for _, reference := range conditions.InterpolationReferences(run) {
					if len(reference) > 0 && strings.EqualFold(reference[0], "env") {
						return errors.New("run expressions cannot read env.* when env is a whole expression; use an environment mapping")
					}
				}
			}
		}
	}
	run, hasRun := fields["run"]
	value := fields["uses"]
	if hasRun {
		value = run
		if _, exists := fields["with"]; exists {
			return errors.New("run step cannot declare with")
		}
	} else {
		for _, key := range []string{"shell", "working-directory"} {
			if _, exists := fields[key]; exists {
				return fmt.Errorf("uses step cannot declare %s", key)
			}
		}
	}
	if text, ok := value.(string); !ok || text == "" {
		return errors.New("step run or uses must be a nonempty string")
	}
	return nil
}

// ValidateStepEnv accepts an environment mapping or one whole expression.
// A bare env key is treated as absent for compatibility.
func ValidateStepEnv(value any) error {
	switch v := value.(type) {
	case nil, map[string]any, map[string]string:
		return nil
	case string:
		if actionslanguageservice.IsWholeExpression(v) {
			return nil
		}
	}
	return errors.New("step env must be a mapping or a whole GitHub Actions expression")
}

func validateConcurrentControlStep(kind string, fields map[string]any) error {
	for _, key := range sortedKeys(fields) {
		if key != kind && (kind == "parallel" || (key != "name" && key != "id" && key != "continue-on-error")) {
			return fmt.Errorf("%s step cannot declare %s", kind, key)
		}
	}
	value := fields[kind]
	switch kind {
	case "wait":
		if nonemptyStepTarget(value) {
			return nil
		}
		if targets, ok := value.([]any); ok && len(targets) > 0 && validStepTargets(targets) {
			return nil
		}
		return errors.New("wait must be a nonempty step ID or a nonempty list of step IDs")
	case "wait-all":
		if _, ok := value.(bool); value != nil && !ok {
			return errors.New("wait-all must be bare or a boolean")
		}
	case "cancel":
		if !nonemptyStepTarget(value) {
			return errors.New("cancel must be a nonempty step ID")
		}
	case "parallel":
		children, ok := value.([]any)
		if !ok || len(children) == 0 {
			return errors.New("parallel must be a nonempty list of steps")
		}
		for i, raw := range children {
			child, ok := raw.(map[string]any)
			if !ok {
				return fmt.Errorf("parallel[%d] must be a step mapping", i)
			}
			if err := ValidateRawStep(child); err != nil {
				return fmt.Errorf("parallel[%d]: %w", i, err)
			}
			if _, err := options(AuthoredStep(child)); err != nil {
				return fmt.Errorf("parallel[%d]: %w", i, err)
			}
		}
	}
	return nil
}

func nonemptyStepTarget(value any) bool {
	target, ok := value.(string)
	return ok && strings.TrimSpace(target) != ""
}

func validStepTargets(targets []any) bool {
	for _, target := range targets {
		if !nonemptyStepTarget(target) {
			return false
		}
	}
	return true
}
