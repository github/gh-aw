package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var setIssueFieldLog = logger.New("workflow:set_issue_field")

// parseSetIssueFieldConfig handles set-issue-field configuration.
func (c *safeOutputDecoder) parseSetIssueFieldConfig(outputMap map[string]any) *model.SetIssueFieldConfig {
	return parseConfigScaffoldWithPostProcess(outputMap, "set-issue-field", setIssueFieldLog,
		func(err error) *model.SetIssueFieldConfig {
			setIssueFieldLog.Printf("Failed to unmarshal set-issue-field config, disabling handler: %v", err)
			return nil
		},
		func(config *model.SetIssueFieldConfig) {
			setIssueFieldLog.Printf("Parsed configuration: target=%s", config.Target)
		})
}
