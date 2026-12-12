package workflow

import (
	"fmt"
	"strings"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

type WorkQueueIssuesConfig = workqueueslice.IssuesConfig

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

func workQueueIssuesConfig(data *WorkflowData) *WorkQueueIssuesConfig {
	if data == nil {
		return nil
	}
	return data.Slices.WorkQueue.EffectiveIssues()
}

// WorkQueueIssueMirroringEnabled reports whether any compiled workflow enables
// work queue Issue mirroring.
func WorkQueueIssueMirroringEnabled(workflowDataList []*WorkflowData) bool {
	for _, data := range workflowDataList {
		if workQueueIssuesConfig(data) != nil {
			return true
		}
	}
	return false
}
