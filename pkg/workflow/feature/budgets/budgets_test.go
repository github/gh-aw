//go:build !integration

package budgets

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("empty section returns zero config", func(t *testing.T) {
		cfg, err := Decode(Section{})
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
		assert.False(t, cfg.MaxAICredits.IsSet())
		assert.Empty(t, cfg.MaxAICredits.Raw())
	})

	t.Run("decodes scalar integer, string, and expression forms", func(t *testing.T) {
		cfg, err := Decode(Section{
			MaxTurns:           15,
			MaxRuns:            "25",
			MaxAICredits:       "20K",
			MaxTurnCacheMisses: 4,
			MaxToolDenials:     " ${{ inputs.max-tool-denials }} ",
			MaxToolCalls:       100,
		})
		require.NoError(t, err)
		assert.Equal(t, Config{
			MaxTurns:           "15",
			MaxRuns:            25,
			MaxAICredits:       CreditLimit{Numeric: 20000},
			MaxTurnCacheMisses: 4,
			MaxToolDenials:     "${{ inputs.max-tool-denials }}",
			MaxToolCalls:       "100",
		}, cfg)
		assert.Equal(t, "20000", cfg.MaxAICredits.Raw())
		assert.True(t, cfg.MaxAICredits.HasLimit())
		assert.False(t, cfg.MaxAICredits.IsDisabled())
		assert.False(t, cfg.MaxAICredits.IsExpression())
	})

	t.Run("preserves expression forms across templatable fields", func(t *testing.T) {
		cfg, err := Decode(Section{
			MaxTurns:       "${{ inputs.max-turns }}",
			MaxRuns:        "${{ inputs.max-runs }}",
			MaxAICredits:   " ${{ inputs.budget }} ",
			MaxToolDenials: "${{ inputs.denials }}",
			MaxToolCalls:   "${{ inputs.calls }}",
		})
		require.NoError(t, err)
		assert.Equal(t, "${{ inputs.max-turns }}", cfg.MaxTurns)
		assert.Zero(t, cfg.MaxRuns, "expression max-runs is accepted and treated as unset for numeric maxRuns")
		assert.Equal(t, CreditLimit{Expression: "${{ inputs.budget }}"}, cfg.MaxAICredits)
		assert.True(t, cfg.MaxAICredits.IsExpression())
		assert.True(t, cfg.MaxAICredits.HasLimit())
		assert.Equal(t, "${{ inputs.budget }}", cfg.MaxAICredits.Raw())
		assert.Equal(t, "${{ inputs.denials }}", cfg.MaxToolDenials)
		assert.Equal(t, "${{ inputs.calls }}", cfg.MaxToolCalls)
	})

	t.Run("DecodeImport ignores invalid fields while keeping valid siblings", func(t *testing.T) {
		cfg := DecodeImport(Section{
			MaxTurns:           "placeholder",
			MaxRuns:            -1,
			MaxAICredits:       "20K",
			MaxTurnCacheMisses: 4,
			MaxToolDenials:     "bad",
			MaxToolCalls:       50,
		})
		assert.Equal(t, Config{
			MaxAICredits:       CreditLimit{Numeric: 20000},
			MaxTurnCacheMisses: 4,
			MaxToolCalls:       "50",
		}, cfg)
	})

	t.Run("zero max-turns and max-tool-denials are valid and unset", func(t *testing.T) {
		cfg, err := Decode(Section{
			MaxTurns:       0,
			MaxToolDenials: "0",
		})
		require.NoError(t, err)
		assert.Empty(t, cfg.MaxTurns)
		assert.Empty(t, cfg.MaxToolDenials)
	})

	t.Run("accepts float64 whole numbers and numeric strings", func(t *testing.T) {
		cfg, err := Decode(Section{
			MaxTurns:           float64(100),
			MaxRuns:            float64(12),
			MaxAICredits:       float64(500),
			MaxTurnCacheMisses: " 7 ",
			MaxToolDenials:     " 3 ",
			MaxToolCalls:       " 42 ",
		})
		require.NoError(t, err)
		assert.Equal(t, "100", cfg.MaxTurns)
		assert.Equal(t, 12, cfg.MaxRuns)
		assert.Equal(t, CreditLimit{Numeric: 500}, cfg.MaxAICredits)
		assert.Equal(t, 7, cfg.MaxTurnCacheMisses)
		assert.Equal(t, "3", cfg.MaxToolDenials)
		assert.Equal(t, "42", cfg.MaxToolCalls)
	})

	t.Run("rejects invalid values per field", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			section Section
			field   string
		}{
			{name: "negative max-turns", section: Section{MaxTurns: -1}, field: FieldMaxTurns},
			{name: "fractional max-turns", section: Section{MaxTurns: 1.5}, field: FieldMaxTurns},
			{name: "invalid string max-turns", section: Section{MaxTurns: "ten"}, field: FieldMaxTurns},
			{name: "zero max-runs", section: Section{MaxRuns: 0}, field: FieldMaxRuns},
			{name: "negative max-runs", section: Section{MaxRuns: -1}, field: FieldMaxRuns},
			{name: "invalid string max-runs", section: Section{MaxRuns: "oops"}, field: FieldMaxRuns},
			{name: "zero max-turn-cache-misses", section: Section{MaxTurnCacheMisses: 0}, field: FieldMaxTurnCacheMisses},
			{name: "expression max-turn-cache-misses", section: Section{MaxTurnCacheMisses: "${{ inputs.m }}"}, field: FieldMaxTurnCacheMisses},
			{name: "fractional max-turn-cache-misses", section: Section{MaxTurnCacheMisses: 2.5}, field: FieldMaxTurnCacheMisses},
			{name: "negative max-tool-denials", section: Section{MaxToolDenials: -2}, field: FieldMaxToolDenials},
			{name: "zero max-tool-calls", section: Section{MaxToolCalls: 0}, field: FieldMaxToolCalls},
			{name: "zero string max-tool-calls", section: Section{MaxToolCalls: "0"}, field: FieldMaxToolCalls},
			{name: "bool max-tool-calls", section: Section{MaxToolCalls: true}, field: FieldMaxToolCalls},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(tc.section)
				require.Error(t, err)
				var decodeErr *DecodeError
				require.ErrorAs(t, err, &decodeErr)
				assert.Equal(t, tc.field, decodeErr.Field)
			})
		}
	})
}

