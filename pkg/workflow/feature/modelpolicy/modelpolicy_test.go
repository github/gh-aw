//go:build !integration

package modelpolicy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode_MainWorkflow(t *testing.T) {
	t.Run("zero section produces zero config", func(t *testing.T) {
		cfg := Decode(Section{})
		require.NoError(t, cfg.Validate())
		assert.Equal(t, Config{}, cfg)
	})

	t.Run("decodes aliases, policy, providers, default pricing, model, and model-routing", func(t *testing.T) {
		cfg := Decode(Section{
			HasModels: true,
			Models: map[string]any{
				"fast":    []any{"copilot/gpt-5-mini", ""},
				"":        []any{"copilot/gpt-5"},
				"allowed": []any{"gpt-5", 123, ""},
				"blocked": []any{"claude-opus", false},
				"providers": map[string]any{
					"openai": map[string]any{
						"models": map[string]any{
							"gpt-5": map[string]any{"cost": map[string]any{"input": 1.5}},
						},
					},
				},
				"default-ai-credits-pricing": map[string]any{
					"input":       2,
					"output":      10.5,
					"cache_read":  0.25,
					"cache_write": 1.25,
					"reasoning":   4.0,
				},
			},
			HasModelRouting: true,
			ModelRouting: map[string]any{
				"allowed-models": []any{"gpt-5.6-luna"},
				"adaptive":       true,
			},
			HasModel: true,
			Model:    "router/balanced",
		})
		require.NoError(t, cfg.Validate())
		assert.Equal(t, map[string][]string{
			"fast": {"copilot/gpt-5-mini"},
			"":     {"copilot/gpt-5"},
		}, cfg.Aliases)
		assert.True(t, cfg.HasDefaultAlias)
		assert.Equal(t, []string{"gpt-5"}, cfg.Allowed)
		assert.Equal(t, []string{"claude-opus"}, cfg.Blocked)
		require.Contains(t, cfg.Providers, "openai")
		require.NotNil(t, cfg.DefaultPricing)
		assert.InDelta(t, 2.0, cfg.DefaultPricing.Input, 1e-9)
		assert.InDelta(t, 10.5, cfg.DefaultPricing.Output, 1e-9)
		require.NotNil(t, cfg.DefaultPricing.CachedInput)
		assert.InDelta(t, 0.25, *cfg.DefaultPricing.CachedInput, 1e-9)
		require.NotNil(t, cfg.DefaultPricing.CacheWrite)
		assert.InDelta(t, 1.25, *cfg.DefaultPricing.CacheWrite, 1e-9)
		require.NotNil(t, cfg.DefaultPricing.Reasoning)
		assert.InDelta(t, 4.0, *cfg.DefaultPricing.Reasoning, 1e-9)
		assert.True(t, cfg.ModelDeclared)
		assert.Equal(t, "router/balanced", cfg.Model)
		assert.True(t, cfg.RoutingDeclared)
		assert.False(t, cfg.RouterDisabled)
		assert.True(t, cfg.ShortlistDeclared)
		assert.Equal(t, []string{"gpt-5.6-luna"}, cfg.Shortlist)
		require.NotNil(t, cfg.Adaptive)
		assert.True(t, *cfg.Adaptive)
	})

	t.Run("adaptive-only model-routing does not declare a routing choice", func(t *testing.T) {
		cfg := Decode(Section{
			HasModelRouting: true,
			ModelRouting:    map[string]any{"adaptive": false},
		})
		require.NoError(t, cfg.Validate())
		assert.False(t, cfg.RoutingDeclared)
		assert.False(t, cfg.RouterDisabled)
		require.NotNil(t, cfg.Adaptive)
		assert.False(t, *cfg.Adaptive)
	})

	t.Run("model-routing false declares routing choice and opt-out", func(t *testing.T) {
		cfg := Decode(Section{
			HasModelRouting: true,
			ModelRouting:    false,
		})
		require.NoError(t, cfg.Validate())
		assert.True(t, cfg.RoutingDeclared)
		assert.True(t, cfg.RouterDisabled)
	})

	t.Run("records validation errors for invalid main shapes", func(t *testing.T) {
		cfg := Decode(Section{HasModels: true, Models: []any{"bad"}})
		require.ErrorContains(t, cfg.ValidatePolicy(), "models must be an object")

		cfg = Decode(Section{HasModel: true, Model: 42})
		require.ErrorContains(t, cfg.ValidatePolicy(), "model must be a string")

		cfg = Decode(Section{HasModelRouting: true, ModelRouting: map[string]any{"adaptive": "yes"}})
		require.NoError(t, cfg.ValidatePolicy())
		require.ErrorContains(t, cfg.ValidateAdaptive(), "model-routing.adaptive")
		require.ErrorContains(t, cfg.ValidateAdaptive(), "expected a boolean")
	})

	t.Run("normalizes provider numeric values through JSON", func(t *testing.T) {
		cfg := Decode(Section{
			HasModels: true,
			Models: map[string]any{
				"providers": map[string]any{
					"openai": map[string]any{
						"models": map[string]any{
							"gpt-5": map[string]any{"cost": map[string]any{"input": int64(9007199254740993)}},
						},
					},
				},
			},
		})
		require.NoError(t, cfg.Validate())
		cost := cfg.Providers["openai"].(map[string]any)["models"].(map[string]any)["gpt-5"].(map[string]any)["cost"].(map[string]any)
		assert.IsType(t, float64(0), cost["input"])
		assert.InDelta(t, float64(9007199254740992), cost["input"], 0)
	})
}

