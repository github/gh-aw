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
// It is NOT used for existence checks — see hasAnySafeOutputEnabled and
// hasNonBuiltinSafeOutputsEnabled for the performance-critical direct-field versions.
var safeOutputFieldMapping = buildSafeOutputFieldMapping()

func hasTypedSafeOutputEnabled(config *SafeOutputsConfig) bool {
	for _, handler := range typedSafeOutputHandlers {
		if handler.typed.base(config) != nil {
			return true
		}
	}
	return false
}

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
// It uses direct struct-field nil checks instead of reflection for performance;
// this function is called on every compilation and is on the hot path.
//
// NOTE: keep this function in sync with safeOutputFieldMapping above and
// hasNonBuiltinSafeOutputsEnabled below when adding new safe output types.
func hasAnySafeOutputEnabled(safeOutputs *SafeOutputsConfig) bool {
	if safeOutputs == nil {
		return false
	}

	// Check map fields separately
	if len(safeOutputs.Jobs) > 0 || len(safeOutputs.Scripts) > 0 || len(safeOutputs.Actions) > 0 {
		return true
	}

	// Direct nil checks — no reflection, no heap allocation.
	return hasTypedSafeOutputEnabled(safeOutputs) ||
		safeOutputs.CreateSecurityAdvisory != nil ||
		safeOutputs.AddSecurityAdvisoryComment != nil ||
		safeOutputs.CreateAgentSessions != nil ||
		safeOutputs.CreateCodeScanningAlerts != nil ||
		safeOutputs.AutofixCodeScanningAlert != nil ||
		safeOutputs.CreateCheckRun != nil ||
		safeOutputs.UploadAssets != nil ||
		safeOutputs.UploadArtifact != nil ||
		safeOutputs.UploadCodeCoverage != nil ||
		safeOutputs.UpdateRelease != nil ||
		safeOutputs.UpdateProjects != nil ||
		safeOutputs.CreateProjects != nil ||
		safeOutputs.CreateProjectStatusUpdates != nil ||
		safeOutputs.DispatchWorkflow != nil ||
		safeOutputs.DispatchRepository != nil ||
		safeOutputs.CallWorkflow != nil ||
		safeOutputs.MissingTool != nil ||
		safeOutputs.MissingData != nil ||
		safeOutputs.ReportIncomplete != nil ||
		safeOutputs.RequestContinuation != nil ||
		safeOutputs.NoOp != nil
}

// The builtin types (noop, missing-data, missing-tool) are excluded from this check
// because they are always auto-enabled and do not represent a meaningful output action.
//
// NOTE: keep this function in sync with safeOutputFieldMapping above and
// hasAnySafeOutputEnabled above when adding new safe output types.
func hasNonBuiltinSafeOutputsEnabled(safeOutputs *SafeOutputsConfig) bool {
	if safeOutputs == nil {
		return false
	}

	// Custom safe-jobs, scripts, and actions are always non-builtin
	if len(safeOutputs.Jobs) > 0 || len(safeOutputs.Scripts) > 0 || len(safeOutputs.Actions) > 0 {
		return true
	}

	// Direct nil checks for non-builtin pointer fields.
	return hasTypedSafeOutputEnabled(safeOutputs) ||
		safeOutputs.CreateSecurityAdvisory != nil ||
		safeOutputs.AddSecurityAdvisoryComment != nil ||
		safeOutputs.CreateAgentSessions != nil ||
		safeOutputs.CreateCodeScanningAlerts != nil ||
		safeOutputs.AutofixCodeScanningAlert != nil ||
		safeOutputs.CreateCheckRun != nil ||
		safeOutputs.UploadAssets != nil ||
		safeOutputs.UploadArtifact != nil ||
		safeOutputs.UploadCodeCoverage != nil ||
		safeOutputs.UpdateRelease != nil ||
		safeOutputs.UpdateProjects != nil ||
		safeOutputs.CreateProjects != nil ||
		safeOutputs.CreateProjectStatusUpdates != nil ||
		safeOutputs.DispatchWorkflow != nil ||
		safeOutputs.DispatchRepository != nil ||
		safeOutputs.CallWorkflow != nil ||
		isRoutedRequestContinuation(safeOutputs) // a routed continuation hands off work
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
