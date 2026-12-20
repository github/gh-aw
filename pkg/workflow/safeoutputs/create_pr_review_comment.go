package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var createPRReviewCommentLog = logger.New("workflow:create_pr_review_comment")

func (c *safeOutputDecoder) parsePullRequestReviewCommentsConfig(outputMap map[string]any) *model.CreatePullRequestReviewCommentsConfig {
	if _, exists := outputMap["create-pull-request-review-comment"]; !exists {
		createPRReviewCommentLog.Printf("Configuration not found")
		return nil
	}

	createPRReviewCommentLog.Printf("Parsing PR review comment configuration")

	configData := outputMap["create-pull-request-review-comment"]
	prReviewCommentsConfig := &model.CreatePullRequestReviewCommentsConfig{Side: "RIGHT"} // Default side is RIGHT

	if configMap, ok := configData.(map[string]any); ok {
		prReviewCommentsConfig.RequireFreshSnapshot, _ = configMap["require-fresh-snapshot"].(bool)
		// Parse side
		if side, exists := configMap["side"]; exists {
			if sideStr, ok := side.(string); ok {
				// Validate side value
				if sideStr == "LEFT" || sideStr == "RIGHT" {
					prReviewCommentsConfig.Side = sideStr
				}
			}
		}

		// Parse target
		if targetStr := extractTargetFromMap(configMap, createPRReviewCommentLog); targetStr != "" {
			prReviewCommentsConfig.Target = targetStr
		}

		// Parse target-repo using shared helper with validation
		targetRepoSlug, isInvalid := parseTargetRepoWithValidation(configMap)
		if isInvalid {
			return nil // Invalid configuration, return nil to cause validation error
		}
		prReviewCommentsConfig.TargetRepoSlug = targetRepoSlug

		if commitId, exists := configMap["commit-id"]; exists {
			if commitIdStr, ok := commitId.(string); ok {
				prReviewCommentsConfig.CommitId = commitIdStr
			}
		}

		// Parse common base fields with default max of 10
		ParseBase(configMap, &prReviewCommentsConfig.BaseSafeOutputConfig, 10)
	} else {
		// If configData is nil or not a map (e.g., "create-pull-request-review-comment:" with no value),
		// still set the default max
		prReviewCommentsConfig.Max = DefaultIntStr(10)
	}

	return prReviewCommentsConfig
}
