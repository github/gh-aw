package workflow

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

// compiler_activation_daily_aic contains daily AIC guardrail token and step builders.

const dailyAICAppTokenStepID = "daily-aic-app-token"
const dailyAICDefaultRepoMemoryID = "default"
const admissionDailyAICFallbackIfExpr = "${{ env.GH_AW_ADMISSION_RESULT != 'admitted' && env.GH_AW_MAX_DAILY_AI_CREDITS != '' }}"

// buildDailyAICAppTokenMintStep generates a GitHub App token mint step dedicated
// to the daily AIC guardrail. The minted token is used only for the guardrail API
// calls, avoiding depletion of credentials held by the main activation app or
// GITHUB_TOKEN.
//
// The step is gated on maxDailyAICreditsConfiguredIfExpr so it is skipped when
// the guardrail is not active at runtime.
func (refs jobActionRefs) buildDailyAICAppTokenMintStep(app *GitHubAppConfig) actions.ActionStep {
	step := refs.activationMint(app, "Generate GitHub App token for daily AIC guardrail", dailyAICAppTokenStepID, admissionDailyAICFallbackIfExpr)
	// Build permission fields: baseline is actions: read (required for guardrail script to read
	// workflow run data). Merge any user-configured app.Permissions on top so callers can extend
	// or override the scope without changing the compiler. Sort keys for deterministic output.
	basePerms := permissions.NewFromMap(map[PermissionScope]PermissionLevel{
		PermissionActions: PermissionRead,
	})
	permissionFields := convertPermissionsToAppTokenFields(basePerms)
	for key, val := range app.Permissions {
		scope := permissions.ParseScope(key)
		if scope == "" {
			safeOutputsAppLog.Printf("Skipping unknown permission scope %q in max-daily-ai-credits github-app.permissions", key)
			continue
		}
		level := strings.ToLower(strings.TrimSpace(val))
		tempPerms := permissions.NewFromMap(map[PermissionScope]PermissionLevel{scope: PermissionLevel(level)})
		maps.Copy(permissionFields, convertPermissionsToAppTokenFields(tempPerms))
	}
	apptoken.SetPermissions(&step, permissionFields)
	return step
}

// resolveDailyAICToken returns the GitHub token to use for daily AIC guardrail steps.
// When a dedicated DailyAICredits.GitHubApp is configured, it references the
// minted token from that step. Otherwise it falls back to the activation token.
func resolveDailyAICToken(app *GitHubAppConfig, fallback string) string {
	if app != nil {
		if app.ShouldIgnoreMissingKey() {
			return combineTokenExpressions(
				fmt.Sprintf("${{ steps.%s.outputs.token }}", dailyAICAppTokenStepID),
				fallback,
			)
		}
		return fmt.Sprintf("${{ steps.%s.outputs.token }}", dailyAICAppTokenStepID)
	}
	return fallback
}

type dailyAICGuardrail struct {
	daily              dailyaicredits.Resolved
	name, id, fallback string
	slash, label       bool
	limit              *string
	maxCredits         int64
	memory             *RepoMemoryEntry
}

