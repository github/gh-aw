//go:build !integration

package dailyaicredits

import (
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("nil returns absent zero config", func(t *testing.T) {
		cfg, err := Decode(nil)
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
	})

	t.Run("scalar numeric, K/M suffix, and expression forms", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input any
			want  string
		}{
			{name: "positive int", input: 5000, want: "5000"},
			{name: "positive int64", input: int64(100000000), want: "100000000"},
			{name: "numeric string", input: "10000", want: "10000"},
			{name: "K suffix", input: "20K", want: "20000"},
			{name: "m suffix", input: "2m", want: "2000000"},
			{name: "expression", input: " ${{ inputs.budget }} ", want: "${{ inputs.budget }}"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg, err := Decode(tc.input)
				require.NoError(t, err)
				assert.True(t, cfg.Present)
				assert.Equal(t, tc.want, cfg.Value)
				assert.False(t, cfg.Disabled)
			})
		}
	})

	t.Run("explicit disable sentinels", func(t *testing.T) {
		for _, input := range []any{-1, "-1", " -1 ", map[string]any{"value": -1}, map[string]any{"value": "-1"}} {
			cfg, err := Decode(input)
			require.NoError(t, err)
			assert.True(t, cfg.Present)
			assert.True(t, cfg.Disabled)
			assert.Empty(t, cfg.Value)
		}
	})

	t.Run("object form decodes all fields", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"value":             "10k",
			"backend":           " repo-memory ",
			"continue-on-error": true,
			"github-app": map[string]any{
				"client-id":   "${{ vars.APP_ID }}",
				"private-key": "${{ secrets.APP_KEY }}",
				"owner":       "octo",
			},
		})
		require.NoError(t, err)
		assert.True(t, cfg.Present)
		assert.Equal(t, "10000", cfg.Value)
		assert.Equal(t, BackendRepoMemory, cfg.Backend)
		assert.True(t, cfg.BackendSet)
		assert.True(t, cfg.ContinueOnError)
		assert.True(t, cfg.ContinueOnErrorSet)
		require.NotNil(t, cfg.GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", cfg.GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.APP_KEY }}", cfg.GitHubApp.PrivateKey)
		assert.Equal(t, "octo", cfg.GitHubApp.Owner)
	})

	t.Run("github-app credential filtering matches existing rules", func(t *testing.T) {
		incomplete, err := Decode(map[string]any{
			"value": 5000,
			"github-app": map[string]any{
				"client-id": "${{ vars.APP_ID }}",
			},
		})
		require.NoError(t, err)
		assert.Nil(t, incomplete.GitHubApp)

		ignoreMissing, err := Decode(map[string]any{
			"value": 5000,
			"github-app": map[string]any{
				"ignore-if-missing": true,
			},
		})
		require.NoError(t, err)
		require.NotNil(t, ignoreMissing.GitHubApp)
		assert.True(t, ignoreMissing.GitHubApp.IgnoreIfMissing)

		ignoreMissingWithCreds, err := Decode(map[string]any{
			"value": 5000,
			"github-app": map[string]any{
				"client-id":         "${{ vars.APP_ID }}",
				"private-key":       "${{ secrets.APP_KEY }}",
				"ignore-if-missing": true,
			},
		})
		require.NoError(t, err)
		require.NotNil(t, ignoreMissingWithCreds.GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", ignoreMissingWithCreds.GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.APP_KEY }}", ignoreMissingWithCreds.GitHubApp.PrivateKey)
		assert.True(t, ignoreMissingWithCreds.GitHubApp.IgnoreIfMissing)
	})

	t.Run("validation errors preserve existing messages", func(t *testing.T) {
		_, err := Decode(map[string]any{"backend": "repo-memory"})
		require.Error(t, err)
		assert.Equal(t, "max-daily-ai-credits object form requires a 'value' field", err.Error())

		_, err = Decode(-2)
		require.Error(t, err)
		assert.Equal(t, "max-daily-ai-credits must be -1 (disable) or a positive integer, got -2", err.Error())

		_, err = Decode(map[string]any{"value": -5})
		require.Error(t, err)
		assert.Equal(t, "max-daily-ai-credits must be -1 (disable) or a positive integer, got -5", err.Error())

		_, err = Decode(map[string]any{"value": 1000, "backend": "unknown"})
		require.Error(t, err)
		assert.Equal(t, `max-daily-ai-credits backend must be "repo-memory", got "unknown"`, err.Error())
	})
}

