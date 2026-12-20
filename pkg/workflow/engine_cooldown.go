package workflow

import (
	"strconv"

	"github.com/github/gh-aw/pkg/validationerror"
)

// resolveEngineCooldownDays applies the compiler-managed engine installation policy.
func resolveEngineCooldownDays(input engineInput) int {
	data := engineSettings(input)
	if data == nil {
		return npmDefaultCooldownDays
	}
	return engineCooldownDays(data.EngineConfig())
}

func engineCooldownDays(config *EngineConfig) int {
	if config != nil && config.Cooldown != nil {
		return *config.Cooldown
	}
	return npmDefaultCooldownDays
}

func validateEngineCooldown(config *EngineConfig) error {
	if config == nil {
		return nil
	}
	if config.CooldownError != nil {
		if err, ok := config.CooldownError.(validationerror.ValidationError); ok {
			return NewValidationError(err.ValidationField(), err.ValidationValue(), err.ValidationReason(), err.ValidationSuggestion())
		}
		return config.CooldownError
	}
	if config.Cooldown != nil && *config.Cooldown < 0 {
		return NewValidationError("engine.cooldown", strconv.Itoa(*config.Cooldown),
			"cooldown must be nonnegative",
			"Use a nonnegative integer number of days, or omit engine.cooldown for the default 3-day cooldown. Zero disables cooldown, including in strict mode.")
	}
	return nil
}
