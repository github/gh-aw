package workflow

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/stringutil"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
)

var stopAfterLog = logger.New("workflow:stop_after")

// parseOnStopAfterValue extracts and validates the "stop-after" key from an on: map.
// This is the single source of truth for reading on.stop-after so that the typed
// FrontmatterConfig.OnStopAfter field (populated in ParseFrontmatterConfig) and
// extractStopAfterFromOn never diverge on how the raw key is interpreted.
// Accepts either a literal string (relative delta or absolute timestamp) or a
// GitHub Actions expression (e.g. "${{ inputs.stop-after }}"), which is passed
// through verbatim for evaluation at workflow runtime.
func parseOnStopAfterValue(onMap map[string]any) (string, error) {
	if onMap == nil {
		return "", nil
	}
	stopAfter, exists := onMap["stop-after"]
	if !exists {
		return "", nil
	}
	str, ok := stopAfter.(string)
	if !ok {
		return "", fmt.Errorf("stop-after value must be a string, got %T. Example: stop-after: \"+1d\"", stopAfter)
	}
	return str, nil
}

// extractStopAfterFromOn extracts the stop-after value from the on: section
func (c *Compiler) extractStopAfterFromOn(frontmatter map[string]any, workflowData ...*WorkflowData) (string, error) {
	// Prefer the typed field populated by ParseFrontmatterConfig when available, so
	// production code has a single source of truth instead of reparsing the raw map.
	// ParseFrontmatterConfig silently leaves OnStopAfter empty on a parse error (e.g. a
	// non-string value), so fall back to re-parsing the raw on: map in that edge case to
	// surface the original compile error instead of silently treating it as unset.
	if len(workflowData) > 0 && workflowData[0] != nil && workflowData[0].ParsedFrontmatter != nil {
		pf := workflowData[0].ParsedFrontmatter
		if pf.OnStopAfter != "" {
			return pf.OnStopAfter, nil
		}
		return parseOnStopAfterValue(pf.On)
	}

	// Fallback: no typed ParsedFrontmatter available, so parse the raw frontmatter map.
	onSection, exists := frontmatter["on"]

	if !exists {
		return "", nil
	}

	// Handle different formats of the on: section
	switch on := onSection.(type) {
	case string:
		// Simple string format like "on: push" - no stop-after possible
		return "", nil
	case map[string]any:
		// Complex object format - look for stop-after via the shared typed-field parser
		return parseOnStopAfterValue(on)
	default:
		return "", errors.New("invalid on: section format. Expected a string or an object of triggers. Example:\non:\n  issues:\n    types: [opened]")
	}
}

// logStopAfterExpressionPassthrough logs (and, in verbose mode, prints) that a
// GitHub Actions expression stop-after value is being passed through verbatim
// rather than resolved at compile time.
func (c *Compiler) logStopAfterExpressionPassthrough(stopTime string) {
	stopAfterLog.Printf("Stop-after value is a GitHub Actions expression, passing through verbatim: %s", stopTime)
	if c.verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Stop-after is a GitHub Actions expression, resolved at runtime: "+stopTime))
	}
}

// processStopAfterConfiguration extracts and processes stop-after configuration from frontmatter
func (c *Compiler) processStopAfterConfiguration(frontmatter map[string]any, workflowData *WorkflowData, markdownPath string) error {
	stopAfterLog.Printf("Processing stop-after configuration for workflow: %s", markdownPath)
	// Extract stop-after from the on: section
	stopAfter, err := c.extractStopAfterFromOn(frontmatter, workflowData)
	if err != nil {
		return err
	}
	workflowData.StopTime = stopAfter

	// GitHub Actions expressions (e.g. "${{ inputs.stop-after }}") are resolved at
	// workflow runtime, not at compile time, so pass them through verbatim without
	// attempting to parse them as a relative delta or absolute timestamp.
	if isExpression(workflowData.StopTime) {
		c.logStopAfterExpressionPassthrough(workflowData.StopTime)
		return nil
	}

	if workflowData.StopTime == "" {
		return nil
	}
	return c.resolveAndApplyStopTime(workflowData, markdownPath, stopAfter)
}

