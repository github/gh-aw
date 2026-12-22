// Package permission defines GitHub permission sets independently of workflow configuration.
package permission

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var permissionsLog = logger.New("workflow:permissions")

// PermissionLevel represents the level of access (read, write, none)
type PermissionLevel string

const (
	PermissionRead  PermissionLevel = "read"
	PermissionWrite PermissionLevel = "write"
	PermissionNone  PermissionLevel = "none"
)

// PermissionScope represents a GitHub Actions permission scope
type PermissionScope string

const (
	// GitHub Actions permission scopes (supported by GITHUB_TOKEN), except
	// organization-projects which is declared here for historical grouping but
	// treated as GitHub App-only by GetAllGitHubAppOnlyScopes/IsGitHubAppOnlyScope.
	PermissionActions             PermissionScope = "actions"
	PermissionArtifactMetadata    PermissionScope = "artifact-metadata"
	PermissionAttestations        PermissionScope = "attestations"
	PermissionChecks              PermissionScope = "checks"
	PermissionCodeQuality         PermissionScope = "code-quality"
	PermissionContents            PermissionScope = "contents"
	PermissionDeployments         PermissionScope = "deployments"
	PermissionDiscussions         PermissionScope = "discussions"
	PermissionDrives              PermissionScope = "drives"
	PermissionIdToken             PermissionScope = "id-token"
	PermissionIssues              PermissionScope = "issues"
	PermissionMetadata            PermissionScope = "metadata"
	PermissionModels              PermissionScope = "models"
	PermissionPackages            PermissionScope = "packages"
	PermissionPages               PermissionScope = "pages"
	PermissionPullRequests        PermissionScope = "pull-requests"
	PermissionRepositoryProj      PermissionScope = "repository-projects"
	PermissionSecurityEvents      PermissionScope = "security-events"
	PermissionStatuses            PermissionScope = "statuses"
	PermissionVulnerabilityAlerts PermissionScope = "vulnerability-alerts"

	// PermissionOrganizationProj is declared here for constant grouping but is treated as
	// GitHub App-only at runtime (excluded from GetAllPermissionScopes(), included in
	// GetAllGitHubAppOnlyScopes() and IsGitHubAppOnlyScope).
	PermissionOrganizationProj PermissionScope = "organization-projects"
	// PermissionCopilotRequests is a GitHub Actions permission scope that enables
	// use of the GitHub Actions token as the Copilot authentication token.
	PermissionCopilotRequests PermissionScope = "copilot-requests"

	// GitHub App-only permission scopes (not supported by GITHUB_TOKEN, require a GitHub App token).
	// When any of these are specified in the workflow permissions, a GitHub App must be configured.
	// These permissions are skipped when rendering GitHub Actions workflow YAML, but are passed
	// as permission-* inputs when minting GitHub App installation access tokens.

	// Repository-level GitHub App permissions
	PermissionAdministration             PermissionScope = "administration"
	PermissionEnvironments               PermissionScope = "environments"
	PermissionGitSigning                 PermissionScope = "git-signing"
	PermissionWorkflows                  PermissionScope = "workflows"
	PermissionRepositoryHooks            PermissionScope = "repository-hooks"
	PermissionSingleFile                 PermissionScope = "single-file"
	PermissionCodespaces                 PermissionScope = "codespaces"
	PermissionRepositoryCustomProperties PermissionScope = "repository-custom-properties"
	PermissionSecretScanningAlerts       PermissionScope = "secret-scanning-alerts"
	PermissionRepositoryAdvisories       PermissionScope = "repository-advisories"

	// Organization-level GitHub App permissions
	PermissionMembers                             PermissionScope = "members"
	PermissionOrganizationAdministration          PermissionScope = "organization-administration"
	PermissionTeamDiscussions                     PermissionScope = "team-discussions"
	PermissionOrganizationHooks                   PermissionScope = "organization-hooks"
	PermissionOrganizationMembers                 PermissionScope = "organization-members"
	PermissionOrganizationPackages                PermissionScope = "organization-packages"
	PermissionOrganizationSelfHostedRunners       PermissionScope = "organization-self-hosted-runners"
	PermissionOrganizationCustomOrgRoles          PermissionScope = "organization-custom-org-roles"
	PermissionOrganizationCustomProperties        PermissionScope = "organization-custom-properties"
	PermissionOrganizationCustomRepositoryRoles   PermissionScope = "organization-custom-repository-roles"
	PermissionOrganizationAnnouncementBanners     PermissionScope = "organization-announcement-banners"
	PermissionOrganizationEvents                  PermissionScope = "organization-events"
	PermissionOrganizationPlan                    PermissionScope = "organization-plan"
	PermissionOrganizationUserBlocking            PermissionScope = "organization-user-blocking"
	PermissionOrganizationPersonalAccessTokenReqs PermissionScope = "organization-personal-access-token-requests"
	PermissionOrganizationPersonalAccessTokens    PermissionScope = "organization-personal-access-tokens"
	PermissionOrganizationCopilot                 PermissionScope = "organization-copilot"
	PermissionOrganizationCodespaces              PermissionScope = "organization-codespaces"

	// User-level GitHub App permissions
	PermissionEmailAddresses           PermissionScope = "email-addresses"
	PermissionCodespacesLifecycleAdmin PermissionScope = "codespaces-lifecycle-admin"
	PermissionCodespacesMetadata       PermissionScope = "codespaces-metadata"
)

