//go:build !integration

package experiments

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Parallel()

	t.Run("nil section returns zero config", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(nil)
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
		assert.Nil(t, cfg.Variants())
		assert.Equal(t, StorageRepo, cfg.EffectiveStorage())
	})

	t.Run("non-object section returns error", func(t *testing.T) {
		t.Parallel()
		_, err := Decode("not-an-object")
		require.Error(t, err)
		assert.ErrorContains(t, err, "experiments must be an object")
	})

	t.Run("bare array and object forms with full metadata", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(map[string]any{
			"storage":    "broker",
			"broker-url": "https://broker.example/assign?x=1",
			"bare":       []any{"yes", "no"},
			"prompt_style": map[string]any{
				"variants":          []any{"concise", "detailed"},
				"description":       "Test prompt styles",
				"hypothesis":        "Concise reduces tokens",
				"metric":            "adoption:accepted",
				"adoption_window":   "72h",
				"secondary_metrics": []any{"duration_ms", "adoption:zero_touch"},
				"guardrail_metrics": []any{
					map[string]any{"name": "success_rate", "direction": "max", "threshold": ">=0.95"},
					map[string]any{"name": "empty_rate", "direction": "min", "threshold": 0.0},
					map[string]any{"name": "ignored_missing_threshold"},
					map[string]any{"name": "ignored_empty_threshold", "threshold": ""},
				},
				"min_samples":   uint64(25),
				"weight":        []any{uint64(70), float64(30)},
				"issue":         uint64(1234),
				"start_date":    "2026-05-01",
				"end_date":      "2026-06-15",
				"analysis_type": "bayesian_ab",
				"decision": map[string]any{
					"minimum_effect":       0.05,
					"regression_tolerance": 0.10,
					"confidence":           0.99,
				},
				"tags": []any{"prompt", "cost"},
				"notify": map[string]any{
					"discussion": uint64(42),
					"issue":      7,
				},
				"continual": map[string]any{
					"seed": "stable-seed",
					"ramp": []any{10, 25, 50},
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, StorageBroker, cfg.Storage)
		assert.Equal(t, "https://broker.example/assign?x=1", cfg.BrokerURL)
		require.Len(t, cfg.Experiments, 2)
		assert.NotContains(t, cfg.Experiments, "storage")
		assert.NotContains(t, cfg.Experiments, "broker-url")

		assert.Equal(t, []string{"yes", "no"}, cfg.Experiments["bare"].Variants)
		assert.Equal(t, map[string][]string{
			"bare":         {"yes", "no"},
			"prompt_style": {"concise", "detailed"},
		}, cfg.Variants())

		ps := cfg.Experiments["prompt_style"]
		require.NotNil(t, ps)
		assert.Equal(t, "Test prompt styles", ps.Description)
		assert.Equal(t, "Concise reduces tokens", ps.Hypothesis)
		assert.Equal(t, "adoption:accepted", ps.Metric)
		assert.Equal(t, "72h", ps.OutcomeWindow)
		assert.Equal(t, []string{"duration_ms", "adoption:zero_touch"}, ps.SecondaryMetrics)
		require.Len(t, ps.GuardrailMetrics, 2)
		assert.Equal(t, GuardrailMetric{Name: "success_rate", Direction: "max", Threshold: ">=0.95"}, ps.GuardrailMetrics[0])
		assert.Equal(t, GuardrailMetric{Name: "empty_rate", Direction: "min", Threshold: "0"}, ps.GuardrailMetrics[1])
		assert.Equal(t, 25, ps.MinSamples)
		assert.Equal(t, []int{70, 30}, ps.Weight)
		assert.Equal(t, 1234, ps.Issue)
		assert.Equal(t, "2026-05-01", ps.StartDate)
		assert.Equal(t, "2026-06-15", ps.EndDate)
		assert.Equal(t, "bayesian_ab", ps.AnalysisType)
		require.NotNil(t, ps.Decision)
		assert.InDelta(t, 0.05, ps.Decision.MinimumEffect, 1e-9)
		require.NotNil(t, ps.Decision.RegressionTolerance)
		assert.InDelta(t, 0.10, *ps.Decision.RegressionTolerance, 1e-9)
		assert.InDelta(t, 0.99, ps.Decision.Confidence, 1e-9)
		assert.Equal(t, []string{"prompt", "cost"}, ps.Tags)
		assert.Equal(t, &Notify{Discussion: 42, Issue: 7}, ps.Notify)
		assert.Equal(t, &ContinualConfig{Seed: "stable-seed", Ramp: []int{10, 25, 50}}, ps.Continual)
	})

	t.Run("skips invalid experiment names and entries with fewer than two variants", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(map[string]any{
			"bad-name":    []any{"a", "b"},
			"single":      []any{"only"},
			"no_variants": map[string]any{"description": "missing variants"},
			"valid_exp":   []string{"a", "b"},
		})
		require.NoError(t, err)
		require.Len(t, cfg.Experiments, 1)
		assert.Equal(t, []string{"a", "b"}, cfg.Experiments["valid_exp"].Variants)
	})

	t.Run("whole-float scalar fields and large whole-float weights", func(t *testing.T) {
		t.Parallel()
		cfg, err := Decode(map[string]any{
			"prompt": map[string]any{
				"variants":    []any{"control", "candidate"},
				"issue":       float64(1234),
				"min_samples": float64(25),
				"weight":      []any{1e16, 0.0},
			},
		})
		require.NoError(t, err)
		exp := cfg.Experiments["prompt"]
		require.NotNil(t, exp)
		assert.Equal(t, 1234, exp.Issue)
		assert.Equal(t, 25, exp.MinSamples)
		assert.Equal(t, []int{10000000000000000, 0}, exp.Weight)
		assert.Equal(t, StorageRepo, cfg.EffectiveStorage())
	})

	t.Run("storage modes and unknown fallback", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			raw  any
			want StorageMode
		}{
			{"repo", StorageRepo},
			{"cache", StorageCache},
			{"broker", StorageBroker},
			{"unknown", StorageRepo},
		} {
			cfg, err := Decode(map[string]any{"storage": tc.raw})
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.EffectiveStorage())
		}
	})
}

func TestValidateErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		section map[string]any
		wantErr string
	}{
		{
			name:    "non-string broker-url",
			section: map[string]any{"broker-url": 123},
			wantErr: "experiments.broker-url must be a non-empty string",
		},
		{
			name:    "empty broker-url",
			section: map[string]any{"broker-url": ""},
			wantErr: "experiments.broker-url must be a non-empty string",
		},
		{
			name:    "non-https broker-url",
			section: map[string]any{"broker-url": "http://broker.example"},
			wantErr: "experiments.broker-url must be a literal HTTPS URL without credentials or expressions",
		},
		{
			name:    "broker-url with expression",
			section: map[string]any{"broker-url": "https://broker.example/${{ secrets.TOKEN }}"},
			wantErr: "experiments.broker-url must be a literal HTTPS URL without credentials or expressions",
		},
		{
			name: "invalid adoption_window",
			section: map[string]any{
				"quality": map[string]any{
					"variants":        []any{"a", "b"},
					"adoption_window": "3d",
				},
			},
			wantErr: `experiments.quality.adoption_window: invalid value "3d". Expected "auto" or a positive Go duration. Example: adoption_window: 72h`,
		},
		{
			name: "removed outcome metric",
			section: map[string]any{
				"quality": map[string]any{
					"variants": []any{"a", "b"},
					"metric":   "outcome:accepted",
				},
			},
			wantErr: "experiments.quality.metric: outcome: metrics have been removed; use adoption:accepted or adoption:zero_touch",
		},
		{
			name: "unknown adoption metric",
			section: map[string]any{
				"quality": map[string]any{
					"variants":          []any{"a", "b"},
					"secondary_metrics": []any{"adoption:merged"},
				},
			},
			wantErr: `experiments.quality.secondary_metrics: unknown adoption metric "adoption:merged". Expected adoption:accepted or adoption:zero_touch. Example: metric: adoption:accepted`,
		},
		{
			name: "continual requires exactly two variants",
			section: map[string]any{
				"opt": map[string]any{
					"variants":  []any{"a", "b", "c"},
					"continual": map[string]any{"seed": "s", "ramp": []any{10, 50}},
				},
			},
			wantErr: "experiments.opt.continual: exactly two variants are required (control, candidate)",
		},
		{
			name: "continual ramp must be strictly increasing in 1..100",
			section: map[string]any{
				"opt": map[string]any{
					"variants":  []any{"a", "b"},
					"continual": map[string]any{"seed": "s", "ramp": []any{20, 10}},
				},
			},
			wantErr: "experiments.opt.continual.ramp: expected strictly increasing percentages in range 1..100, for example [10,25,50]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Decode(tc.section)
			require.NoError(t, err)
			require.EqualError(t, cfg.Validate(), tc.wantErr)
		})
	}
}

