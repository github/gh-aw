//go:build !integration

package excludedenv

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("nil and empty inputs return zero config", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			raw  any
		}{
			{name: "nil", raw: nil},
			{name: "empty any slice", raw: []any{}},
			{name: "empty string slice", raw: []string{}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg, err := Decode(tc.raw)
				require.NoError(t, err)
				assert.Nil(t, cfg.Names)
			})
		}
	})

	t.Run("decodes string lists without aliasing input", func(t *testing.T) {
		anyCfg, err := Decode([]any{"OTEL_EXPORTER_OTLP_HEADERS", "WORKFLOW_PRIVATE_HEADER"})
		require.NoError(t, err)
		assert.Equal(t, []string{"OTEL_EXPORTER_OTLP_HEADERS", "WORKFLOW_PRIVATE_HEADER"}, anyCfg.Names)

		input := []string{"TOKEN_A", "TOKEN_B"}
		strCfg, err := Decode(input)
		require.NoError(t, err)
		assert.Equal(t, []string{"TOKEN_A", "TOKEN_B"}, strCfg.Names)
		strCfg.Names[0] = "MUTATED"
		assert.Equal(t, "TOKEN_A", input[0], "decoded slice must not alias caller input")
	})

	t.Run("rejects invalid shapes and items", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			raw     any
			wantErr string
		}{
			{name: "scalar string", raw: "TOKEN_A", wantErr: "excluded-env must be a list of strings"},
			{name: "object", raw: map[string]any{"TOKEN_A": true}, wantErr: "excluded-env must be a list of strings"},
			{name: "non-string item", raw: []any{"TOKEN_A", 42}, wantErr: "excluded-env list items must be strings"},
			{name: "empty item in any slice", raw: []any{"TOKEN_A", ""}, wantErr: "excluded-env list items must be non-empty strings"},
			{name: "empty item in string slice", raw: []string{""}, wantErr: "excluded-env list items must be non-empty strings"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(tc.raw)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})
}

func TestResolve(t *testing.T) {
	t.Run("unions main and imports deduplicated and sorted", func(t *testing.T) {
		got := Resolve(
			Config{Names: []string{"TOKEN_C", "TOKEN_A"}},
			[]Config{
				{Names: []string{"TOKEN_B", "TOKEN_A"}},
				{Names: []string{"TOKEN_D", "TOKEN_B"}},
			},
		)
		assert.Equal(t, Config{Names: []string{"TOKEN_A", "TOKEN_B", "TOKEN_C", "TOKEN_D"}}, got)
	})

	t.Run("imports only", func(t *testing.T) {
		got := Resolve(Config{}, []Config{{Names: []string{"IMPORT_B", "IMPORT_A"}}})
		assert.Equal(t, Config{Names: []string{"IMPORT_A", "IMPORT_B"}}, got)
	})

	t.Run("main only deduplicates and sorts", func(t *testing.T) {
		got := Resolve(Config{Names: []string{"MAIN_B", "MAIN_A", "MAIN_B"}}, nil)
		assert.Equal(t, Config{Names: []string{"MAIN_A", "MAIN_B"}}, got)
	})

	t.Run("both empty returns zero config", func(t *testing.T) {
		assert.Equal(t, Config{}, Resolve(Config{}, nil))
		assert.Equal(t, Config{}, Resolve(Config{}, []Config{{}, {}}))
	})

	t.Run("does not alias input slices", func(t *testing.T) {
		mainNames := []string{"MAIN_TOKEN"}
		impNames := []string{"IMPORT_TOKEN"}
		got := Resolve(Config{Names: mainNames}, []Config{{Names: impNames}})
		got.Names[0] = "MUTATED"
		assert.Equal(t, []string{"MAIN_TOKEN"}, mainNames)
		assert.Equal(t, []string{"IMPORT_TOKEN"}, impNames)
	})

	t.Run("large inputs stay overflow-safe and sorted", func(t *testing.T) {
		// Preserves regression coverage for CWE-190 capacity hints on large lists.
		n := 100_000
		fromImports := make([]string, n)
		fromMain := make([]string, n)
		for i := range n {
			fromImports[i] = fmt.Sprintf("IMPORT_%d", i)
			fromMain[i] = fmt.Sprintf("MAIN_%d", i)
		}
		got := Resolve(Config{Names: fromMain}, []Config{{Names: fromImports}})
		assert.Len(t, got.Names, 2*n)
		assert.True(t, slices.IsSorted(got.Names))
		assert.Contains(t, got.Names, "IMPORT_0")
		assert.Contains(t, got.Names, fmt.Sprintf("IMPORT_%d", n-1))
		assert.Contains(t, got.Names, "MAIN_0")
		assert.Contains(t, got.Names, fmt.Sprintf("MAIN_%d", n-1))
	})
}

func TestConfigAppendAndPrepend(t *testing.T) {
	t.Run("append preserves order and does not alias backing arrays", func(t *testing.T) {
		backing := make([]string, 8)
		copy(backing, []string{"A", "B"})
		orig := Config{Names: backing[:2]}
		extra := []string{"C", "D"}

		got := orig.Append(extra...)
		assert.Equal(t, []string{"A", "B", "C", "D"}, got.Names)
		assert.Equal(t, []string{"A", "B"}, orig.Names)
		assert.Equal(t, []string{"A", "B", "", "", "", "", "", ""}, backing)

		got.Names[0] = "MUTATED_FIRST"
		got.Names[2] = "MUTATED_THIRD"
		assert.Equal(t, []string{"A", "B"}, orig.Names)
		assert.Equal(t, []string{"C", "D"}, extra)
	})

	t.Run("prepend places names ahead and does not alias backing arrays", func(t *testing.T) {
		backing := make([]string, 8)
		copy(backing, []string{"OTLP_A", "OTLP_B"})
		dst := Config{Names: backing[:2]}
		srcBacking := make([]string, 8)
		copy(srcBacking, []string{"HOST_ONLY", "CUSTOM"})
		src := srcBacking[:2]

		got := dst.Prepend(src...)
		assert.Equal(t, []string{"HOST_ONLY", "CUSTOM", "OTLP_A", "OTLP_B"}, got.Names)
		assert.Equal(t, []string{"OTLP_A", "OTLP_B"}, dst.Names)

		got.Names[0] = "MUTATED_SRC"
		got.Names[2] = "MUTATED_DST"
		assert.Equal(t, []string{"HOST_ONLY", "CUSTOM"}, src)
		assert.Equal(t, []string{"OTLP_A", "OTLP_B"}, dst.Names)
	})

	t.Run("empty arguments leave receiver unchanged", func(t *testing.T) {
		orig := Config{Names: []string{"A"}}
		assert.Equal(t, orig, orig.Append())
		assert.Equal(t, orig, orig.Prepend())
		assert.Equal(t, Config{}, Config{}.Append())
		assert.Equal(t, Config{}, Config{}.Prepend())
	})
}
