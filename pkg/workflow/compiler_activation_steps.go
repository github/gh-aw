package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// compiler_activation_steps contains activation job step generation helpers.

func addActivationSecretValidationStep(data *WorkflowData, ctx *activationJobBuildContext) {
	var stepIDs []string
	run := workflowEngineSettings(data)
	if engine, ok := typedSecretValidation(ctx.engine); ok {
		config := engine.secretValidationConfig(run)
		if config.required(data.Engine, data.Environment) {
			ctx.addGenerated(secretValidationStep(config, getEngineEnvOverrides(run), "validate-secret"))
			stepIDs = append(stepIDs, "validate-secret")
		}
	} else if legacy := ctx.engine.GetSecretValidationStep(data); len(legacy) > 0 {
		for _, line := range legacy {
			ctx.steps = append(ctx.steps, line+"\n")
		}
		stepIDs = append(stepIDs, "validate-secret")
	}
	additional := buildFallbackProviderValidationSteps(run, data.Environment)
	additional = append(additional, buildSafeOutputSecretValidationSteps(getSafeOutputSecretRequirements(data))...)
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

func activationScript(pin, name string, id actions.StepID, file, token string) actions.ActionStep {
	step := actions.ActionStep{Uses: pin}
	step.Name, step.ID = name, id
	if token != "" {
		step.SetWith("github-token", actions.Literal(token))
	}
	script := workflowyaml.GitHubScriptSetupBody(false) + "const { main } = require('" + SetupActionDestination + "/" + file + "');\nawait main();\n"
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step
}

func (ctx *activationJobBuildContext) customActivationToken(creds activationcredentials.Config) string {
	token := resolveActivationToken(creds)
	if token == "${{ secrets.GITHUB_TOKEN }}" {
		return ""
	}
	return token
}

func (ctx *activationJobBuildContext) quotaCondition(credits dailyaicredits.Resolved) actions.Expression {
	if condition := dailyAICQuotaStepCondition(credits, nil); condition != nil {
		return actions.Context(RenderCondition(condition))
	}
	return nil
}

func activationOAuthTokenCheckStep(copilotWrite bool, overrides map[string]string) actions.RunStep {
	step := actions.RunStep{Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/check_oauth_tokens.sh\""}
	step.Name, step.ID = "Check for OAuth tokens", "check-oauth-tokens"
	// Copilot requests write uses github.token; don't add a PAT to the manifest.
	if !copilotWrite {
		token, ok := overrides[constants.CopilotGitHubToken]
		if !ok {
			token = fmt.Sprintf("${{ secrets.%s }}", constants.CopilotGitHubToken)
		}
		step.SetEnv(constants.CopilotGitHubToken, actions.Literal(token))
	}
	for _, key := range []string{constants.EnvVarGitHubToken, constants.EnvVarGitHubMCPServerToken} {
		step.SetEnv(key, actions.SecretRef(key))
	}
	return step
}

func activationCrossRepoGuidanceStep() actions.RunStep {
	step := actions.RunStep{Run: "echo \"::error::COPILOT_GITHUB_TOKEN must be configured in the CALLER repository's secrets.\"\n" +
		"echo \"::error::For cross-repo workflow_call, secrets must be set in the repository that triggers the workflow.\"\n" +
		"echo \"::error::See: https://github.github.com/gh-aw/patterns/central-repo-ops/#cross-repo-setup\"\n"}
	step.Name = "Print cross-repo setup guidance"
	step.If = actions.Context("failure() && steps.resolve-host-repo.outputs.target_repo != github.repository")
	return step
}

func buildRuntimeFeaturesSummaryStep() actions.RunStep {
	step := actions.RunStep{Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/log_runtime_features_summary.sh\""}
	step.Name = "Log runtime features"
	step.If = actions.Context("contains(toJSON(vars), '\"GH_AW_RUNTIME_FEATURES\":')")
	return step
}

func buildPolicyStrictEnforcementStep() actions.RunStep {
	step := actions.RunStep{Run: fmt.Sprintf("echo \"::error::%s=true but this workflow was not compiled in strict mode. Recompile with --strict or strict: true.\"\nexit 1\n", compilerenv.PolicyStrict)}
	step.Name = "Enforce strict mode policy"
	step.If = actions.Context(fmt.Sprintf("vars.%s == 'true'", compilerenv.PolicyStrict))
	return step
}

// addActivationRepositoryAndOutputSteps appends checkout, validation, sanitization, comment, and lock steps.
func (c *compilation) addActivationRepositoryAndOutputSteps(data *WorkflowData, ctx *activationJobBuildContext) error {
	compilerActivationJobLog.Printf("Adding activation repository/output steps: stale_check_disabled=%t, needs_text_output=%t, lock_for_agent=%t",
		!data.Triggers.ActivationChecks.StaleCheckEnabled(), data.NeedsTextOutput, data.Triggers.ActivationFeedback.LockForAgent)
	c.addActivationCheckoutAndBaseRestoreStep(data, ctx)
	refs := c.jobRefs()
	pin := refs.Pin("actions/github-script")
	steering, err := refs.activationSteeringIssueSteps(data, ctx)
	if err != nil {
		return err
	}
	ctx.addGenerated(steering...)
	if data.Triggers.ActivationChecks.StaleCheckEnabled() {
		ctx.addGenerated(ctx.lockFileStep(data, pin))
	}
	if data.Triggers.ActivationChecks.UpdateCheckEnabled() && c.settings.release {
		ctx.addGenerated(ctx.versionCheckStep(data, pin, c.settings.version))
	}
	if err := c.addActivationTextOutputStep(data, ctx); err != nil {
		return err
	}
	if ctx.hasStatusComment {
		step, err := ctx.statusCommentStep(data, pin)
		if err != nil {
			return err
		}
		ctx.addGenerated(step)
	}
	if data.Triggers.ActivationFeedback.LockForAgent {
		ctx.addGenerated(ctx.issueLockStep(data.DailyAICredits, pin))
	}
	ensureActivationCommentOutputs(ctx)
	return nil
}

func (c *compilation) addActivationCheckoutAndBaseRestoreStep(data *WorkflowData, ctx *activationJobBuildContext) {
	stageCopilotSDKAgents := data.Engine != nil && data.Engine.CopilotSDK
	saveBase := shouldRestoreAgentConfigFolders(data, ctx.engine) || stageCopilotSDKAgents
	// Symlink targets may be anywhere in the trusted repository, including outside
	// sparse checkout paths. Fetch them during checkout, before credentials are removed.
	checkoutSteps := c.generateCheckoutGitHubFolderForActivation(ctx.inputs.engineRegistry, data, saveBase)
	if len(checkoutSteps) == 0 {
		return
	}
	ctx.addGenerated(checkoutSteps...)
	if saveBase {
		compilerActivationJobLog.Print("Adding step to save agent config folders for base branch restoration")
		folders, files := resolveAgentManifestPaths(ctx.inputs.engineRegistry, data)
		ctx.addGenerated(generateSaveBaseGitHubFoldersStep(
			folders,
			files,
			stageCopilotSDKAgents,
		))
	}
}

func (ctx *activationJobBuildContext) lockFileStep(data *WorkflowData, pin string) actions.ActionStep {
	step := activationScript(pin, "Check workflow lock file", "check-lock-file", "check_workflow_timestamp_api.cjs", ctx.customActivationToken(data.Triggers.ActivationCredentials))
	step.If = ctx.quotaCondition(data.DailyAICredits)
	step.SetEnv("GH_AW_WORKFLOW_FILE", actions.Literal(ctx.lockFilename))
	step.SetEnv("GH_AW_CONTEXT_WORKFLOW_REF", actions.Context("github.workflow_ref"))
	if data.Triggers.ActivationChecks.StaleCheckFull() {
		step.SetEnv("GH_AW_STALE_CHECK_FULL", actions.Literal("true"))
	}
	return step
}

func (ctx *activationJobBuildContext) versionCheckStep(data *WorkflowData, pin, version string) actions.ActionStep {
	step := activationScript(pin, "Check compile-agentic version", "", "check_version_updates.cjs", "")
	step.If = ctx.quotaCondition(data.DailyAICredits)
	step.SetEnv("GH_AW_COMPILED_VERSION", actions.Literal(version))
	step.SetEnv("GH_AW_HAS_SAFE_OUTPUTS", actions.Literal(strconv.FormatBool(data.SafeOutputs != nil)))
	step.SetEnv("GH_AW_BLOCKED_VERSION_REPORT_AS_ISSUE", actions.Literal(activationBlockedVersionReportAsIssueValue(data)))
	step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(data.DisplayName))
	return step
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
	return "Install frontmatter skill: " + identifier
}

