package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var setIssueStatusLog = logger.New("workflow:set_issue_status")

const draftIssueStatusFeature = "issues-draft"

// SetIssueStatusConfig controls planning-status changes independently of legacy issue state.
type SetIssueStatusConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
	Allowed                []any `yaml:"allowed,omitempty"`
	AllowClose             bool  `yaml:"allow-close,omitempty"`
	AllowReopen            bool  `yaml:"allow-reopen,omitempty"`
}

func (c *Compiler) parseSetIssueStatusConfig(outputMap map[string]any) *SetIssueStatusConfig {
	return parseConfigScaffold(outputMap, "set-issue-status", setIssueStatusLog,
		func(err error) *SetIssueStatusConfig {
			setIssueStatusLog.Printf("Failed to unmarshal set-issue-status config, disabling handler: %v", err)
			return nil
		})
}

func resolveDraftIssueStatus(data *WorkflowData) error {
	outputs := data.SafeOutputs
	if outputs == nil {
		return nil
	}
	outputs.allowDraftIssueStatus, _ = data.Slices.WorkflowPolicy.MainFeatures[draftIssueStatusFeature].(bool)
	if outputs.allowDraftIssueStatus {
		return nil
	}
	isDraft := func(selector any) bool {
		name, ok := selector.(string)
		return ok && strings.EqualFold(strings.TrimSpace(name), "Draft")
	}
	draftRequiresOptIn := func(field string) error {
		return fmt.Errorf("%s: Draft requires features.%s: true in the main workflow", field, draftIssueStatusFeature)
	}
	if cfg := outputs.CreateIssues; cfg != nil {
		if isDraft(cfg.PlanningStatus) {
			return draftRequiresOptIn("safe-outputs.create-issue.planning-status")
		}
		if slices.ContainsFunc(cfg.AllowedStatuses, isDraft) {
			return draftRequiresOptIn("safe-outputs.create-issue.allowed-statuses")
		}
	}
	if cfg := outputs.SetIssueStatus; cfg != nil && slices.ContainsFunc(cfg.Allowed, isDraft) {
		return draftRequiresOptIn("safe-outputs.set-issue-status.allowed")
	}
	return nil
}
