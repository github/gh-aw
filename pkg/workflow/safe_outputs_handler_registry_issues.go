package workflow

var createIssueHandler = staticSafeOutput[CreateIssuesConfig]{
	key: "create-issue", fieldName: "CreateIssues", toolName: "create_issue",
	field:       func(cfg *SafeOutputsConfig) **CreateIssuesConfig { return &cfg.CreateIssues },
	base:        (*CreateIssuesConfig).safeOutputBase,
	parse:       (*Compiler).parseCreateIssuesConfig,
	beforeMax:   func(c *CreateIssuesConfig) error { return c.artifactSizeParseError },
	promptFile:  safeOutputsAutoCreateIssueFile,
	outputs:     map[string]string{"created_issue_number": "created_issue_number", "created_issue_url": "created_issue_url"},
	constraints: createIssueConstraints,
	repoTarget: func(c *CreateIssuesConfig) *repoTargetConfig {
		return &repoTargetConfig{allowedRepos: c.AllowedRepos, targetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(_ *CreateIssuesConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionIssues)
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *CreateIssuesConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfTrue("require_temporary_id", c.RequireTemporaryID).
			AddStringSlice("allowed_labels", c.AllowedLabels).
			AddStringSlice("allowed_fields", c.AllowedFields).
			AddDefault("max_issue_artifacts", c.maxIssueArtifacts()).
			AddDefault("max_issue_artifact_size", c.maxIssueArtifactSize()).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfPositive("expires", c.Expires).
			AddStringSlice("labels", c.Labels).
			AddIfNotEmpty("title_prefix", c.TitlePrefix).
			AddIfNotEmpty("body_footer", c.BodyFooter).
			AddStringSlice("assignees", c.Assignees).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddTemplatableBool("group", c.Group).
			// Shared CloseOlderConfig.Enabled is remapped here to this handler's
			// entity-specific env key name; the other create-* handlers below map the
			// same shared field to their own entity-specific keys.
			AddTemplatableBool("close_older_issues", c.Enabled).
			AddIfNotEmpty("close_older_key", c.Key).
			AddTemplatableBool("group_by_day", c.GroupByDay).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-issue", c.GitHubToken)).
			AddBoolPtr("normalize_closing_keywords", c.NormalizeClosingKeywords).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			AddTemplatableBoolOrInt("deduplicate_by_title", c.DeduplicateByTitle).
			AddStringSlice("deduplicate_by_labels", c.DeduplicateByLabels)
		if c.PlanningStatus != nil {
			builder.AddDefault("planning_status", c.PlanningStatus)
		}
		if c.AllowedStatuses != nil {
			builder.AddDefault("allowed_statuses", c.AllowedStatuses)
		}
		return builder.Build()
	},
}.descriptor()

var createIssueArtifactHandler = staticSafeOutput[CreateIssueArtifactConfig]{
	key: "create-issue-artifact", fieldName: "CreateIssueArtifact", toolName: "create_issue_artifact",
	field:       func(cfg *SafeOutputsConfig) **CreateIssueArtifactConfig { return &cfg.CreateIssueArtifact },
	base:        (*CreateIssueArtifactConfig).safeOutputBase,
	parse:       (*Compiler).parseCreateIssueArtifactConfig,
	beforeMax:   func(c *CreateIssueArtifactConfig) error { return c.artifactSizeParseError },
	constraints: createIssueArtifactConstraints,
	repoTarget:  (*CreateIssueArtifactConfig).repoTarget,
	permissions: func(_ *CreateIssueArtifactConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *CreateIssueArtifactConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("max_size", c.MaxSize).
			AddStringSlice("allowed_types", c.AllowedTypes).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-issue-artifact", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var closeIssueHandler = staticSafeOutput[CloseIssuesConfig]{
	key: "close-issue", fieldName: "CloseIssues", toolName: "close_issue",
	field:       func(cfg *SafeOutputsConfig) **CloseIssuesConfig { return &cfg.CloseIssues },
	base:        (*CloseIssuesConfig).safeOutputBase,
	parse:       (*Compiler).parseCloseIssuesConfig,
	constraints: closeIssueConstraints,
	repoTarget:  (*CloseIssuesConfig).repoTarget,
	permissions: func(_ *CloseIssuesConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionIssues)
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *CloseIssuesConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("state_reason", c.StateReason).
			AddStringSlice("allowed_state_reason", c.AllowedStateReason).
			AddBoolPtr("allow_body", c.AllowBody).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "close-issue", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var updateIssueHandler = staticSafeOutput[UpdateIssuesConfig]{
	key: "update-issue", fieldName: "UpdateIssues", toolName: "update_issue",
	field:       func(cfg *SafeOutputsConfig) **UpdateIssuesConfig { return &cfg.UpdateIssues },
	base:        (*UpdateIssuesConfig).safeOutputBase,
	parse:       (*Compiler).parseUpdateIssuesConfig,
	beforeMax:   func(c *UpdateIssuesConfig) error { return c.artifactSizeParseError },
	constraints: updateIssueConstraints,
	repoTarget:  (*UpdateIssuesConfig).repoTarget,
	permissions: func(c *UpdateIssuesConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(len(c.RequiredLabels) > 0 || c.RequiredTitlePrefix != "")
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *UpdateIssuesConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("max_issue_artifacts", c.maxIssueArtifacts()).
			AddDefault("max_issue_artifact_size", c.maxIssueArtifactSize()).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("title_prefix", c.TitlePrefix).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix)
		// Boolean pointer fields indicate which fields can be updated
		if c.Status != nil {
			builder.AddDefault("allow_status", true)
		}
		if c.Title != nil {
			builder.AddDefault("allow_title", true)
		}
		// Body uses boolean value mode - add the actual boolean value
		builder.AddBoolPtrOrDefault("allow_body", c.Body, true)
		return builder.
			AddStringPtr("default_operation", c.Operation).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "update-issue", c.GitHubToken)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var linkSubIssueHandler = staticSafeOutput[LinkSubIssueConfig]{
	key: "link-sub-issue", fieldName: "LinkSubIssue", toolName: "link_sub_issue",
	field:       func(cfg *SafeOutputsConfig) **LinkSubIssueConfig { return &cfg.LinkSubIssue },
	base:        (*LinkSubIssueConfig).safeOutputBase,
	parse:       (*Compiler).parseLinkSubIssueConfig,
	constraints: linkSubIssueConstraints,
	repoTarget:  (*LinkSubIssueConfig).repoTarget,
	permissions: func(_ *LinkSubIssueConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionIssues)
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *LinkSubIssueConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("parent_required_labels", c.ParentRequiredLabels).
			AddIfNotEmpty("parent_title_prefix", c.ParentTitlePrefix).
			AddStringSlice("sub_required_labels", c.SubRequiredLabels).
			AddIfNotEmpty("sub_title_prefix", c.SubTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddTemplatableStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "link-sub-issue", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var setIssueStatusHandler = staticSafeOutput[SetIssueStatusConfig]{
	key: "set-issue-status", fieldName: "SetIssueStatus", toolName: "set_issue_status",
	field:       func(cfg *SafeOutputsConfig) **SetIssueStatusConfig { return &cfg.SetIssueStatus },
	base:        (*SetIssueStatusConfig).safeOutputBase,
	parse:       (*Compiler).parseSetIssueStatusConfig,
	constraints: setIssueStatusConstraints,
	repoTarget:  (*SetIssueStatusConfig).repoTarget,
	permissions: func(_ *SetIssueStatusConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionIssues)
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *SetIssueStatusConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("allow_close", c.AllowClose).
			AddDefault("allow_reopen", c.AllowReopen).
			AddTemplatableString("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "set-issue-status", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
		if c.Allowed != nil {
			builder.AddDefault("allowed", c.Allowed)
		}
		return builder.Build()
	},
}.descriptor()

var setIssueTypeHandler = staticSafeOutput[SetIssueTypeConfig]{
	key: "set-issue-type", fieldName: "SetIssueType", toolName: "set_issue_type",
	field:      func(cfg *SafeOutputsConfig) **SetIssueTypeConfig { return &cfg.SetIssueType },
	base:       (*SetIssueTypeConfig).safeOutputBase,
	parse:      (*Compiler).parseSetIssueTypeConfig,
	repoTarget: (*SetIssueTypeConfig).repoTarget,
	permissions: func(c *SetIssueTypeConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *SetIssueTypeConfig) map[string]any {
		config := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "set-issue-type", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
		// If config is empty, it means set_issue_type was explicitly configured with no options
		// (null config), which means "allow any type". Return non-nil empty map to
		// indicate the handler is enabled.
		if len(config) == 0 {
			return make(map[string]any)
		}
		return config
	},
}.descriptor()

var setIssueFieldHandler = staticSafeOutput[SetIssueFieldConfig]{
	key: "set-issue-field", fieldName: "SetIssueField", toolName: "set_issue_field",
	field:       func(cfg *SafeOutputsConfig) **SetIssueFieldConfig { return &cfg.SetIssueField },
	base:        (*SetIssueFieldConfig).safeOutputBase,
	parse:       (*Compiler).parseSetIssueFieldConfig,
	constraints: setIssueFieldConstraints,
	repoTarget:  (*SetIssueFieldConfig).repoTarget,
	permissions: func(c *SetIssueFieldConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *SetIssueFieldConfig) map[string]any {
		config := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed_fields", c.AllowedFields).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "set-issue-field", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
		if len(config) == 0 {
			return make(map[string]any)
		}
		return config
	},
}.descriptor()

var addLabelsHandler = staticSafeOutput[AddLabelsConfig]{
	key: "add-labels", fieldName: "AddLabels", toolName: "add_labels",
	field:       func(cfg *SafeOutputsConfig) **AddLabelsConfig { return &cfg.AddLabels },
	base:        (*AddLabelsConfig).safeOutputBase,
	parse:       (*Compiler).parseAddLabelsConfig,
	constraints: addLabelsConstraints,
	repoTarget:  (*AddLabelsConfig).repoTarget,
	permissions: func(c *AddLabelsConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return buildAddLabelsPermissions(c)
	},
	build: func(_ *SafeOutputsConfig, c *AddLabelsConfig) map[string]any {
		config := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddTemplatableInt("max_labels", c.MaxLabels).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddBoolPtr("create_if_missing", c.CreateIfMissing).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "add-labels", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
		// If config is empty, it means add_labels was explicitly configured with no options
		// (null config), which means "allow any labels". Return non-nil empty map to
		// indicate the handler is enabled.
		if len(config) == 0 {
			// Return empty map so handler is included in config
			return make(map[string]any)
		}
		return config
	},
}.descriptor()

var removeLabelsHandler = staticSafeOutput[RemoveLabelsConfig]{
	key: "remove-labels", fieldName: "RemoveLabels", toolName: "remove_labels",
	field:       func(cfg *SafeOutputsConfig) **RemoveLabelsConfig { return &cfg.RemoveLabels },
	base:        (*RemoveLabelsConfig).safeOutputBase,
	parse:       (*Compiler).parseRemoveLabelsConfig,
	constraints: removeLabelsConstraints,
	repoTarget:  (*RemoveLabelsConfig).repoTarget,
	permissions: func(c *RemoveLabelsConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return buildRemoveLabelsPermissions(c)
	},
	build: func(_ *SafeOutputsConfig, c *RemoveLabelsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "remove-labels", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var replaceLabelHandler = staticSafeOutput[ReplaceLabelConfig]{
	key: "replace-label", fieldName: "ReplaceLabel", toolName: "replace_label",
	field:           func(cfg *SafeOutputsConfig) **ReplaceLabelConfig { return &cfg.ReplaceLabel },
	base:            (*ReplaceLabelConfig).safeOutputBase,
	parse:           (*Compiler).parseReplaceLabelConfig,
	managerOptional: true,
	constraints:     replaceLabelConstraints,
	repoTarget:      (*ReplaceLabelConfig).repoTarget,
	permissions: func(_ *ReplaceLabelConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionIssues)
		}
		return NewPermissionsIssuesWritePRWrite()
	},
	build: func(_ *SafeOutputsConfig, c *ReplaceLabelConfig) map[string]any {
		transitions := make([]map[string]string, 0, len(c.AllowedTransitions))
		for _, t := range c.AllowedTransitions {
			transitions = append(transitions, map[string]string{"from": t.From, "to": t.To})
		}
		config := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed_add", c.AllowedAdd).
			AddStringSlice("allowed_remove", c.AllowedRemove).
			AddStringSlice("blocked", c.Blocked).
			AddMapSlice("allowed_transitions", transitions).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "replace-label", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
		// If config is empty, it means replace_label was explicitly configured with no options
		// (null config), which means "allow any labels". Return non-nil empty map to
		// indicate the handler is enabled.
		if len(config) == 0 {
			return make(map[string]any)
		}
		return config
	},
}.descriptor()

var assignMilestoneHandler = staticSafeOutput[AssignMilestoneConfig]{
	key: "assign-milestone", fieldName: "AssignMilestone", toolName: "assign_milestone",
	field:           func(cfg *SafeOutputsConfig) **AssignMilestoneConfig { return &cfg.AssignMilestone },
	base:            (*AssignMilestoneConfig).safeOutputBase,
	parse:           (*Compiler).parseAssignMilestoneConfig,
	managerOptional: true,
	outputs:         map[string]string{"assign_milestone_milestone_assigned": "milestone_assigned"},
	constraints:     assignMilestoneConstraints,
	repoTarget:      (*AssignMilestoneConfig).repoTarget,
	permissions: func(_ *AssignMilestoneConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionIssues)
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *AssignMilestoneConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "assign-milestone", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			AddIfTrue("auto_create", c.AutoCreate).
			Build()
	},
}.descriptor()
