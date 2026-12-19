package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var setIssueStatusLog = logger.New("workflow:set_issue_status")

const draftIssueStatusFeature = "draft-issues"

type SetIssueStatusConfig = model.SetIssueStatusConfig

func (c *safeOutputDecoder) parseSetIssueStatusConfig(outputMap map[string]any) *SetIssueStatusConfig {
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
	outputs.AllowDraftIssueStatus, _ = data.WorkflowPolicy.MainFeatures[draftIssueStatusFeature].(bool)
	isDraft := func(selector any) bool {
		name, ok := selector.(string)
		return ok && strings.EqualFold(strings.TrimSpace(name), "Draft")
	}
	draftRequiresOptIn := func(field string) error {
		return fmt.Errorf("%s: Draft requires features.%s: true in the main workflow", field, draftIssueStatusFeature)
	}
	if cfg := outputs.CreateIssues; cfg != nil {
		if cfg.Draft != nil {
			if *cfg.Draft && !outputs.AllowDraftIssueStatus {
				return draftRequiresOptIn("safe-outputs.create-issue.draft")
			}
			if cfg.PlanningStatus != nil && *cfg.Draft != isDraft(cfg.PlanningStatus) {
				return fmt.Errorf("safe-outputs.create-issue.planning-status conflicts with draft: %t; remove planning-status or change the draft policy", *cfg.Draft)
			}
		}
		if !outputs.AllowDraftIssueStatus {
			if isDraft(cfg.PlanningStatus) {
				return draftRequiresOptIn("safe-outputs.create-issue.planning-status")
			}
			if slices.ContainsFunc(cfg.AllowedStatuses, isDraft) {
				return draftRequiresOptIn("safe-outputs.create-issue.allowed-statuses")
			}
		}
	}
	if cfg := outputs.SetIssueStatus; !outputs.AllowDraftIssueStatus && cfg != nil && slices.ContainsFunc(cfg.Allowed, isDraft) {
		return draftRequiresOptIn("safe-outputs.set-issue-status.allowed")
	}
	return nil
}
