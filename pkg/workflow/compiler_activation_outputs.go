package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/goccy/go-yaml"
)

// compiler_activation_outputs contains activation outputs, artifact upload wiring, and environment assembly.

// addActivationFeedbackAndValidationSteps appends token minting, reactions, secret validation, and guidance.
func (c *compilation) addActivationFeedbackAndValidationSteps(ctx *activationJobBuildContext) error {
	data := ctx.data
	compilerActivationJobLog.Printf("Adding activation feedback/validation steps: reaction=%t, status_comment=%t, remove_label=%t, app_token_for_access=%t",
		ctx.hasReaction, ctx.hasStatusComment, ctx.shouldRemoveLabel, ctx.needsAppTokenForAccess)
	c.maybeAddActivationAppTokenMintStep(ctx)
	if hasMaxDailyAICGuardrail(data) {
		if app := data.DailyAICredits.GitHubApp; app != nil {
			ctx.addGenerated(c.jobRefs().buildDailyAICAppTokenMintStep(app))
		}
		input := dailyAICGuardrail{
			daily: data.DailyAICredits, name: data.DisplayName, id: data.WorkflowID,
			fallback: resolveActivationToken(data), limit: dailyAICLimitPtr(data),
			slash: data.Triggers.Commands.Slash.Enabled(), label: data.Triggers.Commands.Label.Enabled(),
			maxCredits: data.Budgets.MaxAICredits.Numeric,
		}
		if entry, ok := dailyAICRepoMemoryEntry(data); ok {
			input.memory = &entry
		}
		ctx.addGenerated(c.jobRefs().dailyAICGuardrailSteps(input, &ctx.appTokens)...)
		ctx.outputs["daily_ai_credits_exceeded"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_exceeded == 'true' }}"
		ctx.outputs["daily_ai_credits_guardrail_status"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_status || '' }}"
		ctx.outputs["daily_ai_credits_guardrail_error"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_error || '' }}"
		ctx.outputs["daily_ai_credits_total"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_total || '' }}"
		ctx.outputs["daily_ai_credits_estimated"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_estimated || '' }}"
		ctx.outputs["daily_ai_credits_threshold"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_threshold || '' }}"
	}
	if ctx.hasReaction {
		ctx.addGenerated(ctx.reactionStep(c.getCachedActionPin("actions/github-script")))
	}
	addActivationSecretValidationStep(ctx)
	ctx.addGenerated(activationOAuthTokenCheckStep(data.Permissions.HasCopilotRequestsWrite(), getEngineEnvOverrides(data)))
	if needsActivationHostRepoCheckout(data) {
		ctx.addGenerated(activationCrossRepoGuidanceStep())
	}
	return nil
}

func (ctx *activationJobBuildContext) addCommandAndLabelOutputs(pin string) error {
	data := ctx.data
	if data.Triggers.Commands.Slash.Enabled() {
		if ctx.preActivationJob {
			ctx.outputs["slash_command"] = fmt.Sprintf("${{ needs.%s.outputs.%s }}", string(constants.PreActivationJobName), constants.MatchedCommandOutput)
		} else {
			ctx.outputs["slash_command"] = fmt.Sprintf("${{ steps.%s.outputs.%s }}", constants.CheckCommandPositionStepID, constants.MatchedCommandOutput)
		}
	}

	if ctx.shouldRemoveLabel {
		step := activationScript(pin, "Remove trigger label", actions.StepID(constants.RemoveTriggerLabelStepID), "remove_trigger_label.cjs", ctx.customActivationToken())
		step.If = ctx.quotaCondition()
		labelNamesJSON, err := json.Marshal(data.Triggers.Commands.Label.Names)
		if err != nil {
			return fmt.Errorf("failed to marshal label-command names: %w", err)
		}
		step.SetEnv("GH_AW_LABEL_NAMES", actions.Literal(labelNamesJSON))
		ctx.addGenerated(step)
		ctx.outputs["label_command"] = fmt.Sprintf("${{ steps.%s.outputs.label_name }}", constants.RemoveTriggerLabelStepID)
	} else if ctx.hasLabelCommand {
		step := activationScript(pin, "Get trigger label name", actions.StepID(constants.GetTriggerLabelStepID), "get_trigger_label.cjs", "")
		if matched := ctx.outputs["slash_command"]; matched != "" {
			step.SetEnv("GH_AW_MATCHED_COMMAND", actions.Literal(matched))
		}
		ctx.addGenerated(step)
		ctx.outputs["label_command"] = fmt.Sprintf("${{ steps.%s.outputs.label_name }}", constants.GetTriggerLabelStepID)
		ctx.outputs["command_name"] = fmt.Sprintf("${{ steps.%s.outputs.command_name }}", constants.GetTriggerLabelStepID)
	}

	return nil
}

