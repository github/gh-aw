//go:build !integration

package engineconfig

import (
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeEngineValues(t *testing.T) {
	id, config, choice := Decode("pi", "top")
	assert.Equal(t, "pi", id)
	assert.Equal(t, &model.EngineConfig{ID: "pi"}, config)
	assert.Equal(t, "top", choice)

	options := map[string]any{"model": "local", "provider": " OpenAI ", "cooldown": 0}
	_, shorthand, choice := Decode(map[string]any{"pi": options}, "top")
	assert.Equal(t, "local", choice)
	assert.NotContains(t, options, "id")
	_, explicit, _ := Decode(map[string]any{"id": "pi", "model": "local", "provider": " OpenAI ", "cooldown": 0}, "top")
	require.Equal(t, explicit, shorthand)
	assert.Equal(t, model.LLMProvider("openai"), shorthand.LLMProvider)
	require.NotNil(t, shorthand.Cooldown)
	assert.Zero(t, *shorthand.Cooldown)
}

func TestDecodeInlineModelPrecedence(t *testing.T) {
	obj := map[string]any{
		"runtime":  map[string]any{"id": "custom"},
		"provider": map[string]any{"id": "example", "model": "fallback"},
	}
	id, config, choice := Decode(obj, "")
	assert.Equal(t, "custom", id)
	assert.True(t, config.IsInlineDefinition)
	assert.Equal(t, "fallback", choice)
	_, _, choice = Decode(obj, "top")
	assert.Equal(t, "top", choice)
	obj["model"] = "local"
	_, _, choice = Decode(obj, "top")
	assert.Equal(t, "local", choice)
}

func TestDecodeAuthAndDeferredErrors(t *testing.T) {
	obj := map[string]any{
		"id": "copilot", "cooldown": -1,
		"auth":    map[string]any{"type": "oidc", "audience": "derived"},
		"env":     map[string]any{"AWF_AUTH_TYPE": "explicit"},
		"driver":  map[string]any{"node": "source"},
		"harness": map[string]any{"watchdog-timeout": 2},
		"models":  map[string]any{"default": "main-only"},
	}
	_, config, _ := Decode(obj, "")
	assert.Equal(t, "explicit", config.Env["AWF_AUTH_TYPE"])
	assert.Equal(t, "derived", config.Env["AWF_AUTH_OIDC_AUDIENCE"])
	assert.NotContains(t, obj["env"], "AWF_AUTH_OIDC_AUDIENCE")
	assert.Empty(t, config.Models.Default)
	assert.Equal(t, "2000", config.HarnessWatchdogTimeoutMs)
	require.NotNil(t, config.InlineDriver)
	assert.Equal(t, "node", config.InlineDriver.Runtime)
	var err validationerror.ValidationError
	require.ErrorAs(t, config.CooldownError, &err)
	assert.Equal(t, "engine.cooldown", err.ValidationField())
	assert.Equal(t, "-1", err.ValidationValue())
	assert.Equal(t, "expected a nonnegative integer number of days", err.ValidationReason())
	assert.NotEmpty(t, err.ValidationSuggestion())
}
