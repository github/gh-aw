//go:build !integration

package mcpscripts

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeEmptyAndAbsent(t *testing.T) {
	tests := []struct {
		name    string
		section any
	}{
		{name: "nil section", section: nil},
		{name: "empty map", section: map[string]any{}},
		{name: "mode only", section: map[string]any{"mode": "http"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Decode(tt.section)
			require.NoError(t, err)
			assert.False(t, cfg.Enabled())
			assert.Empty(t, cfg.Tools)
			assert.Empty(t, cfg.Mode)
		})
	}
}

func TestDecodeToolsAndFields(t *testing.T) {
	cfg, err := Decode(map[string]any{
		"mode": "stdio", // deprecated mode is ignored; HTTP is always used
		"js-tool": map[string]any{
			"description": "JavaScript tool",
			"script":      "return { ok: true };",
			"inputs": map[string]any{
				"query": map[string]any{
					"description": "Search query",
					"required":    true,
					"default":     "issues",
				},
				"tags": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "string"},
				},
				"raw": map[string]any{
					"type": "array",
				},
			},
			"env": map[string]any{
				"GH_TOKEN": "${{ secrets.GITHUB_TOKEN }}",
			},
			"dependencies": []any{"lodash@4.17.21"},
			"timeout":      120,
		},
		"sh-tool": map[string]any{
			"description": "Shell tool",
			"run":         "echo hi",
			"timeout":     "5m",
		},
		"py-tool": map[string]any{
			"description":  "Python tool",
			"py":           "print('ok')",
			"dependencies": []string{"requests==2.32.3"},
			"timeout":      uint64(45),
		},
		"go-tool": map[string]any{
			"description": "Go tool",
			"go":          `fmt.Println("ok")`,
			"timeout":     90.0,
		},
	})
	require.NoError(t, err)
	assert.True(t, cfg.Enabled())
	assert.Equal(t, ModeHTTP, cfg.Mode)
	require.Len(t, cfg.Tools, 4)

	jsTool := cfg.Tools["js-tool"]
	require.NotNil(t, jsTool)
	assert.Equal(t, "js-tool", jsTool.Name)
	assert.Equal(t, "JavaScript tool", jsTool.Description)
	assert.Equal(t, "return { ok: true };", jsTool.Script)
	assert.Equal(t, 120, jsTool.Timeout)
	assert.Equal(t, []string{"lodash@4.17.21"}, jsTool.Dependencies)
	assert.Equal(t, map[string]string{"GH_TOKEN": "${{ secrets.GITHUB_TOKEN }}"}, jsTool.Env)
	require.Contains(t, jsTool.Inputs, "query")
	assert.Equal(t, ParamTypeString, jsTool.Inputs["query"].Type)
	assert.Equal(t, "Search query", jsTool.Inputs["query"].Description)
	assert.True(t, jsTool.Inputs["query"].Required)
	assert.Equal(t, "issues", jsTool.Inputs["query"].Default)
	assert.Equal(t, &ParamItems{Type: ParamTypeString}, jsTool.Inputs["tags"].Items)
	assert.Nil(t, jsTool.Inputs["raw"].Items)

	assert.Equal(t, 300, cfg.Tools["sh-tool"].Timeout)
	assert.Equal(t, 45, cfg.Tools["py-tool"].Timeout)
	assert.Equal(t, []string{"requests==2.32.3"}, cfg.Tools["py-tool"].Dependencies)
	assert.Equal(t, 90, cfg.Tools["go-tool"].Timeout)
}

