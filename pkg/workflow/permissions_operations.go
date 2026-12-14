package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var permissionsOpsLog = logger.New("workflow:permissions_operations")

// SortPermissionScopes sorts a slice of PermissionScope in place using Go's standard library sort
func SortPermissionScopes(s []PermissionScope) {
	slices.SortFunc(s, func(a, b PermissionScope) int {
		switch {
		case string(a) < string(b):
			return -1
		case string(a) > string(b):
			return 1
		default:
			return 0
		}
	})
}

// HasContentsReadAccess returns true if the permissions allow reading the repository contents.
func (p *Permissions) HasContentsReadAccess() bool {
	if p == nil {
		return false
	}

	if p.shorthand != "" {
		switch p.shorthand {
		case "read-all", "write-all":
			return true
		// "none" shorthand denies all access; any other unexpected value is also denied.
		default:
			return false
		}
	}
	// all: write implies write-level access on every scope, which includes read access.
	if p.hasAll && (p.allLevel == PermissionRead || p.allLevel == PermissionWrite) {
		if contentsLevel, exists := p.permissions[PermissionContents]; exists {
			return contentsLevel == PermissionRead || contentsLevel == PermissionWrite
		}
		return true
	}
	if contentsLevel, exists := p.permissions[PermissionContents]; exists {
		return contentsLevel == PermissionRead || contentsLevel == PermissionWrite
	}
	return false
}

// HasCopilotRequestsWrite returns true if the permissions grant copilot-requests: write.
func (p *Permissions) HasCopilotRequestsWrite() bool {
	if p == nil {
		return false
	}

	level, ok := p.Get(PermissionCopilotRequests)
	return ok && level == PermissionWrite
}

// HasAnyWriteScope returns true if the permissions grant write access to any
// GITHUB_TOKEN scope. This is useful for jobs that only need to avoid an
// otherwise read-only token, regardless of which specific writable scope
// provides that property.
func (p *Permissions) HasAnyWriteScope() bool {
	if p == nil {
		return false
	}

	if p.shorthand == "write-all" {
		return true
	}

	if p.hasAll && p.allLevel == PermissionWrite {
		return true
	}

	for _, level := range p.permissions {
		if level == PermissionWrite {
			return true
		}
	}

	return false
}

// hasCopilotRequestsWritePermission returns true when workflow permissions include
// copilot-requests: write. This controls whether engines should use ${{ github.token }}
// for Copilot authentication instead of requiring COPILOT_GITHUB_TOKEN.
func hasCopilotRequestsWritePermission(input engineInput) bool {
	workflowData := engineSettings(input)

	if workflowData == nil {
		return false
	}
	return workflowData.Permissions.HasCopilotRequestsWrite()
}

// HasCopilotRequestsWriteFromFrontmatter returns true when the frontmatter permissions map
// includes copilot-requests: write. It is the frontmatter-map counterpart of the unexported
// hasCopilotRequestsWritePermission in this file (which operates on *WorkflowData) and exists
// so that callers outside this package (e.g. pkg/cli) can perform the same check without
// duplicating the frontmatter-to-Permissions conversion logic.
func HasCopilotRequestsWriteFromFrontmatter(frontmatter map[string]any) bool {
	if frontmatter == nil {
		return false
	}
	permissionsValue, ok := frontmatter["permissions"]
	if !ok {
		return false
	}
	return NewPermissionsParserFromValue(permissionsValue).ToPermissions().HasCopilotRequestsWrite()
}

// fillMissingScopes expands a permission level without overwriting explicit entries.
func fillMissingScopes(target map[PermissionScope]PermissionLevel, level PermissionLevel) {
	for _, scope := range GetAllPermissionScopes() {
		if _, exists := target[scope]; exists {
			continue
		}
		// id-token does not support the read level
		if scope == PermissionIdToken && level == PermissionRead {
			continue
		}
		target[scope] = level
	}
}