func (refs jobActionRefs) dailyAICGuardrailSteps(input dailyAICGuardrail, origins *appTokenOrigins) []actions.Step {
	daily := input.daily
	pin := refs.Pin("actions/github-script")
	token := resolveDailyAICToken(daily.GitHubApp, input.fallback)
	condition := actions.Context(conditions.StripExpressionWrapper(admissionDailyAICFallbackIfExpr))
	var steps []actions.Step
	if input.memory != nil {
		entry := *input.memory
		if entry.GitHubAppForRead() != nil {
			mint, tokens := repoMemoryMint(entry, PermissionRead, string(constants.ActivationJobName), refs.federatedPin, admissionDailyAICFallbackIfExpr)
			origins.merge(tokens)
			steps = append(steps, mint...)
		}
		steps = append(steps, dailyAICRepoMemoryCloneStep(entry, dailyAICRepoMemoryDir(entry), admissionDailyAICFallbackIfExpr, entry.CreateOrphan))
	}
	// Only restore verified workflow-run artifacts, never cache prefix matches.
	scan := input.id != "" && !daily.UsesRepoMemory()
	slash, label := actions.Literal(strconv.FormatBool(input.slash)), actions.Literal(strconv.FormatBool(input.label))
	if scan {
		restore := activationScript(pin, "Restore daily AIC scan observations", "restore-daily-aic-cache-fallback", "restore_aic_scan_cache.cjs", token)
		restore.If = condition
		restore.SetEnv("GH_AW_HAS_SLASH_COMMAND", slash)
		restore.SetEnv("GH_AW_HAS_LABEL_COMMAND", label)
		steps = append(steps, restore)
	}
	step := activationScript(pin, "Check daily workflow token guardrail", "daily-ai-credits-workflow-guardrail", "check_daily_aic_workflow_guardrail.cjs", token)
	step.If = condition
	if daily.ContinueOnError {
		step.ContinueOnError = actions.Boolean(true)
	}
	step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(input.name))
	step.SetEnv("GH_AW_WORKFLOW_ID", actions.Literal(input.id))
	step.SetEnv("GH_AW_RUN_URL", actions.Literal(dailyAICRunURL))
	step.SetEnv("GH_AW_WORKFLOW_DISPATCH_AW_CONTEXT", actions.Context("github.event.inputs.aw_context || ''"))
	step.SetEnv("GH_AW_HAS_SLASH_COMMAND", slash)
	step.SetEnv("GH_AW_HAS_LABEL_COMMAND", label)
	step.SetEnv("GH_AW_GITHUB_TOKEN", actions.Literal(token))
	if limit := input.limit; limit != nil {
		step.SetEnv(maxDailyAICreditsEnvVar, actions.Literal(*limit))
	}
	if daily.Backend != "" {
		step.SetEnv(maxDailyAICBackendEnvVar, actions.Literal(daily.Backend))
	}
	if daily.UsesRepoMemory() {
		step.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_TRUSTED", actions.Context("steps.daily-aic-repo-memory-clone.outputs.cloned == 'true'"))
		step.SetEnv("GH_AW_ALLOW_INSECURE_REPO_MEMORY_AIC", actions.Context("vars.GH_AW_ALLOW_INSECURE_REPO_MEMORY_AIC || 'false'"))
		step.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_BRANCH_MISSING", actions.Context("steps.daily-aic-repo-memory-clone.outcome == 'success' && steps.daily-aic-repo-memory-clone.outputs.cloned == 'false'"))
	}
	if input.memory != nil {
		step.SetEnv("GH_AW_DAILY_AIC_REPO_MEMORY_DIR", actions.Literal(dailyAICRepoMemoryDir(*input.memory)))
	}
	step.SetEnv("GH_AW_MAX_AI_CREDITS", actions.Literal(dailyAICMaxCreditsEnvValue(input.maxCredits)))
	steps = append(steps, step)
	if scan {
		upload := actions.ActionStep{Uses: refs.Pin("actions/upload-artifact")}
		upload.Name = "Publish daily AIC scan observations"
		upload.If = actions.Context("always() && github.event_name != 'pull_request' && env.GH_AW_ADMISSION_RESULT != 'admitted' && env.GH_AW_MAX_DAILY_AI_CREDITS != ''")
		upload.ContinueOnError = actions.Boolean(true)
		upload.SetWith("name", actions.Literal("aic-usage-scan-v2"))
		upload.SetWith("path", actions.Literal("/tmp/gh-aw/agentic-workflow-usage-scan-v2.jsonl"))
		upload.SetWith("overwrite", actions.Boolean(true))
		upload.SetWith("if-no-files-found", actions.Literal("ignore"))
		upload.SetWith("retention-days", actions.Number(3))
		steps = append(steps, upload)
	}
	return steps
}

const dailyAICRunURL = "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}"

// dailyAICRepoMemoryEntry selects the repo-memory ledger for the repo-memory
// daily AIC backend. It prefers the memory with id "default" and otherwise
// falls back to the first configured memory.
func dailyAICRepoMemoryEntry(data *WorkflowData) (RepoMemoryEntry, bool) {
	if data == nil || !data.DailyAICredits.UsesRepoMemory() || data.EffectiveTools().Memory.Repo == nil {
		return RepoMemoryEntry{}, false
	}
	for _, memory := range data.EffectiveTools().Memory.Repo.Memories {
		if memory.ID == dailyAICDefaultRepoMemoryID {
			return memory, true
		}
	}
	return firstRepoMemoryEntry(data.EffectiveTools().Memory.Repo.Memories)
}

func firstRepoMemoryEntry(memories []RepoMemoryEntry) (RepoMemoryEntry, bool) {
	if len(memories) == 0 {
		return RepoMemoryEntry{}, false
	}
	return memories[0], true //nolint:uncheckedsliceindex // len(memories) is checked above.
}

