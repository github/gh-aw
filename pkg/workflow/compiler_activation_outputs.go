package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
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
		ctx.steps = append(ctx.steps, c.buildActivationDailyAICGuardrailStep(&ctx.appTokens, data)...)
		ctx.outputs["daily_ai_credits_exceeded"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_exceeded == 'true' }}"
		ctx.outputs["daily_ai_credits_guardrail_status"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_status || '' }}"
		ctx.outputs["daily_ai_credits_guardrail_error"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_error || '' }}"
		ctx.outputs["daily_ai_credits_total"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_total || '' }}"
		ctx.outputs["daily_ai_credits_estimated"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_estimated || '' }}"
		ctx.outputs["daily_ai_credits_threshold"] = "${{ steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_threshold || '' }}"
	}
	c.addActivationReactionStep(ctx)
	c.addActivationSecretValidationStep(ctx)
	c.addActivationOAuthTokenCheckStep(ctx)
	c.addActivationCrossRepoGuidanceStep(ctx)
	return nil
}

// addActivationCommandAndLabelOutputs appends slash-command and label-command output steps.
func (c *compilation) addActivationCommandAndLabelOutputs(ctx *activationJobBuildContext) error {
	data := ctx.data

	if data.Triggers.Commands.Slash.Enabled() {
		if ctx.preActivationJob {
			ctx.outputs["slash_command"] = fmt.Sprintf("${{ needs.%s.outputs.%s }}", string(constants.PreActivationJobName), constants.MatchedCommandOutput)
		} else {
			ctx.outputs["slash_command"] = fmt.Sprintf("${{ steps.%s.outputs.%s }}", constants.CheckCommandPositionStepID, constants.MatchedCommandOutput)
		}
	}

	if ctx.shouldRemoveLabel {
		compilerActivationJobLog.Print("Adding remove-trigger-label step for label-command workflow")
		ctx.steps = append(ctx.steps, "      - name: Remove trigger label\n")
		ctx.steps = append(ctx.steps, fmt.Sprintf("        id: %s\n", constants.RemoveTriggerLabelStepID))
		ctx.steps = appendDailyAICQuotaStepIf(ctx.steps, data)
		ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
		ctx.steps = append(ctx.steps, "        env:\n")
		labelNamesJSON, err := json.Marshal(data.Triggers.Commands.Label.Names)
		if err != nil {
			return fmt.Errorf("failed to marshal label-command names: %w", err)
		}
		ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_LABEL_NAMES", string(labelNamesJSON)))
		ctx.steps = append(ctx.steps, "        with:\n")
		labelToken := c.resolveActivationToken(data)
		if labelToken != "${{ secrets.GITHUB_TOKEN }}" {
			ctx.steps = append(ctx.steps, fmt.Sprintf("          github-token: %s\n", labelToken))
		}
		ctx.steps = append(ctx.steps, "          script: |\n")
		ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("remove_trigger_label.cjs"))
		ctx.outputs["label_command"] = fmt.Sprintf("${{ steps.%s.outputs.label_name }}", constants.RemoveTriggerLabelStepID)
	} else if ctx.hasLabelCommand {
		compilerActivationJobLog.Print("Adding get-trigger-label step for label-command workflow")
		ctx.steps = append(ctx.steps, "      - name: Get trigger label name\n")
		ctx.steps = append(ctx.steps, fmt.Sprintf("        id: %s\n", constants.GetTriggerLabelStepID))
		ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
		if data.Triggers.Commands.Slash.Enabled() {
			ctx.steps = append(ctx.steps, "        env:\n")
			if ctx.preActivationJob {
				ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_MATCHED_COMMAND: ${{ needs.%s.outputs.%s }}\n", string(constants.PreActivationJobName), constants.MatchedCommandOutput))
			} else {
				ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_MATCHED_COMMAND: ${{ steps.%s.outputs.%s }}\n", constants.CheckCommandPositionStepID, constants.MatchedCommandOutput))
			}
		}
		ctx.steps = append(ctx.steps, "        with:\n")
		ctx.steps = append(ctx.steps, "          script: |\n")
		ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("get_trigger_label.cjs"))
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