func TestDecodeCreditLimit(t *testing.T) {
	t.Run("accepted numeric, K/M suffix, -1, and expression forms", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			raw  any
			want CreditLimit
			rawS string
		}{
			{name: "positive int", raw: 20, want: CreditLimit{Numeric: 20}, rawS: "20"},
			{name: "int64 beyond int32", raw: int64(3000000000), want: CreditLimit{Numeric: 3000000000}, rawS: "3000000000"},
			{name: "uint64 max int64", raw: uint64(math.MaxInt64), want: CreditLimit{Numeric: math.MaxInt64}, rawS: "9223372036854775807"},
			{name: "numeric string", raw: "10000", want: CreditLimit{Numeric: 10000}, rawS: "10000"},
			{name: "K suffix", raw: "20K", want: CreditLimit{Numeric: 20000}, rawS: "20000"},
			{name: "padded signed k suffix", raw: " +20k ", want: CreditLimit{Numeric: 20000}, rawS: "20000"},
			{name: "m suffix", raw: "2m", want: CreditLimit{Numeric: 2000000}, rawS: "2000000"},
			{name: "3000M", raw: "3000M", want: CreditLimit{Numeric: 3000000000}, rawS: "3000000000"},
			{name: "max K boundary", raw: "9223372036854775K", want: CreditLimit{Numeric: 9223372036854775000}, rawS: "9223372036854775000"},
			{name: "max M boundary", raw: "9223372036854M", want: CreditLimit{Numeric: 9223372036854000000}, rawS: "9223372036854000000"},
			{name: "int -1 disable", raw: -1, want: CreditLimit{Numeric: -1}, rawS: "-1"},
			{name: "string -1 disable", raw: " -1 ", want: CreditLimit{Numeric: -1}, rawS: "-1"},
			{name: "expression", raw: "${{ inputs.credits }}", want: CreditLimit{Expression: "${{ inputs.credits }}"}, rawS: "${{ inputs.credits }}"},
			{name: "nil unset", raw: nil, want: CreditLimit{}, rawS: ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := DecodeCreditLimit(tc.raw)
				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
				assert.Equal(t, tc.rawS, got.Raw())
			})
		}
	})

	t.Run("rejected forms", func(t *testing.T) {
		for _, raw := range []any{
			0,
			-2,
			1.5,
			math.NaN(),
			math.Inf(1),
			uint64(math.MaxInt64) + 1,
			true,
			map[string]any{"value": 100},
			"20G",
			"0",
			"0K",
			"-2M",
			"K",
			"1.5K",
			"1_000",
			"",
			"9223372036854775808",
			"9223372036854776K",
			"9223372036855M",
		} {
			_, err := DecodeCreditLimit(raw)
			require.Error(t, err, "expected %v (%T) to fail", raw, raw)
			assert.Contains(t, err.Error(), FieldMaxAICredits)
			assert.Contains(t, err.Error(), "expected")
		}
	})
}

