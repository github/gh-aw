package workflow

var createDiscussionHandler = staticSafeOutput[CreateDiscussionsConfig]{
	key: "create-discussion", fieldName: "CreateDiscussions", toolName: "create_discussion",
	field:       func(cfg *SafeOutputsConfig) **CreateDiscussionsConfig { return &cfg.CreateDiscussions },
	base:        (*CreateDiscussionsConfig).safeOutputBase,
	parse:       (*Compiler).parseCreateDiscussionsConfig,
	constraints: createDiscussionConstraints,
	repoTarget: func(c *CreateDiscussionsConfig) *repoTargetConfig {
		return &repoTargetConfig{allowedRepos: c.AllowedRepos, targetRepoSlug: c.TargetRepoSlug}
	},
	permissions: func(_ *CreateDiscussionsConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionDiscussions)
		}
		return NewPermissionsIssuesWriteDiscussionsWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *CreateDiscussionsConfig) map[string]any {
		return newHandlerConfigBuilder().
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
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-discussion", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var closeDiscussionHandler = staticSafeOutput[CloseDiscussionsConfig]{
	key: "close-discussion", fieldName: "CloseDiscussions", toolName: "close_discussion",
	field:       func(cfg *SafeOutputsConfig) **CloseDiscussionsConfig { return &cfg.CloseDiscussions },
	base:        (*CloseDiscussionsConfig).safeOutputBase,
	parse:       (*Compiler).parseCloseDiscussionsConfig,
	constraints: closeDiscussionConstraints,
	repoTarget:  (*CloseDiscussionsConfig).repoTarget,
	permissions: func(_ *CloseDiscussionsConfig, staged bool) *Permissions {
		if staged {
			return stagedReads(PermissionDiscussions)
		}
		return NewPermissionsDiscussionsWrite()
	},
	build: func(_ *SafeOutputsConfig, c *CloseDiscussionsConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddBoolPtr("allow_body", c.AllowBody).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "close-discussion", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var updateDiscussionHandler = staticSafeOutput[UpdateDiscussionsConfig]{
	key: "update-discussion", fieldName: "UpdateDiscussions", toolName: "update_discussion",
	field:       func(cfg *SafeOutputsConfig) **UpdateDiscussionsConfig { return &cfg.UpdateDiscussions },
	base:        (*UpdateDiscussionsConfig).safeOutputBase,
	parse:       (*Compiler).parseUpdateDiscussionsConfig,
	constraints: updateDiscussionConstraints,
	repoTarget:  (*UpdateDiscussionsConfig).repoTarget,
	permissions: func(_ *UpdateDiscussionsConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		return NewPermissionsDiscussionsWrite()
	},
	build: func(cfg *SafeOutputsConfig, c *UpdateDiscussionsConfig) map[string]any {
		builder := newHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "update-discussion", c.GitHubToken)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