func TestDecodeImport_WarningsAndSanitization(t *testing.T) {
	t.Run("invalid models object warns and skips", func(t *testing.T) {
		cfg := DecodeImport(Section{HasModels: true, Models: []any{"not-an-object"}}, "import-d.md")
		assert.Empty(t, cfg.Allowed)
		assert.Empty(t, cfg.Providers)
		require.NotEmpty(t, cfg.Warnings)
		assert.Contains(t, strings.Join(cfg.Warnings, "\n"), "models field is not a valid object")
	})

	t.Run("invalid policy, providers, and default pricing warn and sanitize", func(t *testing.T) {
		cfg := DecodeImport(Section{
			HasModels: true,
			Models: map[string]any{
				"allowed":                    "gpt-5",
				"blocked":                    []any{"gpt-5-pro", 123, ""},
				"default-ai-credits-pricing": "not-an-object",
				"providers": map[string]any{
					"allowed": []any{"gpt-5"},
					"openai": map[string]any{
						"models": map[string]any{"gpt-5": map[string]any{"cost": map[string]any{"input": "1e-6"}}},
					},
				},
			},
		}, "import-e.md")

		assert.Empty(t, cfg.Allowed)
		assert.Equal(t, []string{"gpt-5-pro"}, cfg.Blocked)
		assert.Nil(t, cfg.DefaultPricing)
		require.Contains(t, cfg.Providers, "openai")
		assert.NotContains(t, cfg.Providers, "allowed")

		warnings := strings.Join(cfg.Warnings, "\n")
		assert.Contains(t, warnings, "models.allowed must be an array")
		assert.Contains(t, warnings, "models.blocked contains a non-string entry")
		assert.Contains(t, warnings, "models.blocked contains an empty string entry")
		assert.Contains(t, warnings, "models.providers.allowed is reserved for policy")
		assert.Contains(t, cfg.InvalidDefaultPricingWarning, "models.default-ai-credits-pricing must be an object")
	})

	t.Run("non-JSON-serializable imported models block is skipped silently", func(t *testing.T) {
		cfg := DecodeImport(Section{
			HasModels: true,
			Models:    map[string]any{"providers": map[string]any{"bad": func() {}}},
		}, "relaxed.md")
		assert.Empty(t, cfg.Providers)
		assert.Empty(t, cfg.Warnings)
	})

	t.Run("first-wins default pricing suppresses malformed warning from later imports", func(t *testing.T) {
		first := DecodeImport(Section{
			HasModels: true,
			Models: map[string]any{
				"default-ai-credits-pricing": map[string]any{"input": 5.0, "output": 25.0},
			},
		}, "first.md")
		second := DecodeImport(Section{
			HasModels: true,
			Models: map[string]any{
				"default-ai-credits-pricing": "not-an-object",
			},
		}, "second.md")

		resolved, err := Resolve(Config{}, []ImportEntry{
			{Path: "first.md", Config: first},
			{Path: "second.md", Config: second},
		}, ResolveOptions{})
		require.NoError(t, err)
		require.NotNil(t, resolved.DefaultPricing)
		assert.InDelta(t, 5.0, resolved.DefaultPricing.Input, 1e-9)
		assert.Empty(t, resolved.Warnings, "later malformed pricing must not warn after a valid first import")

		// Reversed order still warns before the valid second import.
		reversed, err := Resolve(Config{}, []ImportEntry{
			{Path: "second.md", Config: second},
			{Path: "first.md", Config: first},
		}, ResolveOptions{})
		require.NoError(t, err)
		require.NotNil(t, reversed.DefaultPricing)
		require.Len(t, reversed.Warnings, 1)
		assert.Contains(t, reversed.Warnings[0], "models.default-ai-credits-pricing must be an object")
	})
}

