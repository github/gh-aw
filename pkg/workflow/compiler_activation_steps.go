package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

// compiler_activation_steps contains activation job step generation helpers.

func (ctx *activationJobBuildContext) addActivationSecretValidationStep() {
	var stepIDs []string
	run := workflowEngineSettings(ctx.data)
	if engine, ok := ctx.engine.(secretValidationEngine); ok {
		config := engine.secretValidationConfig(run)
		if config.required(ctx.data.Engine, ctx.data.Environment) {
			ctx.addGenerated(secretValidationStep(config, getEngineEnvOverrides(run), "validate-secret"))
			stepIDs = append(stepIDs, "validate-secret")
		}
	} else if legacy := ctx.engine.GetSecretValidationStep(ctx.data); len(legacy) > 0 {
		for _, line := range legacy {
			ctx.steps = append(ctx.steps, line+"\n")
		}
		stepIDs = append(stepIDs, "validate-secret")
	}
	additional := buildFallbackProviderValidationSteps(run, ctx.data.Environment)
	additional = append(additional, buildSafeOutputSecretValidationSteps(getSafeOutputSecretRequirements(ctx.data))...)
	for _, step := range additional {
		ctx.addGenerated(step)
		stepIDs = append(stepIDs, string(step.ID))
	}
	if len(stepIDs) == 0 {
		compilerActivationJobLog.Printf("Skipped secret validation steps (no required secrets)")
		return
	}
	if len(stepIDs) == 1 && stepIDs[0] == "validate-secret" { //nolint:uncheckedsliceindex // len(stepIDs) guarantees index 0 is in range
		ctx.outputs["secret_verification_result"] = "${{ steps.validate-secret.outputs.verification_result }}"
		compilerActivationJobLog.Printf("Added engine secret validation step to activation job")
		return
	}

	failureChecks := make([]string, 0, len(stepIDs))
	for _, stepID := range stepIDs {
		failureChecks = append(failureChecks, fmt.Sprintf("steps.%s.outcome == 'failure'", stepID))
	}
	ctx.outputs["secret_verification_result"] = fmt.Sprintf("${{ (%s) && 'failed' || 'success' }}", strings.Join(failureChecks, " || "))
	compilerActivationJobLog.Printf("Added %d secret validation step(s) to activation job", len(stepIDs))
}

// addActivationOAuthTokenCheckStep adds a step to the activation job that checks
// COPILOT_GITHUB_TOKEN, GH_AW_GITHUB_TOKEN, and GH_AW_GITHUB_MCP_SERVER_TOKEN are not
// OAuth tokens. OAuth tokens (gho_...) are not suitable for automation as they are
// typically over-provisioned.
func (c *compilation) addActivationOAuthTokenCheckStep(ctx *activationJobBuildContext) {
	var envLines []string

	// Skip COPILOT_GITHUB_TOKEN when permissions.copilot-requests is write: in that
	// mode the Copilot engine authenticates via ${{ github.token }} (org-billed,
	// PAT-free) and does not reference secrets.COPILOT_GITHUB_TOKEN anywhere else in
	// the compiled workflow, so checking it here would needlessly re-introduce the
	// secret reference into the lock file and its gh-aw-manifest.
	if !ctx.data.Permissions.HasCopilotRequestsWrite() {
		// Resolve COPILOT_GITHUB_TOKEN expression, respecting engine.env overrides.
		copilotTokenExpr := fmt.Sprintf("${{ secrets.%s }}", constants.CopilotGitHubToken)
		if overrides := getEngineEnvOverrides(ctx.data); overrides != nil {
			if override, ok := overrides[constants.CopilotGitHubToken]; ok {
				copilotTokenExpr = override
			}
		}
		envLines = appendEnvVarLine(envLines, constants.CopilotGitHubToken, copilotTokenExpr)
	}
	envLines = appendEnvVarLine(envLines, constants.EnvVarGitHubToken, fmt.Sprintf("${{ secrets.%s }}", constants.EnvVarGitHubToken))
	envLines = appendEnvVarLine(envLines, constants.EnvVarGitHubMCPServerToken, fmt.Sprintf("${{ secrets.%s }}", constants.EnvVarGitHubMCPServerToken))

	if len(envLines) == 0 {
		compilerActivationJobLog.Print("Skipped OAuth token check step (no secrets to check)")
		return
	}

	compilerActivationJobLog.Print("Adding OAuth token check step to activation job")

	ctx.steps = append(ctx.steps, "      - name: Check for OAuth tokens\n")
	ctx.steps = append(ctx.steps, "        id: check-oauth-tokens\n")
	ctx.steps = append(ctx.steps, "        run: bash \"${RUNNER_TEMP}/gh-aw/actions/check_oauth_tokens.sh\"\n")
	ctx.steps = append(ctx.steps, "        env:\n")
	for _, envLine := range envLines {
		ctx.steps = append(ctx.steps, envLine+"\n")
	}
}

