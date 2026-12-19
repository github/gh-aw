package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var pushToPullRequestBranchLog = logger.New("workflow:push_to_pull_request_branch")

type PushToPullRequestBranchConfig = model.PushToPullRequestBranchConfig

// buildCheckoutRepository generates a checkout step with optional target repository and custom token
// Parameters:
//   - steps: existing steps to append to
//   - c: compiler instance for trialMode checks
//   - targetRepoSlug: optional target repository (e.g., "org/repo") for cross-repo operations
//     If empty, checks out the source repository (github.repository)
//     If set, checks out the specified target repository
//   - customToken: optional custom GitHub token for authentication
//     If empty, uses default GH_AW_GITHUB_TOKEN || GITHUB_TOKEN fallback
func buildCheckoutRepository(steps []string, c *compilation, targetRepoSlug string, customToken string) []string {
	pushToPullRequestBranchLog.Printf("Building checkout repository step: targetRepo=%s, trialMode=%t", targetRepoSlug, c.trialMode)

	steps = append(steps, "      - name: Checkout repository\n")
	steps = append(steps, fmt.Sprintf("        uses: %s\n", getActionPin("actions/checkout")))
	steps = append(steps, "        with:\n")

	// Determine which repository to check out
	// Priority: targetRepoSlug > trialLogicalRepoSlug > default (source repo)
	effectiveTargetRepo := targetRepoSlug
	if c.trialMode && c.trialLogicalRepoSlug != "" {
		effectiveTargetRepo = c.trialLogicalRepoSlug
		pushToPullRequestBranchLog.Printf("Trial mode: using logical repo slug: %s", effectiveTargetRepo)
	}

	// Set repository parameter if we're checking out a different repo
	if effectiveTargetRepo != "" {
		pushToPullRequestBranchLog.Printf("Checking out non-default repository: %s", effectiveTargetRepo)
		steps = append(steps, fmt.Sprintf("          repository: %s\n", effectiveTargetRepo))
	}

	steps = append(steps, "          persist-credentials: false\n")
	steps = append(steps, "          fetch-depth: 0\n")

	// Add token for trial mode or when checking out a different repository
	if c.trialMode || targetRepoSlug != "" {
		// Use custom token if provided, otherwise use default fallback
		token := customToken
		if token == "" {
			token = "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
		}
		pushToPullRequestBranchLog.Printf("Adding authentication token to checkout step (customToken=%t)", customToken != "")
		steps = append(steps, fmt.Sprintf("          token: %s\n", token))
	}

	return steps
}

