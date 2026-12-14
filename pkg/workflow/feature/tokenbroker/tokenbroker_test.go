//go:build !integration

package tokenbroker

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("nil section returns zero config", func(t *testing.T) {
		cfg, err := Decode(nil)
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
	})

	validCases := []struct {
		name  string
		input any
		want  Config
	}{
		{
			name:  "copilot-request only",
			input: map[string]any{"copilot-request": true},
			want:  Config{CopilotRequest: true},
		},
		{
			name:  "copilot-task only",
			input: map[string]any{"copilot-task": true},
			want:  Config{CopilotTask: true},
		},
		{
			name:  "both capabilities enabled",
			input: map[string]any{"copilot-request": true, "copilot-task": true},
			want:  Config{CopilotRequest: true, CopilotTask: true},
		},
		{
			name:  "one enabled and one explicitly false",
			input: map[string]any{"copilot-request": true, "copilot-task": false},
			want:  Config{CopilotRequest: true, CopilotTask: false},
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(tc.input)
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg)
		})
	}

	invalidCases := []struct {
		name    string
		input   any
		wantErr string
	}{
		{
			name:    "string instead of object",
			input:   "true",
			wantErr: "token-broker must be an object",
		},
		{
			name:    "boolean instead of object",
			input:   true,
			wantErr: "token-broker must be an object",
		},
		{
			name:    "integer instead of object",
			input:   1,
			wantErr: "token-broker must be an object",
		},
		{
			name:    "empty object",
			input:   map[string]any{},
			wantErr: "at least one capability",
		},
		{
			name:    "all capabilities false",
			input:   map[string]any{"copilot-task": false},
			wantErr: "at least one capability",
		},
		{
			name:    "both capabilities false",
			input:   map[string]any{"copilot-request": false, "copilot-task": false},
			wantErr: "at least one capability",
		},
		{
			name:    "unknown field",
			input:   map[string]any{"enabled": true},
			wantErr: `unknown token-broker field "enabled"`,
		},
		{
			name:    "non-boolean copilot-request",
			input:   map[string]any{"copilot-request": "true"},
			wantErr: "token-broker.copilot-request must be a boolean",
		},
		{
			name:    "non-boolean copilot-task",
			input:   map[string]any{"copilot-task": 1},
			wantErr: "token-broker.copilot-task must be a boolean",
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode(tc.input)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestResolveAndEnabled(t *testing.T) {
	tests := []struct {
		name                  string
		cfg                   Config
		gitHubTool            bool
		safeOutputs           bool
		wantEnabled           bool
		wantCopilotCapability bool
	}{
		{
			name: "zero value disabled",
		},
		{
			name:                  "copilot-request enables broker and copilot capability",
			cfg:                   Config{CopilotRequest: true},
			wantEnabled:           true,
			wantCopilotCapability: true,
		},
		{
			name:                  "copilot-task enables broker and copilot capability",
			cfg:                   Config{CopilotTask: true},
			wantEnabled:           true,
			wantCopilotCapability: true,
		},
		{
			name:        "github tool alone enables broker without copilot capability",
			gitHubTool:  true,
			wantEnabled: true,
		},
		{
			name:        "safe outputs alone enables broker without copilot capability",
			safeOutputs: true,
			wantEnabled: true,
		},
		{
			name:                  "combined top-level and external sources",
			cfg:                   Config{CopilotRequest: true, CopilotTask: true},
			gitHubTool:            true,
			safeOutputs:           true,
			wantEnabled:           true,
			wantCopilotCapability: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resolved := Resolve(tc.cfg, tc.gitHubTool, tc.safeOutputs)
			assert.Equal(t, tc.cfg.CopilotRequest, resolved.CopilotRequest)
			assert.Equal(t, tc.cfg.CopilotTask, resolved.CopilotTask)
			assert.Equal(t, tc.wantEnabled, resolved.Enabled())
			assert.Equal(t, tc.wantCopilotCapability, resolved.HasCopilotCapability())
		})
	}

	t.Run("WithExternalUsage preserves prior external enablement without mutating receiver", func(t *testing.T) {
		base := Resolved{}
		withSafe := base.WithExternalUsage(false, true)
		assert.False(t, base.Enabled())
		assert.True(t, withSafe.Enabled())
		assert.True(t, withSafe.WithExternalUsage(false, false).Enabled())
	})
}