func (c *compilation) addActivationCrossRepoGuidanceStep(ctx *activationJobBuildContext) {
	if !needsActivationHostRepoCheckout(ctx.data) {
		return
	}
	compilerActivationJobLog.Print("Adding cross-repo setup guidance step for workflow_call trigger")
	ctx.steps = append(ctx.steps, "      - name: Print cross-repo setup guidance\n")
	ctx.steps = append(ctx.steps, "        if: failure() && steps.resolve-host-repo.outputs.target_repo != github.repository\n")
	ctx.steps = append(ctx.steps, "        run: |\n")
	ctx.steps = append(ctx.steps, "          echo \"::error::COPILOT_GITHUB_TOKEN must be configured in the CALLER repository's secrets.\"\n")
	ctx.steps = append(ctx.steps, "          echo \"::error::For cross-repo workflow_call, secrets must be set in the repository that triggers the workflow.\"\n")
	ctx.steps = append(ctx.steps, "          echo \"::error::See: https://github.github.com/gh-aw/patterns/central-repo-ops/#cross-repo-setup\"\n")
}

func buildRuntimeFeaturesSummaryStep() []string {
	return []string{
		"      - name: Log runtime features\n",
		"        if: ${{ contains(toJSON(vars), '\"GH_AW_RUNTIME_FEATURES\":') }}\n",
		"        run: bash \"${RUNNER_TEMP}/gh-aw/actions/log_runtime_features_summary.sh\"\n",
	}
}

func buildPolicyStrictEnforcementStep() []string {
	return []string{
		"      - name: Enforce strict mode policy\n",
		fmt.Sprintf("        if: ${{ vars.%s == 'true' }}\n", compilerenv.PolicyStrict),
		"        run: |\n",
		fmt.Sprintf("          echo \"::error::%s=true but this workflow was not compiled in strict mode. Recompile with --strict or strict: true.\"\n", compilerenv.PolicyStrict),
		"          exit 1\n",
	}
}

// addActivationRepositoryAndOutputSteps appends checkout, validation, sanitization, comment, and lock steps.
func (c *compilation) addActivationRepositoryAndOutputSteps(ctx *activationJobBuildContext) error {
	data := ctx.data
	compilerActivationJobLog.Printf("Adding activation repository/output steps: stale_check_disabled=%t, needs_text_output=%t, lock_for_agent=%t",
		!data.Triggers.ActivationChecks.StaleCheckEnabled(), data.NeedsTextOutput, data.Triggers.ActivationFeedback.LockForAgent)
	c.addActivationCheckoutAndBaseRestoreStep(ctx)
	c.addActivationSteeringIssueStep(ctx)
	c.addActivationLockFileStep(ctx)
	c.addActivationVersionCheckStep(ctx)
	if err := c.addActivationTextOutputStep(ctx); err != nil {
		return err
	}
	if err := c.addActivationStatusCommentStep(ctx); err != nil {
		return err
	}
	c.addActivationIssueLockStep(ctx)
	ensureActivationCommentOutputs(ctx)
	return nil
}