// GetAllPermissionScopes returns all GitHub Actions permission scopes (supported by GITHUB_TOKEN).
// These are the scopes that can be set on the workflow's GITHUB_TOKEN.
// For GitHub App-only scopes, see GetAllGitHubAppOnlyScopes.
func GetAllPermissionScopes() []PermissionScope {
	return []PermissionScope{
		PermissionActions,
		PermissionArtifactMetadata,
		PermissionAttestations,
		PermissionChecks,
		PermissionCodeQuality,
		PermissionContents,
		PermissionDeployments,
		PermissionDiscussions,
		PermissionDrives,
		PermissionIdToken,
		PermissionIssues,
		PermissionMetadata,
		PermissionModels,
		PermissionPackages,
		PermissionPages,
		PermissionPullRequests,
		PermissionRepositoryProj,
		PermissionSecurityEvents,
		PermissionStatuses,
		PermissionVulnerabilityAlerts,
	}
}

// GetAllGitHubAppOnlyScopes returns all GitHub App-only permission scopes.
// These scopes are not supported by GITHUB_TOKEN and require a GitHub App installation token.
// When any of these scopes are used in a workflow, a GitHub App must be configured.
func GetAllGitHubAppOnlyScopes() []PermissionScope {
	return []PermissionScope{
		// Repository-level GitHub App permissions
		PermissionAdministration,
		PermissionEnvironments,
		PermissionGitSigning,
		PermissionWorkflows,
		PermissionRepositoryHooks,
		PermissionSingleFile,
		PermissionCodespaces,
		PermissionRepositoryCustomProperties,
		PermissionSecretScanningAlerts,
		PermissionRepositoryAdvisories,
		// Organization-level GitHub App permissions
		PermissionOrganizationProj,
		PermissionMembers,
		PermissionOrganizationAdministration,
		PermissionTeamDiscussions,
		PermissionOrganizationHooks,
		PermissionOrganizationMembers,
		PermissionOrganizationPackages,
		PermissionOrganizationSelfHostedRunners,
		PermissionOrganizationCustomOrgRoles,
		PermissionOrganizationCustomProperties,
		PermissionOrganizationCustomRepositoryRoles,
		PermissionOrganizationAnnouncementBanners,
		PermissionOrganizationEvents,
		PermissionOrganizationPlan,
		PermissionOrganizationUserBlocking,
		PermissionOrganizationPersonalAccessTokenReqs,
		PermissionOrganizationPersonalAccessTokens,
		PermissionOrganizationCopilot,
		PermissionOrganizationCodespaces,
		// User-level GitHub App permissions
		PermissionEmailAddresses,
		PermissionCodespacesLifecycleAdmin,
		PermissionCodespacesMetadata,
	}
}

