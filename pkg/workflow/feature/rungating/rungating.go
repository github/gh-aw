// Package rungating owns decoding, resolution, validation, and dry-run behavior
// for trigger-level run gates configured under on.stop-after, on.cooldown,
// on.manual-approval, and on.admission.
package rungating

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

const (
	minimumCooldown = 5 * time.Minute

	// Maximum relative stop-after deltas (approximately 1 year).
	maxStopAfterMonths = 12
	maxStopAfterWeeks  = 52
	maxStopAfterDays   = 365
	maxStopAfterHours  = 8760
)

var (
	stopAfterDeltaPattern = regexp.MustCompile(`(\d+)(mo|w|d|h|m)`)
	ordinalPattern        = regexp.MustCompile(`\b(\d+)(st|nd|rd|th)\b`)
)

// Config holds decoded run-gating settings from a workflow's on: section.
// Its zero value means no run gates are configured.
type Config struct {
	StopAfter         string
	StopAfterDeclared bool
	Cooldown          time.Duration
	ManualApproval    string
	Admission         bool
}

// NeedsLockStopTime reports whether resolving this config's stop-after value
// may reuse an existing lock file stop time when refresh is not requested.
func (c Config) NeedsLockStopTime() bool {
	return c.StopAfter != "" && !isExpression(c.StopAfter)
}

// ResolveOptions supplies compiler-owned inputs needed to resolve run-gating
// settings without performing file I/O inside the slice.
type ResolveOptions struct {
	Now                   time.Time
	ExistingLockStopTime  string
	RefreshStopTime       bool
	RepoAdmissionOverride *bool
}

// Resolved holds resolved run-gating settings stored on WorkflowData.
// Its zero value means no run gates are configured.
type Resolved struct {
	StopTime                       string
	StopAfterDeclared              bool
	AuthoredRelativeStopAfter      bool
	Cooldown                       time.Duration
	ManualApproval                 string
	Admission                      bool
	AdmissionBudgetOutputsDisabled bool
}

// HasStopTime reports whether an effective stop-time check is active.
func (r Resolved) HasStopTime() bool {
	return r.StopTime != ""
}

// HasCooldown reports whether a workflow cooldown check is active.
func (r Resolved) HasCooldown() bool {
	return r.Cooldown > 0
}

// CooldownSeconds returns the configured cooldown rounded up to whole seconds,
// or 0 when no cooldown is configured.
func (r Resolved) CooldownSeconds() int64 {
	if r.Cooldown <= 0 {
		return 0
	}
	return int64((r.Cooldown + time.Second - time.Nanosecond) / time.Second)
}

// HasManualApproval reports whether a manual-approval environment gate is configured.
func (r Resolved) HasManualApproval() bool {
	return r.ManualApproval != ""
}

// AdmissionBudgetOutputsEnabled reports whether downstream agent, detection,
// and evals jobs should receive admission budget output environment variables.
func (r Resolved) AdmissionBudgetOutputsEnabled() bool {
	return r.Admission && !r.AdmissionBudgetOutputsDisabled
}

// DryRun returns a copy of r with admission budget outputs disabled while
// keeping Admission enabled so activation and conclusion still record
// admission metadata in dry-run workflows.
func (r Resolved) DryRun() Resolved {
	if r.Admission {
		r.AdmissionBudgetOutputsDisabled = true
	}
	return r
}

// Decode decodes on.stop-after, on.cooldown, on.manual-approval, and
// on.admission from a workflow's on: section. Nil, string, and list trigger
// forms have no run-gating keys and return the zero Config.
func Decode(on any) (Config, error) {
	switch onVal := on.(type) {
	case nil, string, []any, []string:
		return Config{}, nil
	case map[string]any:
		return decodeOnMap(onVal)
	default:
		return Config{}, fmt.Errorf("invalid on: section format, got %T. Expected string or object. Example: on: push or on:\n  push:\n    branches: [main]", on)
	}
}

func decodeOnMap(onMap map[string]any) (Config, error) {
	var cfg Config
	var err error

	if raw, exists := onMap["stop-after"]; exists {
		str, ok := raw.(string)
		if !ok {
			return Config{}, fmt.Errorf("stop-after value must be a string, got %T. Example: stop-after: \"+1d\"", raw)
		}
		cfg.StopAfter = str
		cfg.StopAfterDeclared = true
	}

	if raw, exists := onMap["cooldown"]; exists {
		cfg.Cooldown, err = decodeCooldown(raw)
		if err != nil {
			return Config{}, err
		}
	}

	if raw, exists := onMap["manual-approval"]; exists {
		str, ok := raw.(string)
		if !ok {
			return Config{}, fmt.Errorf("manual-approval value must be a string, got %T. Example: manual-approval: \"production\"", raw)
		}
		cfg.ManualApproval = str
	}

	if raw, exists := onMap["admission"]; exists {
		enabled, ok := raw.(bool)
		if !ok {
			return Config{}, fmt.Errorf("on.admission must be a boolean, got %T", raw)
		}
		cfg.Admission = enabled
	}

	return cfg, nil
}

