package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var hideCommentLog = logger.New("workflow:hide_comment")

type HideCommentConfig = model.HideCommentConfig

// parseHideCommentConfig handles hide-comment configuration
func (c *safeOutputDecoder) parseHideCommentConfig(outputMap map[string]any) *HideCommentConfig {
	hideCommentLog.Print("Parsing hide-comment configuration")
	if configData, exists := outputMap["hide-comment"]; exists {
		hideCommentConfig := &HideCommentConfig{}

		if configMap, ok := configData.(map[string]any); ok {
			hideCommentLog.Print("Found hide-comment config map")

			// Parse target config (target-repo) with validation
			targetConfig, isInvalid := ParseTargetConfig(configMap)
			if isInvalid {
				return nil // Invalid configuration (e.g., wildcard target-repo), return nil to cause validation error
			}
			hideCommentConfig.SafeOutputTargetConfig = targetConfig
			if discussions, ok := configMap["discussions"].(bool); ok {
				hideCommentConfig.Discussions = &discussions
			}

			// Parse allowed-reasons
			if allowedReasons, exists := configMap["allowed-reasons"]; exists {
				if reasonsArray, ok := allowedReasons.([]any); ok {
					for _, reason := range reasonsArray {
						if reasonStr, ok := reason.(string); ok {
							hideCommentConfig.AllowedReasons = append(hideCommentConfig.AllowedReasons, reasonStr)
						}
					}
				}
			}

			// Parse common base fields with default max of 5
			safeoutputs.ParseBase(configMap, &hideCommentConfig.BaseSafeOutputConfig, 5)

			hideCommentLog.Printf("Parsed hide-comment config: max=%v, target_repo=%s",
				hideCommentConfig.Max, hideCommentConfig.TargetRepoSlug)
		} else {
			// If configData is nil or not a map, still set the default max
			hideCommentConfig.Max = defaultIntStr(5)
		}

		return hideCommentConfig
	}

	return nil
}
