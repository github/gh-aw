//go:build !integration

package workqueue

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSettingsDeadline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{`"3 days"`, 4320},
		{`"12h"`, 720},
		{`"2 weeks"`, 20160},
		{`"90m"`, 90},
		{`false`, 0},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			settings, err := ParseSettings([]byte(`{"deadline":` + tc.raw + `}`))
			require.NoError(t, err)
			assert.Equal(t, tc.want, settings.Deadline)
		})
	}

	for _, bad := range []string{`"0 days"`, `"3 fortnights"`, `"366 days"`, `3`, `true`, `null`} {
		t.Run("reject "+bad, func(t *testing.T) {
			_, err := ParseSettings([]byte(`{"deadline":` + bad + `}`))
			require.Error(t, err)
			assert.Contains(t, err.Error(), `must be false or a duration`)
		})
	}

	for _, duration := range []string{`"999999h"`, `"999999d"`, `"999999w"`} {
		t.Run("reject overflowing "+duration, func(t *testing.T) {
			_, err := ParseSettings([]byte(`{"deadline":` + duration + `}`))
			require.ErrorContains(t, err, `must be false or a duration`)
		})
	}
}

func TestResolvePoolDeadline(t *testing.T) {
	t.Parallel()
	t.Run("pool value beats repository value", func(t *testing.T) {
		settings, err := ParseSettings([]byte(`{"deadline":"7 days","pools":{"fast":{"deadline":"12h"},"inherited":{}}}`))
		require.NoError(t, err)
		pools := settings.ResolvedPools()
		assert.Equal(t, 720, pools["fast"].Deadline)
		assert.Equal(t, 7*1440, pools["inherited"].Deadline)
		assert.Equal(t, 7*1440, pools["default"].Deadline)
	})

	t.Run("repository false disables daily default", func(t *testing.T) {
		settings, err := ParseSettings([]byte(`{"deadline":false,"pools":{"daily":{"frequency":"daily"},"explicit":{"frequency":"daily","deadline":"2 days"}}}`))
		require.NoError(t, err)
		pools := settings.ResolvedPools()
		assert.Zero(t, pools["daily"].Deadline)
		assert.Equal(t, 2880, pools["explicit"].Deadline)
	})

	t.Run("daily frequencies default to 3 days and non-daily default to none", func(t *testing.T) {
		settings, err := ParseSettings([]byte(`{"pools":{"d1":{"frequency":"daily around 12:00"},"d2":{"frequency":"daily"},"h":{"frequency":"every 4h"},"weekdays":{"frequency":"daily on weekdays"},"weekday-window":{"frequency":"daily between 9:00 and 17:00 on weekdays"}}}`))
		require.NoError(t, err)
		pools := settings.ResolvedPools()
		assert.Equal(t, 4320, pools["d1"].Deadline)
		assert.Equal(t, 4320, pools["d2"].Deadline)
		assert.Zero(t, pools["h"].Deadline)
		assert.Zero(t, pools["weekdays"].Deadline)
		assert.Zero(t, pools["weekday-window"].Deadline)
		assert.Zero(t, pools["default"].Deadline)
	})

	t.Run("direct settings deadline is honored", func(t *testing.T) {
		settings := Settings{Deadline: 30}
		assert.Equal(t, 30, settings.ResolvedPools()["default"].Deadline)
	})
}
