package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var assignToAgentHandler = staticSafeOutput[AssignToAgentConfig]{
	key: "assign-to-agent", fieldName: "AssignToAgent",
	field: func(cfg *SafeOutputsConfig) **AssignToAgentConfig { return &cfg.AssignToAgent },
	base:  (*AssignToAgentConfig).SafeOutputBase,
	parse: (*safeOutputDecoder).parseAssignToAgentConfig,
	outputs: map[string]string{
		"assign_to_agent_assigned":               "assign_to_agent_assigned",
		"assign_to_agent_assignment_errors":      "assign_to_agent_assignment_errors",
		"assign_to_agent_assignment_error_count": "assign_to_agent_assignment_error_count",
	},
	constraints: assignToAgentConstraints,
	repoTarget:  (*AssignToAgentConfig).RepoTarget,
	permissions: func(c *AssignToAgentConfig, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(len(c.RequiredLabels) > 0)
		}
		return permissions.NewIssuesWrite()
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
	key: "assign-to-user", fieldName: "AssignToUser",
	field:           func(cfg *SafeOutputsConfig) **AssignToUserConfig { return &cfg.AssignToUser },
	base:            (*AssignToUserConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseAssignToUserConfig,
	managerOptional: true,
	outputs:         map[string]string{"assign_to_user_assigned": "assigned"},
	repoTarget:      (*AssignToUserConfig).RepoTarget,
	permissions:     filteredPermissions(permissions.NewIssuesWrite, (*AssignToUserConfig).HasIssueFilters),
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
	key: "unassign-from-user", fieldName: "UnassignFromUser",
	field:           func(cfg *SafeOutputsConfig) **UnassignFromUserConfig { return &cfg.UnassignFromUser },
	base:            (*UnassignFromUserConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseUnassignFromUserConfig,
	managerOptional: true,
	repoTarget:      (*UnassignFromUserConfig).RepoTarget,
	permissions:     filteredPermissions(permissions.NewIssuesWrite, (*UnassignFromUserConfig).HasIssueFilters),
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

var createAgentSessionHandler = staticSafeOutput[CreateAgentSessionConfig]{
	key: "create-agent-session", fieldName: "CreateAgentSessions",
	aliases:     []string{"create-agent-task"},
	field:       func(cfg *SafeOutputsConfig) **CreateAgentSessionConfig { return &cfg.CreateAgentSessions },
	base:        (*CreateAgentSessionConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAgentSessionConfig,
	permissions: fixedPermissions[CreateAgentSessionConfig](permissions.NewIssuesWrite),
	constraints: createAgentSessionConstraints,
	repoTarget: func(c *CreateAgentSessionConfig) *SafeOutputTargetConfig {
		return &SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	outputs: map[string]string{"create_agent_session_session_number": "session_number", "create_agent_session_session_url": "session_url"},
	build: func(_ *SafeOutputsConfig, c *CreateAgentSessionConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("base", c.Base).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-agent-session", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
