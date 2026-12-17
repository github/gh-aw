//go:build !integration

package plugins

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPluginSHA = "1f181b37d3fe5862ab590648f25a292e345b5de6"

func TestDecode(t *testing.T) {
	t.Parallel()

	t.Run("nil and empty return zero config", func(t *testing.T) {
		cfg, err := Decode(nil)
		require.NoError(t, err)
		assert.False(t, cfg.Enabled())
		assert.Nil(t, cfg.Strings())

		cfg, err = Decode([]any{})
		require.NoError(t, err)
		assert.False(t, cfg.Enabled())
	})

	t.Run("decodes strings, github-token objects, and github-app objects", func(t *testing.T) {
		cfg, err := Decode([]any{
			"  octo-org/agent-plugin@main  ",
			"octo-org/agent-plugins/plugins/example@v1.2.3",
			"octo-org/agent-plugin@" + testPluginSHA,
			map[string]any{
				"plugin":       " octo-org/private-plugin@main ",
				"github-token": "${{ secrets.PRIVATE_PLUGIN_TOKEN }}",
			},
			map[string]any{
				"plugin": "octo-org/private-marketplace/plugins/example@main",
				"github-app": map[string]any{
					"client-id":   "${{ vars.PLUGIN_APP_CLIENT_ID }}",
					"private-key": "${{ secrets.PLUGIN_APP_PRIVATE_KEY }}",
				},
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.References, 5)
		assert.Equal(t, "octo-org/agent-plugin@main", cfg.References[0].Plugin)
		assert.Empty(t, cfg.References[0].GitHubToken)
		assert.Nil(t, cfg.References[0].GitHubApp)

		assert.Equal(t, "octo-org/private-plugin@main", cfg.References[3].Plugin)
		assert.Equal(t, "${{ secrets.PRIVATE_PLUGIN_TOKEN }}", cfg.References[3].GitHubToken)

		assert.Equal(t, "octo-org/private-marketplace/plugins/example@main", cfg.References[4].Plugin)
		require.NotNil(t, cfg.References[4].GitHubApp)
		assert.Equal(t, "${{ vars.PLUGIN_APP_CLIENT_ID }}", cfg.References[4].GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.PLUGIN_APP_PRIVATE_KEY }}", cfg.References[4].GitHubApp.PrivateKey)
	})

	t.Run("accepts permitted runtime github-token expressions", func(t *testing.T) {
		for _, token := range []string{
			"${{ secrets.PRIVATE_PLUGIN_TOKEN }}",
			"${{ secrets.PRIMARY || secrets.FALLBACK }}",
			"${{ needs.auth.outputs.token }}",
			"${{ steps.plugin_credentials.outputs.github_token }}",
			"${{ steps.fetch-token.outputs.my-token }}",
			"${{ env.GH_TOKEN }}",
		} {
			t.Run(token, func(t *testing.T) {
				cfg, err := Decode([]any{
					map[string]any{
						"plugin":       "octo-org/private-plugin@main",
						"github-token": token,
					},
				})
				require.NoError(t, err)
				require.Len(t, cfg.References, 1)
				assert.Equal(t, token, cfg.References[0].GitHubToken)
			})
		}
	})

	t.Run("rejects unsupported runtime github-token expressions", func(t *testing.T) {
		for _, token := range []string{
			"${{ github.token }}",
			"${{ github.event.issue.body }}",
			"${{ inputs.plugin_token }}",
			"${{ vars.PLUGIN_TOKEN }}",
			"${{ env.GH_TOKEN || secrets.GITHUB_TOKEN }}",
			"${{ steps.credentials.token }}",
			"${{ steps.credentials.outputs }}",
			"${{ env. }}",
		} {
			t.Run(token, func(t *testing.T) {
				_, err := Decode([]any{
					map[string]any{
						"plugin":       "octo-org/private-plugin@main",
						"github-token": token,
					},
				})
				require.ErrorContains(t, err, "plugins[0].github-token must be a valid GitHub token expression")
			})
		}
	})

	t.Run("rejects invalid structure and object fields", func(t *testing.T) {
		tests := []struct {
			name    string
			section any
			wantErr string
		}{
			{
				name:    "non-array",
				section: "not-an-array",
				wantErr: "plugins must be an array",
			},
			{
				name:    "non-string non-object entry",
				section: []any{42},
				wantErr: "plugins[0] must be a string or object",
			},
			{
				name:    "empty object",
				section: []any{map[string]any{}},
				wantErr: "plugins[0] must include a non-empty plugin field",
			},
			{
				name:    "missing plugin field",
				section: []any{map[string]any{"github-token": "${{ secrets.PRIVATE_PLUGIN_TOKEN }}"}},
				wantErr: "plugins[0].plugin is required",
			},
			{
				name:    "non-string plugin field",
				section: []any{map[string]any{"plugin": 123}},
				wantErr: "plugins[0].plugin must be a string",
			},
			{
				name:    "empty plugin field",
				section: []any{map[string]any{"plugin": "   "}},
				wantErr: "plugins[0].plugin must be a non-empty string",
			},
			{
				name: "unknown object field",
				section: []any{map[string]any{
					"plugin": "octo-org/private-plugin@main",
					"bogus":  "value",
				}},
				wantErr: "plugins[0].bogus is not supported",
			},
			{
				name: "github-token and github-app mutually exclusive",
				section: []any{map[string]any{
					"plugin":       "octo-org/private-plugin@main",
					"github-token": "${{ secrets.PRIVATE_PLUGIN_TOKEN }}",
					"github-app": map[string]any{
						"client-id":   "${{ vars.PLUGIN_APP_CLIENT_ID }}",
						"private-key": "${{ secrets.PLUGIN_APP_PRIVATE_KEY }}",
					},
				}},
				wantErr: "mutually exclusive",
			},
			{
				name: "non-string github-token",
				section: []any{map[string]any{
					"plugin":       "octo-org/private-plugin@main",
					"github-token": 123,
				}},
				wantErr: "plugins[0].github-token must be a string",
			},
			{
				name: "non-object github-app",
				section: []any{map[string]any{
					"plugin":     "octo-org/private-plugin@main",
					"github-app": "not-an-object",
				}},
				wantErr: "plugins[0].github-app must be an object",
			},
			{
				name: "github-app missing private-key",
				section: []any{map[string]any{
					"plugin":     "octo-org/private-plugin@main",
					"github-app": map[string]any{"client-id": "${{ vars.PLUGIN_APP_CLIENT_ID }}"},
				}},
				wantErr: "plugins[0].github-app must include non-empty client-id/app-id and private-key",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(tc.section)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("rejects invalid plugin specs", func(t *testing.T) {
		tests := []struct {
			name    string
			plugin  string
			wantErr string
		}{
			{name: "missing ref", plugin: "octo-org/agent-plugin", wantErr: "expected owner/repository[/path]@ref"},
			{name: "empty ref", plugin: "octo-org/agent-plugin@", wantErr: "expected owner/repository[/path]@ref"},
			{name: "local path", plugin: "./plugins/example", wantErr: "expected owner/repository[/path]@ref"},
			{name: "expression", plugin: "${{ inputs.plugin }}", wantErr: "expected owner/repository[/path]@ref"},
			{name: "truncated SHA", plugin: "octo-org/agent-plugin@1f181b3", wantErr: "truncated or malformed commit SHA"},
			{name: "unsafe ref", plugin: "octo-org/agent-plugin@main..next", wantErr: "unsupported characters"},
			{name: "path traversal segment", plugin: "octo-org/agent-plugin/../evil@main", wantErr: "must not contain '.' or '..' segments"},
			{name: "current-dir traversal segment", plugin: "octo-org/agent-plugin/./evil@main", wantErr: "must not contain '.' or '..' segments"},
			{name: "uppercase SHA", plugin: "octo-org/agent-plugin@" + strings.ToUpper(testPluginSHA), wantErr: "must be lowercase hexadecimal"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode([]any{tc.plugin})
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})
}

func TestResolveOrderingAcrossImports(t *testing.T) {
	t.Parallel()

	mainCfg, err := Decode([]any{
		map[string]any{
			"plugin":       "org/main-obj@v1",
			"github-token": "${{ secrets.MAIN_TOKEN }}",
		},
		"org/main-str@v1",
	})
	require.NoError(t, err)

	imp1, err := Decode([]any{
		map[string]any{
			"plugin":       "org/imp1-obj@v1",
			"github-token": "${{ secrets.IMP1_TOKEN }}",
		},
		"org/imp1-str@v1",
	})
	require.NoError(t, err)

	imp2, err := Decode([]any{
		"org/imp2-str@v1",
		// Object entry without credentials must still land in the imported-object group.
		map[string]any{"plugin": "org/imp2-obj-no-auth@v1"},
	})
	require.NoError(t, err)

	resolved, err := Resolve(mainCfg, []Config{imp1, imp2}, Options{
		EngineID:       "copilot",
		EngineSupports: true,
	})
	require.NoError(t, err)

	assert.Equal(t, []string{
		"org/main-obj@v1",
		"org/main-str@v1",
		"org/imp1-str@v1",
		"org/imp2-str@v1",
		"org/imp1-obj@v1",
		"org/imp2-obj-no-auth@v1",
	}, resolved.Strings())
}

func TestResolveVersionMergingAndConflicts(t *testing.T) {
	t.Parallel()

	opts := Options{EngineID: "copilot", EngineSupports: true}

	t.Run("merges overlapping compatible versions preserving first-seen position", func(t *testing.T) {
		mainCfg, err := Decode([]any{
			"octo-org/agent-plugin@v1.2.0",
			"octo-org/another-plugin@main",
		})
		require.NoError(t, err)
		impCfg, err := Decode([]any{
			"octo-org/agent-plugin@v1.3.0",
			"octo-org/agent-plugin@v1",
		})
		require.NoError(t, err)

		resolved, err := Resolve(mainCfg, []Config{impCfg}, opts)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"octo-org/agent-plugin@v1.3.0",
			"octo-org/another-plugin@main",
		}, resolved.Strings())
	})

	t.Run("merges three overlapping versions to highest", func(t *testing.T) {
		cfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.0.0"},
			{Plugin: "org/plugin@v1.3.0"},
			{Plugin: "org/plugin@v1.2.0"},
		}}
		resolved, err := Resolve(cfg, nil, opts)
		require.NoError(t, err)
		assert.Equal(t, []string{"org/plugin@v1.3.0"}, resolved.Strings())
	})

	t.Run("rejects incompatible semantic versions", func(t *testing.T) {
		cfg := Config{References: []Reference{
			{Plugin: "octo-org/agent-plugin@v1"},
			{Plugin: "octo-org/agent-plugin@v2"},
		}}
		_, err := Resolve(cfg, nil, opts)
		require.ErrorContains(t, err, `plugin "octo-org/agent-plugin" is declared with incompatible semantic versions "v1" and "v2"`)
	})

	t.Run("rejects conflicting non-semver refs", func(t *testing.T) {
		cfg := Config{References: []Reference{
			{Plugin: "octo-org/agent-plugin@main"},
			{Plugin: "octo-org/agent-plugin@stable"},
		}}
		_, err := Resolve(cfg, nil, opts)
		require.ErrorContains(t, err, `plugin "octo-org/agent-plugin" is declared with conflicting refs "main" and "stable"`)
	})
}

func TestResolveCredentialMergingAndConflicts(t *testing.T) {
	t.Parallel()

	opts := Options{EngineID: "copilot", EngineSupports: true}

	t.Run("preserves auth when higher compatible version has none", func(t *testing.T) {
		mainCfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.2.0", GitHubToken: "${{ secrets.ORG_PLUGIN_TOKEN }}"},
		}}
		impCfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.3.0"},
		}}

		resolved, err := Resolve(mainCfg, []Config{impCfg}, opts)
		require.NoError(t, err)
		require.Len(t, resolved.References, 1)
		assert.Equal(t, "org/plugin@v1.3.0", resolved.References[0].Plugin)
		assert.Equal(t, "${{ secrets.ORG_PLUGIN_TOKEN }}", resolved.References[0].GitHubToken)
	})

	t.Run("adopts credential from later imported object entry without mutating caller", func(t *testing.T) {
		mainCfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.2.0"},
		}}
		app := &githubapp.Config{
			AppID:      "${{ vars.APP_ID }}",
			PrivateKey: "${{ secrets.APP_KEY }}",
		}
		impCfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.2.0", GitHubApp: app},
		}}

		resolved, err := Resolve(mainCfg, []Config{impCfg}, opts)
		require.NoError(t, err)
		require.Len(t, resolved.References, 1)
		require.NotNil(t, resolved.References[0].GitHubApp)
		assert.Equal(t, app, resolved.References[0].GitHubApp)
		assert.NotSame(t, app, resolved.References[0].GitHubApp)
		assert.Nil(t, mainCfg.References[0].GitHubApp)
	})

	t.Run("deduplicates identical credentials", func(t *testing.T) {
		cfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.2.0", GitHubToken: "${{ secrets.SHARED_TOKEN }}"},
			{Plugin: "org/plugin@v1.3.0", GitHubToken: "${{ secrets.SHARED_TOKEN }}"},
		}}

		resolved, err := Resolve(cfg, nil, opts)
		require.NoError(t, err)
		require.Len(t, resolved.References, 1)
		assert.Equal(t, "org/plugin@v1.3.0", resolved.References[0].Plugin)
		assert.Equal(t, "${{ secrets.SHARED_TOKEN }}", resolved.References[0].GitHubToken)
	})

	t.Run("rejects conflicting github-token credentials", func(t *testing.T) {
		cfg := Config{References: []Reference{
			{Plugin: "org/plugin@v1.2.0", GitHubToken: "${{ secrets.TOKEN_A }}"},
			{Plugin: "org/plugin@v1.3.0", GitHubToken: "${{ secrets.TOKEN_B }}"},
		}}
		_, err := Resolve(cfg, nil, opts)
		require.ErrorContains(t, err, `plugin "org/plugin" is declared with conflicting github-token/github-app credentials`)
	})

	t.Run("rejects conflicting token vs github-app credentials on identical ref", func(t *testing.T) {
		cfg := Config{References: []Reference{
			{Plugin: "org/plugin@main", GitHubToken: "${{ secrets.TOKEN_A }}"},
			{Plugin: "org/plugin@main", GitHubApp: &githubapp.Config{
				AppID:      "${{ vars.APP_ID }}",
				PrivateKey: "${{ secrets.APP_KEY }}",
			}},
		}}
		_, err := Resolve(cfg, nil, opts)
		require.ErrorContains(t, err, `plugin "org/plugin" is declared with conflicting github-token/github-app credentials`)
	})
}

