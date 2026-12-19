package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var updateReleaseHandler = staticSafeOutput[UpdateReleaseConfig]{
	key: "update-release", fieldName: "UpdateRelease",
	field:       func(cfg *SafeOutputsConfig) **UpdateReleaseConfig { return &cfg.UpdateRelease },
	base:        (*UpdateReleaseConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseUpdateReleaseConfig,
	permissions: fixedPermissions[UpdateReleaseConfig](permissions.NewContentsWrite),
	constraints: updateReleaseConstraints,
	repoTarget:  (*UpdateReleaseConfig).RepoTarget,
	build: func(cfg *SafeOutputsConfig, c *UpdateReleaseConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "update-release", c.GitHubToken)).
			AddTemplatableBool("footer", getEffectiveFooterForTemplatable(c.Footer, cfg.Footer)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
