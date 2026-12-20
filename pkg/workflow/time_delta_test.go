//go:build !integration

package workflow

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTimeDelta(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expected    *TimeDelta
		expectError bool
		errorMsg    string
	}{
		// Valid cases
		{
			name:     "hours only",
			input:    "+25h",
			expected: &TimeDelta{Hours: 25},
		},
		{
			name:     "days only",
			input:    "+3d",
			expected: &TimeDelta{Days: 3},
		},
		{
			name:     "minutes only",
			input:    "+30m",
			expected: &TimeDelta{Minutes: 30},
		},
		{
			name:     "days and hours",
			input:    "+1d12h",
			expected: &TimeDelta{Days: 1, Hours: 12},
		},
		{
			name:     "all units",
			input:    "+2d5h30m",
			expected: &TimeDelta{Days: 2, Hours: 5, Minutes: 30},
		},
		{
			name:     "different order",
			input:    "+5h2d30m",
			expected: &TimeDelta{Days: 2, Hours: 5, Minutes: 30},
		},
		{
			name:     "single digit",
			input:    "+1d",
			expected: &TimeDelta{Days: 1},
		},
		{
			name:     "large numbers",
			input:    "+100h",
			expected: &TimeDelta{Hours: 100},
		},
		{
			name:     "zero values allowed in middle",
			input:    "+0d5h",
			expected: &TimeDelta{Days: 0, Hours: 5},
		},

		// Error cases
		{
			name:        "empty string",
			input:       "",
			expectError: true,
			errorMsg:    "empty time delta",
		},
		{
			name:        "no plus prefix",
			input:       "25h",
			expectError: true,
			errorMsg:    "time delta must start with '+'",
		},
		{
			name:        "only plus",
			input:       "+",
			expectError: true,
			errorMsg:    "empty time delta after '+'",
		},
		{
			name:        "no units",
			input:       "+25",
			expectError: true,
			errorMsg:    "invalid time delta format",
		},
		{
			name:        "invalid unit",
			input:       "+25x",
			expectError: true,
			errorMsg:    "invalid time delta format",
		},
		{
			name:        "duplicate units",
			input:       "+25h5h",
			expectError: true,
			errorMsg:    "duplicate unit 'h'",
		},
		{
			name:        "invalid characters",
			input:       "+25h5x",
			expectError: true,
			errorMsg:    "invalid time delta format",
		},
		{
			name:        "negative numbers not allowed",
			input:       "+-5h",
			expectError: true,
			errorMsg:    "invalid time delta format",
		},
		{
			name:        "too many days",
			input:       "+400d",
			expectError: true,
			errorMsg:    "time delta too large: 400 days exceeds maximum",
		},
		{
			name:        "too many hours",
			input:       "+9000h",
			expectError: true,
			errorMsg:    "time delta too large: 9000 hours exceeds maximum",
		},
		{
			name:        "extra characters",
			input:       "+5h extra",
			expectError: true,
			errorMsg:    "Extra characters detected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseTimeDelta(tt.input)

			if tt.expectError {
				require.Error(t, err, "parseTimeDelta(%q) should return an error", tt.input)
				if tt.errorMsg != "" {
					require.ErrorContains(t, err, tt.errorMsg, "parseTimeDelta(%q) error message mismatch", tt.input)
				}
			} else {
				require.NoError(t, err, "parseTimeDelta(%q) unexpected error", tt.input)
				require.NotNil(t, result, "parseTimeDelta(%q) returned nil result", tt.input)
				assert.Equal(t, tt.expected, result, "parseTimeDelta(%q) result mismatch", tt.input)
			}
		})
	}
}

