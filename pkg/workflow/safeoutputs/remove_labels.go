package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var removeLabelsLog = logger.New("workflow:remove_labels")

// parseRemoveLabelsConfig handles remove-labels configuration
func (c *safeOutputDecoder) parseRemoveLabelsConfig(outputMap map[string]any) *model.RemoveLabelsConfig {
	return parseConfigScaffoldWithPostProcess(outputMap, "remove-labels", removeLabelsLog,
		func(err error) *model.RemoveLabelsConfig {
			removeLabelsLog.Printf("Failed to unmarshal config: %v", err)
			removeLabelsLog.Print("Using fail-closed fallback configuration due to parse error")
			issuesDisabled := false
			pullRequestsDisabled := false
			return &model.RemoveLabelsConfig{
				Issues:       &issuesDisabled,
				PullRequests: &pullRequestsDisabled,
			}
		},
		func(config *model.RemoveLabelsConfig) {
			removeLabelsLog.Printf("Parsed configuration: allowed_count=%d, blocked_count=%d, target=%s", len(config.Allowed), len(config.Blocked), config.Target)
		})
}

// buildRemoveLabelsPermissions computes the permissions for remove_labels based on config.
func buildRemoveLabelsPermissions(config *model.RemoveLabelsConfig) *model.Permissions {
	permMap := map[model.PermissionScope]model.PermissionLevel{}
	if config == nil || config.Issues == nil || *config.Issues {
		permMap[model.PermissionIssues] = model.PermissionWrite
	}
	if config == nil || config.PullRequests == nil || *config.PullRequests {
		permMap[model.PermissionPullRequests] = model.PermissionWrite
	}
	return permissions.NewFromMap(permMap)
}