func TestResolve_AliasPrecedence(t *testing.T) {
	builtins := map[string][]string{
		"opus":   {"copilot/builtin-opus"},
		"sonnet": {"copilot/builtin-sonnet"},
	}

	t.Run("no user aliases returns builtin map directly", func(t *testing.T) {
		resolved, err := Resolve(Config{}, nil, ResolveOptions{BuiltinAliases: builtins})
		require.NoError(t, err)
		assert.Equal(t, builtins, resolved.Aliases)
		assert.False(t, resolved.HasCustomAlias("auto"))
	})

	t.Run("builtin then first import wins then main wins", func(t *testing.T) {
		imp1 := ImportEntry{
			Path:   "first.md",
			Config: Config{Aliases: map[string][]string{"opus": {"copilot/imp1-opus"}, "team": {"copilot/imp1-team"}, "auto": {"copilot/imp1-auto"}}},
		}
		imp2 := ImportEntry{
			Path:   "second.md",
			Config: Config{Aliases: map[string][]string{"opus": {"copilot/imp2-opus"}, "team": {"copilot/imp2-team"}, "extra": {"copilot/imp2-extra"}}},
		}
		main := Config{
			Aliases: map[string][]string{"opus": {"copilot/main-opus"}},
		}

		resolved, err := Resolve(main, []ImportEntry{imp1, imp2}, ResolveOptions{BuiltinAliases: builtins})
		require.NoError(t, err)
		assert.Equal(t, []string{"copilot/main-opus"}, resolved.Aliases["opus"])
		assert.Equal(t, []string{"copilot/imp1-team"}, resolved.Aliases["team"])
		assert.Equal(t, []string{"copilot/imp2-extra"}, resolved.Aliases["extra"])
		assert.Equal(t, []string{"copilot/builtin-sonnet"}, resolved.Aliases["sonnet"])
		assert.True(t, resolved.HasCustomAlias("auto"))
		// Builtin map must not be mutated.
		assert.Equal(t, []string{"copilot/builtin-opus"}, builtins["opus"])
	})
}

