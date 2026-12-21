package repoconfig

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var utcOffsetLog = logger.New("workflow:utc_offset")

var utcOffsetPattern = regexp.MustCompile(`^([+-])(\d{2}):(\d{2})$`)

func utcOffsetFormatError(value string) error {
	return fmt.Errorf("must be a numeric UTC offset like +00:00 or -08:00, got %q. Expected format ±HH:MM in the range -14:00 to +14:00. Example: utc: \"-08:00\"", value)
}

// NormalizeUTCOffset validates and normalizes a numeric UTC offset.
func NormalizeUTCOffset(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	matches := utcOffsetPattern.FindStringSubmatch(trimmed)
	if matches == nil {
		utcOffsetLog.Printf("UTC offset %q does not match expected +HH:MM/-HH:MM format", trimmed)
		return "", utcOffsetFormatError(trimmed)
	}

	hours, err := strconv.Atoi(matches[2])
	if err != nil {
		return "", utcOffsetFormatError(trimmed)
	}
	minutes, err := strconv.Atoi(matches[3])
	if err != nil {
		return "", utcOffsetFormatError(trimmed)
	}
	if hours > 14 || minutes > 59 || (hours == 14 && minutes != 0) {
		utcOffsetLog.Printf("UTC offset %q out of range (hours=%d, minutes=%d)", trimmed, hours, minutes)
		return "", utcOffsetFormatError(trimmed)
	}

	normalized := fmt.Sprintf("%s%02d:%02d", matches[1], hours, minutes)
	utcOffsetLog.Printf("Normalized UTC offset %q to %q", trimmed, normalized)
	return normalized, nil
}