// configureActivationNeedsAndCondition computes and sets activation dependencies and final job condition.
// This helper mutates the context but only derives values from workflow data and has no error paths.
func (c *compilation) configureActivationNeedsAndCondition(ctx *activationJobBuildContext) {
	data := ctx.data
	compilerActivationJobLog.Printf("Configuring activation needs and condition: pre_activation=%t, has_if=%t", ctx.preActivationJob, data.If != "")
	customJobsBeforeActivation := c.getCustomJobsDependingOnPreActivation(data.Jobs)
	for _, jobName := range data.Triggers.ActivationHooks.Needs {
		if !slices.Contains(customJobsBeforeActivation, jobName) {
			customJobsBeforeActivation = append(customJobsBeforeActivation, jobName)
		}
	}
	promptReferencedJobs := c.getCustomJobsReferencedInPromptWithNoActivationDep(ctx.inputs.markdownPath, data)
	for _, jobName := range promptReferencedJobs {
		if !slices.Contains(customJobsBeforeActivation, jobName) {
			customJobsBeforeActivation = append(customJobsBeforeActivation, jobName)
			compilerActivationJobLog.Printf("Added '%s' to activation dependencies: referenced in markdown body and has no explicit needs", jobName)
		}
	}

	// Also scan engine.env values for needs.<job>.outputs.* expressions.
	// This ensures custom jobs referenced in engine.env (e.g. to override COPILOT_GITHUB_TOKEN)
	// are added as activation job dependencies so their outputs are available at activation time.
	// Only jobs with NO explicit needs are added here; jobs with explicit needs that depend on
	// pre_activation are already captured by getCustomJobsDependingOnPreActivation above.
	engineEnvJobs := ctx.inputs.getEngineEnvReferencedCustomJobsWithNoExplicitNeeds(data)
	for _, jobName := range engineEnvJobs {
		if !slices.Contains(customJobsBeforeActivation, jobName) {
			customJobsBeforeActivation = append(customJobsBeforeActivation, jobName)
			compilerActivationJobLog.Printf("Added '%s' to activation dependencies: referenced in engine.env", jobName)
		}
	}
	ctx.customJobsBeforeActivation = customJobsBeforeActivation

	if ctx.preActivationJob {
		ctx.activationNeeds = []string{string(constants.PreActivationJobName)}
		ctx.activationNeeds = append(ctx.activationNeeds, customJobsBeforeActivation...)
		activatedExpr := BuildEquals(
			BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.%s", string(constants.PreActivationJobName), constants.ActivatedOutput)),
			BuildStringLiteral("true"),
		)
		if data.If != "" && c.referencesCustomJobOutputs(data.If, data.Jobs) && len(customJobsBeforeActivation) > 0 {
			unwrappedIf := conditions.StripExpressionWrapper(data.If)
			ifExpr := &conditions.ExpressionNode{Expression: unwrappedIf}
			ctx.activationCondition = RenderCondition(BuildAnd(activatedExpr, ifExpr))
		} else if data.If != "" && !c.referencesCustomJobOutputs(data.If, data.Jobs) {
			unwrappedIf := conditions.StripExpressionWrapper(data.If)
			ifExpr := &conditions.ExpressionNode{Expression: unwrappedIf}
			ctx.activationCondition = RenderCondition(BuildAnd(activatedExpr, ifExpr))
		} else {
			ctx.activationCondition = RenderCondition(activatedExpr)
		}
	} else {
		ctx.activationNeeds = append(ctx.activationNeeds, customJobsBeforeActivation...)
		if data.If != "" && c.referencesCustomJobOutputs(data.If, data.Jobs) && len(customJobsBeforeActivation) > 0 {
			ctx.activationCondition = data.If
		} else if !c.referencesCustomJobOutputs(data.If, data.Jobs) {
			ctx.activationCondition = data.If
		}
	}

	if ctx.workflowRunRepoSafety != "" {
		ctx.activationCondition = c.combineJobIfConditions(ctx.activationCondition, ctx.workflowRunRepoSafety)
	}
}

const activationContentSlot = "activation-content"