func TestResolve_PolicyUnionAndConflicts(t *testing.T) {
	t.Run("unions imports and main and sorts deterministically", func(t *testing.T) {
		resolved, err := Resolve(
			Config{Allowed: []string{"gpt-5"}, Blocked: []string{"gemini-pro"}},
			[]ImportEntry{
				{Path: "a.md", Config: Config{Allowed: []string{"gpt-5", "claude-sonnet"}, Blocked: []string{"gpt-5-pro"}}},
				{Path: "b.md", Config: Config{Allowed: []string{"gpt-5-mini"}, Blocked: []string{"claude-opus"}}},
			},
			ResolveOptions{},
		)
		require.NoError(t, err)
		assert.Equal(t, []string{"claude-sonnet", "gpt-5", "gpt-5-mini"}, resolved.Allowed)
		assert.Equal(t, []string{"claude-opus", "gemini-pro", "gpt-5-pro"}, resolved.Blocked)
	})

	t.Run("blocked exact and bidirectional wildcard win over allowed", func(t *testing.T) {
		resolved, err := Resolve(
			Config{},
			[]ImportEntry{
				{Path: "a.md", Config: Config{
					Allowed: []string{"gpt-5", "claude-opus", "claude-sonnet", "*haiku*"},
					Blocked: []string{"gpt-5", "*opus*", "claude-haiku"},
				}},
			},
			ResolveOptions{},
		)
		require.NoError(t, err)
		assert.Equal(t, []string{"claude-sonnet"}, resolved.Allowed)
		assert.Equal(t, []string{"*opus*", "claude-haiku", "gpt-5"}, resolved.Blocked)
	})
}

func TestResolve_CostOverlaysAndDefaultPricing(t *testing.T) {
	imp1 := ImportEntry{
		Path: "a.md",
		Config: Config{
			Providers: map[string]any{
				"openai": map[string]any{
					"models": map[string]any{
						"gpt-5":      map[string]any{"cost": map[string]any{"input": 1.0}},
						"gpt-5-mini": map[string]any{"cost": map[string]any{"input": 0.1}},
					},
				},
			},
			DefaultPricing: &PricingConfig{Input: 5.0, Output: 25.0},
		},
	}
	imp2 := ImportEntry{
		Path: "b.md",
		Config: Config{
			Providers: map[string]any{
				"openai": map[string]any{
					"models": map[string]any{
						"gpt-5": map[string]any{"cost": map[string]any{"input": 2.0}},
					},
				},
			},
			DefaultPricing: &PricingConfig{Input: 1.0, Output: 2.0},
		},
	}

	resolved, err := Resolve(Config{}, []ImportEntry{imp1, imp2}, ResolveOptions{})
	require.NoError(t, err)

	providers := resolved.Costs["providers"].(map[string]any)
	openaiModels := providers["openai"].(map[string]any)["models"].(map[string]any)
	assert.Equal(t, map[string]any{"cost": map[string]any{"input": 2.0}}, openaiModels["gpt-5"])
	assert.Equal(t, map[string]any{"cost": map[string]any{"input": 0.1}}, openaiModels["gpt-5-mini"])

	// First import wins for default pricing when main omits it.
	require.NotNil(t, resolved.DefaultPricing)
	assert.InDelta(t, 5.0, resolved.DefaultPricing.Input, 1e-9)
	assert.InDelta(t, 25.0, resolved.DefaultPricing.Output, 1e-9)

	// Main default pricing overrides imported default pricing.
	mainPricing := &PricingConfig{Input: 9.0, Output: 18.0}
	resolvedMain, err := Resolve(Config{DefaultPricing: mainPricing}, []ImportEntry{imp1}, ResolveOptions{})
	require.NoError(t, err)
	require.NotNil(t, resolvedMain.DefaultPricing)
	assert.InDelta(t, 9.0, resolvedMain.DefaultPricing.Input, 1e-9)
}

