package workflow

import (
	"fmt"
	"strconv"
	"time"

	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

// NormalizeUTCOffset validates and normalizes a numeric UTC offset.
func NormalizeUTCOffset(raw string) (string, error) { return repoconfig.NormalizeUTCOffset(raw) }

// ParseUTCOffsetLocation converts a numeric UTC offset to a fixed time.Location.
func ParseUTCOffsetLocation(raw string) (*time.Location, error) {
	normalized, err := NormalizeUTCOffset(raw)
	if err != nil {
		return nil, err
	}

	hours, err := strconv.Atoi(normalized[1:3])
	if err != nil {
		return nil, fmt.Errorf("normalized UTC offset %q could not be parsed. Expected normalized format ±HH:MM. Example: +00:00. Underlying error: %w", normalized, err)
	}
	minutes, err := strconv.Atoi(normalized[4:6])
	if err != nil {
		return nil, fmt.Errorf("normalized UTC offset %q could not be parsed. Expected normalized format ±HH:MM. Example: -08:00. Underlying error: %w", normalized, err)
	}
	offsetSeconds := hours*60*60 + minutes*60
	if normalized[0] == '-' {
		offsetSeconds = -offsetSeconds
	}

	return time.FixedZone("UTC"+normalized, offsetSeconds), nil
}
