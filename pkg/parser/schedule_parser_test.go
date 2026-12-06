//go:build !integration

package parser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseScheduleIntervalDivisibility(t *testing.T) {
	tests := []struct {
		input    string
		wantErr  string
		wantRule string
		wantCron string
	}{
		{input: "every 90 minutes", wantErr: "minute interval 90 is not supported", wantRule: "divide 60 evenly (5, 6, 10, 12, 15, 20, 30, 60)"},
		{input: "every 45m", wantErr: "minute interval 45 is not supported"},
		{input: "every 120m", wantErr: "minute interval 120 is not supported"},
		{input: "every 36 hours", wantErr: "hour interval 36 is not supported", wantRule: "divide 24 evenly (1, 2, 3, 4, 6, 8, 12, 24)"},
		{input: "every 5 hours", wantErr: "hour interval 5 is not supported"},
		{input: "every 7h on weekdays", wantErr: "hour interval 7 is not supported"},
		{input: "every 5 minutes"},
		{input: "every 6m", wantCron: "FUZZY:EVERY_MINUTE/6 * * * *"},
		{input: "every 10m", wantCron: "FUZZY:EVERY_MINUTE/10 * * * *"},
		{input: "every 12m", wantCron: "FUZZY:EVERY_MINUTE/12 * * * *"},
		{input: "every 15m"},
		{input: "every 20m"},
		{input: "every 30m"},
		{input: "every 60m"},
		{input: "every 1h"},
		{input: "every 2h"},
		{input: "every 3h"},
		{input: "every 4h"},
		{input: "every 6h", wantCron: "FUZZY:HOURLY/6 * * *"},
		{input: "every 8h"},
		{input: "every 12h"},
		{input: "every 24h"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			cron, _, err := ParseSchedule(tt.input)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				if tt.wantRule != "" {
					require.ErrorContains(t, err, tt.wantRule)
				}
				assert.Empty(t, cron)
				return
			}
			require.NoError(t, err)
			assert.NotEmpty(t, cron)
			if tt.wantCron != "" {
				assert.Equal(t, tt.wantCron, cron)
			}
		})
	}
}

func TestParseScheduleDayIntervalCalendarReset(t *testing.T) {
	cron, _, err := ParseSchedule("every 5 days")
	require.NoError(t, err)
	require.Equal(t, "FUZZY:DAILY_INTERVAL/5 * * *", cron)

	scattered, err := ScatterSchedule(cron, "workflow")
	require.NoError(t, err)
	fields := strings.Fields(scattered)
	require.Len(t, fields, 5)
	assert.Equal(t, []string{"*/5", "*", "*"}, fields[2:])
}

func TestParseScheduleWeeklyDayLists(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"weekly on tuesday and wednesday morning", "FUZZY:WEEKLY_MORNING:2,3:morning * * *"},
		{"weekly on Wednesday and Tue morning", "FUZZY:WEEKLY_MORNING:2,3:morning * * *"},
		{"weekly on tuesday and wednesday early morning", "FUZZY:WEEKLY_MORNING:2,3:early_morning * * *"},
		{"weekly on tuesday and wednesday late morning", "FUZZY:WEEKLY_MORNING:2,3:late_morning * * *"},
		{"weekly on tue and wed around 9am", "FUZZY:WEEKLY_AROUND:2,3:9:0 * * *"},
		{"weekly on tuesday and thursday and saturday", "FUZZY:WEEKLY:2,4,6 * * *"},
		{"weekly on sunday morning", "FUZZY:WEEKLY_MORNING:0:morning * * *"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			cron, original, err := ParseSchedule(tt.input)
			require.NoError(t, err)
			assert.Equal(t, tt.want, cron)
			assert.Equal(t, tt.input, original)
		})
	}

	for _, tt := range []struct{ input, wantError string }{
		{"weekly on tuesday and", "expected weekday after 'and'"},
		{"weekly on tuesday and funday morning", "invalid weekday 'funday'"},
		{"weekly on tuesday and tue morning", "duplicate weekday 'tue'"},
		{"weekly on tuesday and wednesday morning extra", "expected 'morning', 'early morning', or 'late morning'"},
		{"weekly on tuesday and wednesday early", "expected 'morning', 'early morning', or 'late morning'"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			_, _, err := ParseSchedule(tt.input)
			require.ErrorContains(t, err, tt.wantError)
			require.ErrorIs(t, err, ErrUnsupportedSyntax)
		})
	}

	_, _, err := ParseSchedule("tuesday and wednesday morning")
	require.ErrorContains(t, err, "unsupported schedule type 'tuesday'")
}