func TestDecodeTimeoutParsing(t *testing.T) {
	tests := []struct {
		name    string
		timeout any
		want    int
	}{
		{name: "absent uses default", timeout: nil, want: 60},
		{name: "int", timeout: 30, want: 30},
		{name: "int64", timeout: int64(75), want: 75},
		{name: "uint64", timeout: uint64(90), want: 90},
		{name: "uint64 overflow falls back to default", timeout: uint64(math.MaxUint64), want: 60},
		{name: "float64", timeout: 45.0, want: 45},
		{name: "numeric string", timeout: "120", want: 120},
		{name: "zero numeric string", timeout: "0", want: 0},
		{name: "whitespace numeric string", timeout: " 120 ", want: 120},
		{name: "duration seconds", timeout: "30s", want: 30},
		{name: "duration minutes", timeout: "5m", want: 300},
		{name: "duration six minutes", timeout: "6m", want: 360},
		{name: "duration hours", timeout: "1h", want: 3600},
		{name: "compound duration", timeout: "1h30m", want: 5400},
		{name: "full compound duration", timeout: "2h30m10s", want: 9010},
		{name: "invalid string falls back to default", timeout: "not-a-number", want: 60},
		{name: "spaced duration falls back to default", timeout: "5 m", want: 60},
		{name: "empty string falls back to default", timeout: "", want: 60},
		{name: "whitespace string falls back to default", timeout: "   ", want: 60},
		{name: "negative int falls back to default", timeout: -5, want: 60},
		{name: "negative duration falls back to default", timeout: "-5s", want: 60},
		{name: "NaN float falls back to default", timeout: math.NaN(), want: 60},
		{name: "negative float falls back to default", timeout: -1.0, want: 60},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := map[string]any{
				"description": "Timeout test",
				"script":      "return 'ok';",
			}
			if tt.timeout != nil {
				tool["timeout"] = tt.timeout
			}
			cfg, err := Decode(map[string]any{"t": tool})
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Tools["t"].Timeout)
		})
	}
}

func TestDecodeEmptyStringImplementationMatchesSchema(t *testing.T) {
	cfg, err := Decode(map[string]any{
		"empty-script": map[string]any{
			"description": "Schema permits empty string script",
			"script":      "",
		},
	})
	require.NoError(t, err)
	require.Contains(t, cfg.Tools, "empty-script")
	assert.Empty(t, cfg.Tools["empty-script"].Script)
}

func TestDecodeToolNames(t *testing.T) {
	tool := map[string]any{"description": "Example tool", "run": "echo hello"}
	cfg, err := Decode(map[string]any{"tool_2-name": tool, "mode": "http"})
	require.NoError(t, err)
	require.Len(t, cfg.Tools, 1)
	require.Contains(t, cfg.Tools, "tool_2-name")

	for _, name := range []string{"", "Tool", "2tool", "tool name", "invalid/name"} {
		t.Run(name, func(t *testing.T) {
			_, err := Decode(map[string]any{name: tool})
			require.ErrorContains(t, err, "must start with a lowercase letter")
		})
	}
}

func TestDecodeValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		section any
		wantErr string
	}{
		{
			name:    "non-object section",
			section: "invalid",
			wantErr: "mcp-scripts must be an object",
		},
		{
			name:    "non-object tool entry",
			section: map[string]any{"bad": "echo hi"},
			wantErr: "mcp-scripts.bad must be an object",
		},
		{
			name:    "missing implementation",
			section: map[string]any{"empty": map[string]any{"description": "No impl"}},
			wantErr: "mcp-scripts.empty must specify one of script, run, py, or go",
		},
		{
			name: "multiple implementations",
			section: map[string]any{"both": map[string]any{
				"description": "Two impls",
				"script":      "return 1;",
				"run":         "echo 1",
			}},
			wantErr: "mcp-scripts.both must specify only one of script, run, py, or go",
		},
		{
			name: "non-string description",
			section: map[string]any{"t": map[string]any{
				"description": 123,
				"script":      "return 1;",
			}},
			wantErr: "mcp-scripts.t.description must be a string",
		},
		{
			name: "non-string script",
			section: map[string]any{"t": map[string]any{
				"description": "bad",
				"script":      42,
			}},
			wantErr: "mcp-scripts.t.script must be a string",
		},
		{
			name: "non-object inputs",
			section: map[string]any{"t": map[string]any{
				"description": "bad inputs",
				"script":      "return 1;",
				"inputs":      []any{"a"},
			}},
			wantErr: "mcp-scripts.t.inputs must be an object",
		},
		{
			name: "invalid input parameter type",
			section: map[string]any{"t": map[string]any{
				"description": "bad param type",
				"script":      "return 1;",
				"inputs":      map[string]any{"x": map[string]any{"type": "integer"}},
			}},
			wantErr: "mcp-scripts.t.inputs.x.type must be one of string, number, boolean, array, or object",
		},
		{
			name: "items on non-array input",
			section: map[string]any{"t": map[string]any{
				"description": "bad items",
				"script":      "return 1;",
				"inputs":      map[string]any{"x": map[string]any{"type": "string", "items": map[string]any{"type": "string"}}},
			}},
			wantErr: `mcp-scripts.t.inputs.x.items requires type "array"`,
		},
		{
			name: "invalid items type",
			section: map[string]any{"t": map[string]any{
				"description": "bad items type",
				"script":      "return 1;",
				"inputs":      map[string]any{"x": map[string]any{"type": "array", "items": map[string]any{"type": "bogus"}}},
			}},
			wantErr: "mcp-scripts.t.inputs.x.items.type must be one of",
		},
		{
			name: "non-JSON-serializable input default",
			section: map[string]any{"t": map[string]any{
				"description": "nan default",
				"script":      "return 1;",
				"inputs":      map[string]any{"x": map[string]any{"type": "number", "default": math.NaN()}},
			}},
			wantErr: "mcp-scripts.t.inputs.x.default must be JSON-serializable",
		},
		{
			name: "non-string env value",
			section: map[string]any{"t": map[string]any{
				"description": "bad env",
				"script":      "return 1;",
				"env":         map[string]any{"PORT": 8080},
			}},
			wantErr: "mcp-scripts.t.env.PORT must be a string",
		},
		{
			name: "non-list dependencies",
			section: map[string]any{"t": map[string]any{
				"description":  "bad deps",
				"py":           "print('ok')",
				"dependencies": "requests==2.32.3",
			}},
			wantErr: "mcp-scripts.t.dependencies must be a list of strings",
		},
		{
			name: "non-string dependency element",
			section: map[string]any{"t": map[string]any{
				"description":  "bad dep item",
				"py":           "print('ok')",
				"dependencies": []any{"requests==2.32.3", 123},
			}},
			wantErr: "mcp-scripts.t.dependencies[1] must be a string",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Decode(tt.section)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestResolvePrecedenceAndIsolation(t *testing.T) {
	t.Run("empty inputs resolve to zero Config", func(t *testing.T) {
		resolved := Resolve(Config{}, nil)
		assert.False(t, resolved.Enabled())
		assert.Empty(t, resolved.Mode)
		assert.Nil(t, resolved.Tools)
	})

	t.Run("main wins over imports and earlier imports win over later imports", func(t *testing.T) {
		mainCfg, err := Decode(map[string]any{
			"shared": map[string]any{
				"description": "main version",
				"script":      "return 'main';",
				"timeout":     90,
			},
			"main-only": map[string]any{
				"description": "only in main",
				"run":         "echo main",
			},
		})
		require.NoError(t, err)

		imp1, err := Decode(map[string]any{
			"shared": map[string]any{
				"description": "import1 version",
				"script":      "return 'imp1';",
			},
			"imp-conflict": map[string]any{
				"description":  "import1 wins",
				"py":           "print('imp1')",
				"dependencies": []any{"requests==2.32.3"},
				"timeout":      45,
			},
		})
		require.NoError(t, err)

		imp2, err := Decode(map[string]any{
			"imp-conflict": map[string]any{
				"description": "import2 loses",
				"py":          "print('imp2')",
			},
			"imp2-only": map[string]any{
				"description": "only in import2",
				"run":         "echo imp2",
			},
		})
		require.NoError(t, err)

		resolved := Resolve(mainCfg, []Config{imp1, imp2})
		assert.True(t, resolved.Enabled())
		assert.Equal(t, ModeHTTP, resolved.Mode)
		require.Len(t, resolved.Tools, 4)

		assert.Equal(t, "main version", resolved.Tools["shared"].Description)
		assert.Equal(t, 90, resolved.Tools["shared"].Timeout)
		assert.Equal(t, "only in main", resolved.Tools["main-only"].Description)
		assert.Equal(t, "import1 wins", resolved.Tools["imp-conflict"].Description)
		assert.Equal(t, 45, resolved.Tools["imp-conflict"].Timeout)
		assert.Equal(t, []string{"requests==2.32.3"}, resolved.Tools["imp-conflict"].Dependencies)
		assert.Equal(t, "only in import2", resolved.Tools["imp2-only"].Description)

		// Mutating resolved output must not mutate mainCfg or imports.
		resolved.Tools["shared"].Env["MUTATED"] = "yes"
		resolved.Tools["imp-conflict"].Dependencies[0] = "changed"
		resolved.Tools["added"] = &ToolConfig{Name: "added"}

		assert.NotContains(t, mainCfg.Tools["shared"].Env, "MUTATED")
		assert.NotContains(t, mainCfg.Tools, "added")
		assert.Equal(t, "requests==2.32.3", imp1.Tools["imp-conflict"].Dependencies[0])
	})
}
