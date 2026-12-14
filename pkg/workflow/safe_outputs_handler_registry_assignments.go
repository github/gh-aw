package workflow

var assignToAgentHandler = staticSafeOutput[AssignToAgentConfig]{
	key: "assign-to-agent", fieldName: "AssignToAgent", toolName: "assign_to_agent",
	field: func(cfg *SafeOutputsConfig) **AssignToAgentConfig { return &cfg.AssignToAgent },
	base:  (*AssignToAgentConfig).safeOutputBase,
	parse: (*Compiler).parseAssignToAgentConfig,
	outputs: map[string]string{
		"assign_to_agent_assigned":               "assign_to_agent_assigned",
		"assign_to_agent_assignment_errors":      "assign_to_agent_assignment_errors",
		"assign_to_agent_assignment_error_count": "assign_to_agent_assignment_error_count",
	},
	constraints: assignToAgentConstraints,
	repoTarget:  (*AssignToAgentConfig).repoTarget,
	permissions: func(c *AssignToAgentConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(len(c.RequiredLabels) > 0)
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *AssignToAgentConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("name", c.DefaultAgent).
			AddIfNotEmpty("model", c.DefaultModel).
			AddIfNotEmpty("reasoning-effort", c.ReasoningEffort).
			AddIfNotEmpty("custom-agent", c.DefaultCustomAgent).
			AddIfNotEmpty("custom-instructions", c.DefaultCustomInstructions).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddIfTrue("ignore-if-error", c.IgnoreIfError).
			AddIfNotEmpty("target", c.Target).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed-repos", c.AllowedRepos).
			AddIfNotEmpty("pull-request-repo", c.PullRequestRepoSlug).
			AddStringSlice("allowed-pull-request-repos", c.AllowedPullRequestRepos).
			AddIfNotEmpty("base-branch", c.BaseBranch).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "assign-to-agent", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var assignToUserHandler = staticSafeOutput[AssignToUserConfig]{
	key: "assign-to-user", fieldName: "AssignToUser", toolName: "assign_to_user",
	field:           func(cfg *SafeOutputsConfig) **AssignToUserConfig { return &cfg.AssignToUser },
	base:            (*AssignToUserConfig).safeOutputBase,
	parse:           (*Compiler).parseAssignToUserConfig,
	managerOptional: true,
	outputs:         map[string]string{"assign_to_user_assigned": "assigned"},
	repoTarget:      (*AssignToUserConfig).repoTarget,
	permissions: func(c *AssignToUserConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *AssignToUserConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "assign-to-user", c.GitHubToken)).
			AddTemplatableBool("unassign_first", c.UnassignFirst).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var unassignFromUserHandler = staticSafeOutput[UnassignFromUserConfig]{
	key: "unassign-from-user", fieldName: "UnassignFromUser", toolName: "unassign_from_user",
	field:           func(cfg *SafeOutputsConfig) **UnassignFromUserConfig { return &cfg.UnassignFromUser },
	base:            (*UnassignFromUserConfig).safeOutputBase,
	parse:           (*Compiler).parseUnassignFromUserConfig,
	managerOptional: true,
	repoTarget:      (*UnassignFromUserConfig).repoTarget,
	permissions: func(c *UnassignFromUserConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(c.hasIssueFilters())
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *UnassignFromUserConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "unassign-from-user", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var assignmentHandlerRegistry = map[string]handlerBuilder{
	"create_agent_session": func(cfg *SafeOutputsConfig) map[string]any {
		if cfg.CreateAgentSessions == nil {
			return nil
		}
		c := cfg.CreateAgentSessions
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("base", c.Base).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-agent-session", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}
