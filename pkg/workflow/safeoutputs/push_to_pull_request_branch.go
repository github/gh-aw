package safeoutputs

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var pushToPullRequestBranchLog = logger.New("workflow:push_to_pull_request_branch")

// parsePushToPullRequestBranchConfig handles push-to-pull-request-branch configuration
func (c *safeOutputDecoder) parsePushToPullRequestBranchConfig(outputMap map[string]any) *model.PushToPullRequestBranchConfig {
	configData, exists := outputMap["push-to-pull-request-branch"]
	if !exists {
		return nil
	}
	pushToPullRequestBranchLog.Print("Parsing push-to-pull-request-branch configuration")
	pushToBranchConfig := &model.PushToPullRequestBranchConfig{IfNoChanges: "warn"}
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
	ParseBase(configMap, &pushToBranchConfig.BaseSafeOutputConfig, 0)
	return pushToBranchConfig
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchConstraints(configMap map[string]any, config *model.PushToPullRequestBranchConfig) {
	if targetStr := extractTargetFromMap(configMap, pushToPullRequestBranchLog); targetStr != "" {
		config.Target = targetStr
	}
	if ifNoChanges, exists := configMap["if-no-changes"]; exists {
		if value, ok := ifNoChanges.(string); ok {
			switch value {
			case "warn", "error", "ignore":
				config.IfNoChanges = value
			default:
				c.notices = append(c.notices, Notice{
					Message:        fmt.Sprintf("invalid if-no-changes value '%s', using default 'warn'", value),
					VerboseWarning: true,
				})
			}
		}
	}
	if value, ok := configMap["ignore-missing-branch-failure"].(bool); ok {
		config.IgnoreMissingBranchFailure = value
	}
	config.TitlePrefix = ExtractStringFromMap(configMap, "required-title-prefix", pushToPullRequestBranchLog)
	if config.TitlePrefix == "" {
		config.TitlePrefix = ExtractStringFromMap(configMap, "title-prefix", pushToPullRequestBranchLog)
	}
	config.RequiredAuthor = ExtractStringFromMap(configMap, "required-author", pushToPullRequestBranchLog)
	config.RequiredLabels = ParseStringArrayOrExprFromConfig(configMap, "required-labels", pushToPullRequestBranchLog)
	if len(config.RequiredLabels) == 0 {
		config.RequiredLabels = ParseStringArrayOrExprFromConfig(configMap, "labels", pushToPullRequestBranchLog)
	}
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchRepository(configMap map[string]any, config *model.PushToPullRequestBranchConfig) {
	if value, ok := configMap["commit-title-suffix"].(string); ok {
		config.CommitTitleSuffix = value
	}
	if value, ok := configMap["github-token-for-extra-empty-commit"].(string); ok {
		config.GithubTokenForExtraEmptyCommit = value
		pushToPullRequestBranchLog.Printf("Extra empty commit token configured")
	}
	config.TargetRepoSlug = ExtractStringFromMap(configMap, "target-repo", pushToPullRequestBranchLog)
	config.HeadRepoSlug = ExtractStringFromMap(configMap, "head-repo", pushToPullRequestBranchLog)
	config.HeadGitHubToken = ExtractStringFromMap(configMap, "head-github-token", pushToPullRequestBranchLog)
	if headAppData, exists := configMap["head-github-app"]; exists {
		if headAppMap, ok := headAppData.(map[string]any); ok {
			pushToPullRequestBranchLog.Print("Parsed head-github-app from config")
			config.HeadGitHubApp = ParseAppConfig(headAppMap)
		}
	}
	config.BaseBranch = ExtractStringFromMap(configMap, "base-branch", pushToPullRequestBranchLog)
	config.AllowedRepos = ParseStringArrayOrExprFromConfig(configMap, "allowed-repos", pushToPullRequestBranchLog)
}

func (c *safeOutputDecoder) parsePushToPullRequestBranchFilePolicies(configMap map[string]any, config *model.PushToPullRequestBranchConfig) {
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

func (c *safeOutputDecoder) parsePushToPullRequestBranchTransport(configMap map[string]any, config *model.PushToPullRequestBranchConfig) {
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

func (c *safeOutputDecoder) parsePushToPullRequestBranchOptions(configMap map[string]any, config *model.PushToPullRequestBranchConfig) {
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