func TestParseSchedule(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		expectedCron   string
		expectedOrig   string
		shouldError    bool
		errorSubstring string
	}{
		// Daily schedules
		{
			name:         "daily default time",
			input:        "daily",
			expectedCron: "FUZZY:DAILY * * *",
			expectedOrig: "daily",
		},
		{
			name:           "daily at 02:00",
			input:          "daily at 02:00",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at midnight",
			input:          "daily at midnight",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at noon",
			input:          "daily at noon",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 3pm",
			input:          "daily at 3pm",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 1am",
			input:          "daily at 1am",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 12am (midnight)",
			input:          "daily at 12am",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 12pm (noon)",
			input:          "daily at 12pm",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 11pm",
			input:          "daily at 11pm",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 6am",
			input:          "daily at 6am",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},

		// Daily around schedules (fuzzy with target time)
		{
			name:         "daily around 02:00",
			input:        "daily around 02:00",
			expectedCron: "FUZZY:DAILY_AROUND:2:0 * * *",
			expectedOrig: "daily around 02:00",
		},
		{
			name:         "daily around midnight",
			input:        "daily around midnight",
			expectedCron: "FUZZY:DAILY_AROUND:0:0 * * *",
			expectedOrig: "daily around midnight",
		},
		{
			name:         "daily around noon",
			input:        "daily around noon",
			expectedCron: "FUZZY:DAILY_AROUND:12:0 * * *",
			expectedOrig: "daily around noon",
		},
		{
			name:         "daily around 3pm",
			input:        "daily around 3pm",
			expectedCron: "FUZZY:DAILY_AROUND:15:0 * * *",
			expectedOrig: "daily around 3pm",
		},
		{
			name:         "daily around 14:30",
			input:        "daily around 14:30",
			expectedCron: "FUZZY:DAILY_AROUND:14:30 * * *",
			expectedOrig: "daily around 14:30",
		},
		{
			name:         "daily around 9am",
			input:        "daily around 9am",
			expectedCron: "FUZZY:DAILY_AROUND:9:0 * * *",
			expectedOrig: "daily around 9am",
		},
		{
			name:         "daily around 14:00 utc+9",
			input:        "daily around 14:00 utc+9",
			expectedCron: "FUZZY:DAILY_AROUND:5:0 * * *",
			expectedOrig: "daily around 14:00 utc+9",
		},
		{
			name:         "daily around 3pm utc-5",
			input:        "daily around 3pm utc-5",
			expectedCron: "FUZZY:DAILY_AROUND:20:0 * * *",
			expectedOrig: "daily around 3pm utc-5",
		},
		{
			name:         "daily around 9am utc+05:30",
			input:        "daily around 9am utc+05:30",
			expectedCron: "FUZZY:DAILY_AROUND:3:30 * * *",
			expectedOrig: "daily around 9am utc+05:30",
		},
		{
			name:         "daily around midnight utc-8",
			input:        "daily around midnight utc-8",
			expectedCron: "FUZZY:DAILY_AROUND:8:0 * * *",
			expectedOrig: "daily around midnight utc-8",
		},
		{
			name:         "daily around noon utc+2",
			input:        "daily around noon utc+2",
			expectedCron: "FUZZY:DAILY_AROUND:10:0 * * *",
			expectedOrig: "daily around noon utc+2",
		},

		// Daily between schedules (fuzzy with time range)
		{
			name:         "daily between 9:00 and 17:00",
			input:        "daily between 9:00 and 17:00",
			expectedCron: "FUZZY:DAILY_BETWEEN:9:0:17:0 * * *",
			expectedOrig: "daily between 9:00 and 17:00",
		},
		{
			name:         "daily between 9am and 5pm",
			input:        "daily between 9am and 5pm",
			expectedCron: "FUZZY:DAILY_BETWEEN:9:0:17:0 * * *",
			expectedOrig: "daily between 9am and 5pm",
		},
		{
			name:         "daily between midnight and noon",
			input:        "daily between midnight and noon",
			expectedCron: "FUZZY:DAILY_BETWEEN:0:0:12:0 * * *",
			expectedOrig: "daily between midnight and noon",
		},
		{
			name:         "daily between noon and midnight",
			input:        "daily between noon and midnight",
			expectedCron: "FUZZY:DAILY_BETWEEN:12:0:0:0 * * *",
			expectedOrig: "daily between noon and midnight",
		},
		{
			name:         "daily between 22:00 and 02:00",
			input:        "daily between 22:00 and 02:00",
			expectedCron: "FUZZY:DAILY_BETWEEN:22:0:2:0 * * *",
			expectedOrig: "daily between 22:00 and 02:00",
		},
		{
			name:         "daily between 10pm and 2am",
			input:        "daily between 10pm and 2am",
			expectedCron: "FUZZY:DAILY_BETWEEN:22:0:2:0 * * *",
			expectedOrig: "daily between 10pm and 2am",
		},
		{
			name:         "daily between 8:30 and 18:45",
			input:        "daily between 8:30 and 18:45",
			expectedCron: "FUZZY:DAILY_BETWEEN:8:30:18:45 * * *",
			expectedOrig: "daily between 8:30 and 18:45",
		},
		{
			name:         "daily between 9am utc-5 and 5pm utc-5",
			input:        "daily between 9am utc-5 and 5pm utc-5",
			expectedCron: "FUZZY:DAILY_BETWEEN:14:0:22:0 * * *",
			expectedOrig: "daily between 9am utc-5 and 5pm utc-5",
		},
		{
			name:         "daily between 8:00 utc+9 and 17:00 utc+9",
			input:        "daily between 8:00 utc+9 and 17:00 utc+9",
			expectedCron: "FUZZY:DAILY_BETWEEN:23:0:8:0 * * *",
			expectedOrig: "daily between 8:00 utc+9 and 17:00 utc+9",
		},
		{
			name:         "daily between 6am and 6pm",
			input:        "daily between 6am and 6pm",
			expectedCron: "FUZZY:DAILY_BETWEEN:6:0:18:0 * * *",
			expectedOrig: "daily between 6am and 6pm",
		},
		{
			name:         "daily between 1am and 11pm",
			input:        "daily between 1am and 11pm",
			expectedCron: "FUZZY:DAILY_BETWEEN:1:0:23:0 * * *",
			expectedOrig: "daily between 1am and 11pm",
		},
		{
			name:         "daily between 00:00 and 23:59",
			input:        "daily between 00:00 and 23:59",
			expectedCron: "FUZZY:DAILY_BETWEEN:0:0:23:59 * * *",
			expectedOrig: "daily between 00:00 and 23:59",
		},
		{
			name:         "daily between 12am and 11:59pm",
			input:        "daily between 12am and 23:59",
			expectedCron: "FUZZY:DAILY_BETWEEN:0:0:23:59 * * *",
			expectedOrig: "daily between 12am and 23:59",
		},
		{
			name:         "daily between 23:00 and 01:00",
			input:        "daily between 23:00 and 01:00",
			expectedCron: "FUZZY:DAILY_BETWEEN:23:0:1:0 * * *",
			expectedOrig: "daily between 23:00 and 01:00",
		},
		{
			name:         "daily between 11pm and 1am",
			input:        "daily between 11pm and 1am",
			expectedCron: "FUZZY:DAILY_BETWEEN:23:0:1:0 * * *",
			expectedOrig: "daily between 11pm and 1am",
		},
		{
			name:         "daily between 7:15 and 16:45",
			input:        "daily between 7:15 and 16:45",
			expectedCron: "FUZZY:DAILY_BETWEEN:7:15:16:45 * * *",
			expectedOrig: "daily between 7:15 and 16:45",
		},
		{
			name:         "daily between 3:30am and 8:30pm",
			input:        "daily between 3:30 and 20:30",
			expectedCron: "FUZZY:DAILY_BETWEEN:3:30:20:30 * * *",
			expectedOrig: "daily between 3:30 and 20:30",
		},
		{
			name:         "daily between noon and 6pm",
			input:        "daily between noon and 6pm",
			expectedCron: "FUZZY:DAILY_BETWEEN:12:0:18:0 * * *",
			expectedOrig: "daily between noon and 6pm",
		},
		{
			name:         "daily between midnight and 6am",
			input:        "daily between midnight and 6am",
			expectedCron: "FUZZY:DAILY_BETWEEN:0:0:6:0 * * *",
			expectedOrig: "daily between midnight and 6am",
		},
		{
			name:         "daily between 6pm and midnight",
			input:        "daily between 6pm and midnight",
			expectedCron: "FUZZY:DAILY_BETWEEN:18:0:0:0 * * *",
			expectedOrig: "daily between 6pm and midnight",
		},
		{
			name:         "daily between 10:00 utc+0 and 14:00 utc+0",
			input:        "daily between 10:00 utc+0 and 14:00 utc+0",
			expectedCron: "FUZZY:DAILY_BETWEEN:10:0:14:0 * * *",
			expectedOrig: "daily between 10:00 utc+0 and 14:00 utc+0",
		},
		{
			name:         "daily between 9am utc-8 and 5pm utc-8",
			input:        "daily between 9am utc-8 and 5pm utc-8",
			expectedCron: "FUZZY:DAILY_BETWEEN:17:0:1:0 * * *",
			expectedOrig: "daily between 9am utc-8 and 5pm utc-8",
		},
		{
			name:         "daily between 8:00 utc+05:30 and 18:00 utc+05:30",
			input:        "daily between 8:00 utc+05:30 and 18:00 utc+05:30",
			expectedCron: "FUZZY:DAILY_BETWEEN:2:30:12:30 * * *",
			expectedOrig: "daily between 8:00 utc+05:30 and 18:00 utc+05:30",
		},

		// Daily between error cases
		{
			name:           "daily between missing and",
			input:          "daily between 9:00 17:00 extra",
			shouldError:    true,
			errorSubstring: "missing 'and' keyword",
		},
		{
			name:           "daily between missing end time",
			input:          "daily between 9:00 and",
			shouldError:    true,
			errorSubstring: "invalid 'between' format",
		},
		{
			name:           "daily between same time",
			input:          "daily between 9:00 and 9:00",
			shouldError:    true,
			errorSubstring: "start and end times cannot be the same",
		},
		{
			name:           "daily between incomplete",
			input:          "daily between 9:00",
			shouldError:    true,
			errorSubstring: "invalid 'between' format",
		},
		{
			name:         "daily between invalid start time",
			input:        "daily between 25:00 and 17:00",
			shouldError:  false, // parseTime returns 0:0 for invalid times
			expectedCron: "FUZZY:DAILY_BETWEEN:0:0:17:0 * * *",
			expectedOrig: "daily between 25:00 and 17:00",
		},
		{
			name:         "daily between invalid end time",
			input:        "daily between 9:00 and 25:00",
			shouldError:  false, // parseTime returns 0:0 for invalid times
			expectedCron: "FUZZY:DAILY_BETWEEN:9:0:0:0 * * *",
			expectedOrig: "daily between 9:00 and 25:00",
		},
		{
			name:           "daily between with only 'and'",
			input:          "daily between and",
			shouldError:    true,
			errorSubstring: "invalid 'between' format",
		},
		{
			name:           "daily between missing both times",
			input:          "daily between and and",
			shouldError:    true,
			errorSubstring: "invalid 'between' format",
		},
		{
			name:           "daily between same time at midnight",
			input:          "daily between midnight and midnight",
			shouldError:    true,
			errorSubstring: "start and end times cannot be the same",
		},
		{
			name:           "daily between same time at noon",
			input:          "daily between noon and noon",
			shouldError:    true,
			errorSubstring: "start and end times cannot be the same",
		},
		{
			name:           "daily between same time with am/pm",
			input:          "daily between 3pm and 15:00",
			shouldError:    true,
			errorSubstring: "start and end times cannot be the same",
		},

		// Hourly schedules
		{
			name:         "hourly",
			input:        "hourly",
			expectedCron: "FUZZY:HOURLY/1 * * *",
			expectedOrig: "hourly",
		},

		// Weekly schedules (fuzzy)
		{
			name:         "weekly fuzzy",
			input:        "weekly",
			expectedCron: "FUZZY:WEEKLY * * *",
			expectedOrig: "weekly",
		},
		{
			name:         "weekly on monday fuzzy",
			input:        "weekly on monday",
			expectedCron: "FUZZY:WEEKLY:1 * * *",
			expectedOrig: "weekly on monday",
		},
		{
			name:         "weekly on sunday fuzzy",
			input:        "weekly on sunday",
			expectedCron: "FUZZY:WEEKLY:0 * * *",
			expectedOrig: "weekly on sunday",
		},
		{
			name:         "weekly on friday fuzzy",
			input:        "weekly on friday",
			expectedCron: "FUZZY:WEEKLY:5 * * *",
			expectedOrig: "weekly on friday",
		},
		{
			name:         "weekly on saturday fuzzy",
			input:        "weekly on saturday",
			expectedCron: "FUZZY:WEEKLY:6 * * *",
			expectedOrig: "weekly on saturday",
		},
		{
			name:         "weekly on tuesday fuzzy",
			input:        "weekly on tuesday",
			expectedCron: "FUZZY:WEEKLY:2 * * *",
			expectedOrig: "weekly on tuesday",
		},

		// Weekly schedules (fixed time) - now rejected
		{
			name:           "weekly on monday at 06:30",
			input:          "weekly on monday at 06:30",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},
		{
			name:           "weekly on friday at 17:00",
			input:          "weekly on friday at 17:00",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},
		{
			name:           "weekly on saturday at midnight",
			input:          "weekly on saturday at midnight",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},
		{
			name:           "daily at 02:00 utc+9",
			input:          "daily at 02:00 utc+9",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 14:00 utc-5",
			input:          "daily at 14:00 utc-5",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 09:30 utc+05:30",
			input:          "daily at 09:30 utc+05:30",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "weekly on monday at 08:00 utc+0",
			input:          "weekly on monday at 08:00 utc+0",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},
		{
			name:           "monthly on 15 at 12:00 utc-8",
			input:          "monthly on 15 at 12:00 utc-8",
			shouldError:    true,
			errorSubstring: "'monthly on <day> at <time>' syntax is not supported",
		},
		{
			name:           "daily at 3pm utc+9",
			input:          "daily at 3pm utc+9",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 9am utc-5",
			input:          "daily at 9am utc-5",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 12pm utc+1",
			input:          "daily at 12pm utc+1",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 12am utc-8",
			input:          "daily at 12am utc-8",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "daily at 11pm utc+05:30",
			input:          "daily at 11pm utc+05:30",
			shouldError:    true,
			errorSubstring: "'daily at <time>' syntax is not supported",
		},
		{
			name:           "weekly on monday at 8am utc+9",
			input:          "weekly on monday at 8am utc+9",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},
		{
			name:           "weekly on friday at 6pm utc-7",
			input:          "weekly on friday at 6pm utc-7",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},

		// Weekly around schedules (fuzzy with target time)
		{
			name:         "weekly on monday around 09:00",
			input:        "weekly on monday around 09:00",
			expectedCron: "FUZZY:WEEKLY_AROUND:1:9:0 * * *",
			expectedOrig: "weekly on monday around 09:00",
		},
		{
			name:         "weekly on friday around 17:00",
			input:        "weekly on friday around 17:00",
			expectedCron: "FUZZY:WEEKLY_AROUND:5:17:0 * * *",
			expectedOrig: "weekly on friday around 17:00",
		},
		{
			name:         "weekly on sunday around midnight",
			input:        "weekly on sunday around midnight",
			expectedCron: "FUZZY:WEEKLY_AROUND:0:0:0 * * *",
			expectedOrig: "weekly on sunday around midnight",
		},
		{
			name:         "weekly on wednesday around noon",
			input:        "weekly on wednesday around noon",
			expectedCron: "FUZZY:WEEKLY_AROUND:3:12:0 * * *",
			expectedOrig: "weekly on wednesday around noon",
		},
		{
			name:         "weekly on thursday around 14:30",
			input:        "weekly on thursday around 14:30",
			expectedCron: "FUZZY:WEEKLY_AROUND:4:14:30 * * *",
			expectedOrig: "weekly on thursday around 14:30",
		},
		{
			name:         "weekly on saturday around 9am",
			input:        "weekly on saturday around 9am",
			expectedCron: "FUZZY:WEEKLY_AROUND:6:9:0 * * *",
			expectedOrig: "weekly on saturday around 9am",
		},
		{
			name:         "weekly on tuesday around 3pm",
			input:        "weekly on tuesday around 3pm",
			expectedCron: "FUZZY:WEEKLY_AROUND:2:15:0 * * *",
			expectedOrig: "weekly on tuesday around 3pm",
		},
		{
			name:         "weekly on monday around 08:00 utc+9",
			input:        "weekly on monday around 08:00 utc+9",
			expectedCron: "FUZZY:WEEKLY_AROUND:1:23:0 * * *",
			expectedOrig: "weekly on monday around 08:00 utc+9",
		},
		{
			name:         "weekly on friday around 5pm utc-5",
			input:        "weekly on friday around 5pm utc-5",
			expectedCron: "FUZZY:WEEKLY_AROUND:5:22:0 * * *",
			expectedOrig: "weekly on friday around 5pm utc-5",
		},
		{
			name:         "weekly on friday around 8 am PT",
			input:        "weekly on friday around 8 am PT",
			expectedCron: "FUZZY:WEEKLY_AROUND:5:16:0 * * *",
			expectedOrig: "weekly on friday around 8 am PT",
		},
		{
			name:           "monthly on 15 at 10am utc+2",
			input:          "monthly on 15 at 10am utc+2",
			shouldError:    true,
			errorSubstring: "'monthly on <day> at <time>' syntax is not supported",
		},
		{
			name:           "monthly on 1 at 7pm utc-3",
			input:          "monthly on 1 at 7pm utc-3",
			shouldError:    true,
			errorSubstring: "'monthly on <day> at <time>' syntax is not supported",
		},
		{
			name:           "weekly on friday at 5pm",
			input:          "weekly on friday at 5pm",
			shouldError:    true,
			errorSubstring: "'weekly on <weekday> at <time>' syntax is not supported",
		},
		{
			name:           "monthly on 15 at 9am",
			input:          "monthly on 15 at 9am",
			shouldError:    true,
			errorSubstring: "'monthly on <day> at <time>' syntax is not supported",
		},

		// Monthly schedules - now rejected
		{
			name:           "monthly on 1st",
			input:          "monthly on 1",
			shouldError:    true,
			errorSubstring: "'monthly on <day>' syntax is not supported",
		},
		{
			name:           "monthly on 15th",
			input:          "monthly on 15",
			shouldError:    true,
			errorSubstring: "'monthly on <day>' syntax is not supported",
		},
		{
			name:           "monthly on 15th at 09:00",
			input:          "monthly on 15 at 09:00",
			shouldError:    true,
			errorSubstring: "'monthly on <day> at <time>' syntax is not supported",
		},
		{
			name:           "monthly on 31st",
			input:          "monthly on 31",
			shouldError:    true,
			errorSubstring: "'monthly on <day>' syntax is not supported",
		},

		// Bi-weekly schedules (fuzzy)
		{
			name:         "bi-weekly fuzzy",
			input:        "bi-weekly",
			expectedCron: "FUZZY:BI_WEEKLY * * *",
			expectedOrig: "bi-weekly",
		},
		{
			name:           "bi-weekly with parameters",
			input:          "bi-weekly on monday",
			shouldError:    true,
			errorSubstring: "bi-weekly schedule does not support additional parameters",
		},

		// Tri-weekly schedules (fuzzy)
		{
			name:         "tri-weekly fuzzy",
			input:        "tri-weekly",
			expectedCron: "FUZZY:TRI_WEEKLY * * *",
			expectedOrig: "tri-weekly",
		},
		{
			name:           "tri-weekly with parameters",
			input:          "tri-weekly on friday",
			shouldError:    true,
			errorSubstring: "tri-weekly schedule does not support additional parameters",
		},

		// Interval schedules
		{
			name:         "every 10 minutes",
			input:        "every 10 minutes",
			expectedCron: "FUZZY:EVERY_MINUTE/10 * * * *",
			expectedOrig: "every 10 minutes",
		},
		{
			name:         "every 5 minutes",
			input:        "every 5 minutes",
			expectedCron: "FUZZY:EVERY_MINUTE/5 * * * *",
			expectedOrig: "every 5 minutes",
		},
		{
			name:         "every 30 minutes",
			input:        "every 30 minutes",
			expectedCron: "FUZZY:EVERY_MINUTE/30 * * * *",
			expectedOrig: "every 30 minutes",
		},
		{
			name:         "every 1 hour",
			input:        "every 1 hour",
			expectedCron: "FUZZY:HOURLY/1 * * *",
			expectedOrig: "every 1 hour",
		},
		{
			name:         "every 2 hours",
			input:        "every 2 hours",
			expectedCron: "FUZZY:HOURLY/2 * * *",
			expectedOrig: "every 2 hours",
		},
		{
			name:         "every 6 hours",
			input:        "every 6 hours",
			expectedCron: "FUZZY:HOURLY/6 * * *",
			expectedOrig: "every 6 hours",
		},
		{
			name:         "every 12 hours",
			input:        "every 12 hours",
			expectedCron: "FUZZY:HOURLY/12 * * *",
			expectedOrig: "every 12 hours",
		},

		// Short duration formats (like stop-after)
		{
			name:         "every 30m",
			input:        "every 30m",
			expectedCron: "FUZZY:EVERY_MINUTE/30 * * * *",
			expectedOrig: "every 30m",
		},
		{
			name:         "every 1h",
			input:        "every 1h",
			expectedCron: "FUZZY:HOURLY/1 * * *",
			expectedOrig: "every 1h",
		},
		{
			name:         "every 2h",
			input:        "every 2h",
			expectedCron: "FUZZY:HOURLY/2 * * *",
			expectedOrig: "every 2h",
		},
		{
			name:         "every 6h",
			input:        "every 6h",
			expectedCron: "FUZZY:HOURLY/6 * * *",
			expectedOrig: "every 6h",
		},
		{
			name:         "every 1d",
			input:        "every 1d",
			expectedCron: "FUZZY:DAILY * * *",
			expectedOrig: "every 1d",
		},
		{
			name:         "every 2d",
			input:        "every 2d",
			expectedCron: "FUZZY:DAILY_INTERVAL/2 * * *",
			expectedOrig: "every 2d",
		},
		{
			name:         "every 1w",
			input:        "every 1w",
			expectedCron: "FUZZY:WEEKLY * * *",
			expectedOrig: "every 1w",
		},
		{
			name:         "every 2w",
			input:        "every 2w",
			expectedCron: "FUZZY:DAILY_INTERVAL/14 * * *",
			expectedOrig: "every 2w",
		},
		{
			name:         "every 1mo",
			input:        "every 1mo",
			expectedCron: "FUZZY:MONTHLY_INTERVAL/1 * * *",
			expectedOrig: "every 1mo",
		},
		{
			name:         "every 2mo",
			input:        "every 2mo",
			expectedCron: "FUZZY:MONTHLY_INTERVAL/2 * * *",
			expectedOrig: "every 2mo",
		},

		// Case insensitivity
		{
			name:         "DAILY uppercase",
			input:        "DAILY",
			expectedCron: "FUZZY:DAILY * * *",
			expectedOrig: "DAILY",
		},
		{
			name:         "Weekly On Monday mixed case",
			input:        "Weekly On Monday",
			expectedCron: "FUZZY:WEEKLY:1 * * *",
			expectedOrig: "Weekly On Monday",
		},

		// Already cron expressions (should pass through)
		{
			name:         "existing cron expression",
			input:        "0 9 * * 1",
			expectedCron: "0 9 * * 1",
			expectedOrig: "",
		},
		{
			name:         "complex cron expression",
			input:        "*/15 * * * *",
			expectedCron: "*/15 * * * *",
			expectedOrig: "",
		},
		{
			name:         "cron with ranges",
			input:        "0 14 * * 1-5",
			expectedCron: "0 14 * * 1-5",
			expectedOrig: "",
		},

		// Error cases
		{
			name:           "empty string",
			input:          "",
			shouldError:    true,
			errorSubstring: "cannot be empty",
		},
		{
			name:           "interval with time conflict",
			input:          "every 10 minutes at 06:00",
			shouldError:    true,
			errorSubstring: "cannot have 'at time'",
		},
		{
			name:           "invalid interval number",
			input:          "every abc minutes",
			shouldError:    true,
			errorSubstring: "invalid interval",
		},
		{
			name:         "every 2 days",
			input:        "every 2 days",
			expectedCron: "FUZZY:DAILY_INTERVAL/2 * * *",
			expectedOrig: "every 2 days",
		},
		{
			name:         "every 3 days",
			input:        "every 3 days",
			expectedCron: "FUZZY:DAILY_INTERVAL/3 * * *",
			expectedOrig: "every 3 days",
		},
		{
			name:         "every 7 days",
			input:        "every 7 days",
			expectedCron: "FUZZY:DAILY_INTERVAL/7 * * *",
			expectedOrig: "every 7 days",
		},
		{
			name:         "every 10 days",
			input:        "every 10 days",
			expectedCron: "FUZZY:DAILY_INTERVAL/10 * * *",
			expectedOrig: "every 10 days",
		},
		{
			name:         "every 14 days",
			input:        "every 14 days",
			expectedCron: "FUZZY:DAILY_INTERVAL/14 * * *",
			expectedOrig: "every 14 days",
		},
		{
			name:         "every 1 day",
			input:        "every 1 day",
			expectedCron: "FUZZY:DAILY * * *",
			expectedOrig: "every 1 day",
		},

		// "every day [at TIME]" — natural-language daily alias
		{
			name:         "every day (fuzzy)",
			input:        "every day",
			expectedCron: "FUZZY:DAILY * * *",
			expectedOrig: "every day",
		},
		{
			name:         "every days (plural, fuzzy)",
			input:        "every days",
			expectedCron: "FUZZY:DAILY * * *",
			expectedOrig: "every days",
		},
		{
			name:         "every day on weekdays",
			input:        "every day on weekdays",
			expectedCron: "FUZZY:DAILY_WEEKDAYS * * *",
			expectedOrig: "every day on weekdays",
		},
		{
			name:         "every day at 9am",
			input:        "every day at 9am",
			expectedCron: "0 9 * * *",
			expectedOrig: "every day at 9am",
		},
		{
			name:         "every day at 09:00",
			input:        "every day at 09:00",
			expectedCron: "0 9 * * *",
			expectedOrig: "every day at 09:00",
		},
		{
			name:         "every day at 14:30",
			input:        "every day at 14:30",
			expectedCron: "30 14 * * *",
			expectedOrig: "every day at 14:30",
		},
		{
			name:         "every day at midnight",
			input:        "every day at midnight",
			expectedCron: "0 0 * * *",
			expectedOrig: "every day at midnight",
		},
		{
			name:         "every day at noon",
			input:        "every day at noon",
			expectedCron: "0 12 * * *",
			expectedOrig: "every day at noon",
		},
		{
			name:         "every day at 6pm",
			input:        "every day at 6pm",
			expectedCron: "0 18 * * *",
			expectedOrig: "every day at 6pm",
		},
		{
			name:         "every day at 9am on weekdays",
			input:        "every day at 9am on weekdays",
			expectedCron: "0 9 * * 1-5",
			expectedOrig: "every day at 9am on weekdays",
		},
		{
			name:           "every day with unrecognised extra token",
			input:          "every day around 9am",
			shouldError:    true,
			errorSubstring: "invalid 'every day' format",
		},
		{
			name:           "weekly without on",
			input:          "weekly monday",
			shouldError:    true,
			errorSubstring: "requires 'on <weekday>'",
		},
		{
			name:           "weekly invalid weekday",
			input:          "weekly on funday",
			shouldError:    true,
			errorSubstring: "invalid weekday",
		},
		{
			name:           "monthly without on",
			input:          "monthly 15",
			shouldError:    true,
			errorSubstring: "requires 'on <day>'",
		},
		{
			name:           "monthly invalid day",
			input:          "monthly on 32",
			shouldError:    true,
			errorSubstring: "invalid day of month",
		},
		{
			name:           "monthly day out of range",
			input:          "monthly on 0",
			shouldError:    true,
			errorSubstring: "invalid day of month",
		},
		{
			name:           "unsupported schedule type mentions hourly",
			input:          "yearly",
			shouldError:    true,
			errorSubstring: "use 'daily', 'hourly', 'weekly', 'bi-weekly', 'tri-weekly', or 'monthly'",
		},
		{
			name:           "negative interval",
			input:          "every -5 minutes",
			shouldError:    true,
			errorSubstring: "invalid interval",
		},
		{
			name:           "zero interval",
			input:          "every 0 minutes",
			shouldError:    true,
			errorSubstring: "invalid interval",
		},
		// Minimum duration validation (5 minutes)
		{
			name:           "interval below minimum - 1m",
			input:          "every 1m",
			shouldError:    true,
			errorSubstring: "minimum schedule interval is 5 minutes",
		},
		{
			name:           "interval below minimum - 2 minutes",
			input:          "every 2 minutes",
			shouldError:    true,
			errorSubstring: "minimum schedule interval is 5 minutes",
		},
		{
			name:           "interval below minimum - 4m",
			input:          "every 4m",
			shouldError:    true,
			errorSubstring: "minimum schedule interval is 5 minutes",
		},
		{
			name:         "interval at minimum - 5m",
			input:        "every 5m",
			expectedCron: "FUZZY:EVERY_MINUTE/5 * * * *",
			expectedOrig: "every 5m",
		},
		{
			name:         "interval at minimum - 5 minutes",
			input:        "every 5 minutes",
			expectedCron: "FUZZY:EVERY_MINUTE/5 * * * *",
			expectedOrig: "every 5 minutes",
		},

		// Weekday suffix tests
		{
			name:         "daily on weekdays",
			input:        "daily on weekdays",
			expectedCron: "FUZZY:DAILY_WEEKDAYS * * *",
			expectedOrig: "daily on weekdays",
		},
		{
			name:         "hourly on weekdays",
			input:        "hourly on weekdays",
			expectedCron: "FUZZY:HOURLY_WEEKDAYS/1 * * *",
			expectedOrig: "hourly on weekdays",
		},
		{
			name:         "every 2h on weekdays",
			input:        "every 2h on weekdays",
			expectedCron: "FUZZY:HOURLY_WEEKDAYS/2 * * *",
			expectedOrig: "every 2h on weekdays",
		},
		{
			name:         "every 2 hours on weekdays",
			input:        "every 2 hours on weekdays",
			expectedCron: "FUZZY:HOURLY_WEEKDAYS/2 * * *",
			expectedOrig: "every 2 hours on weekdays",
		},
		{
			name:         "daily around 9am on weekdays",
			input:        "daily around 9am on weekdays",
			expectedCron: "FUZZY:DAILY_AROUND_WEEKDAYS:9:0 * * *",
			expectedOrig: "daily around 9am on weekdays",
		},
		{
			name:         "daily around 14:00 on weekdays",
			input:        "daily around 14:00 on weekdays",
			expectedCron: "FUZZY:DAILY_AROUND_WEEKDAYS:14:0 * * *",
			expectedOrig: "daily around 14:00 on weekdays",
		},
		{
			name:         "daily between 9:00 and 17:00 on weekdays",
			input:        "daily between 9:00 and 17:00 on weekdays",
			expectedCron: "FUZZY:DAILY_BETWEEN_WEEKDAYS:9:0:17:0 * * *",
			expectedOrig: "daily between 9:00 and 17:00 on weekdays",
		},
		{
			name:         "daily between 9am and 5pm on weekdays",
			input:        "daily between 9am and 5pm on weekdays",
			expectedCron: "FUZZY:DAILY_BETWEEN_WEEKDAYS:9:0:17:0 * * *",
			expectedOrig: "daily between 9am and 5pm on weekdays",
		},
		{
			name:         "daily around 9am utc-5 on weekdays",
			input:        "daily around 9am utc-5 on weekdays",
			expectedCron: "FUZZY:DAILY_AROUND_WEEKDAYS:14:0 * * *",
			expectedOrig: "daily around 9am utc-5 on weekdays",
		},
		{
			name:         "daily between 9am utc-5 and 5pm utc-5 on weekdays",
			input:        "daily between 9am utc-5 and 5pm utc-5 on weekdays",
			expectedCron: "FUZZY:DAILY_BETWEEN_WEEKDAYS:14:0:22:0 * * *",
			expectedOrig: "daily between 9am utc-5 and 5pm utc-5 on weekdays",
		},
		// Error cases for weekdays
		{
			name:           "minute intervals with weekdays not supported",
			input:          "every 10 minutes on weekdays",
			shouldError:    true,
			errorSubstring: "minute intervals with 'on weekdays' are not supported",
		},
		{
			name:           "every 5m on weekdays not supported",
			input:          "every 5m on weekdays",
			shouldError:    true,
			errorSubstring: "minute intervals with 'on weekdays' are not supported",
		},
		// Edge cases
		{
			name:           "empty input",
			input:          "",
			shouldError:    true,
			errorSubstring: "schedule expression cannot be empty",
		},
		{
			name:         "passthrough valid cron expression",
			input:        "*/5 * * * *",
			expectedCron: "*/5 * * * *",
			expectedOrig: "",
		},
		{
			name:         "passthrough cron with whitespace trimmed",
			input:        "  0 9 * * 1  ",
			expectedCron: "0 9 * * 1",
			expectedOrig: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cron, orig, err := ParseSchedule(tt.input)

			if tt.shouldError {
				require.Error(t, err, "ParseSchedule(%q) should return an error", tt.input)
				if tt.errorSubstring != "" {
					require.ErrorContains(t, err, tt.errorSubstring,
						"error for %q should contain %q", tt.input, tt.errorSubstring)
				}
				return
			}

			require.NoError(t, err, "ParseSchedule(%q) should succeed", tt.input)
			assert.Equal(t, tt.expectedCron, cron,
				"ParseSchedule(%q) cron expression mismatch", tt.input)
			assert.Equal(t, tt.expectedOrig, orig,
				"ParseSchedule(%q) original string mismatch", tt.input)
		})
	}
}

