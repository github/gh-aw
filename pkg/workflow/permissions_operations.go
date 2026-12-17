package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// SortPermissionScopes sorts a slice of PermissionScope in place using Go's standard library sort
func SortPermissionScopes(s []PermissionScope) {
	slices.SortFunc(s, func(a, b PermissionScope) int {
		switch {
		case string(a) < string(b):
			return -1
		case string(a) > string(b):
			return 1
		default:
			return 0
		}
	})
}

// hasCopilotRequestsWritePermission returns true when workflow permissions include
// copilot-requests: write. This controls whether engines should use ${{ github.token }}
// for Copilot authentication instead of requiring COPILOT_GITHUB_TOKEN.
func hasCopilotRequestsWritePermission(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.CopilotRequestsWrite()
}

// HasCopilotRequestsWriteFromFrontmatter returns true when the frontmatter permissions map
// includes copilot-requests: write. It is the frontmatter-map counterpart of the unexported
// hasCopilotRequestsWritePermission in this file (which operates on *WorkflowData) and exists
// so that callers outside this package (e.g. pkg/cli) can perform the same check without
// duplicating the frontmatter-to-Permissions conversion logic.
func HasCopilotRequestsWriteFromFrontmatter(frontmatter map[string]any) bool {
	if frontmatter == nil {
		return false
	}
	permissionsValue, ok := frontmatter["permissions"]
	if !ok {
		return false
	}
	return NewPermissionsParserFromValue(permissionsValue).ToPermissions().HasCopilotRequestsWrite()
}

type permissionLayout = model.PermissionLayout

const (
	standardPermissions      = model.StandardPermissions
	contentsFirstPermissions = model.ContentsFirstPermissions
	wideAgentPermissions     = model.WideAgentPermissions
)
