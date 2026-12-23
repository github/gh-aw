package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

const steeringIssueAppTokenStepID = "steering-issue-app-token"

func isSteeringIssueEnabled(data *WorkflowData) bool {
	return data != nil && safeoutputs.SteeringEnabled(data.SafeOutputs)
}

func isSteeringIssueStaged(data *WorkflowData) bool {
	return safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged)
}

func steeringIssueApp(data *WorkflowData) *GitHubAppConfig {
	if !isSteeringIssueEnabled(data) {
		return nil
	}
	return data.SafeOutputs.GitHubApp
}

func steeringIssueFallbackToken(data *WorkflowData) string {
	return resolveSafeOutputGitHubToken(data.SafeOutputs.GitHubToken)
}

func (c *compilation) buildSteeringIssueTokenSteps(appTokens *appTokenOrigins, data *WorkflowData, jobName string, app *GitHubAppConfig, permissions *Permissions, stepName string, stepID string) ([]actions.Step, string) {
	token := steeringIssueFallbackToken(data)
	if app == nil {
		return nil, token
	}

	var steps []actions.Step
	if stepName != "" {
		steps = c.jobRefs().buildGitHubAppTokenMintStepForJob(appTokens, jobName, app, permissions, "", "", stepName, stepID)
	}
	appToken := fmt.Sprintf("${{ steps.%s.outputs.token }}", stepID)
	if app.ShouldIgnoreMissingKey() {
		return steps, combineTokenExpressions(appToken, token)
	}
	return steps, appToken
}

func (c *compilation) addActivationSteeringIssueStep(ctx *activationJobBuildContext) {
	if !isSteeringIssueEnabled(ctx.data) {
		return
	}

	permissions := tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIssues: PermissionWrite})
	tokenSteps, token := c.buildSteeringIssueTokenSteps(&ctx.appTokens,
		ctx.data,
		"activation",
		steeringIssueApp(ctx.data),
		permissions,
		"Generate GitHub App token (create steering issue)",
		steeringIssueAppTokenStepID,
	)
	ctx.addGenerated(tokenSteps...)

	ctx.steps = append(ctx.steps,
		"      - name: Create steering issue\n",
		"        id: create-steering-issue\n",
	)
	if hasMaxDailyAICGuardrail(ctx.data) {
		if ctx.data.DailyAICredits.ContinueOnError {
			ctx.steps = append(ctx.steps, "        if: steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_exceeded != 'true'\n")
		} else {
			ctx.steps = append(ctx.steps, "        if: steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_exceeded != 'true' && steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_status != 'quota_blocked'\n")
		}
	}
	ctx.steps = append(ctx.steps,
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
		"        env:\n",
	)
	ctx.steps = append(ctx.steps, buildWorkflowMetadataEnvVarsWithTrackerID(ctx.data.DisplayName, ctx.data.Source, ctx.data.TrackerID, buildLocalWorkflowSourceURL(ctx.inputs.markdownPath))...)
	ctx.steps = append(ctx.steps,
		fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", ctx.data.WorkflowID),
		"          GH_AW_ENGINE_ID: ${{ steps.generate_aw_info.outputs.engine_id }}\n",
	)
	if isModelRoutingRuntimeGuarded(ctx.data) {
		ctx.steps = append(ctx.steps, "          GH_AW_ENGINE_MODEL: ${{ "+modelRoutingInactiveInActivation+" && steps.generate_aw_info.outputs.model || '' }}\n")
	} else if ctx.data.Engine == nil || ctx.data.Engine.ModelRouting == nil {
		ctx.steps = append(ctx.steps, "          GH_AW_ENGINE_MODEL: ${{ steps.generate_aw_info.outputs.model }}\n")
	}
	if ctx.data.Engine != nil && ctx.data.Engine.Version != "" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_ENGINE_VERSION: %q\n", ctx.data.Engine.Version))
	}
	addActivationSafeOutputMessagesEnv(ctx)
	ctx.steps = append(ctx.steps,
		"        with:\n",
		fmt.Sprintf("          github-token: %s\n", token),
		"          script: |\n",
		generateGitHubScriptWithRequire("create_steering_issue.cjs"),
	)
	ctx.outputs["steering_issue_number"] = "${{ steps.create-steering-issue.outputs.issue_number }}"
	ctx.outputs["steering_issue_url"] = "${{ steps.create-steering-issue.outputs.issue_url }}"
}

func (c *compilation) buildConclusionSteeringIssueTokenSteps(appTokens *appTokenOrigins, data *WorkflowData) ([]actions.Step, string) {
	if !isSteeringIssueEnabled(data) {
		return nil, ""
	}

	app := steeringIssueApp(data)
	stepID := "safe-outputs-app-token"
	stepName := ""
	return c.buildSteeringIssueTokenSteps(appTokens, data, "conclusion", app, tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIssues: PermissionWrite}), stepName, stepID)
}

func (c *compilation) buildConclusionSteeringIssueStep(data *WorkflowData, mainJobName, token string) []string {
	if !isSteeringIssueEnabled(data) {
		return nil
	}

	stepCondition := "always()"
	envVars := []string{
		"          GH_AW_STEERING_ISSUE_NUMBER: ${{ needs.activation.outputs.steering_issue_number }}\n",
	}
	if isWorkQueueParticipant(data) {
		if workQueueRequiresAssignment(data) {
			stepCondition += fmt.Sprintf(" && job.status == 'success' && steps.worker_termination.outcome == 'success' && (needs.activation.outputs.work_queue_assignment_settled == 'true' || (needs.%s.result == 'success' && needs.safe_outputs.result == 'success'))", mainJobName)
		} else {
			stepCondition += fmt.Sprintf(" && job.status == 'success' && needs.%s.result == 'success' && needs.safe_outputs.result == 'success'", mainJobName)
		}
	} else {
		envVars = append(envVars, "          GH_AW_FAILURE_ISSUE_NUMBER: ${{ steps.handle_agent_failure.outputs.failure_issue_number }}\n")
	}
	envVars = append(envVars,
		"          GH_AW_CREATED_PR_NUMBER: ${{ needs.safe_outputs.outputs.created_pr_number }}\n",
		"          GH_AW_CREATED_PR_URL: ${{ needs.safe_outputs.outputs.created_pr_url }}\n",
		"          GH_AW_SAFE_OUTPUTS_DIR: /tmp/gh-aw\n",
		"          GH_AW_NEEDS: ${{ toJSON(needs) }}\n",
	)
	return c.buildGitHubScriptStepWithoutDownload(data, GitHubScriptStepConfig{
		StepName:      "Complete steering issue",
		StepID:        "complete_steering_issue",
		MainJobName:   mainJobName,
		CustomToken:   token,
		Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/complete_steering_issue.cjs'); await main();",
		ScriptFile:    "complete_steering_issue.cjs",
		StepCondition: stepCondition,
		CustomEnvVars: envVars,
	})
}