func (c *compilation) addActivationCheckoutAndBaseRestoreStep(ctx *activationJobBuildContext) {
	data := ctx.data
	stageCopilotSDKAgents := data.Engine != nil && data.Engine.CopilotSDK
	saveBase := c.shouldRestoreAgentConfigFolders(data, ctx.engine) || stageCopilotSDKAgents
	// Symlink targets may be anywhere in the trusted repository, including outside
	// sparse checkout paths. Fetch them during checkout, before credentials are removed.
	checkoutSteps := c.generateCheckoutGitHubFolderForActivation(ctx.inputs.engineRegistry, data, saveBase)
	ctx.steps = append(ctx.steps, checkoutSteps...)
	if len(checkoutSteps) > 0 && saveBase {
		compilerActivationJobLog.Print("Adding step to save agent config folders for base branch restoration")
		folders, files := resolveAgentManifestPaths(ctx.inputs.engineRegistry, data)
		ctx.steps = append(ctx.steps, generateSaveBaseGitHubFoldersStep(
			folders,
			files,
			stageCopilotSDKAgents,
		)...)
	}
}

func (c *compilation) addActivationLockFileStep(ctx *activationJobBuildContext) {
	if !ctx.data.Triggers.ActivationChecks.StaleCheckEnabled() {
		return
	}
	ctx.steps = append(ctx.steps, "      - name: Check workflow lock file\n")
	ctx.steps = append(ctx.steps, "        id: check-lock-file\n")
	ctx.steps = appendDailyAICQuotaStepIf(ctx.steps, ctx.data)
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        env:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_WORKFLOW_FILE: \"%s\"\n", ctx.lockFilename))
	ctx.steps = append(ctx.steps, "          GH_AW_CONTEXT_WORKFLOW_REF: \"${{ github.workflow_ref }}\"\n")
	if ctx.data.Triggers.ActivationChecks.StaleCheckFull() {
		ctx.steps = append(ctx.steps, "          GH_AW_STALE_CHECK_FULL: \"true\"\n")
	}
	ctx.steps = append(ctx.steps, "        with:\n")
	hashToken := c.resolveActivationToken(ctx.data)
	if hashToken != "${{ secrets.GITHUB_TOKEN }}" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          github-token: %s\n", hashToken))
	}
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("check_workflow_timestamp_api.cjs"))
}

func (c *compilation) addActivationVersionCheckStep(ctx *activationJobBuildContext) {
	if !ctx.data.Triggers.ActivationChecks.UpdateCheckEnabled() || !c.settings.release {
		return
	}
	ctx.steps = append(ctx.steps, "      - name: Check compile-agentic version\n")
	ctx.steps = appendDailyAICQuotaStepIf(ctx.steps, ctx.data)
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        env:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_COMPILED_VERSION: \"%s\"\n", c.settings.version))
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_HAS_SAFE_OUTPUTS: \"%t\"\n", ctx.data.SafeOutputs != nil))
	ctx.steps = append(ctx.steps, buildTemplatableBoolEnvVar("GH_AW_BLOCKED_VERSION_REPORT_AS_ISSUE", activationBlockedVersionReportAsIssueValue(ctx))...)
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", ctx.data.DisplayName))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("check_version_updates.cjs"))
}

// frontmatterSkillStepName builds a human-readable step name for installing a
// frontmatter skill, including the skill identifier (with any trailing
// "@<sha>" pin stripped) so a reader doesn't have to cross-reference the
// workflow's skills: frontmatter list to map index -> skill. Falls back to the
// numbered form when the skill identifier is empty.
func frontmatterSkillStepName(skill string, stepNumber int) string {
	identifier := strings.TrimSpace(skill)
	if identifier == "" {
		return fmt.Sprintf("Install frontmatter skill %d", stepNumber)
	}
	if at := strings.LastIndex(identifier, "@"); at > 0 {
		identifier = identifier[:at]
	}
	return fmt.Sprintf("%q", "Install frontmatter skill: "+identifier)
}

