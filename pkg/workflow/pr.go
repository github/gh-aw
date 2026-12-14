package workflow

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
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
	return shouldGeneratePRCheckoutStepWithPerms(data, nil)
}

func (c *Compiler) shouldGeneratePRCheckoutStep(data *WorkflowData) bool {
	return shouldGeneratePRCheckoutStepWithPerms(data, c.cachedPermissions(data))
}

func shouldGeneratePRCheckoutStepWithPerms(data *WorkflowData, perms *Permissions) bool {
	if data.Slices.Checkout.Disabled || data.Triggers.pullRequestTargetOnly() || isPRCheckoutDisabled(data) {
		return false
	}
	if !canRestoreAgentConfigFolders(data) {
		return false
	}
	if perms != nil {
		return perms.HasContentsReadAccess()
	}
	return NewPermissionsParser(data.Permissions).HasContentsReadAccess()
}

func isPRCheckoutDisabled(data *WorkflowData) bool {
	if data == nil {
		return false
	}
	for _, checkout := range data.Slices.Checkout.Entries {
		if checkout != nil && checkout.PullRequest != nil && !*checkout.PullRequest {
			return true
		}
	}
	return false
}

func (c *Compiler) shouldRestoreAgentConfigFolders(data *WorkflowData, engine CodingAgentEngine) bool {
	return c.shouldGeneratePRCheckoutStep(data) ||
		(dynamicWorkflowsEnabled(engine, data.EngineConfig) && canRestoreAgentConfigFolders(data))
}

