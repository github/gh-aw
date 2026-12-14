package workflow

import (
	"reflect"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
)

var safeOutputHandlerLog = logger.New("workflow:safe_output_handlers")

type safeOutputHandlerDescriptor struct {
	Key               string
	Aliases           []string
	StructField       string
	ToolName          string
	Builtin           bool
	NewConfig         func() any
	PermissionBuilder func(*SafeOutputsConfig) *Permissions
	routePermissions  func(*SafeOutputsConfig, bool) *Permissions
	typed             *safeOutputBinding
}

var safeOutputHandlers = []safeOutputHandlerDescriptor{
	addSecurityAdvisoryCommentHandler,
	createSecurityAdvisoryHandler,
	createIssueHandler,
	createAgentSessionHandler,
	createDiscussionHandler,
	updateDiscussionHandler,
	closeDiscussionHandler,
	closeIssueHandler,
	closePullRequestHandler,
	markReadyHandler,
	approveRunHandler,
	dismissPullRequestReviewHandler,
	addCommentHandler,
	createPullRequestHandler,
	createPullRequestReviewCommentHandler,
	submitPullRequestReviewHandler,
	replyToPullRequestReviewCommentHandler,
	resolvePullRequestReviewThreadHandler,
	createCodeScanningAlertHandler,
	autofixCodeScanningAlertHandler,
	createCheckRunHandler,
	addLabelsHandler,
	removeLabelsHandler,
	replaceLabelHandler,
	addReviewerHandler,
	assignMilestoneHandler,
	assignToAgentHandler,
	assignToUserHandler,
	unassignFromUserHandler,
	createIssueArtifactHandler,
	updateIssueHandler,
	updatePullRequestHandler,
	mergePullRequestHandler,
	pushToPullRequestBranchHandler,
	uploadAssetHandler,
	uploadArtifactHandler,
	uploadCodeCoverageHandler,
	updateReleaseHandler,
	updateProjectHandler,
	createProjectHandler,
	createProjectStatusUpdateHandler,
	linkSubIssueHandler,
	hideCommentHandler,
	dispatchWorkflowHandler,
	dispatchRepositoryHandler,
	callWorkflowHandler,
	reportMissingToolHandler,
	reportMissingDataHandler,
	setIssueStatusHandler,
	setIssueTypeHandler,
	setIssueFieldHandler,
	noopHandler,
	reportIncompleteHandler,
	requestContinuationHandler,
	{
		Key:         "threat-detection",
		StructField: "ThreatDetection",
	},
}

var (
	safeOutputHandlersByKey map[string]safeOutputHandlerDescriptor
	typedSafeOutputHandlers []safeOutputHandlerDescriptor
	typedSafeOutputFields   = make(map[string]*safeOutputBinding)
)

// Build indexes after the table: runtime builders consult the key index when
// resolving per-handler App tokens. Keep legacy consumers on the same rows.
func init() {
	safeOutputHandlersByKey = buildSafeOutputHandlersByKey()
	for _, handler := range safeOutputHandlers {
		if handler.typed == nil {
			continue
		}
		typedSafeOutputHandlers = append(typedSafeOutputHandlers, handler)
		typedSafeOutputFields[handler.StructField] = handler.typed
		handlerRegistry[handler.ToolName] = handler.typed.build
		if handler.typed.constraints != nil {
			toolConstraintBuilders[handler.ToolName] = handler.typed.constraints
		}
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

func buildSafeOutputFieldMapping() map[string]string {
	mapping := make(map[string]string)
	for _, handler := range safeOutputHandlers {
		if handler.ToolName == "" {
			continue
		}
		mapping[handler.StructField] = handler.ToolName
	}
	return mapping
}

func getSafeOutputHandlerByKey(key string) (safeOutputHandlerDescriptor, bool) {
	handler, ok := safeOutputHandlersByKey[key]
	if !ok {
		safeOutputHandlerLog.Printf("No safe-output handler registered for key: %s", key)
	}
	return handler, ok
}

func safeOutputPointerFieldValue(config *SafeOutputsConfig, fieldName string) (reflect.Value, bool) {
	if config == nil {
		return reflect.Value{}, false
	}

	value := reflect.ValueOf(config)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}, false
	}

	field := value.Elem().FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.Pointer {
		return reflect.Value{}, false
	}

	return field, true
}

func hasSafeOutputFieldSet(config *SafeOutputsConfig, fieldName string) bool {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		return binding.enabled(config)
	}
	field, ok := safeOutputPointerFieldValue(config, fieldName)
	return ok && !field.IsNil()
}

func setSafeOutputField(config *SafeOutputsConfig, fieldName string, value any) bool {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		return binding.set(config, value)
	}
	field, ok := safeOutputPointerFieldValue(config, fieldName)
	if !ok {
		return false
	}

	newValue := reflect.ValueOf(value)
	if !newValue.IsValid() || !newValue.Type().AssignableTo(field.Type()) {
		safeOutputHandlerLog.Printf("Cannot set safe-output field %s: value not assignable to field type", fieldName)
		return false
	}

	field.Set(newValue)
	return true
}