// parsePushToPullRequestBranchConfig handles push-to-pull-request-branch configuration
func (c *safeOutputDecoder) parsePushToPullRequestBranchConfig(outputMap map[string]any) *PushToPullRequestBranchConfig {
	configData, exists := outputMap["push-to-pull-request-branch"]
	if !exists {
		return nil
	}
	pushToPullRequestBranchLog.Print("Parsing push-to-pull-request-branch configuration")
	pushToBranchConfig := &PushToPullRequestBranchConfig{IfNoChanges: "warn"}
	if configData == nil {
		return pushToBranchConfig
	}
	configMap, ok := configData.(map[string]any)
	if !ok {
		return pushToBranchConfig
	}

	c.parsePushToPullRequestBranchConstraints(configMap, pushToBranchConfig)
	c.parsePushToPullRequestBranchRepository(configMap, pushToBranchConfig)
	c.parsePushToPullRequestBranchFilePolicies(configMap, pushToBranchConfig)
	c.parsePushToPullRequestBranchTransport(configMap, pushToBranchConfig)
	c.parsePushToPullRequestBranchOptions(configMap, pushToBranchConfig)
	safeoutputs.ParseBase(configMap, &pushToBranchConfig.BaseSafeOutputConfig, 0)
	return pushToBranchConfig
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchConstraints(configMap map[string]any, config *PushToPullRequestBranchConfig) {
	if targetStr := extractTargetFromMap(configMap, pushToPullRequestBranchLog); targetStr != "" {
		config.Target = targetStr
	}
	if ifNoChanges, exists := configMap["if-no-changes"]; exists {
		if value, ok := ifNoChanges.(string); ok {
			switch value {
			case "warn", "error", "ignore":
				config.IfNoChanges = value
			default:
				c.notices = append(c.notices, safeOutputNotice{
					message:        fmt.Sprintf("invalid if-no-changes value '%s', using default 'warn'", value),
					verboseWarning: true,
				})
			}
		}
	}
	if value, ok := configMap["ignore-missing-branch-failure"].(bool); ok {
		config.IgnoreMissingBranchFailure = value
	}
	config.TitlePrefix = extractStringFromMap(configMap, "required-title-prefix", pushToPullRequestBranchLog)
	if config.TitlePrefix == "" {
		config.TitlePrefix = extractStringFromMap(configMap, "title-prefix", pushToPullRequestBranchLog)
	}
	config.RequiredAuthor = extractStringFromMap(configMap, "required-author", pushToPullRequestBranchLog)
	config.RequiredLabels = ParseStringArrayOrExprFromConfig(configMap, "required-labels", pushToPullRequestBranchLog)
	if len(config.RequiredLabels) == 0 {
		config.RequiredLabels = ParseStringArrayOrExprFromConfig(configMap, "labels", pushToPullRequestBranchLog)
	}
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchRepository(configMap map[string]any, config *PushToPullRequestBranchConfig) {
	if value, ok := configMap["commit-title-suffix"].(string); ok {
		config.CommitTitleSuffix = value
	}
	if value, ok := configMap["github-token-for-extra-empty-commit"].(string); ok {
		config.GithubTokenForExtraEmptyCommit = value
		pushToPullRequestBranchLog.Printf("Extra empty commit token configured")
	}
	config.TargetRepoSlug = extractStringFromMap(configMap, "target-repo", pushToPullRequestBranchLog)
	config.HeadRepoSlug = extractStringFromMap(configMap, "head-repo", pushToPullRequestBranchLog)
	config.HeadGitHubToken = extractStringFromMap(configMap, "head-github-token", pushToPullRequestBranchLog)
	if headAppData, exists := configMap["head-github-app"]; exists {
		if headAppMap, ok := headAppData.(map[string]any); ok {
			pushToPullRequestBranchLog.Print("Parsed head-github-app from config")
			config.HeadGitHubApp = parseAppConfig(headAppMap)
		}
	}
	config.BaseBranch = extractStringFromMap(configMap, "base-branch", pushToPullRequestBranchLog)
	config.AllowedRepos = ParseStringArrayOrExprFromConfig(configMap, "allowed-repos", pushToPullRequestBranchLog)
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchFilePolicies(configMap map[string]any, config *PushToPullRequestBranchConfig) {
	config.ProtectedFilesExclude = preprocessProtectedFilesField(configMap, pushToPullRequestBranchLog)
	manifestFilesEnums := []string{"blocked", "allowed", "fallback-to-issue", "request_review", "request-review"}
	validateStringEnumField(configMap, "protected-files", manifestFilesEnums, pushToPullRequestBranchLog)
	if value, ok := configMap["protected-files"].(string); ok {
		normalised := normaliseProtectedFilesPolicy(value)
		config.ManifestFilesPolicy = &normalised
	}
	config.AllowedFiles = ParseStringArrayFromConfig(configMap, "allowed-files", pushToPullRequestBranchLog)
	config.ExcludedFiles = ParseStringArrayFromConfig(configMap, "excluded-files", pushToPullRequestBranchLog)
	if value, ok := configMap["exclude-lock-yml"].(bool); ok {
		config.ExcludeLockYml = value
	}
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchTransport(configMap map[string]any, config *PushToPullRequestBranchConfig) {
	if maxPatchSize, exists := configMap["max-patch-size"]; exists {
		if value, ok := typeutil.ParseIntValue(maxPatchSize); ok && value > 0 {
			config.MaxPatchSize = value
		}
	}
	patchFormatEnums := []string{"am", "bundle"}
	validateStringEnumField(configMap, "patch-format", patchFormatEnums, pushToPullRequestBranchLog)
	if value, ok := configMap["patch-format"].(string); ok {
		config.PatchFormat = value
	}
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchOptions(configMap map[string]any, config *PushToPullRequestBranchConfig) {
	if value, ok := configMap["fallback-as-pull-request"].(bool); ok {
		config.FallbackAsPullRequest = &value
	}
	if value, ok := configMap["signed-commits"].(bool); ok {
		config.SignedCommits = &value
	}
	if value, ok := configMap["allow-full-history-fetch"].(bool); ok {
		config.AllowFullHistoryFetch = value
	}
	if value, ok := configMap["allow-merged-base-baseline"].(bool); ok {
		config.AllowMergedBaseBaseline = value
	}
	if value, ok := configMap["allow-workflows"].(bool); ok {
		config.AllowWorkflows = value
	}
	if value, ok := configMap["check-branch-protection"].(bool); ok {
		config.CheckBranchProtection = &value
	}
}
