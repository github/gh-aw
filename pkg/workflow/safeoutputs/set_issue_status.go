package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var setIssueStatusLog = logger.New("workflow:set_issue_status")

func (c *safeOutputDecoder) parseSetIssueStatusConfig(outputMap map[string]any) *model.SetIssueStatusConfig {
	return parseConfigScaffold(outputMap, "set-issue-status", setIssueStatusLog,
		func(err error) *model.SetIssueStatusConfig {
			setIssueStatusLog.Printf("Failed to unmarshal set-issue-status config, disabling handler: %v", err)
			return nil
		})
}
