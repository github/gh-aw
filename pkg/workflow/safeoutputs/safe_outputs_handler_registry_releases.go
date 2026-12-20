package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var updateReleaseHandler = staticSafeOutput[model.UpdateReleaseConfig]{
	key: "update-release", fieldName: "UpdateRelease",
	field:       func(cfg *model.SafeOutputsConfig) **model.UpdateReleaseConfig { return &cfg.UpdateRelease },
	base:        (*model.UpdateReleaseConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseUpdateReleaseConfig,
	permissions: fixedPermissions[model.UpdateReleaseConfig](permissions.NewContentsWrite),
	constraints: updateReleaseConstraints,
	repoTarget:  (*model.UpdateReleaseConfig).RepoTarget,
	build: func(cfg *model.SafeOutputsConfig, c *model.UpdateReleaseConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "update-release", c.GitHubToken)).
			AddTemplatableBool("footer", GetEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
