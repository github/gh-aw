// This file provides configuration types and parsing for the update-pull-request safe output.
//
// For shared update entity infrastructure (types, generic parsers, field parsing modes),
// see update_entity_helpers.go.

package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var updatePullRequestLog = logger.New("workflow:update_pull_request")

// parseUpdatePullRequestsConfig handles update-pull-request configuration
func (c *safeOutputDecoder) parseUpdatePullRequestsConfig(outputMap map[string]any) *model.UpdatePullRequestsConfig {
	updatePullRequestLog.Print("Parsing update pull request configuration")

	return parseUpdateEntityConfigTyped(c, outputMap,
		UpdateEntityPullRequest, "update-pull-request", updatePullRequestLog,
		func(cfg *model.UpdatePullRequestsConfig) []UpdateEntityFieldSpec {
			return []UpdateEntityFieldSpec{
				{Name: "title", Mode: FieldParsingBoolValue, Dest: &cfg.Title},
				{Name: "body", Mode: FieldParsingBoolValue, Dest: &cfg.Body},
				{Name: "update-branch", Mode: FieldParsingBoolValue, Dest: &cfg.UpdateBranch},
				{Name: "sync-stack", Mode: FieldParsingBoolValue, Dest: &cfg.UpdateBranchStacks},
				updateEntityFooterField(&cfg.Footer),
			}
		}, func(configMap map[string]any, cfg *model.UpdatePullRequestsConfig) {
			// Parse operation field
			if operationVal, exists := configMap["operation"]; exists {
				if operationStr, ok := operationVal.(string); ok {
					cfg.Operation = &operationStr
				}
			}
			// Parse required-labels and required-title-prefix filter fields
			cfg.SafeOutputFilterConfig = ParseFilterConfig(configMap)
			cfg.RequiredAuthor = ExtractStringFromMap(configMap, "required-author", updatePullRequestLog)
		})
}
