package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var dangerousPermissionsLog = logger.New("workflow:dangerous_permissions_validation")

// validateDangerousPermissions validates that write permissions are not used.
//
// This validation applies to:
// - Top-level workflow permissions
//
// This validation does NOT apply to:
// - Custom jobs (jobs defined in the jobs: section)
// - Safe outputs jobs (jobs defined in safe-outputs.job section)
//
// The caller must pass the pre-parsed permissions to avoid redundant YAML parsing.
// Returns an error if write permissions are found.
func validateDangerousPermissions(workflowData *WorkflowData, permissions *Permissions) error {
	dangerousPermissionsLog.Print("Starting dangerous permissions validation")

	// Parse the top-level workflow permissions
	if workflowData.Permissions == nil {
		dangerousPermissionsLog.Print("No permissions defined, validation passed")
		return nil
	}

	if permissions == nil {
		dangerousPermissionsLog.Print("Could not parse permissions, validation passed")
		return nil
	}

	// Check for write permissions
	writePermissions := findWritePermissions(permissions)
	if len(writePermissions) > 0 {
		dangerousPermissionsLog.Printf("Found %d write permissions", len(writePermissions))
		return formatDangerousPermissionsError(writePermissions)
	}

	dangerousPermissionsLog.Print("No write permissions found, validation passed")
	return nil
}

// findWritePermissions returns a list of permission scopes that have write access
// Excludes id-token since it's safe (used for OIDC authentication) and doesn't modify repository content
// Excludes metadata since it's a built-in read-only permission
func findWritePermissions(permissions *Permissions) []PermissionScope {
	if permissions == nil {
		return nil
	}

	var writePerms []PermissionScope

	// Check all permission scopes
	for _, scope := range tokenperms.TokenScopes() {
		// Skip id-token as it's safe and used for OIDC authentication
		if scope == PermissionIdToken {
			continue
		}

		// Skip metadata as it's a built-in read-only permission
		if scope == PermissionMetadata {
			continue
		}

		level, exists := permissions.Get(scope)
		if exists && level == PermissionWrite {
			writePerms = append(writePerms, scope)
		}
	}

	return writePerms
}

// formatDangerousPermissionsError formats an error message for write permissions violations
func formatDangerousPermissionsError(writePermissions []PermissionScope) error {
	var lines []string
	lines = append(lines, "The agent job must not have write permissions.")
	lines = append(lines, "The agent job should stay read-only. All writes must go through safe-outputs,")
	lines = append(lines, "which uses a scoped GitHub App token. See: https://github.github.com/gh-aw/reference/safe-outputs/")
	lines = append(lines, "")
	lines = append(lines, "Found write permissions on agent job:")
	for _, scope := range writePermissions {
		lines = append(lines, fmt.Sprintf("  - %s: write", scope))
	}
	lines = append(lines, "")
	lines = append(lines, "To fix this issue, remove write permissions from the agent job and use safe-outputs instead.")
	lines = append(lines, "If read access is still needed, keep the read permission:")
	lines = append(lines, "permissions:")
	for _, scope := range writePermissions {
		lines = append(lines, fmt.Sprintf("  %s: read", scope))
	}

	return errors.New(strings.Join(lines, "\n"))
}
