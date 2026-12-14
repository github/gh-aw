//go:build !integration

package secretmasking

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("nil and empty shapes return zero config", func(t *testing.T) {
		for _, tt := range []struct {
			name    string
			section any
		}{
			{"nil section", nil},
			{"empty object", map[string]any{}},
			{"nil steps", map[string]any{"steps": nil}},
			{"empty any steps", map[string]any{"steps": []any{}}},
			{"empty typed steps", map[string]any{"steps": []map[string]any{}}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				cfg, err := Decode(tt.section)
				require.NoError(t, err)
				assert.Equal(t, Config{}, cfg)
			})
		}
	})

	t.Run("decodes steps from any slice and typed map slice", func(t *testing.T) {
		anySection := map[string]any{
			"steps": []any{
				map[string]any{"name": "Step 1", "run": "echo 1"},
				map[string]any{"name": "Step 2", "run": "echo 2"},
			},
		}
		cfg, err := Decode(anySection)
		require.NoError(t, err)
		require.Len(t, cfg.Steps, 2)
		assert.Equal(t, "Step 1", cfg.Steps[0]["name"])
		assert.Equal(t, "Step 2", cfg.Steps[1]["name"])

		typedSteps := []map[string]any{{"name": "Typed", "run": "echo typed"}}
		cfg, err = Decode(map[string]any{"steps": typedSteps})
		require.NoError(t, err)
		require.Len(t, cfg.Steps, 1)
		assert.Equal(t, "Typed", cfg.Steps[0]["name"])

		// Mutating returned slice header must not affect caller slice.
		cfg.Steps[0] = map[string]any{"name": "Mutated"}
		assert.Equal(t, "Typed", typedSteps[0]["name"])
	})

	t.Run("rejects malformed shapes", func(t *testing.T) {
		for _, tt := range []struct {
			name    string
			section any
			wantErr string
		}{
			{"non-object section", "invalid", "secret-masking must be an object"},
			{"list section", []any{"a"}, "secret-masking must be an object"},
			{"non-list steps", map[string]any{"steps": "echo hi"}, "secret-masking.steps must be a list of objects"},
			{"non-object step item", map[string]any{"steps": []any{"echo hi"}}, "secret-masking.steps[0] must be an object"},
			{"second step invalid", map[string]any{"steps": []any{map[string]any{"run": "ok"}, 42}}, "secret-masking.steps[1] must be an object"},
			{"nil step item in any slice", map[string]any{"steps": []any{nil}}, "secret-masking.steps[0] must be an object"},
			{"nil step item in typed slice", map[string]any{"steps": []map[string]any{nil}}, "secret-masking.steps[0] must be an object"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				_, err := Decode(tt.section)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			})
		}
	})
}

func TestResolve(t *testing.T) {
	t.Run("empty main and imports return zero value", func(t *testing.T) {
		resolved := Resolve(Config{}, []Config{{}, {}})
		assert.Equal(t, Config{}, resolved)
	})

	t.Run("appends main steps first then imports in order", func(t *testing.T) {
		mainCfg := Config{
			Steps: []map[string]any{
				{"name": "Main 1", "run": "echo main1"},
			},
		}
		imports := []Config{
			{},
			{Steps: []map[string]any{
				{"name": "Import A1", "run": "echo a1"},
				{"name": "Import A2", "run": "echo a2"},
			}},
			{Steps: []map[string]any{
				{"name": "Import B1", "run": "echo b1"},
			}},
		}

		resolved := Resolve(mainCfg, imports)
		require.Len(t, resolved.Steps, 4)
		assert.Equal(t, "Main 1", resolved.Steps[0]["name"])
		assert.Equal(t, "Import A1", resolved.Steps[1]["name"])
		assert.Equal(t, "Import A2", resolved.Steps[2]["name"])
		assert.Equal(t, "Import B1", resolved.Steps[3]["name"])
	})

	t.Run("imports only preserves order", func(t *testing.T) {
		resolved := Resolve(Config{}, []Config{
			{Steps: []map[string]any{{"name": "Imp", "run": "echo imp"}}},
		})
		require.Len(t, resolved.Steps, 1)
		assert.Equal(t, "Imp", resolved.Steps[0]["name"])
	})
}