// Set sets a permission for a specific scope
func (p *Permissions) Set(scope PermissionScope, level PermissionLevel) {
	permissionsOpsLog.Printf("Setting permission: scope=%s, level=%s", scope, level)
	if p.shorthand != "" {
		// Convert from shorthand to explicit map, preserving all shorthand-implied permissions.
		// This mirrors the hasAll expansion below so that callers adding a single scope to a
		// shorthand (e.g. adding copilot-requests: write to read-all) do not lose the remaining
		// shorthand-implied permissions.
		shorthand := p.shorthand
		permissionsOpsLog.Printf("Converting from shorthand %s to explicit map", shorthand)
		p.shorthand = ""
		if p.permissions == nil {
			p.permissions = make(map[PermissionScope]PermissionLevel)
		}
		var shorthandLevel PermissionLevel
		switch shorthand {
		case "read-all":
			shorthandLevel = PermissionRead
		case "write-all":
			shorthandLevel = PermissionWrite
		case "none":
			shorthandLevel = PermissionNone
		}
		fillMissingScopes(p.permissions, shorthandLevel)
	}
	if p.hasAll {
		// Convert from all to explicit map
		permissionsOpsLog.Printf("Converting from all:%s to explicit map", p.allLevel)
		if p.permissions == nil {
			p.permissions = make(map[PermissionScope]PermissionLevel)
		}
		// Expand all permissions to explicit permissions first
		fillMissingScopes(p.permissions, p.allLevel)
		p.hasAll = false
		p.allLevel = ""
	}
	p.permissions[scope] = level
}

// GetExplicit returns the permission level only if the scope was explicitly declared in the
// permissions map. Unlike Get, it never returns a level derived from shorthand (read-all /
// write-all) or "all: read" defaults. Use this when you need to know what the user explicitly
// specified — for example, when deciding which GitHub App-only scopes to forward to
// actions/create-github-app-token, or when validating that App-only scopes are present.
func (p *Permissions) GetExplicit(scope PermissionScope) (PermissionLevel, bool) {
	if p == nil {
		return "", false
	}
	level, exists := p.permissions[scope]
	return level, exists
}

// Get gets the permission level for a specific scope
func (p *Permissions) Get(scope PermissionScope) (PermissionLevel, bool) {
	if p == nil {
		return "", false
	}
	if p.shorthand != "" {
		// Shorthand permissions apply to all scopes
		switch p.shorthand {
		case "read-all":
			return PermissionRead, true
		case "write-all":
			return PermissionWrite, true
		case "none":
			return PermissionNone, true
		}
		return "", false
	}

	// Check explicit permission first
	if level, exists := p.permissions[scope]; exists {
		return level, true
	}

	// If we have all: read, return that as default for any scope not explicitly set
	if p.hasAll {
		// Special case: id-token doesn't support read level
		if scope == PermissionIdToken && p.allLevel == PermissionRead {
			return "", false
		}
		return p.allLevel, true
	}

	return "", false
}

// mergePermissionMaps merges a map of permissions into the current permissions
// Write permission takes precedence over read
func (p *Permissions) mergePermissionMaps(otherPerms map[PermissionScope]PermissionLevel) {
	permissionsOpsLog.Printf("Merging %d permission entries into permissions map", len(otherPerms))
	for scope, otherLevel := range otherPerms {
		currentLevel, exists := p.permissions[scope]
		if !exists {
			p.permissions[scope] = otherLevel
		} else {
			// Write takes precedence
			if otherLevel == PermissionWrite || currentLevel == PermissionWrite {
				p.permissions[scope] = PermissionWrite
			} else if otherLevel == PermissionRead || currentLevel == PermissionRead {
				p.permissions[scope] = PermissionRead
			} else {
				p.permissions[scope] = PermissionNone
			}
		}
	}
}

// Merge merges another Permissions into this one
// Write permission takes precedence over read (write implies read)
// Individual scope permissions override shorthand
func (p *Permissions) Merge(other *Permissions) {
	if other == nil {
		return
	}

	if permissionsOpsLog.Enabled() {
		permissionsOpsLog.Printf("Merging permissions: current_perms_count=%d, other_perms_count=%d", len(p.permissions), len(other.permissions))
	}

	// Handle all permissions - convert to explicit first if needed
	if p.hasAll || other.hasAll {
		// Convert both to explicit maps
		if p.hasAll {
			if p.permissions == nil {
				p.permissions = make(map[PermissionScope]PermissionLevel)
			}
			fillMissingScopes(p.permissions, p.allLevel)
			p.hasAll = false
			p.allLevel = ""
		}
		if other.hasAll {
			if other.permissions == nil {
				// Create a temporary map for merging
				tempPerms := make(map[PermissionScope]PermissionLevel)
				fillMissingScopes(tempPerms, other.allLevel)
				// Merge the temporary map
				p.mergePermissionMaps(tempPerms)
				// Also merge explicit permissions from other if any
				p.mergePermissionMaps(other.permissions)
				return
			}
		}
	}

	// If other has shorthand, we need to handle it specially
	if other.shorthand != "" {
		// If we also have shorthand, resolve the conflict
		if p.shorthand != "" {
			// Promote to the higher permission level
			if other.shorthand == "write-all" || p.shorthand == "write-all" {
				p.shorthand = "write-all"
			} else if other.shorthand == "read-all" || p.shorthand == "read-all" {
				p.shorthand = "read-all"
			}
			// none is lowest, so only keep if both are none
			return
		}
		// We have map, other has shorthand - expand our map
		// Apply other's shorthand as baseline, then our specific permissions override
		otherLevel := PermissionNone
		switch other.shorthand {
		case "read-all":
			otherLevel = PermissionRead
		case "write-all":
			otherLevel = PermissionWrite
		}

		// For all scopes we don't have, set to other's shorthand level
		if otherLevel != PermissionNone {
			fillMissingScopes(p.permissions, otherLevel)
		}
		return
	}

	// Both have maps, merge them
	if p.shorthand != "" {
		// We have shorthand, other has map - convert to map first
		p.shorthand = ""
		if p.permissions == nil {
			p.permissions = make(map[PermissionScope]PermissionLevel)
		}
	}

	// Merge permissions - write overrides read
	p.mergePermissionMaps(other.permissions)
}

