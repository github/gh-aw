package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func advisoryWritePermissions() *Permissions {
	return permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionRepositoryAdvisories: PermissionWrite})
}

var createSecurityAdvisoryHandler = staticSafeOutput[CreateSecurityAdvisoryConfig]{
	key: "create-security-advisory", fieldName: "CreateSecurityAdvisory",
	field:       func(cfg *SafeOutputsConfig) **CreateSecurityAdvisoryConfig { return &cfg.CreateSecurityAdvisory },
	base:        (*CreateSecurityAdvisoryConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateSecurityAdvisoryConfig,
	permissions: fixedPermissions[CreateSecurityAdvisoryConfig](advisoryWritePermissions),
	build: func(cfg *SafeOutputsConfig, c *CreateSecurityAdvisoryConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("inputs", map[string]any{
				"description": map[string]any{"maxLength": 65000},
			}).
			AddIfNotEmpty("github-token", resolveSecurityAdvisoryGitHubToken(cfg, "create-security-advisory", &c.BaseSafeOutputConfig)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(nil, cfg.Footer)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createCodeScanningAlertHandler = staticSafeOutput[CreateCodeScanningAlertsConfig]{
	key: "create-code-scanning-alert", fieldName: "CreateCodeScanningAlerts",
	field:       func(cfg *SafeOutputsConfig) **CreateCodeScanningAlertsConfig { return &cfg.CreateCodeScanningAlerts },
	base:        (*CreateCodeScanningAlertsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCodeScanningAlertsConfig,
	permissions: fixedPermissions[CreateCodeScanningAlertsConfig](permissions.NewSecurityEventsWrite),
	constraints: createCodeScanningAlertConstraints,
	repoTarget: func(c *CreateCodeScanningAlertsConfig) *SafeOutputTargetConfig {
		return &SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	build: func(_ *SafeOutputsConfig, c *CreateCodeScanningAlertsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("driver", c.Driver).
			AddIfNotEmpty("target-ref", c.TargetRef).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-code-scanning-alert", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createCheckRunHandler = staticSafeOutput[CreateCheckRunConfig]{
	key: "create-check-run", fieldName: "CreateCheckRun",
	field:       func(cfg *SafeOutputsConfig) **CreateCheckRunConfig { return &cfg.CreateCheckRun },
	base:        (*CreateCheckRunConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateCheckRunConfig,
	constraints: createCheckRunConstraints,
	permissions: func(c *CreateCheckRunConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		if c.Target != "" {
			return permissions.NewChecksWritePRRead()
		}
		return permissions.NewChecksWrite()
	},
	build: func(_ *SafeOutputsConfig, c *CreateCheckRunConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("name", c.Name).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
		if c.Output != nil {
			builder.
				AddIfNotEmpty("output_title", c.Output.Title).
				AddIfNotEmpty("output_summary", c.Output.Summary)
		}
		// Use resolveHandlerGitHubToken so the per-handler github-app pattern is consistent
		// with all other handlers: when github-app is set the compiler mints a dedicated
		// {key}-app-token step; otherwise fall back to the explicit github-token.
		builder.AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-check-run", c.GitHubToken))
		return builder.Build()
	},
}.descriptor()

var dispatchWorkflowHandler = staticSafeOutput[DispatchWorkflowConfig]{
	key: "dispatch-workflow", fieldName: "DispatchWorkflow",
	field:       func(cfg *SafeOutputsConfig) **DispatchWorkflowConfig { return &cfg.DispatchWorkflow },
	base:        (*DispatchWorkflowConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseDispatchWorkflowConfig,
	runtimeOnly: true,
	permissions: fixedPermissions[DispatchWorkflowConfig](permissions.NewActionsWrite),
	repoTarget: func(c *DispatchWorkflowConfig) *SafeOutputTargetConfig {
		return &SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	build: func(cfg *SafeOutputsConfig, c *DispatchWorkflowConfig) map[string]any {
		builder := newHandlerConfigBuilder().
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
		builder.AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "dispatch-workflow", c.GitHubToken))
		builder.AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var dispatchRepositoryHandler = staticSafeOutput[DispatchRepositoryConfig]{
	key: "dispatch-repository", fieldName: "DispatchRepository",
	aliases:         []string{"dispatch_repository"},
	field:           func(cfg *SafeOutputsConfig) **DispatchRepositoryConfig { return &cfg.DispatchRepository },
	parse:           (*safeOutputDecoder).parseDispatchRepositoryConfig,
	managerOptional: true,
	runtimeOnly:     true,
	authorization:   func(c *DispatchRepositoryConfig) **SafeOutputAuthorization { return &c.Authorization },
	beforeMax:       safeoutputs.ValidateDispatchRepositoryMax,
	build: func(_ *SafeOutputsConfig, c *DispatchRepositoryConfig) map[string]any {
		if len(c.Tools) == 0 {
			return nil
		}
		// Serialize each tool as a sub-map
		tools := make(map[string]any, len(c.Tools))
		for toolKey, tool := range c.Tools {
			toolConfig := newHandlerConfigBuilder().
				AddIfNotEmpty("workflow", tool.Workflow).
				AddIfNotEmpty("event_type", tool.EventType).
				AddIfNotEmpty("repository", tool.Repository).
				AddStringSlice("allowed_repositories", tool.AllowedRepositories).
				AddTemplatableInt("max", tool.Max).
				AddIfNotEmpty("github-token", resolveHandlerGitHubTokenWithStepID(tool.GitHubApp, dispatchRepositoryToolAppTokenStepID(toolKey), tool.GitHubToken)).
				AddTemplatableBool("staged", templatableBoolPtrToStringPtr(tool.Staged)).
				Build()
			tools[toolKey] = toolConfig
		}
		return map[string]any{"tools": tools}
	},
}.descriptor()

var callWorkflowHandler = staticSafeOutput[CallWorkflowConfig]{
	key: "call-workflow", fieldName: "CallWorkflow",
	field:       func(cfg *SafeOutputsConfig) **CallWorkflowConfig { return &cfg.CallWorkflow },
	base:        (*CallWorkflowConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCallWorkflowConfig,
	runtimeOnly: true,
	outputs:     map[string]string{"call_workflow_name": "call_workflow_name", "call_workflow_payload": "call_workflow_payload"},
	build: func(_ *SafeOutputsConfig, c *CallWorkflowConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("workflows", c.Workflows)

		// Add workflow_files map if it has entries
		if len(c.WorkflowFiles) > 0 {
			builder.AddDefault("workflow_files", c.WorkflowFiles)
		}

		builder.AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var autofixCodeScanningAlertHandler = staticSafeOutput[AutofixCodeScanningAlertConfig]{
	key: "autofix-code-scanning-alert", fieldName: "AutofixCodeScanningAlert",
	field:       func(cfg *SafeOutputsConfig) **AutofixCodeScanningAlertConfig { return &cfg.AutofixCodeScanningAlert },
	base:        (*AutofixCodeScanningAlertConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAutofixCodeScanningAlertConfig,
	permissions: fixedPermissions[AutofixCodeScanningAlertConfig](permissions.NewSecurityEventsWriteActionsRead),
	build: func(_ *SafeOutputsConfig, c *AutofixCodeScanningAlertConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "autofix-code-scanning-alert", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var uploadCodeCoverageHandler = staticSafeOutput[UploadCodeCoverageConfig]{
	key: "upload-code-coverage", fieldName: "UploadCodeCoverage",
	field:        func(cfg *SafeOutputsConfig) **UploadCodeCoverageConfig { return &cfg.UploadCodeCoverage },
	base:         (*UploadCodeCoverageConfig).SafeOutputBase,
	parse:        (*safeOutputDecoder).parseUploadCodeCoverageConfig,
	omitFromKeys: true,
	outputs: map[string]string{
		"upload_code_coverage_file":     "upload_code_coverage_file",
		"upload_code_coverage_language": "upload_code_coverage_language",
		"upload_code_coverage_label":    "upload_code_coverage_label",
	},
	build: func(_ *SafeOutputsConfig, c *UploadCodeCoverageConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target-ref", c.TargetRef).
			AddDefault("wait-for-processing-timeout", c.WaitForProcessingTimeout).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "upload-code-coverage", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var uploadAssetHandler = staticSafeOutput[UploadAssetsConfig]{
	key: "upload-asset", fieldName: "UploadAssets",
	field:           func(cfg *SafeOutputsConfig) **UploadAssetsConfig { return &cfg.UploadAssets },
	base:            (*UploadAssetsConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseUploadAssetConfig,
	managerOptional: true,
	constraints:     uploadAssetConstraints,
	build: func(_ *SafeOutputsConfig, c *UploadAssetsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("branch", c.BranchName).
			AddIfPositive("max-size", c.MaxSizeKB).
			AddStringSlice("allowed-exts", c.AllowedExts).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "upload-asset", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var uploadArtifactHandler = staticSafeOutput[UploadArtifactConfig]{
	key: "upload-artifact", fieldName: "UploadArtifact",
	field:        func(cfg *SafeOutputsConfig) **UploadArtifactConfig { return &cfg.UploadArtifact },
	base:         (*UploadArtifactConfig).SafeOutputBase,
	parse:        (*safeOutputDecoder).parseUploadArtifactConfig,
	omitFromKeys: true,
	outputs:      map[string]string{"upload_artifact_count": "upload_artifact_count"},
	build: func(_ *SafeOutputsConfig, c *UploadArtifactConfig) map[string]any {
		b := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfPositive("max-uploads", c.MaxUploads).
			AddTemplatableInt("retention-days", c.RetentionDays).
			AddTemplatableBool("skip-archive", c.SkipArchive).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "upload-artifact", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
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
