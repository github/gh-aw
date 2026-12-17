//go:build !integration

package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoubleSchedule(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"FUZZY:EVERY_MINUTE/5 * * * *", "FUZZY:EVERY_MINUTE/10 * * * *"},
		{"FUZZY:EVERY_MINUTE/12 * * * *", "FUZZY:EVERY_MINUTE/30 * * * *"},
		{"FUZZY:EVERY_MINUTE/20 * * * *", "FUZZY:HOURLY/1 * * *"},
		{"FUZZY:HOURLY_WEEKDAYS/2 * * *", "FUZZY:HOURLY/4 * * *"},
		{"FUZZY:HOURLY/8 * * *", "FUZZY:DAILY * * *"},
		{"FUZZY:DAILY * * *", "FUZZY:DAILY_INTERVAL/2 * * *"},
		{"FUZZY:DAILY_AROUND:12:0 * * *", "FUZZY:DAILY_INTERVAL/2 * * *"},
		{"FUZZY:DAILY_INTERVAL/10 * * *", "FUZZY:DAILY_INTERVAL/20 * * *"},
		{"FUZZY:DAILY_INTERVAL/16 * * *", "FUZZY:MONTHLY_INTERVAL/2 * * *"},
		{"FUZZY:WEEKLY * * *", "FUZZY:DAILY_INTERVAL/14 * * *"},
		{"FUZZY:WEEKLY:1,4 * * *", "FUZZY:DAILY_INTERVAL/7 * * *"},
		{"FUZZY:BI_WEEKLY * * *", "FUZZY:DAILY_INTERVAL/28 * * *"},
		{"FUZZY:TRI_WEEKLY * * *", "FUZZY:MONTHLY_INTERVAL/2 * * *"},
		{"FUZZY:MONTHLY_INTERVAL/6 * * *", "FUZZY:MONTHLY_INTERVAL/12 * * *"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := DoubleSchedule(tt.input)
			require.NoError(t, err, "DoubleSchedule(%q)", tt.input)
			assert.Equal(t, tt.want, got, "DoubleSchedule(%q)", tt.input)
			_, err = ScatterSchedule(got, "seed")
			require.NoError(t, err, "ScatterSchedule(%q)", got)
		})
	}
}

func TestDoubleScheduleErrors(t *testing.T) {
	_, err := DoubleSchedule("FUZZY:MONTHLY_INTERVAL/8 * * *")
	require.ErrorIs(t, err, ErrScheduleNotDoublable, "twelve months is the longest interval")

	_, err = DoubleSchedule("0 9 * * 1")
	require.ErrorContains(t, err, "not a fuzzy schedule", "cron expressions have no fuzzy interval")
}

func TestIsDailySchedule(t *testing.T) {
	for _, tt := range []struct {
		cron string
		want bool
	}{
		{"FUZZY:DAILY * * *", true},
		{"FUZZY:DAILY_AROUND:12:0 * * *", true},
		{"FUZZY:DAILY_INTERVAL/3 * * *", false},
		{"0 9 * * *", true},
		{"FUZZY:HOURLY/4 * * *", false},
	} {
		t.Run(tt.cron, func(t *testing.T) {
			assert.Equal(t, tt.want, IsDailySchedule(tt.cron))
		})
	}
}
