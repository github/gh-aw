package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
)

func validateSteeringIssue(data *WorkflowData) error {
	if data == nil || data.SafeOutputs == nil || !data.SafeOutputs.Steer {
		return nil
	}

	if isTemplatableStagedExpression(data.SafeOutputs.Staged) {
		return errors.New("safe-outputs.steer cannot be combined with an expression-valued staged option")
	}
	if isSteeringIssueStaged(data.SafeOutputs) {
		return nil
	}
	if data.SafeOutputs.FailureIssueRepo != "" {
		return errors.New("safe-outputs.steer cannot be combined with safe-outputs.failure-issue-repo because the steering issue is reused for failure reporting")
	}
	return nil
}

func validateSteeringIssuePermissions(data *WorkflowData, permissions *Permissions) error {
	if !isSteeringIssueEnabled(data.SafeOutputs) {
		return nil
	}
	if permissions == nil {
		return errors.New("safe-outputs.steer requires issues: read, which is required to read steering issue comments")
	}
	level, ok := permissions.Get(PermissionIssues)
	if !ok || (level != PermissionRead && level != PermissionWrite) {
		return errors.New("safe-outputs.steer requires issues: read, which is required to read steering issue comments")
	}
	return nil
}

// isTemplatableStagedExpression reports whether a staged value is a GitHub Actions
// expression that can only be resolved at runtime.
func isTemplatableStagedExpression(value *TemplatableBool) bool {
	return value != nil && conditions.IsExpression(value.String())
}

type CreatePullRequestReviewConfig = model.CreatePullRequestReviewConfig

type CreatePullRequestsConfig = model.CreatePullRequestsConfig
