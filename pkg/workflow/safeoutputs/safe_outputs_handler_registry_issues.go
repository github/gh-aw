package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var createIssueHandler = staticSafeOutput[model.CreateIssuesConfig]{
	key: "create-issue", fieldName: "CreateIssues",
	field:       func(cfg *model.SafeOutputsConfig) **model.CreateIssuesConfig { return &cfg.CreateIssues },
	base:        (*model.CreateIssuesConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateIssuesConfig,
	beforeMax:   func(c *model.CreateIssuesConfig) error { return c.ArtifactSizeParseError },
	promptFile:  "safe_outputs_auto_create_issue.md",
	outputs:     map[string]string{"created_issue_number": "created_issue_number", "created_issue_url": "created_issue_url"},
	constraints: createIssueConstraints,
	repoTarget: func(c *model.CreateIssuesConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: fixedPermissions[model.CreateIssuesConfig](permissions.NewIssuesWrite, permission.PermissionIssues),
	build: func(cfg *model.SafeOutputsConfig, c *model.CreateIssuesConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfTrue("require_temporary_id", c.RequireTemporaryID).
			AddStringSlice("allowed_labels", c.AllowedLabels).
			AddStringSlice("allowed_fields", c.AllowedFields).
			AddIfTrue("allow_draft", cfg.AllowDraftIssueStatus).
			AddBoolPtr("draft", c.Draft).
			AddDefault("max_issue_artifacts", c.EffectiveMaxIssueArtifacts()).
			AddDefault("max_issue_artifact_size", c.EffectiveMaxIssueArtifactSize()).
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
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-issue", c.GitHubToken)).
			AddBoolPtr("normalize_closing_keywords", c.NormalizeClosingKeywords).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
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

var createIssueArtifactHandler = staticSafeOutput[model.CreateIssueArtifactConfig]{
	key: "create-issue-artifact", fieldName: "CreateIssueArtifact",
	field:       func(cfg *model.SafeOutputsConfig) **model.CreateIssueArtifactConfig { return &cfg.CreateIssueArtifact },
	base:        (*model.CreateIssueArtifactConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateIssueArtifactConfig,
	beforeMax:   func(c *model.CreateIssueArtifactConfig) error { return c.ArtifactSizeParseError },
	constraints: createIssueArtifactConstraints,
	repoTarget:  (*model.CreateIssueArtifactConfig).RepoTarget,
	permissions: fixedPermissions[model.CreateIssueArtifactConfig](permissions.NewIssuesWrite),
	build: func(_ *model.SafeOutputsConfig, c *model.CreateIssueArtifactConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("max_size", c.MaxSize).
			AddStringSlice("allowed_types", c.AllowedTypes).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-issue-artifact", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var closeIssueHandler = staticSafeOutput[model.CloseIssuesConfig]{
	key: "close-issue", fieldName: "CloseIssues",
	field:       func(cfg *model.SafeOutputsConfig) **model.CloseIssuesConfig { return &cfg.CloseIssues },
	base:        (*model.CloseIssuesConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCloseIssuesConfig,
	constraints: closeIssueConstraints,
	repoTarget:  (*model.CloseIssuesConfig).RepoTarget,
	permissions: fixedPermissions[model.CloseIssuesConfig](permissions.NewIssuesWrite, permission.PermissionIssues),
	build: func(_ *model.SafeOutputsConfig, c *model.CloseIssuesConfig) map[string]any {
		return NewHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "close-issue", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var updateIssueHandler = staticSafeOutput[model.UpdateIssuesConfig]{
	key: "update-issue", fieldName: "UpdateIssues",
	field:       func(cfg *model.SafeOutputsConfig) **model.UpdateIssuesConfig { return &cfg.UpdateIssues },
	base:        (*model.UpdateIssuesConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseUpdateIssuesConfig,
	beforeMax:   func(c *model.UpdateIssuesConfig) error { return c.ArtifactSizeParseError },
	constraints: updateIssueConstraints,
	repoTarget:  (*model.UpdateIssuesConfig).RepoTarget,
	permissions: func(c *model.UpdateIssuesConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(len(c.RequiredLabels) > 0 || c.RequiredTitlePrefix != "")
		}
		return permissions.NewIssuesWrite()
	},
	build: func(cfg *model.SafeOutputsConfig, c *model.UpdateIssuesConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("max_issue_artifacts", c.EffectiveMaxIssueArtifacts()).
			AddDefault("max_issue_artifact_size", c.EffectiveMaxIssueArtifactSize()).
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
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "update-issue", c.GitHubToken)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var linkSubIssueHandler = staticSafeOutput[model.LinkSubIssueConfig]{
	key: "link-sub-issue", fieldName: "LinkSubIssue",
	field:       func(cfg *model.SafeOutputsConfig) **model.LinkSubIssueConfig { return &cfg.LinkSubIssue },
	base:        (*model.LinkSubIssueConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseLinkSubIssueConfig,
	constraints: linkSubIssueConstraints,
	repoTarget:  (*model.LinkSubIssueConfig).RepoTarget,
	permissions: fixedPermissions[model.LinkSubIssueConfig](permissions.NewIssuesWrite, permission.PermissionIssues),
	build: func(_ *model.SafeOutputsConfig, c *model.LinkSubIssueConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("parent_required_labels", c.ParentRequiredLabels).
			AddIfNotEmpty("parent_title_prefix", c.ParentTitlePrefix).
			AddStringSlice("sub_required_labels", c.SubRequiredLabels).
			AddIfNotEmpty("sub_title_prefix", c.SubTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddTemplatableStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "link-sub-issue", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var setIssueStatusHandler = staticSafeOutput[model.SetIssueStatusConfig]{
	key: "set-issue-status", fieldName: "SetIssueStatus",
	field:       func(cfg *model.SafeOutputsConfig) **model.SetIssueStatusConfig { return &cfg.SetIssueStatus },
	base:        (*model.SetIssueStatusConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseSetIssueStatusConfig,
	constraints: setIssueStatusConstraints,
	repoTarget:  (*model.SetIssueStatusConfig).RepoTarget,
	permissions: fixedPermissions[model.SetIssueStatusConfig](permissions.NewIssuesWrite, permission.PermissionIssues),
	build: func(cfg *model.SafeOutputsConfig, c *model.SetIssueStatusConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfTrue("allow_draft", cfg.AllowDraftIssueStatus).
			AddDefault("allow_close", c.AllowClose).
			AddDefault("allow_reopen", c.AllowReopen).
			AddTemplatableString("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "set-issue-status", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		if c.Allowed != nil {
			builder.AddDefault("allowed", c.Allowed)
		}
		return builder.Build()
	},
}.descriptor()

var setIssueTypeHandler = staticSafeOutput[model.SetIssueTypeConfig]{
	key: "set-issue-type", fieldName: "SetIssueType",
	field:       func(cfg *model.SafeOutputsConfig) **model.SetIssueTypeConfig { return &cfg.SetIssueType },
	base:        (*model.SetIssueTypeConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseSetIssueTypeConfig,
	repoTarget:  (*model.SetIssueTypeConfig).RepoTarget,
	permissions: filteredPermissions(permissions.NewIssuesWrite, (*model.SetIssueTypeConfig).HasIssueFilters),
	build: func(_ *model.SafeOutputsConfig, c *model.SetIssueTypeConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "set-issue-type", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var setIssueFieldHandler = staticSafeOutput[model.SetIssueFieldConfig]{
	key: "set-issue-field", fieldName: "SetIssueField",
	field:       func(cfg *model.SafeOutputsConfig) **model.SetIssueFieldConfig { return &cfg.SetIssueField },
	base:        (*model.SetIssueFieldConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseSetIssueFieldConfig,
	constraints: setIssueFieldConstraints,
	repoTarget:  (*model.SetIssueFieldConfig).RepoTarget,
	permissions: filteredPermissions(permissions.NewIssuesWrite, (*model.SetIssueFieldConfig).HasIssueFilters),
	build: func(_ *model.SafeOutputsConfig, c *model.SetIssueFieldConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed_fields", c.AllowedFields).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "set-issue-field", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var addLabelsHandler = staticSafeOutput[model.AddLabelsConfig]{
	key: "add-labels", fieldName: "AddLabels",
	field:       func(cfg *model.SafeOutputsConfig) **model.AddLabelsConfig { return &cfg.AddLabels },
	base:        (*model.AddLabelsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAddLabelsConfig,
	constraints: addLabelsConstraints,
	repoTarget:  (*model.AddLabelsConfig).RepoTarget,
	permissions: func(c *model.AddLabelsConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(c.HasIssueFilters())
		}
		return buildAddLabelsPermissions(c)
	},
	build: func(_ *model.SafeOutputsConfig, c *model.AddLabelsConfig) map[string]any {
		return NewHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "add-labels", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var removeLabelsHandler = staticSafeOutput[model.RemoveLabelsConfig]{
	key: "remove-labels", fieldName: "RemoveLabels",
	field:       func(cfg *model.SafeOutputsConfig) **model.RemoveLabelsConfig { return &cfg.RemoveLabels },
	base:        (*model.RemoveLabelsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseRemoveLabelsConfig,
	constraints: removeLabelsConstraints,
	repoTarget:  (*model.RemoveLabelsConfig).RepoTarget,
	permissions: func(c *model.RemoveLabelsConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(c.HasIssueFilters())
		}
		return buildRemoveLabelsPermissions(c)
	},
	build: func(_ *model.SafeOutputsConfig, c *model.RemoveLabelsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "remove-labels", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var replaceLabelHandler = staticSafeOutput[model.ReplaceLabelConfig]{
	key: "replace-label", fieldName: "ReplaceLabel",
	field:           func(cfg *model.SafeOutputsConfig) **model.ReplaceLabelConfig { return &cfg.ReplaceLabel },
	base:            (*model.ReplaceLabelConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseReplaceLabelConfig,
	managerOptional: true,
	constraints:     replaceLabelConstraints,
	repoTarget:      (*model.ReplaceLabelConfig).RepoTarget,
	permissions:     fixedPermissions[model.ReplaceLabelConfig](permissions.NewIssuesWritePRWrite, permission.PermissionIssues),
	build: func(_ *model.SafeOutputsConfig, c *model.ReplaceLabelConfig) map[string]any {
		transitions := make([]map[string]string, 0, len(c.AllowedTransitions))
		for _, t := range c.AllowedTransitions {
			transitions = append(transitions, map[string]string{"from": t.From, "to": t.To})
		}
		return NewHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "replace-label", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var assignMilestoneHandler = staticSafeOutput[model.AssignMilestoneConfig]{
	key: "assign-milestone", fieldName: "AssignMilestone",
	field:           func(cfg *model.SafeOutputsConfig) **model.AssignMilestoneConfig { return &cfg.AssignMilestone },
	base:            (*model.AssignMilestoneConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseAssignMilestoneConfig,
	managerOptional: true,
	outputs:         map[string]string{"assign_milestone_milestone_assigned": "milestone_assigned"},
	constraints:     assignMilestoneConstraints,
	repoTarget:      (*model.AssignMilestoneConfig).RepoTarget,
	permissions:     fixedPermissions[model.AssignMilestoneConfig](permissions.NewIssuesWrite, permission.PermissionIssues),
	build: func(_ *model.SafeOutputsConfig, c *model.AssignMilestoneConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "assign-milestone", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			AddIfTrue("auto_create", c.AutoCreate).
			Build()
	},
}.descriptor()
