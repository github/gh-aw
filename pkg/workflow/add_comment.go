package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// AddCommentConfig is a deprecated alias of AddCommentsConfig.
type AddCommentConfig = AddCommentsConfig

type AddCommentsConfig = model.AddCommentsConfig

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
	if level, ok := safeoutputs.ComputePermissionsForSafeOutputs(&outputs).Get(PermissionPullRequests); ok && level != PermissionNone {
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
