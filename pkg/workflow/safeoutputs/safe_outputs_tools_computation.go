package safeoutputs

import (
	"iter"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

// The lock inventory records configured handler families, including runtime-only
// ones. Only predefined agent tools should select a schema from the tool catalog.
func ConfiguredTools(cfg *model.SafeOutputsConfig) iter.Seq2[string, bool] {
	return func(yield func(string, bool) bool) {
		for _, h := range safeOutputHandlers {
			if h.typed.enabled(cfg) && !yield(h.ToolName, h.typed.runtimeOnly) {
				return
			}
		}
	}
}

func KnownSafeOutputTools(yield func(string, string) bool) {
	for _, h := range safeOutputHandlers {
		if h.ToolName == "" {
			continue
		}
		if !yield(h.ToolName, h.ToolName) {
			return
		}
		for _, alias := range h.Aliases {
			if !yield(stringutil.NormalizeSafeOutputIdentifier(alias), h.ToolName) {
				return
			}
		}
	}
}

func SampleTools(cfg *model.SafeOutputsConfig) iter.Seq2[string, []map[string]any] {
	return func(yield func(string, []map[string]any) bool) {
		for _, field := range SortedFieldNames() {
			base := BaseForField(cfg, field)
			if base != nil && len(base.Samples) > 0 && !yield(safeOutputFieldMapping[field], base.Samples) {
				return
			}
		}
	}
}

func CompactToolBudgets(cfg *model.SafeOutputsConfig) []ToolBudget {
	var budgets []ToolBudget
	for _, diagnostics := range []bool{false, true} {
		if diagnostics {
			budgets = append(budgets, TargetBudgets(cfg)...)
		}
		for _, h := range safeOutputsPromptOrder {
			if h.promptOrder == 0 || h.Builtin != diagnostics {
				continue
			}
			if base := h.typed.base(cfg); base != nil {
				budgets = append(budgets, ToolBudget{Name: h.ToolName, Max: base.Max})
			}
		}
	}
	return budgets
}

// Structured prompts retain authored names and runtime-encoded maxima. Expand
// families after custom tools so collisions keep their existing precedence.
func SystemToolBudgets(cfg *model.SafeOutputsConfig, ledger []string) (map[string]any, map[string]any) {
	tools := make(map[string]any)
	for _, h := range safeOutputHandlers {
		if handler := h.typed.build(cfg); handler != nil {
			tools[h.ToolName] = handler["max"]
		}
	}
	dispatchMax, callMax := tools["dispatch_workflow"], tools["call_workflow"]
	for name := range cfg.Jobs {
		tools[name] = 1
	}
	for name := range cfg.Actions {
		tools[name] = 1
	}
	for name := range cfg.Scripts {
		tools[name] = 1
	}
	for _, name := range ledger {
		tools[name] = 1
	}
	shared := make(map[string]any)
	expand := func(family string, workflows []string, limit any) {
		delete(tools, family)
		for _, name := range workflows {
			tools[name] = nil
		}
		shared[family] = map[string]any{"tools": workflows, "max": limit}
	}
	if dispatch := cfg.DispatchWorkflow; dispatch != nil && len(dispatch.Workflows) > 0 {
		expand("dispatch_workflow", dispatch.Workflows, dispatchMax)
	}
	if call := cfg.CallWorkflow; call != nil && len(call.Workflows) > 0 {
		expand("call_workflow", call.Workflows, callMax)
	}
	if repo := cfg.DispatchRepository; repo != nil && len(repo.Tools) > 0 {
		delete(tools, "dispatch_repository")
		for name, dispatch := range repo.Tools {
			tools[name] = dispatch.Max
		}
	}
	return tools, shared
}
