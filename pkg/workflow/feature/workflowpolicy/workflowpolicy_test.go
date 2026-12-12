//go:build !integration

package workflowpolicy

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode_ValidValues(t *testing.T) {
	t.Parallel()

	t.Run("zero section produces zero config", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(Section{})
		require.NoError(t, err)
		assert.Nil(t, cfg.Strict)
		assert.Nil(t, cfg.Features)
		assert.False(t, cfg.InlinedImports)
		assert.Empty(t, cfg.Docs)
		assert.Equal(t, DockerImagePullPolicyDefault, cfg.DockerImagePullPolicy)
		assert.Nil(t, cfg.GitHubApp)
		assert.False(t, cfg.SamplesEnabled())
	})

	t.Run("all fields decoded and trimmed without mutating caller map", func(t *testing.T) {
		t.Parallel()
		inputFeatures := map[string]any{
			"samples":    true,
			"action-tag": "v1.2.3",
		}
		cfg, err := Decode(Section{
			Strict:                false,
			Features:              inputFeatures,
			InlinedImports:        true,
			Metadata:              map[string]any{"docs": "  https://docs.example.com/guide  ", "owner": "team"},
			DockerImagePullPolicy: "never",
			GitHubApp: map[string]any{
				"client-id":   "${{ vars.APP_ID }}",
				"private-key": "${{ secrets.APP_KEY }}",
				"owner":       "octo",
			},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.Strict)
		assert.False(t, *cfg.Strict)
		assert.Equal(t, map[string]any{"samples": true, "action-tag": "v1.2.3"}, cfg.Features)
		assert.True(t, cfg.SamplesEnabled())
		assert.True(t, cfg.InlinedImports)
		assert.Equal(t, "https://docs.example.com/guide", cfg.Docs)
		assert.Equal(t, DockerImagePullPolicyNever, cfg.DockerImagePullPolicy)
		require.NotNil(t, cfg.GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", cfg.GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.APP_KEY }}", cfg.GitHubApp.PrivateKey)
		assert.Equal(t, "octo", cfg.GitHubApp.Owner)

		// Mutating caller map must not affect decoded features.
		inputFeatures["samples"] = false
		assert.True(t, cfg.SamplesEnabled())
	})

	t.Run("string maps supported for metadata and github-app", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(Section{
			Metadata: map[string]string{"docs": "https://docs.example.com/map"},
			GitHubApp: map[string]string{
				"app-id":      "12345",
				"private-key": "pem-key",
			},
			DockerImagePullPolicy: "always",
		})
		require.NoError(t, err)
		assert.Equal(t, "https://docs.example.com/map", cfg.Docs)
		assert.Equal(t, DockerImagePullPolicyAlways, cfg.DockerImagePullPolicy)
		require.NotNil(t, cfg.GitHubApp)
		assert.Equal(t, "12345", cfg.GitHubApp.AppID)
		assert.Equal(t, "pem-key", cfg.GitHubApp.PrivateKey)
	})

	t.Run("incomplete github-app decodes to nil", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(Section{
			GitHubApp: map[string]any{"client-id": "${{ vars.APP_ID }}"},
		})
		require.NoError(t, err)
		assert.Nil(t, cfg.GitHubApp)
	})

	t.Run("empty features map preserved as non-nil empty map", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(Section{Features: map[string]any{}})
		require.NoError(t, err)
		assert.NotNil(t, cfg.Features)
		assert.Empty(t, cfg.Features)
	})
}

