//go:build !integration

package graders

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeAndResolveDefaultsAndZeroConfig(t *testing.T) {
	tests := []struct {
		name    string
		section any
	}{
		{name: "absent or nil", section: nil},
		{name: "zero-config empty map", section: map[string]any{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := Decode(tc.section)
			require.NoError(t, err)

			resolved, err := Resolve(decoded, nil)
			require.NoError(t, err)
			assert.True(t, resolved.HasGraders())
			assert.Equal(t, DefaultIDs, resolved.EnabledGraderIDs())
			assert.Empty(t, resolved.CustomGraderIDs())
			for _, id := range DefaultIDs {
				assert.False(t, resolved.Graders[id].Explicit)
			}
		})
	}
}

func TestResolvePerGraderOverrides(t *testing.T) {
	decoded, err := Decode(map[string]any{
		"model-routing-call-count": map[string]any{"enabled": false},
		"tool-success-rate":        map[string]any{"threshold": 0.95, "name": ""},
		"trajectory-ndtw":          nil,
	})
	require.NoError(t, err)

	resolved, err := Resolve(decoded, nil)
	require.NoError(t, err)
	assert.NotContains(t, resolved.EnabledGraderIDs(), "model-routing-call-count")
	assert.Contains(t, resolved.EnabledGraderIDs(), "trajectory-ndtw")
	assert.InDelta(t, 0.95, *resolved.Graders["tool-success-rate"].Threshold, 1e-9)
	assert.Empty(t, resolved.Graders["tool-success-rate"].Name, "explicit empty name override should replace default")
	assert.True(t, resolved.Graders["trajectory-ndtw"].Explicit)
}

func TestResolveAllBuiltinsDisabled(t *testing.T) {
	entries := map[string]any{}
	for _, id := range DefaultIDs {
		entries[id] = map[string]any{"enabled": false}
	}
	decoded, err := Decode(entries)
	require.NoError(t, err)

	resolved, err := Resolve(decoded, nil)
	require.NoError(t, err)
	assert.False(t, resolved.HasGraders())
	assert.Empty(t, resolved.EnabledGraderIDs())
}

func TestResolveMergesPartialDeclarationsAcrossImportsAndMain(t *testing.T) {
	imp1Config := map[string]any{
		"a":      1,
		"nested": map[string]any{"x": 10, "y": 20},
	}
	imp1, err := Decode(map[string]any{
		"loops": map[string]any{"threshold": 2, "enabled": true},
		"operational-value": map[string]any{
			"script":    "return [{id: 'score', value: 1}]",
			"direction": "higher_is_better",
		},
		"custom-metric": map[string]any{
			"script": "return 1",
			"unit":   "count",
			"config": imp1Config,
		},
		"model-routing-call-count": map[string]any{"direction": "lower_is_better"},
		"trajectory-ndtw":          map[string]any{},
	})
	require.NoError(t, err)

	imp2, err := Decode(map[string]any{
		"loops": map[string]any{"threshold": 5},
		"custom-metric": map[string]any{
			"config": map[string]any{
				"b":      2,
				"nested": map[string]any{"y": 30},
			},
		},
	})
	require.NoError(t, err)

	main, err := Decode(map[string]any{
		"loops":                    map[string]any{"threshold": 8},
		"operational-value":        map[string]any{"threshold": 1},
		"model-routing-call-count": map[string]any{"threshold": 3},
		"custom-metric": map[string]any{
			"config": map[string]any{"c": 3, "evidence-mode": "custom-ignored-for-script"},
		},
	})
	require.NoError(t, err)

	resolved, err := Resolve(main, []Config{imp1, imp2})
	require.NoError(t, err)

	assert.InDelta(t, 8.0, *resolved.Graders["loops"].Threshold, 1e-9)
	require.NotNil(t, resolved.Graders["loops"].Enabled)
	assert.True(t, *resolved.Graders["loops"].Enabled)

	assert.Equal(t, "return [{id: 'score', value: 1}]", resolved.Graders["operational-value"].Script)
	assert.InDelta(t, 1.0, *resolved.Graders["operational-value"].Threshold, 1e-9)
	assert.Equal(t, "higher_is_better", resolved.Graders["operational-value"].Direction)

	assert.InDelta(t, 3.0, *resolved.Graders["model-routing-call-count"].Threshold, 1e-9)
	assert.Equal(t, "lower_is_better", resolved.Graders["model-routing-call-count"].Direction)

	assert.Contains(t, resolved.EnabledGraderIDs(), "trajectory-ndtw")
	assert.Equal(t, []string{"custom-metric", "operational-value"}, resolved.CustomGraderIDs())
	assert.Equal(t, map[string]any{
		"a":             1,
		"b":             2,
		"c":             3,
		"evidence-mode": "custom-ignored-for-script",
		"nested":        map[string]any{"x": 10, "y": 30},
	}, resolved.Graders["custom-metric"].Config)

	// Merging must not mutate caller-owned config maps.
	assert.Equal(t, map[string]any{
		"a":      1,
		"nested": map[string]any{"x": 10, "y": 20},
	}, imp1Config)
}