// addActivationArtifactUploadStep appends the activation artifact upload step for downstream jobs.
func (c *compilation) addActivationArtifactUploadStep(ctx *activationJobBuildContext) {
	compilerActivationJobLog.Print("Adding activation artifact upload step")
	engineID := resolveActivationEngineID(ctx.data)
	skillInventoryEnabled := hasSkillInventory(ctx.data, c.settings.effectiveUseSamples(ctx.data))
	if skillInventoryEnabled {
		c.addActivationSkillInventoryStep(ctx, engineID)
	}
	c.addActivationInfoArtifactUploadStep(ctx)
	activationArtifactName := artifactPrefixExprForActivationJob(ctx.data) + constants.ActivationArtifactName.String()
	ambient := generateStageAmbientFoldersStep(ctx.data)
	if len(ambient) > 0 {
		ctx.contentSlot = jobsteps.Slot{Name: activationContentSlot, Before: len(ctx.steps)}
		ctx.steps = append(ctx.steps, ambient...)
	}
	ctx.steps = append(ctx.steps,
		"      - name: Stage prompt files for artifact upload\n",
		"        run: |\n",
		"          mkdir -p /tmp/gh-aw/aw-prompts\n",
		"          cp -a \"${RUNNER_TEMP}/gh-aw/aw-prompts/.\" /tmp/gh-aw/aw-prompts/\n",
	)
	if len(ambient) == 0 {
		ctx.contentSlot = jobsteps.Slot{Name: activationContentSlot, Before: len(ctx.steps)}
	}
	ctx.steps = append(ctx.steps, "      - name: "+constants.ActivationUploadArtifactStepName+"\n")
	ctx.steps = append(ctx.steps, "        if: success() || failure()\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          name: %s\n", activationArtifactName))
	ctx.steps = append(ctx.steps, "          include-hidden-files: true\n")
	ctx.steps = append(ctx.steps, "          path: |\n")
	// Keep aw_info.json in activation for fallback downloads from workflows created
	// before the compact info artifact was available.
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw_info.json\n")
	if isWorkQueueEnabled(ctx.data) {
		ctx.steps = append(ctx.steps, "            "+constants.WorkQueueSnapshotPath+"\n")
	}

	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/models.json\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw-prompts/prompt.txt\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw-prompts/system.txt\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw-prompts/user.txt\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw-prompts/prompt-template.txt\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw-prompts/prompt-import-tree.json\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/aw-prompts/prompt-literal-values.json\n")
	if systemPromptMode(ctx.data) != "" && lazySystemPromptSupported(ctx.data, c.settings.effectiveUseSamples(ctx.data)) {
		ctx.steps = append(ctx.steps, "            /tmp/gh-aw/system-prompt-handoff\n")
	}
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/"+constants.GithubRateLimitsFilename.String()+"\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/base\n")
	if hasAmbientFolders(ctx.data) {
		ctx.steps = append(ctx.steps, "            /tmp/gh-aw/ambient-folders\n")
	}
	// Include the engine-specific sub-agent staging directory only when inline agents are enabled.
	if isFeatureEnabled(constants.FeatureFlag("inline-agents"), ctx.data) {
		subAgentDir := path.Join(ctx.inputs.engineConfigBaseDir(engineID), "agents")
		ctx.steps = append(ctx.steps, fmt.Sprintf("            /tmp/gh-aw/%s\n", subAgentDir))
	}
	if skillInventoryEnabled {
		skillDir := path.Join(ctx.inputs.engineConfigBaseDir(engineID), "skills")
		ctx.steps = append(ctx.steps, fmt.Sprintf("            /tmp/gh-aw/%s\n", skillDir))
		ctx.steps = append(ctx.steps, "            /tmp/gh-aw/skill_inventory.json\n")
	}
	ctx.steps = append(ctx.steps, "          if-no-files-found: ignore\n")
	ctx.steps = append(ctx.steps, "          retention-days: 1\n")
}

