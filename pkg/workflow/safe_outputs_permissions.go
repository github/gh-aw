package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var safeOutputsPermissionsLog = logger.New("workflow:safe_outputs_permissions")

// safeOutputsGlobalAppTokenMinted reports whether the consolidated safe_outputs job
// mints the global "safe-outputs-app-token" step. The step is skipped when no enabled
// handler consumes GitHub permissions from the global app (for example when staged
// handlers need no reads, or in a connector-only configuration), so token expressions that
// reference the step must fall back to a regular token in that case.
//
// This must stay in sync with buildPreambleTokenSteps, which uses the same condition
// to decide whether to emit the minting step.
func safeOutputsGlobalAppTokenMinted(safeOutputs *SafeOutputsConfig) bool {
	if safeOutputs == nil || safeOutputs.GitHubApp == nil {
		return false
	}
	return globalAppTokenNeededForPermissions(safeoutputs.PermissionsForTarget(safeOutputs, true))
}

// globalAppTokenNeededForPermissions reports whether the permission set computed for the
// global GitHub App requires minting an installation token. An explicitly empty permission
// set means no enabled handler consumes the global app, so no token is minted.
func globalAppTokenNeededForPermissions(appPermissions *Permissions) bool {
	return appPermissions == nil || len(appPermissions.Permissions) > 0
}

func buildMentionResolutionPermissions(safeOutputs *SafeOutputsConfig) *Permissions {
	permissions := tokenperms.New()
	if safeOutputs == nil {
		return permissions
	}
	if safeOutputs.AddComments != nil && safeoutputs.AddCommentTargetsEnabled(safeOutputs.AddComments) {
		// The pre-handler author lookup uses issues.get for both issue and PR targets.
		permissions.Set(PermissionIssues, PermissionRead)
		if safeOutputs.AddComments.PullRequests == nil || *safeOutputs.AddComments.PullRequests {
			permissions.Set(PermissionPullRequests, PermissionRead)
		}
	}
	if safeOutputs.Mentions != nil && len(safeOutputs.Mentions.AllowedTeams) > 0 {
		permissions.Set(PermissionMembers, PermissionRead)
	}
	return permissions
}
