package workflow

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
)

var timeDeltaLog = logger.New("workflow:time_delta")

// Pre-compiled regex for time delta parsing.
var timeDeltaPattern = regexp.MustCompile(`(\d+)(mo|w|d|h|m)`)

// TimeDelta represents a time duration that can be added to a base time
type TimeDelta struct {
	Hours   int
	Days    int
	Minutes int
	Weeks   int
	Months  int
}

// parseTimeDelta parses a relative time delta string like "+25h", "+3d", "+1w", "+1mo", "+1d12h30m", etc.
// Supported formats:
// - +25h (25 hours)
// - +3d (3 days)
// - +1w (1 week)
// - +1mo (1 month)
// - +30m (30 minutes)
// - +1d12h (1 day and 12 hours)
// - +2d5h30m (2 days, 5 hours, 30 minutes)
// - +1mo2w3d (1 month, 2 weeks, 3 days)
func parseTimeDelta(deltaStr string) (*TimeDelta, error) {
	timeDeltaLog.Printf("Parsing time delta: input=%s", deltaStr)

	if deltaStr == "" {
		return nil, errors.New("empty time delta")
	}

	// Must start with '+'
	if !strings.HasPrefix(deltaStr, "+") {
		timeDeltaLog.Printf("Time delta validation failed: missing '+' prefix")
		return nil, fmt.Errorf("time delta must start with '+', got: %s. Example: +3d", deltaStr)
	}

	// Remove the '+' prefix
	deltaStr = deltaStr[1:]

	if deltaStr == "" {
		return nil, errors.New("empty time delta after '+'")
	}

	// Parse components using regex
	// Pattern matches: number followed by mo/w/d/h/m (months, weeks, days, hours, minutes)
	matches := timeDeltaPattern.FindAllStringSubmatch(deltaStr, -1)

	if len(matches) == 0 {
		return nil, fmt.Errorf("invalid time delta format: +%s. Expected format like +25h, +3d, +1w, +1mo, +1d12h30m. Example: +1d12h30m", deltaStr)
	}

	// Check that all characters are consumed by matches
	consumed := 0
	for _, match := range matches {
		consumed += len(match[0])
	}
	if consumed != len(deltaStr) {
		return nil, fmt.Errorf("invalid time delta format: +%s. Extra characters detected. Example: +2w3d", deltaStr)
	}

	delta := &TimeDelta{}
	seenUnits := make(map[string]struct {
	})

	for _, match := range matches {
		if len(match) != 3 {
			continue
		}

		valueStr := match[1]
		unit := match[2]

		// Check for duplicate units
		if setutil.Contains(seenUnits, unit) {
			return nil, fmt.Errorf("duplicate unit '%s' in time delta: +%s", unit, deltaStr)
		}
		seenUnits[unit] = struct {
		}{}

		value, err := strconv.Atoi(valueStr)
		if err != nil {
			return nil, fmt.Errorf("invalid number '%s' in time delta: +%s. Example: +3d", valueStr, deltaStr)
		}

		if value < 0 {
			return nil, fmt.Errorf("negative values not allowed in time delta: +%s", deltaStr)
		}

		switch unit {
		case "mo":
			delta.Months = value
		case "w":
			delta.Weeks = value
		case "d":
			delta.Days = value
		case "h":
			delta.Hours = value
		case "m":
			delta.Minutes = value
		default:
			return nil, fmt.Errorf("unsupported time unit '%s' in time delta: +%s. Example: +2w (supported units: mo, w, d, h, m)", unit, deltaStr)
		}
	}

	// Validate reasonable limits
	if delta.Months > MaxTimeDeltaMonths {
		return nil, fmt.Errorf("time delta too large: %d months exceeds maximum of %d months", delta.Months, MaxTimeDeltaMonths)
	}
	if delta.Weeks > MaxTimeDeltaWeeks {
		return nil, fmt.Errorf("time delta too large: %d weeks exceeds maximum of %d weeks", delta.Weeks, MaxTimeDeltaWeeks)
	}
	if delta.Days > MaxTimeDeltaDays {
		return nil, fmt.Errorf("time delta too large: %d days exceeds maximum of %d days", delta.Days, MaxTimeDeltaDays)
	}
	if delta.Hours > MaxTimeDeltaHours {
		return nil, fmt.Errorf("time delta too large: %d hours exceeds maximum of %d hours", delta.Hours, MaxTimeDeltaHours)
	}
	if delta.Minutes > MaxTimeDeltaMinutes {
		return nil, fmt.Errorf("time delta too large: %d minutes exceeds maximum of %d minutes", delta.Minutes, MaxTimeDeltaMinutes)
	}

	timeDeltaLog.Printf("Parsed time delta successfully: %s", delta.String())
	return delta, nil
}