// getHandlerGitHubApp extracts the GitHubApp from the handler config at the given
// SafeOutputsConfig field. For legacy rows it first looks for a direct GitHubApp
// field, then falls back to the embedded BaseSafeOutputConfig.GitHubApp. Returns
// nil if the field is absent, the handler is not configured, or no GitHubApp is set.
func getHandlerGitHubApp(config *SafeOutputsConfig, fieldName string) *GitHubAppConfig {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		if base := binding.base(config); base != nil {
			return base.GitHubApp
		}
		return nil
	}
	field, ok := safeOutputPointerFieldValue(config, fieldName)
	if !ok || field.IsNil() {
		return nil
	}
	inner := field.Elem()
	if !inner.IsValid() || inner.Kind() != reflect.Struct {
		return nil
	}
	// Try direct GitHubApp field (for structs with an explicit GitHubApp field)
	appField := inner.FieldByName("GitHubApp")
	if !appField.IsValid() {
		// Fall back to embedded BaseSafeOutputConfig.GitHubApp
		baseField := inner.FieldByName("BaseSafeOutputConfig")
		if !baseField.IsValid() || baseField.Kind() != reflect.Struct {
			return nil
		}
		appField = baseField.FieldByName("GitHubApp")
	}
	if !appField.IsValid() || appField.IsNil() {
		return nil
	}
	app, ok := appField.Interface().(*GitHubAppConfig)
	if !ok || app == nil {
		return nil
	}
	return app
}

// getHandlerGitHubToken extracts the GitHub token from the handler config at the
// given SafeOutputsConfig field. For legacy rows it first looks for a direct
// GitHubToken field, then falls back to the embedded BaseSafeOutputConfig.GitHubToken.
// Returns an empty string if no handler token is set.
func getHandlerGitHubToken(config *SafeOutputsConfig, fieldName string) string {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		if base := binding.base(config); base != nil {
			return base.GitHubToken
		}
		return ""
	}
	field, ok := safeOutputPointerFieldValue(config, fieldName)
	if !ok || field.IsNil() {
		return ""
	}
	inner := field.Elem()
	if !inner.IsValid() || inner.Kind() != reflect.Struct {
		return ""
	}
	tokenField := inner.FieldByName("GitHubToken")
	if !tokenField.IsValid() {
		baseField := inner.FieldByName("BaseSafeOutputConfig")
		if !baseField.IsValid() || baseField.Kind() != reflect.Struct {
			return ""
		}
		tokenField = baseField.FieldByName("GitHubToken")
	}
	if !tokenField.IsValid() || tokenField.Kind() != reflect.String {
		return ""
	}
	return tokenField.String()
}

func mergeSafeOutputFieldIfNil(result, imported *SafeOutputsConfig, fieldName string) {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		binding.merge(result, imported)
		return
	}
	resultField, ok := safeOutputPointerFieldValue(result, fieldName)
	if !ok || !resultField.IsNil() {
		return
	}

	importedField, ok := safeOutputPointerFieldValue(imported, fieldName)
	if !ok || importedField.IsNil() {
		return
	}

	resultField.Set(importedField)
}

func handlerStaging(config *SafeOutputsConfig, fieldName string) (*TemplatableBool, bool) {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		if base := binding.base(config); base != nil {
			return base.Staged, true
		}
		return nil, binding.enabled(config)
	}
	field, ok := safeOutputPointerFieldValue(config, fieldName)
	if !ok || field.IsNil() {
		return nil, false
	}
	return safeOutputHandlerStaged(field), true
}

func isSafeOutputHandlerEnabledAndUnstaged(safeOutputs *SafeOutputsConfig, fieldName string) bool {
	staged, enabled := handlerStaging(safeOutputs, fieldName)
	return enabled && !isHandlerStaged(templatableBoolIsTrue(safeOutputs.Staged), staged)
}

func safeOutputHandlerStaged(field reflect.Value) *TemplatableBool {
	if !field.IsValid() || field.IsNil() {
		return nil
	}

	elem := field.Elem()
	if !elem.IsValid() || elem.Kind() != reflect.Struct {
		return nil
	}

	if staged := elem.FieldByName("Staged"); staged.IsValid() {
		if value, ok := templatableBoolFromReflectValue(staged); ok {
			return value
		}
	}

	baseConfig := elem.FieldByName("BaseSafeOutputConfig")
	if !baseConfig.IsValid() || baseConfig.Kind() != reflect.Struct {
		return nil
	}

	staged := baseConfig.FieldByName("Staged")
	if value, ok := templatableBoolFromReflectValue(staged); ok {
		return value
	}
	return nil
}

func templatableBoolFromReflectValue(value reflect.Value) (*TemplatableBool, bool) {
	if !value.IsValid() {
		return nil, false
	}
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return nil, false
	}
	typed, ok := value.Interface().(*TemplatableBool)
	return typed, ok
}
