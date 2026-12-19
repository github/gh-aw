package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var linkSubIssueLog = logger.New("workflow:link_sub_issue")

type LinkSubIssueConfig = model.LinkSubIssueConfig

// parseLinkSubIssueConfig handles link-sub-issue configuration
func (c *safeOutputDecoder) parseLinkSubIssueConfig(outputMap map[string]any) *LinkSubIssueConfig {
	linkSubIssueLog.Print("Parsing link-sub-issue configuration")
	if configData, exists := outputMap["link-sub-issue"]; exists {
		linkSubIssueConfig := &LinkSubIssueConfig{}

		if configMap, ok := configData.(map[string]any); ok {
			linkSubIssueLog.Print("Found link-sub-issue config map")

			// Parse target config (target-repo) with validation
			targetConfig, isInvalid := ParseTargetConfig(configMap)
			if isInvalid {
				return nil // Invalid configuration (e.g., wildcard target-repo), return nil to cause validation error
			}
			linkSubIssueConfig.SafeOutputTargetConfig = targetConfig
			// Override AllowedRepos with expression-aware parsing (supports GitHub Actions expressions)
			linkSubIssueConfig.AllowedRepos = ParseStringArrayOrExprFromConfig(configMap, "allowed-repos", linkSubIssueLog)

			// Parse common base fields with default max of 5
			safeoutputs.ParseBase(configMap, &linkSubIssueConfig.BaseSafeOutputConfig, 5)

			// Parse parent-required-labels
			linkSubIssueConfig.ParentRequiredLabels = ParseStringArrayFromConfig(configMap, "parent-required-labels", linkSubIssueLog)

			// Parse parent-title-prefix
			linkSubIssueConfig.ParentTitlePrefix = extractStringFromMap(configMap, "parent-title-prefix", linkSubIssueLog)

			// Parse sub-required-labels
			linkSubIssueConfig.SubRequiredLabels = ParseStringArrayFromConfig(configMap, "sub-required-labels", linkSubIssueLog)

			// Parse sub-title-prefix
			linkSubIssueConfig.SubTitlePrefix = extractStringFromMap(configMap, "sub-title-prefix", linkSubIssueLog)

			linkSubIssueLog.Printf("Parsed link-sub-issue config: max=%v, parent_labels=%d, sub_labels=%d, target_repo=%s",
				linkSubIssueConfig.Max, len(linkSubIssueConfig.ParentRequiredLabels),
				len(linkSubIssueConfig.SubRequiredLabels), linkSubIssueConfig.TargetRepoSlug)
		} else {
			// If configData is nil or not a map, still set the default max
			linkSubIssueConfig.Max = defaultIntStr(5)
		}

		return linkSubIssueConfig
	}

	return nil
}
