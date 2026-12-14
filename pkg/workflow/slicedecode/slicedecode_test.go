//go:build !integration

package slicedecode_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/slicedecode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStringList(t *testing.T) {
	t.Run("nil and typed-nil return nil", func(t *testing.T) {
		var nilStrings []string
		var nilAny []any

		for _, input := range []any{nil, nilStrings, nilAny} {
			got, err := slicedecode.StringList(input, "excluded-env")
			require.NoError(t, err)
			assert.Nil(t, got)
		}
	})

	t.Run("explicit empty lists return non-nil empty slice", func(t *testing.T) {
		for _, input := range []any{[]string{}, []any{}} {
			got, err := slicedecode.StringList(input, "excluded-env")
			require.NoError(t, err)
			assert.NotNil(t, got)
			assert.Empty(t, got)
		}
	})

	t.Run("clones string slice without aliasing", func(t *testing.T) {
		src := []string{"FOO", "BAR"}
		got, err := slicedecode.StringList(src, "excluded-env")
		require.NoError(t, err)
		assert.Equal(t, []string{"FOO", "BAR"}, got)

		got[0] = "MUTATED"
		assert.Equal(t, []string{"FOO", "BAR"}, src)
	})

	t.Run("decodes any slice of strings", func(t *testing.T) {
		got, err := slicedecode.StringList([]any{"alpha", "beta"}, "excluded-env")
		require.NoError(t, err)
		assert.Equal(t, []string{"alpha", "beta"}, got)
	})

	t.Run("rejects scalar string and non-list types", func(t *testing.T) {
		for _, input := range []any{"FOO", 42, true, map[string]any{"a": "b"}} {
			_, err := slicedecode.StringList(input, "excluded-env")
			require.ErrorContains(t, err, "excluded-env must be a list of strings")
		}
	})

	t.Run("rejects non-string list items", func(t *testing.T) {
		_, err := slicedecode.StringList([]any{"FOO", 123}, "excluded-env")
		require.ErrorContains(t, err, "excluded-env list items must be strings")
	})
}

func TestStringOrList(t *testing.T) {
	t.Run("nil and typed-nil return nil", func(t *testing.T) {
		var nilStrings []string
		var nilAny []any

		for _, input := range []any{nil, nilStrings, nilAny} {
			got, err := slicedecode.StringOrList(input, "on.roles")
			require.NoError(t, err)
			assert.Nil(t, got)
		}
	})

	t.Run("scalar string returns single-element slice", func(t *testing.T) {
		got, err := slicedecode.StringOrList("write", "on.roles")
		require.NoError(t, err)
		assert.Equal(t, []string{"write"}, got)
	})

	t.Run("explicit empty lists return non-nil empty slice", func(t *testing.T) {
		for _, input := range []any{[]string{}, []any{}} {
			got, err := slicedecode.StringOrList(input, "on.roles")
			require.NoError(t, err)
			assert.NotNil(t, got)
			assert.Empty(t, got)
		}
	})

	t.Run("clones string slice without aliasing", func(t *testing.T) {
		src := []string{"admin", "write"}
		got, err := slicedecode.StringOrList(src, "on.roles")
		require.NoError(t, err)
		assert.Equal(t, []string{"admin", "write"}, got)

		got[0] = "changed"
		assert.Equal(t, []string{"admin", "write"}, src)
	})

	t.Run("decodes any slice of strings", func(t *testing.T) {
		got, err := slicedecode.StringOrList([]any{"admin", "maintainer"}, "on.roles")
		require.NoError(t, err)
		assert.Equal(t, []string{"admin", "maintainer"}, got)
	})

	t.Run("rejects malformed types and non-string items", func(t *testing.T) {
		_, err := slicedecode.StringOrList(42, "on.roles")
		require.ErrorContains(t, err, "on.roles must be a string or list of strings")

		_, err = slicedecode.StringOrList([]any{"admin", true}, "on.roles")
		require.ErrorContains(t, err, "on.roles list items must be strings")
	})
}

