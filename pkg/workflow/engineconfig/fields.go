package engineconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
)

type fieldError struct{ validationerror.Payload }

func (e *fieldError) Error() string { return validationerror.FormatFieldError(e.Payload, true) }

func applyEngineCooldownField(config *engine.EngineConfig, obj map[string]any) {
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
		config.CooldownError = &fieldError{validationerror.NewPayload("engine.cooldown", fmt.Sprint(raw),
			"expected a nonnegative integer number of days",
			"Set engine.cooldown to an integer such as 3; booleans, strings, and negative values are not supported.")}
		return
	}
	config.Cooldown = &days
}

const defaultDurableRetentionDays = 7

func applyEngineDurableField(config *engine.EngineConfig, options map[string]any) {
	raw, exists := options["durable"]
	if !exists {
		return
	}
	object, ok := raw.(map[string]any)
	if !ok {
		config.DurableError = errors.New("engine.durable must be an object with optional retention-days (1-90)")
		return
	}
	for field, value := range object {
		if field != "retention-days" || value == nil {
			config.DurableError = errors.New("engine.durable supports only retention-days (1-90); state is stored in a GitHub Actions artifact")
			return
		}
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		config.DurableError = fmt.Errorf("invalid engine.durable configuration: %w", err)
		return
	}
	durable := &engine.DurableConfig{RetentionDays: defaultDurableRetentionDays}
	if err := json.Unmarshal(encoded, durable); err != nil {
		config.DurableError = fmt.Errorf("engine.durable.retention-days must be an integer from 1 to 90: %w", err)
		return
	}
	if durable.RetentionDays < 1 || durable.RetentionDays > 90 {
		config.DurableError = errors.New("engine.durable.retention-days must be an integer from 1 to 90")
		return
	}
	config.Durable = durable
}
