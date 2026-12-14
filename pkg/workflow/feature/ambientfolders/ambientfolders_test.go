//go:build !integration

package ambientfolders

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		section any
		want    Config
		wantErr string
	}{
		{
			name:    "nil returns zero config",
			section: nil,
			want:    Config{},
		},
		{
			name:    "empty []any returns zero config",
			section: []any{},
			want:    Config{},
		},
		{
			name:    "empty []string returns zero config",
			section: []string{},
			want:    Config{},
		},
		{
			name:    "array of any strings returns folders",
			section: []any{"docs", "src/lib"},
			want:    Config{Folders: []string{"docs", "src/lib"}},
		},
		{
			name:    "typed []string slice is decoded",
			section: []string{"a", "b", "c"},
			want:    Config{Folders: []string{"a", "b", "c"}},
		},
		{
			name:    "normalizes separators, dot prefixes, whitespace, and duplicates",
			section: []any{" ./docs//shared/ ", `docs\shared`, ".squad", "src/context/"},
			want:    Config{Folders: []string{"docs/shared", ".squad", "src/context"}},
		},
		{
			name:    "unsupported string type returns error",
			section: "docs",
			wantErr: "ambient-folders has an unsupported type",
		},
		{
			name:    "unsupported map type returns error",
			section: map[string]any{"a": "b"},
			wantErr: "ambient-folders has an unsupported type",
		},
		{
			name:    "non-string entry in array returns error",
			section: []any{"docs", 42},
			wantErr: "ambient-folders entry has an unsupported type",
		},
		{
			name:    "boolean first entry in array returns error",
			section: []any{true},
			wantErr: "ambient-folders entry has an unsupported type",
		},
		{
			name:    "empty string entry returns error",
			section: []any{"   "},
			wantErr: "ambient-folders entry is empty",
		},
		{
			name:    "dot entry returns error",
			section: []any{"."},
			wantErr: "is not a relative path within the repository",
		},
		{
			name:    "parent traversal entry returns error",
			section: []any{"../outside"},
			wantErr: "is not a relative path within the repository",
		},
		{
			name:    "nested parent traversal escaping repo returns error",
			section: []any{"docs/../../outside"},
			wantErr: "is not a relative path within the repository",
		},
		{
			name:    "leading slash entry returns error",
			section: []any{"/etc/passwd"},
			wantErr: "is not a relative path within the repository",
		},
		{
			name:    "unsupported character in path returns error",
			section: []any{"docs/my folder"},
			wantErr: "contains unsupported characters",
		},
		{
			name:    "shell expansion character in path returns error",
			section: []any{"docs/$HOME"},
			wantErr: "contains unsupported characters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := Decode(tt.section)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.Equal(t, Config{}, got)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	t.Run("empty main and imports return zero config", func(t *testing.T) {
		t.Parallel()

		got, err := Resolve(Config{}, nil)
		require.NoError(t, err)
		assert.Equal(t, Config{}, got)
	})

	t.Run("merges imports first in order then main with deduplication", func(t *testing.T) {
		t.Parallel()

		imports := []Config{
			{Folders: []string{".squad", ".github/agents"}},
			{Folders: []string{".squad", ".config/agents"}},
		}
		main := Config{Folders: []string{".github/agents", "src/context"}}

		got, err := Resolve(main, imports)
		require.NoError(t, err)
		assert.Equal(t, Config{
			Folders: []string{".squad", ".github/agents", ".config/agents", "src/context"},
		}, got)
	})

	t.Run("deduplicates normalized paths across imports and main", func(t *testing.T) {
		t.Parallel()

		imports := []Config{
			{Folders: []string{"./docs/shared/"}},
		}
		main := Config{Folders: []string{`docs\shared`, "src/context"}}

		got, err := Resolve(main, imports)
		require.NoError(t, err)
		assert.Equal(t, Config{
			Folders: []string{"docs/shared", "src/context"},
		}, got)
	})

	t.Run("validates paths when called directly with raw config", func(t *testing.T) {
		t.Parallel()

		got, err := Resolve(Config{Folders: []string{"../outside"}}, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "is not a relative path within the repository")
		assert.Equal(t, Config{}, got)
	})
}