func TestCreditLimitDebugRedactsInput(t *testing.T) {
	const helperEnv = "GH_AW_BUDGETS_AIC_REDACTION_TEST"
	const secret = "accidental-secret-credit-value-123456"
	if os.Getenv(helperEnv) == "1" {
		if !log.Enabled() {
			t.Fatal("DEBUG must enable the budgets logger")
		}
		for _, input := range []any{
			secret,
			map[string]any{"value": secret},
			[]any{secret},
			secret + "K",
			"9223372036854775808",
			"9223372036854776K",
		} {
			_, err := DecodeCreditLimit(input)
			if err == nil {
				t.Fatal("expected invalid credit input to fail")
			}
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "922337203685477") {
				t.Fatal("credit parser error exposed input")
			}
		}
		if _, err := DecodeCreditLimit("123456789K"); err != nil {
			t.Fatal("expected valid suffix input to succeed")
		}
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCreditLimitDebugRedactsInput$")
	cmd.Env = append(os.Environ(), helperEnv+"=1", "DEBUG=*", "DEBUG_COLORS=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("redaction subprocess failed: %v\n%s\n%s", err, &stdout, &stderr)
	}
	if !strings.Contains(stderr.String(), "workflow:budgets") {
		t.Fatal("expected enabled budgets debug output")
	}
	for _, sensitive := range []string{secret, "accidental-secret", "922337203685477", "123456789"} {
		if strings.Contains(stderr.String(), sensitive) {
			t.Errorf("DEBUG stderr exposed input %q", sensitive)
		}
	}
}

func TestResolve(t *testing.T) {
	t.Run("main wins over imports and first import wins over later imports", func(t *testing.T) {
		main := Config{
			MaxTurns:           "20",
			MaxTurnCacheMisses: 3,
		}
		imp1 := Config{
			MaxTurns:           "10",
			MaxRuns:            12,
			MaxAICredits:       CreditLimit{Numeric: 500},
			MaxTurnCacheMisses: 7,
			MaxToolDenials:     "5",
			MaxToolCalls:       "50",
		}
		imp2 := Config{
			MaxTurns:           "99",
			MaxRuns:            88,
			MaxAICredits:       CreditLimit{Numeric: 999},
			MaxTurnCacheMisses: 9,
			MaxToolDenials:     "11",
			MaxToolCalls:       "200",
		}

		got := Resolve(main, []Config{imp1, imp2}, Options{})
		assert.Equal(t, Config{
			MaxTurns:           "20",
			MaxRuns:            20, // derived from main's numeric max-turns
			MaxAICredits:       CreditLimit{Numeric: 500},
			MaxTurnCacheMisses: 3,
			MaxToolDenials:     "5",
			MaxToolCalls:       "50",
		}, got)
	})

	t.Run("main numeric max-turns beats main max-runs; expression max-turns falls back to max-runs", func(t *testing.T) {
		numeric := Resolve(Config{MaxTurns: "30", MaxRuns: 25}, nil, Options{})
		assert.Equal(t, "30", numeric.MaxTurns)
		assert.Equal(t, 30, numeric.MaxRuns)

		expr := Resolve(Config{MaxTurns: "${{ inputs.turns }}", MaxRuns: 25}, nil, Options{})
		assert.Equal(t, "${{ inputs.turns }}", expr.MaxTurns)
		assert.Equal(t, 25, expr.MaxRuns)
	})

	t.Run("engine.max-turns sits between main top-level and imported top-level without setting max-runs", func(t *testing.T) {
		imp := Config{MaxTurns: "10", MaxRuns: 15}

		fromMain := Resolve(Config{MaxTurns: "20"}, []Config{imp}, Options{EngineMaxTurns: "5"})
		assert.Equal(t, "20", fromMain.MaxTurns)
		assert.Equal(t, 20, fromMain.MaxRuns)

		fromEngine := Resolve(Config{}, []Config{imp}, Options{EngineMaxTurns: "5"})
		assert.Equal(t, "5", fromEngine.MaxTurns)
		assert.Equal(t, 15, fromEngine.MaxRuns, "engine.max-turns must not derive max-runs")

		fromEngineNoRuns := Resolve(Config{}, nil, Options{EngineMaxTurns: "5"})
		assert.Equal(t, "5", fromEngineNoRuns.MaxTurns)
		assert.Zero(t, fromEngineNoRuns.MaxRuns)

		fromImport := Resolve(Config{}, []Config{{MaxTurns: "10"}}, Options{})
		assert.Equal(t, "10", fromImport.MaxTurns)
		assert.Zero(t, fromImport.MaxRuns, "imported max-turns must not derive max-runs")
	})

	t.Run("main -1 max-ai-credits wins over imported positive budget", func(t *testing.T) {
		got := Resolve(
			Config{MaxAICredits: CreditLimit{Numeric: -1}},
			[]Config{{MaxAICredits: CreditLimit{Numeric: 500}}},
			Options{},
		)
		assert.Equal(t, CreditLimit{Numeric: -1}, got.MaxAICredits)
		assert.True(t, got.MaxAICredits.IsDisabled())
	})

	t.Run("WithDefaultMaxTurns only fills unset max-turns", func(t *testing.T) {
		assert.Equal(t, "9", (Config{}).WithDefaultMaxTurns("9").MaxTurns)
		assert.Equal(t, "4", (Config{MaxTurns: "4"}).WithDefaultMaxTurns("9").MaxTurns)
	})
}

