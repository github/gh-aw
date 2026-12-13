//go:build !integration

package runtimes

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("absent, nil, typed-nil, and empty sections return zero Config", func(t *testing.T) {
		var typedNil map[string]any
		for _, input := range []any{nil, typedNil, map[string]any{}} {
			cfg, err := Decode(input)
			require.NoError(t, err)
			assert.False(t, cfg.Enabled())
			assert.Nil(t, cfg.Entries)
		}
	})

	t.Run("decodes all supported properties and version types", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"node": map[string]any{
				"version":             22,
				"if":                  "hashFiles('package.json') != ''",
				"action-repo":         "custom/setup-node",
				"action-version":      "v5",
				"cooldown":            false,
				"run-install-scripts": true,
			},
			"python": map[string]any{
				"version": 3.12,
			},
			"go": map[string]any{
				"version": float64(1),
			},
			"ruby": map[string]any{
				"version": int64(3),
			},
			"java": map[string]any{
				"version": uint64(21),
			},
			"uv": map[string]any{
				"version": "0.13.14",
			},
			"gh-aw": map[string]any{},
		})
		require.NoError(t, err)
		require.True(t, cfg.Enabled())
		require.Len(t, cfg.Entries, 7)

		node := cfg.Entries["node"]
		assert.Equal(t, "22", node.Version)
		assert.Equal(t, "hashFiles('package.json') != ''", node.If)
		assert.Equal(t, "custom/setup-node", node.ActionRepo)
		assert.Equal(t, "v5", node.ActionVersion)
		require.NotNil(t, node.Cooldown)
		assert.False(t, *node.Cooldown)
		require.NotNil(t, node.RunInstallScripts)
		assert.True(t, *node.RunInstallScripts)

		assert.Equal(t, "3.12", cfg.Entries["python"].Version)
		assert.Equal(t, "1", cfg.Entries["go"].Version)
		assert.Equal(t, "3", cfg.Entries["ruby"].Version)
		assert.Equal(t, "21", cfg.Entries["java"].Version)
		assert.Equal(t, "0.13.14", cfg.Entries["uv"].Version)
		assert.Equal(t, Entry{}, cfg.Entries["gh-aw"])
	})

	t.Run("nil property values decode to zero values", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"node": map[string]any{
				"version":             nil,
				"if":                  nil,
				"action-repo":         nil,
				"action-version":      nil,
				"cooldown":            nil,
				"run-install-scripts": nil,
			},
		})
		require.NoError(t, err)
		assert.Equal(t, Entry{}, cfg.Entries["node"])
	})

	t.Run("validation errors", func(t *testing.T) {
		var typedNilEntry map[string]any
		tests := []struct {
			name    string
			input   any
			wantErr string
		}{
			{
				name:    "non-object runtimes section",
				input:   "node",
				wantErr: "runtimes must be an object",
			},
			{
				name:    "invalid runtime ID with uppercase",
				input:   map[string]any{"Node": map[string]any{}},
				wantErr: "runtimes.Node: runtime ID must start with a lowercase letter",
			},
			{
				name:    "invalid runtime ID with underscore",
				input:   map[string]any{"gh_aw": map[string]any{}},
				wantErr: "runtimes.gh_aw: runtime ID must start with a lowercase letter",
			},
			{
				name:    "non-object runtime entry",
				input:   map[string]any{"node": "22"},
				wantErr: "runtimes.node must be an object",
			},
			{
				name:    "nil runtime entry",
				input:   map[string]any{"node": nil},
				wantErr: "runtimes.node must be an object",
			},
			{
				name:    "typed-nil runtime entry",
				input:   map[string]any{"node": typedNilEntry},
				wantErr: "runtimes.node must be an object",
			},
			{
				name:    "invalid version type",
				input:   map[string]any{"node": map[string]any{"version": true}},
				wantErr: "runtimes.node.version must be a string or number",
			},
			{
				name:    "NaN version",
				input:   map[string]any{"node": map[string]any{"version": math.NaN()}},
				wantErr: "runtimes.node.version must be a finite number or string",
			},
			{
				name:    "Inf version",
				input:   map[string]any{"node": map[string]any{"version": math.Inf(1)}},
				wantErr: "runtimes.node.version must be a finite number or string",
			},
			{
				name:    "non-string if condition",
				input:   map[string]any{"go": map[string]any{"if": 42}},
				wantErr: "runtimes.go.if must be a string",
			},
			{
				name:    "non-string action-repo",
				input:   map[string]any{"node": map[string]any{"action-repo": true}},
				wantErr: "runtimes.node.action-repo must be a string",
			},
			{
				name:    "non-string action-version",
				input:   map[string]any{"node": map[string]any{"action-version": 5}},
				wantErr: "runtimes.node.action-version must be a string",
			},
			{
				name:    "non-bool cooldown",
				input:   map[string]any{"node": map[string]any{"cooldown": "false"}},
				wantErr: "runtimes.node.cooldown must be a boolean",
			},
			{
				name:    "non-bool run-install-scripts",
				input:   map[string]any{"node": map[string]any{"run-install-scripts": "true"}},
				wantErr: "runtimes.node.run-install-scripts must be a boolean",
			},
			{
				name:    "unknown property",
				input:   map[string]any{"node": map[string]any{"extra": "value"}},
				wantErr: `runtimes.node has unknown property "extra"`,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := Decode(tt.input)
				require.Error(t, err)
				require.ErrorContains(t, err, tt.wantErr)
			})
		}
	})
}

