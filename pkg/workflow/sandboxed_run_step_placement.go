package workflow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
)

// sandboxedRunStepSupportedSections names the step sections that compile
// `network:`/`sandbox:` into an AWF custom shell. Everywhere else the keys
// would be dropped and the step would run on the host with full network
// access, so validateNoSandboxedRunSteps rejects them (fail closed).
const sandboxedRunStepSupportedSections = "pre-steps, steps, pre-agent-steps, post-steps, or a custom job's pre-steps/steps"

// validateNoSandboxedRunSteps rejects step-level `network:`/`sandbox:` in a
// step list that does not support sandboxed run steps, including steps nested
// in `parallel:` groups.
func validateNoSandboxedRunSteps(sectionName string, steps []any) error {
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if !ok || (!isSandboxedRunStep(step) && !containsSandboxedRunStep(step["parallel"])) {
			continue
		}

		sandboxedRunStepLog.Printf("Rejecting sandboxed run step %d in unsupported section %s", i, sectionName)
		return fmt.Errorf("%s[%d]: %w", sectionName, i, NewValidationError("network", sectionName,
			"step-level 'network'/'sandbox' is not supported in '"+sectionName+"'; the step would run without AWF",
			"Move the step to "+sandboxedRunStepSupportedSections+", or remove 'network'/'sandbox'."))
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
	if err := validate("secret-masking", frontmatter["secret-masking"]); err != nil {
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
	for raw := range strings.SplitSeq(imports.MergedSecretMasking, "\n") {
		var masking map[string]any
		if json.Unmarshal([]byte(raw), &masking) == nil {
			if err := validate("secret-masking", masking); err != nil {
				return err
			}
		}
	}
	return nil
}