func TestResolveImportBrokerPrecedence(t *testing.T) {
	t.Parallel()

	t.Run("unconfigured main and imports yield zero config", func(t *testing.T) {
		t.Parallel()
		resolved, err := Resolve(Config{}, nil)
		require.NoError(t, err)
		assert.Equal(t, Config{}, resolved)
		assert.Equal(t, StorageRepo, resolved.EffectiveStorage())
	})

	t.Run("inherits imported broker storage and endpoint without importing definitions", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{"prompt": []any{"control", "candidate"}})
		require.NoError(t, err)
		imp, err := DecodeImport(map[string]any{
			"storage":     "broker",
			"broker-url":  "https://shared.example/assign",
			"imported_ab": []any{"x", "y"},
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{imp})
		require.NoError(t, err)
		assert.Equal(t, StorageBroker, resolved.Storage)
		assert.Equal(t, "https://shared.example/assign", resolved.BrokerURL)
		assert.Equal(t, map[string][]string{"prompt": {"control", "candidate"}}, resolved.Variants())
		assert.NotContains(t, resolved.Experiments, "imported_ab")
	})

	t.Run("main broker-url overrides imported endpoint while keeping imported broker storage", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{
			"broker-url": "https://local.example/assign",
			"prompt":     []any{"control", "candidate"},
		})
		require.NoError(t, err)
		imp, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://shared.example/assign",
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{imp})
		require.NoError(t, err)
		assert.Equal(t, StorageBroker, resolved.Storage)
		assert.Equal(t, "https://local.example/assign", resolved.BrokerURL)
	})

	t.Run("main storage overrides imported broker storage", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{
			"storage": "cache",
			"prompt":  []any{"control", "candidate"},
		})
		require.NoError(t, err)
		imp, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://shared.example/assign",
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{imp})
		require.NoError(t, err)
		assert.Equal(t, StorageCache, resolved.Storage)
		assert.Equal(t, "https://shared.example/assign", resolved.BrokerURL)
	})

	t.Run("non-broker first import disables broker inheritance from later imports", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{"prompt": []any{"control", "candidate"}})
		require.NoError(t, err)
		parent, err := DecodeImport(map[string]any{"storage": "cache"})
		require.NoError(t, err)
		nested, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://nested.example/assign",
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{parent, nested})
		require.NoError(t, err)
		assert.Equal(t, StorageRepo, resolved.Storage)
		assert.Equal(t, "https://nested.example/assign", resolved.BrokerURL)
	})

	t.Run("first imported endpoint wins over later imports", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{"prompt": []any{"control", "candidate"}})
		require.NoError(t, err)
		parent, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://parent.example/assign",
		})
		require.NoError(t, err)
		nested, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://nested.example/assign",
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{parent, nested})
		require.NoError(t, err)
		assert.Equal(t, StorageBroker, resolved.Storage)
		assert.Equal(t, "https://parent.example/assign", resolved.BrokerURL)
	})

	t.Run("DecodeImport ignores non-map relaxed metadata", func(t *testing.T) {
		t.Parallel()
		imp, err := DecodeImport("non-map")
		require.NoError(t, err)
		assert.Equal(t, Config{}, imp)
	})

	t.Run("local valid broker-url overrides shadowed invalid imported broker-url", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{
			"broker-url": "https://local.example/assign",
			"prompt":     []any{"control", "candidate"},
		})
		require.NoError(t, err)
		imp, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://broker.example/assign#legacy",
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{imp})
		require.NoError(t, err)
		assert.Equal(t, StorageBroker, resolved.Storage)
		assert.Equal(t, "https://local.example/assign", resolved.BrokerURL)
	})

	t.Run("earlier valid imported broker-url overrides shadowed invalid later import", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{"prompt": []any{"control", "candidate"}})
		require.NoError(t, err)
		parent, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "https://parent.example/assign",
		})
		require.NoError(t, err)
		nested, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "http://legacy.example/assign",
		})
		require.NoError(t, err)

		resolved, err := Resolve(main, []Config{parent, nested})
		require.NoError(t, err)
		assert.Equal(t, StorageBroker, resolved.Storage)
		assert.Equal(t, "https://parent.example/assign", resolved.BrokerURL)
	})

	t.Run("winning invalid imported broker-url fails Resolve", func(t *testing.T) {
		t.Parallel()
		main, err := Decode(map[string]any{"prompt": []any{"control", "candidate"}})
		require.NoError(t, err)
		imp, err := DecodeImport(map[string]any{
			"storage":    "broker",
			"broker-url": "${{ secrets.CUSTOM_BROKER }}",
		})
		require.NoError(t, err)

		_, err = Resolve(main, []Config{imp})
		require.EqualError(t, err, "experiments.broker-url must be a literal HTTPS URL without credentials or expressions")
	})
}