// String returns a human-readable representation of the TimeDelta
func (td *TimeDelta) String() string {
	var parts []string
	if td.Months > 0 {
		parts = append(parts, fmt.Sprintf("%dmo", td.Months))
	}
	if td.Weeks > 0 {
		parts = append(parts, fmt.Sprintf("%dw", td.Weeks))
	}
	if td.Days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", td.Days))
	}
	if td.Hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", td.Hours))
	}
	if td.Minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dm", td.Minutes))
	}
	if len(parts) == 0 {
		return "0m"
	}
	return "+" + strings.Join(parts, "")
}

// isRelativeDate checks if a date string is a relative time delta (starts with + or -)
func isRelativeDate(dateStr string) bool {
	return strings.HasPrefix(dateStr, "+") || strings.HasPrefix(dateStr, "-")
}

// parseRelativeDate parses a relative date string like "-1d", "-1w", "-1mo", "+3d", etc.
// Supports both positive (+) and negative (-) deltas for log filtering use cases.
// Supported formats:
// - -1d (1 day ago)
// - -1w (1 week ago)
// - -1mo (1 month ago)
// - +3d (3 days from now)
// - -2w3d (2 weeks and 3 days ago)
func parseRelativeDate(dateStr string) (*TimeDelta, bool, error) {
	if dateStr == "" {
		return nil, false, errors.New("empty date string")
	}

	// Check if it's a relative date
	if !isRelativeDate(dateStr) {
		return nil, false, nil // Not a relative date, caller should handle as absolute
	}

	// Determine if it's negative (going backwards in time)
	isNegative := strings.HasPrefix(dateStr, "-")

	// Convert to positive format for parsing with existing parseTimeDelta
	var deltaStr string
	if isNegative {
		deltaStr = "+" + dateStr[1:] // Replace - with +
	} else {
		deltaStr = dateStr // Already has +
	}

	// Parse using existing function
	delta, err := parseTimeDelta(deltaStr)
	if err != nil {
		return nil, false, err
	}

	return delta, isNegative, nil
}

// ResolveRelativeDate resolves a relative date string to an absolute timestamp
// suitable for use with GitHub CLI.
// If the date string is not relative, it returns the original string.
//
// Returns a full ISO 8601 timestamp (YYYY-MM-DDTHH:MM:SSZ) for precise filtering.
func ResolveRelativeDate(dateStr string, baseTime time.Time) (string, error) {
	if dateStr == "" {
		return "", nil
	}

	// Check if it's a relative date
	delta, isNegative, err := parseRelativeDate(dateStr)
	if err != nil {
		return "", err
	}
	if delta == nil {
		// Not a relative date, return as-is
		return dateStr, nil
	}

	// Calculate the absolute time using precise calculation
	// Always use AddDate for months, weeks, and days for maximum precision
	absoluteTime := baseTime.UTC()
	if isNegative {
		absoluteTime = absoluteTime.AddDate(0, -delta.Months, -delta.Weeks*7-delta.Days)
		absoluteTime = absoluteTime.Add(-time.Duration(delta.Hours)*time.Hour - time.Duration(delta.Minutes)*time.Minute)
	} else {
		absoluteTime = absoluteTime.AddDate(0, delta.Months, delta.Weeks*7+delta.Days)
		absoluteTime = absoluteTime.Add(time.Duration(delta.Hours)*time.Hour + time.Duration(delta.Minutes)*time.Minute)
	}

	// Return full ISO 8601 timestamp for precise filtering
	return absoluteTime.Format(time.RFC3339), nil
}

// Time delta validation limits
//
// Policy: Maximum stop-after time is 1 year to prevent scheduling too far in the future.
// These constants define the maximum allowed values for each time unit when parsing
// time deltas in workflow schedules. The limits ensure workflows don't schedule actions
// unreasonably far into the future, which could indicate configuration errors or create
// operational challenges.
//
// All limits are equivalent to approximately 1 year:
//   - 12 months = 1 year (exact)
//   - 52 weeks = 364 days ≈ 1 year
//   - 365 days = 1 year (non-leap year)
//   - 8760 hours = 365 days * 24 hours
//   - 525600 minutes = 365 days * 24 hours * 60 minutes
const (
	// MaxTimeDeltaMonths is the maximum allowed months in a time delta (1 year)
	MaxTimeDeltaMonths = 12

	// MaxTimeDeltaWeeks is the maximum allowed weeks in a time delta (approximately 1 year)
	MaxTimeDeltaWeeks = 52

	// MaxTimeDeltaDays is the maximum allowed days in a time delta (1 year, non-leap)
	MaxTimeDeltaDays = 365

	// MaxTimeDeltaHours is the maximum allowed hours in a time delta (365 days * 24 hours)
	MaxTimeDeltaHours = 8760

	// MaxTimeDeltaMinutes is the maximum allowed minutes in a time delta (365 days * 24 hours * 60 minutes)
	MaxTimeDeltaMinutes = 525600
)
