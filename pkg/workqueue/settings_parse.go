package workqueue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
)

// dispatchPoolName validates pool names, which name generated wq-<pool>.yml workflows.
var dispatchPoolName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// deadlineDurationPattern matches a positive integer followed by an optional space and unit.
var deadlineDurationPattern = regexp.MustCompile(`^([1-9][0-9]{0,5}) ?(m|minutes?|h|hours?|d|days?|w|weeks?)$`)

// IssuesSettings describes optional Issues projection, not queue authority.
// Nil Settings.Issues means disabled; true or {} uses the default label and title prefix.
type IssuesSettings struct {
	Label             string `json:"label"`
	TitlePrefix       string `json:"title_prefix"`
	OrphanedAfterDays int    `json:"orphaned_after_days"`
}

// defaultIssuesSettings is the Issues projection of `issues: true`, and of project mode when `issues` is omitted.
func defaultIssuesSettings() *IssuesSettings {
	return &IssuesSettings{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30}
}

// DecodeIssues decodes a JSON- or YAML-decoded work_queue.issues value.
func DecodeIssues(raw any) (*IssuesSettings, error) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, settingsError("work_queue.issues", "must be JSON data")
	}
	return parseIssuesSettings(data)
}

// MaxBackoff bounds the producer backoff size and step.
const MaxBackoff = 4096

// BackoffConfig is the compiled GH_AW_WORK_QUEUE_BACKOFF of a scheduled producer.
type BackoffConfig struct {
	Size      int      `json:"size"`
	Step      int      `json:"step,omitempty"`
	Schedules []string `json:"schedules"`
}

func parseIssuesSettings(data []byte) (*IssuesSettings, error) {
	switch string(bytes.TrimSpace(data)) {
	case "false":
		return nil, nil
	case "true":
		return defaultIssuesSettings(), nil
	}
	fields, err := settingsObject(data, "work_queue.issues", []string{"label", "title_prefix", "orphaned_after_days"})
	if err != nil {
		return nil, fmt.Errorf("work_queue.issues: use true, false, or an object with optional literal label, title_prefix, and orphaned_after_days: %w", err)
	}
	issues := defaultIssuesSettings()
	if data, exists := fields["label"]; exists {
		var label string
		if json.Unmarshal(data, &label) != nil || strings.TrimSpace(label) == "" || len(label) > 33 ||
			strings.Contains(label, "${{") || strings.IndexFunc(label, unicode.IsControl) >= 0 {
			return nil, settingsError("work_queue.issues.label", "must be a nonblank literal of at most 33 UTF-8 bytes without control characters or expressions")
		}
		issues.Label = label
	}
	if data, exists := fields["title_prefix"]; exists {
		var prefix string
		if json.Unmarshal(data, &prefix) != nil || strings.TrimSpace(prefix) == "" || len(prefix) > 80 ||
			strings.Contains(prefix, "${{") || strings.IndexFunc(prefix, unicode.IsControl) >= 0 {
			return nil, settingsError("work_queue.issues.title_prefix", "must be a nonblank literal of at most 80 UTF-8 bytes without control characters or expressions")
		}
		issues.TitlePrefix = prefix
	}
	if data, exists := fields["orphaned_after_days"]; exists {
		days, err := settingsInteger(data, "work_queue.issues.orphaned_after_days", 3650)
		if err != nil {
			return nil, err
		}
		issues.OrphanedAfterDays = days
	}
	return issues, nil
}

func decodeSettingsScalars(fields map[string]json.RawMessage, settings *Settings) error {
	for _, field := range []string{"concurrency", "pending_limit"} {
		if value, ok := fields[field]; ok {
			target := &settings.Concurrency
			if field == "pending_limit" {
				target = &settings.PendingLimit
			}
			number, err := settingsInteger(value, "work_queue."+field, 4096)
			if err != nil {
				return err
			}
			*target = number
		}
	}
	return nil
}

func parseSettingsPools(data []byte, settings Settings) (map[string]PoolSettings, error) {
	values, err := settingsObject(data, "work_queue.pools", nil)
	if err != nil {
		return nil, err
	}
	if len(values) > 64 {
		return nil, settingsError("work_queue.pools", "must contain at most 64 scheduling pools")
	}
	pools := map[string]PoolSettings{}
	names := map[string]string{"default": "default"} // The implicit pool also generates a workflow.
	for _, name := range sliceutil.SortedKeys(values) {
		property := "work_queue.pools." + name
		if !dispatchPoolName.MatchString(name) {
			return nil, settingsError(property, "pool name must start with an ASCII letter or digit and contain 1..64 ASCII letters, digits, '_' or '-' because it names the generated wq-<pool>.yml dispatcher workflow")
		}
		folded := strings.ToLower(name)
		if existing, ok := names[folded]; ok && existing != name {
			return nil, settingsError(property, fmt.Sprintf("pool name collides with %q because dispatcher workflow file names are case-insensitive", existing))
		}
		names[folded] = name
		pool, err := parsePoolSettings(values[name], property, PoolSettings{
			Concurrency: settings.Concurrency, Retry: settings.Retry, Frequency: DefaultFrequency, Mode: settings.Mode, MaxCount: settings.MaxCount,
		}, settings)
		if err != nil {
			return nil, err
		}
		pools[name] = pool
	}
	return pools, nil
}