func hasSkillInventory(data *WorkflowData, useSamples ...bool) bool {
	return data != nil && (data.Skills.Enabled() ||
		isFeatureEnabled(constants.FeatureFlag("inline-agents"), data) ||
		(systemPromptMode(data) != "" && lazySystemPromptSupported(data, useSamples...)))
}

func (c *compilation) addActivationSkillInventoryStep(ctx *activationJobBuildContext, engineID string) {
	skillDir := path.Join(ctx.inputs.engineConfigBaseDir(engineID), "skills")
	ctx.steps = append(ctx.steps,
		"      - name: Inventory installed skills\n",
		"        if: (success() || failure()) && steps.setup.outcome == 'success'\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
		"        env:\n",
		formatYAMLEnv("          ", "GH_AW_SKILL_DIR", skillDir),
	)
	for _, ref := range ctx.data.Skills.References {
		if ref.Enabled != nil {
			ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_SKILL_DECISIONS", "${{ steps.resolve-skills.outputs.decisions }}"))
			break
		}
	}
	if systemPromptMode(ctx.data) != "" && lazySystemPromptSupported(ctx.data, c.settings.effectiveUseSamples(ctx.data)) {
		ctx.steps = append(ctx.steps,
			formatYAMLEnv("          ", "GH_AW_SYSTEM_PROMPT_MODE", "${{ steps.create-system-prompt.outputs.mode }}"),
			formatYAMLEnv("          ", "GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", "${{ steps.create-system-prompt.outputs.system_prompt_manifest_sha256 }}"),
		)
	}
	ctx.steps = append(ctx.steps,
		"        with:\n",
		"          script: |\n",
		generateGitHubScriptWithRequire("skill_inventory.cjs"),
	)
}

func (c *compilation) addWorkQueueSnapshotStep(ctx *activationJobBuildContext, slots []jobsteps.Slot) []jobsteps.Slot {
	if !isWorkQueueEnabled(ctx.data) {
		return slots
	}

	compilerActivationJobLog.Print("Adding activation-time work queue snapshot")
	broker := usesTokenBrokerSafeOutputs(ctx.data)
	if broker {
		ctx.steps = append(ctx.steps, c.buildGitHubBrokerTokenStep(ctx.data, "work-queue-activation-broker-token")...)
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
	slots = append(slots, generatedAt(len(ctx.steps), step.Action()))
	if broker {
		ctx.steps = append(ctx.steps, c.buildBrokerInvalidationStep(ctx.data)...)
	}
	if workQueueRequiresAssignment(ctx.data) {
		ctx.outputs[workQueueAssignmentSettledOutput] = "${{ steps.work_queue_snapshot.outputs." + workQueueAssignmentSettledOutput + " }}"
	}
	return slots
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

// addActivationInfoArtifactUploadStep appends an archived upload of aw_info.json.
func (c *compilation) addActivationInfoArtifactUploadStep(ctx *activationJobBuildContext) {
	compilerActivationJobLog.Print("Adding info artifact upload step")
	infoArtifactName := artifactPrefixExprForActivationJob(ctx.data) + constants.InfoArtifactName.String()
	ctx.steps = append(ctx.steps,
		"      - name: Upload info artifact\n",
		"        if: success() || failure()\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: %s\n", infoArtifactName),
		"          path: /tmp/gh-aw/aw_info.json\n",
		"          if-no-files-found: ignore\n",
	)
}

// buildActivationEnvironment prefers the manual-approval environment and otherwise
// inherits the workflow environment so activation uses the configured protection rules.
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