func (ctx *activationJobBuildContext) skillPrerequisites(cfg experiments.Config, pin string, skillRefs []skills.Reference) ([]actions.Step, error) {
	var steps []actions.Step
	var upgradeConditions []string
	conditions := make(map[int]*skills.Condition)
	for i, ref := range skillRefs {
		if ref.Enabled != nil {
			conditions[i+1] = ref.Enabled
			upgradeConditions = append(upgradeConditions, fmt.Sprintf("steps.resolve-skills.outputs.skill_%d == 'true'", i+1))
		}
	}
	if len(conditions) > 0 {
		encoded, err := json.Marshal(struct {
			Conditions map[int]*skills.Condition `json:"conditions"`
			Variants   map[string][]string       `json:"variants"`
		}{conditions, cfg.Variants()})
		if err != nil {
			return nil, fmt.Errorf("encode skill conditions: %w", err)
		}
		step := activationScript(pin, "Resolve skill enablement", "resolve-skills", "resolve_skills.cjs", "")
		step.SetEnv("GH_AW_SKILL_CONDITIONS", actions.Literal(strings.ReplaceAll(string(encoded), "$", "\\u0024")))
		if len(cfg.Experiments) > 0 {
			step.SetEnv("GH_AW_SKILL_ASSIGNMENTS", actions.Context("steps.pick-experiment.outputs.experiments"))
		}
		steps = append(steps, step)
	}
	upgrade := actions.RunStep{Run: fmt.Sprintf("bash \"${RUNNER_TEMP}/gh-aw/actions/ensure_gh_cli_min_version.sh\" \"%s\"", constants.GhSkillsMinVersion)}
	upgrade.Name = "Upgrade gh CLI for frontmatter skills"
	if len(upgradeConditions) == len(skillRefs) {
		upgrade.If = actions.Context(strings.Join(upgradeConditions, " || "))
	}
	return append(steps, upgrade), nil
}