func (p *Permissions) isExplicitEmpty() bool {
	return p != nil && p.explicitEmpty && len(p.permissions) == 0
}

func (p *Permissions) hasJobPermissions() bool {
	if p == nil {
		return false
	}
	if p.shorthand != "" || p.hasAll || p.explicitEmpty {
		return true
	}
	for scope := range p.permissions {
		if isJobScope(scope) {
			return true
		}
	}
	return false
}

// Metadata is implicit, and App-only scopes belong to token minting, not GITHUB_TOKEN.
func isJobScope(scope PermissionScope) bool {
	return scope != PermissionMetadata && !IsGitHubAppOnlyScope(scope)
}

// forJob gives the job its own mutable grants without changing the workflow.
func (p *Permissions) forJob() *Permissions {
	job := p.Clone()
	if job.hasAll {
		job.permissions = p.jobScopes()
		job.hasAll = false
		job.allLevel = ""
	}
	maps.DeleteFunc(job.permissions, func(scope PermissionScope, _ PermissionLevel) bool {
		return !isJobScope(scope)
	})
	return job
}

func (p *Permissions) jobScopes() map[PermissionScope]PermissionLevel {
	if !p.hasAll {
		return p.permissions
	}
	allPerms := make(map[PermissionScope]PermissionLevel)

	for _, scope := range GetAllPermissionScopes() {
		// id-token has no read level and discussions may be unavailable on Enterprise.
		if p.allLevel == PermissionRead && (scope == PermissionIdToken || scope == PermissionDiscussions) {
			continue
		}
		allPerms[scope] = p.allLevel
	}

	// Override with explicit permissions
	maps.Copy(allPerms, p.permissions)
	return allPerms
}

// Two builders historically used nonstandard layouts in checked-in lock files.
type permissionLayout uint8

const (
	standardPermissions permissionLayout = iota
	contentsFirstPermissions
	wideAgentPermissions
)

// RenderToYAML renders the Permissions to GitHub Actions YAML format.
func (p *Permissions) RenderToYAML() string {
	return p.renderToYAML(standardPermissions)
}

func (p *Permissions) renderToYAML(layout permissionLayout) string {
	if p == nil {
		return ""
	}
	if p.shorthand != "" {
		return "permissions: " + p.shorthand
	}

	allPerms := p.jobScopes()
	var scopes []PermissionScope
	for scope := range allPerms {
		if isJobScope(scope) {
			scopes = append(scopes, scope)
		}
	}
	slices.Sort(scopes)
	if len(scopes) == 0 {
		if p.explicitEmpty {
			return "permissions: {}"
		}
		return ""
	}
	if layout == contentsFirstPermissions {
		if i := slices.Index(scopes, PermissionContents); i > 0 {
			copy(scopes[1:i+1], scopes[:i])
			scopes[0] = PermissionContents
		}
	}
	indent := "      "
	if layout == wideAgentPermissions {
		indent = "          "
	}
	lines := []string{"permissions:"}
	for _, scope := range scopes {
		lines = append(lines, fmt.Sprintf("%s%s: %s", indent, scope, allPerms[scope]))
	}
	return strings.Join(lines, "\n")
}

// Do not introduce a block on a job that inherits permissions.
func (p *Permissions) mergeInferred(inferred map[PermissionScope]PermissionLevel) {
	if !p.hasJobPermissions() {
		return
	}
	for scope, level := range inferred {
		if _, exists := p.Get(scope); !exists && !IsGitHubAppOnlyScope(scope) && level != PermissionNone {
			p.Set(scope, level)
		}
	}
}
