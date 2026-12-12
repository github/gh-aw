//go:build !integration

package workqueue

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSettingsFrequency(t *testing.T) {
	pool := func(name, frequency string) []byte {
		return fmt.Appendf(nil, `{"pools":{%q:{"frequency":%s}}}`, name, frequency)
	}
	for frequency, want := range map[string]string{
		`"daily"`:                   "daily",
		`"every  10m"`:              "every 10m",
		`"hourly"`:                  "hourly",
		`"daily around 9:00 utc+9"`: "daily around 9:00 utc+9",
		`"weekly on monday"`:        "weekly on monday",
		`"every 8d"`:                "every 8d",
		`"every 2w"`:                "every 2w",
		`"0 */2 * * 1-5"`:           "0 */2 * * 1-5",
	} {
		settings, err := ParseSettings(pool("reports", frequency))
		require.NoError(t, err, frequency)
		assert.Equal(t, want, settings.Pools["reports"].Frequency, frequency)
	}
	for _, frequency := range []string{`"10m"`, `"every 7m"`, `"every 90 minutes"`, `"sometimes"`, `"${{ github.token }}"`, `"0 0 * *"`, `5`, `""`} {
		_, err := ParseSettings(pool("reports", frequency))
		require.Error(t, err, frequency)
		assert.Contains(t, err.Error(), "work_queue.pools.reports.frequency", frequency)
	}
	_, err := ParseSettings([]byte(`{"pools":{"a.b":{}}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "names the generated wq-<pool>.yml dispatcher workflow")

	_, err = ParseSettings([]byte(`{"pools":{"_reports":{}}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "start with an ASCII letter or digit")

	_, err = ParseSettings([]byte(`{"pools":{"Reports":{},"reports":{}}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dispatcher workflow file names are case-insensitive")

	settings, err := ParseSettings([]byte(`{"concurrency":3,"pools":{"reports":{}}}`))
	require.NoError(t, err)
	assert.Equal(t, PoolSettings{Concurrency: 3, Retry: SettingsRetry{MaxAttempts: 3}, Frequency: DefaultFrequency, Mode: ModeIssue}, settings.Pools["reports"])
	assert.Equal(t, PoolSettings{Concurrency: 3, Retry: SettingsRetry{MaxAttempts: 3}, Frequency: "every 1h", Mode: ModeIssue}, settings.ResolvedPools()["default"])
	defaults, err := ParseSettings(nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]PoolSettings{"default": {Concurrency: 16, Retry: SettingsRetry{MaxAttempts: 3}, Frequency: "every 1h", Mode: ModeIssue}}, defaults.ResolvedPools())
}

func TestParseSettingsPoolFileNameCollisions(t *testing.T) {
	for _, pools := range []string{
		`{"Reports":{},"reports":{}}`,
		`{"Reports":{"frequency":"daily"},"reports":{"frequency":"hourly"}}`,
		`{"Default":{}}`,
		`{"default":{},"DEFAULT":{}}`,
		`{"Report-S":{},"report-s":{}}`,
	} {
		_, err := ParseSettings([]byte(`{"pools":` + pools + `}`))
		require.ErrorContains(t, err, "dispatcher workflow file names are case-insensitive", pools)
	}
	_, err := ParseSettings([]byte(`{"pools":{"default":{},"Reports":{},"reports-daily":{},"report_s":{},"report-s":{}}}`))
	require.NoError(t, err)
}