func (refs jobActionRefs) activationSkillInstallSteps(data *WorkflowData, ctx *activationJobBuildContext) ([]actions.Step, error) {
	skillRefs := data.Skills.References
	if len(skillRefs) == 0 {
		return nil, nil
	}
	pin := refs.Pin("actions/github-script")
	steps, err := ctx.skillPrerequisites(data.Experiments, pin, skillRefs)
	if err != nil {
		return nil, err
	}
	engineID := resolveActivationEngineID(data)
	skillDir := path.Join(ctx.inputs.engineConfigBaseDir(engineID), "skills")
	skillInstallAgentName := ""
	if engine, err := ctx.inputs.engineRegistry.GetEngine(strings.ToLower(ctx.inputs.engineRuntimeID(engineID))); err == nil {
		skillInstallAgentName = engine.GetGHSkillAgentName()
	}
	fallback := resolveActivationToken(data.Triggers.ActivationCredentials)
	for i, ref := range skillRefs {
		n := i + 1
		step := activationScript(pin, frontmatterSkillStepName(ref.Skill, n), "", "install_frontmatter_skills.cjs", "")
		condition := ""
		if ref.Enabled != nil {
			condition = fmt.Sprintf("steps.resolve-skills.outputs.skill_%d == 'true'", n)
			step.If = actions.Context(condition)
		}
		token := fallback
		if ref.GitHubToken != "" {
			token = ref.GitHubToken
		}
		if app := ref.GitHubApp; app != nil {
			id := fmt.Sprintf("frontmatter-skill-app-token-%d", n)
			steps = append(steps, refs.buildGitHubAppTokenMintStepForJob(&ctx.appTokens, "activation", app, nil, "", "", fmt.Sprintf("Generate GitHub App token for frontmatter skill %d", n), id, condition)...)
			token = fmt.Sprintf("${{ steps.%s.outputs.token }}", id)
			if app.ShouldIgnoreMissingKey() {
				token = combineTokenExpressions(token, fallback)
			}
		}
		step.SetEnv("GH_TOKEN", actions.Literal(token))
		step.SetEnv("GH_AW_INFO_ENGINE_ID", actions.Literal(engineID))
		step.SetEnv("GH_AW_GH_SKILL_AGENT_NAME", actions.Literal(skillInstallAgentName))
		step.SetEnv("GH_AW_SKILL_DIR", actions.Literal(skillDir))
		step.SetEnv("GH_AW_SKILL_INSTALL_INDEX", actions.Literal(strconv.Itoa(n)))
		step.SetEnv("GH_AW_FRONTMATTER_SKILLS", actions.Literal(ref.Skill))
		steps = append(steps, step)
	}
	collect := activationScript(pin, "Collect skill install failures", "collect-skill-install-failures", "collect_skill_install_failures.cjs", "")
	collect.If = actions.Context("always()")
	ctx.outputs["skill_install_failure_count"] = "${{ steps.collect-skill-install-failures.outputs.failure_count || '0' }}"
	ctx.outputs["skill_install_errors"] = "${{ steps.collect-skill-install-failures.outputs.errors || '' }}"
	return append(steps, collect), nil
}

