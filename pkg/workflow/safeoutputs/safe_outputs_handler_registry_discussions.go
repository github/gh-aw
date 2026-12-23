package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var createDiscussionHandler = staticSafeOutput[model.CreateDiscussionsConfig]{
	key: "create-discussion", fieldName: "CreateDiscussions",
	field:       func(cfg *model.SafeOutputsConfig) **model.CreateDiscussionsConfig { return &cfg.CreateDiscussions },
	base:        (*model.CreateDiscussionsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateDiscussionsConfig,
	constraints: createDiscussionConstraints,
	repoTarget: func(c *model.CreateDiscussionsConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	permissions: fixedPermissions[model.CreateDiscussionsConfig](permissions.NewIssuesWriteDiscussionsWrite, permission.PermissionDiscussions),
	build: func(cfg *model.SafeOutputsConfig, c *model.CreateDiscussionsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("category", c.Category).
			AddIfNotEmpty("title_prefix", c.TitlePrefix).
			AddIfPositive("min_body_length", c.MinBodyLength).
			AddStringSlice("labels", c.Labels).
			AddStringSlice("allowed_labels", c.AllowedLabels).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			// entity-specific env key name per shared CloseOlderConfig field (see the create_issue handler in safe_outputs_handler_registry_issues.go)
			AddTemplatableBool("close_older_discussions", c.Enabled).
			AddIfNotEmpty("close_older_key", c.Key).
			AddIfNotEmpty("required_category", c.RequiredCategory).
			AddIfPositive("expires", c.Expires).
			AddBoolPtr("fallback_to_issue", c.FallbackToIssue).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-discussion", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var closeDiscussionHandler = staticSafeOutput[model.CloseDiscussionsConfig]{
	key: "close-discussion", fieldName: "CloseDiscussions",
	field:       func(cfg *model.SafeOutputsConfig) **model.CloseDiscussionsConfig { return &cfg.CloseDiscussions },
	base:        (*model.CloseDiscussionsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCloseDiscussionsConfig,
	constraints: closeDiscussionConstraints,
	repoTarget:  (*model.CloseDiscussionsConfig).RepoTarget,
	permissions: fixedPermissions[model.CloseDiscussionsConfig](permissions.NewDiscussionsWrite, permission.PermissionDiscussions),
	build: func(_ *model.SafeOutputsConfig, c *model.CloseDiscussionsConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_category", c.RequiredCategory).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddBoolPtr("allow_body", c.AllowBody).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "close-discussion", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var updateDiscussionHandler = staticSafeOutput[model.UpdateDiscussionsConfig]{
	key: "update-discussion", fieldName: "UpdateDiscussions",
	field:       func(cfg *model.SafeOutputsConfig) **model.UpdateDiscussionsConfig { return &cfg.UpdateDiscussions },
	base:        (*model.UpdateDiscussionsConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseUpdateDiscussionsConfig,
	constraints: updateDiscussionConstraints,
	repoTarget:  (*model.UpdateDiscussionsConfig).RepoTarget,
	permissions: fixedPermissions[model.UpdateDiscussionsConfig](permissions.NewDiscussionsWrite),
	build: func(cfg *model.SafeOutputsConfig, c *model.UpdateDiscussionsConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target)
		// Boolean pointer fields indicate which fields can be updated
		if c.Title != nil {
			builder.AddDefault("allow_title", true)
		}
		if c.Body != nil {
			builder.AddDefault("allow_body", true)
		}
		if c.Labels != nil {
			builder.AddDefault("allow_labels", true)
		}
		return builder.
			AddStringSlice("allowed_labels", c.AllowedLabels).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "update-discussion", c.GitHubToken)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
