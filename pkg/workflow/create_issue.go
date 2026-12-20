package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"slices"
)

type CreateIssuesConfig = model.CreateIssuesConfig

// hasCopilotAssignee checks if "copilot" is in the assignees list
func hasCopilotAssignee(assignees []string) bool {
	return slices.Contains(assignees, "copilot")
}
