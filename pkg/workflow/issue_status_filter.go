package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type IssueStatusFilterConfig = model.IssueStatusFilterConfig

func extractIssueStatusFilter(frontmatter map[string]any) (*IssueStatusFilterConfig, error) {
	on, ok := frontmatter["on"].(map[string]any)
	if !ok {
		return nil, nil
	}
	issues, ok := on["issues"].(map[string]any)
	if !ok {
		return nil, nil
	}
	ids, hasIDs := issues["status-ids"]
	categories, hasCategories := issues["status-categories"]
	if !hasIDs && !hasCategories {
		return nil, nil
	}
	filterFields := map[string]any{}
	if hasIDs {
		filterFields["status-ids"] = ids
	}
	if hasCategories {
		filterFields["status-categories"] = categories
	}
	raw, err := json.Marshal(filterFields)
	if err != nil {
		return nil, fmt.Errorf("invalid on.issues status filters: %w", err)
	}
	var config IssueStatusFilterConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, fmt.Errorf("invalid on.issues status filters: %w", err)
	}
	if hasIDs && len(config.StatusIDs) == 0 || hasCategories && len(config.StatusCategories) == 0 {
		return nil, errors.New("on.issues status filters must be nonempty arrays")
	}
	for _, id := range config.StatusIDs {
		if id <= 0 || id > 9007199254740991 {
			return nil, errors.New("on.issues.status-ids must contain positive safe integers")
		}
	}
	for _, category := range config.StatusCategories {
		if !slices.Contains([]string{"backlog", "planned", "started", "completed", "not_planned", "duplicate"}, category) {
			return nil, fmt.Errorf("invalid on.issues.status-categories value %q", category)
		}
	}
	types := safeoutputs.ParseStringSliceAny(issues["types"], filtersLog)
	if !slices.Contains(types, "status_changed") {
		return nil, errors.New("on.issues status filters require explicit types including status_changed")
	}
	return &config, nil
}

func issueStatusFilterStep(pin string, filter *IssueStatusFilterConfig) actions.ActionStep {
	configJSON, _ := json.Marshal(filter) //nolint:jsonmarshalignoredeerror // Only integer and string slices.
	step := activationScript(pin, "Check issue status filters", "check_issue_status", "check_issue_status.cjs", "")
	step.SetEnv("GH_AW_ISSUE_STATUS_FILTER", actions.Literal(configJSON))
	return step
}
