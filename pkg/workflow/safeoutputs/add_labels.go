package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var addLabelsLog = logger.New("workflow:add_labels")

// Keep in sync with MAX_LABELS in actions/setup/js/constants.cjs.
const defaultMaxLabelsPerAddLabelsCall = 10

// parseAddLabelsConfig handles add-labels configuration
func (c *safeOutputDecoder) parseAddLabelsConfig(outputMap map[string]any) *model.AddLabelsConfig {
	return parseConfigScaffoldWithPostProcess(outputMap, "add-labels", addLabelsLog,
		func(err error) *model.AddLabelsConfig {
			addLabelsLog.Printf("Failed to unmarshal config: %v", err)
			// Handle null case: create empty config (allows any labels)
			addLabelsLog.Print("Using empty configuration (allows any labels)")
			return &model.AddLabelsConfig{}
		},
		func(config *model.AddLabelsConfig) {
			addLabelsLog.Printf("Parsed configuration: allowed_count=%d, blocked_count=%d, target=%s", len(config.Allowed), len(config.Blocked), config.Target)
		})
}

// buildAddLabelsPermissions computes the permissions for add_labels based on config.
// Issues: nil or true → issues:write (default: true)
// PullRequests: nil or true → pull-requests:write (default: true)
func buildAddLabelsPermissions(config *model.AddLabelsConfig) *permission.Permissions {
	permMap := map[permission.PermissionScope]permission.PermissionLevel{}
	if config == nil || config.Issues == nil || *config.Issues {
		permMap[permission.PermissionIssues] = permission.PermissionWrite
	}
	if config == nil || config.PullRequests == nil || *config.PullRequests {
		permMap[permission.PermissionPullRequests] = permission.PermissionWrite
	}
	return permissions.NewFromMap(permMap)
}
