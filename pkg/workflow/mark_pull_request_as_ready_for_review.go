package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var markPullRequestAsReadyForReviewLog = logger.New("workflow:mark_pull_request_as_ready_for_review")

type MarkPullRequestAsReadyForReviewConfig = model.MarkPullRequestAsReadyForReviewConfig

// parseMarkPullRequestAsReadyForReviewConfig handles mark-pull-request-as-ready-for-review configuration
func (c *safeOutputDecoder) parseMarkPullRequestAsReadyForReviewConfig(outputMap map[string]any) *MarkPullRequestAsReadyForReviewConfig {
	markPullRequestAsReadyForReviewLog.Print("Parsing mark-pull-request-as-ready-for-review config")
	config := parseConfigScaffoldWithPostProcess(outputMap, "mark-pull-request-as-ready-for-review", markPullRequestAsReadyForReviewLog,
		func(err error) *MarkPullRequestAsReadyForReviewConfig {
			return nil
		},
		func(config *MarkPullRequestAsReadyForReviewConfig) {
			// Postprocess: parse common target configuration (target, target-repo) and
			// filter configuration (required-labels, required-title-prefix) from the raw map,
			// as these fields require additional extraction beyond YAML unmarshaling.
			var configMap map[string]any
			if configVal, exists := outputMap["mark-pull-request-as-ready-for-review"]; exists {
				if cfgMap, ok := configVal.(map[string]any); ok {
					configMap = cfgMap
				} else {
					configMap = make(map[string]any)
				}
			}

			targetConfig, _ := ParseTargetConfig(configMap)
			config.SafeOutputTargetConfig = targetConfig

			filterConfig := ParseFilterConfig(configMap)
			config.SafeOutputFilterConfig = filterConfig

			markPullRequestAsReadyForReviewLog.Printf("Parsed mark-pull-request-as-ready-for-review config: target=%s", config.Target)
		})
	return config
}
