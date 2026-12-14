package workflow

var createPullRequestHandler = staticSafeOutput[CreatePullRequestsConfig]{
	key: "create-pull-request", fieldName: "CreatePullRequests", toolName: "create_pull_request",
	field:       func(cfg *SafeOutputsConfig) **CreatePullRequestsConfig { return &cfg.CreatePullRequests },
	base:        (*CreatePullRequestsConfig).safeOutputBase,
	parse:       (*Compiler).parseCreatePullRequestsConfig,
	promptFile:  safeOutputsCreatePRFile,
	outputs:     map[string]string{"created_pr_number": "created_pr_number", "created_pr_url": "created_pr_url"},
	constraints: createPullRequestConstraints,
	repoTarget: func(c *CreatePullRequestsConfig) *repoTargetConfig {
		return &repoTargetConfig{allowedRepos: c.AllowedRepos, targetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *CreatePullRequestsConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		permissions := NewPermissionsContentsWritePRWrite()
		if getFallbackAsIssue(c) || isCloseOlderPullRequestsEnabled(c) {
			permissions.Set(PermissionIssues, PermissionWrite)
		}
		if c.AllowWorkflows {
			permissions.Set(PermissionWorkflows, PermissionWrite)
		}
		return permissions
	},
	build: buildCreatePullRequestHandlerConfig,
}.descriptor()

var pushToPullRequestBranchHandler = staticSafeOutput[PushToPullRequestBranchConfig]{
	key: "push-to-pull-request-branch", fieldName: "PushToPullRequestBranch", toolName: "push_to_pull_request_branch",
	field:       func(cfg *SafeOutputsConfig) **PushToPullRequestBranchConfig { return &cfg.PushToPullRequestBranch },
	base:        (*PushToPullRequestBranchConfig).safeOutputBase,
	parse:       (*Compiler).parsePushToPullRequestBranchConfig,
	promptFile:  safeOutputsPushToBranchFile,
	outputs:     map[string]string{"push_commit_sha": "push_commit_sha", "push_commit_url": "push_commit_url"},
	constraints: pushToPullRequestBranchConstraints,
	repoTarget: func(c *PushToPullRequestBranchConfig) *repoTargetConfig {
		return &repoTargetConfig{allowedRepos: c.AllowedRepos, targetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *PushToPullRequestBranchConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		permissions := NewPermissions()
		if getPushFallbackAsPullRequest(c) {
			permissions.Merge(NewPermissionsContentsWritePRWrite())
		} else {
			permissions.Merge(NewPermissionsContentsWrite())
			permissions.Set(PermissionPullRequests, PermissionRead)
		}
		if c.AllowWorkflows {
			permissions.Set(PermissionWorkflows, PermissionWrite)
		}
		return permissions
	},
	build: func(cfg *SafeOutputsConfig, c *PushToPullRequestBranchConfig) map[string]any {
		maxPatchSize := 4096 // default 4096 KB
		if cfg.MaximumPatchSize > 0 {
			maxPatchSize = cfg.MaximumPatchSize
		}
		if c.MaxPatchSize > 0 {
			maxPatchSize = c.MaxPatchSize
		}
		protectedFilesPolicy := pushToPullRequestBranchProtectedFilesPolicy(c)
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("title_prefix", c.TitlePrefix).
			AddTemplatableString("required_author", c.RequiredAuthor).
			AddTemplatableStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("if_no_changes", c.IfNoChanges).
			AddIfTrue("ignore_missing_branch_failure", c.IgnoreMissingBranchFailure).
			AddIfNotEmpty("commit_title_suffix", c.CommitTitleSuffix).
			AddDefault("max_patch_size", maxPatchSize).
			AddIfTrue("allow_full_history_fetch", c.AllowFullHistoryFetch).
			AddIfTrue("allow_merged_base_baseline", c.AllowMergedBaseBaseline).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddIfNotEmpty("head-repo", c.HeadRepoSlug).
			AddIfNotEmpty("base_branch", c.BaseBranch).
			AddTemplatableStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "push-to-pull-request-branch", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			AddDefault("protected_files_policy", protectedFilesPolicy).
			AddStringSlice("protected_files", getAllManifestFiles()).
			AddStringSlice("protected_path_prefixes", getProtectedPathPrefixes()).
			AddDefault("protect_top_level_dot_folders", true).
			AddStringSlice("_protected_files_exclude", defaultProtectedFilesExclude(c.ProtectedFilesExclude)).
			AddStringSlice("allowed_files", c.AllowedFiles).
			AddStringSlice("excluded_files", c.ExcludedFiles).
			AddIfTrue("exclude_lock_yml", c.ExcludeLockYml).
			AddIfNotEmpty("patch_format", c.PatchFormat).
			AddBoolPtr("fallback_as_pull_request", c.FallbackAsPullRequest).
			AddBoolPtr("signed_commits", c.SignedCommits).
			AddBoolPtr("check_branch_protection", c.CheckBranchProtection).
			AddIfTrue("allow_workflows", c.AllowWorkflows)
		// Use app-minted token if head-github-app is configured; fall back to head-github-token.
		if c.HeadGitHubApp != nil {
			//nolint:gosec // G101: False positive - this is a GitHub Actions expression template, not a hardcoded credential
			builder.AddIfNotEmpty("head-github-token", "${{ steps.safe-outputs-head-app-token.outputs.token }}")
		} else {
			builder.AddIfNotEmpty("head-github-token", c.HeadGitHubToken)
		}
		return builder.Build()
	},
}.descriptor()

var updatePullRequestHandler = staticSafeOutput[UpdatePullRequestsConfig]{
	key: "update-pull-request", fieldName: "UpdatePullRequests", toolName: "update_pull_request",
	field:       func(cfg *SafeOutputsConfig) **UpdatePullRequestsConfig { return &cfg.UpdatePullRequests },
	base:        (*UpdatePullRequestsConfig).safeOutputBase,
	parse:       (*Compiler).parseUpdatePullRequestsConfig,
	constraints: updatePullRequestConstraints,
	repoTarget:  (*UpdatePullRequestsConfig).repoTarget,
	permissions: func(c *UpdatePullRequestsConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters() || c.RequiredAuthor != "")
		}
		if c.UpdateBranch != nil && *c.UpdateBranch {
			return NewPermissionsContentsWritePRWrite()
		}
		return NewPermissionsPRWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *UpdatePullRequestsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddBoolPtrOrDefault("allow_title", c.Title, true).
			AddBoolPtrOrDefault("allow_body", c.Body, true).
			AddBoolPtrOrDefault("update_branch", c.UpdateBranch, false).
			AddBoolPtrOrDefault("update_branch_stacks", c.UpdateBranchStacks, true).
			AddStringPtr("default_operation", c.Operation).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddTemplatableString("required_author", c.RequiredAuthor).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "update-pull-request", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var mergePullRequestHandler = staticSafeOutput[MergePullRequestConfig]{
	key: "merge-pull-request", fieldName: "MergePullRequest", toolName: "merge_pull_request",
	field: func(cfg *SafeOutputsConfig) **MergePullRequestConfig { return &cfg.MergePullRequest },
	base:  (*MergePullRequestConfig).safeOutputBase,
	parse: (*Compiler).parseMergePullRequestConfig,
	// Merge decisions are consumed by the runtime, not advertised to the agent.
	runtimeOnly: true,
	repoTarget:  (*MergePullRequestConfig).repoTarget,
	permissions: func(_ *MergePullRequestConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionPullRequests, PermissionContents, PermissionChecks, PermissionAdministration)
		}
		permissions := NewPermissionsContentsWritePRWrite()
		// Branch-policy check requirements are discovered at runtime.
		permissions.Set(PermissionChecks, PermissionRead)
		return permissions
	},
	build: func(_ *SafeOutputsConfig, c *MergePullRequestConfig) map[string]any {
		handler := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddDefault("protected_files_policy", "blocked").
			AddIfNotEmpty("protected_files_policy", c.ProtectedFilesPolicy).
			AddStringSlice("protected_files", getAllManifestFiles()).
			AddStringSlice("protected_path_prefixes", getProtectedPathPrefixes()).
			AddDefault("protect_top_level_dot_folders", true).
			AddStringSlice("_protected_files_exclude", defaultProtectedFilesExclude(c.ProtectedFilesExclude)).
			AddStringSlice("required_checks", c.RequiredChecks).
			AddStringSlice("required_approvers", c.RequiredApprovers).
			AddStringSlice("allowed_base_branches", c.AllowedBaseBranches).
			AddStringSlice("required_labels", c.RequiredLabels).AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddStringSlice("allowed_branches", c.AllowedBranches).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "merge-pull-request", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
		if isExpression(c.ProtectedFilesPolicy) {
			handler["protected_files_policy"] = newTemplatableJSONExpression(wrapExpressionWithToJSON(c.ProtectedFilesPolicy))
		}
		if len(c.RequiredCheckApps) > 0 {
			handler["required_check_apps"] = c.RequiredCheckApps
		}
		return handler
	},
}.descriptor()

