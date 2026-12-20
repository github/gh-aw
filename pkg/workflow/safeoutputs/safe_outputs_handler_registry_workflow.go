package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func advisoryWritePermissions() *permission.Permissions {
	return permissions.NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionRepositoryAdvisories: permission.PermissionWrite})
}

var createSecurityAdvisoryHandler = staticSafeOutput[model.CreateSecurityAdvisoryConfig]{
	key: "create-security-advisory", fieldName: "CreateSecurityAdvisory",
	field: func(cfg *model.SafeOutputsConfig) **model.CreateSecurityAdvisoryConfig {
		return &cfg.CreateSecurityAdvisory
	},
	base:        (*model.CreateSecurityAdvisoryConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateSecurityAdvisoryConfig,
	permissions: fixedPermissions[model.CreateSecurityAdvisoryConfig](advisoryWritePermissions),
	build: func(cfg *model.SafeOutputsConfig, c *model.CreateSecurityAdvisoryConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("inputs", map[string]any{
				"description": map[string]any{"maxLength": 65000},
			}).
			AddIfNotEmpty("github-token", ResolveSecurityAdvisoryGitHubToken(cfg, "create-security-advisory", &c.BaseSafeOutputConfig)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(nil, cfg.Footer)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createCodeScanningAlertHandler = staticSafeOutput[model.CreateCodeScanningAlertsConfig]{
	key: "create-code-scanning-alert", fieldName: "CreateCodeScanningAlerts",
	field: func(cfg *model.SafeOutputsConfig) **model.CreateCodeScanningAlertsConfig {
		return &cfg.CreateCodeScanningAlerts
	},
	base:        (*model.CreateCodeScanningAlertsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCodeScanningAlertsConfig,
	permissions: fixedPermissions[model.CreateCodeScanningAlertsConfig](permissions.NewSecurityEventsWrite),
	constraints: createCodeScanningAlertConstraints,
	repoTarget: func(c *model.CreateCodeScanningAlertsConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	build: func(_ *model.SafeOutputsConfig, c *model.CreateCodeScanningAlertsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("driver", c.Driver).
			AddIfNotEmpty("target-ref", c.TargetRef).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-code-scanning-alert", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createCheckRunHandler = staticSafeOutput[model.CreateCheckRunConfig]{
	key: "create-check-run", fieldName: "CreateCheckRun",
	field:       func(cfg *model.SafeOutputsConfig) **model.CreateCheckRunConfig { return &cfg.CreateCheckRun },
	base:        (*model.CreateCheckRunConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateCheckRunConfig,
	constraints: createCheckRunConstraints,
	permissions: func(c *model.CreateCheckRunConfig, staged bool) *permission.Permissions {
		if staged {
			return nil
		}
		if c.Target != "" {
			return permissions.NewChecksWritePRRead()
		}
		return permissions.NewChecksWrite()
	},
	build: func(_ *model.SafeOutputsConfig, c *model.CreateCheckRunConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("name", c.Name).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		if c.Output != nil {
			builder.
				AddIfNotEmpty("output_title", c.Output.Title).
				AddIfNotEmpty("output_summary", c.Output.Summary)
		}
		// Use resolveHandlerGitHubToken so the per-handler github-app pattern is consistent
		// with all other handlers: when github-app is set the compiler mints a dedicated
		// {key}-app-token step; otherwise fall back to the explicit github-token.
		builder.AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-check-run", c.GitHubToken))
		return builder.Build()
	},
}.descriptor()

var dispatchWorkflowHandler = staticSafeOutput[model.DispatchWorkflowConfig]{
	key: "dispatch-workflow", fieldName: "DispatchWorkflow",
	field:       func(cfg *model.SafeOutputsConfig) **model.DispatchWorkflowConfig { return &cfg.DispatchWorkflow },
	base:        (*model.DispatchWorkflowConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseDispatchWorkflowConfig,
	runtimeOnly: true,
	permissions: fixedPermissions[model.DispatchWorkflowConfig](permissions.NewActionsWrite),
	repoTarget: func(c *model.DispatchWorkflowConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	build: func(cfg *model.SafeOutputsConfig, c *model.DispatchWorkflowConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("workflows", c.Workflows).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddTemplatableStringSlice("allowed_repos", c.AllowedRepos).
			AddTemplatableStringSlice("allowed_refs", c.AllowedRefs)
		if cfg.WorkQueueEnabled {
			builder.AddDefault("work_queue_enabled", true)
		}

		// Add workflow_files map if it has entries
		if len(c.WorkflowFiles) > 0 {
			builder.AddDefault("workflow_files", c.WorkflowFiles)
		}

		// Add aw_context_workflows list if it has entries
		if len(c.AwContextWorkflows) > 0 {
			builder.AddStringSlice("aw_context_workflows", c.AwContextWorkflows)
		}
		if len(c.WorkQueueWorkflows) > 0 {
			builder.AddStringSlice("work_queue_workflows", c.WorkQueueWorkflows)
		}

		builder.AddIfNotEmpty("target-ref", c.TargetRef)
		builder.AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "dispatch-workflow", c.GitHubToken))
		builder.AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var dispatchRepositoryHandler = staticSafeOutput[model.DispatchRepositoryConfig]{
	key: "dispatch-repository", fieldName: "DispatchRepository",
	aliases:         []string{"dispatch_repository"},
	field:           func(cfg *model.SafeOutputsConfig) **model.DispatchRepositoryConfig { return &cfg.DispatchRepository },
	parse:           (*safeOutputDecoder).parseDispatchRepositoryConfig,
	managerOptional: true,
	runtimeOnly:     true,
	authorization:   func(c *model.DispatchRepositoryConfig) **model.SafeOutputAuthorization { return &c.Authorization },
	beforeMax:       ValidateDispatchRepositoryMax,
	build: func(_ *model.SafeOutputsConfig, c *model.DispatchRepositoryConfig) map[string]any {
		if len(c.Tools) == 0 {
			return nil
		}
		// Serialize each tool as a sub-map
		tools := make(map[string]any, len(c.Tools))
		for toolKey, tool := range c.Tools {
			toolConfig := NewHandlerConfigBuilder().
				AddIfNotEmpty("workflow", tool.Workflow).
				AddIfNotEmpty("event_type", tool.EventType).
				AddIfNotEmpty("repository", tool.Repository).
				AddStringSlice("allowed_repositories", tool.AllowedRepositories).
				AddTemplatableInt("max", tool.Max).
				AddIfNotEmpty("github-token", ResolveHandlerGitHubTokenWithStepID(tool.GitHubApp, DispatchRepositoryToolAppTokenStepID(toolKey), tool.GitHubToken)).
				AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(tool.Staged)).
				Build()
			tools[toolKey] = toolConfig
		}
		return map[string]any{"tools": tools}
	},
}.descriptor()

var callWorkflowHandler = staticSafeOutput[model.CallWorkflowConfig]{
	key: "call-workflow", fieldName: "CallWorkflow",
	field:       func(cfg *model.SafeOutputsConfig) **model.CallWorkflowConfig { return &cfg.CallWorkflow },
	base:        (*model.CallWorkflowConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCallWorkflowConfig,
	runtimeOnly: true,
	outputs:     map[string]string{"call_workflow_name": "call_workflow_name", "call_workflow_payload": "call_workflow_payload"},
	build: func(_ *model.SafeOutputsConfig, c *model.CallWorkflowConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("workflows", c.Workflows)

		// Add workflow_files map if it has entries
		if len(c.WorkflowFiles) > 0 {
			builder.AddDefault("workflow_files", c.WorkflowFiles)
		}

		builder.AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var autofixCodeScanningAlertHandler = staticSafeOutput[model.AutofixCodeScanningAlertConfig]{
	key: "autofix-code-scanning-alert", fieldName: "AutofixCodeScanningAlert",
	field: func(cfg *model.SafeOutputsConfig) **model.AutofixCodeScanningAlertConfig {
		return &cfg.AutofixCodeScanningAlert
	},
	base:        (*model.AutofixCodeScanningAlertConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAutofixCodeScanningAlertConfig,
	permissions: fixedPermissions[model.AutofixCodeScanningAlertConfig](permissions.NewSecurityEventsWriteActionsRead),
	build: func(_ *model.SafeOutputsConfig, c *model.AutofixCodeScanningAlertConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "autofix-code-scanning-alert", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var uploadCodeCoverageHandler = staticSafeOutput[model.UploadCodeCoverageConfig]{
	key: "upload-code-coverage", fieldName: "UploadCodeCoverage",
	field:        func(cfg *model.SafeOutputsConfig) **model.UploadCodeCoverageConfig { return &cfg.UploadCodeCoverage },
	base:         (*model.UploadCodeCoverageConfig).SafeOutputBase,
	parse:        (*safeOutputDecoder).parseUploadCodeCoverageConfig,
	omitFromKeys: true,
	outputs: map[string]string{
		"upload_code_coverage_file":     "upload_code_coverage_file",
		"upload_code_coverage_language": "upload_code_coverage_language",
		"upload_code_coverage_label":    "upload_code_coverage_label",
	},
	build: func(_ *model.SafeOutputsConfig, c *model.UploadCodeCoverageConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target-ref", c.TargetRef).
			AddDefault("wait-for-processing-timeout", c.WaitForProcessingTimeout).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "upload-code-coverage", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var uploadAssetHandler = staticSafeOutput[model.UploadAssetsConfig]{
	key: "upload-asset", fieldName: "UploadAssets",
	field:           func(cfg *model.SafeOutputsConfig) **model.UploadAssetsConfig { return &cfg.UploadAssets },
	base:            (*model.UploadAssetsConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseUploadAssetConfig,
	managerOptional: true,
	constraints:     uploadAssetConstraints,
	build: func(_ *model.SafeOutputsConfig, c *model.UploadAssetsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("branch", c.BranchName).
			AddIfPositive("max-size", c.MaxSizeKB).
			AddStringSlice("allowed-exts", c.AllowedExts).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "upload-asset", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var uploadArtifactHandler = staticSafeOutput[model.UploadArtifactConfig]{
	key: "upload-artifact", fieldName: "UploadArtifact",
	field:        func(cfg *model.SafeOutputsConfig) **model.UploadArtifactConfig { return &cfg.UploadArtifact },
	base:         (*model.UploadArtifactConfig).SafeOutputBase,
	parse:        (*safeOutputDecoder).parseUploadArtifactConfig,
	omitFromKeys: true,
	outputs:      map[string]string{"upload_artifact_count": "upload_artifact_count"},
	build: func(_ *model.SafeOutputsConfig, c *model.UploadArtifactConfig) map[string]any {
		b := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfPositive("max-uploads", c.MaxUploads).
			AddTemplatableInt("retention-days", c.RetentionDays).
			AddTemplatableBool("skip-archive", c.SkipArchive).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "upload-artifact", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		if c.MaxSizeBytes > 0 {
			b = b.AddDefault("max-size-bytes", c.MaxSizeBytes)
		}
		if len(c.AllowedPaths) > 0 {
			b = b.AddStringSlice("allowed-paths", c.AllowedPaths)
		}
		if c.Defaults != nil {
			if c.Defaults.IfNoFiles != "" {
				b = b.AddIfNotEmpty("default-if-no-files", c.Defaults.IfNoFiles)
			}
		}
		if c.Filters != nil {
			if len(c.Filters.Include) > 0 {
				b = b.AddStringSlice("filters-include", c.Filters.Include)
			}
			if len(c.Filters.Exclude) > 0 {
				b = b.AddStringSlice("filters-exclude", c.Filters.Exclude)
			}
		}
		return b.Build()
	},
}.descriptor()