// IsGitHubAppOnlyScope returns true if the scope is a GitHub App-only permission
// (not supported by GITHUB_TOKEN). These scopes require a GitHub App to exercise.
func IsGitHubAppOnlyScope(scope PermissionScope) bool {
	isAppOnly := slices.Contains(GetAllGitHubAppOnlyScopes(), scope)
	if isAppOnly {
		permissionsLog.Printf("Scope %q requires GitHub App (not supported by GITHUB_TOKEN)", scope)
	}
	return isAppOnly
}

// Permissions represents GitHub Actions permissions
// It can be a shorthand (read-all, write-all, read, write, none) or a map of scopes to levels
// It can also have an "all" permission that expands to all scopes
type Permissions struct {
	Shorthand     string                              `json:"-" yaml:"-"`
	Permissions   map[PermissionScope]PermissionLevel `json:"-" yaml:"-"`
	HasAll        bool                                `json:"-" yaml:"-"`
	AllLevel      PermissionLevel                     `json:"-" yaml:"-"`
	ExplicitEmpty bool                                `json:"-" yaml:"-"` // When true, renders "permissions: {}" even if no permissions are set
	ScopeErr      error                               `json:"-" yaml:"-"` // Preserve authored typos for validation without granting unknown scopes.
}

// NewPermissions creates a new Permissions with an empty map
func NewPermissions() *Permissions {
	return &Permissions{
		Permissions: make(map[PermissionScope]PermissionLevel),
	}
}

// Clone returns a deep copy of the Permissions object. The clone shares no underlying
// state with the original, so callers can safely call Set() on the clone without
// affecting the original (e.g. when reusing workflow permissions).
func (p *Permissions) Clone() *Permissions {
	if p == nil {
		return NewPermissions()
	}
	clone := &Permissions{
		Shorthand:     p.Shorthand,
		HasAll:        p.HasAll,
		AllLevel:      p.AllLevel,
		ExplicitEmpty: p.ExplicitEmpty,
		ScopeErr:      p.ScopeErr,
	}
	if p.Permissions != nil {
		clone.Permissions = make(map[PermissionScope]PermissionLevel, len(p.Permissions))
		maps.Copy(clone.Permissions, p.Permissions)
	}
	return clone
}

var permissionsOpsLog = logger.New("workflow:permissions_operations")

