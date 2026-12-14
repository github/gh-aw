package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var safeOutputsMaxValidationLog = logger.New("workflow:safe_outputs_max_validation")

// isInvalidMaxValue returns true if n is not a valid max field value.
// Valid values are positive integers (n > 0) or -1 (unlimited).
// Invalid values are 0 and negative integers except -1.
func isInvalidMaxValue(n int) bool {
	if n == -1 {
		return false // -1 = unlimited, explicitly allowed by spec
	}
	return n <= 0
}

// maxInvalidErrSuffix is the common suffix of max validation error messages.
const maxInvalidErrSuffix = "\n\nThe max field controls how many times this safe output can be triggered.\nProvide a positive integer (e.g., max: 1 or max: 5) or -1 for unlimited"

// checkMaxField validates a single safe-output max field value.
// Returns an error if the max value is invalid (0 or negative, except -1).
// Returns nil if the max pointer is nil, the value is an expression, or is valid.
func checkMaxField(toolName string, maxPtr *string) error {
	if maxPtr == nil || isExpression(*maxPtr) {
		return nil
	}
	n, err := strconv.Atoi(*maxPtr)
	if err != nil {
		return nil
	}
	if isInvalidMaxValue(n) {
		toolDisplayName := strings.ReplaceAll(toolName, "_", "-")
		safeOutputsMaxValidationLog.Printf("Invalid max value %d for %s", n, toolDisplayName)
		return fmt.Errorf(
			"safe-outputs.%s: max must be a positive integer or -1 (unlimited), got %d%s",
			toolDisplayName, n, maxInvalidErrSuffix,
		)
	}
	return nil
}

func validateTypedMax(cfg *SafeOutputsConfig, handlers ...safeOutputHandlerDescriptor) error {
	for _, h := range handlers {
		if err := h.typed.validate(cfg); err != nil {
			return err
		}
	}
	return nil
}

