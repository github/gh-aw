package workflow

import (
	"iter"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputsToolsComputationLog = logger.New("workflow:safe_outputs_tools_computation")

// The lock inventory records configured handler families, including runtime-only
// ones. Only predefined agent tools should select a schema from the tool catalog.
func configuredTools(cfg *SafeOutputsConfig) iter.Seq2[string, bool] {
	return func(yield func(string, bool) bool) {
		for _, h := range safeOutputHandlers {
			if h.typed.enabled(cfg) && !yield(h.ToolName, h.typed.runtimeOnly) {
				return
			}
		}
	}
}

func ledgerToolNames(ledger *LedgerToolConfig) map[string]struct{} {
	tools := make(map[string]struct{})
	if ledger.Enabled() {
		if ledger.HasGeneralAppendTool() {
			tools["ledger_append"] = struct{}{}
		}
		if len(ledger.CompactionEnabledLedgers()) > 0 {
			tools[ledgerRequestCompactionHandlerKey] = struct{}{}
		}
	}
	return tools
}

func computeEnabledToolNames(data *WorkflowData) map[string]struct{} {
	memory := data.EffectiveTools().Memory
	tools := ledgerToolNames(memory.Ledger)
	if data.SafeOutputs == nil {
		return tools
	}
	for name, runtimeOnly := range configuredTools(data.SafeOutputs) {
		if !runtimeOnly {
			tools[name] = struct{}{}
		}
	}
	if memory.Repo != nil && len(memory.Repo.Memories) > 0 {
		tools["push_repo_memory"] = struct{}{}
	}
	safeOutputsToolsComputationLog.Printf("Computed %d enabled safe output tool names", len(tools))
	return tools
}

func knownSafeOutputTools(yield func(string, string) bool) {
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

func sampleTools(cfg *SafeOutputsConfig) iter.Seq2[string, []map[string]any] {
	return func(yield func(string, []map[string]any) bool) {
		for _, field := range getSortedSafeOutputFieldNames() {
			base := extractBaseSafeOutputConfig(cfg, field)
			if base != nil && len(base.Samples) > 0 && !yield(safeOutputFieldMapping[field], base.Samples) {
				return
			}
		}
	}
}

func compactToolBudgets(cfg *SafeOutputsConfig) []safeoutputs.ToolBudget {
	var budgets []safeoutputs.ToolBudget
	for _, diagnostics := range []bool{false, true} {
		if diagnostics {
			budgets = append(budgets, safeoutputs.TargetBudgets(cfg)...)
		}
		for _, h := range safeOutputsPromptOrder {
			if h.promptOrder == 0 || h.Builtin != diagnostics {
				continue
			}
			if base := h.typed.base(cfg); base != nil {
				budgets = append(budgets, safeoutputs.ToolBudget{Name: h.ToolName, Max: base.Max})
			}
		}
	}
	return budgets
}

// Structured prompts retain authored names and runtime-encoded maxima. Expand
// families after custom tools so collisions keep their existing precedence.
func systemToolBudgets(cfg *SafeOutputsConfig, ledger []string) (map[string]any, map[string]any) {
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
