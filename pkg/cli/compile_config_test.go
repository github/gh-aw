package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompileConfig_ShellcheckEnabled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		config      CompileConfig
		wantEnabled bool
	}{
		{
			name:        "disabled by default",
			config:      CompileConfig{},
			wantEnabled: false,
		},
		{
			name: "validate does not enable shellcheck",
			config: CompileConfig{
				Validate: true,
			},
			wantEnabled: false,
		},
		{
			name: "shellcheck flag enables shellcheck",
			config: CompileConfig{
				Shellcheck: true,
			},
			wantEnabled: true,
		},
		{
			name: "validate and strict do not enable shellcheck",
			config: CompileConfig{
				Validate: true,
				Strict:   true,
			},
			wantEnabled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.wantEnabled, tt.config.shellcheckEnabled(), "shellcheckEnabled()")
		})
	}
}
