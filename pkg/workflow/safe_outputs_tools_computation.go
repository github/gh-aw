package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputsToolsComputationLog = logger.New("workflow:safe_outputs_tools_computation")

func ledgerToolNames(ledger *LedgerToolConfig) map[string]struct{} {
	tools := make(map[string]struct{})
	if ledger.Enabled() {
		if ledger.HasGeneralAppendTool() {
			tools["ledger_append"] = struct{}{}
		}
		if len(ledger.CompactionEnabledLedgers()) > 0 {
			tools[safeoutputs.LedgerRequestCompactionHandlerKey] = struct{}{}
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
	for name, runtimeOnly := range safeoutputs.ConfiguredTools(data.SafeOutputs) {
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
