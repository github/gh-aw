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
func applyDefaultCreateIssue(outputs *SafeOutputsConfig, workflowID string, tools *ToolsConfig) *SafeOutputsConfig {
	if outputs != nil && outputs.CreateIssuesDisabled {
		return outputs
	}
	if tools.Memory.Comment != nil || safeoutputs.HasNonBuiltinSafeOutputsEnabled(outputs) {
		return outputs
	}
	if repoMemoryLedgerEnabled(tools.Memory.Repo) {
		if outputs == nil {
			outputs = &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}
		}
		if outputs.NoOp == nil {
			outputs.NoOp = &NoOpConfig{}
		}
		return outputs
	}
	if outputs == nil {
		outputs = &SafeOutputsConfig{}
	}

	safeOutputsConfigLog.Printf("Auto-injecting create-issues for workflow %q (no non-builtin safe outputs configured)", workflowID)
	outputs.CreateIssues = &CreateIssuesConfig{
		BaseSafeOutputConfig: BaseSafeOutputConfig{Max: safeoutputs.DefaultIntStr(1)},
		Labels:               []string{workflowID},
		TitlePrefix:          fmt.Sprintf("[%s]", workflowID),
	}
	outputs.AutoInjectedCreateIssue = true
	return outputs
}
