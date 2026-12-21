//go:build !integration

package engineconfig

import (
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMainSelection(t *testing.T) {
	for _, tt := range []struct {
		name             string
		input            map[string]any
		selected, object bool
	}{
		{"absent", nil, false, false},
		{"name", map[string]any{"engine": "claude"}, true, false},
		{"id", map[string]any{"engine": map[string]any{"id": "claude"}}, true, true},
		{"preferences", map[string]any{"engine": map[string]any{"model": "local", "mcp": map[string]any{}}}, false, true},
		{"empty", map[string]any{"engine": map[string]any{}}, true, true},
		{"unknown", map[string]any{"engine": map[string]any{"model": "local", "unknown": true}}, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := DecodeMain(tt.input, "")
			assert.Equal(t, tt.selected, d.SelectsEngine)
			assert.Equal(t, tt.object, d.HasObject)
		})
	}
}

func TestMainAuthoredChoices(t *testing.T) {
	obj := map[string]any{
		"model": "auto", "model-routing": false,
		"models": map[string]any{"default": "local"},
		"auth":   map[string]any{"type": "oidc", "audience": "derived"},
		"env":    map[string]any{"CUSTOM": "explicit"},
	}
	d := DecodeMain(map[string]any{"engine": obj}, "other")
	assert.True(t, d.DisablesModelRouting)
	assert.True(t, d.DeclaresModelChoice)
	assert.True(t, d.AuthoredAutoModelLocally)
	assert.Equal(t, map[string]string{"CUSTOM": "explicit"}, d.AuthoredEnv)
	require.NotNil(t, d.Config)
	assert.Equal(t, "derived", d.Config.Env["AWF_AUTH_OIDC_AUDIENCE"])
	assert.Equal(t, "local", d.Config.Models.Default)
	_, imported, _ := Decode(obj, "")
	assert.Empty(t, imported.Models.Default)
}

func TestDecodeEngineValues(t *testing.T) {
	id, config, choice := Decode("pi", "top")
	assert.Equal(t, "pi", id)
	assert.Equal(t, &engine.EngineConfig{ID: "pi"}, config)
	assert.Equal(t, "top", choice)

	options := map[string]any{"model": "local", "provider": " OpenAI ", "cooldown": 0}
	_, shorthand, choice := Decode(map[string]any{"pi": options}, "top")
	assert.Equal(t, "local", choice)
	assert.NotContains(t, options, "id")
	_, explicit, _ := Decode(map[string]any{"id": "pi", "model": "local", "provider": " OpenAI ", "cooldown": 0}, "top")
	require.Equal(t, explicit, shorthand)
	assert.Equal(t, engine.LLMProvider("openai"), shorthand.LLMProvider)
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

func TestExtractEngineNames(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"claude", "codex", "copilot"}, Names(map[string]any{
		"engine": map[string]any{
			"id":       "copilot",
			"fallback": []any{"claude", " copilot ", "", map[string]any{"id": "codex"}},
		},
	}))
	assert.Equal(t, []string{"copilot"}, Names(map[string]any{"engine": "copilot"}))
	assert.Equal(t, []string{"codex"}, Names(map[string]any{
		"engine": map[string]any{"runtime": map[string]any{"id": "codex"}},
	}))
	assert.Equal(t, []string{"pi"}, Names(map[string]any{
		"engine": map[string]any{"pi": map[string]any{"model": "gpt-5"}},
	}))
	assert.Nil(t, Names(map[string]any{"name": "no-engine"}))
}
