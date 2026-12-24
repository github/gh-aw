package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

const steeringIssueAppTokenStepID = "steering-issue-app-token"

func isSteeringIssueEnabled(outputs *SafeOutputsConfig) bool {
	return safeoutputs.SteeringEnabled(outputs)
}

func isSteeringIssueStaged(outputs *SafeOutputsConfig) bool {
	return safeoutputs.TemplatableBoolIsTrue(outputs.Staged)
}

func steeringIssueApp(outputs *SafeOutputsConfig) *GitHubAppConfig {
	if !isSteeringIssueEnabled(outputs) {
		return nil
	}
	return outputs.GitHubApp
}

func steeringIssueFallbackToken(outputs *SafeOutputsConfig) string {
	return resolveSafeOutputGitHubToken(outputs.GitHubToken)
}

func (refs jobActionRefs) buildSteeringIssueTokenSteps(appTokens *appTokenOrigins, data *WorkflowData, jobName string, app *GitHubAppConfig, permissions *Permissions, stepName string, stepID string) ([]actions.Step, string) {
	token := steeringIssueFallbackToken(data.SafeOutputs)
	if app == nil {
		return nil, token
	}

	var steps []actions.Step
	if stepName != "" {
		steps = refs.buildGitHubAppTokenMintStepForJob(appTokens, jobName, app, permissions, "", "", stepName, stepID)
	}
	appToken := fmt.Sprintf("${{ steps.%s.outputs.token }}", stepID)
	if app.ShouldIgnoreMissingKey() {
		return steps, combineTokenExpressions(appToken, token)
	}
	return steps, appToken
}

func (refs jobActionRefs) activationSteeringIssueSteps(ctx *activationJobBuildContext) ([]actions.Step, error) {
	if !isSteeringIssueEnabled(ctx.data.SafeOutputs) {
		return nil, nil
	}
	permissions := tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIssues: PermissionWrite})
	tokenSteps, token := refs.buildSteeringIssueTokenSteps(&ctx.appTokens,
		ctx.data,
		"activation",
		steeringIssueApp(ctx.data.SafeOutputs),
		permissions,
		"Generate GitHub App token (create steering issue)",
		steeringIssueAppTokenStepID,
	)
	step := activationScript(refs.Pin("actions/github-script"), "Create steering issue", "create-steering-issue", "create_steering_issue.cjs", token)
	if ctx.data.DailyAICredits.GuardrailEnabled() {
		condition := "steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_exceeded != 'true'"
		if !ctx.data.DailyAICredits.ContinueOnError {
			condition += " && steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_status != 'quota_blocked'"
		}
		step.If = actions.Context(condition)
	}
	for _, entry := range buildWorkflowMetadataEnvVarsWithTrackerID(ctx.data.DisplayName, ctx.data.Source, ctx.data.TrackerID, buildLocalWorkflowSourceURL(ctx.inputs.markdownPath)) {
		step.SetEnv(entry.key, actions.Literal(entry.value))
	}
	step.SetEnv("GH_AW_WORKFLOW_ID", actions.Literal(ctx.data.WorkflowID))
	step.SetEnv("GH_AW_ENGINE_ID", actions.Context("steps.generate_aw_info.outputs.engine_id"))
	if isModelRoutingRuntimeGuarded(ctx.data) {
		step.SetEnv("GH_AW_ENGINE_MODEL", actions.Context(modelRoutingInactiveInActivation+" && steps.generate_aw_info.outputs.model || ''"))
	} else if ctx.data.Engine == nil || ctx.data.Engine.ModelRouting == nil {
		step.SetEnv("GH_AW_ENGINE_MODEL", actions.Context("steps.generate_aw_info.outputs.model"))
	}
	if ctx.data.Engine != nil && ctx.data.Engine.Version != "" {
		step.SetEnv("GH_AW_ENGINE_VERSION", actions.Literal(ctx.data.Engine.Version))
	}
	if err := setActivationMessages(&step, ctx.data.SafeOutputs); err != nil {
		return nil, err
	}
	ctx.outputs["steering_issue_number"] = "${{ steps.create-steering-issue.outputs.issue_number }}"
	ctx.outputs["steering_issue_url"] = "${{ steps.create-steering-issue.outputs.issue_url }}"
	return append(tokenSteps, step), nil
}

func (c *compilation) buildConclusionSteeringIssueTokenSteps(appTokens *appTokenOrigins, data *WorkflowData) ([]actions.Step, string) {
	if !isSteeringIssueEnabled(data.SafeOutputs) {
		return nil, ""
	}

	app := steeringIssueApp(data.SafeOutputs)
	stepID := "safe-outputs-app-token"
	stepName := ""
	return c.jobRefs().buildSteeringIssueTokenSteps(appTokens, data, "conclusion", app, tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIssues: PermissionWrite}), stepName, stepID)
}

func (c *compilation) buildConclusionSteeringIssueStep(data *WorkflowData, mainJobName, token string) actions.Step {
	if !isSteeringIssueEnabled(data.SafeOutputs) {
		return nil
	}

	stepCondition := "always()"
	envVars := scriptEnv{{"GH_AW_STEERING_ISSUE_NUMBER", "${{ needs.activation.outputs.steering_issue_number }}"}}
	if isWorkQueueParticipant(data) {
		if workQueueRequiresAssignment(data) {
			stepCondition += fmt.Sprintf(" && job.status == 'success' && steps.worker_termination.outcome == 'success' && (needs.activation.outputs.work_queue_assignment_settled == 'true' || (needs.%s.result == 'success' && needs.safe_outputs.result == 'success'))", mainJobName)
		} else {
			stepCondition += fmt.Sprintf(" && job.status == 'success' && needs.%s.result == 'success' && needs.safe_outputs.result == 'success'", mainJobName)
		}
	} else {
		envVars.add("GH_AW_FAILURE_ISSUE_NUMBER", "${{ steps.handle_agent_failure.outputs.failure_issue_number }}")
	}
	envVars.output("GH_AW_CREATED_PR_NUMBER", "safe_outputs", "created_pr_number")
	envVars.output("GH_AW_CREATED_PR_URL", "safe_outputs", "created_pr_url")
	envVars.add("GH_AW_SAFE_OUTPUTS_DIR", "/tmp/gh-aw")
	envVars.add("GH_AW_NEEDS", "${{ toJSON(needs) }}")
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
