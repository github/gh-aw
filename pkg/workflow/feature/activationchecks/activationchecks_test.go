//go:build !integration

package activationchecks

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZeroConfigDefaults(t *testing.T) {
	var cfg Config
	assert.True(t, cfg.UpdateCheckEnabled())
	assert.True(t, cfg.ReportBlockedVersionEnabled())
	assert.True(t, cfg.StaleCheckEnabled())
	assert.False(t, cfg.StaleCheckFull())
	assert.False(t, cfg.UsesCurrentActivationContext())
}

func TestDecode(t *testing.T) {
	tests := []struct {
		name            string
		checkForUpdates any
		on              map[string]any
		want            Config
		wantErr         string
	}{
		{
			name: "nil sections use defaults",
		},
		{
			name:            "explicit default values normalize to zero Config",
			checkForUpdates: true,
			on: map[string]any{
				"report-blocked-version": true,
				"stale-check":            true,
				"activation-context":     "base",
			},
			want: Config{},
		},
		{
			name:            "explicit non-default values decode",
			checkForUpdates: false,
			on: map[string]any{
				"report-blocked-version": false,
				"stale-check":            "full",
				"activation-context":     "current",
			},
			want: Config{
				UpdateCheckDisabled:          true,
				ReportBlockedVersionDisabled: true,
				StaleCheck:                   StaleCheckFull,
				ActivationContext:            ActivationContextCurrent,
			},
		},
		{
			name: "stale-check false disables stale check",
			on:   map[string]any{"stale-check": false},
			want: Config{StaleCheck: StaleCheckDisabled},
		},
		{
			name:            "rejects non-boolean check-for-updates",
			checkForUpdates: "false",
			wantErr:         "check-for-updates must be a boolean",
		},
		{
			name:    "rejects non-boolean report-blocked-version",
			on:      map[string]any{"report-blocked-version": "false"},
			wantErr: "on.report-blocked-version must be a boolean",
		},
		{
			name:    "rejects unknown stale-check string",
			on:      map[string]any{"stale-check": "true"},
			wantErr: `on.stale-check must be a boolean or "full"`,
		},
		{
			name:    "rejects non-string non-boolean stale-check",
			on:      map[string]any{"stale-check": 1},
			wantErr: `on.stale-check must be a boolean or "full"`,
		},
		{
			name:    "rejects unknown activation-context string",
			on:      map[string]any{"activation-context": "head"},
			wantErr: `on.activation-context must be "base" or "current"`,
		},
		{
			name:    "rejects non-string activation-context",
			on:      map[string]any{"activation-context": true},
			wantErr: `on.activation-context must be "base" or "current"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(tt.checkForUpdates, tt.on)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDecodeStaleCheck(t *testing.T) {
	mode, err := DecodeStaleCheck(nil)
	require.NoError(t, err)
	assert.Equal(t, StaleCheckFrontmatter, mode)

	mode, err = DecodeStaleCheck(false)
	require.NoError(t, err)
	assert.Equal(t, StaleCheckDisabled, mode)

	mode, err = DecodeStaleCheck("full")
	require.NoError(t, err)
	assert.Equal(t, StaleCheckFull, mode)

	_, err = DecodeStaleCheck("invalid")
	require.ErrorContains(t, err, `on.stale-check must be a boolean or "full"`)
}

func TestResolve(t *testing.T) {
	t.Run("enabled update check passes in strict and non-strict modes without warning", func(t *testing.T) {
		cfg := Config{StaleCheck: StaleCheckFull, ActivationContext: ActivationContextCurrent}
		for _, strict := range []bool{false, true} {
			got, warning, err := Resolve(cfg, strict)
			require.NoError(t, err)
			assert.Empty(t, warning)
			assert.Equal(t, cfg, got)
		}
	})

	t.Run("disabled update check fails in strict mode with expected error", func(t *testing.T) {
		_, warning, err := Resolve(Config{UpdateCheckDisabled: true}, true)
		require.EqualError(
			t,
			err,
			"strict mode: 'check-for-updates: false' is not allowed. The version update check must remain enabled in strict mode to ensure the workflow uses a supported compile-agentic version",
		)
		assert.Empty(t, warning)
	})

	t.Run("disabled update check warns in non-strict mode", func(t *testing.T) {
		cfg := Config{UpdateCheckDisabled: true, StaleCheck: StaleCheckDisabled}
		got, warning, err := Resolve(cfg, false)
		require.NoError(t, err)
		assert.Equal(t, cfg, got)
		assert.Contains(t, warning, "'check-for-updates: false' disables the compile-agentic version check.")
	})
}

func TestDryRun(t *testing.T) {
	orig := Config{
		UpdateCheckDisabled:          false,
		ReportBlockedVersionDisabled: false,
		StaleCheck:                   StaleCheckFull,
		ActivationContext:            ActivationContextCurrent,
	}

	dry := orig.DryRun()

	assert.False(t, dry.ReportBlockedVersionEnabled(), "dry-run must suppress blocked-version notification issues")
	assert.True(t, dry.UpdateCheckEnabled(), "dry-run must keep the version check itself enabled")
	assert.True(t, dry.StaleCheckFull(), "dry-run must preserve stale-check mode")
	assert.True(t, dry.UsesCurrentActivationContext(), "dry-run must preserve activation-context")
	assert.True(t, orig.ReportBlockedVersionEnabled(), "DryRun must not mutate the original Config")
}