func (c *compilation) addActivationSkillInstallSteps(ctx *activationJobBuildContext) error {
	skillRefs := ctx.data.Skills.References
	if len(skillRefs) == 0 {
		return nil
	}

	conditions := make(map[int]*skills.Condition)
	for i, ref := range skillRefs {
		if ref.Enabled != nil {
			conditions[i+1] = ref.Enabled
		}
	}
	if len(conditions) > 0 {
		encoded, err := json.Marshal(struct {
			Conditions map[int]*skills.Condition `json:"conditions"`
			Variants   map[string][]string       `json:"variants"`
		}{conditions, ctx.data.Experiments.Variants()})
		if err != nil {
			return fmt.Errorf("encode skill conditions: %w", err)
		}
		ctx.steps = append(ctx.steps,
			"      - name: Resolve skill enablement\n",
			"        id: resolve-skills\n",
			fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
			"        env:\n",
			formatYAMLEnv("          ", "GH_AW_SKILL_CONDITIONS", strings.ReplaceAll(string(encoded), "$", `\u0024`)),
		)
		if len(ctx.data.Experiments.Experiments) > 0 {
			ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_SKILL_ASSIGNMENTS", "${{ steps.pick-experiment.outputs.experiments }}"))
		}
		ctx.steps = append(ctx.steps, "        with:\n", "          script: |\n", generateGitHubScriptWithRequire("resolve_skills.cjs"))
	}

	engineID := resolveActivationEngineID(ctx.data)
	skillDir := path.Join(ctx.inputs.engineConfigBaseDir(engineID), "skills")
	skillInstallAgentName := ""
	if engine, err := ctx.inputs.engineRegistry.GetEngine(strings.ToLower(ctx.inputs.engineRuntimeID(engineID))); err == nil {
		skillInstallAgentName = engine.GetGHSkillAgentName()
	}

	var upgradeConditions []string
	for i, ref := range skillRefs {
		if ref.Enabled == nil {
			upgradeConditions = nil
			break
		}
		upgradeConditions = append(upgradeConditions, fmt.Sprintf("steps.resolve-skills.outputs.skill_%d == 'true'", i+1))
	}
	c.addActivationSkillUpgradeStep(ctx, strings.Join(upgradeConditions, " || "))

	for i, skillRef := range skillRefs {
		c.addActivationSingleSkillInstallStep(ctx, skillRef, i+1, engineID, skillInstallAgentName, skillDir)
	}

	c.addActivationSkillFailureCollectionStep(ctx)
	return nil
}

func (c *compilation) addActivationSkillUpgradeStep(ctx *activationJobBuildContext, condition string) {
	ctx.steps = append(ctx.steps, "      - name: Upgrade gh CLI for frontmatter skills\n")
	if condition != "" {
		ctx.steps = append(ctx.steps, "        if: "+condition+"\n")
	}
	ctx.steps = append(ctx.steps, fmt.Sprintf("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/ensure_gh_cli_min_version.sh\" \"%s\"\n", constants.GhSkillsMinVersion))
}

func (c *compilation) addActivationSingleSkillInstallStep(ctx *activationJobBuildContext, skillRef skills.Reference, stepNumber int, engineID, skillInstallAgentName, skillDir string) {
	condition := ""
	if skillRef.Enabled != nil {
		condition = fmt.Sprintf("steps.resolve-skills.outputs.skill_%d == 'true'", stepNumber)
	}
	tokenExpr := c.resolveFrontmatterSkillToken(ctx, skillRef, stepNumber, condition)
	ctx.steps = append(ctx.steps, fmt.Sprintf("      - name: %s\n", frontmatterSkillStepName(skillRef.Skill, stepNumber)))
	if condition != "" {
		ctx.steps = append(ctx.steps, "        if: "+condition+"\n")
	}
	ctx.steps = append(ctx.steps, "        env:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_TOKEN: %s\n", tokenExpr))
	ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_INFO_ENGINE_ID", engineID))
	ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_GH_SKILL_AGENT_NAME", skillInstallAgentName))
	ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_SKILL_DIR", skillDir))
	ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_SKILL_INSTALL_INDEX", strconv.Itoa(stepNumber)))
	ctx.steps = append(ctx.steps, formatYAMLEnv("          ", "GH_AW_FRONTMATTER_SKILLS", skillRef.Skill))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("install_frontmatter_skills.cjs"))
}

func (c *compilation) resolveFrontmatterSkillToken(ctx *activationJobBuildContext, skillRef skills.Reference, stepNumber int, condition string) string {
	tokenExpr := c.resolveActivationToken(ctx.data)
	if skillRef.GitHubToken != "" {
		tokenExpr = skillRef.GitHubToken
	}
	if skillRef.GitHubApp == nil {
		return tokenExpr
	}
	stepID := fmt.Sprintf("frontmatter-skill-app-token-%d", stepNumber)
	ctx.addGenerated(c.jobRefs().buildGitHubAppTokenMintStepForJob(&ctx.appTokens,
		"activation",
		skillRef.GitHubApp,
		nil,
		"",
		"",
		fmt.Sprintf("Generate GitHub App token for frontmatter skill %d", stepNumber),
		stepID,
		condition,
	)...)
	stepTokenExpr := fmt.Sprintf("${{ steps.%s.outputs.token }}", stepID)
	if skillRef.GitHubApp.ShouldIgnoreMissingKey() {
		return combineTokenExpressions(stepTokenExpr, c.resolveActivationToken(ctx.data))
	}
	return stepTokenExpr
}

