package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var addCommentHandler = staticSafeOutput[model.AddCommentsConfig]{
	key: "add-comment", fieldName: "AddComments",
	field:       func(cfg *model.SafeOutputsConfig) **model.AddCommentsConfig { return &cfg.AddComments },
	base:        (*model.AddCommentsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCommentsConfig,
	outputs:     map[string]string{"comment_id": "comment_id", "comment_url": "comment_url"},
	constraints: addCommentConstraints,
	repoTarget: func(c *model.AddCommentsConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *model.AddCommentsConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(AddCommentTargetsEnabled(c))
		}
		return buildAddCommentPermissions(c)
	},
	build: func(cfg *model.SafeOutputsConfig, c *model.AddCommentsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfPositive("max_links", c.MaxLinks).
			AddBoolPtr("collapse_data", c.CollapseData).
			AddIfNotEmpty("target", c.Target).
			AddTemplatableBool("hide_older_comments", c.HideOlderComments).
			AddTemplatableBool("replace_older_comments", c.ReplaceOlderComments).
			AddStringSlice("hide_older_comments_match", c.HideOlderCommentsMatch).
			AddBoolPtr("discussions", c.Discussions).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddTemplatableStringSlice("allowed_repos", c.AllowedRepos).
			AddTemplatableStringSlice("allows_comment_ids", c.AllowedCommentIDs).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "add-comment", c.GitHubToken)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddBoolPtr("normalize_closing_keywords", c.NormalizeClosingKeywords).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var hideCommentHandler = staticSafeOutput[model.HideCommentConfig]{
	key: "hide-comment", fieldName: "HideComment",
	field:      func(cfg *model.SafeOutputsConfig) **model.HideCommentConfig { return &cfg.HideComment },
	base:       (*model.HideCommentConfig).SafeOutputBase,
	parse:      (*safeOutputDecoder).parseHideCommentConfig,
	repoTarget: (*model.HideCommentConfig).RepoTarget,
	permissions: func(c *model.HideCommentConfig, staged bool) *permission.Permissions {
		if staged {
			if c.Discussions != nil && *c.Discussions {
				return stagedReads(permission.PermissionIssues, permission.PermissionPullRequests, permission.PermissionDiscussions)
			}
			return stagedReads(permission.PermissionIssues, permission.PermissionPullRequests)
		}
		if c.Discussions != nil && *c.Discussions {
			return permissions.NewIssuesWriteDiscussionsWrite()
		}
		return permissions.NewIssuesWrite()
	},
	build: func(_ *model.SafeOutputsConfig, c *model.HideCommentConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed_reasons", c.AllowedReasons).AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "hide-comment", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var addSecurityAdvisoryCommentHandler = staticSafeOutput[model.AddSecurityAdvisoryCommentConfig]{
	key: "add-security-advisory-comment", fieldName: "AddSecurityAdvisoryComment",
	field: func(cfg *model.SafeOutputsConfig) **model.AddSecurityAdvisoryCommentConfig {
		return &cfg.AddSecurityAdvisoryComment
	},
	base:        (*model.AddSecurityAdvisoryCommentConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAddSecurityAdvisoryCommentConfig,
	permissions: fixedPermissions[model.AddSecurityAdvisoryCommentConfig](advisoryWritePermissions),
	build: func(cfg *model.SafeOutputsConfig, c *model.AddSecurityAdvisoryCommentConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("inputs", map[string]any{
				"body": map[string]any{"maxLength": 65000},
			}).
			AddIfNotEmpty("github-token", ResolveSecurityAdvisoryGitHubToken(cfg, "add-security-advisory-comment", &c.BaseSafeOutputConfig)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
