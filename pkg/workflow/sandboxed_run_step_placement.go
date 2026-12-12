package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
)

// sandboxedRunStepSupportedSections names the step sections that compile
// `network:`/`sandbox:` into an AWF custom shell. Everywhere else the keys
// would be dropped and the step would run on the host with full network
// access, so validateNoSandboxedRunSteps rejects them (fail closed).
const sandboxedRunStepSupportedSections = "pre-steps, steps, pre-agent-steps, post-steps, or a custom job's pre-steps/steps"

func validateNoSandboxedRunStep(sectionName string, index int, step map[string]any) error {
	if !isSandboxedRunStep(step) && !containsSandboxedRunStep(step["parallel"]) {
		return nil
	}

	sandboxedRunStepLog.Printf("Rejecting sandboxed run step %d in unsupported section %s", index, sectionName)
	return fmt.Errorf("%s[%d]: %w", sectionName, index, NewValidationError("network", sectionName,
		"step-level 'network'/'sandbox' is not supported in '"+sectionName+"'; the step would run without AWF",
		"Move the step to "+sandboxedRunStepSupportedSections+", or remove 'network'/'sandbox'."))
}

// validateNoSandboxedRunSteps rejects step-level `network:`/`sandbox:` in a
// step list that does not support sandboxed run steps, including steps nested
// in `parallel:` groups.
func validateNoSandboxedRunSteps(sectionName string, steps []any) error {
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if err := validateNoSandboxedRunStep(sectionName, i, step); err != nil {
			return err
		}
	}
	return nil
}

func validateNoSandboxedRunStepMaps(sectionName string, steps []map[string]any) error {
	for i, step := range steps {
		if err := validateNoSandboxedRunStep(sectionName, i, step); err != nil {
			return err
		}
	}
	return nil
}

// validateUnsupportedSandboxedRunSteps examines raw configuration before
// typed decoding can discard unsupported step fields.
func validateUnsupportedSandboxedRunSteps(frontmatter map[string]any, imports *parser.ImportsResult) error {
	validate := func(section string, value any) error {
		config, _ := value.(map[string]any)
		steps, _ := config["steps"].([]any)
		return validateNoSandboxedRunSteps(section+".steps", steps)
	}
	validateSafeOutputs := func(value any) error {
		outputs, _ := value.(map[string]any)
		if err := validate("safe-outputs", outputs); err != nil {
			return err
		}
		jobs, _ := outputs["jobs"].(map[string]any)
		for name, job := range jobs {
			if err := validate("safe-outputs.jobs."+name, job); err != nil {
				return err
			}
		}
		threat, _ := outputs["threat-detection"].(map[string]any)
		for _, field := range []string{"steps", "post-steps"} {
			steps, _ := threat[field].([]any)
			if err := validateNoSandboxedRunSteps("safe-outputs.threat-detection."+field, steps); err != nil {
				return err
			}
		}
		return nil
	}
	if err := validateSafeOutputs(frontmatter["safe-outputs"]); err != nil {
		return err
	}
	if imports == nil {
		return nil
	}
	for _, raw := range imports.MergedSafeOutputs {
		var output map[string]any
		if json.Unmarshal([]byte(raw), &output) == nil {
			if err := validateSafeOutputs(output); err != nil {
				return err
			}
		}
	}
	return nil
}