func TestTimeDeltaString(t *testing.T) {
	tests := []struct {
		name     string
		delta    *TimeDelta
		expected string
	}{
		{
			name:     "hours only",
			delta:    &TimeDelta{Hours: 25},
			expected: "+25h",
		},
		{
			name:     "days only",
			delta:    &TimeDelta{Days: 3},
			expected: "+3d",
		},
		{
			name:     "minutes only",
			delta:    &TimeDelta{Minutes: 30},
			expected: "+30m",
		},
		{
			name:     "all units",
			delta:    &TimeDelta{Days: 2, Hours: 5, Minutes: 30},
			expected: "+2d5h30m",
		},
		{
			name:     "zero values",
			delta:    &TimeDelta{Days: 0, Hours: 0, Minutes: 0},
			expected: "0m",
		},
		{
			name:     "some zero values",
			delta:    &TimeDelta{Days: 1, Hours: 0, Minutes: 30},
			expected: "+1d30m",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.delta.String()
			assert.Equal(t, tt.expected, result, "TimeDelta.String() mismatch for delta %+v", tt.delta)
		})
	}
}

func TestIsRelativeDate(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "negative delta",
			input:    "-1d",
			expected: true,
		},
		{
			name:     "positive delta",
			input:    "+3d",
			expected: true,
		},
		{
			name:     "absolute date",
			input:    "2024-01-01",
			expected: false,
		},
		{
			name:     "empty string",
			input:    "",
			expected: false,
		},
		{
			name:     "just minus",
			input:    "-",
			expected: true,
		},
		{
			name:     "just plus",
			input:    "+",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isRelativeDate(tt.input)
			assert.Equal(t, tt.expected, result, "isRelativeDate(%q) mismatch", tt.input)
		})
	}
}

func TestParseRelativeDate(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		expectDelta   bool
		expectNeg     bool
		expectedDelta *TimeDelta
		expectError   bool
		errorMsg      string
	}{
		{
			name:          "negative 1 day",
			input:         "-1d",
			expectDelta:   true,
			expectNeg:     true,
			expectedDelta: &TimeDelta{Days: 1},
		},
		{
			name:          "negative 1 week",
			input:         "-1w",
			expectDelta:   true,
			expectNeg:     true,
			expectedDelta: &TimeDelta{Weeks: 1},
		},
		{
			name:          "negative 1 month",
			input:         "-1mo",
			expectDelta:   true,
			expectNeg:     true,
			expectedDelta: &TimeDelta{Months: 1},
		},
		{
			name:          "positive 3 days",
			input:         "+3d",
			expectDelta:   true,
			expectNeg:     false,
			expectedDelta: &TimeDelta{Days: 3},
		},
		{
			name:          "complex negative delta",
			input:         "-1mo2w3d",
			expectDelta:   true,
			expectNeg:     true,
			expectedDelta: &TimeDelta{Months: 1, Weeks: 2, Days: 3},
		},
		{
			name:        "absolute date",
			input:       "2024-01-01",
			expectDelta: false,
			expectNeg:   false,
		},
		{
			name:        "empty string",
			input:       "",
			expectError: true,
			errorMsg:    "empty date string",
		},
		{
			name:        "invalid negative format",
			input:       "-invalid",
			expectError: true,
			errorMsg:    "invalid time delta format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			delta, isNeg, err := parseRelativeDate(tt.input)

			if tt.expectError {
				require.Error(t, err, "parseRelativeDate(%q) should return an error", tt.input)
				if tt.errorMsg != "" {
					require.ErrorContains(t, err, tt.errorMsg, "parseRelativeDate(%q) error message mismatch", tt.input)
				}
				return
			}

			require.NoError(t, err, "parseRelativeDate(%q) unexpected error", tt.input)

			if !tt.expectDelta {
				assert.Nil(t, delta, "parseRelativeDate(%q) expected no delta but got one", tt.input)
				return
			}

			require.NotNil(t, delta, "parseRelativeDate(%q) expected delta but got nil", tt.input)
			assert.Equal(t, tt.expectNeg, isNeg, "parseRelativeDate(%q) isNegative mismatch", tt.input)
			assert.Equal(t, tt.expectedDelta, delta, "parseRelativeDate(%q) delta mismatch", tt.input)
		})
	}
}

