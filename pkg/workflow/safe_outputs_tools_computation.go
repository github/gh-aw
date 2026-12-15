package workflow

import "github.com/github/gh-aw/pkg/logger"

var safeOutputsToolsComputationLog = logger.New("workflow:safe_outputs_tools_computation")

// computeEnabledToolNames returns the set of predefined tool names that are enabled
// by the workflow's SafeOutputsConfig. Dynamic tools (dispatch-workflow, custom jobs,
// call-workflow) are excluded because they are generated separately.
func computeEnabledToolNames(data *WorkflowData) map[string]struct{} {
	enabledTools := make(map[string]struct{})
	if data.SafeOutputs == nil {
		if data.effectiveTools().Memory.Ledger != nil && data.effectiveTools().Memory.Ledger.Enabled() {
			if data.effectiveTools().Memory.Ledger.HasGeneralAppendTool() {
				enabledTools["ledger_append"] = struct{}{}
			}
			if len(data.effectiveTools().Memory.Ledger.CompactionEnabledLedgers()) > 0 {
				enabledTools[ledgerRequestCompactionHandlerKey] = struct{}{}
			}
		}
		safeOutputsToolsComputationLog.Print("No safe outputs configuration, returning empty tool set")
		return enabledTools
	}

	for _, handler := range safeOutputHandlers {
		if !handler.typed.runtimeOnly && handler.typed.enabled(data.SafeOutputs) {
			enabledTools[handler.ToolName] = struct{}{}
		}
	}

	// Add push_repo_memory tool if repo-memory is configured
	if data.effectiveTools().Memory.Repo != nil && len(data.effectiveTools().Memory.Repo.Memories) > 0 {
		enabledTools["push_repo_memory"] = struct {
		}{}
	}
	if data.effectiveTools().Memory.Ledger != nil && data.effectiveTools().Memory.Ledger.Enabled() {
		if data.effectiveTools().Memory.Ledger.HasGeneralAppendTool() {
			enabledTools["ledger_append"] = struct{}{}
		}
		if len(data.effectiveTools().Memory.Ledger.CompactionEnabledLedgers()) > 0 {
			enabledTools[ledgerRequestCompactionHandlerKey] = struct{}{}
		}
	}

	safeOutputsToolsComputationLog.Printf("Computed %d enabled safe output tool names", len(enabledTools))
	return enabledTools
}
