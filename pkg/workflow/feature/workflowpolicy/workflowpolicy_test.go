//go:build !integration

package workflowpolicy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode_ValidValues(t *testing.T) {
	t.Parallel()

	t.Run("missing keys stay unset", func(t *testing.T) {
		t.Parallel()
		strict, err := DecodeStrict(nil)
		require.NoError(t, err)
		assert.Nil(t, strict)
		features, err := DecodeFeatures(nil)
		require.NoError(t, err)
		assert.Nil(t, features)
	})

	t.Run("fields decoded without mutating caller map", func(t *testing.T) {
		t.Parallel()
		inputFeatures := map[string]any{
			"samples":    true,
			"action-tag": "v1.2.3",
		}
		strict, err := DecodeStrict(false)
		require.NoError(t, err)
		require.NotNil(t, strict)
		assert.False(t, *strict)
		features, err := DecodeFeatures(inputFeatures)
		require.NoError(t, err)

		// Mutating caller map must not affect decoded features.
		inputFeatures["samples"] = false
		assert.Equal(t, map[string]any{"samples": true, "action-tag": "v1.2.3"}, features)
	})

	t.Run("empty features map preserved as non-nil empty map", func(t *testing.T) {
		t.Parallel()
		features, err := DecodeFeatures(map[string]any{})
		require.NoError(t, err)
		assert.NotNil(t, features)
		assert.Empty(t, features)
	})
}

func TestDecode_ValidationErrors(t *testing.T) {
	t.Parallel()

	_, err := DecodeStrict("yes")
	require.ErrorContains(t, err, "strict must be a boolean")
	_, err = DecodeFeatures("not-a-map")
	require.ErrorContains(t, err, "features must be an object")
}

func TestResolve_StrictPrecedence(t *testing.T) {
	t.Parallel()

	assert.True(t, (Resolved{}).Strict(), "zero-value Resolved should default to strict mode enabled")

	tests := []struct {
		name              string
		frontmatterStrict *bool
		wantStrict        bool
	}{
		{
			name:              "frontmatter strict false disables strict",
			frontmatterStrict: new(false),
			wantStrict:        false,
		},
		{
			name:              "frontmatter strict true keeps strict enabled",
			frontmatterStrict: new(true),
			wantStrict:        true,
		},
		{
			name:              "unset strict defaults to true",
			frontmatterStrict: nil,
			wantStrict:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resolved := Resolve(Config{Strict: tt.frontmatterStrict}, nil)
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
		}, nil)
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
		})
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
		})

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

	assert.False(t, Resolve(Config{}, nil).SamplesEnabled())
	assert.True(t, Resolve(Config{Features: map[string]any{"samples": true}}, nil).SamplesEnabled())
	assert.True(t, Resolve(Config{}, []Config{{Features: map[string]any{"samples": true}}}).SamplesEnabled())
	assert.True(t, Resolve(
		Config{Features: map[string]any{"samples": false}},
		[]Config{{Features: map[string]any{"samples": true}}},
	).SamplesEnabled(), "imported features.samples: true enables replay even when main sets samples: false")
	assert.True(t, Resolve(
		Config{},
		[]Config{
			{Features: map[string]any{"samples": false}},
			{Features: map[string]any{"samples": true}},
		},
	).SamplesEnabled(), "later import features.samples: true enables replay even when an earlier import sets samples: false")
	assert.False(t, Resolve(Config{Features: map[string]any{"samples": "true"}}, nil).SamplesEnabled())
	assert.True(t, (Resolved{Features: map[string]any{"samples": true}}).SamplesEnabled())
}