func TestInt(t *testing.T) {
	t.Run("valid numeric representations", func(t *testing.T) {
		tests := []struct {
			name  string
			input any
			want  int
		}{
			{name: "int zero", input: 0, want: 0},
			{name: "positive int", input: 42, want: 42},
			{name: "negative int", input: -7, want: -7},
			{name: "int64", input: int64(12345), want: 12345},
			{name: "uint64", input: uint64(99), want: 99},
			{name: "uint64 max int", input: uint64(math.MaxInt), want: math.MaxInt},
			{name: "whole float64", input: float64(10), want: 10},
			{name: "negative whole float64", input: float64(-3), want: -3},
			{name: "negative zero float64", input: math.Copysign(0, -1), want: 0},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := slicedecode.Int(tt.input, "checkout.fetch-depth")
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			})
		}
	})

	t.Run("max exact float64 integer boundary respects int width", func(t *testing.T) {
		const maxExact int64 = 1 << 53
		got, err := slicedecode.Int(float64(maxExact), "checkout.max-repos")
		if strconv.IntSize >= 64 {
			require.NoError(t, err)
			assert.Equal(t, maxExact, int64(got))
		} else {
			require.ErrorContains(t, err, "checkout.max-repos integer value")
			require.ErrorContains(t, err, "out of range")
		}
	})

	t.Run("rejects fractional floats", func(t *testing.T) {
		for _, input := range []float64{1.5, -0.25, 0.0001} {
			_, err := slicedecode.Int(input, "user-rate-limit.window")
			require.ErrorContains(t, err, "user-rate-limit.window must be an integer")
			require.ErrorContains(t, err, "fractional")
		}
	})

	t.Run("rejects NaN and Inf", func(t *testing.T) {
		for _, input := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			_, err := slicedecode.Int(input, "checkout.fetch-depth")
			require.ErrorContains(t, err, "checkout.fetch-depth must be an integer")
		}
	})

	t.Run("rejects out-of-range integers and inexact floats", func(t *testing.T) {
		for _, input := range []any{
			uint64(math.MaxInt) + 1,
			uint64(math.MaxUint64),
			float64(1<<53) + 2,
			-float64(1<<53) - 2,
			1e20,
			-1e20,
		} {
			_, err := slicedecode.Int(input, "checkout.max-repos")
			require.ErrorContains(t, err, "checkout.max-repos integer value")
			require.ErrorContains(t, err, "out of range")
		}
	})

	t.Run("rejects nil and non-numeric types", func(t *testing.T) {
		for _, input := range []any{nil, "42", true, []any{1}, map[string]any{"v": 1}} {
			_, err := slicedecode.Int(input, "skip-if-match.max")
			require.ErrorContains(t, err, "skip-if-match.max must be an integer")
		}
	})
}

func TestOnMap(t *testing.T) {
	t.Run("nil, scalar, list, and typed-nil map return not-a-map without error", func(t *testing.T) {
		var nilMap map[string]any
		for _, input := range []any{
			nil,
			"push",
			[]any{"push", "pull_request"},
			[]string{"workflow_dispatch"},
			nilMap,
		} {
			got, ok, err := slicedecode.OnMap(input)
			require.NoError(t, err)
			assert.False(t, ok)
			assert.Nil(t, got)
		}
	})

	t.Run("empty and populated maps return mapping", func(t *testing.T) {
		empty := map[string]any{}
		got, ok, err := slicedecode.OnMap(empty)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, empty, got)

		populated := map[string]any{"push": nil, "roles": "write"}
		got, ok, err = slicedecode.OnMap(populated)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, populated, got)
	})

	t.Run("unsupported types return error", func(t *testing.T) {
		for _, input := range []any{true, 123, 1.5} {
			got, ok, err := slicedecode.OnMap(input)
			require.ErrorContains(t, err, "invalid on: section format")
			assert.False(t, ok)
			assert.Nil(t, got)
		}
	})
}