// TestErrUnsupportedSyntaxIs verifies that all four "explicitly unsupported
// syntax" branches wrap ErrUnsupportedSyntax so that errors.Is works, and
// that an ordinary parse error (unrecognised keyword) does not.
func TestErrUnsupportedSyntaxIs(t *testing.T) {
	tests := []struct {
		name            string
		input           string
		wantUnsupported bool
	}{
		// daily at <time> — first unsupported-syntax branch
		{name: "daily at time", input: "daily at 2pm", wantUnsupported: true},
		// weekly on <weekday> at <time> — second unsupported-syntax branch
		{name: "weekly on weekday at time", input: "weekly on friday at 5pm", wantUnsupported: true},
		// monthly on <day> — third unsupported-syntax branch
		{name: "monthly on day", input: "monthly on 15", wantUnsupported: true},
		// monthly on <day> at <time> — fourth unsupported-syntax branch
		{name: "monthly on day at time", input: "monthly on 15 at 9am", wantUnsupported: true},
		// ordinary parse error: unrecognised schedule keyword
		{name: "ordinary parse error (yearly)", input: "yearly", wantUnsupported: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ParseSchedule(tt.input)
			require.Error(t, err)
			if tt.wantUnsupported {
				assert.ErrorIs(t, err, ErrUnsupportedSyntax,
					"expected errors.Is(err, ErrUnsupportedSyntax) for input %q; got: %v", tt.input, err)
			} else {
				assert.NotErrorIs(t, err, ErrUnsupportedSyntax,
					"expected errors.Is(err, ErrUnsupportedSyntax)==false for input %q; got: %v", tt.input, err)
			}
		})
	}
}