func (ctx *activationJobBuildContext) addArtifactSteps(refs jobActionRefs, useSamples bool) {
	data := ctx.data
	base := ctx.inputs.engineConfigBaseDir(resolveActivationEngineID(data))
	inventory := hasSkillInventory(data, useSamples)
	lazy := systemPromptMode(data) != "" && lazySystemPromptSupported(data, useSamples)
	if inventory {
		ctx.addGenerated(activationSkillInventoryStep(refs.Pin("actions/github-script"), path.Join(base, "skills"), data.Skills.References, lazy))
	}
	prefix := artifactPrefixExprForActivationJob(data)
	pin := refs.StrictPin("actions/upload-artifact")
	info := actions.ActionStep{Uses: pin}
	info.Name = "Upload info artifact"
	info.If = actions.Context("success() || failure()")
	info.SetWith("name", actions.Literal(prefix+constants.InfoArtifactName.String()))
	info.SetWith("path", actions.Literal("/tmp/gh-aw/aw_info.json"))
	info.SetWith("if-no-files-found", actions.Literal("ignore"))
	ctx.addGenerated(info)
	ambient := hasAmbientFolders(data)
	if ambient {
		ctx.reserve(activationContentSlot)
		ctx.addGenerated(stageAmbientFoldersStep(data.AmbientFolders.Folders))
	}
	stage := actions.RunStep{Run: "mkdir -p /tmp/gh-aw/aw-prompts\ncp -a \"${RUNNER_TEMP}/gh-aw/aw-prompts/.\" /tmp/gh-aw/aw-prompts/\n"}
	stage.Name = "Stage prompt files for artifact upload"
	ctx.addGenerated(stage)
	if !ambient {
		ctx.reserve(activationContentSlot)
	}
	paths := []string{"/tmp/gh-aw/aw_info.json"}
	if isWorkQueueEnabled(data) {
		paths = append(paths, constants.WorkQueueSnapshotPath)
	}
	paths = append(paths,
		"/tmp/gh-aw/models.json",
		"/tmp/gh-aw/aw-prompts/prompt.txt",
		"/tmp/gh-aw/aw-prompts/system.txt",
		"/tmp/gh-aw/aw-prompts/user.txt",
		"/tmp/gh-aw/aw-prompts/prompt-template.txt",
		"/tmp/gh-aw/aw-prompts/prompt-import-tree.json",
		"/tmp/gh-aw/aw-prompts/prompt-literal-values.json",
	)
	if lazy {
		paths = append(paths, "/tmp/gh-aw/system-prompt-handoff")
	}
	paths = append(paths, "/tmp/gh-aw/"+constants.GithubRateLimitsFilename.String(), "/tmp/gh-aw/base")
	if ambient {
		paths = append(paths, "/tmp/gh-aw/ambient-folders")
	}
	if isFeatureEnabled(constants.FeatureFlag("inline-agents"), data) {
		paths = append(paths, "/tmp/gh-aw/"+path.Join(base, "agents"))
	}
	if inventory {
		paths = append(paths, "/tmp/gh-aw/"+path.Join(base, "skills"), "/tmp/gh-aw/skill_inventory.json")
	}
	upload := actions.ActionStep{Uses: pin}
	upload.Name = constants.ActivationUploadArtifactStepName
	upload.If = info.If
	upload.SetWith("name", actions.Literal(prefix+constants.ActivationArtifactName.String()))
	upload.SetWith("include-hidden-files", actions.Boolean(true))
	upload.SetWith("path", actions.Literal(strings.Join(paths, "\n")+"\n"))
	upload.SetWith("if-no-files-found", actions.Literal("ignore"))
	upload.SetWith("retention-days", actions.Number(1))
	ctx.addGenerated(upload)
}

func hasSkillInventory(data *WorkflowData, useSamples ...bool) bool {
	return data != nil && (data.Skills.Enabled() ||
		isFeatureEnabled(constants.FeatureFlag("inline-agents"), data) ||
		(systemPromptMode(data) != "" && lazySystemPromptSupported(data, useSamples...)))
}

