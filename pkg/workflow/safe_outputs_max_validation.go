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
func validateSafeOutputsMax(config *SafeOutputsConfig) error {
	if config == nil {
		return nil
	}

	safeOutputsMaxValidationLog.Print("Validating safe-outputs max fields")

	if err := validateTypedMax(config,
		addCommentHandler, addLabelsHandler, addReviewerHandler,
		addSecurityAdvisoryCommentHandler, assignMilestoneHandler, assignToAgentHandler,
		assignToUserHandler, autofixCodeScanningAlertHandler, callWorkflowHandler,
		closeDiscussionHandler, closeIssueHandler, closePullRequestHandler,
		createAgentSessionHandler, createCheckRunHandler, createCodeScanningAlertHandler,
		createDiscussionHandler, createIssueArtifactHandler, createIssueHandler,
		createProjectStatusUpdateHandler, createProjectHandler, createPullRequestReviewCommentHandler,
		createPullRequestHandler, createSecurityAdvisoryHandler, dispatchWorkflowHandler,
		dismissPullRequestReviewHandler, hideCommentHandler, linkSubIssueHandler,
		markReadyHandler, approveRunHandler, mergePullRequestHandler,
		reportMissingDataHandler, reportMissingToolHandler, noopHandler,
		pushToPullRequestBranchHandler, removeLabelsHandler, reportIncompleteHandler,
		requestContinuationHandler, replaceLabelHandler, replyToPullRequestReviewCommentHandler,
		resolvePullRequestReviewThreadHandler, setIssueStatusHandler, setIssueTypeHandler,
		setIssueFieldHandler, submitPullRequestReviewHandler, unassignFromUserHandler,
		updateDiscussionHandler, updateIssueHandler, updateProjectHandler,
		updatePullRequestHandler, updateReleaseHandler, uploadArtifactHandler,
		uploadAssetHandler, uploadCodeCoverageHandler,
		dispatchRepositoryHandler,
	); err != nil {
		return err
	}
	safeOutputsMaxValidationLog.Print("Safe-outputs max fields validation passed")
	return nil
}

func validateRequestContinuationMax(c *RequestContinuationConfig) error {
	max := c.Max
	if max != nil && !isExpression(*max) {
		if n, err := strconv.Atoi(*max); err == nil && n <= 0 {
			return fmt.Errorf("safe-outputs.request-continuation: max must be a positive integer, got %d\n\nProvide a positive integer (e.g., max: 1 or max: 5)", n)
		}
	}
	return nil
}

func validateDispatchRepositoryMax(c *DispatchRepositoryConfig) error {
	sortedToolNames := sliceutil.SortedKeys(c.Tools)

	for _, toolName := range sortedToolNames {
		tool := c.Tools[toolName]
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
	return nil
}