func TestDecode_ValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		section Section
		wantErr string
	}{
		{
			name:    "non-bool strict",
			section: Section{Strict: "yes"},
			wantErr: "strict must be a boolean",
		},
		{
			name:    "non-object features",
			section: Section{Features: "not-a-map"},
			wantErr: "features must be an object",
		},
		{
			name:    "non-bool inlined-imports",
			section: Section{InlinedImports: "true"},
			wantErr: "inlined-imports must be a boolean",
		},
		{
			name:    "non-object metadata",
			section: Section{Metadata: []string{"docs"}},
			wantErr: "metadata must be an object",
		},
		{
			name:    "non-string metadata.docs",
			section: Section{Metadata: map[string]any{"docs": 42}},
			wantErr: "metadata.docs must be a string",
		},
		{
			name:    "non-string docker-image-pull-policy",
			section: Section{DockerImagePullPolicy: true},
			wantErr: "docker-image-pull-policy must be a string",
		},
		{
			name:    "invalid docker-image-pull-policy value",
			section: Section{DockerImagePullPolicy: "if-not-present"},
			wantErr: `docker-image-pull-policy must be "always" or "never"`,
		},
		{
			name:    "non-object github-app",
			section: Section{GitHubApp: "not-an-object"},
			wantErr: "github-app has an unsupported type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Decode(tt.section)
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestResolve_StrictPrecedence(t *testing.T) {
	t.Parallel()

	assert.True(t, (Resolved{}).Strict(), "zero-value Resolved should default to strict mode enabled")

	tests := []struct {
		name              string
		frontmatterStrict *bool
		opts              Options
		wantStrict        bool
	}{
		{
			name:              "CLI strict overrides frontmatter false",
			frontmatterStrict: new(false),
			opts:              Options{CLIStrict: true},
			wantStrict:        true,
		},
		{
			name:              "repo aw.json strict overrides frontmatter false",
			frontmatterStrict: new(false),
			opts:              Options{RepoStrict: true},
			wantStrict:        true,
		},
		{
			name:              "frontmatter strict false disables strict when CLI and repo are false",
			frontmatterStrict: new(false),
			opts:              Options{},
			wantStrict:        false,
		},
		{
			name:              "frontmatter strict true keeps strict enabled",
			frontmatterStrict: new(true),
			opts:              Options{},
			wantStrict:        true,
		},
		{
			name:              "unset strict defaults to true",
			frontmatterStrict: nil,
			opts:              Options{},
			wantStrict:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resolved := Resolve(Config{Strict: tt.frontmatterStrict}, nil, tt.opts)
			assert.Equal(t, tt.wantStrict, resolved.Strict())
		})
	}
}

func TestResolve_FeaturesMergingAndMainSeparation(t *testing.T) {
	t.Parallel()

	t.Run("no imports preserves main features", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(Config{
			Features: map[string]any{"feature1": true, "feature2": false},
		}, nil, Options{})
		assert.Equal(t, map[string]any{"feature1": true, "feature2": false}, resolved.Features)
		assert.Equal(t, map[string]any{"feature1": true, "feature2": false}, resolved.MainFeatures)
	})

	t.Run("nil main features with imports merges imports while keeping MainFeatures nil", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(Config{}, []Config{
			{Features: map[string]any{
				"dangerously-allow-pull-request-target-forks-all": true,
				"feature1": "enabled",
			}},
		}, Options{})
		assert.Nil(t, resolved.MainFeatures, "imported feature flags must never appear in MainFeatures")
		assert.Equal(t, map[string]any{
			"dangerously-allow-pull-request-target-forks-all": true,
			"feature1": "enabled",
		}, resolved.Features)
	})

	t.Run("main wins over imports and first import wins on conflicts", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(Config{
			Features: map[string]any{
				"shared-feature": "top-level",
				"top-only":       true,
				"bool-override":  false,
			},
		}, []Config{
			{Features: map[string]any{
				"shared-feature": "first-import",
				"bool-override":  true,
				"conflict":       "first",
				"int-feature":    42,
				"float-feature":  3.14,
				"nil-feature":    nil,
				"array-feature":  []any{"a", "b"},
				"map-feature":    map[string]any{"nested": "value"},
			}},
			{Features: map[string]any{
				"conflict":  "second",
				"second-ok": true,
			}},
		}, Options{})

		assert.Equal(t, map[string]any{
			"shared-feature": "top-level",
			"top-only":       true,
			"bool-override":  false,
		}, resolved.MainFeatures)
		assert.Equal(t, "top-level", resolved.Features["shared-feature"])
		assert.Equal(t, true, resolved.Features["top-only"])
		assert.Equal(t, false, resolved.Features["bool-override"])
		assert.Equal(t, "first", resolved.Features["conflict"])
		assert.Equal(t, true, resolved.Features["second-ok"])
		assert.Equal(t, 42, resolved.Features["int-feature"])
		assert.InDelta(t, 3.14, resolved.Features["float-feature"], 0.001)
		assert.Nil(t, resolved.Features["nil-feature"])
		assert.Equal(t, []any{"a", "b"}, resolved.Features["array-feature"])
		assert.Equal(t, map[string]any{"nested": "value"}, resolved.Features["map-feature"])

		// MainFeatures and Features must not alias each other.
		resolved.Features["top-only"] = false
		assert.Equal(t, true, resolved.MainFeatures["top-only"])
	})
}

