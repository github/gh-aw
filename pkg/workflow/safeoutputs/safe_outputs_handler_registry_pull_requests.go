package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func buildCreatePullRequestArtifactPolicyConfig(c *model.CreatePullRequestArtifactConfig) map[string]any {
	if c == nil {
		c = defaultCreatePullRequestArtifactConfig()
	}
	return NewHandlerConfigBuilder().
		AddDefault("max_size", c.MaxSize).
		AddDefault("max_attachments", c.MaxAttachments).
		AddDefault("max_attachments_size", c.MaxAttachmentsSize).
		AddStringSlice("allowed_extensions", c.AllowedExtensions).
		AddStringSlice("allowed_types", c.AllowedTypes).
		Build()
}

var createPullRequestArtifactHandler = staticSafeOutput[model.CreatePullRequestArtifactConfig]{
	key: "create-pull-request-artifact", fieldName: "CreatePullRequestArtifact",
	field: func(cfg *model.SafeOutputsConfig) **model.CreatePullRequestArtifactConfig {
		return &cfg.CreatePullRequestArtifact
	},
	base:        (*model.CreatePullRequestArtifactConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreatePullRequestArtifactConfig,
	beforeMax:   func(c *model.CreatePullRequestArtifactConfig) error { return c.ArtifactSizeParseError },
	constraints: createPullRequestArtifactConstraints,
	permissions: fixedPermissions[model.CreatePullRequestArtifactConfig](tokenperms.NewPRWrite),
	build: func(_ *model.SafeOutputsConfig, c *model.CreatePullRequestArtifactConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("max_size", c.MaxSize).
			AddDefault("max_attachments", c.MaxAttachments).
			AddDefault("max_attachments_size", c.MaxAttachmentsSize).
			AddStringSlice("allowed_extensions", c.AllowedExtensions).
			AddStringSlice("allowed_types", c.AllowedTypes).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-pull-request-artifact", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createPullRequestHandler = staticSafeOutput[model.CreatePullRequestsConfig]{
	key: "create-pull-request", fieldName: "CreatePullRequests",
	exclusions:  func(c *model.CreatePullRequestsConfig) *[]string { return &c.ProtectedFilesExclude },
	field:       func(cfg *model.SafeOutputsConfig) **model.CreatePullRequestsConfig { return &cfg.CreatePullRequests },
	base:        (*model.CreatePullRequestsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreatePullRequestsConfig,
	promptFile:  "safe_outputs_create_pull_request.md",
	outputs:     map[string]string{"created_pr_number": "created_pr_number", "created_pr_url": "created_pr_url"},
	constraints: createPullRequestConstraints,
	repoTarget: func(c *model.CreatePullRequestsConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *model.CreatePullRequestsConfig, staged bool) *permission.Permissions {
		if staged {
			return nil
		}
		permissions := tokenperms.NewContentsWritePRWrite()
		if getFallbackAsIssue(c) || isCloseOlderPullRequestsEnabled(c) {
			permissions.Set(permission.PermissionIssues, permission.PermissionWrite)
		}
		if c.AllowWorkflows {
			permissions.Set(permission.PermissionWorkflows, permission.PermissionWrite)
		}
		return permissions
	},
	build: buildCreatePullRequestHandlerConfig,
}.descriptor()

var pushToPullRequestBranchHandler = staticSafeOutput[model.PushToPullRequestBranchConfig]{
	key: "push-to-pull-request-branch", fieldName: "PushToPullRequestBranch",
	exclusions: func(c *model.PushToPullRequestBranchConfig) *[]string { return &c.ProtectedFilesExclude },
	field: func(cfg *model.SafeOutputsConfig) **model.PushToPullRequestBranchConfig {
		return &cfg.PushToPullRequestBranch
	},
	base:        (*model.PushToPullRequestBranchConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parsePushToPullRequestBranchConfig,
	promptFile:  "safe_outputs_push_to_pr_branch.md",
	outputs:     map[string]string{"push_commit_sha": "push_commit_sha", "push_commit_url": "push_commit_url"},
	constraints: pushToPullRequestBranchConstraints,
	repoTarget: func(c *model.PushToPullRequestBranchConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *model.PushToPullRequestBranchConfig, staged bool) *permission.Permissions {
		if staged {
			return nil
		}
		permissions := tokenperms.New()
		if GetPushFallbackAsPullRequest(c) {
			permissions.Merge(tokenperms.NewContentsWritePRWrite())
		} else {
			permissions.Merge(tokenperms.NewContentsWrite())
			permissions.Set(permission.PermissionPullRequests, permission.PermissionRead)
		}
		if c.AllowWorkflows {
			permissions.Set(permission.PermissionWorkflows, permission.PermissionWrite)
		}
		return permissions
	},
	build: func(cfg *model.SafeOutputsConfig, c *model.PushToPullRequestBranchConfig) map[string]any {
		maxPatchSize := 4096 // default 4096 KB
		if cfg.MaximumPatchSize > 0 {
			maxPatchSize = cfg.MaximumPatchSize
		}
		if c.MaxPatchSize > 0 {
			maxPatchSize = c.MaxPatchSize
		}
		protectedFilesPolicy := pushToPullRequestBranchProtectedFilesPolicy(c)
		builder := NewHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "push-to-pull-request-branch", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			AddDefault("protected_files_policy", protectedFilesPolicy).
			AddDefault("protected_files", []string(nil)).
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

var updatePullRequestHandler = staticSafeOutput[model.UpdatePullRequestsConfig]{
	key: "update-pull-request", fieldName: "UpdatePullRequests",
	field:       func(cfg *model.SafeOutputsConfig) **model.UpdatePullRequestsConfig { return &cfg.UpdatePullRequests },
	base:        (*model.UpdatePullRequestsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseUpdatePullRequestsConfig,
	constraints: updatePullRequestConstraints,
	repoTarget:  (*model.UpdatePullRequestsConfig).RepoTarget,
	permissions: func(c *model.UpdatePullRequestsConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(c.HasIssueFilters() || c.RequiredAuthor != "")
		}
		if c.UpdateBranch != nil && *c.UpdateBranch {
			return tokenperms.NewContentsWritePRWrite()
		}
		return tokenperms.NewPRWrite()
	},
	build: func(cfg *model.SafeOutputsConfig, c *model.UpdatePullRequestsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddBoolPtrOrDefault("allow_title", c.Title, true).
			AddBoolPtrOrDefault("allow_body", c.Body, true).
			AddBoolPtrOrDefault("update_branch", c.UpdateBranch, false).
			AddBoolPtrOrDefault("update_branch_stacks", c.UpdateBranchStacks, true).
			AddStringPtr("default_operation", c.Operation).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddTemplatableString("required_author", c.RequiredAuthor).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "update-pull-request", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var mergePullRequestHandler = staticSafeOutput[model.MergePullRequestConfig]{
	key: "merge-pull-request", fieldName: "MergePullRequest",
	exclusions: func(c *model.MergePullRequestConfig) *[]string { return &c.ProtectedFilesExclude },
	field:      func(cfg *model.SafeOutputsConfig) **model.MergePullRequestConfig { return &cfg.MergePullRequest },
	base:       (*model.MergePullRequestConfig).SafeOutputBase,
	parse:      (*safeOutputDecoder).parseMergePullRequestConfig,
	// Merge decisions are consumed by the runtime, not advertised to the agent.
	runtimeOnly: true,
	repoTarget:  (*model.MergePullRequestConfig).RepoTarget,
	permissions: func(_ *model.MergePullRequestConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedReads(permission.PermissionPullRequests, permission.PermissionContents, permission.PermissionChecks, permission.PermissionAdministration)
		}
		permissions := tokenperms.NewContentsWritePRWrite()
		// Branch-policy check requirements are discovered at runtime.
		permissions.Set(permission.PermissionChecks, permission.PermissionRead)
		return permissions
	},
	build: func(_ *model.SafeOutputsConfig, c *model.MergePullRequestConfig) map[string]any {
		handler := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddDefault("protected_files_policy", "blocked").
			AddIfNotEmpty("protected_files_policy", c.ProtectedFilesPolicy).
			AddDefault("protected_files", []string(nil)).
			AddDefault("protect_top_level_dot_folders", true).
			AddStringSlice("_protected_files_exclude", defaultProtectedFilesExclude(c.ProtectedFilesExclude)).
			AddStringSlice("required_checks", c.RequiredChecks).
			AddStringSlice("required_approvers", c.RequiredApprovers).
			AddStringSlice("allowed_base_branches", c.AllowedBaseBranches).
			AddStringSlice("required_labels", c.RequiredLabels).AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddStringSlice("allowed_branches", c.AllowedBranches).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "merge-pull-request", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
		if conditions.IsExpression(c.ProtectedFilesPolicy) {
			handler["protected_files_policy"] = newTemplatableJSONExpression(WrapExpressionWithToJSON(c.ProtectedFilesPolicy))
		}
		if len(c.RequiredCheckApps) > 0 {
			handler["required_check_apps"] = c.RequiredCheckApps
		}
		return handler
	},
}.descriptor()

var closePullRequestHandler = staticSafeOutput[model.ClosePullRequestsConfig]{
	key: "close-pull-request", fieldName: "ClosePullRequests",
	field:       func(cfg *model.SafeOutputsConfig) **model.ClosePullRequestsConfig { return &cfg.ClosePullRequests },
	base:        (*model.ClosePullRequestsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseClosePullRequestsConfig,
	constraints: closePullRequestConstraints,
	repoTarget:  (*model.ClosePullRequestsConfig).RepoTarget,
	permissions: fixedPermissions[model.ClosePullRequestsConfig](tokenperms.NewPRWrite, permission.PermissionPullRequests),
	build: func(_ *model.SafeOutputsConfig, c *model.ClosePullRequestsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "close-pull-request", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var addReviewerHandler = staticSafeOutput[model.AddReviewerConfig]{
	key: "add-reviewer", fieldName: "AddReviewer",
	field:           func(cfg *model.SafeOutputsConfig) **model.AddReviewerConfig { return &cfg.AddReviewer },
	base:            (*model.AddReviewerConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseAddReviewerConfig,
	managerOptional: true,
	outputs:         map[string]string{"add_reviewer_reviewers_added": "reviewers_added"},
	constraints:     addReviewerConstraints,
	repoTarget:      (*model.AddReviewerConfig).RepoTarget,
	permissions:     filteredPermissions(tokenperms.NewPRWrite, (*model.AddReviewerConfig).HasIssueFilters),
	build: func(_ *model.SafeOutputsConfig, c *model.AddReviewerConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.AllowedReviewers).
			AddStringSlice("allowed_team_reviewers", c.AllowedTeamReviewers).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "add-reviewer", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var dismissPullRequestReviewHandler = staticSafeOutput[model.DismissPullRequestReviewConfig]{
	key: "dismiss-pull-request-review", fieldName: "DismissPullRequestReview",
	field: func(cfg *model.SafeOutputsConfig) **model.DismissPullRequestReviewConfig {
		return &cfg.DismissPullRequestReview
	},
	base:            (*model.DismissPullRequestReviewConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseDismissPullRequestReviewConfig,
	aliases:         []string{"dismiss-review"},
	managerOptional: true,
	constraints:     dismissPullRequestReviewConstraints,
	repoTarget:      (*model.DismissPullRequestReviewConfig).RepoTarget,
	permissions:     filteredPermissions(tokenperms.NewPRWrite, (*model.DismissPullRequestReviewConfig).HasIssueFilters),
	build: func(_ *model.SafeOutputsConfig, c *model.DismissPullRequestReviewConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "dismiss-pull-request-review", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var submitPullRequestReviewHandler = staticSafeOutput[model.SubmitPullRequestReviewConfig]{
	key: "submit-pull-request-review", fieldName: "SubmitPullRequestReview",
	field: func(cfg *model.SafeOutputsConfig) **model.SubmitPullRequestReviewConfig {
		return &cfg.SubmitPullRequestReview
	},
	base:        (*model.SubmitPullRequestReviewConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseSubmitPullRequestReviewConfig,
	constraints: submitPullRequestReviewConstraints,
	repoTarget:  (*model.SubmitPullRequestReviewConfig).RepoTarget,
	permissions: filteredPermissions(tokenperms.NewPRWrite, (*model.SubmitPullRequestReviewConfig).HasIssueFilters, permission.PermissionPullRequests),
	build: func(cfg *model.SafeOutputsConfig, c *model.SubmitPullRequestReviewConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddStringSlice("allowed_events", c.AllowedEvents).
			AddIfTrue("supersede_older_reviews", c.SupersedeOlderReviews).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "submit-pull-request-review", c.GitHubToken)).
			AddStringPtr("footer", getEffectiveFooterString(c.Footer, cfg.Footer)).
			AddIfNotEmpty("commit_id", c.CommitId).
			AddIfTrue("require_fresh_snapshot", c.RequireFreshSnapshot).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var resolvePullRequestReviewThreadHandler = staticSafeOutput[model.ResolvePullRequestReviewThreadConfig]{
	key: "resolve-pull-request-review-thread", fieldName: "ResolvePullRequestReviewThread",
	field: func(cfg *model.SafeOutputsConfig) **model.ResolvePullRequestReviewThreadConfig {
		return &cfg.ResolvePullRequestReviewThread
	},
	base:        (*model.ResolvePullRequestReviewThreadConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseResolvePullRequestReviewThreadConfig,
	constraints: resolvePullRequestReviewThreadConstraints,
	repoTarget:  (*model.ResolvePullRequestReviewThreadConfig).RepoTarget,
	permissions: filteredPermissions(tokenperms.NewPRWrite, (*model.ResolvePullRequestReviewThreadConfig).HasIssueFilters, permission.PermissionPullRequests),
	build: func(_ *model.SafeOutputsConfig, c *model.ResolvePullRequestReviewThreadConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "resolve-pull-request-review-thread", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createPullRequestReviewCommentHandler = staticSafeOutput[model.CreatePullRequestReviewCommentsConfig]{
	key: "create-pull-request-review-comment", fieldName: "CreatePullRequestReviewComments",
	field: func(cfg *model.SafeOutputsConfig) **model.CreatePullRequestReviewCommentsConfig {
		return &cfg.CreatePullRequestReviewComments
	},
	base:        (*model.CreatePullRequestReviewCommentsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parsePullRequestReviewCommentsConfig,
	constraints: createPullRequestReviewCommentConstraints,
	repoTarget: func(c *model.CreatePullRequestReviewCommentsConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: filteredPermissions(tokenperms.NewPRWrite, (*model.CreatePullRequestReviewCommentsConfig).HasIssueFilters, permission.PermissionPullRequests),
	build: func(_ *model.SafeOutputsConfig, c *model.CreatePullRequestReviewCommentsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("side", c.Side).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("commit_id", c.CommitId).
			AddIfTrue("require_fresh_snapshot", c.RequireFreshSnapshot).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-pull-request-review-comment", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var replyToPullRequestReviewCommentHandler = staticSafeOutput[model.ReplyToPullRequestReviewCommentConfig]{
	key: "reply-to-pull-request-review-comment", fieldName: "ReplyToPullRequestReviewComment",
	field: func(cfg *model.SafeOutputsConfig) **model.ReplyToPullRequestReviewCommentConfig {
		return &cfg.ReplyToPullRequestReviewComment
	},
	base:        (*model.ReplyToPullRequestReviewCommentConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseReplyToPullRequestReviewCommentConfig,
	constraints: replyToPullRequestReviewCommentConstraints,
	repoTarget:  (*model.ReplyToPullRequestReviewCommentConfig).RepoTarget,
	permissions: filteredPermissions(tokenperms.NewPRWrite, (*model.ReplyToPullRequestReviewCommentConfig).HasIssueFilters),
	build: func(cfg *model.SafeOutputsConfig, c *model.ReplyToPullRequestReviewCommentConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "reply-to-pull-request-review-comment", c.GitHubToken)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

func buildCreatePullRequestHandlerConfig(cfg *model.SafeOutputsConfig, c *model.CreatePullRequestsConfig) map[string]any {
	builder := newCreatePullRequestHandlerConfigBuilder(cfg, c)
	if c.Review != nil {
		builder.AddDefault("review", NewHandlerConfigBuilder().
			AddTemplatableString("github-token", ResolveHandlerGitHubTokenWithStepID(c.Review.GitHubApp, "create-pull-request-review-app-token", c.Review.GitHubToken)).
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

func newCreatePullRequestHandlerConfigBuilder(cfg *model.SafeOutputsConfig, c *model.CreatePullRequestsConfig) *handlerConfigBuilder {
	maxPatchSize := createPullRequestMaxPatchSize(cfg, c)
	maxPatchFiles := createPullRequestMaxPatchFiles(cfg, c)
	protectedFilesPolicy := createPullRequestProtectedFilesPolicy(c)
	builder := NewHandlerConfigBuilder().
		AddTemplatableInt("max", c.Max).
		AddIfTrue("require_temporary_id", c.RequireTemporaryID).
		AddIfNotEmpty("branch_prefix", c.BranchPrefix).
		AddIfNotEmpty("title_prefix", c.TitlePrefix).
		AddIfNotEmpty("body_footer", c.BodyFooter).
		AddTemplatableStringSlice("labels", c.Labels).
		AddStringSlice("allowed_labels", c.AllowedLabels).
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
		AddDefault("max_artifacts", c.EffectiveMaxArtifacts()).
		AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-pull-request", c.GitHubToken)).
		AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
		AddBoolPtr("normalize_closing_keywords", c.NormalizeClosingKeywords).
		AddBoolPtr("fallback_as_issue", c.FallbackAsIssue).
		AddTemplatableBool("auto_close_issue", c.AutoCloseIssue).
		AddIfNotEmpty("base_branch", c.BaseBranch).
		AddDefault("protected_files_policy", protectedFilesPolicy).
		AddDefault("protected_files", []string(nil)).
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
		AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
	if c.EffectiveMaxArtifacts() > 0 {
		builder.AddDefault("artifact_policy", buildCreatePullRequestArtifactPolicyConfig(cfg.CreatePullRequestArtifact))
	}
	return builder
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

func createPullRequestProtectedFilesPolicy(c *model.CreatePullRequestsConfig) string {
	if c == nil || c.ManifestFilesPolicy == nil {
		return "request-review"
	}
	return normaliseProtectedFilesPolicy(*c.ManifestFilesPolicy)
}

func pushToPullRequestBranchProtectedFilesPolicy(c *model.PushToPullRequestBranchConfig) string {
	if c == nil || c.ManifestFilesPolicy == nil {
		return "request-review"
	}
	return normaliseProtectedFilesPolicy(*c.ManifestFilesPolicy)
}

func createPullRequestMaxPatchSize(cfg *model.SafeOutputsConfig, c *model.CreatePullRequestsConfig) int {
	maxPatchSize := 4096 // default 4096 KB
	if cfg.MaximumPatchSize > 0 {
		maxPatchSize = cfg.MaximumPatchSize
	}
	if c.MaxPatchSize > 0 {
		maxPatchSize = c.MaxPatchSize
	}
	return maxPatchSize
}

func createPullRequestMaxPatchFiles(cfg *model.SafeOutputsConfig, c *model.CreatePullRequestsConfig) int {
	maxPatchFiles := 100 // default 100 unique files
	if cfg.MaximumPatchFiles > 0 {
		maxPatchFiles = cfg.MaximumPatchFiles
	}
	if c.MaxPatchFiles > 0 {
		maxPatchFiles = c.MaxPatchFiles
	}
	return maxPatchFiles
}
