package safeoutputs

import (
	"iter"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
)

var safeOutputHandlerLog = logger.New("workflow:safe_output_handlers")

func DecodeHandlers(config *model.SafeOutputsConfig, raw map[string]any) []Notice {
	if enabled, ok := raw["create-issue"].(bool); ok {
		config.CreateIssuesDisabled = !enabled
	}
	var decoder safeOutputDecoder
	for _, handler := range safeOutputHandlers {
		if handler.Key != reportIncompleteHandler.Key {
			handler.typed.decode(&decoder, config, raw)
		}
	}
	return decoder.notices
}

// DecodeReportIncomplete runs after the compiler supplies global connector settings.
func DecodeReportIncomplete(config *model.SafeOutputsConfig, raw map[string]any) []Notice {
	var decoder safeOutputDecoder
	reportIncompleteHandler.typed.decode(&decoder, config, raw)
	return decoder.notices
}

func IsHandlerKey(key string) bool {
	_, ok := safeOutputHandlersByKey[key]
	return ok
}

func IsHandlerTool(name string) bool {
	_, ok := lookupSafeOutputTool(name)
	return ok
}

func NeedsManager(config *model.SafeOutputsConfig) bool {
	for _, handler := range safeOutputHandlers {
		if !handler.typed.managerOptional && handler.typed.enabled(config) {
			return true
		}
	}
	return false
}

func NamedOutputs(config *model.SafeOutputsConfig) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for _, h := range safeOutputHandlers {
			if h.typed.outputs == nil || !h.typed.enabled(config) {
				continue
			}
			for name, source := range h.typed.outputs {
				if !yield(name, source) {
					return
				}
			}
		}
	}
}

func PromptFile(config *model.SafeOutputsConfig, key string) string {
	h, ok := getSafeOutputHandlerByKey(key)
	if !ok || h.typed.base(config) == nil {
		return ""
	}
	return h.typed.promptFile
}

func DispatchWorkflowSettings(config *model.SafeOutputsConfig) map[string]any {
	return dispatchWorkflowHandler.typed.build(config)
}

type safeOutputHandlerDescriptor struct {
	Key               string
	Aliases           []string
	StructField       string
	ToolName          string
	Builtin           bool
	NewConfig         func() any
	PermissionBuilder func(*model.SafeOutputsConfig) *permission.Permissions
	typed             *safeOutputBinding
	maxOrder          int
	promptOrder       int
}

var (
	safeOutputHandlers      []safeOutputHandlerDescriptor
	safeOutputHandlersByKey map[string]safeOutputHandlerDescriptor
	safeOutputsMaxOrder     []safeOutputHandlerDescriptor
	safeOutputsPromptOrder  []safeOutputHandlerDescriptor
	typedSafeOutputFields   map[string]*safeOutputBinding
	safeOutputFieldMapping  map[string]string
)

// The table order preserves authorization error and token-step ordering. The
// two ranks preserve the independent max-validation and prompt-list orders.
func builtinSafeOutputHandlers() []safeOutputHandlerDescriptor {
	return []safeOutputHandlerDescriptor{
		orderedSafeOutput(addSecurityAdvisoryCommentHandler, 4, 2),
		orderedSafeOutput(createSecurityAdvisoryHandler, 23, 1),
		orderedSafeOutput(createIssueHandler, 18, 4),
		orderedSafeOutput(createAgentSessionHandler, 13, 11),
		orderedSafeOutput(createDiscussionHandler, 16, 8),
		orderedSafeOutput(updateDiscussionHandler, 46, 9),
		orderedSafeOutput(closeDiscussionHandler, 10, 10),
		orderedSafeOutput(closeIssueHandler, 11, 6),
		orderedSafeOutput(closePullRequestHandler, 12, 13),
		orderedSafeOutput(markReadyHandler, 28, 15),
		orderedSafeOutput(approveRunHandler, 29, 16),
		orderedSafeOutput(dismissPullRequestReviewHandler, 25, 17),
		orderedSafeOutput(addCommentHandler, 1, 3),
		orderedSafeOutput(createPullRequestHandler, 22, 12),
		orderedSafeOutput(createPullRequestReviewCommentHandler, 21, 18),
		orderedSafeOutput(submitPullRequestReviewHandler, 44, 19),
		orderedSafeOutput(replyToPullRequestReviewCommentHandler, 39, 20),
		orderedSafeOutput(resolvePullRequestReviewThreadHandler, 40, 21),
		orderedSafeOutput(createCodeScanningAlertHandler, 15, 31),
		orderedSafeOutput(autofixCodeScanningAlertHandler, 8, 32),
		orderedSafeOutput(createCheckRunHandler, 14, 33),
		orderedSafeOutput(createPullRequestArtifactHandler, 55, 50),
		orderedSafeOutput(addLabelsHandler, 2, 22),
		orderedSafeOutput(removeLabelsHandler, 35, 23),
		orderedSafeOutput(replaceLabelHandler, 38, 24),
		orderedSafeOutput(addReviewerHandler, 3, 25),
		orderedSafeOutput(assignMilestoneHandler, 5, 26),
		orderedSafeOutput(assignToAgentHandler, 6, 27),
		orderedSafeOutput(assignToUserHandler, 7, 28),
		orderedSafeOutput(unassignFromUserHandler, 45, 29),
		orderedSafeOutput(createIssueArtifactHandler, 17, 5),
		orderedSafeOutput(updateIssueHandler, 47, 7),
		orderedSafeOutput(updatePullRequestHandler, 49, 14),
		orderedSafeOutput(mergePullRequestHandler, 30, 0),
		orderedSafeOutput(pushToPullRequestBranchHandler, 34, 30),
		orderedSafeOutput(uploadAssetHandler, 52, 34),
		orderedSafeOutput(uploadArtifactHandler, 51, 0),
		orderedSafeOutput(uploadCodeCoverageHandler, 53, 35),
		orderedSafeOutput(updateReleaseHandler, 50, 36),
		orderedSafeOutput(updateProjectHandler, 48, 37),
		orderedSafeOutput(createProjectHandler, 20, 38),
		orderedSafeOutput(createProjectStatusUpdateHandler, 19, 39),
		orderedSafeOutput(linkSubIssueHandler, 27, 40),
		orderedSafeOutput(hideCommentHandler, 26, 41),
		orderedSafeOutput(dispatchWorkflowHandler, 24, 0),
		orderedSafeOutput(dispatchRepositoryHandler, 54, 0),
		orderedSafeOutput(callWorkflowHandler, 9, 0),
		orderedSafeOutput(reportMissingToolHandler, 32, 45),
		orderedSafeOutput(reportMissingDataHandler, 31, 46),
		orderedSafeOutput(setIssueStatusHandler, 41, 42),
		orderedSafeOutput(setIssueTypeHandler, 42, 43),
		orderedSafeOutput(setIssueFieldHandler, 43, 44),
		orderedSafeOutput(noopHandler, 33, 49),
		orderedSafeOutput(reportIncompleteHandler, 36, 47),
		orderedSafeOutput(requestContinuationHandler, 37, 48),
	}
}