// The activation snapshot belongs to the workflow repository. Do not copy it
// into a different repository checked out at the workspace root.
func canRestoreAgentConfigFolders(data *WorkflowData) bool {
	if data.CustomSteps != "" && ContainsCheckout(data.CustomSteps) {
		return false
	}
	for _, checkout := range data.Slices.Checkout.Entries {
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
	folders = append(folders, ambientFolders(data)...)
	files = []string{"AGENTS.md"}

	if registry != nil {
		engineID := strings.ToLower(resolveActivationEngineID(data))
		engine, err := registry.GetEngine(engineID)
		if err != nil {
			engine, err = registry.GetEngineByPrefix(engineID)
		}
		if err == nil {
			if provider, ok := engine.(AgentFileProvider); ok {
				for _, prefix := range provider.GetAgentManifestPathPrefixes() {
					if folder := strings.TrimSuffix(prefix, "/"); folder != "" {
						folders = append(folders, folder)
					}
				}
				files = append(files, provider.GetAgentManifestFiles()...)
			}
		}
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

// generateSaveBaseGitHubFoldersStep generates step strings (for the activation job) that
// snapshot agent config folders and root instruction files from the workspace into
// /tmp/gh-aw/base/. The folder and file lists contain platform defaults, the selected
// engine's manifests, and ambient folders.
//
// folders: the agent config directories to snapshot (e.g. ".agents", ".claude", ".github")
// files:   the root instruction files to snapshot (e.g. "AGENTS.md", "CLAUDE.md")
func generateSaveBaseGitHubFoldersStep(folders, files []string, stageCopilotSDKAgents bool) []string {
	var lines []string
	lines = append(lines, "      - name: Save agent config folders for base branch restoration\n")
	lines = append(lines, "        env:\n")
	lines = append(lines, fmt.Sprintf("          GH_AW_AGENT_FOLDERS: \"%s\"\n", strings.Join(folders, " ")))
	lines = append(lines, fmt.Sprintf("          GH_AW_AGENT_FILES: \"%s\"\n", strings.Join(files, " ")))
	if stageCopilotSDKAgents {
		lines = append(lines, "          GH_AW_STAGE_COPILOT_SDK_AGENTS: \"true\"\n")
	}
	lines = append(lines, "        run: |\n")
	lines = append(lines, "          bash \"${RUNNER_TEMP}/gh-aw/actions/save_base_github_folders.sh\"\n")
	return lines
}

// generateRestoreBaseGitHubFoldersStep generates a step (for the agent job) that restores
// engine-declared agent config folders and files from the activation artifact.
// This prevents fork PRs from injecting malicious skill or instruction files.
// With afterPRCheckout set, restoration requires a successful PR checkout.
// Otherwise it runs whenever the activation snapshot is available.
//
// folders: the agent config directories to restore (must match save step)
// files:   the root instruction files to restore (must match save step)
func generateRestoreBaseGitHubFoldersStep(yaml *strings.Builder, folders, files []string, afterPRCheckout bool) {
	prLog.Print("Generating step to restore agent config folders from base branch")
	yaml.WriteString("      - name: Restore agent config folders from base branch\n")
	if afterPRCheckout {
		yaml.WriteString("        if: steps.checkout-pr.outputs.checked_out == 'true'\n")
	}
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_AGENT_FOLDERS: \"" + strings.Join(folders, " ") + "\"\n")
	yaml.WriteString("          GH_AW_AGENT_FILES: \"" + strings.Join(files, " ") + "\"\n")
	if afterPRCheckout {
		yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/restore_base_github_folders.sh\"\n")
	} else {
		yaml.WriteString("        run: |\n")
		yaml.WriteString("          if [ -d /tmp/gh-aw/base ]; then\n")
		yaml.WriteString("            bash \"${RUNNER_TEMP}/gh-aw/actions/restore_base_github_folders.sh\"\n")
		yaml.WriteString("          fi\n")
	}
}

// generatePRReadyForReviewCheckout generates a step to checkout the PR branch when PR context is available
func (c *Compiler) generatePRReadyForReviewCheckout(yaml *strings.Builder, data *WorkflowData) {
	prLog.Print("Generating PR checkout step")
	// Check that permissions allow contents read access
	if !c.shouldGeneratePRCheckoutStep(data) {
		prLog.Print("Skipping PR checkout step: no contents read access")
		return // No contents read access, cannot checkout
	}

	// Determine script loading method based on action mode
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	useRequire := setupActionRef != ""

	// Always add the step with a condition that checks if PR context is available
	yaml.WriteString("      - name: Checkout PR branch\n")
	yaml.WriteString("        id: checkout-pr\n")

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
	RenderConditionAsIf(yaml, condition, "          ")
	writePRReadyForReviewCheckoutAction(yaml, data, useRequire, c.pinServices())
}

func writePRReadyForReviewCheckoutAction(yaml *strings.Builder, data *WorkflowData, useRequire bool, pins ...actionPinServices) {
	var activePins actionPinServices
	if len(pins) > 0 {
		activePins = pins[0]
	}
	// Use actions/github-script instead of shell script
	yaml.WriteString("        uses: " + getCachedActionPinWithPins("actions/github-script", data, activePins) + "\n")

	// Add env section with GH_TOKEN for gh CLI
	// Use safe-outputs github-token if available, otherwise default token
	safeOutputsToken := ""
	if data.SafeOutputs != nil && data.SafeOutputs.GitHubToken != "" {
		safeOutputsToken = data.SafeOutputs.GitHubToken
	}
	resolvedToken := resolveGitHubToken(safeOutputsToken)
	prLog.Print("PR checkout step configured with GitHub token")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_TOKEN: " + resolvedToken + "\n")
	writeDirectPRCheckoutBindings(yaml, data)
	for _, checkout := range data.Slices.Checkout.Entries {
		if checkout != nil && checkout.PullRequestFloatingHead {
			yaml.WriteString("          GH_AW_PULL_REQUEST_FLOATING_HEAD: \"true\"\n")
			break
		}
	}
	if len(data.Slices.TriggerAccess.Bots) > 0 {
		yaml.WriteString("          GH_AW_ALLOWED_BOTS: " + strconv.Quote(strings.Join(data.Slices.TriggerAccess.Bots, ",")) + "\n")
	}

	yaml.WriteString("        with:\n")

	// Add github-token to make it available to the GitHub API client
	yaml.WriteString("          github-token: " + resolvedToken + "\n")

	yaml.WriteString("          script: |\n")

	if useRequire {
		// Use require() to load script from copied files using setup_globals helper
		yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
		yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
		yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/checkout_pr_branch.cjs');\n")
		yaml.WriteString("            await main();\n")
	} else {
		// Inline JavaScript: Attach GitHub Actions builtin objects to global scope before script execution
		yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
		yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")

		// Add the JavaScript for checking out the PR branch
		WriteJavaScriptToYAML(yaml, "const { main } = require('${{ runner.temp }}/gh-aw/actions/checkout_pr_branch.cjs'); await main();")
	}
}

func writeDirectPRCheckoutBindings(yaml *strings.Builder, data *WorkflowData) {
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
	if targetRepo == "" && data.TrialLogicalRepo != "" {
		targetRepo = data.TrialLogicalRepo
	}
	if strings.Contains(targetRepo, "${{") && !directPRRepoExpression.MatchString(targetRepo) {
		targetRepo = "unresolved"
	}
	yaml.WriteString("          GH_AW_DIRECT_PR_TARGET: " + strconv.Quote(push.Target) + "\n")
	yaml.WriteString("          GH_AW_DIRECT_PR_TARGET_REPO: " + strconv.Quote(targetRepo) + "\n")
	if len(push.AllowedRepos) > 0 {
		yaml.WriteString("          GH_AW_DIRECT_PR_MULTIPLE_REPOS: \"true\"\n")
	}
	if data.TrialLogicalRepo != "" {
		yaml.WriteString("          GH_AW_DIRECT_PR_CHECKOUT_REPO: " + strconv.Quote(data.TrialLogicalRepo) + "\n")
	} else {
		for _, checkout := range data.Slices.Checkout.Entries {
			if checkout != nil && checkout.Path == "" && checkout.Repository != "" {
				yaml.WriteString("          GH_AW_DIRECT_PR_CHECKOUT_REPO: " + strconv.Quote(checkout.Repository) + "\n")
				break
			}
		}
	}
}
