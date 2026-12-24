package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type DispatchWorkflowConfig = model.DispatchWorkflowConfig

func warnWorkflowRunDispatchToken(report *diagnostics.Reporter, data *WorkflowData, markdownPath string) {
	outputs := data.SafeOutputs
	if !data.Triggers.WorkflowRun || outputs == nil || !safeoutputs.IsSafeOutputHandlerEnabledAndUnstaged(outputs, "DispatchWorkflow") {
		return
	}

	dispatch := outputs.DispatchWorkflow
	workQueue := data.EffectiveTools().WorkQueue.Enabled()
	token := dispatch.GitHubToken
	if !workQueue {
		token = safeoutputs.ResolveHandlerGitHubToken(dispatch.GitHubApp, "dispatch-workflow", token)
	}
	if token == "" {
		if outputs.TokenBroker || (outputs.GitHubApp != nil && !outputs.GitHubApp.IgnoreIfMissing) {
			return
		}
		token = resolveSafeOutputGitHubToken(outputs.GitHubToken)
	}
	token = strings.TrimSpace(token)
	conditionalFallback := strings.Contains(token, "secrets.GH_AW_GITHUB_TOKEN") && strings.Contains(token, "secrets.GITHUB_TOKEN")
	if !isGitHubActionsToken(token) && !conditionalFallback && !strings.Contains(token, "secrets.GITHUB_TOKEN") {
		return
	}

	source := "safe-outputs.dispatch-workflow"
	if workQueue {
		source += " with tools.work-queue"
	}
	tokenDescription := "the configured GITHUB_TOKEN"
	if conditionalFallback {
		tokenDescription = "the `GH_AW_GITHUB_TOKEN` fallback, which uses `GITHUB_TOKEN` when that secret is unset"
	}
	appSetting := "safe-outputs.dispatch-workflow.github-app"
	if workQueue {
		appSetting = "safe-outputs.github-app (global; handler-level Apps are minted after work-queue controls)"
	}
	message := "When on.workflow_run triggers " + source + " with " + tokenDescription + ", downstream workflow_run events may be suppressed. " +
		"Configure " + appSetting + " or set safe-outputs.dispatch-workflow.github-token to a personal access token with Actions: write."
	if conditionalFallback {
		message += " Alternatively, set the GH_AW_GITHUB_TOKEN secret to a PAT with Actions: write."
	}
	report.Warning(formatCompilerMessage(markdownPath, "warning", message))
}
