package workflow

import (
	"fmt"
	"maps"
)

// ========================================
// Safe Output State Inspection
// ========================================
//
// safeOutputFieldMapping maps SafeOutputsConfig struct field names to their tool names.
// This map is used by imports, prompt generation, and other metadata operations.
var safeOutputFieldMapping = buildSafeOutputFieldMapping()

func defaultReportIncompleteCreateIssue(config *SafeOutputsConfig) string {
	withoutConnectors := *config
	withoutConnectors.Scripts = maps.Clone(config.Scripts)
	hasConnector := false
	for name, script := range withoutConnectors.Scripts {
		if script != nil && script.connectorInputSchema != nil {
			hasConnector = true
			delete(withoutConnectors.Scripts, name)
		}
	}
	if hasConnector && !hasNonBuiltinSafeOutputsEnabled(&withoutConnectors) {
		return "false"
	}
	return "true"
}

// hasAnySafeOutputEnabled reports whether any safe output field is non-nil.
func hasAnySafeOutputEnabled(safeOutputs *SafeOutputsConfig) bool {
	return hasEnabledSafeOutput(safeOutputs, true)
}

// Advisory diagnostics do not count as actions, but routed continuations do.
func hasNonBuiltinSafeOutputsEnabled(safeOutputs *SafeOutputsConfig) bool {
	return hasEnabledSafeOutput(safeOutputs, false)
}

func hasEnabledSafeOutput(safeOutputs *SafeOutputsConfig, includeBuiltin bool) bool {
	if safeOutputs == nil {
		return false
	}

	// Custom safe-jobs, scripts, and actions are always non-builtin
	if len(safeOutputs.Jobs) > 0 || len(safeOutputs.Scripts) > 0 || len(safeOutputs.Actions) > 0 {
		return true
	}

	for _, handler := range typedSafeOutputHandlers {
		if handler.typed.enabled(safeOutputs) && (includeBuiltin || !safeOutputHandlerBuiltin(safeOutputs, handler)) {
			return true
		}
	}
	return false
}

// HasSafeOutputsEnabled checks if any safe-outputs are enabled
func HasSafeOutputsEnabled(safeOutputs *SafeOutputsConfig) bool {
	enabled := hasAnySafeOutputEnabled(safeOutputs)

	if safeOutputsConfigLog.Enabled() {
		safeOutputsConfigLog.Printf("Safe outputs enabled check: %v", enabled)
	}

	return enabled
}

// applyDefaultCreateIssue injects a default create-issues safe output when no non-builtin
// safe outputs are configured (including when safe-outputs is nil / not configured at all).
// The injected config uses the workflow ID as the label and [workflowID] as the title prefix.
// The AutoInjectedCreateIssue flag is set so the prompt generator can add a specific
// instruction for the agent. This aligns create-issue with the other builtin safe outputs
// (noop, missing-tool, missing-data) that are always available.
func applyDefaultCreateIssue(workflowData *WorkflowData) {
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.CreateIssuesDisabled {
		return
	}
	if workflowData.Slices.Memory.Comment != nil || hasNonBuiltinSafeOutputsEnabled(workflowData.SafeOutputs) {
		return
	}
	if repoMemoryLedgerEnabled(workflowData.Slices.Memory.Repo) {
		if workflowData.SafeOutputs == nil {
			workflowData.SafeOutputs = &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}
		}
		if workflowData.SafeOutputs.NoOp == nil {
			workflowData.SafeOutputs.NoOp = &NoOpConfig{}
		}
		return
	}
	if workflowData.SafeOutputs == nil {
		workflowData.SafeOutputs = &SafeOutputsConfig{}
	}

	workflowID := workflowData.WorkflowID
	safeOutputsConfigLog.Printf("Auto-injecting create-issues for workflow %q (no non-builtin safe outputs configured)", workflowID)
	workflowData.SafeOutputs.CreateIssues = &CreateIssuesConfig{
		BaseSafeOutputConfig: BaseSafeOutputConfig{Max: defaultIntStr(1)},
		Labels:               []string{workflowID},
		TitlePrefix:          fmt.Sprintf("[%s]", workflowID),
	}
	workflowData.SafeOutputs.AutoInjectedCreateIssue = true
}