// resolveAndApplyStopTime resolves a relative or absolute stop-after value to an
// absolute timestamp, preserving an existing lock file's stop time across
// recompilations unless the refresh flag is set.
func (c *Compiler) resolveAndApplyStopTime(workflowData *WorkflowData, markdownPath string, originalStopTime string) error {
	stopAfterLog.Printf("Stop-after value specified: %s", workflowData.StopTime)
	// Check if there's already a lock file with a stop time (recompilation case)
	lockFile := stringutil.MarkdownToLockFile(markdownPath)
	existingStopTime := ExtractStopTimeFromLockFile(lockFile)

	// If refresh flag is set, always regenerate the stop time
	if c.refreshStopTime {
		stopAfterLog.Print("Refresh flag set, regenerating stop time")
		resolvedStopTime, err := resolveStopTime(workflowData.StopTime, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("invalid stop-after format, expected a relative delta such as \"+25h\" or an absolute timestamp such as \"2025-01-15 14:30:00\": %w", err)
		}
		workflowData.StopTime = resolvedStopTime
		stopAfterLog.Printf("Resolved stop time from %s to %s", originalStopTime, resolvedStopTime)

		if c.verbose && isRelativeStopTime(originalStopTime) {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Refreshed relative stop-after to: "+resolvedStopTime))
		} else if c.verbose && originalStopTime != resolvedStopTime {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Refreshed absolute stop-after from '%s' to: %s", originalStopTime, resolvedStopTime)))
		}
		return nil
	}

	if existingStopTime != "" {
		// Preserve existing stop time during recompilation (default behavior)
		stopAfterLog.Printf("Preserving existing stop time from lock file: %s", existingStopTime)
		workflowData.StopTime = existingStopTime
		if c.verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Preserving existing stop time from lock file: "+existingStopTime))
		}
		return nil
	}

	// First compilation or no existing stop time, generate new one
	stopAfterLog.Print("First compilation, generating new stop time")
	resolvedStopTime, err := resolveStopTime(workflowData.StopTime, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("invalid stop-after format, expected a relative delta such as \"+25h\" or an absolute timestamp such as \"2025-01-15 14:30:00\": %w", err)
	}
	workflowData.StopTime = resolvedStopTime

	if c.verbose && isRelativeStopTime(originalStopTime) {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Resolved relative stop-after to: "+resolvedStopTime))
	} else if c.verbose && originalStopTime != resolvedStopTime {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Parsed absolute stop-after from '%s' to: %s", originalStopTime, resolvedStopTime)))
	}
	return nil
}

// resolveStopTime resolves a stop-time value to an absolute timestamp
// If the stop-time is relative (starts with '+'), it calculates the absolute time
// from the compilation time. Otherwise, it parses the absolute time using various formats.
func resolveStopTime(stopTime string, compilationTime time.Time) (string, error) {
	if stopTime == "" {
		return "", nil
	}

	if isRelativeStopTime(stopTime) {
		// Parse the relative time delta (minutes not allowed for stop-after)
		delta, err := parseTimeDeltaForStopAfter(stopTime)
		if err != nil {
			return "", err
		}

		// Calculate absolute time in UTC using precise calculation
		// Always use AddDate for months, weeks, and days for maximum precision
		absoluteTime := compilationTime.UTC()
		absoluteTime = absoluteTime.AddDate(0, delta.Months, delta.Weeks*7+delta.Days)
		absoluteTime = absoluteTime.Add(time.Duration(delta.Hours)*time.Hour + time.Duration(delta.Minutes)*time.Minute)

		// Format in the expected format: "YYYY-MM-DD HH:MM:SS"
		return absoluteTime.Format("2006-01-02 15:04:05"), nil
	}

	// Parse absolute date-time with flexible format support
	return parseAbsoluteDateTime(stopTime)
}

// ExtractStopTimeFromLockFile extracts the STOP_TIME value from a compiled workflow lock file
func ExtractStopTimeFromLockFile(lockFilePath string) string {
	content, err := os.ReadFile(lockFilePath)
	if err != nil {
		return ""
	}

	contentStr := string(content)

	// Try to extract from metadata first
	metadata, isLegacy, err := ExtractMetadataFromLockFile(contentStr)

	// If metadata extraction failed with an error (malformed JSON), log warning but don't fall back
	// This is different from no metadata (which is intentional for legacy files)
	if err != nil {
		stopAfterLog.Printf("Warning: Failed to parse metadata from %s: %v. Falling back to legacy extraction.", lockFilePath, err)
		// Malformed metadata - fall through to legacy extraction as a safety measure
		// but this indicates a potential issue with the lock file
	} else if metadata != nil && metadata.StopTime != "" {
		// Successfully extracted stop time from metadata
		stopAfterLog.Printf("Extracted stop time from metadata: %s", metadata.StopTime)
		return metadata.StopTime
	}

	// Validate lock file schema compatibility before parsing
	// Non-critical operation - continue even if validation fails
	if err := ValidateLockSchemaCompatibility(contentStr, lockFilePath); err != nil {
		stopAfterLog.Printf("Warning: Lock file schema validation failed for %s: %v", lockFilePath, err)
		// Continue anyway for legacy compatibility
	}

	// Legacy fallback: Look for GH_AW_STOP_TIME in the workflow body
	// Use legacy method if: no metadata, legacy format, metadata exists but stop_time is empty, or metadata was malformed
	if err != nil || metadata == nil || isLegacy || metadata.StopTime == "" {
		lines := strings.SplitSeq(contentStr, "\n")
		for line := range lines {
			// Look for GH_AW_STOP_TIME: YYYY-MM-DD HH:MM:SS
			// This is in the env section of the stop time check job
			if strings.Contains(line, "GH_AW_STOP_TIME:") {
				prefix := "GH_AW_STOP_TIME:"
				if _, after, ok := strings.Cut(line, prefix); ok {
					extracted := strings.TrimSpace(after)
					// Strip surrounding quotes added by newer compiler versions
					extracted = strings.Trim(extracted, "\"")
					return extracted
				}
			}
		}
	}
	return ""
}
