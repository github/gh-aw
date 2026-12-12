//go:build !integration

package rungating

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeNonMapOnSections(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   any
	}{
		{name: "nil", on: nil},
		{name: "string", on: "push"},
		{name: "any list", on: []any{"push", "pull_request"}},
		{name: "string list", on: []string{"push", "pull_request"}},
		{name: "empty map", on: map[string]any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(tc.on)
			require.NoError(t, err)
			assert.Equal(t, Config{}, cfg)
		})
	}

	_, err := Decode(123)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid on: section format")
	assert.Contains(t, err.Error(), "Expected")
	assert.Contains(t, err.Error(), "Example:")
}

func TestDecodeAndResolveStopAfter(t *testing.T) {
	baseTime := time.Date(2025, 8, 15, 12, 0, 0, 0, time.UTC)

	t.Run("valid forms", func(t *testing.T) {
		tests := []struct {
			name         string
			stopAfter    string
			wantResolved string
			wantRelative bool
			wantLockRead bool
		}{
			{name: "empty string", stopAfter: "", wantResolved: ""},
			{name: "standard timestamp", stopAfter: "2025-12-31 23:59:59", wantResolved: "2025-12-31 23:59:59", wantLockRead: true},
			{name: "ISO 8601", stopAfter: "2025-06-01T14:30:00", wantResolved: "2025-06-01 14:30:00", wantLockRead: true},
			{name: "RFC3339", stopAfter: "2025-06-01T14:30:00Z", wantResolved: "2025-06-01 14:30:00", wantLockRead: true},
			{name: "date only", stopAfter: "2025-06-01", wantResolved: "2025-06-01 00:00:00", wantLockRead: true},
			{name: "US format", stopAfter: "06/01/2025 15:30", wantResolved: "2025-06-01 15:30:00", wantLockRead: true},
			{name: "readable month", stopAfter: "June 1, 2025", wantResolved: "2025-06-01 00:00:00", wantLockRead: true},
			{name: "abbreviated month", stopAfter: "Jun 15, 2025", wantResolved: "2025-06-15 00:00:00", wantLockRead: true},
			{name: "European style", stopAfter: "15 June 2025 14:30", wantResolved: "2025-06-15 14:30:00", wantLockRead: true},
			{name: "ordinal 1st June", stopAfter: "1st June 2025", wantResolved: "2025-06-01 00:00:00", wantLockRead: true},
			{name: "ordinal June 1st", stopAfter: "June 1st 2025", wantResolved: "2025-06-01 00:00:00", wantLockRead: true},
			{name: "ordinal 23rd Dec", stopAfter: "23rd December 2025", wantResolved: "2025-12-23 00:00:00", wantLockRead: true},
			{name: "ordinal with time", stopAfter: "1st June 2025 15:30", wantResolved: "2025-06-01 15:30:00", wantLockRead: true},
			{name: "whitespace around date", stopAfter: "  June 1, 2025  ", wantResolved: "2025-06-01 00:00:00", wantLockRead: true},
			{name: "relative hours", stopAfter: "+25h", wantResolved: "2025-08-16 13:00:00", wantRelative: true, wantLockRead: true},
			{name: "relative days", stopAfter: "+3d", wantResolved: "2025-08-18 12:00:00", wantRelative: true, wantLockRead: true},
			{name: "relative weeks", stopAfter: "+1w", wantResolved: "2025-08-22 12:00:00", wantRelative: true, wantLockRead: true},
			{name: "relative months", stopAfter: "+1mo", wantResolved: "2025-09-15 12:00:00", wantRelative: true, wantLockRead: true},
			{name: "relative days and hours", stopAfter: "+1d12h", wantResolved: "2025-08-17 00:00:00", wantRelative: true, wantLockRead: true},
			{name: "relative composite", stopAfter: "+1mo1w2d5h", wantResolved: "2025-09-24 17:00:00", wantRelative: true, wantLockRead: true},
			{name: "relative reversed units", stopAfter: "+5h2d", wantResolved: "2025-08-17 17:00:00", wantRelative: true, wantLockRead: true},
			{name: "actions expression", stopAfter: "${{ inputs.stop-after }}", wantResolved: "${{ inputs.stop-after }}"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				cfg, err := Decode(map[string]any{"stop-after": tt.stopAfter})
				require.NoError(t, err)
				assert.True(t, cfg.StopAfterDeclared)
				assert.Equal(t, tt.wantLockRead, cfg.NeedsLockStopTime())
				resolved, _, err := Resolve(cfg, ResolveOptions{Now: baseTime})
				require.NoError(t, err)
				assert.True(t, resolved.StopAfterDeclared)
				assert.Equal(t, tt.wantResolved, resolved.StopTime)
				assert.Equal(t, tt.wantRelative, resolved.AuthoredRelativeStopAfter)
			})
		}
	})

	t.Run("decode type errors", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			raw         any
			errContains []string
		}{
			{name: "wrong type", raw: 123, errContains: []string{"stop-after value must be a string", "Example:"}},
			{name: "nil value", raw: nil, errContains: []string{"stop-after value must be a string"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(map[string]any{"stop-after": tc.raw})
				require.Error(t, err)
				for _, substr := range tc.errContains {
					assert.Contains(t, err.Error(), substr)
				}
			})
		}
	})

	t.Run("resolve format errors", func(t *testing.T) {
		tests := []struct {
			name        string
			raw         string
			errContains []string
		}{
			{name: "minutes only", raw: "+30m", errContains: []string{"invalid stop-after format", "minute unit 'm' is not allowed for stop-after"}},
			{name: "days hours minutes", raw: "+2d5h30m", errContains: []string{"minute unit 'm' is not allowed for stop-after"}},
			{name: "90 minutes suggestion", raw: "+90m", errContains: []string{"Use +2h instead of +90m"}},
			{name: "duplicate unit", raw: "+25h5h", errContains: []string{"duplicate unit 'h'"}},
			{name: "extra characters", raw: "+2w3dxyz", errContains: []string{"Extra characters detected"}},
			{name: "too many days", raw: "+400d", errContains: []string{"400 days exceeds maximum"}},
			{name: "too many months", raw: "+13mo", errContains: []string{"13 months exceeds maximum"}},
			{name: "too many weeks", raw: "+53w", errContains: []string{"53 weeks exceeds maximum"}},
			{name: "too many hours", raw: "+8761h", errContains: []string{"8761 hours exceeds maximum"}},
			{name: "bare plus", raw: "+", errContains: []string{"empty time delta after '+'"}},
			{name: "invalid relative", raw: "+invalid", errContains: []string{"invalid time delta format", "+1d12h. Example: +1d12h"}},
			{name: "invalid absolute", raw: "not-a-date", errContains: []string{"invalid stop-after format", "unable to parse date-time"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				cfg, err := Decode(map[string]any{"stop-after": tt.raw})
				require.NoError(t, err)
				_, _, err = Resolve(cfg, ResolveOptions{Now: baseTime})
				require.Error(t, err)
				for _, substr := range tt.errContains {
					assert.Contains(t, err.Error(), substr)
				}
			})
		}
	})
}

