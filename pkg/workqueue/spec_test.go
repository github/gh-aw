//go:build !integration

package workqueue_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workqueue"
)

// TestSpec_Constants_SettingsDefaults checks README.md / Constants and
// Variables: tracker mode names and the omitted-frequency dispatcher schedule.
func TestSpec_Constants_SettingsDefaults(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		got  string
		want string
	}{
		{"ModeIssue", workqueue.ModeIssue, "issue"},
		{"ModeProject", workqueue.ModeProject, "project"},
		{"DefaultFrequency", workqueue.DefaultFrequency, "every 1h"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.got, "%s must retain its documented settings value", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ResolvedPools checks README.md / Transport and Settings
// Functions: declared pools survive resolution, and the implicit default pool
// inherits repository concurrency and retry settings with DefaultFrequency.
func TestSpec_PublicAPI_ResolvedPools(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		settings workqueue.Settings
	}{
		{
			name: "implicit default only",
			settings: workqueue.Settings{
				Concurrency: 3,
				Retry:       workqueue.SettingsRetry{MaxAttempts: 4},
			},
		},
		{
			name: "implicit default alongside a declared pool",
			settings: workqueue.Settings{
				Concurrency: 2,
				Retry:       workqueue.SettingsRetry{MaxAttempts: 5},
				Pools: map[string]workqueue.PoolSettings{
					"docs": {
						Concurrency: 7,
						Retry:       workqueue.SettingsRetry{MaxAttempts: 2},
						Frequency:   workqueue.DefaultFrequency,
					},
				},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantPoolCount := len(tt.settings.Pools) + 1
			pools := tt.settings.ResolvedPools()
			require.Contains(t, pools, "default", "resolution must add the documented implicit default pool")
			assert.Len(t, pools, wantPoolCount, "resolution must return declared pools and the implicit default")
			assert.Equal(t, tt.settings.Concurrency, pools["default"].Concurrency, "the implicit default must inherit repository concurrency")
			assert.Equal(t, tt.settings.Retry, pools["default"].Retry, "the implicit default must inherit repository retry settings")
			assert.Equal(t, workqueue.DefaultFrequency, pools["default"].Frequency, "the implicit default must use the documented omitted-frequency schedule")
			for name, declared := range tt.settings.Pools {
				require.Contains(t, pools, name, "resolution must retain the declared %s pool", name)
				assert.Equal(t, declared, pools[name], "resolution must preserve the declared settings for pool %s", name)
			}
		})
	}
}