var closePullRequestHandler = staticSafeOutput[ClosePullRequestsConfig]{
	key: "close-pull-request", fieldName: "ClosePullRequests", toolName: "close_pull_request",
	field:       func(cfg *SafeOutputsConfig) **ClosePullRequestsConfig { return &cfg.ClosePullRequests },
	base:        (*ClosePullRequestsConfig).safeOutputBase,
	parse:       (*Compiler).parseClosePullRequestsConfig,
	constraints: closePullRequestConstraints,
	repoTarget:  (*ClosePullRequestsConfig).repoTarget,
	permissions: func(_ *ClosePullRequestsConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionPullRequests)
		}
		return NewPermissionsPRWrite()
	},
	build: func(_ *SafeOutputsConfig, c *ClosePullRequestsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "close-pull-request", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var addReviewerHandler = staticSafeOutput[AddReviewerConfig]{
	key: "add-reviewer", fieldName: "AddReviewer", toolName: "add_reviewer",
	field:           func(cfg *SafeOutputsConfig) **AddReviewerConfig { return &cfg.AddReviewer },
	base:            (*AddReviewerConfig).safeOutputBase,
	parse:           (*Compiler).parseAddReviewerConfig,
	managerOptional: true,
	outputs:         map[string]string{"add_reviewer_reviewers_added": "reviewers_added"},
	constraints:     addReviewerConstraints,
	repoTarget:      (*AddReviewerConfig).repoTarget,
	permissions: func(c *AddReviewerConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsPRWrite()
	},
	build: func(_ *SafeOutputsConfig, c *AddReviewerConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.AllowedReviewers).
			AddStringSlice("allowed_team_reviewers", c.AllowedTeamReviewers).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "add-reviewer", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var dismissPullRequestReviewHandler = staticSafeOutput[DismissPullRequestReviewConfig]{
	key: "dismiss-pull-request-review", fieldName: "DismissPullRequestReview", toolName: "dismiss_pull_request_review",
	field:           func(cfg *SafeOutputsConfig) **DismissPullRequestReviewConfig { return &cfg.DismissPullRequestReview },
	base:            (*DismissPullRequestReviewConfig).safeOutputBase,
	parse:           (*Compiler).parseDismissPullRequestReviewConfig,
	aliases:         []string{"dismiss-review"},
	managerOptional: true,
	constraints:     dismissPullRequestReviewConstraints,
	repoTarget:      (*DismissPullRequestReviewConfig).repoTarget,
	permissions: func(c *DismissPullRequestReviewConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsPRWrite()
	},
	build: func(_ *SafeOutputsConfig, c *DismissPullRequestReviewConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "dismiss-pull-request-review", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var submitPullRequestReviewHandler = staticSafeOutput[SubmitPullRequestReviewConfig]{
	key: "submit-pull-request-review", fieldName: "SubmitPullRequestReview", toolName: "submit_pull_request_review",
	field:       func(cfg *SafeOutputsConfig) **SubmitPullRequestReviewConfig { return &cfg.SubmitPullRequestReview },
	base:        (*SubmitPullRequestReviewConfig).safeOutputBase,
	parse:       (*Compiler).parseSubmitPullRequestReviewConfig,
	constraints: submitPullRequestReviewConstraints,
	repoTarget:  (*SubmitPullRequestReviewConfig).repoTarget,
	permissions: func(c *SubmitPullRequestReviewConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters(), PermissionPullRequests)
		}
		return NewPermissionsPRWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *SubmitPullRequestReviewConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddStringSlice("allowed_events", c.AllowedEvents).
			AddIfTrue("supersede_older_reviews", c.SupersedeOlderReviews).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "submit-pull-request-review", c.GitHubToken)).
			AddStringPtr("footer", getEffectiveFooterString(c.Footer, cfg.Footer)).
			AddIfNotEmpty("commit_id", c.CommitId).
			AddIfTrue("require_fresh_snapshot", c.RequireFreshSnapshot).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var resolvePullRequestReviewThreadHandler = staticSafeOutput[ResolvePullRequestReviewThreadConfig]{
	key: "resolve-pull-request-review-thread", fieldName: "ResolvePullRequestReviewThread", toolName: "resolve_pull_request_review_thread",
	field: func(cfg *SafeOutputsConfig) **ResolvePullRequestReviewThreadConfig {
		return &cfg.ResolvePullRequestReviewThread
	},
	base:        (*ResolvePullRequestReviewThreadConfig).safeOutputBase,
	parse:       (*Compiler).parseResolvePullRequestReviewThreadConfig,
	constraints: resolvePullRequestReviewThreadConstraints,
	repoTarget:  (*ResolvePullRequestReviewThreadConfig).repoTarget,
	permissions: func(c *ResolvePullRequestReviewThreadConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters(), PermissionPullRequests)
		}
		return NewPermissionsPRWrite()
	},
	build: func(_ *SafeOutputsConfig, c *ResolvePullRequestReviewThreadConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "resolve-pull-request-review-thread", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createPullRequestReviewCommentHandler = staticSafeOutput[CreatePullRequestReviewCommentsConfig]{
	key: "create-pull-request-review-comment", fieldName: "CreatePullRequestReviewComments", toolName: "create_pull_request_review_comment",
	field: func(cfg *SafeOutputsConfig) **CreatePullRequestReviewCommentsConfig {
		return &cfg.CreatePullRequestReviewComments
	},
	base:        (*CreatePullRequestReviewCommentsConfig).safeOutputBase,
	parse:       (*Compiler).parsePullRequestReviewCommentsConfig,
	constraints: createPullRequestReviewCommentConstraints,
	repoTarget: func(c *CreatePullRequestReviewCommentsConfig) *repoTargetConfig {
		return &repoTargetConfig{allowedRepos: c.AllowedRepos, targetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *CreatePullRequestReviewCommentsConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters(), PermissionPullRequests)
		}
		return NewPermissionsPRWrite()
	},
	build: func(_ *SafeOutputsConfig, c *CreatePullRequestReviewCommentsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("side", c.Side).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("commit_id", c.CommitId).
			AddIfTrue("require_fresh_snapshot", c.RequireFreshSnapshot).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-pull-request-review-comment", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var replyToPullRequestReviewCommentHandler = staticSafeOutput[ReplyToPullRequestReviewCommentConfig]{
	key: "reply-to-pull-request-review-comment", fieldName: "ReplyToPullRequestReviewComment", toolName: "reply_to_pull_request_review_comment",
	field: func(cfg *SafeOutputsConfig) **ReplyToPullRequestReviewCommentConfig {
		return &cfg.ReplyToPullRequestReviewComment
	},
	base:        (*ReplyToPullRequestReviewCommentConfig).safeOutputBase,
	parse:       (*Compiler).parseReplyToPullRequestReviewCommentConfig,
	constraints: replyToPullRequestReviewCommentConstraints,
	repoTarget:  (*ReplyToPullRequestReviewCommentConfig).repoTarget,
	permissions: func(c *ReplyToPullRequestReviewCommentConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsPRWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *ReplyToPullRequestReviewCommentConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "reply-to-pull-request-review-comment", c.GitHubToken)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

func buildCreatePullRequestHandlerConfig(cfg *SafeOutputsConfig, c *CreatePullRequestsConfig) map[string]any {
	builder := newCreatePullRequestHandlerConfigBuilder(cfg, c)
	if c.Review != nil {
		builder.AddDefault("review", newHandlerConfigBuilder().
			AddTemplatableString("github-token", resolveHandlerGitHubTokenWithStepID(c.Review.GitHubApp, "create-pull-request-review-app-token", c.Review.GitHubToken)).
			Build())
	}
	builder.AddIfTrue("allow_full_history_fetch", c.AllowFullHistoryFetch)
	// Stacked pull requests are enabled by default; only emit the flag when disabled
	// (e.g. GitHub Enterprise Server instances without stacked pull request support).
	if !isStackedPullRequestsEnabled(c) {
		builder.AddDefault("stacked", false)
	}
	// Use app-minted token if head-github-app is configured; fall back to head-github-token.
	if c.HeadGitHubApp != nil {
		//nolint:gosec // G101: False positive - this is a GitHub Actions expression template, not a hardcoded credential
		builder.AddIfNotEmpty("head-github-token", "${{ steps.safe-outputs-head-app-token.outputs.token }}")
	} else {
		builder.AddIfNotEmpty("head-github-token", c.HeadGitHubToken)
	}
	return builder.Build()
}

func newCreatePullRequestHandlerConfigBuilder(cfg *SafeOutputsConfig, c *CreatePullRequestsConfig) *handlerConfigBuilder {
	maxPatchSize := createPullRequestMaxPatchSize(cfg, c)
	maxPatchFiles := createPullRequestMaxPatchFiles(cfg, c)
	protectedFilesPolicy := createPullRequestProtectedFilesPolicy(c)
	return newHandlerConfigBuilder().
		AddTemplatableInt("max", c.Max).
		AddIfTrue("require_temporary_id", c.RequireTemporaryID).
		AddIfNotEmpty("branch_prefix", c.BranchPrefix).
		AddIfNotEmpty("title_prefix", c.TitlePrefix).
		AddIfNotEmpty("body_footer", c.BodyFooter).
		AddTemplatableStringSlice("labels", c.Labels).
		AddStringSlice("fallback_labels", c.FallbackLabels).
		AddTemplatableStringSlice("reviewers", c.Reviewers).
		AddTemplatableStringSlice("team_reviewers", c.TeamReviewers).
		AddTemplatableStringSlice("assignees", c.Assignees).
		AddTemplatableBool("draft", c.Draft).
		AddIfNotEmpty("if_no_changes", c.IfNoChanges).
		AddTemplatableBool("allow_empty", c.AllowEmpty).
		AddTemplatableBool("auto_merge", c.AutoMerge).
		AddIfPositive("expires", c.Expires).
		AddIfNotEmpty("target-repo", c.TargetRepoSlug).
		AddIfNotEmpty("head-repo", c.HeadRepoSlug).
		AddTemplatableStringSlice("allowed_repos", c.AllowedRepos).
		AddTemplatableStringSlice("allowed_base_branches", c.AllowedBaseBranches).
		AddTemplatableStringSlice("allowed_branches", c.AllowedBranches).
		AddDefault("max_patch_size", maxPatchSize).
		AddDefault("max_patch_files", maxPatchFiles).
		AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-pull-request", c.GitHubToken)).
		AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
		AddBoolPtr("normalize_closing_keywords", c.NormalizeClosingKeywords).
		AddBoolPtr("fallback_as_issue", c.FallbackAsIssue).
		AddTemplatableBool("auto_close_issue", c.AutoCloseIssue).
		AddIfNotEmpty("base_branch", c.BaseBranch).
		AddDefault("protected_files_policy", protectedFilesPolicy).
		AddStringSlice("protected_files", getAllManifestFiles()).
		AddStringSlice("protected_path_prefixes", getProtectedPathPrefixes()).
		AddDefault("protect_top_level_dot_folders", true).
		AddStringSlice("_protected_files_exclude", defaultProtectedFilesExclude(c.ProtectedFilesExclude)).
		AddStringSlice("allowed_files", c.AllowedFiles).
		AddStringSlice("excluded_files", c.ExcludedFiles).
		AddIfTrue("exclude_lock_yml", c.ExcludeLockYml).
		AddIfTrue("preserve_branch_name", c.PreserveBranchName).
		AddIfTrue("recreate_ref", c.RecreateRef).
		AddIfNotEmpty("patch_format", c.PatchFormat).
		AddIfNotEmpty("initial_commit", c.InitialCommit).
		AddBoolPtr("signed_commits", c.SignedCommits).
		// entity-specific env key name per shared CloseOlderConfig field (see the create_issue handler in safe_outputs_handler_registry_issues.go)
		AddTemplatableBool("close_older_pull_requests", c.Enabled).
		AddIfNotEmpty("close_older_key", c.Key).
		AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
}

func normaliseProtectedFilesPolicy(policy string) string {
	switch policy {
	case "request_review", "request-review":
		return "request-review"
	case "fallback_to_issue", "fallback-to-issue":
		return "fallback-to-issue"
	default:
		return policy
	}
}

func defaultProtectedFilesExclude(excludes []string) []string {
	seen := make(map[string]struct{}, len(excludes)+1)
	result := make([]string, 0, len(excludes)+1)
	for _, file := range append([]string{"CHANGELOG.md"}, excludes...) {
		if file == "" {
			continue
		}
		if _, exists := seen[file]; exists {
			continue
		}
		seen[file] = struct{}{}
		result = append(result, file)
	}
	return result
}

func createPullRequestProtectedFilesPolicy(c *CreatePullRequestsConfig) string {
	if c == nil || c.ManifestFilesPolicy == nil {
		return "request-review"
	}
	return normaliseProtectedFilesPolicy(*c.ManifestFilesPolicy)
}

func pushToPullRequestBranchProtectedFilesPolicy(c *PushToPullRequestBranchConfig) string {
	if c == nil || c.ManifestFilesPolicy == nil {
		return "request-review"
	}
	return normaliseProtectedFilesPolicy(*c.ManifestFilesPolicy)
}

func createPullRequestMaxPatchSize(cfg *SafeOutputsConfig, c *CreatePullRequestsConfig) int {
	maxPatchSize := 4096 // default 4096 KB
	if cfg.MaximumPatchSize > 0 {
		maxPatchSize = cfg.MaximumPatchSize
	}
	if c.MaxPatchSize > 0 {
		maxPatchSize = c.MaxPatchSize
	}
	return maxPatchSize
}

func createPullRequestMaxPatchFiles(cfg *SafeOutputsConfig, c *CreatePullRequestsConfig) int {
	maxPatchFiles := 100 // default 100 unique files
	if cfg.MaximumPatchFiles > 0 {
		maxPatchFiles = cfg.MaximumPatchFiles
	}
	if c.MaxPatchFiles > 0 {
		maxPatchFiles = c.MaxPatchFiles
	}
	return maxPatchFiles
}
