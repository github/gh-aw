//go:build !integration

package toolconfig

import (
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitHubSettings(t *testing.T) {
	cfg := GitHub(map[string]any{
		"toolsets": "issues", "allowed-repos": "org/repo",
		"github-app": map[string]any{"client-id": "app"}, "token-broker": nil,
		"github-token": "token", "mounts": "ignored", "args": []any{7, "--verbose"},
		"blocked-users": "one, two\nthree", "trusted-users": "${{ vars.TRUSTED }}",
		"allowed": []any{"read", map[string]any{"name": "write", "max-calls": 2}},
	})
	require.NotNil(t, cfg.GitHubApp)
	assert.Equal(t, "app", cfg.GitHubApp.AppID)
	assert.True(t, cfg.TokenBroker)
	assert.Equal(t, "token", cfg.GitHubToken)
	assert.Equal(t, model.GitHubReposScope{"org/repo"}, cfg.AllowedRepos)
	assert.Equal(t, model.GitHubToolsets{"issues"}, cfg.Toolset)
	assert.Equal(t, cfg.Toolset, GitHub(map[string]any{"toolsets": []any{"issues"}}).Toolset)
	assert.Nil(t, cfg.Mounts)
	assert.Equal(t, []string{"--verbose"}, cfg.Args)
	assert.Equal(t, []string{"one", "two", "three"}, cfg.BlockedUsers)
	assert.Equal(t, "${{ vars.TRUSTED }}", cfg.TrustedUsersExpr)
	assert.Equal(t, 2, cfg.ToolCallLimits["write"])
	require.ErrorIs(t, GitHub(map[string]any{"repos": "all"}).ReposParseErr, parser.ErrRemovedGitHubRepos)
	require.ErrorContains(t, GitHub(map[string]any{"allowed-repos": []any{1}}).ReposParseErr, "github.allowed-repos")
}

func TestBashSettings(t *testing.T) {
	assert.Nil(t, Bash(true).AllowedCommands)
	assert.Equal(t, []string{}, Bash(false).AllowedCommands)
	assert.Equal(t, []string{"ls"}, Bash([]any{false, "ls"}).AllowedCommands)
	assert.Nil(t, Bash(nil))
	assert.Nil(t, Bash("ls"))
}

func TestPlaywrightSettings(t *testing.T) {
	for _, server := range []map[string]any{{"command": "runner"}, {"url": "https://example.com"}, {"container": "image"}, {"type": "stdio"}} {
		assert.Nil(t, Playwright(server))
		assert.True(t, GitHub(server).OmitReadOnly)
	}
	assert.Equal(t, "chromium", NormalizePlaywrightBrowser(" Chrome-For-Testing "))
	cfg := Playwright(map[string]any{"browsers": []any{"chrome", 42, "unknown"}})
	var detail validationerror.ValidationError
	require.ErrorAs(t, cfg.BrowserListError, &detail)
	assert.Equal(t, "tools.playwright.browsers", detail.ValidationField())
	assert.Equal(t, "42", detail.ValidationValue())
	assert.Contains(t, detail.ValidationSuggestion(), "supported Playwright browser names")
}