// Resolve applies compilation-time stop-after resolution (honoring lock-file
// preservation and refresh) and repository-level aw.json admission precedence.
// It returns the resolved settings and an optional informational message about
// stop-after resolution for verbose compiler output.
func Resolve(cfg Config, opts ResolveOptions) (Resolved, string, error) {
	stopTime, authoredRelative, infoMsg, err := resolveStopAfter(cfg.StopAfter, opts)
	if err != nil {
		return Resolved{}, "", err
	}
	admission := cfg.Admission
	if opts.RepoAdmissionOverride != nil {
		admission = *opts.RepoAdmissionOverride
	}
	return Resolved{
		StopTime:                  stopTime,
		StopAfterDeclared:         cfg.StopAfterDeclared,
		AuthoredRelativeStopAfter: authoredRelative,
		Cooldown:                  cfg.Cooldown,
		ManualApproval:            cfg.ManualApproval,
		Admission:                 admission,
	}, infoMsg, nil
}

func resolveStopAfter(raw string, opts ResolveOptions) (stopTime string, authoredRelative bool, infoMsg string, err error) {
	if raw == "" {
		return "", false, "", nil
	}
	if isExpression(raw) {
		return raw, false, "Stop-after is a GitHub Actions expression, resolved at runtime: " + raw, nil
	}

	authoredRelative = strings.HasPrefix(raw, "+")
	if !opts.RefreshStopTime && opts.ExistingLockStopTime != "" {
		return opts.ExistingLockStopTime, authoredRelative, "Preserving existing stop time from lock file: " + opts.ExistingLockStopTime, nil
	}

	var resolved string
	if authoredRelative {
		delta, parseErr := parseStopAfterDelta(raw)
		if parseErr != nil {
			return "", false, "", fmt.Errorf("invalid stop-after format, expected a relative delta such as \"+25h\" or an absolute timestamp such as \"2025-01-15 14:30:00\": %w", parseErr)
		}
		resolved = applyStopAfterDelta(delta, opts.Now)
	} else {
		var parseErr error
		resolved, parseErr = parseAbsoluteDateTime(raw)
		if parseErr != nil {
			return "", false, "", fmt.Errorf("invalid stop-after format, expected a relative delta such as \"+25h\" or an absolute timestamp such as \"2025-01-15 14:30:00\": %w", parseErr)
		}
	}
	return resolved, authoredRelative, formatStopAfterInfo(raw, resolved, authoredRelative, opts.RefreshStopTime), nil
}

func formatStopAfterInfo(original, resolved string, isRelative, refreshed bool) string {
	if refreshed {
		if isRelative {
			return "Refreshed relative stop-after to: " + resolved
		}
		if original != resolved {
			return fmt.Sprintf("Refreshed absolute stop-after from '%s' to: %s", original, resolved)
		}
		return ""
	}
	if isRelative {
		return "Resolved relative stop-after to: " + resolved
	}
	if original != resolved {
		return fmt.Sprintf("Parsed absolute stop-after from '%s' to: %s", original, resolved)
	}
	return ""
}

type stopAfterDelta struct {
	months int
	weeks  int
	days   int
	hours  int
}

func applyStopAfterDelta(delta *stopAfterDelta, compilationTime time.Time) string {
	absoluteTime := compilationTime.UTC()
	absoluteTime = absoluteTime.AddDate(0, delta.months, delta.weeks*7+delta.days)
	absoluteTime = absoluteTime.Add(time.Duration(delta.hours) * time.Hour)
	return absoluteTime.Format("2006-01-02 15:04:05")
}

func decodeCooldown(raw any) (time.Duration, error) {
	str, ok := raw.(string)
	if !ok {
		return 0, fmt.Errorf("on.cooldown: expected a duration string, got %T", raw)
	}
	if strings.Contains(str, "${{") {
		return 0, errors.New("on.cooldown: GitHub Actions expressions are not supported")
	}
	duration, err := time.ParseDuration(str)
	if err != nil {
		return 0, fmt.Errorf("on.cooldown: invalid duration %q; use Go duration syntax such as \"5m\", \"1h\", or \"1h30m\"", str)
	}
	if duration < minimumCooldown {
		return 0, fmt.Errorf("on.cooldown: duration %q must be at least %s", str, minimumCooldown)
	}
	return duration, nil
}

func isExpression(source string) bool {
	spans, err := actionslanguageservice.ExtractExpressions(source)
	return err == nil && len(spans) == 1 && spans[0].Start == 0 && spans[0].End == len(source)
}

