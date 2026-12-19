// This file provides focused MCP mount syntax validation helpers.
//
// # MCP Mount Validation
//
// validateMCPMountsSyntax() validates mount strings for containerized stdio MCP
// servers. Required format (MCP Gateway v0.1.5+):
//
//	source:destination:mode
//
// where mode is either "ro" or "rw".

package mcpconfig

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var mcpMountValidationLog = logger.New("workflow:mcp_mount_validation")

// validateMCPMountsSyntax validates that mount strings in a custom MCP server config
// follow the correct syntax required by MCP Gateway v0.1.5+.
// Expected format: "source:destination:mode" where mode is either "ro" or "rw".
// Empty source and destination paths are rejected because MCP Gateway requires both.
func validateMCPMountsSyntax(toolName string, mountsRaw any) error {
	mounts, ok := MapToolConfig{"mounts": mountsRaw}.GetStringArray("mounts")
	if !ok {
		mcpMountValidationLog.Printf("Invalid mounts type for tool %q: expected array, got %T", toolName, mountsRaw)
		return fmt.Errorf("tool '%s' mcp configuration 'mounts' must be an array of strings.\n\nExample:\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    mounts:\n      - \"/host/path:/container/path:ro\"\n\nSee: %s", toolName, toolName, constants.DocsToolsURL)
	}

	mcpMountValidationLog.Printf("Validating %d mount(s) for tool %q", len(mounts), toolName)
	for i, mount := range mounts {
		parts, kind := parseMountEntry(mount)
		switch kind {
		case mountValidationOK:
			continue
		case mountValidationFormatError:
			mcpMountValidationLog.Printf("Mount[%d] format error for tool %q: %q", i, toolName, mount)
			return fmt.Errorf("tool '%s' mcp configuration mounts[%d] must follow 'source:destination:mode' format, got: %q.\n\nExample:\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    mounts:\n      - \"/host/path:/container/path:ro\"\n\nSee: %s", toolName, i, mount, toolName, constants.DocsToolsURL)
		case mountValidationModeError:
			mcpMountValidationLog.Printf("Mount[%d] invalid mode for tool %q: got %q", i, toolName, parts.mode)
			return fmt.Errorf("tool '%s' mcp configuration mounts[%d] mode must be 'ro' or 'rw', got: %q.\n\nExample:\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    mounts:\n      - \"/host/path:/container/path:ro\"  # read-only\n      - \"/host/path:/container/path:rw\"  # read-write\n\nSee: %s", toolName, i, parts.mode, toolName, constants.DocsToolsURL)
		case mountValidationEmptySource:
			mcpMountValidationLog.Printf("Mount[%d] has empty source for tool %q: %q", i, toolName, mount)
			return fmt.Errorf("tool '%s' mcp configuration mounts[%d] source path cannot be empty, got: %q.\n\nExample:\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    mounts:\n      - \"/host/path:/container/path:ro\"\n\nSee: %s", toolName, i, mount, toolName, constants.DocsToolsURL)
		case mountValidationEmptyDestination:
			mcpMountValidationLog.Printf("Mount[%d] has empty destination for tool %q: %q", i, toolName, mount)
			return fmt.Errorf("tool '%s' mcp configuration mounts[%d] destination path cannot be empty, got: %q.\n\nExample:\ntools:\n  %s:\n    container: \"my-registry/my-tool\"\n    mounts:\n      - \"/host/path:/container/path:ro\"\n\nSee: %s", toolName, i, mount, toolName, constants.DocsToolsURL)
		default:
			return fmt.Errorf("internal error: unsupported mount validation kind %d for tool %q mount %q", kind, toolName, mount)
		}
	}
	return nil
}

// validateMountStringFormat parses a mount string and validates its basic format.
// Expected format: "source:destination:mode" where mode is "ro" or "rw".
// Returns (source, dest, mode, nil) on success, or ("", "", "", error) on failure.
// The error message describes which aspect of the format is invalid.
// Callers are responsible for wrapping the error with context-appropriate error types.
func validateMountStringFormat(mount string) (source, dest, mode string, err error) {
	parts := strings.Split(mount, ":")
	if len(parts) != 3 {
		mcpMountValidationLog.Printf("Invalid mount format: %q (expected 3 colon-separated parts, got %d)", mount, len(parts))
		return "", "", "", errors.New("must follow 'source:destination:mode' format with exactly 3 colon-separated parts. Expected three colon-separated values: source, destination, and mode. Example: /host/path:/container/path:ro")
	}
	mode = parts[2]
	if mode != "ro" && mode != "rw" {
		mcpMountValidationLog.Printf("Invalid mount mode: %q in %q (must be 'ro' or 'rw')", mode, mount)
		return parts[0], parts[1], parts[2], fmt.Errorf("mode must be 'ro' or 'rw', got %q. Expected one of: ro, rw. Example: /host/path:/container/path:ro", mode)
	}
	mcpMountValidationLog.Printf("Valid mount: source=%s, dest=%s, mode=%s", parts[0], parts[1], mode)
	return parts[0], parts[1], parts[2], nil
}

// mountValidationKind classifies the result of parsing and validating a mount entry.
// Callers use it to translate shared parsing results into context-specific errors
// without re-implementing format, mode, and empty-path branching.
type mountValidationKind int

const (
	// mountValidationOK indicates the mount parsed successfully and both paths are non-empty.
	mountValidationOK mountValidationKind = iota
	// mountValidationFormatError indicates the mount did not have exactly three colon-separated parts.
	mountValidationFormatError
	// mountValidationModeError indicates the mount mode was present but not one of "ro" or "rw".
	mountValidationModeError
	// mountValidationEmptySource indicates the mount source path was empty after successful parsing.
	mountValidationEmptySource
	// mountValidationEmptyDestination indicates the mount destination path was empty after successful parsing.
	mountValidationEmptyDestination
)

// mountParts contains the parsed components of a mount string.
// Fields may still be populated when validation fails after parsing, such as for
// invalid modes or empty source/destination paths.
type mountParts struct {
	source string
	dest   string
	mode   string
}

// parseMountEntry parses a mount string and classifies the validation result.
// It returns the parsed parts together with a mountValidationKind so callers can
// map the shared result to their own error constructors. On format errors the
// returned parts are empty; on mode and empty-path errors any successfully parsed
// fields are preserved in mountParts.
func parseMountEntry(mount string) (mountParts, mountValidationKind) {
	source, dest, mode, err := validateMountStringFormat(mount)
	if err != nil {
		if source == "" && dest == "" && mode == "" {
			return mountParts{}, mountValidationFormatError
		}
		return mountParts{source: source, dest: dest, mode: mode}, mountValidationModeError
	}
	if source == "" {
		return mountParts{source: source, dest: dest, mode: mode}, mountValidationEmptySource
	}
	if dest == "" {
		return mountParts{source: source, dest: dest, mode: mode}, mountValidationEmptyDestination
	}
	return mountParts{source: source, dest: dest, mode: mode}, mountValidationOK
}
