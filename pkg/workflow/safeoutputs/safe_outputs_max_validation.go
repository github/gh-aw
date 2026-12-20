package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputsMaxValidationLog = logger.New("workflow:safe_outputs_max_validation")

// validateSafeOutputsMax validates that all max fields in safe-outputs configs hold valid values.
// Valid values are positive integers (n > 0) or -1 (unlimited per spec).
// 0 and other negative values are rejected.
// GitHub Actions expressions (e.g. "${{ inputs.max }}") are not evaluable at compile time
// and are therefore skipped.
//
// Preserve historical first-error order, including approval after marking a PR ready.
func ValidateSafeOutputsMax(config *model.SafeOutputsConfig) error {
	if config == nil {
		return nil
	}

	safeOutputsMaxValidationLog.Print("Validating safe-outputs max fields")

	for _, handler := range safeOutputsMaxOrder {
		if err := handler.typed.validate(config); err != nil {
			return err
		}
	}
	safeOutputsMaxValidationLog.Print("Safe-outputs max fields validation passed")
	return nil
}
