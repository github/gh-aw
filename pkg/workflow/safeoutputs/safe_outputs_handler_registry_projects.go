package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var createProjectHandler = staticSafeOutput[model.CreateProjectsConfig]{
	key: "create-project", fieldName: "CreateProjects",
	field:           func(cfg *model.SafeOutputsConfig) **model.CreateProjectsConfig { return &cfg.CreateProjects },
	base:            (*model.CreateProjectsConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseCreateProjectsConfig,
	managerOptional: true,
	permissions:     fixedPermissions[model.CreateProjectsConfig](permissions.NewOrganizationProjWriteIssuesRead),
	build: func(_ *model.SafeOutputsConfig, c *model.CreateProjectsConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target_owner", c.TargetOwner).
			AddIfNotEmpty("title_prefix", c.TitlePrefix).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-project", c.GitHubToken))
		if len(c.Views) > 0 {
			builder.AddDefault("views", c.Views)
		}
		if len(c.FieldDefinitions) > 0 {
			builder.AddDefault("field_definitions", c.FieldDefinitions)
		}
		builder.AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var updateProjectHandler = staticSafeOutput[model.UpdateProjectConfig]{
	key: "update-project", fieldName: "UpdateProjects",
	field:           func(cfg *model.SafeOutputsConfig) **model.UpdateProjectConfig { return &cfg.UpdateProjects },
	base:            (*model.UpdateProjectConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseUpdateProjectConfig,
	managerOptional: true,
	permissions:     fixedPermissions[model.UpdateProjectConfig](permissions.NewOrganizationProjWriteIssuesRead),
	constraints:     updateProjectConstraints,
	repoTarget: func(c *model.UpdateProjectConfig) *model.SafeOutputTargetConfig {
		return &model.SafeOutputTargetConfig{AllowedRepos: c.AllowedRepos, TargetRepoSlug: c.TargetRepoSlug}
	},
	build: func(_ *model.SafeOutputsConfig, c *model.UpdateProjectConfig) map[string]any {
		builder := NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "update-project", c.GitHubToken)).
			AddIfNotEmpty("project", c.Project).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos)
		if len(c.Views) > 0 {
			builder.AddDefault("views", c.Views)
		}
		if len(c.FieldDefinitions) > 0 {
			builder.AddDefault("field_definitions", c.FieldDefinitions)
		}
		builder.AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
		return builder.Build()
	},
}.descriptor()

var createProjectStatusUpdateHandler = staticSafeOutput[model.CreateProjectStatusUpdateConfig]{
	key: "create-project-status-update", fieldName: "CreateProjectStatusUpdates",
	field: func(cfg *model.SafeOutputsConfig) **model.CreateProjectStatusUpdateConfig {
		return &cfg.CreateProjectStatusUpdates
	},
	base:        (*model.CreateProjectStatusUpdateConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseCreateProjectStatusUpdateConfig,
	permissions: fixedPermissions[model.CreateProjectStatusUpdateConfig](permissions.NewOrganizationProjWrite, permission.PermissionOrganizationProj),
	constraints: createProjectStatusUpdateConstraints,
	build: func(_ *model.SafeOutputsConfig, c *model.CreateProjectStatusUpdateConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "create-project-status-update", c.GitHubToken)).
			AddIfNotEmpty("project", c.Project).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
