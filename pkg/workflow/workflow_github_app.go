package workflow

import (
	"fmt"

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
func applyTopLevelGitHubAppFallbacks(data *WorkflowData) {
	fallback := data.GitHubApp
	if fallback == nil {
		return
	}

	// Fallback for activation (on.github-app / on.github-token)
	if updated := data.Slices.ActivationCredentials.WithFallbackApp(fallback); updated != data.Slices.ActivationCredentials {
		workflowGitHubAppLog.Print("Applying top-level github-app fallback for activation")
		data.Slices.ActivationCredentials = updated
	}

	// Fallback for safe-outputs (safe-outputs.github-app / safe-outputs.github-token)
	if data.SafeOutputs != nil && !data.SafeOutputs.TokenBroker && topLevelFallbackNeeded(data.SafeOutputs.GitHubApp, data.SafeOutputs.GitHubToken) {
		workflowGitHubAppLog.Print("Applying top-level github-app fallback for safe-outputs")
		data.SafeOutputs.GitHubApp = fallback
	}

	// Fallback for checkout configs (checkout.github-app / checkout.github-token per entry)
	for _, cfg := range data.Slices.Checkout.Entries {
		if topLevelFallbackNeeded(cfg.GitHubApp, cfg.GitHubToken) {
			workflowGitHubAppLog.Print("Applying top-level github-app fallback for checkout")
			cfg.GitHubApp = fallback
		}
	}

	// Fallback for tools.github (tools.github.github-app / tools.github.github-token).
	// Also skipped when tools.github is explicitly disabled (github: false) — do not re-enable it.
	if data.Tools != nil && data.Tools.GitHub != nil &&
		!data.Tools.GitHub.TokenBroker &&
		topLevelFallbackNeeded(data.Tools.GitHub.GitHubApp, data.Tools.GitHub.GitHubToken) {
		workflowGitHubAppLog.Print("Applying top-level github-app fallback for tools.github")
		app := *fallback
		app.Permissions = nil
		data.Tools.GitHub.GitHubApp = &app
	}
}

func githubAppMap(app *GitHubAppConfig) map[string]any {
	result := map[string]any{"client-id": app.AppID, "private-key": app.PrivateKey}
	if app.IgnoreIfMissing {
		result["ignore-if-missing"] = true
	}
	if app.Owner != "" {
		result["owner"] = app.Owner
	}
	if len(app.Repositories) > 0 {
		result["repositories"] = toAnySlice(app.Repositories)
	}
	if len(app.Permissions) > 0 {
		result["permissions"] = stringMapValues(app.Permissions)
	}
	return result
}
