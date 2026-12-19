package workflow

import (
	"strings"

	cond "github.com/github/gh-aw/pkg/workflow/conditions"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workqueue"
)

func workQueueProjectorPermissions() *Permissions {
	permissions := tokenperms.New()
	permissions.Set(PermissionContents, PermissionWrite)
	permissions.Set(PermissionIssues, PermissionWrite)
	permissions.Set(PermissionActions, PermissionRead)
	return permissions
}

func (c *compilation) workQueueProjectorTokenSteps(data *WorkflowData, job string) []string {
	if data.SafeOutputs == nil || data.SafeOutputs.GitHubApp == nil {
		return nil
	}
	app := *data.SafeOutputs.GitHubApp
	app.Owner = "${{ github.repository_owner }}"
	app.Repositories = nil
	steps := c.buildGitHubAppTokenMintStepForJob(
		job, &app, workQueueProjectorPermissions(), "",
		"", "Generate Work queue projector token", "work-queue-projector-token",
	)
	steps = append(steps[:2], append([]string{"        continue-on-error: true\n"}, steps[2:]...)...)
	if job == "conclusion" {
		steps = injectStepCondition([]string{strings.Join(steps, "")}, BuildFunctionCall("always"))
	}
	steps = append(steps,
		"      - name: Warn if Work queue projector token failed\n",
		"        if: always() && steps.work-queue-projector-token.outcome == 'failure'\n",
		"        run: echo '::warning::Work queue projector token mint failed; Issue projection will be skipped.'\n",
	)
	return steps
}

// workQueueProjectorToken is the credential a job's queue step projects Issues with.
func (c *compilerInputs) workQueueProjectorToken(data *WorkflowData, job string) string {
	if usesTokenBrokerSafeOutputs(data) {
		if job == "activation" {
			return "${{ steps.work-queue-activation-broker-token.outputs.token }}"
		}
		return "${{ steps.safe-outputs-app-token.outputs.token }}"
	}
	if data.SafeOutputs == nil || data.SafeOutputs.GitHubApp == nil {
		return resolveSafeOutputGitHubTokenForConfig(data, "", resolveSafeOutputGitHubToken, true)
	}
	token := workQueueProjectorAppToken
	if data.SafeOutputs.GitHubApp.ShouldIgnoreMissingKey() {
		fallback := cond.StripExpressionWrapper(resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken))
		token = "${{ steps.work-queue-projector-token.outcome == 'skipped' && (" + fallback + ") || steps.work-queue-projector-token.outputs.token }}"
	}
	return token
}

func workQueueProjectorTokenRequired(data *WorkflowData) bool {
	return !usesTokenBrokerSafeOutputs(data) && data.SafeOutputs != nil && data.SafeOutputs.GitHubApp != nil
}

// workQueueProjectorAppToken is the output of the step workQueueProjectorTokenSteps mints.
const workQueueProjectorAppToken = "${{ steps.work-queue-projector-token.outputs.token }}"

func workQueueIssuesConfig(data *WorkflowData) *workqueue.IssuesSettings {
	if data == nil {
		return nil
	}
	return data.EffectiveTools().WorkQueue.EffectiveIssues()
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
