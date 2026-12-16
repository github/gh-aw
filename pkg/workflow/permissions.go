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

const (
	PermissionRead  = model.PermissionRead
	PermissionWrite = model.PermissionWrite
	PermissionNone  = model.PermissionNone
)

type PermissionScope = model.PermissionScope

const (
	PermissionActions                             = model.PermissionActions
	PermissionAttestations                        = model.PermissionAttestations
	PermissionChecks                              = model.PermissionChecks
	PermissionCodeQuality                         = model.PermissionCodeQuality
	PermissionContents                            = model.PermissionContents
	PermissionDeployments                         = model.PermissionDeployments
	PermissionDiscussions                         = model.PermissionDiscussions
	PermissionDrives                              = model.PermissionDrives
	PermissionIdToken                             = model.PermissionIdToken
	PermissionIssues                              = model.PermissionIssues
	PermissionMetadata                            = model.PermissionMetadata
	PermissionModels                              = model.PermissionModels
	PermissionPackages                            = model.PermissionPackages
	PermissionPages                               = model.PermissionPages
	PermissionPullRequests                        = model.PermissionPullRequests
	PermissionRepositoryProj                      = model.PermissionRepositoryProj
	PermissionSecurityEvents                      = model.PermissionSecurityEvents
	PermissionStatuses                            = model.PermissionStatuses
	PermissionVulnerabilityAlerts                 = model.PermissionVulnerabilityAlerts
	PermissionOrganizationProj                    = model.PermissionOrganizationProj
	PermissionCopilotRequests                     = model.PermissionCopilotRequests
	PermissionAdministration                      = model.PermissionAdministration
	PermissionEnvironments                        = model.PermissionEnvironments
	PermissionGitSigning                          = model.PermissionGitSigning
	PermissionWorkflows                           = model.PermissionWorkflows
	PermissionRepositoryHooks                     = model.PermissionRepositoryHooks
	PermissionSingleFile                          = model.PermissionSingleFile
	PermissionCodespaces                          = model.PermissionCodespaces
	PermissionRepositoryCustomProperties          = model.PermissionRepositoryCustomProperties
	PermissionSecretScanningAlerts                = model.PermissionSecretScanningAlerts
	PermissionRepositoryAdvisories                = model.PermissionRepositoryAdvisories
	PermissionMembers                             = model.PermissionMembers
	PermissionOrganizationAdministration          = model.PermissionOrganizationAdministration
	PermissionTeamDiscussions                     = model.PermissionTeamDiscussions
	PermissionOrganizationHooks                   = model.PermissionOrganizationHooks
	PermissionOrganizationMembers                 = model.PermissionOrganizationMembers
	PermissionOrganizationPackages                = model.PermissionOrganizationPackages
	PermissionOrganizationSelfHostedRunners       = model.PermissionOrganizationSelfHostedRunners
	PermissionOrganizationCustomOrgRoles          = model.PermissionOrganizationCustomOrgRoles
	PermissionOrganizationCustomProperties        = model.PermissionOrganizationCustomProperties
	PermissionOrganizationCustomRepositoryRoles   = model.PermissionOrganizationCustomRepositoryRoles
	PermissionOrganizationAnnouncementBanners     = model.PermissionOrganizationAnnouncementBanners
	PermissionOrganizationEvents                  = model.PermissionOrganizationEvents
	PermissionOrganizationPlan                    = model.PermissionOrganizationPlan
	PermissionOrganizationUserBlocking            = model.PermissionOrganizationUserBlocking
	PermissionOrganizationPersonalAccessTokenReqs = model.PermissionOrganizationPersonalAccessTokenReqs
	PermissionOrganizationPersonalAccessTokens    = model.PermissionOrganizationPersonalAccessTokens
	PermissionOrganizationCopilot                 = model.PermissionOrganizationCopilot
	PermissionOrganizationCodespaces              = model.PermissionOrganizationCodespaces
	PermissionEmailAddresses                      = model.PermissionEmailAddresses
	PermissionCodespacesLifecycleAdmin            = model.PermissionCodespacesLifecycleAdmin
	PermissionCodespacesMetadata                  = model.PermissionCodespacesMetadata
)

func GetAllPermissionScopes() []PermissionScope { return model.GetAllPermissionScopes() }

func GetAllGitHubAppOnlyScopes() []PermissionScope { return model.GetAllGitHubAppOnlyScopes() }

func IsGitHubAppOnlyScope(scope PermissionScope) bool { return model.IsGitHubAppOnlyScope(scope) }

type Permissions = model.Permissions