func TestResolve(t *testing.T) {
	defaultExpr := compilerenv.BuildDefaultMaxDailyAICreditsExpression(constants.DefaultMaxDailyAICredits)

	t.Run("default when unset everywhere", func(t *testing.T) {
		got := Resolve(Config{}, nil)
		assert.Equal(t, defaultExpr, got.Limit)
		assert.False(t, got.Explicit)
		assert.False(t, got.Disabled)
		assert.True(t, got.GuardrailEnabled())
		assert.True(t, got.HasLimit())
		assert.Empty(t, got.Backend)
		assert.False(t, got.ContinueOnError)
		assert.Nil(t, got.GitHubApp)
	})

	t.Run("per-setting precedence between main and first import", func(t *testing.T) {
		mainCfg, err := Decode(5000)
		require.NoError(t, err)
		imp1, err := Decode(map[string]any{
			"value":             10000,
			"backend":           BackendRepoMemory,
			"continue-on-error": true,
			"github-app": map[string]any{
				"client-id":   "${{ vars.IMPORT_APP }}",
				"private-key": "${{ secrets.IMPORT_KEY }}",
			},
		})
		require.NoError(t, err)
		imp2, err := Decode(map[string]any{
			"value":             2000,
			"continue-on-error": false,
		})
		require.NoError(t, err)

		got := Resolve(mainCfg, []Config{{}, imp1, imp2})
		assert.Equal(t, "5000", got.Limit)
		assert.True(t, got.Explicit)
		assert.True(t, got.GuardrailEnabled())
		assert.Equal(t, BackendRepoMemory, got.Backend)
		assert.True(t, got.ContinueOnError)
		assert.Nil(t, got.GitHubApp, "github-app must come only from main")
	})

	t.Run("first import wins even when it omits backend or continue-on-error", func(t *testing.T) {
		imp1, err := Decode(map[string]any{"value": 10000})
		require.NoError(t, err)
		imp2, err := Decode(map[string]any{
			"value":             5000,
			"backend":           BackendRepoMemory,
			"continue-on-error": true,
		})
		require.NoError(t, err)

		got := Resolve(Config{}, []Config{imp1, imp2})
		assert.Equal(t, "10000", got.Limit)
		assert.True(t, got.Explicit)
		assert.Empty(t, got.Backend)
		assert.False(t, got.ContinueOnError)
	})

	t.Run("main explicit false continue-on-error and empty backend override import", func(t *testing.T) {
		mainCfg, err := Decode(map[string]any{
			"value":             5000,
			"backend":           "",
			"continue-on-error": false,
		})
		require.NoError(t, err)
		imp, err := Decode(map[string]any{
			"value":             10000,
			"backend":           BackendRepoMemory,
			"continue-on-error": true,
		})
		require.NoError(t, err)

		got := Resolve(mainCfg, []Config{imp})
		assert.Equal(t, "5000", got.Limit)
		assert.Empty(t, got.Backend)
		assert.False(t, got.ContinueOnError)
	})

	t.Run("main github-app is cloned into resolved config", func(t *testing.T) {
		mainCfg, err := Decode(map[string]any{
			"value": 5000,
			"github-app": map[string]any{
				"client-id":    "${{ vars.MAIN_APP }}",
				"private-key":  "${{ secrets.MAIN_KEY }}",
				"repositories": []any{"repo-a"},
			},
		})
		require.NoError(t, err)

		got := Resolve(mainCfg, nil)
		require.NotNil(t, got.GitHubApp)
		assert.Equal(t, "${{ vars.MAIN_APP }}", got.GitHubApp.AppID)
		assert.NotSame(t, mainCfg.GitHubApp, got.GitHubApp)
	})

	t.Run("disable split between main and import", func(t *testing.T) {
		disableCfg, err := Decode(-1)
		require.NoError(t, err)

		fromMain := Resolve(disableCfg, nil)
		assert.True(t, fromMain.Disabled)
		assert.False(t, fromMain.GuardrailEnabled())
		assert.Empty(t, fromMain.Limit)
		assert.False(t, fromMain.HasLimit())
		assert.True(t, fromMain.Explicit)

		fromImport := Resolve(Config{}, []Config{disableCfg})
		assert.False(t, fromImport.Disabled, "imported -1 keeps guardrail steps wired")
		assert.True(t, fromImport.GuardrailEnabled())
		assert.Empty(t, fromImport.Limit, "imported -1 clears the limit")
		assert.False(t, fromImport.HasLimit())
		assert.True(t, fromImport.Explicit)
	})
}