func TestResolveEngineSupport(t *testing.T) {
	t.Parallel()

	t.Run("allows empty plugins on unsupported engine", func(t *testing.T) {
		resolved, err := Resolve(Config{}, nil, Options{EngineID: "gemini", EngineSupports: false})
		require.NoError(t, err)
		assert.False(t, resolved.Enabled())
	})

	t.Run("rejects plugins on unsupported engine with expected message", func(t *testing.T) {
		cfg := Config{References: []Reference{{Plugin: "octo-org/agent-plugin@" + testPluginSHA}}}
		_, err := Resolve(cfg, nil, Options{EngineID: "gemini", EngineSupports: false})
		require.ErrorContains(t, err, `plugins are not supported by engine "gemini"; remove the plugins field or use an engine with Agent Plugins support. See: `+string(constants.DocsEnginesURL))
	})
}

func TestDecodeRelaxed(t *testing.T) {
	t.Parallel()

	t.Run("ignores non-array metadata and empty or non-entry items", func(t *testing.T) {
		cfg, err := DecodeRelaxed(map[string]any{"enabled": true})
		require.NoError(t, err)
		assert.False(t, cfg.Enabled())

		cfg, err = DecodeRelaxed([]any{
			"", 42,
			map[string]any{"name": "eslint-plugin-react"},
			map[string]any{"plugin": 42},
			map[string]any{"plugin": " "},
			"octo-org/agent-plugin@main",
			map[string]any{"plugin": "octo-org/other-plugin@main"},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"octo-org/agent-plugin@main", "octo-org/other-plugin@main"}, cfg.Strings())
	})

	t.Run("still validates surviving entries strictly", func(t *testing.T) {
		_, err := DecodeRelaxed([]any{"octo-org/agent-plugin@1f181b3"})
		require.ErrorContains(t, err, "truncated or malformed commit SHA")
		_, err = DecodeRelaxed([]any{map[string]any{"plugin": "octo-org/agent-plugin@main", "github-token": false}})
		require.ErrorContains(t, err, "github-token must be a string")
	})
}