func TestResolveRelativeDate(t *testing.T) {
	baseTime := time.Date(2024, 8, 15, 12, 0, 0, 0, time.UTC) // Thursday, August 15, 2024 12:00:00 UTC

	tests := []struct {
		name        string
		input       string
		baseTime    time.Time
		expected    string
		expectError bool
		errorMsg    string
	}{
		{
			name:     "empty string",
			input:    "",
			baseTime: baseTime,
			expected: "",
		},
		{
			name:     "absolute date unchanged",
			input:    "2024-01-01",
			baseTime: baseTime,
			expected: "2024-01-01",
		},
		{
			name:     "negative 1 day (returns timestamp)",
			input:    "-1d",
			baseTime: baseTime,
			expected: "2024-08-14T12:00:00Z", // Full timestamp now
		},
		{
			name:     "negative 1 week (returns timestamp)",
			input:    "-1w",
			baseTime: baseTime,
			expected: "2024-08-08T12:00:00Z", // Full timestamp now
		},
		{
			name:     "negative 1 month (returns timestamp)",
			input:    "-1mo",
			baseTime: baseTime,
			expected: "2024-07-15T12:00:00Z", // Full timestamp now
		},
		{
			name:     "positive 3 days (returns timestamp)",
			input:    "+3d",
			baseTime: baseTime,
			expected: "2024-08-18T12:00:00Z", // Full timestamp now
		},
		{
			name:     "complex negative delta (returns timestamp)",
			input:    "-1mo2w3d",
			baseTime: baseTime,
			expected: "2024-06-28T12:00:00Z", // Full timestamp now
		},
		{
			name:     "negative 24 hours (returns timestamp)",
			input:    "-24h",
			baseTime: baseTime,
			expected: "2024-08-14T12:00:00Z",
		},
		{
			name:     "negative 2 hours (returns timestamp)",
			input:    "-2h",
			baseTime: baseTime,
			expected: "2024-08-15T10:00:00Z",
		},
		{
			name:     "negative 1 day 12 hours (returns timestamp)",
			input:    "-1d12h",
			baseTime: baseTime,
			expected: "2024-08-14T00:00:00Z",
		},
		{
			name:     "negative 30 minutes (returns timestamp)",
			input:    "-30m",
			baseTime: baseTime,
			expected: "2024-08-15T11:30:00Z",
		},
		{
			name:     "complex with hours (returns timestamp)",
			input:    "-2w3d5h",
			baseTime: baseTime,
			expected: "2024-07-29T07:00:00Z",
		},
		{
			name:     "edge case: late evening -24h",
			input:    "-24h",
			baseTime: time.Date(2024, 8, 15, 23, 45, 0, 0, time.UTC),
			expected: "2024-08-14T23:45:00Z",
		},
		{
			name:     "edge case: early morning -24h",
			input:    "-24h",
			baseTime: time.Date(2024, 8, 15, 0, 15, 0, 0, time.UTC),
			expected: "2024-08-14T00:15:00Z",
		},
		{
			name:        "invalid relative format",
			input:       "-invalid",
			baseTime:    baseTime,
			expectError: true,
			errorMsg:    "invalid time delta format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ResolveRelativeDate(tt.input, tt.baseTime)

			if tt.expectError {
				require.Error(t, err, "ResolveRelativeDate(%q) should return an error", tt.input)
				if tt.errorMsg != "" {
					require.ErrorContains(t, err, tt.errorMsg, "ResolveRelativeDate(%q) error message mismatch", tt.input)
				}
				return
			}

			require.NoError(t, err, "ResolveRelativeDate(%q) unexpected error", tt.input)
			assert.Equal(t, tt.expected, result, "ResolveRelativeDate(%q) result mismatch", tt.input)
		})
	}
}
