package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
)

var addCommentLog = logger.New("workflow:add_comment")

// AddCommentConfig is a deprecated alias of AddCommentsConfig.
type AddCommentConfig = AddCommentsConfig

// AddCommentsConfig holds configuration for creating GitHub issue/PR comments from agent output
type AddCommentsConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	MaxLinks               int      `yaml:"max-links,omitempty"`                 // Maximum URLs in agent content (default: 50); generated metadata is excluded
	CollapseData           *bool    `yaml:"collapse-data,omitempty"`             // Render structured data in a collapsed details block instead of visible JSON
	Target                 string   `yaml:"target,omitempty"`                    // Target for comments: "triggering" (default), "*" (any issue), or explicit issue number
	TargetRepoSlug         string   `yaml:"target-repo,omitempty"`               // Target repository in format "owner/repo" for cross-repository comments
	AllowedRepos           []string `yaml:"allowed-repos,omitempty"`             // List of additional repositories that comments can be added to (additionally to the target-repo)
	AllowedCommentIDs      []string `yaml:"allows-comment-ids,omitempty"`        // Trusted allowlist of issue/PR comment IDs the agent may update when target is "*"
	HideOlderComments      *string  `yaml:"hide-older-comments,omitempty"`       // When true, minimizes/hides all previous comments from the same workflow before creating the new comment
	ReplaceOlderComments   *string  `yaml:"replace-older-comments,omitempty"`    // When true, updates the newest matching issue or PR comment instead of creating one
	HideOlderCommentsMatch []string `yaml:"hide-older-comments-match,omitempty"` // Internal list populated from hide-older-comments.match and passed to the JS handler as exact workflow ID matches
	AllowedReasons         []string `yaml:"allowed-reasons,omitempty"`           // List of allowed reasons for hiding older comments (default: all reasons allowed)
	Issues                 *bool    `yaml:"issues,omitempty"`                    // When false, excludes issues:write permission and issues from event condition. Default (nil or true) includes issues:write.
	PullRequests           *bool    `yaml:"pull-requests,omitempty"`             // When false, excludes pull-requests:write permission and PRs from event condition. Default (nil or true) includes pull-requests:write.
	Discussions            *bool    `yaml:"discussions,omitempty"`               // When true, includes discussions:write permission. Default (nil or false) excludes discussions:write.
}

// parseCommentsConfig handles add-comment configuration
func (c *Compiler) parseCommentsConfig(outputMap map[string]any) *AddCommentsConfig {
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
			if !isExpression(enabled) {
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
	return NewPermissionsFromMap(permMap)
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