func TestResolve_SamplesReplay(t *testing.T) {
	t.Parallel()

	assert.True(t, Resolve(Config{}, nil, Options{CLIUseSamples: true}).UseSamples)
	assert.True(t, Resolve(Config{Features: map[string]any{"samples": true}}, nil, Options{}).UseSamples)
	assert.True(t, Resolve(Config{}, []Config{{Features: map[string]any{"samples": true}}}, Options{}).UseSamples)
	assert.True(t, Resolve(
		Config{Features: map[string]any{"samples": false}},
		[]Config{{Features: map[string]any{"samples": true}}},
		Options{},
	).UseSamples, "imported features.samples: true enables replay even when main sets samples: false")
	assert.True(t, Resolve(
		Config{},
		[]Config{
			{Features: map[string]any{"samples": false}},
			{Features: map[string]any{"samples": true}},
		},
		Options{},
	).UseSamples, "later import features.samples: true enables replay even when an earlier import sets samples: false")
	assert.False(t, Resolve(Config{Features: map[string]any{"samples": "true"}}, nil, Options{}).UseSamples)
}

func TestResolve_DocsAndGitHubAppPrecedence(t *testing.T) {
	t.Parallel()

	firstApp := &githubapp.Config{AppID: "first-id", PrivateKey: "first-key"}
	secondApp := &githubapp.Config{AppID: "second-id", PrivateKey: "second-key"}
	mainApp := &githubapp.Config{AppID: "main-id", PrivateKey: "main-key"}
	incompleteApp := &githubapp.Config{AppID: "only-id"}

	t.Run("main docs and github-app win over imports", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(
			Config{
				Docs:                  "https://docs.example.com/main",
				GitHubApp:             mainApp,
				InlinedImports:        true,
				DockerImagePullPolicy: DockerImagePullPolicyNever,
			},
			[]Config{
				{
					Docs:                  "https://docs.example.com/first",
					GitHubApp:             firstApp,
					InlinedImports:        false,
					DockerImagePullPolicy: DockerImagePullPolicyAlways,
				},
			},
			Options{},
		)
		assert.Equal(t, "https://docs.example.com/main", resolved.Docs)
		assert.Equal(t, mainApp, resolved.GitHubApp)
		assert.True(t, resolved.InlinedImports)
		assert.Equal(t, DockerImagePullPolicyNever, resolved.DockerImagePullPolicy)
	})

	t.Run("first valid import provides docs and github-app fallback; main-only fields stay main-only", func(t *testing.T) {
		t.Parallel()
		resolved := Resolve(
			Config{GitHubApp: incompleteApp},
			[]Config{
				{
					Docs:                  "",
					GitHubApp:             incompleteApp,
					InlinedImports:        true,
					DockerImagePullPolicy: DockerImagePullPolicyNever,
				},
				{Docs: "https://docs.example.com/first", GitHubApp: firstApp},
				{Docs: "https://docs.example.com/second", GitHubApp: secondApp},
			},
			Options{},
		)
		assert.Equal(t, "https://docs.example.com/first", resolved.Docs)
		assert.Equal(t, firstApp, resolved.GitHubApp)
		assert.False(t, resolved.InlinedImports, "inlined-imports is main-workflow-only")
		assert.Equal(t, DockerImagePullPolicyDefault, resolved.DockerImagePullPolicy, "docker-image-pull-policy is main-workflow-only")
	})
}
