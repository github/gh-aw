package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var addCommentLog = logger.New("workflow:add_comment")

// AddCommentConfig is a deprecated alias of AddCommentsConfig.
type AddCommentConfig = AddCommentsConfig

type AddCommentsConfig = model.AddCommentsConfig

// parseCommentsConfig handles add-comment configuration
func (c *safeOutputDecoder) parseCommentsConfig(outputMap map[string]any) *AddCommentsConfig {
	if _, exists := outputMap["add-comment"]; !exists {
		return nil
	}

	// Get config data for pre-processing before YAML unmarshaling
	configData, ok := outputMap["add-comment"].(map[string]any)
	if !ok {
		configData = nil
	}

	if err := preprocessHideOlderCommentsConfig(configData, addCommentLog); err != nil {
		addCommentLog.Printf("Invalid hide-older-comments configuration: %v", err)
		return nil
	}

	// Pre-process templatable bool fields
	if err := preprocessBoolFieldAsString(configData, "hide-older-comments", addCommentLog); err != nil {
		addCommentLog.Printf("Invalid hide-older-comments value: %v", err)
		return nil
	}
	if err := preprocessBoolFieldAsString(configData, "replace-older-comments", addCommentLog); err != nil {
		addCommentLog.Printf("Invalid replace-older-comments value: %v", err)
		return nil
	}
	if err := preprocessBoolFieldAsString(configData, "footer", addCommentLog); err != nil {
		addCommentLog.Printf("Invalid footer value: %v", err)
		return nil
	}

	// Pre-process templatable int fields
	if err := preprocessIntFieldAsString(configData, "max", addCommentLog); err != nil {
		addCommentLog.Printf("Invalid max value: %v", err)
		return nil
	}

	// Pre-process list fields that also accept a GitHub Actions expression string.
	if err := preprocessStringArrayFieldAsTemplatable(configData, "allowed-repos", addCommentLog); err != nil {
		addCommentLog.Printf("Invalid allowed-repos value: %v", err)
		return nil
	}
	if err := preprocessStringArrayFieldAsTemplatable(configData, "allows-comment-ids", addCommentLog); err != nil {
		addCommentLog.Printf("Invalid allows-comment-ids value: %v", err)
		return nil
	}

	// Pre-process target field if numeric
	preprocessTargetFieldAsString(configData, addCommentLog)

	return parseConfigScaffoldWithPostProcess(outputMap, "add-comment", addCommentLog,
		func(err error) *AddCommentsConfig {
			addCommentLog.Printf("Failed to unmarshal config: %v", err)
			// For backward compatibility, handle nil/empty config
			return &AddCommentsConfig{}
		},
		func(config *AddCommentsConfig) {
			// Set default max if not specified
			if config.Max == nil {
				config.Max = defaultIntStr(1)
			}
		})
}

func preprocessHideOlderCommentsConfig(configData map[string]any, debugLog *logger.Logger) error {
	if configData == nil {
		return nil
	}

	raw, exists := configData["hide-older-comments"]
	if !exists || raw == nil {
		return nil
	}

	objectConfig, ok := raw.(map[string]any)
	if !ok {
		return nil
	}

	if enabledRaw, hasEnabled := objectConfig["enabled"]; hasEnabled {
		switch enabled := enabledRaw.(type) {
		case bool:
			configData["hide-older-comments"] = enabled
		case string:
			if !conditions.IsExpression(enabled) {
				return fmt.Errorf("field %q must be a boolean or a GitHub Actions expression", "hide-older-comments.enabled")
			}
			configData["hide-older-comments"] = enabled
		default:
			return fmt.Errorf("field %q must be a boolean or a GitHub Actions expression", "hide-older-comments.enabled")
		}
	} else {
		configData["hide-older-comments"] = true
	}

	if matchRaw, hasMatch := objectConfig["match"]; hasMatch {
		configData["hide-older-comments-match"] = parseStringSliceAny(matchRaw, debugLog)
	}

	return nil
}

// buildAddCommentPermissions computes the permissions for the add_comment job based on config.
// Issues: nil or true → issues:write (default: true)
// PullRequests: nil or true → pull-requests:write (default: true)
// Discussions: true → discussions:write (default: false)
func buildAddCommentPermissions(config *AddCommentsConfig) *Permissions {
	permMap := map[PermissionScope]PermissionLevel{}
	if config == nil || config.Issues == nil || *config.Issues {
		permMap[PermissionIssues] = PermissionWrite
	}
	if config == nil || config.PullRequests == nil || *config.PullRequests {
		permMap[PermissionPullRequests] = PermissionWrite
	}
	if config != nil && config.Discussions != nil && *config.Discussions {
		permMap[PermissionDiscussions] = PermissionWrite
	}
	return permissions.NewFromMap(permMap)
}

// addCommentHasKnownIssueTarget recognizes issue-only comments without assuming that
// an issue_comment event or an untyped reusable-workflow context refers to an issue.
// Explicit PR triggers still need their lifecycle and failure-diagnostic reads.
func addCommentHasKnownIssueTarget(data *WorkflowData) bool {
	if data.SafeOutputs == nil || data.SafeOutputs.AddComments == nil {
		return false
	}
	config := data.SafeOutputs.AddComments
	if config.PullRequests == nil || *config.PullRequests ||
		(config.Issues != nil && !*config.Issues) ||
		(config.Discussions != nil && *config.Discussions) {
		return false
	}
	outputs := *data.SafeOutputs
	outputs.TokenBroker = false
	if level, ok := ComputePermissionsForSafeOutputs(&outputs).Get(PermissionPullRequests); ok && level != PermissionNone {
		return false
	}
	if onSectionHasAnyTrigger(data.Triggers.YAML, "pull_request", "pull_request_target", "pull_request_review", "pull_request_review_comment", "issue_comment", "workflow_call") {
		return false
	}
	switch config.Target {
	case "*":
		return false
	case "", "triggering":
		return onSectionHasAnyTrigger(data.Triggers.YAML, "issues")
	default:
		return true
	}
}