func dailyAICRepoMemoryDir(memory RepoMemoryEntry) string {
	return constants.TmpRepoMemoryDir + memory.ID
}

// dailyAICLedgerHydrationDir returns a directory, distinct from the
// agent-writable repo-memory artifact directory, into which the push_repo_memory
// job clones a read-only snapshot of the committed ledger branch. This trusted
// snapshot is used to hydrate the ledger before appending the current run's
// entry, so accumulated history from other runs is never discarded.
func dailyAICLedgerHydrationDir(memory RepoMemoryEntry) string {
	return constants.TmpGhAwDir + "/daily-aic-ledger-source/" + memory.ID
}

// dailyAICRepoMemoryTargetRepo resolves the target repository reference for the
// repo-memory ledger, matching the resolution used for the primary repo-memory
// clone/push steps (defaulting to the current repository and appending ".wiki"
// for wiki-backed memories).
func dailyAICRepoMemoryTargetRepo(memory RepoMemoryEntry) string {
	return repoMemoryTargetRepo(memory, PermissionRead)
}

func dailyAICRepoMemoryCloneStep(memory RepoMemoryEntry, dir, condition string, createOrphan bool) actions.RunStep {
	token := "${{ github.token }}"
	if memory.GitHubAppForRead() != nil {
		token = repoMemoryAppToken(memory, PermissionRead)
	}
	if target := repoMemoryAppTargetCondition(memory, PermissionRead); target != "" {
		condition = combineGitHubIfExpressions(condition, target)
	}
	label := "repo-memory"
	if memory.Wiki {
		label = "wiki-memory"
	}
	var step actions.RunStep
	step.Name = fmt.Sprintf("Clone daily AIC %s ledger (%s)", label, memory.ID)
	step.ID = "daily-aic-repo-memory-clone"
	step.If = actions.Context(conditions.StripExpressionWrapper(condition))
	step.SetEnv("GH_TOKEN", actions.Literal(token))
	step.SetEnv("GITHUB_SERVER_URL", actions.Context("github.server_url"))
	step.SetEnv("BRANCH_NAME", actions.Literal(memory.BranchName))
	step.SetEnv("TARGET_REPO", actions.Literal(dailyAICRepoMemoryTargetRepo(memory)))
	step.SetEnv("MEMORY_DIR", actions.Literal(dir))
	step.SetEnv("CREATE_ORPHAN", actions.Literal(strconv.FormatBool(createOrphan)))
	step.Run = `bash "` + SetupActionDestinationShell + `/clone_repo_memory_branch.sh"`
	return step
}

func dailyAICMaxCreditsEnvValue(maxCredits int64) string {
	if maxCredits != 0 {
		return strconv.FormatInt(maxCredits, 10)
	}
	return compilerenv.BuildDefaultMaxAICreditsExpression(strconv.FormatInt(constants.DefaultMaxAICredits, 10))
}

func buildDailyAICActivationJobEnv(data *WorkflowData) map[string]string {
	if !hasMaxDailyAICGuardrail(data) || !hasMaxDailyAICFrontmatterConfig(data) {
		return nil
	}
	value := strings.TrimSpace(data.DailyAICredits.Limit)
	if value == "" {
		compilerActivationJobLog.Print("Daily AIC guardrail configured but max-daily-ai-credits value is empty; omitting activation job env")
		return nil
	}
	if conditions.IsExpression(value) {
		return map[string]string{maxDailyAICreditsEnvVar: value}
	}
	return map[string]string{maxDailyAICreditsEnvVar: strconv.Quote(value)}
}

// dailyAICQuotaStepCondition gates an activation step that consumes GitHub API
// quota after the daily-AIC guardrail. In enforce mode a handled quota stop
// skips the agent; later API steps must not turn it back into a failed
// activation. Warning mode is fail-open and keeps the condition unchanged.
// Returns nil when the condition is unchanged and empty.
func dailyAICQuotaStepCondition(data *WorkflowData, condition conditions.ConditionNode) conditions.ConditionNode {
	if !hasMaxDailyAICGuardrail(data) || data.DailyAICredits.ContinueOnError {
		return condition
	}
	guard := &conditions.ExpressionNode{Expression: "steps.daily-ai-credits-workflow-guardrail.outputs.daily_ai_credits_guardrail_status != 'quota_blocked'"}
	if condition == nil {
		return guard
	}
	return BuildAnd(condition, guard)
}
