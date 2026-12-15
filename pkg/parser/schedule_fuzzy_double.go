package parser

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var scheduleFuzzyDoubleLog = logger.New("parser:schedule_fuzzy_double")

// ErrScheduleNotDoublable: twice the interval exceeds 12 months.
var ErrScheduleNotDoublable = errors.New("schedule interval cannot be doubled")

// Minute and hour intervals the schedule syntax expresses below one day.
var (
	doubleMinuteIntervals = []int{5, 6, 10, 12, 15, 20, 30}
	doubleHourIntervals   = []int{1, 2, 3, 4, 6, 8, 12}
)

// maxDoubleDayInterval is the longest day interval: a day-of-month step beyond 31
// matches only day 1, so longer intervals become month intervals.
const maxDoubleDayInterval = 31

// DoubleSchedule returns the fuzzy schedule with twice the interval of fuzzyCron, or the
// smallest interval the schedule syntax expresses above that. Time-of-day, weekday and
// window hints are dropped: the result is always a plain interval schedule.
func DoubleSchedule(fuzzyCron string) (string, error) {
	minutes, months, err := fuzzyScheduleInterval(fuzzyCron)
	if err != nil {
		return "", err
	}
	if months == 0 {
		target := 2 * minutes
		for _, m := range doubleMinuteIntervals {
			if m >= target {
				return fmt.Sprintf("FUZZY:EVERY_MINUTE/%d * * * *", m), nil
			}
		}
		for _, h := range doubleHourIntervals {
			if h*60 >= target {
				return formatHourlyIntervalCron(h, false), nil
			}
		}
		if days := (target + 1439) / 1440; days <= maxDoubleDayInterval {
			return formatDailyIntervalCron(days), nil
		}
		months = (target + 43199) / 43200
	} else {
		months *= 2
	}
	if months > 12 {
		scheduleFuzzyDoubleLog.Printf("Schedule %s doubles to %d months, beyond 12", fuzzyCron, months)
		return "", fmt.Errorf("%w: %s", ErrScheduleNotDoublable, fuzzyCron)
	}
	return formatMonthlyIntervalCron(months), nil
}

// IsDailySchedule reports whether cron (a fuzzy schedule or 5-field cron expression)
// fires on a daily cadence.
func IsDailySchedule(cron string) bool {
	if IsFuzzyCron(cron) {
		fields := strings.Fields(cron)
		if len(fields) > 0 && strings.Contains(fields[0], "WEEKDAYS") {
			return false
		}
		minutes, months, err := fuzzyScheduleInterval(cron)
		return err == nil && months == 0 && minutes == 1440
	}
	return IsDailyCron(cron)
}

// fuzzyScheduleInterval returns the interval of a fuzzy schedule: minutes, or months for
// FUZZY:MONTHLY_INTERVAL (exactly one is non-zero).
func fuzzyScheduleInterval(fuzzyCron string) (minutes, months int, err error) {
	fields := strings.Fields(fuzzyCron)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "FUZZY:") {
		return 0, 0, fmt.Errorf("not a fuzzy schedule: %s", fuzzyCron)
	}
	token := strings.TrimPrefix(fields[0], "FUZZY:")
	count := func(prefix string) (int, error) {
		n, err := strconv.Atoi(strings.TrimPrefix(token, prefix))
		if err != nil || n < 1 {
			return 0, fmt.Errorf("invalid fuzzy schedule: %s", fuzzyCron)
		}
		return n, nil
	}
	switch {
	case strings.HasPrefix(token, "EVERY_MINUTE/"):
		n, err := count("EVERY_MINUTE/")
		return n, 0, err
	case strings.HasPrefix(token, "HOURLY_WEEKDAYS/"):
		n, err := count("HOURLY_WEEKDAYS/")
		return n * 60, 0, err
	case strings.HasPrefix(token, "HOURLY/"):
		n, err := count("HOURLY/")
		return n * 60, 0, err
	case strings.HasPrefix(token, "DAILY_INTERVAL/"):
		n, err := count("DAILY_INTERVAL/")
		return n * 1440, 0, err
	case strings.HasPrefix(token, "MONTHLY_INTERVAL/"):
		n, err := count("MONTHLY_INTERVAL/")
		return 0, n, err
	case strings.HasPrefix(token, "DAILY"):
		return 1440, 0, nil
	case token == "BI_WEEKLY":
		return 20160, 0, nil
	case token == "TRI_WEEKLY":
		return 30240, 0, nil
	case token == "WEEKLY":
		return 10080, 0, nil
	}
	for _, prefix := range []string{"WEEKLY:", "WEEKLY_AROUND:", "WEEKLY_MORNING:"} {
		if days, ok := strings.CutPrefix(token, prefix); ok {
			days, _, _ = strings.Cut(days, ":")
			return 10080 / (strings.Count(days, ",") + 1), 0, nil
		}
	}
	return 0, 0, fmt.Errorf("unsupported fuzzy schedule type: %s", fuzzyCron)
}
