//go:build !integration

package activationcredentials

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Parallel()

	t.Run("nil, scalar, and list trigger sections return zero config", func(t *testing.T) {
		t.Parallel()
		for _, input := range []any{nil, "push", []any{"issues", "pull_request"}, []string{"workflow_dispatch"}} {
			cfg, err := Decode(input)
			require.NoError(t, err)
			assert.Equal(t, Config{}, cfg)
		}
	})

	t.Run("decodes github-token and github-app via shared githubapp package", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(map[string]any{
			"issues":       map[string]any{"types": []any{"opened"}},
			"github-token": "${{ secrets.ACTIVATION_TOKEN }}",
			"github-app": map[string]any{
				"app-id":            "${{ vars.APP_ID }}",
				"private-key":       "${{ secrets.APP_KEY }}",
				"ignore-if-missing": true,
				"owner":             "octo-org",
				"repositories":      []any{"repo-a", "repo-b"},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, "${{ secrets.ACTIVATION_TOKEN }}", cfg.GitHubToken)
		require.NotNil(t, cfg.GitHubApp)
		assert.Equal(t, &githubapp.Config{
			AppID:           "${{ vars.APP_ID }}",
			PrivateKey:      "${{ secrets.APP_KEY }}",
			IgnoreIfMissing: true,
			Owner:           "octo-org",
			Repositories:    []string{"repo-a", "repo-b"},
		}, cfg.GitHubApp)
	})

	t.Run("explicit null values return zero fields", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(map[string]any{
			"github-token": nil,
			"github-app":   nil,
		})
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
	})

	t.Run("rejects invalid on, github-token, and github-app types", func(t *testing.T) {
		t.Parallel()

		_, err := Decode(123)
		require.ErrorContains(t, err, "invalid on: section format")

		_, err = Decode(map[string]any{"github-token": 42})
		require.ErrorContains(t, err, "on.github-token must be a string")

		_, err = Decode(map[string]any{"github-app": "not-a-map"})
		require.ErrorContains(t, err, "on.github-app must be an object")
	})
}

func TestResolvePrecedence(t *testing.T) {
	t.Parallel()

	appMain := &githubapp.Config{AppID: "${{ vars.MAIN_APP }}", PrivateKey: "${{ secrets.MAIN_KEY }}"}
	appA := &githubapp.Config{AppID: "${{ vars.APP_A }}", PrivateKey: "${{ secrets.KEY_A }}", Repositories: []string{"repo-a"}}
	appB := &githubapp.Config{AppID: "${{ vars.APP_B }}", PrivateKey: "${{ secrets.KEY_B }}"}
	appIncomplete := &githubapp.Config{AppID: "${{ vars.ONLY_ID }}"}

	t.Run("main wins over imports for each setting independently", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(
			Config{GitHubToken: "${{ secrets.TOKEN_MAIN }}"},
			[]Config{
				{GitHubToken: "${{ secrets.TOKEN_A }}", GitHubApp: appA},
				{GitHubToken: "${{ secrets.TOKEN_B }}", GitHubApp: appB},
			},
		)
		assert.Equal(t, "${{ secrets.TOKEN_MAIN }}", resolved.GitHubToken)
		require.NotNil(t, resolved.GitHubApp)
		assert.Equal(t, "${{ vars.APP_A }}", resolved.GitHubApp.AppID)
	})

	t.Run("main app wins over imported apps while token falls back to first import", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(
			Config{GitHubApp: appMain},
			[]Config{
				{GitHubToken: "${{ secrets.TOKEN_A }}", GitHubApp: appA},
				{GitHubToken: "${{ secrets.TOKEN_B }}", GitHubApp: appB},
			},
		)
		assert.Equal(t, "${{ secrets.TOKEN_A }}", resolved.GitHubToken)
		require.NotNil(t, resolved.GitHubApp)
		assert.Equal(t, "${{ vars.MAIN_APP }}", resolved.GitHubApp.AppID)
	})

	t.Run("first non-empty import wins and incomplete imported app is skipped", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(
			Config{},
			[]Config{
				{GitHubToken: "", GitHubApp: appIncomplete},
				{GitHubToken: "${{ secrets.TOKEN_A }}", GitHubApp: appA},
				{GitHubToken: "${{ secrets.TOKEN_B }}", GitHubApp: appB},
			},
		)
		assert.Equal(t, "${{ secrets.TOKEN_A }}", resolved.GitHubToken)
		require.NotNil(t, resolved.GitHubApp)
		assert.Equal(t, "${{ vars.APP_A }}", resolved.GitHubApp.AppID)
	})
}

func TestWithFallbackApp(t *testing.T) {
	t.Parallel()

	fallback := &githubapp.Config{AppID: "${{ vars.TOP_APP }}", PrivateKey: "${{ secrets.TOP_KEY }}"}

	t.Run("applies fallback when both token and app are unset", func(t *testing.T) {
		t.Parallel()
		got := (Config{}).WithFallbackApp(fallback)
		require.NotNil(t, got.GitHubApp)
		assert.Equal(t, fallback, got.GitHubApp)
	})

	t.Run("does not override explicit token", func(t *testing.T) {
		t.Parallel()
		orig := Config{GitHubToken: "${{ secrets.CUSTOM_TOKEN }}"}
		got := orig.WithFallbackApp(fallback)
		assert.Equal(t, orig, got)
	})

	t.Run("does not override explicit app", func(t *testing.T) {
		t.Parallel()
		explicit := &githubapp.Config{AppID: "${{ vars.EXPLICIT_APP }}", PrivateKey: "${{ secrets.EXPLICIT_KEY }}"}
		orig := Config{GitHubApp: explicit}
		got := orig.WithFallbackApp(fallback)
		assert.Equal(t, explicit, got.GitHubApp)
	})
}

func TestMayUseGitHubToken(t *testing.T) {
	t.Parallel()

	assert.True(t, (Config{}).MayUseGitHubToken())
	assert.True(t, (Config{GitHubToken: "${{ secrets.GITHUB_TOKEN }}"}).MayUseGitHubToken())
	assert.False(t, (Config{GitHubToken: "${{ secrets.CUSTOM_TOKEN }}"}).MayUseGitHubToken())
	assert.False(t, (Config{GitHubApp: &githubapp.Config{AppID: "1", PrivateKey: "k"}}).MayUseGitHubToken())
	assert.True(t, (Config{GitHubApp: &githubapp.Config{AppID: "1", PrivateKey: "k", IgnoreIfMissing: true}}).MayUseGitHubToken())
}