func activationSkillInventoryStep(pin, dir string, refs []skills.Reference, lazy bool) actions.ActionStep {
	step := activationScript(pin, "Inventory installed skills", "", "skill_inventory.cjs", "")
	step.If = actions.Context("(success() || failure()) && steps.setup.outcome == 'success'")
	step.SetEnv("GH_AW_SKILL_DIR", actions.Literal(dir))
	for _, ref := range refs {
		if ref.Enabled != nil {
			step.SetEnv("GH_AW_SKILL_DECISIONS", actions.Context("steps.resolve-skills.outputs.decisions"))
			break
		}
	}
	if lazy {
		step.SetEnv("GH_AW_SYSTEM_PROMPT_MODE", actions.Context("steps.create-system-prompt.outputs.mode"))
		step.SetEnv("GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", actions.Context("steps.create-system-prompt.outputs.system_prompt_manifest_sha256"))
	}
	return step
}

func (c *compilation) addWorkQueueSnapshotStep(ctx *activationJobBuildContext) {
	if !isWorkQueueEnabled(ctx.data) {
		return
	}

	compilerActivationJobLog.Print("Adding activation-time work queue snapshot")
	broker := usesTokenBrokerSafeOutputs(ctx.data)
	if broker {
		ctx.addGenerated(c.jobRefs().buildGitHubBrokerTokenStep("work-queue-activation-broker-token")...)
	}
	token := workQueueDefaultToken
	if broker {
		token = c.workQueueProjectorToken(ctx.data, "activation")
	}
	step := workQueueStep{
		Name:  "Snapshot work queue state",
		ID:    "work_queue_snapshot",
		Uses:  c.getCachedActionPin("actions/github-script"),
		Token: token,
		Env:   workQueuePolicyEnvironment(ctx.data.EffectiveTools().WorkQueue, ctx.data.SafeOutputs, c.compileState.features.queue.PolicyJSON),
		Step:  "snapshot",
	}
	if workQueueRequiresAssignment(ctx.data) {
		step.Env = append(step.Env, workQueueStagedEnv(c.settings.trialMode, ctx.data.SafeOutputs)...)
	}
	ctx.addGenerated(step.Action())
	if broker {
		ctx.addGenerated(c.jobRefs().buildBrokerInvalidationStep(ctx.data)...)
	}
	if workQueueRequiresAssignment(ctx.data) {
		ctx.outputs[workQueueAssignmentSettledOutput] = "${{ steps.work_queue_snapshot.outputs." + workQueueAssignmentSettledOutput + " }}"
	}
}

// workQueueAssignmentSettledOutput is set by the worker snapshot when the
// dispatched assignment has no open Claim left; agent and safe-output jobs skip.
const workQueueAssignmentSettledOutput = "work_queue_assignment_settled"

// workQueueAssignmentOpenCondition gates worker jobs that must not run for a settled assignment.
func workQueueAssignmentOpenCondition() conditions.ConditionNode {
	return BuildNotEquals(BuildPropertyAccess("needs."+string(constants.ActivationJobName)+".outputs."+workQueueAssignmentSettledOutput), BuildStringLiteral("true"))
}

func isWorkQueueEnabled(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.WorkQueue().Enabled()
}

func isWorkQueueWorker(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.WorkQueue().IsWorker()
}

func workQueueRuntimeRole(data *WorkflowData) string {
	if data == nil {
		return "observer"
	}
	return data.EffectiveTools().WorkQueue.RuntimeRole(hasWorkQueueDispatchTargets(data))
}

func isWorkQueueParticipant(data *WorkflowData) bool {
	return data != nil && data.EffectiveTools().WorkQueue.IsParticipant(hasWorkQueueDispatchTargets(data))
}

func workQueueRequiresAssignment(data *WorkflowData) bool {
	return data != nil && data.EffectiveTools().WorkQueue.RequiresAssignment()
}

func (c *compilation) buildActivationEnvironment(ctx *activationJobBuildContext) string {
	if ctx.data.Triggers.RunGating.HasManualApproval() {
		compilerActivationJobLog.Print("Activation job uses manual-approval environment gate")
		manualApproval := stringutil.StripANSI(ctx.data.Triggers.RunGating.ManualApproval)
		var environmentConfig map[string]any
		if err := yaml.Unmarshal([]byte(ctx.data.Environment), &environmentConfig); err == nil {
			if environment, ok := environmentConfig["environment"].(map[string]any); ok {
				environment["name"] = manualApproval
				if updatedConfig, err := yaml.Marshal(environmentConfig); err == nil {
					return c.indentYAMLLines(string(updatedConfig), "    ")
				}
			}
		}
		return "environment: " + authorYAMLString(manualApproval)
	}
	return c.indentYAMLLines(ctx.data.Environment, "    ")
}
