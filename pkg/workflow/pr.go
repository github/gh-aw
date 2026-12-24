package workflow

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var prLog = logger.New("workflow:pr")
var directPRRepoExpression = regexp.MustCompile(`^\$\{\{\s*(?:inputs(?:\.[A-Za-z_][A-Za-z0-9_-]*|\['[A-Za-z_][A-Za-z0-9_-]*'\])|vars\.[A-Za-z_][A-Za-z0-9_]*|github\.repository)\s*\}\}$`)
var directPRTargetExpression = regexp.MustCompile(`^\$\{\{\s*(?:inputs|github\.event\.inputs)(?:\.pull_request_number|\['pull_request_number'\])\s*\}\}$`)

// ShouldGeneratePRCheckoutStep returns true if the checkout-pr step should be generated
// based on the workflow permissions and checkout configuration.
// The step requires contents read access and checkout must not be disabled.
// For pull_request_target-only workflows (where pull_request is not also a trigger),
// the step is always suppressed regardless of checkout configuration:
// checkout_pr_branch.cjs fetches refs/pull/<n>/head (the untrusted PR head),
// which replaces any safe base-SHA checkout and is inaccessible for fork PRs.
func ShouldGeneratePRCheckoutStep(data *WorkflowData) bool {
	if data.Checkout.Disabled || data.Triggers.PullRequestTargetOnly() || isPRCheckoutDisabled(data.Checkout.Entries) {
		return false
	}
	if !canRestoreAgentConfigFolders(data) {
		return false
	}
	return data.Permissions.HasContentsReadAccess()
}

func isPRCheckoutDisabled(entries []*CheckoutConfig) bool {
	for _, checkout := range entries {
		if checkout != nil && checkout.PullRequest != nil && !*checkout.PullRequest {
			return true
		}
	}
	return false
}

func shouldRestoreAgentConfigFolders(data *WorkflowData, engine CodingAgentEngine) bool {
	return ShouldGeneratePRCheckoutStep(data) ||
		(dynamicWorkflowsEnabled(engine, data.Engine) && canRestoreAgentConfigFolders(data))
}

// The activation snapshot belongs to the workflow repository. Do not copy it
// into a different repository checked out at the workspace root.
func canRestoreAgentConfigFolders(data *WorkflowData) bool {
	if ContainsCheckout(data.Steps) {
		return false
	}
	for _, checkout := range data.Checkout.Entries {
		if checkout == nil {
			continue
		}
		checkoutPath := path.Clean(strings.ReplaceAll(checkout.Path, "\\", "/"))
		if checkoutPath != "." && !strings.Contains(checkout.Path, "${{") {
			continue
		}
		repository := strings.TrimSpace(checkout.Repository)
		if checkout.Wiki || (repository != "" && repository != "${{ github.repository }}") {
			return false
		}
	}
	return true
}

func resolveAgentManifestPaths(registry *EngineRegistry, data *WorkflowData) (folders, files []string) {
	folders = []string{".agents", ".github"}
	folders = append(folders, data.AmbientFolders.Folders...)
	files = []string{"AGENTS.md"}

	var engine agentrun.Runtime
	if data != nil && data.EngineDefinitions.ByID != nil {
		engine = actionPinServices{engineRegistry: registry}.settings(data).ResolvedRuntime()
	}
	if engine == nil && registry != nil {
		engineID := strings.ToLower(resolveActivationEngineID(data))
		var err error
		engine, err = registry.GetEngine(engineID)
		if err != nil {
			engine, _ = registry.GetEngineByPrefix(engineID)
		}
	}
	if provider, ok := engine.(AgentFileProvider); ok {
		for _, prefix := range provider.GetAgentManifestPathPrefixes() {
			if folder := strings.TrimSuffix(prefix, "/"); folder != "" {
				folders = append(folders, folder)
			}
		}
		files = append(files, provider.GetAgentManifestFiles()...)
	}

	return sortedUniqueStrings(folders), sortedUniqueStrings(files)
}

func sortedUniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	slices.Sort(result)
	return result
}

func generateSaveBaseGitHubFoldersStep(folders, files []string, stage bool) actions.RunStep {
	step := actions.RunStep{Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/save_base_github_folders.sh\"\n"}
	step.Name = "Save agent config folders for base branch restoration"
	step.SetEnv("GH_AW_AGENT_FOLDERS", actions.Literal(strings.Join(folders, " ")))
	step.SetEnv("GH_AW_AGENT_FILES", actions.Literal(strings.Join(files, " ")))
	if stage {
		step.SetEnv("GH_AW_STAGE_COPILOT_SDK_AGENTS", actions.Literal("true"))
	}
	return step
}

func restoreBaseGitHubFoldersStep(folders, files []string, afterPRCheckout bool) actions.RunStep {
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/restore_base_github_folders.sh"`}
	step.Name = "Restore agent config folders from base branch"
	step.SetEnv("GH_AW_AGENT_FOLDERS", actions.Literal(strings.Join(folders, " ")))
	step.SetEnv("GH_AW_AGENT_FILES", actions.Literal(strings.Join(files, " ")))
	if afterPRCheckout {
		step.If = actions.Context("steps.checkout-pr.outputs.checked_out == 'true'")
	} else {
		step.Run = "if [ -d /tmp/gh-aw/base ]; then\n  " + step.Run + "\nfi\n"
	}
	return step
}

