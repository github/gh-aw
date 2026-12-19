package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var resolvePRReviewThreadLog = logger.New("workflow:resolve_pr_review_thread")

type ResolvePullRequestReviewThreadConfig = model.ResolvePullRequestReviewThreadConfig

// parseResolvePullRequestReviewThreadConfig handles resolve-pull-request-review-thread configuration
func (c *safeOutputDecoder) parseResolvePullRequestReviewThreadConfig(outputMap map[string]any) *ResolvePullRequestReviewThreadConfig {
	if configData, exists := outputMap["resolve-pull-request-review-thread"]; exists {
		resolvePRReviewThreadLog.Print("Parsing resolve-pull-request-review-thread configuration")
		config := &ResolvePullRequestReviewThreadConfig{}

		if configMap, ok := configData.(map[string]any); ok {
			resolvePRReviewThreadLog.Print("Found resolve-pull-request-review-thread config map")

			// Parse common base fields with default max of 10
			safeoutputs.ParseBase(configMap, &config.BaseSafeOutputConfig, 10)

			// Parse target config (target, target-repo, allowed-repos)
			targetConfig, _ := ParseTargetConfig(configMap)
			config.SafeOutputTargetConfig = targetConfig

			// Parse filter config (required-labels, required-title-prefix)
			config.SafeOutputFilterConfig = ParseFilterConfig(configMap)

			resolvePRReviewThreadLog.Printf("Parsed resolve-pull-request-review-thread config: max=%d, target_repo=%s", templatableIntValue(config.Max), config.TargetRepoSlug)
		} else {
			// If configData is nil or not a map, still set the default max
			config.Max = defaultIntStr(10)
		}

		return config
	}

	return nil
}