func TestResolve(t *testing.T) {
	t.Run("empty main and imports return zero Resolved", func(t *testing.T) {
		got := Resolve(Config{}, nil)
		assert.Equal(t, Resolved{}, got)
	})

	t.Run("main-only runtimes populate both Main and Merged", func(t *testing.T) {
		main := Config{
			Entries: map[string]Entry{
				"python": {Version: "3.12", Cooldown: new(false)},
			},
		}
		got := Resolve(main, nil)
		assert.Equal(t, "3.12", got.Main["python"].Version)
		assert.Equal(t, "3.12", got.Merged["python"].Version)
		assert.False(t, got.RunInstallScripts)
	})

	t.Run("merges disjoint main and imported runtimes while keeping Main main-only", func(t *testing.T) {
		main := Config{
			Entries: map[string]Entry{
				"python": {Version: "3.12"},
			},
		}
		imports := []Config{
			{
				Entries: map[string]Entry{
					"node": {Version: "22", RunInstallScripts: new(true)},
				},
			},
		}

		got := Resolve(main, imports)
		assert.Len(t, got.Merged, 2)
		assert.Equal(t, "3.12", got.Merged["python"].Version)
		assert.Equal(t, "22", got.Merged["node"].Version)
		assert.Len(t, got.Main, 1)
		assert.Equal(t, "3.12", got.Main["python"].Version)
		assert.NotContains(t, got.Main, "node")
		assert.True(t, got.RunInstallScripts)
	})

	t.Run("imported runtime replaces main wholesale and later imports override earlier imports", func(t *testing.T) {
		main := Config{
			Entries: map[string]Entry{
				"node": {
					Version:       "20",
					ActionRepo:    "main/setup-node",
					ActionVersion: "v4",
				},
			},
		}
		imports := []Config{
			{
				Entries: map[string]Entry{
					"node": {Version: "22", ActionRepo: "first/setup-node"},
				},
			},
			{
				Entries: map[string]Entry{
					"node": {Version: "24"},
				},
			},
		}

		got := Resolve(main, imports)
		assert.Equal(t, Entry{Version: "24"}, got.Merged["node"])
		assert.Equal(t, Entry{
			Version:       "20",
			ActionRepo:    "main/setup-node",
			ActionVersion: "v4",
		}, got.Main["node"])
	})

	t.Run("run-install-scripts propagation across main and imports", func(t *testing.T) {
		tests := []struct {
			name    string
			main    Config
			imports []Config
			want    bool
		}{
			{
				name: "main node true",
				main: Config{Entries: map[string]Entry{"node": {RunInstallScripts: new(true)}}},
				want: true,
			},
			{
				name: "main node false",
				main: Config{Entries: map[string]Entry{"node": {RunInstallScripts: new(false)}}},
				want: false,
			},
			{
				name: "non-node python true does not enable npm install scripts",
				main: Config{Entries: map[string]Entry{"python": {RunInstallScripts: new(true)}}},
				imports: []Config{
					{Entries: map[string]Entry{"python": {RunInstallScripts: new(true)}}},
				},
				want: false,
			},
			{
				name: "earlier import node true persists even if later import overrides node without it",
				imports: []Config{
					{Entries: map[string]Entry{"node": {Version: "22", RunInstallScripts: new(true)}}},
					{Entries: map[string]Entry{"node": {Version: "24", RunInstallScripts: new(false)}}},
				},
				want: true,
			},
			{
				name: "main node true persists even if import overrides node without it",
				main: Config{Entries: map[string]Entry{"node": {Version: "20", RunInstallScripts: new(true)}}},
				imports: []Config{
					{Entries: map[string]Entry{"node": {Version: "22"}}},
				},
				want: true,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := Resolve(tt.main, tt.imports)
				assert.Equal(t, tt.want, got.RunInstallScripts)
			})
		}
	})

	t.Run("clones entries and bool pointers so Main, Merged, and inputs do not alias", func(t *testing.T) {
		cooldown := false
		scripts := true
		main := Config{
			Entries: map[string]Entry{
				"node": {Version: "22", Cooldown: &cooldown, RunInstallScripts: &scripts},
			},
		}

		got := Resolve(main, nil)
		cooldown = true
		scripts = false
		assert.False(t, *got.Main["node"].Cooldown)
		assert.True(t, *got.Main["node"].RunInstallScripts)
		assert.False(t, *got.Merged["node"].Cooldown)
		assert.True(t, *got.Merged["node"].RunInstallScripts)

		*got.Merged["node"].Cooldown = true
		assert.False(t, *got.Main["node"].Cooldown)
	})
}