func orderedSafeOutput(handler safeOutputHandlerDescriptor, maxOrder, promptOrder int) safeOutputHandlerDescriptor {
	handler.maxOrder = maxOrder
	handler.promptOrder = promptOrder
	return handler
}

func init() {
	// Implicit handler defaults consult the table at compile time, not at initialization.
	safeOutputHandlers = builtinSafeOutputHandlers()
	safeOutputHandlersByKey = buildSafeOutputHandlersByKey()
	safeOutputsMaxOrder = slices.Clone(safeOutputHandlers)
	slices.SortFunc(safeOutputsMaxOrder, func(a, b safeOutputHandlerDescriptor) int { return a.maxOrder - b.maxOrder })
	safeOutputsPromptOrder = slices.Clone(safeOutputHandlers)
	slices.SortFunc(safeOutputsPromptOrder, func(a, b safeOutputHandlerDescriptor) int { return a.promptOrder - b.promptOrder })
	typedSafeOutputFields = make(map[string]*safeOutputBinding, len(safeOutputHandlers))
	safeOutputFieldMapping = make(map[string]string, len(safeOutputHandlers))
	for _, handler := range safeOutputHandlers {
		typedSafeOutputFields[handler.StructField] = handler.typed
		safeOutputFieldMapping[handler.StructField] = handler.ToolName
	}
}

func buildSafeOutputHandlersByKey() map[string]safeOutputHandlerDescriptor {
	result := make(map[string]safeOutputHandlerDescriptor, typeutil.SafeAllocationCapacity(len(safeOutputHandlers), 1))
	for _, handler := range safeOutputHandlers {
		if handler.Key != "" {
			result[handler.Key] = handler
		}
		for _, alias := range handler.Aliases {
			result[alias] = handler
		}
	}
	return result
}

func getSafeOutputHandlerByKey(key string) (safeOutputHandlerDescriptor, bool) {
	handler, ok := safeOutputHandlersByKey[key]
	if !ok {
		safeOutputHandlerLog.Printf("No safe-output handler registered for key: %s", key)
	}
	return handler, ok
}

func lookupSafeOutputTool(name string) (safeOutputHandlerDescriptor, bool) {
	handler, ok := safeOutputHandlersByKey[stringutil.NormalizeIdentifierToHyphens(name)]
	return handler, ok && handler.ToolName == name
}

func hasSafeOutputFieldSet(config *model.SafeOutputsConfig, fieldName string) bool {
	binding := typedSafeOutputFields[fieldName]
	return binding != nil && binding.enabled(config)
}

func setSafeOutputField(config *model.SafeOutputsConfig, fieldName string, value any) bool {
	binding := typedSafeOutputFields[fieldName]
	return binding != nil && binding.set(config, value)
}

func GetHandlerGitHubApp(config *model.SafeOutputsConfig, fieldName string) *model.GitHubAppConfig {
	if base := BaseForField(config, fieldName); base != nil {
		return base.GitHubApp
	}
	return nil
}

func GetHandlerGitHubToken(config *model.SafeOutputsConfig, fieldName string) string {
	if base := BaseForField(config, fieldName); base != nil {
		return base.GitHubToken
	}
	return ""
}

func handlerStaging(config *model.SafeOutputsConfig, fieldName string) (*model.TemplatableBool, bool) {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		if base := binding.base(config); base != nil {
			return base.Staged, true
		}
		return nil, binding.enabled(config)
	}
	return nil, false
}

func IsSafeOutputHandlerEnabledAndUnstaged(safeOutputs *model.SafeOutputsConfig, fieldName string) bool {
	staged, enabled := handlerStaging(safeOutputs, fieldName)
	return enabled && !IsHandlerStaged(TemplatableBoolIsTrue(safeOutputs.Staged), staged)
}
