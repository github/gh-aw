package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var setIssueTypeLog = logger.New("workflow:set_issue_type")

type SetIssueTypeConfig = model.SetIssueTypeConfig

// parseSetIssueTypeConfig handles set-issue-type configuration
func (c *safeOutputDecoder) parseSetIssueTypeConfig(outputMap map[string]any) *SetIssueTypeConfig {
	return parseConfigScaffoldWithPostProcess(outputMap, "set-issue-type", setIssueTypeLog,
		func(err error) *SetIssueTypeConfig {
			setIssueTypeLog.Printf("Failed to unmarshal set-issue-type config, disabling handler: %v", err)
			return nil
		},
		func(config *SetIssueTypeConfig) {
			setIssueTypeLog.Printf("Parsed configuration: allowed_count=%d, target=%s", len(config.Allowed), config.Target)
		})
}