func TestResolvedValidate(t *testing.T) {
	repoMem := Resolved{Limit: "10000", Explicit: true, Backend: BackendRepoMemory}
	require.NoError(t, repoMem.Validate(true))

	err := repoMem.Validate(false)
	require.Error(t, err)
	assert.Equal(t, `max-daily-ai-credits backend "repo-memory" requires tools.repo-memory`, err.Error())

	noBackend := Resolved{Limit: "10000", Explicit: true}
	require.NoError(t, noBackend.Validate(false))
}

func TestResolvedDryRun(t *testing.T) {
	defaultExpr := compilerenv.BuildDefaultMaxDailyAICreditsExpression(constants.DefaultMaxDailyAICredits)

	for _, tc := range []struct {
		name           string
		resolved       Resolved
		hasPerRunLimit bool
		perRunDisabled bool
		wantOverride   DryRunOverride
	}{
		{
			name:         "explicit daily converts to per-run",
			resolved:     Resolved{Limit: "25", Explicit: true, Backend: BackendRepoMemory, ContinueOnError: true, GitHubApp: &githubapp.Config{AppID: "app"}},
			wantOverride: DryRunOverride{Set: true, Numeric: 25, Raw: "25"},
		},
		{
			name:           "existing positive per-run suppresses override",
			resolved:       Resolved{Limit: "25", Explicit: true},
			hasPerRunLimit: true,
		},
		{
			name:           "disabled per-run replaced by explicit daily",
			resolved:       Resolved{Limit: "25", Explicit: true},
			perRunDisabled: true,
			wantOverride:   DryRunOverride{Set: true, Numeric: 25, Raw: "25"},
		},
		{
			name:         "explicit expression converts without numeric value",
			resolved:     Resolved{Limit: "${{ vars.DAILY_BUDGET }}", Explicit: true},
			wantOverride: DryRunOverride{Set: true, Numeric: 0, Raw: "${{ vars.DAILY_BUDGET }}"},
		},
		{
			name:     "runtime default leaves unset per-run alone",
			resolved: Resolved{Limit: defaultExpr},
		},
		{
			name:           "runtime default bounds disabled per-run with default max",
			resolved:       Resolved{Limit: defaultExpr},
			perRunDisabled: true,
			wantOverride:   DryRunOverride{Set: true, Numeric: constants.DefaultMaxAICredits, Raw: "1000"},
		},
		{
			name:           "disabled daily produces no override",
			resolved:       Resolved{Disabled: true, Explicit: true},
			perRunDisabled: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suppressed, override := tc.resolved.DryRun(tc.hasPerRunLimit, tc.perRunDisabled)
			assert.Equal(t, Resolved{Disabled: true}, suppressed)
			assert.False(t, suppressed.GuardrailEnabled())
			assert.Equal(t, tc.wantOverride, override)

			// Idempotency: re-applying DryRun on the suppressed result is a no-op.
			again, secondOverride := suppressed.DryRun(tc.hasPerRunLimit, tc.perRunDisabled)
			assert.Equal(t, suppressed, again)
			assert.Equal(t, DryRunOverride{}, secondOverride)
		})
	}
}