func TestResolveStopAfterPreservationAndRefresh(t *testing.T) {
	baseTime := time.Date(2025, 8, 15, 12, 0, 0, 0, time.UTC)
	existing := "2025-12-31 23:59:59"

	cfg, err := Decode(map[string]any{"stop-after": "+48h"})
	require.NoError(t, err)
	assert.True(t, cfg.NeedsLockStopTime())

	t.Run("preserves existing lock stop time and retains authored relative flag", func(t *testing.T) {
		resolved, info, err := Resolve(cfg, ResolveOptions{
			Now:                  baseTime,
			ExistingLockStopTime: existing,
			RefreshStopTime:      false,
		})
		require.NoError(t, err)
		assert.Equal(t, existing, resolved.StopTime)
		assert.True(t, resolved.AuthoredRelativeStopAfter, "protected verification needs authored-relative flag even when lock time is preserved")
		assert.Contains(t, info, "Preserving existing stop time from lock file: "+existing)
	})

	t.Run("refresh overrides existing lock stop time", func(t *testing.T) {
		resolved, info, err := Resolve(cfg, ResolveOptions{
			Now:                  baseTime,
			ExistingLockStopTime: existing,
			RefreshStopTime:      true,
		})
		require.NoError(t, err)
		assert.Equal(t, "2025-08-17 12:00:00", resolved.StopTime)
		assert.True(t, resolved.AuthoredRelativeStopAfter)
		assert.Contains(t, info, "Refreshed relative stop-after to: 2025-08-17 12:00:00")
	})

	t.Run("invalid literal still reuses existing lock stop time until refreshed", func(t *testing.T) {
		invalidCfg, err := Decode(map[string]any{"stop-after": "+30m"})
		require.NoError(t, err)

		preserved, _, err := Resolve(invalidCfg, ResolveOptions{
			Now:                  baseTime,
			ExistingLockStopTime: existing,
			RefreshStopTime:      false,
		})
		require.NoError(t, err)
		assert.Equal(t, existing, preserved.StopTime)
		assert.True(t, preserved.AuthoredRelativeStopAfter)

		_, _, err = Resolve(invalidCfg, ResolveOptions{
			Now:                  baseTime,
			ExistingLockStopTime: existing,
			RefreshStopTime:      true,
		})
		require.ErrorContains(t, err, "minute unit 'm' is not allowed for stop-after")

		_, _, err = Resolve(invalidCfg, ResolveOptions{Now: baseTime})
		require.ErrorContains(t, err, "minute unit 'm' is not allowed for stop-after")
	})

	t.Run("expression never consults lock stop time", func(t *testing.T) {
		exprCfg, err := Decode(map[string]any{"stop-after": "${{ inputs.stop-after }}"})
		require.NoError(t, err)
		assert.False(t, exprCfg.NeedsLockStopTime())
		resolved, info, err := Resolve(exprCfg, ResolveOptions{
			Now:                  baseTime,
			ExistingLockStopTime: existing,
		})
		require.NoError(t, err)
		assert.Equal(t, "${{ inputs.stop-after }}", resolved.StopTime)
		assert.False(t, resolved.AuthoredRelativeStopAfter)
		assert.Contains(t, info, "resolved at runtime")
	})
}

