package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var removeLabelsLog = logger.New("workflow:remove_labels")

type RemoveLabelsConfig = model.RemoveLabelsConfig

// parseRemoveLabelsConfig handles remove-labels configuration
func (c *safeOutputDecoder) parseRemoveLabelsConfig(outputMap map[string]any) *RemoveLabelsConfig {
	return parseConfigScaffoldWithPostProcess(outputMap, "remove-labels", removeLabelsLog,
		func(err error) *RemoveLabelsConfig {
			removeLabelsLog.Printf("Failed to unmarshal config: %v", err)
			removeLabelsLog.Print("Using fail-closed fallback configuration due to parse error")
			issuesDisabled := false
			pullRequestsDisabled := false
			return &RemoveLabelsConfig{
				Issues:       &issuesDisabled,
				PullRequests: &pullRequestsDisabled,
			}
		},
		func(config *RemoveLabelsConfig) {
			removeLabelsLog.Printf("Parsed configuration: allowed_count=%d, blocked_count=%d, target=%s", len(config.Allowed), len(config.Blocked), config.Target)
		})
}

// buildRemoveLabelsPermissions computes the permissions for remove_labels based on config.
func buildRemoveLabelsPermissions(config *RemoveLabelsConfig) *Permissions {
	permMap := map[PermissionScope]PermissionLevel{}
	if config == nil || config.Issues == nil || *config.Issues {
		permMap[PermissionIssues] = PermissionWrite
	}
	if config == nil || config.PullRequests == nil || *config.PullRequests {
		permMap[PermissionPullRequests] = PermissionWrite
	}
	return permissions.NewFromMap(permMap)
}

func validateRemoveLabelsPermissions(config *SafeOutputsConfig) error {
	if config == nil || config.RemoveLabels == nil {
		return nil
	}
	c := config.RemoveLabels
	if c.Issues != nil && !*c.Issues && c.PullRequests != nil && !*c.PullRequests {
		return errors.New("safe-outputs.remove-labels: at least one of 'issues' or 'pull-requests' must be enabled")
	}
	return nil
}
