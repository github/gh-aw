package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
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

func applyEngineCooldownField(config *EngineConfig, obj map[string]any) {
	raw, exists := obj["cooldown"]
	if !exists {
		return
	}
	var days int
	valid := false
	switch value := raw.(type) {
	case int:
		days, valid = value, true
	case int64:
		days = int(value)
		valid = int64(days) == value
	case uint64:
		if value <= uint64(math.MaxInt) {
			days, valid = int(value), true
		}
	case float64:
		if value >= 0 && value < float64(math.MaxInt) && math.Trunc(value) == value {
			days, valid = int(value), true
		}
	case json.Number:
		parsed, err := strconv.ParseInt(string(value), 10, 0)
		if err == nil {
			days, valid = int(parsed), true
		}
	}
	if !valid || days < 0 {
		config.CooldownError = NewValidationError("engine.cooldown", fmt.Sprint(raw),
			"expected a nonnegative integer number of days",
			"Set engine.cooldown to an integer such as 3; booleans, strings, and negative values are not supported.")
		return
	}
	config.Cooldown = &days
}

func validateEngineCooldown(config *EngineConfig) error {
	if config == nil {
		return nil
	}
	if config.CooldownError != nil {
		return config.CooldownError
	}
	if config.Cooldown != nil && *config.Cooldown < 0 {
		return NewValidationError("engine.cooldown", strconv.Itoa(*config.Cooldown),
			"cooldown must be nonnegative",
			"Use a nonnegative integer number of days, or omit engine.cooldown for the default 3-day cooldown. Zero disables cooldown, including in strict mode.")
	}
	return nil
}
