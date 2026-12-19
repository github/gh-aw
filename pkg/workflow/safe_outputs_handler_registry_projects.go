package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var createProjectHandler = staticSafeOutput[CreateProjectsConfig]{
	key: "create-project", fieldName: "CreateProjects",
	field:           func(cfg *SafeOutputsConfig) **CreateProjectsConfig { return &cfg.CreateProjects },
	base:            (*CreateProjectsConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseCreateProjectsConfig,
	managerOptional: true,
	permissions:     fixedPermissions[CreateProjectsConfig](permissions.NewOrganizationProjWriteIssuesRead),
	build: func(_ *SafeOutputsConfig, c *CreateProjectsConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target_owner", c.TargetOwner).
			AddIfNotEmpty("title_prefix", c.TitlePrefix).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-project", c.GitHubToken))
		if len(c.Views) > 0 {
			builder.AddDefault("views", c.Views)
		}
		if len(c.FieldDefinitions) > 0 {
			builder.AddDefault("field_definitions", c.FieldDefinitions)
		}
		builder.AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var updateProjectHandler = staticSafeOutput[UpdateProjectConfig]{
	key: "update-project", fieldName: "UpdateProjects",
	field:           func(cfg *SafeOutputsConfig) **UpdateProjectConfig { return &cfg.UpdateProjects },
	base:            (*UpdateProjectConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseUpdateProjectConfig,
	managerOptional: true,
	permissions:     fixedPermissions[UpdateProjectConfig](permissions.NewOrganizationProjWriteIssuesRead),
	constraints:     updateProjectConstraints,
	repoTarget: func(c *UpdateProjectConfig) *SafeOutputTargetConfig {
		return &SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	build: func(_ *SafeOutputsConfig, c *UpdateProjectConfig) map[string]any {
		builder := newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "update-project", c.GitHubToken)).
			AddIfNotEmpty("project", c.Project).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos)
		if len(c.Views) > 0 {
			builder.AddDefault("views", c.Views)
		}
		if len(c.FieldDefinitions) > 0 {
			builder.AddDefault("field_definitions", c.FieldDefinitions)
		}
		builder.AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var createProjectStatusUpdateHandler = staticSafeOutput[CreateProjectStatusUpdateConfig]{
	key: "create-project-status-update", fieldName: "CreateProjectStatusUpdates",
	field:       func(cfg *SafeOutputsConfig) **CreateProjectStatusUpdateConfig { return &cfg.CreateProjectStatusUpdates },
	base:        (*CreateProjectStatusUpdateConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateProjectStatusUpdateConfig,
	permissions: fixedPermissions[CreateProjectStatusUpdateConfig](permissions.NewOrganizationProjWrite, PermissionOrganizationProj),
	constraints: createProjectStatusUpdateConstraints,
	build: func(_ *SafeOutputsConfig, c *CreateProjectStatusUpdateConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "create-project-status-update", c.GitHubToken)).
			AddIfNotEmpty("project", c.Project).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
