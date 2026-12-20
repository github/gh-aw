//go:build !integration

package engineconfig

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePositiveIntValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		raw      any
		expected int
	}{
		{name: "context-window int", raw: 3, expected: 3},
		{name: "context-window string", raw: "5", expected: 5},
		{name: "context-window invalid", raw: "oops", expected: 0},
		{name: "context-window zero", raw: 0, expected: 0},
		{name: "context-window negative", raw: -1, expected: 0},
		{name: "context-window nil", raw: nil, expected: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := parsePositiveIntValue(tt.raw, "context-window"); got != tt.expected {
				t.Fatalf("got %d, want %d", got, tt.expected)
			}
		})
	}
}

func TestParseIntOrExpressionValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		parse    func(any) string
		raw      any
		expected string
	}{
		{name: "non-negative accepts zero", parse: parseHarnessMaxRetriesValue, raw: 0, expected: "0"},
		{name: "non-negative accepts expression", parse: parseHarnessMaxRetriesValue, raw: "${{ inputs.max_retries }}", expected: "${{ inputs.max_retries }}"},
		{name: "non-negative trims whitespace", parse: parseHarnessMaxRetriesValue, raw: " 2 ", expected: "2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.parse(tt.raw); got != tt.expected {
				t.Fatalf("got %q, want %q", got, tt.expected)
			}
		})
	}
}

// TestParseAuthDefinition verifies that parseAuthDefinition correctly maps YAML map keys
// to model.AuthDefinition fields.
func TestParseAuthDefinition(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected model.AuthDefinition
	}{
		{
			name:     "empty map produces zero-value model.AuthDefinition",
			input:    map[string]any{},
			expected: model.AuthDefinition{},
		},
		{
			name: "simple secret only (backwards compat)",
			input: map[string]any{
				"secret": "MY_API_KEY",
			},
			expected: model.AuthDefinition{Secret: "MY_API_KEY"},
		},
		{
			name: "full oauth-client-credentials config",
			input: map[string]any{
				"strategy":      "oauth-client-credentials",
				"token-url":     "https://auth.example.com/oauth/token",
				"client-id":     "MY_CLIENT_ID",
				"client-secret": "MY_CLIENT_SECRET",
				"token-field":   "access_token",
				"header-name":   "api-key",
			},
			expected: model.AuthDefinition{
				Strategy:        model.AuthStrategyOAuthClientCreds,
				TokenURL:        "https://auth.example.com/oauth/token",
				ClientIDRef:     "MY_CLIENT_ID",
				ClientSecretRef: "MY_CLIENT_SECRET",
				TokenField:      "access_token",
				HeaderName:      "api-key",
			},
		},
		{
			name: "api-key strategy with header-name",
			input: map[string]any{
				"strategy":    "api-key",
				"secret":      "CUSTOM_API_KEY",
				"header-name": "x-api-key",
			},
			expected: model.AuthDefinition{
				Strategy:   model.AuthStrategyAPIKey,
				Secret:     "CUSTOM_API_KEY",
				HeaderName: "x-api-key",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseAuthDefinition(tt.input)
			require.NotNil(t, result, "parseAuthDefinition should never return nil")
			assert.Equal(t, tt.expected, *result, "parsed model.AuthDefinition should match expected")
		})
	}
}

// TestParseRequestShape verifies that parseRequestShape correctly maps YAML map keys
// to model.RequestShape fields.
func TestParseRequestShape(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected model.RequestShape
	}{
		{
			name:     "empty map produces zero-value model.RequestShape",
			input:    map[string]any{},
			expected: model.RequestShape{},
		},
		{
			name: "path-template only",
			input: map[string]any{
				"path-template": "/openai/deployments/{model}/chat/completions",
			},
			expected: model.RequestShape{
				PathTemplate: "/openai/deployments/{model}/chat/completions",
			},
		},
		{
			name: "full request shape",
			input: map[string]any{
				"path-template": "/openai/deployments/{model}/chat/completions",
				"query": map[string]any{
					"api-version": "2024-10-01-preview",
				},
				"body-inject": map[string]any{
					"appKey": "{APP_KEY_SECRET}",
				},
			},
			expected: model.RequestShape{
				PathTemplate: "/openai/deployments/{model}/chat/completions",
				Query:        map[string]string{"api-version": "2024-10-01-preview"},
				BodyInject:   map[string]string{"appKey": "{APP_KEY_SECRET}"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseRequestShape(tt.input)
			require.NotNil(t, result, "parseRequestShape should never return nil")
			assert.Equal(t, tt.expected, *result, "parsed model.RequestShape should match expected")
		})
	}
}

func TestDecodeEngineConfigRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  map[string]any
		target any
	}{
		{
			name:   "auth field wrong type",
			input:  map[string]any{"secret": 42},
			target: &model.AuthDefinition{},
		},
		{
			name:   "request map value wrong type",
			input:  map[string]any{"query": map[string]any{"api-version": 42}},
			target: &model.RequestShape{},
		},
		{
			name:   "engine auth field wrong type",
			input:  map[string]any{"audience": 42},
			target: &model.EngineAuthConfig{},
		},
		{
			name:   "engine auth null scalar field",
			input:  map[string]any{"audience": nil},
			target: &model.EngineAuthConfig{},
		},
		{
			name:   "auth null scalar field",
			input:  map[string]any{"secret": nil},
			target: &model.AuthDefinition{},
		},
		{
			name:   "request null map value",
			input:  map[string]any{"query": map[string]any{"api-version": nil}},
			target: &model.RequestShape{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, decodeEngineConfig(tt.input, tt.target))
		})
	}
}

// TestDecodeEngineConfigDoesNotPartiallyPopulateTargetOnError verifies that a decode
// failure partway through a configuration leaves target at its zero value instead of
// a struct with some fields already applied from the malformed input.
func TestDecodeEngineConfigDoesNotPartiallyPopulateTargetOnError(t *testing.T) {
	t.Parallel()

	auth := &model.AuthDefinition{}
	err := decodeEngineConfig(map[string]any{
		"secret":      "MY_SECRET",
		"token-field": 42, // invalid type: should abort the whole decode
	}, auth)
	require.Error(t, err)
	assert.Equal(t, model.AuthDefinition{}, *auth, "target should remain zero-valued when decode fails")
}
