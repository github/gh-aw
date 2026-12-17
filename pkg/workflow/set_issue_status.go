package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var setIssueStatusLog = logger.New("workflow:set_issue_status")

type SetIssueStatusConfig = model.SetIssueStatusConfig

func (c *Compiler) parseSetIssueStatusConfig(outputMap map[string]any) *SetIssueStatusConfig {
	return parseConfigScaffold(outputMap, "set-issue-status", setIssueStatusLog,
		func(err error) *SetIssueStatusConfig {
			setIssueStatusLog.Printf("Failed to unmarshal set-issue-status config, disabling handler: %v", err)
			return nil
		})
}