func parseStopAfterDelta(deltaStr string) (*stopAfterDelta, error) {
	if deltaStr == "" {
		return nil, errors.New("empty time delta")
	}
	if !strings.HasPrefix(deltaStr, "+") {
		return nil, fmt.Errorf("time delta must start with '+', got: %s. Example: +3d", deltaStr)
	}

	body := deltaStr[1:]
	if body == "" {
		return nil, errors.New("empty time delta after '+'")
	}

	matches := stopAfterDeltaPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("invalid time delta format: +%s. Expected format like +25h, +3d, +1w, +1mo, +1d12h30m. Example: +1d12h30m", body)
	}

	consumed := 0
	for _, match := range matches {
		consumed += len(match[0])
	}
	if consumed != len(body) {
		return nil, fmt.Errorf("invalid time delta format: +%s. Extra characters detected. Example: +2w3d", body)
	}

	delta := &stopAfterDelta{}
	seenUnits := make(map[string]struct{})
	for _, match := range matches {
		if len(match) != 3 {
			continue
		}
		valueStr, unit := match[1], match[2]
		if setutil.Contains(seenUnits, unit) {
			return nil, fmt.Errorf("duplicate unit '%s' in time delta: +%s", unit, body)
		}
		seenUnits[unit] = struct{}{}

		value, err := strconv.Atoi(valueStr)
		if err != nil {
			return nil, fmt.Errorf("invalid number '%s' in time delta: +%s. Example: +3d", valueStr, body)
		}
		if value < 0 {
			return nil, fmt.Errorf("negative values not allowed in time delta: +%s", body)
		}

		switch unit {
		case "mo":
			delta.months = value
		case "w":
			delta.weeks = value
		case "d":
			delta.days = value
		case "h":
			delta.hours = value
		case "m":
			return nil, fmt.Errorf("minute unit 'm' is not allowed for stop-after. Minimum unit is hours 'h'. Use +%dh instead of +%dm. Example: +90m -> +2h", (value+59)/60, value)
		default:
			return nil, fmt.Errorf("unsupported time unit '%s' in time delta: +%s. Example: +2w (supported units: mo, w, d, h, m)", unit, body)
		}
	}

	if delta.months > maxStopAfterMonths {
		return nil, fmt.Errorf("time delta too large: %d months exceeds maximum of %d months", delta.months, maxStopAfterMonths)
	}
	if delta.weeks > maxStopAfterWeeks {
		return nil, fmt.Errorf("time delta too large: %d weeks exceeds maximum of %d weeks", delta.weeks, maxStopAfterWeeks)
	}
	if delta.days > maxStopAfterDays {
		return nil, fmt.Errorf("time delta too large: %d days exceeds maximum of %d days", delta.days, maxStopAfterDays)
	}
	if delta.hours > maxStopAfterHours {
		return nil, fmt.Errorf("time delta too large: %d hours exceeds maximum of %d hours", delta.hours, maxStopAfterHours)
	}
	return delta, nil
}

func parseAbsoluteDateTime(dateTimeStr string) (string, error) {
	formats := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04:05Z",
		"2006-01-02 15:04",
		"2006-01-02",
		"01/02/2006 15:04:05",
		"01/02/2006 15:04",
		"01/02/2006",
		"02/01/2006 15:04:05",
		"02/01/2006 15:04",
		"02/01/2006",
		"January 2, 2006 15:04:05",
		"January 2, 2006 15:04",
		"January 2, 2006",
		"Jan 2, 2006 15:04:05",
		"Jan 2, 2006 15:04",
		"Jan 2, 2006",
		"2 January 2006 15:04:05",
		"2 January 2006 15:04",
		"2 January 2006",
		"2 Jan 2006 15:04:05",
		"2 Jan 2006 15:04",
		"2 Jan 2006",
		"January 2 2006 15:04:05",
		"January 2 2006 15:04",
		"January 2 2006",
		"Jan 2 2006 15:04:05",
		"Jan 2 2006 15:04",
		"Jan 2 2006",
		time.RFC3339,
		time.RFC822,
		time.RFC850,
		time.RFC1123,
	}

	dateTimeStr = strings.TrimSpace(dateTimeStr)
	dateTimeStr = ordinalPattern.ReplaceAllString(dateTimeStr, "$1")

	for _, format := range formats {
		if parsed, err := time.Parse(format, dateTimeStr); err == nil {
			return parsed.UTC().Format("2006-01-02 15:04:05"), nil
		}
	}

	normalizedStr := strings.TrimSpace(strings.ReplaceAll(dateTimeStr, "  ", " "))
	for _, format := range formats {
		if parsed, err := time.Parse(format, normalizedStr); err == nil {
			return parsed.UTC().Format("2006-01-02 15:04:05"), nil
		}
	}

	return "", fmt.Errorf("unable to parse date-time: %s. Supported formats include: YYYY-MM-DD HH:MM:SS, MM/DD/YYYY, January 2 2006, 1st June 2025, etc. Example: 2026-07-01 14:30:00", dateTimeStr)
}
