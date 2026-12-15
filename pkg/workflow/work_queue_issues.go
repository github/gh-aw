package workflow

import (
	"fmt"
	"strings"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

func workQueueProjectorPermissions() *Permissions {
	permissions := NewPermissions()
	permissions.Set(PermissionContents, PermissionWrite)
	permissions.Set(PermissionIssues, PermissionWrite)
	permissions.Set(PermissionActions, PermissionRead)
	return permissions
}

func (c *Compiler) workQueueProjectorTokenSteps(data *WorkflowData, job string) []string {
	if data.SafeOutputs == nil || data.SafeOutputs.GitHubApp == nil {
		return nil
	}
	steps := c.buildGitHubAppTokenMintStepForJob(
		job, data.SafeOutputs.GitHubApp, workQueueProjectorPermissions(), "",
		"", "Generate Work queue projector token", "work-queue-projector-token",
	)
	if job == "conclusion" {
		steps = injectStepCondition([]string{strings.Join(steps, "")}, BuildFunctionCall("always"))
	}
	return steps
}

func (c *Compiler) addWorkQueueProjectorToken(steps *[]string, data *WorkflowData, job string) {
	if usesTokenBrokerSafeOutputs(data) {
		if job == "activation" {
			*steps = append(*steps, "          github-token: ${{ steps.work-queue-activation-broker-token.outputs.token }}\n")
		} else {
			*steps = append(*steps, "          github-token: ${{ steps.safe-outputs-app-token.outputs.token }}\n")
		}
		return
	}
	if data.SafeOutputs == nil || data.SafeOutputs.GitHubApp == nil {
		c.addSafeOutputGitHubTokenForConfig(steps, data, "")
		return
	}
	token := "${{ steps.work-queue-projector-token.outputs.token }}"
	if data.SafeOutputs.GitHubApp.ShouldIgnoreMissingKey() {
		token = combineTokenExpressions(token, resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken))
	}
	*steps = append(*steps, fmt.Sprintf("          github-token: %s\n", token))
}

func (c *Compiler) workQueueIssuesEnabled(data *WorkflowData) bool {
	if !isWorkQueueEnabled(data) {
		return false
	}
	return c.compileState.features.queue.Issues != nil || data.Slices.WorkQueue.EffectiveIssues() != nil
}

// WorkQueuePolicies holds bound policies in workflow order for repository generators.
type WorkQueuePolicies []workqueueslice.Bound

// IssueMirroringEnabled reports whether any compiled workflow enables
// work queue Issue mirroring.
func (policies WorkQueuePolicies) IssueMirroringEnabled() bool {
	for _, policy := range policies {
		if policy.Issues != nil {
			return true
		}
	}
	return false
}
