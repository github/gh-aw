package workflow

import (
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

var workflowGitHubAppLog = logger.New("workflow:workflow_github_app")

func resolveTopLevelGitHubApp(raw any, imports []parser.ImportedFrontmatter) (*GitHubAppConfig, error) {
	app, err := githubapp.Decode(raw, "github-app")
	if err != nil {
		return nil, &frontmatterConfigError{field: "github-app", cause: fmt.Errorf("github-app has an unsupported type, expected an object: %T", raw)}
	}
	if app.HasRequiredCredentials() {
		return app, nil
	}
	for _, imp := range imports {
		// Ignore unrelated shapes in non-workflow Markdown imports.
		if imported, err := githubapp.Decode(imp.Frontmatter["github-app"], "github-app"); err == nil && imported.HasRequiredCredentials() {
			return imported, nil
		}
	}
	return nil, nil
}

// topLevelFallbackNeeded reports whether the top-level github-app should be applied as a
// fallback for a given section. It returns true when the section has neither an explicit
// github-app nor an explicit github-token already configured.
//
// Rules (consistent across all sections):
//   - If a section-specific github-app is set → keep it, no fallback needed.
//   - If a section-specific github-token is set → keep it, no fallback needed (a token
//     already provides the auth; injecting a github-app would silently change precedence).
//   - Otherwise → apply the top-level fallback.
func topLevelFallbackNeeded(app *GitHubAppConfig, token string) bool {
	return app == nil && token == ""
}

// applyTopLevelGitHubAppFallbacks applies the top-level github-app as a fallback for all
// nested github-app token minting operations when no section-specific github-app is configured.
// Precedence: section-specific github-app > section-specific github-token > top-level github-app.
//
// Every section uses topLevelFallbackNeeded to decide whether the fallback is required,
// ensuring consistent behaviour across all token-minting sites.
func (d *resolvedDefaults) applyTopLevelGitHubAppFallbacks(fallback *GitHubAppConfig) {
	if fallback == nil {
		return
	}

	// Fallback for activation (on.github-app / on.github-token)
	if updated := d.activation.WithFallbackApp(fallback); updated != d.activation {
		workflowGitHubAppLog.Print("Applying top-level github-app fallback for activation")
		d.activation = updated
	}

	// Fallback for safe-outputs (safe-outputs.github-app / safe-outputs.github-token)
	if outputs := d.outputs; outputs != nil && !outputs.TokenBroker && topLevelFallbackNeeded(outputs.GitHubApp, outputs.GitHubToken) {
		workflowGitHubAppLog.Print("Applying top-level github-app fallback for safe-outputs")
		resolved := *outputs
		resolved.GitHubApp = fallback
		d.outputs = &resolved
	}

	// Fallback for checkout configs (checkout.github-app / checkout.github-token per entry)
	d.checkouts = slices.Clone(d.checkouts)
	for i, cfg := range d.checkouts {
		if topLevelFallbackNeeded(cfg.GitHubApp, cfg.GitHubToken) {
			workflowGitHubAppLog.Print("Applying top-level github-app fallback for checkout")
			resolved := *cfg
			resolved.GitHubApp = fallback
			d.checkouts[i] = &resolved
		}
	}

	// Fallback for tools.github (tools.github.github-app / tools.github.github-token).
	// Also skipped when tools.github is explicitly disabled (github: false) — do not re-enable it.
	if github := d.tools.GitHub; github != nil && !github.TokenBroker &&
		topLevelFallbackNeeded(github.GitHubApp, github.GitHubToken) {
		workflowGitHubAppLog.Print("Applying top-level github-app fallback for tools.github")
		app := *fallback
		app.Permissions = nil
		github.GitHubApp = &app
	}
}
