package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var assignToAgentHandler = staticSafeOutput[model.AssignToAgentConfig]{
	key: "assign-to-agent", fieldName: "AssignToAgent",
	field: func(cfg *model.SafeOutputsConfig) **model.AssignToAgentConfig { return &cfg.AssignToAgent },
	base:  (*model.AssignToAgentConfig).SafeOutputBase,
	parse: (*safeOutputDecoder).parseAssignToAgentConfig,
	outputs: map[string]string{
		"assign_to_agent_assigned":               "assign_to_agent_assigned",
		"assign_to_agent_assignment_errors":      "assign_to_agent_assignment_errors",
		"assign_to_agent_assignment_error_count": "assign_to_agent_assignment_error_count",
	},
	constraints: assignToAgentConstraints,
	repoTarget:  (*model.AssignToAgentConfig).RepoTarget,
	permissions: func(c *model.AssignToAgentConfig, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(len(c.RequiredLabels) > 0)
		}
		return permissions.NewIssuesWrite()
	},
	build: func(_ *model.SafeOutputsConfig, c *model.AssignToAgentConfig) map[string]any {
		return NewHandlerConfigBuilder().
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
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "assign-to-agent", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var assignToUserHandler = staticSafeOutput[model.AssignToUserConfig]{
	key: "assign-to-user", fieldName: "AssignToUser",
	field:           func(cfg *model.SafeOutputsConfig) **model.AssignToUserConfig { return &cfg.AssignToUser },
	base:            (*model.AssignToUserConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseAssignToUserConfig,
	managerOptional: true,
	outputs:         map[string]string{"assign_to_user_assigned": "assigned"},
	repoTarget:      (*model.AssignToUserConfig).RepoTarget,
	permissions:     filteredPermissions(permissions.NewIssuesWrite, (*model.AssignToUserConfig).HasIssueFilters),
	build: func(_ *model.SafeOutputsConfig, c *model.AssignToUserConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddIfNotEmpty("target", c.Target).AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "assign-to-user", c.GitHubToken)).
			AddTemplatableBool("unassign_first", c.UnassignFirst).
			AddBoolPtr("issue_intent", c.IssueIntent).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var unassignFromUserHandler = staticSafeOutput[model.UnassignFromUserConfig]{
	key: "unassign-from-user", fieldName: "UnassignFromUser",
	field:           func(cfg *model.SafeOutputsConfig) **model.UnassignFromUserConfig { return &cfg.UnassignFromUser },
	base:            (*model.UnassignFromUserConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseUnassignFromUserConfig,
	managerOptional: true,
	repoTarget:      (*model.UnassignFromUserConfig).RepoTarget,
	permissions:     filteredPermissions(permissions.NewIssuesWrite, (*model.UnassignFromUserConfig).HasIssueFilters),
	build: func(_ *model.SafeOutputsConfig, c *model.UnassignFromUserConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringSlice("allowed", c.Allowed).
			AddStringSlice("blocked", c.Blocked).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "unassign-from-user", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var createAgentSessionHandler = staticSafeOutput[model.CreateAgentSessionConfig]{
	key: "create-agent-session", fieldName: "CreateAgentSessions",
	aliases:     []string{"create-agent-task"},
	field:       func(cfg *model.SafeOutputsConfig) **model.CreateAgentSessionConfig { return &cfg.CreateAgentSessions },
	base:        (*model.CreateAgentSessionConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseAgentSessionConfig,
	permissions: fixedPermissions[model.CreateAgentSessionConfig](permissions.NewIssuesWrite),
	constraints: createAgentSessionConstraints,
	repoTarget: func(c *model.CreateAgentSessionConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	outputs: map[string]string{"create_agent_session_session_number": "session_number", "create_agent_session_session_url": "session_url"},
	build: func(_ *model.SafeOutputsConfig, c *model.CreateAgentSessionConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("base", c.Base).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-agent-session", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
