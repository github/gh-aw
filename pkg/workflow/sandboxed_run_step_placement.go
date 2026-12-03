package workflow

import (
	"fmt"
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