// Keep this script on the legacy path until Windows setup imports can be
// converted without changing the generated runner.temp references.
func generatePRReadyForReviewCheckout(data *WorkflowData, useRequire bool, pins actionPinServices) actions.Step {
	prLog.Print("Generating PR checkout step")
	// Check that permissions allow contents read access
	if !ShouldGeneratePRCheckoutStep(data) {
		prLog.Print("Skipping PR checkout step: no contents read access")
		return nil // No contents read access, cannot checkout
	}

	// Build condition that checks if github.event.pull_request exists (for pull_request events)
	// OR github.event.issue.pull_request exists (for issue_comment events on PRs).
	// Note: issue_comment events on PRs do NOT set github.event.pull_request; instead
	// github.event.issue.pull_request is set to indicate the issue is a PR.
	// The checkout script parses aw_context and skips dispatches without valid PR
	// context; parsing free-text input in an if expression can fail the whole job.
	condition := BuildOr(
		BuildOr(
			BuildPropertyAccess("github.event.pull_request"),
			BuildPropertyAccess("github.event.issue.pull_request"),
		),
		BuildEventTypeEquals("workflow_dispatch"),
	)
	step := writePRReadyForReviewCheckoutAction(data, useRequire, pins)
	step.Name, step.ID = "Checkout PR branch", "checkout-pr"
	step.If = actions.Context(RenderCondition(condition))
	step.BlockIf = true
	return step
}

func writePRReadyForReviewCheckoutAction(data *WorkflowData, useRequire bool, activePins actionPinServices) actions.ActionStep {
	step := actions.ActionStep{Uses: getCachedActionPinWithPins("actions/github-script", &data.Document, activePins)}
	// Add env section with GH_TOKEN for gh CLI
	// Use safe-outputs github-token if available, otherwise default token
	safeOutputsToken := ""
	if data.SafeOutputs != nil && data.SafeOutputs.GitHubToken != "" {
		safeOutputsToken = data.SafeOutputs.GitHubToken
	}
	resolvedToken := resolveGitHubToken(safeOutputsToken)
	prLog.Print("PR checkout step configured with GitHub token")
	step.SetEnv("GH_TOKEN", actions.Literal(resolvedToken))
	writeDirectPRCheckoutBindings(&step, data, activePins.trial)
	for _, checkout := range data.Checkout.Entries {
		if checkout != nil && checkout.PullRequestFloatingHead {
			step.SetEnv("GH_AW_PULL_REQUEST_FLOATING_HEAD", actions.Literal("true"))
			break
		}
	}
	if len(data.Triggers.TriggerAccess.Bots) > 0 {
		step.SetEnv("GH_AW_ALLOWED_BOTS", actions.Literal(strings.Join(data.Triggers.TriggerAccess.Bots, ",")))
	}

	step.SetWith("github-token", actions.Literal(resolvedToken))
	script := scriptMain("checkout_pr_branch.cjs")
	if !useRequire {
		script = workflowyaml.RunnerTempScript(workflowyaml.GitHubScriptSetupBody(false) + "const { main } = require('" + SetupActionDestination + "/checkout_pr_branch.cjs'); await main();\n")
	}
	step.SetWith("script", actions.Literal(script))
	return step
}

func writeDirectPRCheckoutBindings(step *actions.ActionStep, data *WorkflowData, trial trialPolicy) {
	if data.SafeOutputs == nil || data.SafeOutputs.PushToPullRequestBranch == nil {
		return
	}
	push := data.SafeOutputs.PushToPullRequestBranch
	target := strings.TrimSpace(push.Target)
	_, numericTargetErr := strconv.ParseUint(strings.TrimPrefix(target, "#"), 10, 64)
	if !directPRTargetExpression.MatchString(target) && (target == "" || numericTargetErr != nil) {
		return
	}
	targetRepo := push.TargetRepoSlug
	if targetRepo == "" && trial.LogicalRepo != "" {
		targetRepo = trial.LogicalRepo
	}
	if strings.Contains(targetRepo, "${{") && !directPRRepoExpression.MatchString(targetRepo) {
		targetRepo = "unresolved"
	}
	step.SetEnv("GH_AW_DIRECT_PR_TARGET", actions.Literal(push.Target))
	step.SetEnv("GH_AW_DIRECT_PR_TARGET_REPO", actions.Literal(targetRepo))
	if len(push.AllowedRepos) > 0 {
		step.SetEnv("GH_AW_DIRECT_PR_MULTIPLE_REPOS", actions.Literal("true"))
	}
	if trial.LogicalRepo != "" {
		step.SetEnv("GH_AW_DIRECT_PR_CHECKOUT_REPO", actions.Literal(trial.LogicalRepo))
	} else {
		for _, checkout := range data.Checkout.Entries {
			if checkout != nil && checkout.Path == "" && checkout.Repository != "" {
				step.SetEnv("GH_AW_DIRECT_PR_CHECKOUT_REPO", actions.Literal(checkout.Repository))
				break
			}
		}
	}
}