func TestConfigDryRun(t *testing.T) {
	defaultExpr := "${{ vars.GH_AW_DEFAULT_MAX_DAILY_AI_CREDITS || '10000' }}"

	for _, tc := range []struct {
		name           string
		initial        CreditLimit
		daily          DailyCreditFallback
		want           CreditLimit
		wantOverridden bool
	}{
		{
			name:           "explicit daily numeric converts to per-run",
			daily:          DailyCreditFallback{Limit: "25", Explicit: true},
			want:           CreditLimit{Numeric: 25},
			wantOverridden: true,
		},
		{
			name:           "explicit daily K suffix converts to per-run",
			daily:          DailyCreditFallback{Limit: "1k", Explicit: true},
			want:           CreditLimit{Numeric: 1000},
			wantOverridden: true,
		},
		{
			name:           "existing positive per-run suppresses override",
			initial:        CreditLimit{Numeric: 10},
			daily:          DailyCreditFallback{Limit: "25", Explicit: true},
			want:           CreditLimit{Numeric: 10},
			wantOverridden: false,
		},
		{
			name:           "existing expression per-run suppresses override",
			initial:        CreditLimit{Expression: "${{ vars.RUN_BUDGET }}"},
			daily:          DailyCreditFallback{Limit: "25", Explicit: true},
			want:           CreditLimit{Expression: "${{ vars.RUN_BUDGET }}"},
			wantOverridden: false,
		},
		{
			name:           "disabled per-run replaced by explicit daily",
			initial:        CreditLimit{Numeric: -1},
			daily:          DailyCreditFallback{Limit: "25", Explicit: true},
			want:           CreditLimit{Numeric: 25},
			wantOverridden: true,
		},
		{
			name:           "explicit daily expression converts to per-run expression",
			daily:          DailyCreditFallback{Limit: "${{ vars.DAILY_BUDGET }}", Explicit: true},
			want:           CreditLimit{Expression: "${{ vars.DAILY_BUDGET }}"},
			wantOverridden: true,
		},
		{
			name:           "runtime default leaves unset per-run alone",
			daily:          DailyCreditFallback{Limit: defaultExpr},
			want:           CreditLimit{},
			wantOverridden: false,
		},
		{
			name:           "runtime default bounds disabled per-run with default max",
			initial:        CreditLimit{Numeric: -1},
			daily:          DailyCreditFallback{Limit: defaultExpr},
			want:           CreditLimit{Numeric: constants.DefaultMaxAICredits},
			wantOverridden: true,
		},
		{
			name:           "disabled daily leaves disabled per-run alone",
			initial:        CreditLimit{Numeric: -1},
			daily:          DailyCreditFallback{},
			want:           CreditLimit{Numeric: -1},
			wantOverridden: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{MaxTurns: "15", MaxAICredits: tc.initial}
			assert.Empty(t, cfg.EffectiveCreditExpression(), "expression budgets stay inactive outside dry-run narrowing")
			got, overridden := cfg.DryRun(tc.daily)
			assert.Equal(t, tc.wantOverridden, overridden)
			assert.Equal(t, tc.want, got.MaxAICredits)
			assert.Equal(t, tc.want.Expression, got.EffectiveCreditExpression())
			assert.Equal(t, "15", got.MaxTurns, "other budget fields must be preserved")

			// Re-running after daily guardrail suppression is a no-op.
			again, secondOverride := got.DryRun(DailyCreditFallback{})
			assert.False(t, secondOverride)
			assert.Equal(t, got, again)
		})
	}
}
