package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var permissionsLog = logger.New("workflow:permissions")

var validPermissionScopes = func() map[string]struct{} {
	scopes := GetAllPermissionScopes()
	appOnlyScopes := GetAllGitHubAppOnlyScopes()

	m := make(map[string]struct{}, typeutil.SafeAllocationCapacity(len(scopes), len(appOnlyScopes), 1))
	for _, scope := range scopes {
		m[string(scope)] = struct{}{}
	}
	for _, scope := range appOnlyScopes {
		m[string(scope)] = struct{}{}
	}
	// copilot-requests is intentionally excluded from GetAllPermissionScopes()
	// because read-all should not grant this write-capable scope, but it must still
	// be recognized when explicitly set in frontmatter.
	m[string(PermissionCopilotRequests)] = struct{}{}

	return m
}()

// convertStringToPermissionScope converts a string key to a PermissionScope
func convertStringToPermissionScope(key string) PermissionScope {
	if key == "all" {
		// "all" is a meta-key handled at the parser level; it is not a real scope
		return ""
	}

	if _, exists := validPermissionScopes[key]; !exists {
		permissionsLog.Printf("Unknown permission scope key: %s", key)
		return ""
	}

	return PermissionScope(key)
}

type PermissionLevel = model.PermissionLevel

const PermissionRead = model.PermissionRead
const PermissionWrite = model.PermissionWrite
const PermissionNone = model.PermissionNone

type PermissionScope = model.PermissionScope

const PermissionActions = model.PermissionActions
const PermissionAttestations = model.PermissionAttestations
const PermissionChecks = model.PermissionChecks
const PermissionCodeQuality = model.PermissionCodeQuality
const PermissionContents = model.PermissionContents
const PermissionDeployments = model.PermissionDeployments
const PermissionDiscussions = model.PermissionDiscussions
const PermissionDrives = model.PermissionDrives
const PermissionIdToken = model.PermissionIdToken
const PermissionIssues = model.PermissionIssues
const PermissionMetadata = model.PermissionMetadata
const PermissionModels = model.PermissionModels
const PermissionPackages = model.PermissionPackages
const PermissionPages = model.PermissionPages
const PermissionPullRequests = model.PermissionPullRequests
const PermissionRepositoryProj = model.PermissionRepositoryProj
const PermissionSecurityEvents = model.PermissionSecurityEvents
const PermissionStatuses = model.PermissionStatuses
const PermissionVulnerabilityAlerts = model.PermissionVulnerabilityAlerts
const PermissionOrganizationProj = model.PermissionOrganizationProj
const PermissionCopilotRequests = model.PermissionCopilotRequests
const PermissionAdministration = model.PermissionAdministration
const PermissionEnvironments = model.PermissionEnvironments
const PermissionGitSigning = model.PermissionGitSigning
const PermissionWorkflows = model.PermissionWorkflows
const PermissionRepositoryHooks = model.PermissionRepositoryHooks
const PermissionSingleFile = model.PermissionSingleFile
const PermissionCodespaces = model.PermissionCodespaces
const PermissionRepositoryCustomProperties = model.PermissionRepositoryCustomProperties
const PermissionSecretScanningAlerts = model.PermissionSecretScanningAlerts
const PermissionRepositoryAdvisories = model.PermissionRepositoryAdvisories
const PermissionMembers = model.PermissionMembers
const PermissionOrganizationAdministration = model.PermissionOrganizationAdministration
const PermissionTeamDiscussions = model.PermissionTeamDiscussions
const PermissionOrganizationHooks = model.PermissionOrganizationHooks
const PermissionOrganizationMembers = model.PermissionOrganizationMembers
const PermissionOrganizationPackages = model.PermissionOrganizationPackages
const PermissionOrganizationSelfHostedRunners = model.PermissionOrganizationSelfHostedRunners
const PermissionOrganizationCustomOrgRoles = model.PermissionOrganizationCustomOrgRoles
const PermissionOrganizationCustomProperties = model.PermissionOrganizationCustomProperties
const PermissionOrganizationCustomRepositoryRoles = model.PermissionOrganizationCustomRepositoryRoles
const PermissionOrganizationAnnouncementBanners = model.PermissionOrganizationAnnouncementBanners
const PermissionOrganizationEvents = model.PermissionOrganizationEvents
const PermissionOrganizationPlan = model.PermissionOrganizationPlan
const PermissionOrganizationUserBlocking = model.PermissionOrganizationUserBlocking
const PermissionOrganizationPersonalAccessTokenReqs = model.PermissionOrganizationPersonalAccessTokenReqs
const PermissionOrganizationPersonalAccessTokens = model.PermissionOrganizationPersonalAccessTokens
const PermissionOrganizationCopilot = model.PermissionOrganizationCopilot
const PermissionOrganizationCodespaces = model.PermissionOrganizationCodespaces
const PermissionEmailAddresses = model.PermissionEmailAddresses
const PermissionCodespacesLifecycleAdmin = model.PermissionCodespacesLifecycleAdmin
const PermissionCodespacesMetadata = model.PermissionCodespacesMetadata

func GetAllPermissionScopes() []PermissionScope { return model.GetAllPermissionScopes() }

func GetAllGitHubAppOnlyScopes() []PermissionScope { return model.GetAllGitHubAppOnlyScopes() }

func IsGitHubAppOnlyScope(scope PermissionScope) bool { return model.IsGitHubAppOnlyScope(scope) }

type Permissions = model.Permissions
