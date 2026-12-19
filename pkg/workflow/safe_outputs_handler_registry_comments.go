package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var addCommentHandler = staticSafeOutput[AddCommentsConfig]{
	key: "add-comment", fieldName: "AddComments",
	field:       func(cfg *SafeOutputsConfig) **AddCommentsConfig { return &cfg.AddComments },
	base:        (*AddCommentsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCommentsConfig,
	outputs:     map[string]string{"comment_id": "comment_id", "comment_url": "comment_url"},
	constraints: addCommentConstraints,
	repoTarget: func(c *AddCommentsConfig) *SafeOutputTargetConfig {
		return &SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(c *AddCommentsConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(addCommentTargetsEnabled(c))
		}
		return buildAddCommentPermissions(c)
	},
	build: func(cfg *SafeOutputsConfig, c *AddCommentsConfig) map[string]any {
		return newHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "add-comment", c.GitHubToken)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddBoolPtr("normalize_closing_keywords", c.NormalizeClosingKeywords).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var hideCommentHandler = staticSafeOutput[HideCommentConfig]{
	key: "hide-comment", fieldName: "HideComment",
	field:      func(cfg *SafeOutputsConfig) **HideCommentConfig { return &cfg.HideComment },
	base:       (*HideCommentConfig).SafeOutputBase,
	parse:      (*safeOutputDecoder).parseHideCommentConfig,
	repoTarget: (*HideCommentConfig).RepoTarget,
	permissions: func(c *HideCommentConfig, staged bool) *Permissions {
		if staged {
			if c.Discussions != nil && *c.Discussions {
				return stagedReads(PermissionIssues, PermissionPullRequests, PermissionDiscussions)
			}
			return stagedReads(PermissionIssues, PermissionPullRequests)
		}
		if c.Discussions != nil && *c.Discussions {
			return permissions.NewIssuesWriteDiscussionsWrite()
		}
		return permissions.NewIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *HideCommentConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed_reasons", c.AllowedReasons).AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "hide-comment", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var addSecurityAdvisoryCommentHandler = staticSafeOutput[AddSecurityAdvisoryCommentConfig]{
	key: "add-security-advisory-comment", fieldName: "AddSecurityAdvisoryComment",
	field: func(cfg *SafeOutputsConfig) **AddSecurityAdvisoryCommentConfig {
		return &cfg.AddSecurityAdvisoryComment
	},
	base:        (*AddSecurityAdvisoryCommentConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAddSecurityAdvisoryCommentConfig,
	permissions: fixedPermissions[AddSecurityAdvisoryCommentConfig](advisoryWritePermissions),
	build: func(cfg *SafeOutputsConfig, c *AddSecurityAdvisoryCommentConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("inputs", map[string]any{
				"body": map[string]any{"maxLength": 65000},
			}).
			AddIfNotEmpty("github-token", resolveSecurityAdvisoryGitHubToken(cfg, "add-security-advisory-comment", &c.BaseSafeOutputConfig)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
