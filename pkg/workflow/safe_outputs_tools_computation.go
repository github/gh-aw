package workflow

import "github.com/github/gh-aw/pkg/logger"

var safeOutputsToolsComputationLog = logger.New("workflow:safe_outputs_tools_computation")

// computeEnabledToolNames returns the set of predefined tool names that are enabled
// by the workflow's SafeOutputsConfig. Dynamic tools (dispatch-workflow, custom jobs,
// call-workflow) are excluded because they are generated separately.
//
//nolint:largefunc // Built-in tool enablement is kept as one exhaustive mapping.
func computeEnabledToolNames(data *WorkflowData) map[string]struct{} {
	enabledTools := make(map[string]struct{})
	if data.SafeOutputs == nil {
		if data.Slices.Memory.Ledger != nil && data.Slices.Memory.Ledger.Enabled() {
			if data.Slices.Memory.Ledger.HasGeneralAppendTool() {
				enabledTools["ledger_append"] = struct{}{}
			}
			if len(data.Slices.Memory.Ledger.CompactionEnabledLedgers()) > 0 {
				enabledTools[ledgerRequestCompactionHandlerKey] = struct{}{}
			}
		}
		safeOutputsToolsComputationLog.Print("No safe outputs configuration, returning empty tool set")
		return enabledTools
	}

	if data.SafeOutputs.CreateSecurityAdvisory != nil {
		enabledTools["create_security_advisory"] = struct{}{}
	}
	if data.SafeOutputs.AddSecurityAdvisoryComment != nil {
		enabledTools["add_security_advisory_comment"] = struct{}{}
	}
	if data.SafeOutputs.CreateAgentSessions != nil {
		enabledTools["create_agent_session"] = struct {
		}{}
	}
	for _, handler := range typedSafeOutputHandlers {
		if !handler.typed.runtimeOnly && handler.typed.base(data.SafeOutputs) != nil {
			enabledTools[handler.ToolName] = struct{}{}
		}
	}
	if data.SafeOutputs.CreateCodeScanningAlerts != nil {
		enabledTools["create_code_scanning_alert"] = struct {
		}{}
	}
	if data.SafeOutputs.AutofixCodeScanningAlert != nil {
		enabledTools["autofix_code_scanning_alert"] = struct {
		}{}
	}
	if data.SafeOutputs.CreateCheckRun != nil {
		enabledTools["create_check_run"] = struct {
		}{}
	}
	if data.SafeOutputs.UploadAssets != nil {
		enabledTools["upload_asset"] = struct {
		}{}
	}
	if data.SafeOutputs.UploadArtifact != nil {
		enabledTools["upload_artifact"] = struct {
		}{}
	}
	if data.SafeOutputs.UploadCodeCoverage != nil {
		enabledTools["upload_code_coverage"] = struct {
		}{}
	}
	if data.SafeOutputs.MissingTool != nil {
		enabledTools["report_missing_tool"] = struct {
		}{}
	}
	if data.SafeOutputs.MissingData != nil {
		enabledTools["report_missing_data"] = struct {
		}{}
	}
	if data.SafeOutputs.ReportIncomplete != nil {
		enabledTools["report_incomplete"] = struct{}{}
	}
	if data.SafeOutputs.RequestContinuation != nil {
		enabledTools["request_continuation"] = struct{}{}
	}
	if data.SafeOutputs.UpdateRelease != nil {
		enabledTools["update_release"] = struct {
		}{}
	}
	if data.SafeOutputs.NoOp != nil {
		enabledTools["noop"] = struct {
		}{}
	}
	if data.SafeOutputs.UpdateProjects != nil {
		enabledTools["update_project"] = struct {
		}{}
	}
	if data.SafeOutputs.CreateProjectStatusUpdates != nil {
		enabledTools["create_project_status_update"] = struct {
		}{}
	}
	if data.SafeOutputs.CreateProjects != nil {
		enabledTools["create_project"] = struct {
		}{}
	}

	// Add push_repo_memory tool if repo-memory is configured
	if data.Slices.Memory.Repo != nil && len(data.Slices.Memory.Repo.Memories) > 0 {
		enabledTools["push_repo_memory"] = struct {
		}{}
	}
	if data.Slices.Memory.Ledger != nil && data.Slices.Memory.Ledger.Enabled() {
		if data.Slices.Memory.Ledger.HasGeneralAppendTool() {
			enabledTools["ledger_append"] = struct{}{}
		}
		if len(data.Slices.Memory.Ledger.CompactionEnabledLedgers()) > 0 {
			enabledTools[ledgerRequestCompactionHandlerKey] = struct{}{}
		}
	}

	safeOutputsToolsComputationLog.Printf("Computed %d enabled safe output tool names", len(enabledTools))
	return enabledTools
}