func parsePoolSettings(data []byte, property string, defaults PoolSettings, settings Settings) (PoolSettings, error) {
	fields, err := settingsObject(data, property, []string{"concurrency", "retry", "frequency", "mode", "deadline", "max_count"})
	if err != nil {
		return PoolSettings{}, err
	}
	if raw, ok := fields["mode"]; ok {
		if defaults.Mode, err = parseSettingsMode(raw, property+".mode"); err != nil {
			return PoolSettings{}, err
		}
	}
	if raw, ok := fields["concurrency"]; ok {
		if defaults.Concurrency, err = settingsInteger(raw, property+".concurrency", 4096); err != nil {
			return PoolSettings{}, err
		}
	}
	if raw, ok := fields["retry"]; ok {
		defaults.Retry, err = parseSettingsRetry(raw, property+".retry", defaults.Retry)
		if err != nil {
			return PoolSettings{}, err
		}
	}
	if raw, ok := fields["frequency"]; ok {
		var frequency string
		if json.Unmarshal(raw, &frequency) != nil {
			return PoolSettings{}, settingsError(property+".frequency", `must be a schedule expression such as "every 10m", "hourly", "daily around 9:00", or a cron expression`)
		}
		defaults.Frequency, err = parser.NormalizeScheduleExpression(frequency)
		if err != nil {
			return PoolSettings{}, settingsError(property+".frequency", err.Error())
		}
	}
	var explicitDeadline *int
	if raw, ok := fields["deadline"]; ok {
		minutes, err := parseSettingsDeadline(raw, property+".deadline")
		if err != nil {
			return PoolSettings{}, err
		}
		explicitDeadline = &minutes
	}
	if raw, ok := fields["max_count"]; ok {
		if defaults.MaxCount, err = parseSettingsMaxCount(raw, property+".max_count"); err != nil {
			return PoolSettings{}, err
		}
	}
	if defaults.MaxCount != 0 && defaults.MaxCount <= defaults.Concurrency {
		return PoolSettings{}, maxCountConcurrencyError(property+".max_count", defaults.Concurrency)
	}
	defaults.Deadline = resolvePoolDeadline(settings, defaults.Frequency, explicitDeadline)
	return defaults, nil
}

// parseSettingsMode accepts only the tracker modes "issue" and "project".
func parseSettingsMode(raw json.RawMessage, property string) (string, error) {
	var mode string
	if json.Unmarshal(raw, &mode) != nil || mode != ModeIssue && mode != ModeProject {
		return "", settingsError(property, `must be "issue" or "project"`)
	}
	return mode, nil
}

// maxCountConcurrencyError rejects a max_count that claimed Work alone can reach:
// at or below concurrency, every tick of a saturated pool would cancel all its available Work.
func maxCountConcurrencyError(property string, concurrency int) error {
	return settingsError(property, fmt.Sprintf("must be false or greater than the pool's concurrency (%d) because claimed Work counts toward it", concurrency))
}

// parseSettingsDeadline parses false (no deadline, 0) or a duration string in 1..DeadlineMinutesMax minutes.
func parseSettingsDeadline(raw json.RawMessage, property string) (int, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("false")) {
		return 0, nil
	}
	var text string
	if json.Unmarshal(trimmed, &text) != nil {
		return 0, settingsError(property, `must be false or a duration such as "3 days", "12h" or "2 weeks", at most 365 days`)
	}
	match := deadlineDurationPattern.FindStringSubmatch(text)
	if match == nil {
		return 0, settingsError(property, `must be false or a duration such as "3 days", "12h" or "2 weeks", at most 365 days`)
	}
	count, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, settingsError(property, `must be false or a duration such as "3 days", "12h" or "2 weeks", at most 365 days`)
	}
	var multiplier int
	switch match[2] {
	case "m", "minute", "minutes":
		multiplier = 1
	case "h", "hour", "hours":
		multiplier = 60
	case "d", "day", "days":
		multiplier = 1440
	case "w", "week", "weeks":
		multiplier = 10080
	default:
		return 0, settingsError(property, `must be false or a duration such as "3 days", "12h" or "2 weeks", at most 365 days`)
	}
	if count > deadlineMinutesMax/multiplier {
		return 0, settingsError(property, `must be false or a duration such as "3 days", "12h" or "2 weeks", at most 365 days`)
	}
	minutes := count * multiplier
	return minutes, nil
}

// parseSettingsMaxCount parses false (no limit, 0) or an integer in 1..maxPendingWork.
func parseSettingsMaxCount(raw json.RawMessage, property string) (int, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("false")) {
		return 0, nil
	}
	var count int
	if json.Unmarshal(raw, &count) != nil || count < 1 || count > maxPendingWork {
		return 0, settingsError(property, fmt.Sprintf("must be false or an integer in 1..%d", maxPendingWork))
	}
	return count, nil
}

// resolvePoolDeadline selects the pool's Work deadline in minutes (0 = none):
// pool override -> repository default (including explicit false) -> 3 days for daily frequency -> none.
func resolvePoolDeadline(settings Settings, frequency string, explicit *int) int {
	if explicit != nil {
		return *explicit
	}
	if settings.deadlineSet || settings.Deadline != 0 {
		return settings.Deadline
	}
	cron, _, err := parser.ParseSchedule(frequency)
	if err == nil && parser.IsDailySchedule(cron) {
		return dailyDeadlineMinutes
	}
	return 0
}