// validateSafeOutputsMax validates that all max fields in safe-outputs configs hold valid values.
// Valid values are positive integers (n > 0) or -1 (unlimited per spec).
// 0 and other negative values are rejected.
// GitHub Actions expressions (e.g. "${{ inputs.max }}") are not evaluable at compile time
// and are therefore skipped.
//
// Preserve historical first-error order, including approval after marking a PR ready.
//
//nolint:largefunc // Direct field access intentionally keeps all safe-output max checks together.
func validateSafeOutputsMax(config *SafeOutputsConfig) error {
	if config == nil {
		return nil
	}

	safeOutputsMaxValidationLog.Print("Validating safe-outputs max fields")

	if err := validateTypedMax(config,
		addCommentHandler, addLabelsHandler, addReviewerHandler,
	); err != nil {
		return err
	}
	if config.AddSecurityAdvisoryComment != nil {
		if err := checkMaxField("add_security_advisory_comment", config.AddSecurityAdvisoryComment.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		assignMilestoneHandler, assignToAgentHandler, assignToUserHandler,
	); err != nil {
		return err
	}
	if config.AutofixCodeScanningAlert != nil {
		if err := checkMaxField("autofix_code_scanning_alert", config.AutofixCodeScanningAlert.Max); err != nil {
			return err
		}
	}
	if config.CallWorkflow != nil {
		if err := checkMaxField("call_workflow", config.CallWorkflow.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		closeDiscussionHandler, closeIssueHandler, closePullRequestHandler,
	); err != nil {
		return err
	}
	if config.CreateAgentSessions != nil {
		if err := checkMaxField("create_agent_session", config.CreateAgentSessions.Max); err != nil {
			return err
		}
	}
	if config.CreateCheckRun != nil {
		if err := checkMaxField("create_check_run", config.CreateCheckRun.Max); err != nil {
			return err
		}
	}
	if config.CreateCodeScanningAlerts != nil {
		if err := checkMaxField("create_code_scanning_alert", config.CreateCodeScanningAlerts.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		createDiscussionHandler, createIssueArtifactHandler, createIssueHandler,
	); err != nil {
		return err
	}
	if config.CreateProjectStatusUpdates != nil {
		if err := checkMaxField("create_project_status_update", config.CreateProjectStatusUpdates.Max); err != nil {
			return err
		}
	}
	if config.CreateProjects != nil {
		if err := checkMaxField("create_project", config.CreateProjects.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		createPullRequestReviewCommentHandler, createPullRequestHandler,
	); err != nil {
		return err
	}
	if config.CreateSecurityAdvisory != nil {
		if err := checkMaxField("create_security_advisory", config.CreateSecurityAdvisory.Max); err != nil {
			return err
		}
	}
	if config.DispatchWorkflow != nil {
		if err := checkMaxField("dispatch_workflow", config.DispatchWorkflow.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		dismissPullRequestReviewHandler, hideCommentHandler, linkSubIssueHandler, markReadyHandler,
		approveRunHandler, mergePullRequestHandler,
	); err != nil {
		return err
	}
	if config.MissingData != nil {
		if err := checkMaxField("report_missing_data", config.MissingData.Max); err != nil {
			return err
		}
	}
	if config.MissingTool != nil {
		if err := checkMaxField("report_missing_tool", config.MissingTool.Max); err != nil {
			return err
		}
	}
	if config.NoOp != nil {
		if err := checkMaxField("noop", config.NoOp.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		pushToPullRequestBranchHandler, removeLabelsHandler,
	); err != nil {
		return err
	}
	if config.ReportIncomplete != nil {
		if err := checkMaxField("report_incomplete", config.ReportIncomplete.Max); err != nil {
			return err
		}
	}
	if config.RequestContinuation != nil {
		max := config.RequestContinuation.Max
		if max != nil && !isExpression(*max) {
			if n, err := strconv.Atoi(*max); err == nil && n <= 0 {
				return fmt.Errorf("safe-outputs.request-continuation: max must be a positive integer, got %d\n\nProvide a positive integer (e.g., max: 1 or max: 5)", n)
			}
		}
	}
	if err := validateTypedMax(config,
		replaceLabelHandler, replyToPullRequestReviewCommentHandler,
		resolvePullRequestReviewThreadHandler, setIssueStatusHandler, setIssueTypeHandler,
		setIssueFieldHandler, submitPullRequestReviewHandler, unassignFromUserHandler,
		updateDiscussionHandler, updateIssueHandler,
	); err != nil {
		return err
	}
	if config.UpdateProjects != nil {
		if err := checkMaxField("update_project", config.UpdateProjects.Max); err != nil {
			return err
		}
	}
	if err := validateTypedMax(config,
		updatePullRequestHandler,
	); err != nil {
		return err
	}
	if config.UpdateRelease != nil {
		if err := checkMaxField("update_release", config.UpdateRelease.Max); err != nil {
			return err
		}
	}
	if config.UploadArtifact != nil {
		if err := checkMaxField("upload_artifact", config.UploadArtifact.Max); err != nil {
			return err
		}
	}
	if config.UploadAssets != nil {
		if err := checkMaxField("upload_asset", config.UploadAssets.Max); err != nil {
			return err
		}
	}
	if config.UploadCodeCoverage != nil {
		if err := checkMaxField("upload_code_coverage", config.UploadCodeCoverage.Max); err != nil {
			return err
		}
	}

	// Validate max on dispatch_repository tools (different structure: map of tools).
	// Use sorted tool names for deterministic error reporting.
	if config.DispatchRepository != nil {
		sortedToolNames := sliceutil.SortedKeys(config.DispatchRepository.Tools)

		for _, toolName := range sortedToolNames {
			tool := config.DispatchRepository.Tools[toolName]
			if tool == nil || tool.Max == nil || isExpression(*tool.Max) {
				continue
			}

			n, err := strconv.Atoi(*tool.Max)
			if err != nil {
				continue
			}

			if isInvalidMaxValue(n) {
				safeOutputsMaxValidationLog.Printf("Invalid max value %d for dispatch_repository tool %s", n, toolName)
				return fmt.Errorf(
					"safe-outputs.dispatch_repository.%s: max must be a positive integer or -1 (unlimited), got %d%s",
					toolName, n, maxInvalidErrSuffix,
				)
			}
		}
	}

	safeOutputsMaxValidationLog.Print("Safe-outputs max fields validation passed")
	return nil
}
