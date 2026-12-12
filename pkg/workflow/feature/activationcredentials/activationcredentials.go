// Package activationcredentials owns decoding, import resolution, and credential
// helpers for activation-job authentication configured under on.github-token
// and on.github-app.
package activationcredentials

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

// Config holds activation credentials decoded from or resolved for the
// workflow's on: section. Its zero value means no custom activation
// credentials are configured (use the default GITHUB_TOKEN).
type Config struct {
	GitHubToken string
	GitHubApp   *githubapp.Config
}

// Decode decodes on.github-token and on.github-app from a workflow's on:
// section. Scalar, list, and nil trigger sections have no activation
// credential keys and return the zero Config.
func Decode(on any) (Config, error) {
	switch onVal := on.(type) {
	case nil, string, []any, []string:
		return Config{}, nil
	case map[string]any:
		return decodeOnMap(onVal)
	default:
		return Config{}, fmt.Errorf("invalid on: section format, expected a string, list, or object, got %T", on)
	}
}

func decodeOnMap(onMap map[string]any) (Config, error) {
	var cfg Config
	if raw, exists := onMap["github-token"]; exists && raw != nil {
		token, ok := raw.(string)
		if !ok {
			return Config{}, fmt.Errorf("on.github-token must be a string, got %T", raw)
		}
		cfg.GitHubToken = token
	}
	if raw, exists := onMap["github-app"]; exists && raw != nil {
		appMap, ok := raw.(map[string]any)
		if !ok {
			return Config{}, fmt.Errorf("on.github-app must be an object, got %T", raw)
		}
		cfg.GitHubApp = githubapp.Parse(appMap)
	}
	return cfg, nil
}

// Resolve merges decoded main and ordered imported activation credentials.
// Precedence matches existing compiler behavior independently for each field:
//   - GitHubToken: main workflow wins when non-empty, else first import with a
//     non-empty token.
//   - GitHubApp: main workflow wins when set, else first import whose app has
//     both client-id/app-id and private-key populated.
func Resolve(main Config, imports []Config) Config {
	resolved := Config{
		GitHubToken: main.GitHubToken,
		GitHubApp:   main.GitHubApp,
	}
	for _, imp := range imports {
		if resolved.GitHubToken == "" && imp.GitHubToken != "" {
			resolved.GitHubToken = imp.GitHubToken
		}
		if resolved.GitHubApp == nil && imp.GitHubApp.HasRequiredCredentials() {
			resolved.GitHubApp = imp.GitHubApp
		}
	}
	return resolved
}

// WithFallbackApp returns a Config with fallback applied as GitHubApp when
// neither GitHubApp nor GitHubToken is set and fallback is non-nil.
func (c Config) WithFallbackApp(fallback *githubapp.Config) Config {
	if fallback == nil || c.GitHubApp != nil || c.GitHubToken != "" {
		return c
	}
	c.GitHubApp = fallback
	return c
}

// MayUseGitHubToken reports whether activation authentication can resolve to
// the repository-scoped GITHUB_TOKEN at runtime.
func (c Config) MayUseGitHubToken() bool {
	if c.GitHubApp != nil {
		return c.GitHubApp.ShouldIgnoreMissingKey()
	}
	return c.GitHubToken == "" || c.GitHubToken == "${{ secrets.GITHUB_TOKEN }}"
}