// HasContentsReadAccess returns true if the permissions allow reading the repository contents.
func (p *Permissions) HasContentsReadAccess() bool {
	if p == nil {
		return false
	}

	if p.Shorthand != "" {
		switch p.Shorthand {
		case "read-all", "write-all":
			return true
		// "none" shorthand denies all access; any other unexpected value is also denied.
		default:
			return false
		}
	}
	// all: write implies write-level access on every scope, which includes read access.
	if p.HasAll && (p.AllLevel == PermissionRead || p.AllLevel == PermissionWrite) {
		if contentsLevel, exists := p.Permissions[PermissionContents]; exists {
			return contentsLevel == PermissionRead || contentsLevel == PermissionWrite
		}
		return true
	}
	if contentsLevel, exists := p.Permissions[PermissionContents]; exists {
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

	if p.Shorthand == "write-all" {
		return true
	}

	if p.HasAll && p.AllLevel == PermissionWrite {
		return true
	}

	for _, level := range p.Permissions {
		if level == PermissionWrite {
			return true
		}
	}

	return false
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
	if p.Shorthand != "" {
		// Convert from shorthand to explicit map, preserving all shorthand-implied permissions.
		// This mirrors the hasAll expansion below so that callers adding a single scope to a
		// shorthand (e.g. adding copilot-requests: write to read-all) do not lose the remaining
		// shorthand-implied permissions.
		shorthand := p.Shorthand
		permissionsOpsLog.Printf("Converting from shorthand %s to explicit map", shorthand)
		p.Shorthand = ""
		if p.Permissions == nil {
			p.Permissions = make(map[PermissionScope]PermissionLevel)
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
		fillMissingScopes(p.Permissions, shorthandLevel)
	}
	if p.HasAll {
		// Convert from all to explicit map
		permissionsOpsLog.Printf("Converting from all:%s to explicit map", p.AllLevel)
		if p.Permissions == nil {
			p.Permissions = make(map[PermissionScope]PermissionLevel)
		}
		// Expand all permissions to explicit permissions first
		fillMissingScopes(p.Permissions, p.AllLevel)
		p.HasAll = false
		p.AllLevel = ""
	}
	p.Permissions[scope] = level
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
	level, exists := p.Permissions[scope]
	return level, exists
}

// Get gets the permission level for a specific scope
func (p *Permissions) Get(scope PermissionScope) (PermissionLevel, bool) {
	if p == nil {
		return "", false
	}
	if p.Shorthand != "" {
		// Shorthand permissions apply to all scopes
		switch p.Shorthand {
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
	if level, exists := p.Permissions[scope]; exists {
		return level, true
	}

	// If we have all: read, return that as default for any scope not explicitly set
	if p.HasAll {
		// Special case: id-token doesn't support read level
		if scope == PermissionIdToken && p.AllLevel == PermissionRead {
			return "", false
		}
		return p.AllLevel, true
	}

	return "", false
}

// mergePermissionMaps merges a map of permissions into the current permissions
// Write permission takes precedence over read
func (p *Permissions) mergePermissionMaps(otherPerms map[PermissionScope]PermissionLevel) {
	permissionsOpsLog.Printf("Merging %d permission entries into permissions map", len(otherPerms))
	for scope, otherLevel := range otherPerms {
		currentLevel, exists := p.Permissions[scope]
		if !exists {
			p.Permissions[scope] = otherLevel
		} else {
			// Write takes precedence
			if otherLevel == PermissionWrite || currentLevel == PermissionWrite {
				p.Permissions[scope] = PermissionWrite
			} else if otherLevel == PermissionRead || currentLevel == PermissionRead {
				p.Permissions[scope] = PermissionRead
			} else {
				p.Permissions[scope] = PermissionNone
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
		permissionsOpsLog.Printf("Merging permissions: current_perms_count=%d, other_perms_count=%d", len(p.Permissions), len(other.Permissions))
	}

	// Handle all permissions - convert to explicit first if needed
	if p.HasAll || other.HasAll {
		// Convert both to explicit maps
		if p.HasAll {
			if p.Permissions == nil {
				p.Permissions = make(map[PermissionScope]PermissionLevel)
			}
			fillMissingScopes(p.Permissions, p.AllLevel)
			p.HasAll = false
			p.AllLevel = ""
		}
		if other.HasAll {
			if other.Permissions == nil {
				// Create a temporary map for merging
				tempPerms := make(map[PermissionScope]PermissionLevel)
				fillMissingScopes(tempPerms, other.AllLevel)
				// Merge the temporary map
				p.mergePermissionMaps(tempPerms)
				// Also merge explicit permissions from other if any
				p.mergePermissionMaps(other.Permissions)
				return
			}
		}
	}

	// If other has shorthand, we need to handle it specially
	if other.Shorthand != "" {
		// If we also have shorthand, resolve the conflict
		if p.Shorthand != "" {
			// Promote to the higher permission level
			if other.Shorthand == "write-all" || p.Shorthand == "write-all" {
				p.Shorthand = "write-all"
			} else if other.Shorthand == "read-all" || p.Shorthand == "read-all" {
				p.Shorthand = "read-all"
			}
			// none is lowest, so only keep if both are none
			return
		}
		// We have map, other has shorthand - expand our map
		// Apply other's shorthand as baseline, then our specific permissions override
		otherLevel := PermissionNone
		switch other.Shorthand {
		case "read-all":
			otherLevel = PermissionRead
		case "write-all":
			otherLevel = PermissionWrite
		}

		// For all scopes we don't have, set to other's shorthand level
		if otherLevel != PermissionNone {
			fillMissingScopes(p.Permissions, otherLevel)
		}
		return
	}

	// Both have maps, merge them
	if p.Shorthand != "" {
		// We have shorthand, other has map - convert to map first
		p.Shorthand = ""
		if p.Permissions == nil {
			p.Permissions = make(map[PermissionScope]PermissionLevel)
		}
	}

	// Merge permissions - write overrides read
	p.mergePermissionMaps(other.Permissions)
}

func (p *Permissions) IsExplicitEmpty() bool {
	return p != nil && p.ExplicitEmpty && len(p.Permissions) == 0
}

func (p *Permissions) HasJobPermissions() bool {
	if p == nil {
		return false
	}
	if p.Shorthand != "" || p.HasAll || p.ExplicitEmpty {
		return true
	}
	for scope := range p.Permissions {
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

// ForJob gives the job its own mutable grants without changing the workflow.
func (p *Permissions) ForJob() *Permissions {
	job := p.Clone()
	if job.HasAll {
		job.Permissions = p.jobScopes()
		job.HasAll = false
		job.AllLevel = ""
	}
	maps.DeleteFunc(job.Permissions, func(scope PermissionScope, _ PermissionLevel) bool {
		return !isJobScope(scope)
	})
	return job
}

func (p *Permissions) jobScopes() map[PermissionScope]PermissionLevel {
	if !p.HasAll {
		return p.Permissions
	}
	allPerms := make(map[PermissionScope]PermissionLevel)

	for _, scope := range GetAllPermissionScopes() {
		// id-token has no read level and discussions may be unavailable on Enterprise.
		if p.AllLevel == PermissionRead && (scope == PermissionIdToken || scope == PermissionDiscussions) {
			continue
		}
		allPerms[scope] = p.AllLevel
	}

	// Override with explicit permissions
	maps.Copy(allPerms, p.Permissions)
	return allPerms
}

// Two builders historically used nonstandard layouts in checked-in lock files.
type PermissionLayout uint8

const (
	StandardPermissions PermissionLayout = iota
	ContentsFirstPermissions
	WideAgentPermissions
)

// RenderToYAML renders the Permissions to GitHub Actions YAML format.
func (p *Permissions) RenderToYAML() string {
	return p.RenderWithLayout(StandardPermissions)
}

func (p *Permissions) RenderWithLayout(layout PermissionLayout) string {
	if p == nil {
		return ""
	}
	if p.Shorthand != "" {
		return "permissions: " + p.Shorthand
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
		if p.ExplicitEmpty {
			return "permissions: {}"
		}
		return ""
	}
	if layout == ContentsFirstPermissions {
		if i := slices.Index(scopes, PermissionContents); i > 0 {
			copy(scopes[1:i+1], scopes[:i])
			scopes[0] = PermissionContents
		}
	}
	indent := "      "
	if layout == WideAgentPermissions {
		indent = "          "
	}
	lines := []string{"permissions:"}
	for _, scope := range scopes {
		lines = append(lines, fmt.Sprintf("%s%s: %s", indent, scope, allPerms[scope]))
	}
	return strings.Join(lines, "\n")
}

// Do not introduce a block on a job that inherits permissions.
func (p *Permissions) MergeInferred(inferred map[PermissionScope]PermissionLevel) {
	if !p.HasJobPermissions() {
		return
	}
	for scope, level := range inferred {
		if _, exists := p.Get(scope); !exists && !IsGitHubAppOnlyScope(scope) && level != PermissionNone {
			p.Set(scope, level)
		}
	}
}