func TestDecodeCooldown(t *testing.T) {
	tests := []struct {
		name        string
		value       any
		want        time.Duration
		wantSeconds int64
		errContains string
	}{
		{name: "minimum", value: "5m", want: 5 * time.Minute, wantSeconds: 300},
		{name: "fractional seconds rounds up", value: "5m0.9s", want: 5*time.Minute + 900*time.Millisecond, wantSeconds: 301},
		{name: "composite", value: "1h30m", want: 90 * time.Minute, wantSeconds: 5400},
		{name: "below minimum", value: "299s", errContains: "must be at least 5m"},
		{name: "invalid", value: "one hour", errContains: "invalid duration"},
		{name: "expression", value: "${{ inputs.cooldown }}", errContains: "expressions are not supported"},
		{name: "wrong type", value: 300, errContains: "expected a duration string"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Decode(map[string]any{"cooldown": tt.value})
			if tt.errContains != "" {
				require.ErrorContains(t, err, tt.errContains)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Cooldown)
			resolved, _, err := Resolve(cfg, ResolveOptions{})
			require.NoError(t, err)
			assert.True(t, resolved.HasCooldown())
			assert.Equal(t, tt.wantSeconds, resolved.CooldownSeconds())
		})
	}
}

func TestDecodeManualApproval(t *testing.T) {
	cfg, err := Decode(map[string]any{"manual-approval": "production"})
	require.NoError(t, err)
	assert.Equal(t, "production", cfg.ManualApproval)
	resolved, _, err := Resolve(cfg, ResolveOptions{})
	require.NoError(t, err)
	assert.True(t, resolved.HasManualApproval())
	assert.Equal(t, "production", resolved.ManualApproval)

	_, err = Decode(map[string]any{"manual-approval": 123})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "manual-approval value must be a string")
	assert.Contains(t, err.Error(), "Example:")
}

func TestDecodeAndResolveAdmissionAndDryRun(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }

	for _, tc := range []struct {
		name     string
		workflow any
		repo     *bool
		want     bool
	}{
		{name: "both unset", want: false},
		{name: "workflow true, repo unset", workflow: true, want: true},
		{name: "workflow false, repo unset", workflow: false, want: false},
		{name: "repo false overrides workflow true", workflow: true, repo: boolPtr(false), want: false},
		{name: "repo true overrides workflow false", workflow: false, repo: boolPtr(true), want: true},
		{name: "repo true overrides omitted workflow", repo: boolPtr(true), want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			onMap := map[string]any{}
			if tc.workflow != nil {
				onMap["admission"] = tc.workflow
			}
			cfg, err := Decode(onMap)
			require.NoError(t, err)
			resolved, _, err := Resolve(cfg, ResolveOptions{RepoAdmissionOverride: tc.repo})
			require.NoError(t, err)
			assert.Equal(t, tc.want, resolved.Admission)
			assert.Equal(t, tc.want, resolved.AdmissionBudgetOutputsEnabled())

			dry := resolved.DryRun()
			assert.Equal(t, tc.want, dry.Admission, "dry-run must preserve Admission so conclusion records metadata")
			assert.False(t, dry.AdmissionBudgetOutputsEnabled(), "dry-run must disable admission budget outputs")
			assert.Equal(t, dry, dry.DryRun(), "DryRun must be idempotent")
		})
	}

	_, err := Decode(map[string]any{"admission": "true"})
	require.ErrorContains(t, err, "on.admission must be a boolean")
}
