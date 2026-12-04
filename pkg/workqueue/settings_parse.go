package workqueue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/parser"
)

// dispatchPoolName validates pool names before '-' becomes '_' in generated job IDs.
var dispatchPoolName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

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
	names := map[string]string{"default": "default"} // The implicit pool also generates a job.
	for _, name := range sortedSettingsKeys(values) {
		property := "work_queue.pools." + name
		if !dispatchPoolName.MatchString(name) {
			return nil, settingsError(property, "pool name must start with an ASCII letter or digit and contain 1..64 ASCII letters, digits, '_' or '-' because it names the generated dispatcher job")
		}
		folded := strings.ToLower(strings.ReplaceAll(name, "-", "_"))
		if existing, ok := names[folded]; ok && existing != name {
			return nil, settingsError(property, fmt.Sprintf("pool name collides with %q because dispatcher job IDs are case-insensitive and replace '-' with '_'", existing))
		}
		names[folded] = name
		pool, err := parsePoolSettings(values[name], property, PoolSettings{
			Concurrency: settings.Concurrency, Retry: settings.Retry, Frequency: DefaultFrequency, Mode: settings.Mode,
		})
		if err != nil {
			return nil, err
		}
		pools[name] = pool
	}
	return pools, nil
}

func parsePoolSettings(data []byte, property string, defaults PoolSettings) (PoolSettings, error) {
	fields, err := settingsObject(data, property, []string{"concurrency", "per_account_limit", "retry", "frequency", "mode"})
	if err != nil {
		return PoolSettings{}, err
	}
	if raw, ok := fields["mode"]; ok {
		if defaults.Mode, err = parseSettingsMode(raw, property+".mode"); err != nil {
			return PoolSettings{}, err
		}
	}
	for _, field := range []string{"concurrency", "per_account_limit"} {
		if raw, ok := fields[field]; ok {
			target := &defaults.Concurrency
			if field == "per_account_limit" {
				target = &defaults.PerAccountLimit
			}
			value, err := settingsInteger(raw, property+"."+field, 4096)
			if err != nil {
				return PoolSettings{}, err
			}
			*target = value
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