func TestValidateMetricReferences(t *testing.T) {
	t.Parallel()

	cfg := Config{
		Experiments: map[string]*Experiment{
			"prompt": {
				Variants:         []string{"a", "b"},
				Metric:           "eval:builds",
				SecondaryMetrics: []string{"grader:loops"},
				GuardrailMetrics: []GuardrailMetric{{Name: "adoption:accepted", Threshold: ">=0.9"}},
			},
		},
	}

	require.NoError(t, cfg.ValidateMetricReferences(
		map[string]struct{}{"builds": {}},
		map[string]struct{}{"loops": {}},
	))

	err := cfg.ValidateMetricReferences(nil, map[string]struct{}{"loops": {}})
	require.EqualError(t, err, `experiments.prompt.metric: references eval "builds" but no evals are declared`)

	err = cfg.ValidateMetricReferences(map[string]struct{}{"builds": {}}, map[string]struct{}{"other": {}})
	require.EqualError(t, err, `experiments.prompt.secondary_metrics: references unknown grader "loops"`)
}

func TestConfigDryRun(t *testing.T) {
	t.Parallel()

	assert.Zero(t, (Config{}).DryRun(), "empty experiments config must stay unchanged")

	orig := Config{
		Storage:     StorageBroker,
		BrokerURL:   "https://broker.example/assign",
		Experiments: map[string]*Experiment{"prompt": {Variants: []string{"a", "b"}}},
	}
	dry := orig.DryRun()
	assert.True(t, dry.DryRunSuppressed)
	assert.False(t, orig.DryRunSuppressed, "DryRun must not mutate receiver")
	assert.Equal(t, dry, dry.DryRun(), "DryRun must be idempotent")
}
