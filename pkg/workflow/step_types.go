package workflow

import (
	"errors"
	"fmt"
	"maps"
	"math"

	"strconv"

	"github.com/github/gh-aw/pkg/importinpututil"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

// normalizeSourceStep validates authored fields before pinning. Keep the
// normalized field shape shared by the runner, proxy and authored renderer.
func normalizeSourceStep(fields map[string]any, inParallel bool) (map[string]any, error) {
	if fields == nil {
		return nil, errors.New("step map is nil")
	}
	result := make(map[string]any, len(fields))
	for _, key := range []string{"name", "id", "uses", "run", "working-directory", "shell"} {
		if text, _ := fields[key].(string); text != "" {
			result[key] = text
		}
	}
	switch condition := fields["if"].(type) {
	case string:
		if condition != "" {
			result["if"] = condition
		}
	case bool, int, int64, uint64, float64:
		result["if"] = marshalEnvValue(condition)
	}
	if with, ok := fields["with"].(map[string]any); ok && len(with) > 0 {
		result["with"] = maps.Clone(with)
	}
	if env, ok := fields["env"]; ok {
		if err := actions.ValidateStepEnv(env); err != nil {
			return nil, err
		}
		switch value := env.(type) {
		case map[string]any:
			if values := parseStepEnv(value); len(values) > 0 {
				result["env"] = values
			}
		case map[string]string:
			if len(value) > 0 {
				result["env"] = maps.Clone(value)
			}
		case string:
			result["env"] = value
		}
	}
	_, envExpression := result["env"].(string)
	extended := concurrencyField(fields) != "" || envExpression
	if !inParallel && extended {
		if err := actions.ValidateRawStep(fields); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"background", "wait", "wait-all", "cancel"} {
		if value, ok := fields[key]; ok {
			result[key] = value
		}
	}
	if children, ok := fields["parallel"].([]any); ok {
		normalized, err := normalizeSourceSteps(children, true)
		if err != nil {
			return nil, fmt.Errorf("parallel: %w", err)
		}
		result["parallel"] = normalized
	}
	if value := parseStepContinueOnError(fields["continue-on-error"]); value != nil {
		switch value.String() {
		case "true", "false":
			result["continue-on-error"] = value.String() == "true"
		default:
			result["continue-on-error"] = value.String()
		}
	}
	timeout := fields["timeout-minutes"]
	if text, ok := timeout.(string); ok && actionslanguageservice.IsWholeExpression(text) {
		result["timeout-minutes"] = text
	} else if n := parseStepTimeoutMinutes(timeout); n > 0 {
		result["timeout-minutes"] = n
	}
	if inParallel || extended {
		if err := validateExtendedFields(fields, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func normalizeSourceSteps(steps []any, inParallel bool) (stepList, error) {
	if steps == nil {
		return nil, nil
	}
	result := make(stepList, len(steps))
	for i, raw := range steps {
		fields, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("step %d is not a map[string]any, got %T", i, raw)
		}
		step, err := normalizeSourceStep(fields, inParallel)
		if err != nil {
			return nil, fmt.Errorf("failed to convert step %d: %w", i, err)
		}
		result[i] = step
	}
	return result, nil
}

func validateExtendedFields(fields, result map[string]any) error {
	for _, key := range []string{"name", "working-directory", "shell"} {
		if raw, exists := fields[key]; exists {
			if _, ok := raw.(string); !ok {
				return fmt.Errorf("step %s must be a string", key)
			}
		}
	}
	if raw, exists := fields["if"]; exists && result["if"] == nil && raw != "" {
		return errors.New("step if must be a string, boolean, or number")
	}
	if raw, exists := fields["with"]; exists {
		if _, ok := raw.(map[string]any); !ok {
			return errors.New("step with must be a mapping")
		}
	}
	if _, exists := fields["continue-on-error"]; exists && result["continue-on-error"] == nil {
		return errors.New("step continue-on-error must be a boolean or expression")
	}
	if _, exists := fields["timeout-minutes"]; exists && result["timeout-minutes"] == nil {
		return errors.New("step timeout-minutes must be a positive integer")
	}
	return nil
}

func concurrencyField(step map[string]any) string {
	for _, key := range []string{"background", "wait", "wait-all", "cancel", "parallel"} {
		if _, exists := step[key]; exists {
			return key
		}
	}
	return ""
}

func validateSequentialStep(step map[string]any) error {
	if key := concurrencyField(step); key != "" {
		return fmt.Errorf("%s is not supported in this step section; use sequential run or uses steps", key)
	}
	return nil
}

func parseStepEnv(env map[string]any) map[string]string {
	result := make(map[string]string)
	for k, v := range env {
		if strVal, ok := v.(string); ok {
			result[k] = strVal
		} else if v != nil {
			result[k] = marshalEnvValue(v)
		}
	}
	return result
}

func parseStepContinueOnError(val any) *TemplatableBool {
	switch value := val.(type) {
	case bool:
		templatableValue := TemplatableBool(strconv.FormatBool(value))
		return &templatableValue
	case string:
		if value == "true" || value == "false" || conditions.IsExpression(value) {
			templatableValue := TemplatableBool(value)
			return &templatableValue
		}
	}
	return nil
}

// parseStepTimeoutMinutes converts a YAML `timeout-minutes` value into a positive
// number of minutes. Values that are not positive integers within the platform int
// range are ignored (returning 0, which omits the field from the rendered step).
func parseStepTimeoutMinutes(val any) int {
	switch v := val.(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 && v <= int64(math.MaxInt) {
			return int(v)
		}
	case uint64:
		if v > 0 && v <= uint64(math.MaxInt) {
			return int(v)
		}
	case float64:
		// float64 loses integer precision near MaxInt on 64-bit platforms, so treat
		// values at or above the rounded float boundary as out of range. Only
		// integral values are accepted so fractional timeouts are not truncated.
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return 0
		}
		if v >= 1 && v < float64(math.MaxInt) {
			return int(v)
		}
	case string:
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func marshalEnvValue(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := importinpututil.FormatResolvedValue(v); ok {
		return s
	}
	return fmt.Sprint(v)
}
