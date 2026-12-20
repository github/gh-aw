// This file provides configuration types and parsing for the update-issue safe output.
//
// For shared update entity infrastructure (types, generic parsers, field parsing modes),
// see update_entity_helpers.go.

package safeoutputs

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var updateIssueLog = logger.New("workflow:update_issue")

// parseUpdateIssuesConfig handles update-issue configuration
func (c *safeOutputDecoder) parseUpdateIssuesConfig(outputMap map[string]any) *model.UpdateIssuesConfig {
	updateIssueLog.Print("Parsing update-issue config")
	return parseUpdateEntityConfigTyped(c, outputMap,
		UpdateEntityIssue, "update-issue", updateIssueLog,
		func(cfg *model.UpdateIssuesConfig) []UpdateEntityFieldSpec {
			return []UpdateEntityFieldSpec{
				{Name: "status", Mode: FieldParsingKeyExistence, Dest: &cfg.Status},
				{Name: "title", Mode: FieldParsingKeyExistence, Dest: &cfg.Title},
				{Name: "body", Mode: FieldParsingBoolValue, Dest: &cfg.Body},
				updateEntityFooterField(&cfg.Footer),
			}
		}, func(configMap map[string]any, cfg *model.UpdateIssuesConfig) {
			if operation, ok := configMap["operation"].(string); ok {
				cfg.Operation = &operation
			}
			cfg.MaxIssueArtifacts = parseOptionalIssueArtifactLimit(configMap["max-issue-artifacts"])
			if size, ok := configMap["max-issue-artifact-size"].(string); ok {
				bytes, err := ParseIssueArtifactSize(size)
				if err != nil {
					cfg.ArtifactSizeParseError = fmt.Errorf("safe-outputs.update-issue.max-issue-artifact-size: %w", err)
				} else {
					cfg.MaxIssueArtifactSize = &bytes
				}
			} else {
				cfg.MaxIssueArtifactSize = parseOptionalIssueArtifactLimit(configMap["max-issue-artifact-size"])
			}
			cfg.TitlePrefix = ExtractStringFromMap(configMap, "title-prefix", updateIssueLog)
			// Parse required-labels and required-title-prefix directly to avoid the
			// deprecated title-prefix fallback in ParseFilterConfig double-populating
			// RequiredTitlePrefix when only title-prefix is set.
			cfg.RequiredLabels = ParseStringArrayFromConfig(configMap, "required-labels", updateIssueLog)
			cfg.RequiredTitlePrefix = ExtractStringFromMap(configMap, "required-title-prefix", updateIssueLog)
		})
}

func parseOptionalIssueArtifactLimit(value any) *int {
	if value, ok := value.(int64); ok {
		limit := int(value)
		if int64(limit) == value {
			return &limit
		}
		return nil
	}
	return parseOptionalInt(value)
}
