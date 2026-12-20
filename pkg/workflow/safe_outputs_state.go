package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// HasSafeOutputsEnabled checks if any safe-outputs are enabled
func HasSafeOutputsEnabled(safeOutputs *SafeOutputsConfig) bool {
	enabled := safeoutputs.HasAnySafeOutputEnabled(safeOutputs)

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
	if workflowData.EffectiveTools().Memory.Comment != nil || safeoutputs.HasNonBuiltinSafeOutputsEnabled(workflowData.SafeOutputs) {
		return
	}
	if repoMemoryLedgerEnabled(workflowData.EffectiveTools().Memory.Repo) {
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
		BaseSafeOutputConfig: BaseSafeOutputConfig{Max: safeoutputs.DefaultIntStr(1)},
		Labels:               []string{workflowID},
		TitlePrefix:          fmt.Sprintf("[%s]", workflowID),
	}
	workflowData.SafeOutputs.AutoInjectedCreateIssue = true
}
