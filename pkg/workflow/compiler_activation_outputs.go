package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/goccy/go-yaml"
)

// compiler_activation_outputs contains activation outputs, artifact upload wiring, and environment assembly.

// addActivationFeedbackAndValidationSteps appends token minting, reactions, secret validation, and guidance.
func (c *Compiler) addActivationFeedbackAndValidationSteps(ctx *activationJobBuildContext) error {
	data := ctx.data
	compilerActivationJobLog.Printf("Adding activation feedback/validation steps: reaction=%t, status_comment=%t, remove_label=%t, app_token_for_access=%t",
		ctx.hasReaction, ctx.hasStatusComment, ctx.shouldRemoveLabel, ctx.needsAppTokenForAccess)
	c.maybeAddActivationAppTokenMintStep(ctx)
	if hasMaxDailyAICGuardrail(data) {
		ctx.steps = append(ctx.steps, c.buildActivationDailyAICGuardrailStep(data)...)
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
func (c *Compiler) addActivationCommandAndLabelOutputs(ctx *activationJobBuildContext) error {
	data := ctx.data

	if len(data.Command) > 0 {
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
		ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
		ctx.steps = append(ctx.steps, "        env:\n")
		labelNamesJSON, err := json.Marshal(data.LabelCommand)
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
		ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
		if len(data.Command) > 0 {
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
func (c *Compiler) configureActivationNeedsAndCondition(ctx *activationJobBuildContext) {
	data := ctx.data
	compilerActivationJobLog.Printf("Configuring activation needs and condition: pre_activation=%t, has_if=%t", ctx.preActivationJob, data.If != "")
	customJobsBeforeActivation := c.getCustomJobsDependingOnPreActivation(data.Jobs)
	for _, jobName := range data.Slices.ActivationHooks.Needs {
		if !slices.Contains(customJobsBeforeActivation, jobName) {
			customJobsBeforeActivation = append(customJobsBeforeActivation, jobName)
		}
	}
	promptReferencedJobs := c.getCustomJobsReferencedInPromptWithNoActivationDep(data)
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
	engineEnvJobs := c.getEngineEnvReferencedCustomJobsWithNoExplicitNeeds(data)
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
			unwrappedIf := stripExpressionWrapper(data.If)
			ifExpr := &ExpressionNode{Expression: unwrappedIf}
			ctx.activationCondition = RenderCondition(BuildAnd(activatedExpr, ifExpr))
		} else if data.If != "" && !c.referencesCustomJobOutputs(data.If, data.Jobs) {
			unwrappedIf := stripExpressionWrapper(data.If)
			ifExpr := &ExpressionNode{Expression: unwrappedIf}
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

// addActivationArtifactUploadStep appends the activation artifact upload step for downstream jobs.
func (c *Compiler) addActivationArtifactUploadStep(ctx *activationJobBuildContext) {
	compilerActivationJobLog.Print("Adding activation artifact upload step")
	engineID := resolveActivationEngineID(ctx.data)
	skillInventoryEnabled := hasSkillInventory(ctx.data)
	if skillInventoryEnabled {
		c.addActivationSkillInventoryStep(ctx, engineID)
	}
	c.addActivationInfoArtifactUploadStep(ctx)
	activationArtifactName := artifactPrefixExprForActivationJob(ctx.data) + constants.ActivationArtifactName.String()
	ctx.steps = append(ctx.steps, generateStageAmbientFoldersStep(ctx.data)...)
	ctx.steps = append(ctx.steps,
		"      - name: Stage prompt files for artifact upload\n",
		"        run: |\n",
		"          mkdir -p /tmp/gh-aw/aw-prompts\n",
		"          cp -a \"${RUNNER_TEMP}/gh-aw/aw-prompts/.\" /tmp/gh-aw/aw-prompts/\n",
	)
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
	if systemPromptMode(ctx.data) != "" && lazySystemPromptSupported(ctx.data) {
		ctx.steps = append(ctx.steps, "            /tmp/gh-aw/system-prompt-handoff\n")
	}
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/"+constants.GithubRateLimitsFilename.String()+"\n")
	ctx.steps = append(ctx.steps, "            /tmp/gh-aw/base\n")
	if hasAmbientFolders(ctx.data) {
		ctx.steps = append(ctx.steps, "            /tmp/gh-aw/ambient-folders\n")
	}
	// Include the engine-specific sub-agent staging directory only when inline agents are enabled.
	if isFeatureEnabled(constants.FeatureFlag("inline-agents"), ctx.data) {
		subAgentDir := path.Join(engineConfigBaseDirForRegistry(c.engineRegistry, engineID), "agents")
		ctx.steps = append(ctx.steps, fmt.Sprintf("            /tmp/gh-aw/%s\n", subAgentDir))
	}
	// Always include the engine-specific skill directory when either inline skills are enabled
	// or frontmatter skills are configured (via Skills or SkillReferences).
	if skillInventoryEnabled {
		skillDir := path.Join(engineConfigBaseDirForRegistry(c.engineRegistry, engineID), "skills")
		ctx.steps = append(ctx.steps, fmt.Sprintf("            /tmp/gh-aw/%s\n", skillDir))
	}
	if skillInventoryEnabled {
		ctx.steps = append(ctx.steps, "            /tmp/gh-aw/skill_inventory.json\n")
	}
	ctx.steps = append(ctx.steps, "          if-no-files-found: ignore\n")
	ctx.steps = append(ctx.steps, "          retention-days: 1\n")
}

func hasSkillInventory(data *WorkflowData) bool {
	return data != nil && (len(data.Skills) > 0 || len(data.SkillReferences) > 0 ||
		isFeatureEnabled(constants.FeatureFlag("inline-agents"), data) ||
		(systemPromptMode(data) != "" && lazySystemPromptSupported(data)))
}

func (c *Compiler) addActivationSkillInventoryStep(ctx *activationJobBuildContext, engineID string) {
	skillDir := path.Join(engineConfigBaseDirForRegistry(c.engineRegistry, engineID), "skills")
	ctx.steps = append(ctx.steps,
		"      - name: Inventory installed skills\n",
		"        if: success() || failure()\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", ctx.data)),
		"        env:\n",
		formatYAMLEnv("          ", "GH_AW_SKILL_DIR", skillDir),
	)
	if systemPromptMode(ctx.data) != "" && lazySystemPromptSupported(ctx.data) {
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

func (c *Compiler) addWorkQueueSnapshotStep(ctx *activationJobBuildContext) {
	if !isWorkQueueEnabled(ctx.data) {
		return
	}

	compilerActivationJobLog.Print("Adding activation-time work queue snapshot")
	broker := usesTokenBrokerSafeOutputs(ctx.data)
	if broker {
		ctx.steps = append(ctx.steps, c.buildGitHubBrokerTokenStep(ctx.data, "work-queue-activation-broker-token")...)
	}
	ctx.steps = append(ctx.steps,
		"      - name: Snapshot work queue state\n",
		"        id: work_queue_snapshot\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", ctx.data)),
	)
	ctx.steps = append(ctx.steps, workQueuePolicyEnvironment(ctx.data)...)
	if workQueueRequiresAssignment(ctx.data) {
		var staged *TemplatableBool
		if ctx.data.SafeOutputs != nil {
			staged = ctx.data.SafeOutputs.Staged
		}
		if value := resolveSafeOutputsStagedValue(c.trialMode, staged); value != nil {
			ctx.steps = append(ctx.steps, "          GH_AW_SAFE_OUTPUTS_STAGED: "+fmt.Sprintf("%q", *value)+"\n")
		}
	}
	ctx.steps = append(ctx.steps,
		"        with:\n",
	)
	if broker {
		c.addWorkQueueProjectorToken(&ctx.steps, ctx.data, "activation")
	}
	ctx.steps = append(ctx.steps,
		"          script: |\n",
		generateGitHubScriptWithRequire("write_work_queue_snapshot.cjs"),
	)
	if broker {
		ctx.steps = append(ctx.steps, c.buildBrokerInvalidationStep(ctx.data)...)
	}
	if workQueueRequiresAssignment(ctx.data) {
		ctx.outputs[workQueueAssignmentSettledOutput] = "${{ steps.work_queue_snapshot.outputs." + workQueueAssignmentSettledOutput + " }}"
	}
}

// workQueueAssignmentSettledOutput is set by the worker snapshot when the
// dispatched assignment has no open Claim left; agent and safe-output jobs skip.
const workQueueAssignmentSettledOutput = "work_queue_assignment_settled"

// workQueueAssignmentOpenCondition gates worker jobs that must not run for a settled assignment.
func workQueueAssignmentOpenCondition() ConditionNode {
	return BuildNotEquals(BuildPropertyAccess("needs."+string(constants.ActivationJobName)+".outputs."+workQueueAssignmentSettledOutput), BuildStringLiteral("true"))
}

func isWorkQueueEnabled(data *WorkflowData) bool {
	if data == nil || data.Tools == nil {
		return false
	}
	value, configured := data.Tools["work-queue"]
	return configured && value != false
}

func isWorkQueueWorker(data *WorkflowData) bool {
	if data == nil || data.Tools == nil {
		return false
	}
	config, ok := data.Tools["work-queue"].(map[string]any)
	if !ok {
		return false
	}
	worker, ok := config["worker"].(bool)
	return ok && worker
}

func workQueueRuntimeRole(data *WorkflowData) string {
	if workQueueRequiresAssignment(data) {
		return "worker"
	}
	if data != nil && data.SafeOutputs != nil && data.SafeOutputs.DispatchWorkflow != nil && len(data.SafeOutputs.DispatchWorkflow.Workflows) > 0 {
		return "dispatcher"
	}
	return "observer"
}

func isWorkQueueParticipant(data *WorkflowData) bool {
	return isWorkQueueEnabled(data) && workQueueRuntimeRole(data) != "observer"
}

func workQueueRequiresAssignment(data *WorkflowData) bool {
	if isWorkQueueWorker(data) {
		return true
	}
	if data == nil || data.Tools == nil {
		return false
	}
	config, ok := data.Tools["work-queue"].(map[string]any)
	if !ok {
		return false
	}
	required, ok := config["require-assignment"].(bool)
	return ok && required
}

// addActivationInfoArtifactUploadStep appends an archived upload of aw_info.json.
func (c *Compiler) addActivationInfoArtifactUploadStep(ctx *activationJobBuildContext) {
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
func (c *Compiler) buildActivationEnvironment(ctx *activationJobBuildContext) string {
	if ctx.data.Slices.RunGating.HasManualApproval() {
		compilerActivationJobLog.Print("Activation job uses manual-approval environment gate")
		manualApproval := stringutil.StripANSI(ctx.data.Slices.RunGating.ManualApproval)
		var environmentConfig map[string]any
		if err := yaml.Unmarshal([]byte(ctx.data.Environment), &environmentConfig); err == nil {
			if environment, ok := environmentConfig["environment"].(map[string]any); ok {
				environment["name"] = manualApproval
				if updatedConfig, err := yaml.Marshal(environmentConfig); err == nil {
					return c.indentYAMLLines(string(updatedConfig), "    ")
				}
			}
		}
		return "environment: " + manualApproval
	}
	return c.indentYAMLLines(ctx.data.Environment, "    ")
}
