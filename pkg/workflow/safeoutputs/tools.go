// Package safeoutputs derives safe-output rules from supplied settings.
// A prompt describes available calls and shared budgets, not tool grants.
// The lock inventory also records configured runtime families, while sample
// replay advertises only noop. Runtime-only handlers are not agent schemas.
package safeoutputs

import (
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

func NeedsGitCommands(cfg *model.SafeOutputsConfig) bool {
	return cfg != nil && (cfg.CreatePullRequests != nil || cfg.PushToPullRequestBranch != nil)
}

func SteeringEnabled(cfg *model.SafeOutputsConfig) bool {
	return cfg != nil && cfg.Steer && (cfg.Staged == nil || cfg.Staged.String() != "true")
}

// ToolBudget describes one tool or a family sharing a single limit.
type ToolBudget struct {
	Name    string
	Max     *string
	Targets []string
}

// TargetBudgets uses only supplied names. Target discovery belongs to the compiler.
func TargetBudgets(cfg *model.SafeOutputsConfig) []ToolBudget {
	var budgets []ToolBudget
	addFamily := func(name string, workflows []string, max *string) {
		budget := ToolBudget{Name: name, Max: max}
		if len(workflows) == 0 {
			budget.Name = stringutil.NormalizeSafeOutputIdentifier(name)
		}
		for _, workflow := range workflows {
			budget.Targets = append(budget.Targets, stringutil.NormalizeSafeOutputIdentifier(workflow))
		}
		budgets = append(budgets, budget)
	}
	if dispatch := cfg.DispatchWorkflow; dispatch != nil {
		addFamily("dispatch-workflow", dispatch.Workflows, dispatch.Max)
	}
	if repo := cfg.DispatchRepository; repo != nil {
		if len(repo.Tools) == 0 {
			budgets = append(budgets, ToolBudget{Name: "dispatch_repository"})
		}
		for _, name := range sliceutil.SortedKeys(repo.Tools) {
			budgets = append(budgets, ToolBudget{Name: stringutil.NormalizeSafeOutputIdentifier(name), Max: repo.Tools[name].Max})
		}
	}
	if call := cfg.CallWorkflow; call != nil {
		addFamily("call-workflow", call.Workflows, call.Max)
	}
	return budgets
}