func (c *compilation) addActivationTextOutputStep(data *WorkflowData, ctx *activationJobBuildContext) error {
	if !data.NeedsTextOutput {
		return nil
	}
	domains, err := c.computeActivationSanitizationDomains(data)
	if err != nil {
		return err
	}
	ctx.addGenerated(activationTextStep(c.getCachedActionPin("actions/github-script"), ctx.quotaCondition(data.DailyAICredits), data.Triggers.TriggerAccess.Bots, domains))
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

func activationTextStep(pin string, condition actions.Expression, bots []string, domains string) actions.ActionStep {
	step := activationScript(pin, "Compute current body text", "sanitized", "compute_text.cjs", "")
	step.If = condition
	if len(bots) > 0 {
		step.SetEnv("GH_AW_ALLOWED_BOTS", actions.Literal(strings.Join(bots, ",")))
	}
	if domains != "" {
		step.SetEnv("GH_AW_ALLOWED_DOMAINS", actions.Literal(domains))
	}
	return step
}

func setActivationMessages(step *actions.ActionStep, outputs *SafeOutputsConfig) error {
	if outputs == nil {
		return nil
	}
	messages, err := serializeMessagesConfig(outputs.Messages)
	if err != nil {
		return err
	}
	if messages != "" {
		step.SetEnv("GH_AW_SAFE_OUTPUT_MESSAGES", actions.Literal(messages))
	}
	return nil
}

func ensureActivationCommentOutputs(ctx *activationJobBuildContext) {
	if _, exists := ctx.outputs["comment_id"]; !exists {
		ctx.outputs["comment_id"] = `""`
	}
	if _, exists := ctx.outputs["comment_repo"]; !exists {
		ctx.outputs["comment_repo"] = `""`
	}
}
