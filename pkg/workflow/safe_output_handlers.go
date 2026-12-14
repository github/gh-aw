package workflow

import (
	"reflect"
	"strings"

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
	typed             *safeOutputBinding
}

var safeOutputHandlers = []safeOutputHandlerDescriptor{
	{
		Key:         "add-security-advisory-comment",
		StructField: "AddSecurityAdvisoryComment",
		ToolName:    "add_security_advisory_comment",
		NewConfig:   func() any { return &AddSecurityAdvisoryCommentConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "AddSecurityAdvisoryComment") {
				return nil
			}
			return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
				PermissionRepositoryAdvisories: PermissionWrite,
			})
		},
	},
	{
		Key:         "create-security-advisory",
		StructField: "CreateSecurityAdvisory",
		ToolName:    "create_security_advisory",
		NewConfig:   func() any { return &CreateSecurityAdvisoryConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "CreateSecurityAdvisory") {
				return nil
			}
			return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
				PermissionRepositoryAdvisories: PermissionWrite,
			})
		},
	},
	createIssueHandler,
	{
		Key:         "create-agent-session",
		Aliases:     []string{"create-agent-task"},
		StructField: "CreateAgentSessions",
		ToolName:    "create_agent_session",
		NewConfig:   func() any { return &CreateAgentSessionConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "CreateAgentSessions") {
				return nil
			}
			return NewPermissionsIssuesWrite()
		},
	},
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
	{
		Key:         "create-code-scanning-alert",
		StructField: "CreateCodeScanningAlerts",
		ToolName:    "create_code_scanning_alert",
		NewConfig:   func() any { return &CreateCodeScanningAlertsConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "CreateCodeScanningAlerts") {
				return nil
			}
			return NewPermissionsSecurityEventsWrite()
		},
	},
	{
		Key:         "autofix-code-scanning-alert",
		StructField: "AutofixCodeScanningAlert",
		ToolName:    "autofix_code_scanning_alert",
		NewConfig:   func() any { return &AutofixCodeScanningAlertConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "AutofixCodeScanningAlert") {
				return nil
			}
			return NewPermissionsSecurityEventsWriteActionsRead()
		},
	},
	{
		Key:         "create-check-run",
		StructField: "CreateCheckRun",
		ToolName:    "create_check_run",
		NewConfig:   func() any { return &CreateCheckRunConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "CreateCheckRun") {
				return nil
			}
			if safeOutputs.CreateCheckRun != nil && safeOutputs.CreateCheckRun.Target != "" {
				return NewPermissionsChecksWritePRRead()
			}
			return NewPermissionsChecksWrite()
		},
	},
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
	{
		Key:         "upload-asset",
		StructField: "UploadAssets",
		ToolName:    "upload_asset",
		NewConfig:   func() any { return &UploadAssetsConfig{} },
	},
	{
		Key:         "upload-artifact",
		StructField: "UploadArtifact",
		ToolName:    "upload_artifact",
	},
	{
		Key:         "upload-code-coverage",
		StructField: "UploadCodeCoverage",
		ToolName:    "upload_code_coverage",
	},
	{
		Key:         "update-release",
		StructField: "UpdateRelease",
		ToolName:    "update_release",
		NewConfig:   func() any { return &UpdateReleaseConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "UpdateRelease") {
				return nil
			}
			return NewPermissionsContentsWrite()
		},
	},
	{
		Key:         "update-project",
		StructField: "UpdateProjects",
		ToolName:    "update_project",
		NewConfig:   func() any { return &UpdateProjectConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "UpdateProjects") {
				return nil
			}
			return NewPermissionsOrganizationProjWriteIssuesRead()
		},
	},
	{
		Key:         "create-project",
		StructField: "CreateProjects",
		ToolName:    "create_project",
		NewConfig:   func() any { return &CreateProjectsConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "CreateProjects") {
				return nil
			}
			return NewPermissionsOrganizationProjWriteIssuesRead()
		},
	},
	{
		Key:         "create-project-status-update",
		StructField: "CreateProjectStatusUpdates",
		ToolName:    "create_project_status_update",
		NewConfig:   func() any { return &CreateProjectStatusUpdateConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "CreateProjectStatusUpdates") {
				return nil
			}
			return NewPermissionsOrganizationProjWrite()
		},
	},
	linkSubIssueHandler,
	hideCommentHandler,
	{
		Key:         "dispatch-workflow",
		StructField: "DispatchWorkflow",
		ToolName:    "dispatch_workflow",
		NewConfig:   func() any { return &DispatchWorkflowConfig{} },
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "DispatchWorkflow") {
				return nil
			}
			return NewPermissionsActionsWrite()
		},
	},
	{
		Key:         "dispatch_repository",
		StructField: "DispatchRepository",
		ToolName:    "dispatch_repository",
		NewConfig:   func() any { return &DispatchRepositoryConfig{} },
	},
	{
		Key:         "call-workflow",
		StructField: "CallWorkflow",
		ToolName:    "call_workflow",
		NewConfig:   func() any { return &CallWorkflowConfig{} },
	},
	{
		Key:         "report-missing-tool",
		Aliases:     []string{"missing-tool"},
		StructField: "MissingTool",
		ToolName:    "report_missing_tool",
		Builtin:     true,
	},
	{
		Key:         "report-missing-data",
		Aliases:     []string{"missing-data"},
		StructField: "MissingData",
		ToolName:    "report_missing_data",
		Builtin:     true,
	},
	setIssueStatusHandler,
	setIssueTypeHandler,
	setIssueFieldHandler,
	{
		Key:         "noop",
		StructField: "NoOp",
		ToolName:    "noop",
		Builtin:     true,
	},
	{
		Key:         "report-incomplete",
		StructField: "ReportIncomplete",
		ToolName:    "report_incomplete",
		Builtin:     true,
		PermissionBuilder: func(safeOutputs *SafeOutputsConfig) *Permissions {
			if !isSafeOutputHandlerEnabledAndUnstaged(safeOutputs, "ReportIncomplete") || safeOutputs.ReportIncomplete == nil {
				return nil
			}
			if safeOutputs.ReportIncomplete.CreateIssue != nil && strings.EqualFold(strings.TrimSpace(*safeOutputs.ReportIncomplete.CreateIssue), "false") {
				return nil
			}
			return NewPermissionsIssuesWrite()
		},
	},
	{
		Key:         "request-continuation",
		StructField: "RequestContinuation",
		ToolName:    "request_continuation",
		Builtin:     true,
	},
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
		return binding.base(config) != nil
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
		return nil, false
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
