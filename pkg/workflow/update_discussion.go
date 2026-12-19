// This file provides configuration types and parsing for the update-discussion safe output.
//
// For shared update entity infrastructure (types, generic parsers, field parsing modes),
// see update_entity_helpers.go.

package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var updateDiscussionLog = logger.New("workflow:update_discussion")

type UpdateDiscussionsConfig = model.UpdateDiscussionsConfig

// parseUpdateDiscussionsConfig handles update-discussion configuration
func (c *safeOutputDecoder) parseUpdateDiscussionsConfig(outputMap map[string]any) *UpdateDiscussionsConfig {
	return parseUpdateEntityConfigTyped(c, outputMap,
		UpdateEntityDiscussion, "update-discussion", updateDiscussionLog,
		func(cfg *UpdateDiscussionsConfig) []UpdateEntityFieldSpec {
			return []UpdateEntityFieldSpec{
				{Name: "title", Mode: FieldParsingKeyExistence, Dest: &cfg.Title},
				{Name: "body", Mode: FieldParsingKeyExistence, Dest: &cfg.Body},
				{Name: "labels", Mode: FieldParsingKeyExistence, Dest: &cfg.Labels},
				updateEntityFooterField(&cfg.Footer),
			}
		},
		func(cm map[string]any, cfg *UpdateDiscussionsConfig) {
			// Parse allowed-labels using shared helper
			cfg.AllowedLabels = ParseStringArrayFromConfig(cm, "allowed-labels", updateDiscussionLog)
			if len(cfg.AllowedLabels) > 0 {
				updateDiscussionLog.Printf("Allowed labels configured: %v", cfg.AllowedLabels)
				// If allowed-labels is specified, implicitly enable labels
				if cfg.Labels == nil {
					cfg.Labels = new(bool)
				}
			}
		})
}
