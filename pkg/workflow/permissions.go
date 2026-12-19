package workflow

import "github.com/github/gh-aw/pkg/workflow/model"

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

type Permissions = model.Permissions

type permissionLayout = model.PermissionLayout

const (
	standardPermissions      = model.StandardPermissions
	contentsFirstPermissions = model.ContentsFirstPermissions
	wideAgentPermissions     = model.WideAgentPermissions
)

// hasCopilotRequestsWritePermission returns true when workflow permissions include
// copilot-requests: write. This controls whether engines should use ${{ github.token }}
// for Copilot authentication instead of requiring COPILOT_GITHUB_TOKEN.
func hasCopilotRequestsWritePermission(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.CopilotRequestsWrite()
}