func TestResolve_ShortlistConflictsAndEmpty(t *testing.T) {
	t.Run("single shortlist from import", func(t *testing.T) {
		resolved, err := Resolve(Config{}, []ImportEntry{
			{Path: "a.md", Config: Config{ShortlistDeclared: true, Shortlist: []string{"gpt-5.6-luna"}}},
		}, ResolveOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{"gpt-5.6-luna"}, resolved.RouterShortlist)
	})

	t.Run("conflict between import and main errors", func(t *testing.T) {
		_, err := Resolve(
			Config{ShortlistDeclared: true, Shortlist: []string{"gpt-5.6-luna"}},
			[]ImportEntry{
				{Path: "a.md", Config: Config{ShortlistDeclared: true, Shortlist: []string{"claude-sonnet-4.6"}}},
			},
			ResolveOptions{},
		)
		require.ErrorContains(t, err, "more than one top-level router shortlist is configured")
	})

	t.Run("empty shortlist errors", func(t *testing.T) {
		_, err := Resolve(Config{ShortlistDeclared: true, Shortlist: nil}, nil, ResolveOptions{})
		require.ErrorContains(t, err, "the router shortlist is empty")
	})
}

func TestResolve_ImportFactsAndRouterOptOut(t *testing.T) {
	imports := []ImportEntry{
		{Path: "a.md", Config: DecodeImport(Section{HasModel: true, Model: ""}, "a.md")},
		{Path: "b.md", Config: DecodeImport(Section{HasModel: true, Model: "gpt-5.4"}, "b.md")},
		{Path: "c.md", Config: DecodeImport(Section{HasModelRouting: true, ModelRouting: false}, "c.md")},
	}
	resolved, err := Resolve(Config{}, imports, ResolveOptions{})
	require.NoError(t, err)
	assert.True(t, resolved.ImportedRouterDisabled)
	assert.False(t, resolved.MainRouterDisabled)
	assert.Equal(t, []ImportFact{
		{Path: "a.md", ModelDeclared: true, Model: "", RouterDisabled: false},
		{Path: "b.md", ModelDeclared: true, Model: "gpt-5.4", RouterDisabled: false},
		{Path: "c.md", ModelDeclared: false, Model: "", RouterDisabled: true},
	}, resolved.ImportFacts)
}

func TestResolve_AdaptivePrecedenceAndDryRun(t *testing.T) {
	bTrue := true
	bFalse := false

	tests := []struct {
		name        string
		main        *bool
		imports     []*bool
		repoDefault bool
		want        AdaptiveSetting
	}{
		{name: "off by default", want: AdaptiveSetting{}},
		{name: "repo default", repoDefault: true, want: AdaptiveSetting{Enabled: true, Explicit: false}},
		{name: "import false beats repo default", imports: []*bool{&bFalse, &bTrue}, repoDefault: true, want: AdaptiveSetting{Enabled: false, Explicit: true}},
		{name: "import true opts in", imports: []*bool{&bTrue}, want: AdaptiveSetting{Enabled: true, Explicit: true}},
		{name: "main false beats import true", main: &bFalse, imports: []*bool{&bTrue}, repoDefault: true, want: AdaptiveSetting{Enabled: false, Explicit: true}},
		{name: "main true opts in", main: &bTrue, want: AdaptiveSetting{Enabled: true, Explicit: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var entries []ImportEntry
			for i, imp := range tt.imports {
				entries = append(entries, ImportEntry{
					Path:   string(rune('a'+i)) + ".md",
					Config: Config{Adaptive: imp},
				})
			}
			resolved, err := Resolve(Config{Adaptive: tt.main}, entries, ResolveOptions{RepoAdaptiveRouting: tt.repoDefault})
			require.NoError(t, err)
			assert.Equal(t, tt.want, resolved.AdaptiveSetting)
		})
	}

	t.Run("DryRun suppresses AdaptiveRouting without mutating original", func(t *testing.T) {
		orig := Resolved{AdaptiveRouting: true, Allowed: []string{"gpt-5"}}
		dry := orig.DryRun()
		assert.False(t, dry.AdaptiveRouting)
		assert.True(t, orig.AdaptiveRouting)
		assert.Equal(t, []string{"gpt-5"}, dry.Allowed)
	})
}