func TestResolveExplicitNullRestoresBuiltinDefaultsOverImport(t *testing.T) {
	imp, err := Decode(map[string]any{
		"loops": map[string]any{"enabled": false, "threshold": 2, "direction": "up", "script": "return 1"},
	})
	require.NoError(t, err)
	main, err := Decode(map[string]any{
		"loops": nil,
	})
	require.NoError(t, err)

	resolved, err := Resolve(main, []Config{imp})
	require.NoError(t, err)
	assert.Contains(t, resolved.EnabledGraderIDs(), "loops")
	assert.Nil(t, resolved.Graders["loops"].Enabled)
	assert.Equal(t, BuiltinMetaByID("loops").Threshold, resolved.Graders["loops"].Threshold)
	assert.Equal(t, BuiltinMetaByID("loops").Direction, resolved.Graders["loops"].Direction)
	assert.Empty(t, resolved.Graders["loops"].Script)
	assert.True(t, resolved.Graders["loops"].Explicit)
}

func TestResolveMainScriptOverridesImportedWhitespaceScript(t *testing.T) {
	imp, err := Decode(map[string]any{
		"custom-metric": map[string]any{"script": "   ", "unit": "count"},
	})
	require.NoError(t, err)
	main, err := Decode(map[string]any{
		"custom-metric": map[string]any{"script": "return 1"},
	})
	require.NoError(t, err)

	resolved, err := Resolve(main, []Config{imp})
	require.NoError(t, err)
	assert.Equal(t, "return 1", resolved.Graders["custom-metric"].Script)
	assert.Equal(t, "count", resolved.Graders["custom-metric"].Unit)
}

func TestResolveRejectsNormalizedIDCollisionAcrossFiles(t *testing.T) {
	imp, err := Decode(map[string]any{
		" loops ": map[string]any{"threshold": 2},
	})
	require.NoError(t, err)
	main, err := Decode(map[string]any{
		"loops": map[string]any{"threshold": 8},
	})
	require.NoError(t, err)

	_, err = Resolve(main, []Config{imp})
	require.ErrorContains(t, err, `graders has duplicate id "loops" after normalization`)
}

func TestResolveImportOnlyEnablesImportedBuiltin(t *testing.T) {
	imp, err := Decode(map[string]any{
		"trajectory-ndtw": nil,
	})
	require.NoError(t, err)

	resolved, err := Resolve(Config{}, []Config{imp})
	require.NoError(t, err)
	assert.Contains(t, resolved.EnabledGraderIDs(), "trajectory-ndtw")
}