func (c *compilation) addActivationSkillFailureCollectionStep(ctx *activationJobBuildContext) {
	// Collect skill install failures written by each install step into a shared file.
	// Runs with if: always() so failures are captured even if a prior step was unexpectedly hard-failed.
	ctx.steps = append(ctx.steps, "      - name: Collect skill install failures\n")
	ctx.steps = append(ctx.steps, "        id: collect-skill-install-failures\n")
	ctx.steps = append(ctx.steps, "        if: always()\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("collect_skill_install_failures.cjs"))

	ctx.outputs["skill_install_failure_count"] = "${{ steps.collect-skill-install-failures.outputs.failure_count || '0' }}"
	ctx.outputs["skill_install_errors"] = "${{ steps.collect-skill-install-failures.outputs.errors || '' }}"
}

func (c *compilation) addActivationTextOutputStep(ctx *activationJobBuildContext) error {
	if !ctx.data.NeedsTextOutput {
		return nil
	}
	ctx.steps = append(ctx.steps, "      - name: Compute current body text\n")
	ctx.steps = append(ctx.steps, "        id: sanitized\n")
	ctx.steps = appendDailyAICQuotaStepIf(ctx.steps, ctx.data)
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	domainsStr, err := c.computeActivationSanitizationDomains(ctx.data)
	if err != nil {
		return err
	}
	envLines := buildActivationTextOutputEnvLines(ctx.data, domainsStr)
	if len(envLines) > 0 {
		ctx.steps = append(ctx.steps, "        env:\n")
		ctx.steps = append(ctx.steps, envLines...)
	}
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("compute_text.cjs"))
	ctx.outputs["text"] = "${{ steps.sanitized.outputs.text }}"
	ctx.outputs["title"] = "${{ steps.sanitized.outputs.title }}"
	ctx.outputs["body"] = "${{ steps.sanitized.outputs.body }}"
	return nil
}

func (c *compilation) computeActivationSanitizationDomains(data *WorkflowData) (string, error) {
	if data.SafeOutputs != nil && len(data.SafeOutputs.AllowedDomains) > 0 {
		return c.computeExpandedAllowedDomainsForSanitization(data)
	}
	return c.computeAllowedDomainsForSanitization(data)
}

func buildActivationTextOutputEnvLines(data *WorkflowData, domainsStr string) []string {
	var envLines []string
	if len(data.Triggers.TriggerAccess.Bots) > 0 {
		envLines = append(envLines, formatYAMLEnv("          ", "GH_AW_ALLOWED_BOTS", strings.Join(data.Triggers.TriggerAccess.Bots, ",")))
	}
	if domainsStr != "" {
		envLines = append(envLines, formatYAMLEnv("          ", "GH_AW_ALLOWED_DOMAINS", domainsStr))
	}
	return envLines
}

func addActivationSafeOutputMessagesEnv(ctx *activationJobBuildContext) {
	if ctx.data.SafeOutputs == nil || ctx.data.SafeOutputs.Messages == nil {
		return
	}
	// serializeMessagesConfig uses json.Marshal on a struct containing only strings and bools,
	// so it cannot fail in practice; the error is intentionally ignored here.
	messagesJSON, _ := serializeMessagesConfig(ctx.data.SafeOutputs.Messages)
	if messagesJSON != "" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_SAFE_OUTPUT_MESSAGES: %q\n", messagesJSON))
	}
}

func ensureActivationCommentOutputs(ctx *activationJobBuildContext) {
	if _, exists := ctx.outputs["comment_id"]; !exists {
		ctx.outputs["comment_id"] = `""`
	}
	if _, exists := ctx.outputs["comment_repo"]; !exists {
		ctx.outputs["comment_repo"] = `""`
	}
}
