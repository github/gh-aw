package workflow

import "github.com/github/gh-aw/pkg/workflow/model/permission"

type PermissionLevel = permission.PermissionLevel

const (
	PermissionRead  = permission.PermissionRead
	PermissionWrite = permission.PermissionWrite
	PermissionNone  = permission.PermissionNone
)

type PermissionScope = permission.PermissionScope

const (
	PermissionActions                             = permission.PermissionActions
	PermissionArtifactMetadata                    = permission.PermissionArtifactMetadata
	PermissionAttestations                        = permission.PermissionAttestations
	PermissionChecks                              = permission.PermissionChecks
	PermissionCodeQuality                         = permission.PermissionCodeQuality
	PermissionContents                            = permission.PermissionContents
	PermissionDeployments                         = permission.PermissionDeployments
	PermissionDiscussions                         = permission.PermissionDiscussions
	PermissionDrives                              = permission.PermissionDrives
	PermissionIdToken                             = permission.PermissionIdToken
	PermissionIssues                              = permission.PermissionIssues
	PermissionMetadata                            = permission.PermissionMetadata
	PermissionModels                              = permission.PermissionModels
	PermissionPackages                            = permission.PermissionPackages
	PermissionPages                               = permission.PermissionPages
	PermissionPullRequests                        = permission.PermissionPullRequests
	PermissionRepositoryProj                      = permission.PermissionRepositoryProj
	PermissionSecurityEvents                      = permission.PermissionSecurityEvents
	PermissionStatuses                            = permission.PermissionStatuses
	PermissionVulnerabilityAlerts                 = permission.PermissionVulnerabilityAlerts
	PermissionOrganizationProj                    = permission.PermissionOrganizationProj
	PermissionCopilotRequests                     = permission.PermissionCopilotRequests
	PermissionAdministration                      = permission.PermissionAdministration
	PermissionEnvironments                        = permission.PermissionEnvironments
	PermissionGitSigning                          = permission.PermissionGitSigning
	PermissionWorkflows                           = permission.PermissionWorkflows
	PermissionRepositoryHooks                     = permission.PermissionRepositoryHooks
	PermissionSingleFile                          = permission.PermissionSingleFile
	PermissionCodespaces                          = permission.PermissionCodespaces
	PermissionRepositoryCustomProperties          = permission.PermissionRepositoryCustomProperties
	PermissionSecretScanningAlerts                = permission.PermissionSecretScanningAlerts
	PermissionRepositoryAdvisories                = permission.PermissionRepositoryAdvisories
	PermissionMembers                             = permission.PermissionMembers
	PermissionOrganizationAdministration          = permission.PermissionOrganizationAdministration
	PermissionTeamDiscussions                     = permission.PermissionTeamDiscussions
	PermissionOrganizationHooks                   = permission.PermissionOrganizationHooks
	PermissionOrganizationMembers                 = permission.PermissionOrganizationMembers
	PermissionOrganizationPackages                = permission.PermissionOrganizationPackages
	PermissionOrganizationSelfHostedRunners       = permission.PermissionOrganizationSelfHostedRunners
	PermissionOrganizationCustomOrgRoles          = permission.PermissionOrganizationCustomOrgRoles
	PermissionOrganizationCustomProperties        = permission.PermissionOrganizationCustomProperties
	PermissionOrganizationCustomRepositoryRoles   = permission.PermissionOrganizationCustomRepositoryRoles
	PermissionOrganizationAnnouncementBanners     = permission.PermissionOrganizationAnnouncementBanners
	PermissionOrganizationEvents                  = permission.PermissionOrganizationEvents
	PermissionOrganizationPlan                    = permission.PermissionOrganizationPlan
	PermissionOrganizationUserBlocking            = permission.PermissionOrganizationUserBlocking
	PermissionOrganizationPersonalAccessTokenReqs = permission.PermissionOrganizationPersonalAccessTokenReqs
	PermissionOrganizationPersonalAccessTokens    = permission.PermissionOrganizationPersonalAccessTokens
	PermissionOrganizationCopilot                 = permission.PermissionOrganizationCopilot
	PermissionOrganizationCodespaces              = permission.PermissionOrganizationCodespaces
	PermissionEmailAddresses                      = permission.PermissionEmailAddresses
	PermissionCodespacesLifecycleAdmin            = permission.PermissionCodespacesLifecycleAdmin
	PermissionCodespacesMetadata                  = permission.PermissionCodespacesMetadata
)

type Permissions = permission.Permissions

type permissionLayout = permission.PermissionLayout

const (
	standardPermissions      = permission.StandardPermissions
	contentsFirstPermissions = permission.ContentsFirstPermissions
	wideAgentPermissions     = permission.WideAgentPermissions
)

// hasCopilotRequestsWritePermission returns true when workflow permissions include
// copilot-requests: write. This controls whether engines should use ${{ github.token }}
// for Copilot authentication instead of requiring COPILOT_GITHUB_TOKEN.
func hasCopilotRequestsWritePermission(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.CopilotRequestsWrite()
}