func TestDecodeRejectsRemovedRunAndInvalidShapes(t *testing.T) {
	t.Run("operational-value run rejected with migration guidance", func(t *testing.T) {
		for _, entry := range []map[string]any{
			{"run": ".github/graders/score.sh"},
			{"enabled": false, "run": "./score.sh"},
			{"script": "return []", "run": "./score.sh"},
		} {
			_, err := Decode(map[string]any{"operational-value": entry})
			require.ErrorContains(t, err, "graders.operational-value.run has been removed")
			assert.Contains(t, err.Error(), "graders.operational-value.script")
		}
	})

	t.Run("non-operational-value run rejected", func(t *testing.T) {
		_, err := Decode(map[string]any{"loops": map[string]any{"run": "evaluator.sh"}})
		require.ErrorContains(t, err, "graders.loops.run is unsupported")
		assert.Contains(t, err.Error(), "graders.loops.script")
	})

	t.Run("invalid inputs rejected", func(t *testing.T) {
		cases := []struct {
			name    string
			section any
			wantErr string
		}{
			{name: "non-map root", section: "loops", wantErr: "graders must be a map"},
			{name: "invalid id", section: map[string]any{"bad id": nil}, wantErr: "invalid id"},
			{name: "duplicate normalized id", section: map[string]any{"loops": nil, " loops ": nil}, wantErr: "duplicate id"},
			{name: "non-map entry", section: map[string]any{"loops": true}, wantErr: "must be a map or null"},
			{name: "unsupported field", section: map[string]any{"loops": map[string]any{"unsupported": true}}, wantErr: "is not supported"},
			{name: "non-string script", section: map[string]any{"custom": map[string]any{"script": 123}}, wantErr: "must be nonempty JavaScript"},
			{name: "bad enabled", section: map[string]any{"loops": map[string]any{"enabled": "yes"}}, wantErr: "must be a boolean"},
			{name: "bad name", section: map[string]any{"loops": map[string]any{"name": 123}}, wantErr: "must be a string"},
			{name: "non-string direction", section: map[string]any{"loops": map[string]any{"direction": false}}, wantErr: "must be a string"},
			{name: "bad threshold", section: map[string]any{"loops": map[string]any{"threshold": "high"}}, wantErr: "must be a number"},
			{name: "NaN threshold", section: map[string]any{"loops": map[string]any{"threshold": math.NaN()}}, wantErr: "must be a number"},
			{name: "bad config", section: map[string]any{"loops": map[string]any{"config": true}}, wantErr: "must be an object"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(tc.section)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})
}

func TestResolveValidationErrors(t *testing.T) {
	t.Run("remaining invalid imported values fail", func(t *testing.T) {
		for _, tc := range []struct {
			entry   map[string]any
			wantErr string
		}{
			{entry: map[string]any{"script": "return 1"}, wantErr: "cannot override a built-in grader"},
			{entry: map[string]any{"direction": "up"}, wantErr: "must be 'higher_is_better' or 'lower_is_better'"},
			{entry: map[string]any{"direction": ""}, wantErr: "must be 'higher_is_better' or 'lower_is_better'"},
		} {
			imp, err := Decode(map[string]any{"loops": tc.entry})
			require.NoError(t, err)
			_, err = Resolve(Config{}, []Config{imp})
			require.ErrorContains(t, err, tc.wantErr)
		}
	})

	t.Run("empty or oversized script fails after merge", func(t *testing.T) {
		for _, tc := range []struct {
			script  string
			wantErr string
		}{
			{script: "", wantErr: "must be nonempty JavaScript"},
			{script: "   ", wantErr: "must be nonempty JavaScript"},
			{script: strings.Repeat("a", maxScriptBytes+1), wantErr: "at most 256 KiB"},
		} {
			decoded, err := Decode(map[string]any{"custom": map[string]any{"script": tc.script}})
			require.NoError(t, err)
			_, err = Resolve(decoded, nil)
			require.ErrorContains(t, err, tc.wantErr)
		}
	})

	t.Run("missing script for custom or operational-value", func(t *testing.T) {
		for _, tc := range []struct {
			section map[string]any
			wantErr string
		}{
			{section: map[string]any{"custom": nil}, wantErr: "graders.custom requires a JavaScript script"},
			{section: map[string]any{"custom": map[string]any{"enabled": false}}, wantErr: "graders.custom requires a JavaScript script"},
			{section: map[string]any{"operational-value": nil}, wantErr: "graders.operational-value requires script"},
			{section: map[string]any{"operational-value": map[string]any{"enabled": false}}, wantErr: "graders.operational-value requires script"},
		} {
			decoded, err := Decode(tc.section)
			require.NoError(t, err)
			_, err = Resolve(decoded, nil)
			require.ErrorContains(t, err, tc.wantErr)
		}
	})

	t.Run("threshold without default direction requires direction", func(t *testing.T) {
		decoded, err := Decode(map[string]any{
			"model-routing-call-count": map[string]any{"threshold": 3},
		})
		require.NoError(t, err)
		_, err = Resolve(decoded, nil)
		require.ErrorContains(t, err, "direction is required")
	})

	t.Run("merged observed evidence-mode with main threshold fails", func(t *testing.T) {
		imp, err := Decode(map[string]any{
			"peak-context-tokens": map[string]any{"config": map[string]any{"evidence-mode": "observed"}},
		})
		require.NoError(t, err)
		main, err := Decode(map[string]any{
			"peak-context-tokens": map[string]any{"threshold": 100},
		})
		require.NoError(t, err)
		_, err = Resolve(main, []Config{imp})
		require.ErrorContains(t, err, "does not support a threshold")
	})

	t.Run("action-window validation runs on merged config", func(t *testing.T) {
		imp, err := Decode(map[string]any{
			"post-compaction-repetition-rate": map[string]any{"config": map[string]any{"action-window": 10}},
		})
		require.NoError(t, err)
		main, err := Decode(map[string]any{
			"post-compaction-repetition-rate": map[string]any{"config": map[string]any{"action-window": 0}},
		})
		require.NoError(t, err)
		_, err = Resolve(main, []Config{imp})
		require.ErrorContains(t, err, "config.action-window must be an integer from 1 to 1000")
	})
}

func TestLoadBuiltinRegistry(t *testing.T) {
	registry, err := loadBuiltinRegistry([]byte(`{
		"zeta": {"name": "Zeta", "description": "listed first", "unit": "count", "min": 0, "research": {"source": "ignored"}},
		"alpha": {"name": "Alpha", "unit": "ratio", "direction": "higher_is_better", "threshold": 0.8, "min": 0, "max": 1}
	}`))
	require.NoError(t, err)
	assert.Equal(t, []BuiltinMeta{
		{ID: "zeta", Name: "Zeta", Description: "listed first", Unit: "count", Min: new(0.0)},
		{ID: "alpha", Name: "Alpha", Unit: "ratio", Direction: "higher_is_better", Threshold: new(0.8), Min: new(0.0), Max: new(1.0)},
	}, registry)

	for name, catalog := range map[string]string{
		"array":        `[]`,
		"duplicate":    `{"a": {"name": "A"}, "a": {"name": "B"}}`,
		"scalar entry": `{"a": 1}`,
	} {
		_, err := loadBuiltinRegistry([]byte(catalog))
		require.Error(t, err, name)
	}

	require.NoError(t, builtinLoadErr)
	require.NoError(t, LoadErr())
	require.NotEmpty(t, BuiltinRegistry)
}

func TestNilResolvedMethodsAreSafe(t *testing.T) {
	var r *Resolved
	assert.False(t, r.HasGraders())
	assert.Nil(t, r.EnabledGraderIDs())
	assert.Nil(t, r.CustomGraderIDs())
}
