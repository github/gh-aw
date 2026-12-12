//go:build !integration

package lsp

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeAndResolveEmpty(t *testing.T) {
	cfg, err := Decode(Section{})
	require.NoError(t, err)
	assert.Equal(t, Config{}, cfg)

	resolved, err := Resolve(cfg)
	require.NoError(t, err)
	assert.Equal(t, Resolved{}, resolved)
	assert.False(t, resolved.Enabled())
	assert.False(t, resolved.MCPEnabled())
}

func TestDecodeAndResolveLegacyTopLevelLSP(t *testing.T) {
	cfg, err := Decode(Section{
		HasLegacy: true,
		Legacy: map[string]any{
			"typescript": map[string]any{
				"command": "typescript-language-server",
				"args":    []any{"--stdio"},
				"fileExtensions": map[string]any{
					".ts": "typescript",
				},
			},
		},
	})
	require.NoError(t, err)
	assert.True(t, cfg.HasLegacy)
	assert.False(t, cfg.HasTools)

	resolved, err := Resolve(cfg)
	require.NoError(t, err)
	assert.True(t, resolved.Enabled())
	assert.False(t, resolved.MCPEnabled())
	assert.Equal(t, "lsp", resolved.AgentConfigPath)
	assert.False(t, resolved.WarnDeprecatedAgentTrue)
	assert.Equal(t, map[string]ServerConfig{
		"typescript": {
			Command:        "typescript-language-server",
			Args:           []string{"--stdio"},
			FileExtensions: map[string]string{".ts": "typescript"},
		},
	}, resolved.AgentServers)

	// Mutating resolved maps must not mutate the decoded config.
	resolved.AgentServers["typescript"].FileExtensions[".tsx"] = "typescriptreact"
	assert.NotContains(t, cfg.LegacyServers["typescript"].FileExtensions, ".tsx")
}

func TestDecodeRejectsInvalidShapesAndConflicts(t *testing.T) {
	tests := []struct {
		name    string
		section Section
		wantErr string
	}{
		{
			name:    "legacy and tools combined",
			section: Section{HasLegacy: true, Legacy: map[string]any{}, HasTools: true, Tools: map[string]any{}},
			wantErr: "cannot be combined",
		},
		{
			name:    "legacy non-object",
			section: Section{HasLegacy: true, Legacy: "invalid"},
			wantErr: "lsp must be an object",
		},
		{
			name:    "legacy null",
			section: Section{HasLegacy: true, Legacy: nil},
			wantErr: "lsp must be an object",
		},
		{
			name:    "legacy null server entry",
			section: Section{HasLegacy: true, Legacy: map[string]any{"go": nil}},
			wantErr: "lsp.go must not be null",
		},
		{
			name:    "tools non-object",
			section: Section{HasTools: true, Tools: []any{"go"}},
			wantErr: "tools.lsp must be an object",
		},
		{
			name:    "tools null field",
			section: Section{HasTools: true, Tools: map[string]any{"languages": nil}},
			wantErr: "tools.lsp.languages must not be null",
		},
		{
			name:    "non-list languages",
			section: Section{HasTools: true, Tools: map[string]any{"languages": "go"}},
			wantErr: "invalid tools.lsp configuration",
		},
		{
			name:    "non-string language item",
			section: Section{HasTools: true, Tools: map[string]any{"languages": []any{42}}},
			wantErr: "invalid tools.lsp configuration",
		},
		{
			name:    "non-boolean agent",
			section: Section{HasTools: true, Tools: map[string]any{"agent": "false"}},
			wantErr: "invalid tools.lsp configuration",
		},
		{
			name:    "non-boolean refactor",
			section: Section{HasTools: true, Tools: map[string]any{"refactor": "true"}},
			wantErr: "invalid tools.lsp configuration",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode(tc.section)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestResolveBuiltInServersAndStructuralDiffs(t *testing.T) {
	cfg, err := Decode(Section{
		HasTools: true,
		Tools: map[string]any{
			"languages":        []any{"javascript", "yaml", "typescript", "go", "javascript"},
			"structural-diffs": true,
		},
	})
	require.NoError(t, err)

	resolved, err := Resolve(cfg)
	require.NoError(t, err)
	assert.True(t, resolved.Enabled())
	assert.True(t, resolved.StructuralDiffs)
	assert.Equal(t, "tools.lsp.servers", resolved.AgentConfigPath)
	assert.False(t, resolved.WarnDeprecatedAgentTrue)
	assert.Len(t, resolved.AgentServers, 3)
	assert.Len(t, resolved.AnalysisServers, 3)

	assert.Equal(t, "typescript-language-server", resolved.AgentServers["typescript"].Command)
	assert.Equal(t, "/typescript/node_modules/.bin/typescript-language-server", resolved.AnalysisServers["typescript"].Command)
	assert.Equal(t, []string{"--stdio"}, resolved.AnalysisServers["typescript"].Args)
	assert.Equal(t, map[string]string{
		".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript",
		".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript",
	}, resolved.AnalysisServers["typescript"].FileExtensions)
	assert.Equal(t, "/tools/bin/gopls", resolved.AnalysisServers["go"].Command)
	assert.Equal(t, "/tools/bin/yaml-language-server", resolved.AnalysisServers["yaml"].Command)
}

func TestResolveServerOverridesAndNormalization(t *testing.T) {
	override := ServerConfig{
		Command:        "  ./custom-markdown  ",
		Args:           []string{"--custom"},
		FileExtensions: map[string]string{".mdx": "mdx"},
		Version:        "2026-02-08",
	}
	resolved, err := ResolveToolConfig(ToolConfig{
		Languages:       []string{"markdown"},
		Agent:           new(true),
		StructuralDiffs: new(true),
		Servers: map[string]ServerConfig{
			"  Markdown ": override,
			"markdown":    {Command: "ignored-duplicate", FileExtensions: map[string]string{".md": "markdown"}},
			"   ":         {Command: "ignored-empty", FileExtensions: map[string]string{".txt": "text"}},
		},
	})
	require.NoError(t, err)
	assert.True(t, resolved.WarnDeprecatedAgentTrue)
	assert.Equal(t, ServerConfig{
		Command:        "./custom-markdown",
		Args:           []string{"--custom"},
		FileExtensions: map[string]string{".mdx": "mdx"},
		Version:        "2026-02-08",
	}, resolved.AgentServers["markdown"])
	assert.Equal(t, ServerConfig{
		Command:        "/tools/bin/marksman",
		Args:           []string{"server"},
		FileExtensions: map[string]string{".md": "markdown", ".markdown": "markdown"},
	}, resolved.AnalysisServers["markdown"])
}

func TestResolveMCPBackendsAndCSharpIsolation(t *testing.T) {
	resolved, err := ResolveToolConfig(ToolConfig{
		Languages: []string{"yaml", "csharp", "go", "javascript"},
		MCP:       true,
		Refactor:  true,
	})
	require.NoError(t, err)
	assert.True(t, resolved.Enabled())
	assert.True(t, resolved.MCPEnabled())
	assert.True(t, resolved.MCPRefactor)
	assert.Equal(t, []string{"csharp", "go", "typescript", "yaml"}, resolved.MCPBackends)
	assert.Equal(t, map[string]string{
		".cs":   "csharp",
		".go":   "go",
		".js":   "javascript",
		".jsx":  "javascriptreact",
		".mjs":  "javascript",
		".cjs":  "javascript",
		".yaml": "yaml",
		".yml":  "yaml",
	}, resolved.MCPExtensions)
	// C# has no native agent server and must be omitted from AgentServers.
	assert.NotContains(t, resolved.AgentServers, "csharp")
	assert.Contains(t, resolved.AgentServers, "go")
	assert.Contains(t, resolved.AgentServers, "typescript")
	assert.Contains(t, resolved.AgentServers, "yaml")

	// C# for structural diffs uses isolated Roslyn args and skips native agent LSP.
	analysisOnly, err := ResolveToolConfig(ToolConfig{
		Languages:       []string{"csharp"},
		Agent:           new(false),
		StructuralDiffs: new(true),
	})
	require.NoError(t, err)
	assert.Empty(t, analysisOnly.AgentServers)
	require.Contains(t, analysisOnly.AnalysisServers, "csharp")
	assert.Equal(t, "/usr/bin/env", analysisOnly.AnalysisServers["csharp"].Command)
	assert.Equal(t, csharpAnalysisArgs, analysisOnly.AnalysisServers["csharp"].Args)
}

func TestResolveValidationErrors(t *testing.T) {
	tests := []struct {
		name               string
		cfg                ToolConfig
		wantErr            string
		wantStructuredPath string
	}{
		{
			name:    "unknown language",
			cfg:     ToolConfig{Languages: []string{"php"}},
			wantErr: `unknown language "php"`,
		},
		{
			name:    "csharp without isolated consumer",
			cfg:     ToolConfig{Languages: []string{"csharp"}},
			wantErr: `"csharp" has no native agent LSP server`,
		},
		{
			name:    "csharp with agent false and no consumer",
			cfg:     ToolConfig{Languages: []string{"csharp"}, Agent: new(false)},
			wantErr: `"csharp" has no native agent LSP server`,
		},
		{
			name:    "java unsupported for structural diffs",
			cfg:     ToolConfig{Languages: []string{"java"}, StructuralDiffs: new(true)},
			wantErr: `"java" does not support tools.lsp.structural-diffs`,
		},
		{
			name:    "rust unsupported for structural diff object",
			cfg:     ToolConfig{Languages: []string{"rust"}, StructuralDiff: &StructuralDiffConfig{Includes: []string{"src/**"}}},
			wantErr: `"rust" does not support tools.lsp.structural-diff`,
		},
		{
			name:               "structural-diffs false conflicts with structural-diff",
			cfg:                ToolConfig{Languages: []string{"go"}, StructuralDiffs: new(false), StructuralDiff: &StructuralDiffConfig{Excludes: []string{"**/*.gen.go"}}},
			wantErr:            "explicitly disabled by structural-diffs: false",
			wantStructuredPath: "tools.lsp.structural-diff",
		},
		{
			name:               "invalid glob traversal",
			cfg:                ToolConfig{Languages: []string{"go"}, StructuralDiff: &StructuralDiffConfig{Includes: []string{"../secret/**"}}},
			wantErr:            "normalized checkout-relative path segments",
			wantStructuredPath: "tools.lsp.structural-diff.includes[0]",
		},
		{
			name:               "invalid glob malformed globstar",
			cfg:                ToolConfig{Languages: []string{"go"}, StructuralDiff: &StructuralDiffConfig{Excludes: []string{"src/**.go"}}},
			wantErr:            "** must occupy a whole path segment",
			wantStructuredPath: "tools.lsp.structural-diff.excludes[0]",
		},
		{
			name:               "invalid glob unsupported syntax",
			cfg:                ToolConfig{Languages: []string{"go"}, StructuralDiff: &StructuralDiffConfig{Excludes: []string{"!vendor/**"}}},
			wantErr:            "unsupported glob syntax",
			wantStructuredPath: "tools.lsp.structural-diff.excludes[0]",
		},
		{
			name:               "invalid glob surrounding whitespace",
			cfg:                ToolConfig{Languages: []string{"go"}, StructuralDiff: &StructuralDiffConfig{Includes: []string{" src/**"}}},
			wantErr:            "surrounding whitespace or control characters",
			wantStructuredPath: "tools.lsp.structural-diff.includes[0]",
		},
		{
			name:    "servers requires agent LSP",
			cfg:     ToolConfig{Agent: new(false), Languages: []string{"go"}, StructuralDiffs: new(true), Servers: map[string]ServerConfig{"go": {Command: "gopls", FileExtensions: map[string]string{".go": "go"}}}},
			wantErr: "tools.lsp.servers requires agent LSP",
		},
		{
			name:    "structural-diffs requires languages",
			cfg:     ToolConfig{StructuralDiffs: new(true)},
			wantErr: "tools.lsp.structural-diffs requires at least one language",
		},
		{
			name:    "mcp requires languages",
			cfg:     ToolConfig{MCP: true},
			wantErr: "tools.lsp.mcp requires at least one language in tools.lsp.languages: " + MCPLanguageList,
		},
		{
			name:    "custom server missing command",
			cfg:     ToolConfig{Servers: map[string]ServerConfig{"custom": {FileExtensions: map[string]string{".x": "x"}}}},
			wantErr: "tools.lsp.servers.custom.command is required",
		},
		{
			name:    "custom server missing fileExtensions",
			cfg:     ToolConfig{Servers: map[string]ServerConfig{"custom": {Command: "custom-lsp"}}},
			wantErr: "tools.lsp.servers.custom.fileExtensions must define at least one file extension mapping",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveToolConfig(tc.cfg)
			require.ErrorContains(t, err, tc.wantErr)
			if tc.wantStructuredPath != "" {
				var ve validationerror.ValidationError
				require.ErrorAs(t, err, &ve, "expected structured validationerror.ValidationError")
				assert.Equal(t, tc.wantStructuredPath, ve.ValidationField())
			}
		})
	}
}

func TestInstallPinsValidation(t *testing.T) {
	digest := strings.Repeat("a", 64)

	t.Run("accepts valid pins for active consumers", func(t *testing.T) {
		resolved, err := ResolveToolConfig(ToolConfig{
			Languages:       []string{"java", "markdown", "javascript"},
			MCP:             true,
			StructuralDiffs: falseBoolPtr(),
			Pins: InstallPins{
				Image:      &ReleasePin{Version: "24.1.0-bookworm-slim", SHA256: digest},
				Java:       &ReleasePin{Version: "1.64.0-202612060730", SHA256: digest},
				TypeScript: &ReleasePin{Version: "6.2.0", SHA256: digest},
				Markdown: &MarksmanPin{
					Version: "2026-12-06",
					SHA256:  map[string]string{"linux-x64": digest, "linux-arm64": digest, "macos": digest},
				},
			},
		})
		require.NoError(t, err)
		require.NotNil(t, resolved.Pins.Image)
		assert.Equal(t, "24.1.0-bookworm-slim", resolved.Pins.Image.Version)
		require.NotNil(t, resolved.Pins.Markdown)
		assert.Equal(t, digest, resolved.Pins.Markdown.SHA256["linux-x64"])
	})

	t.Run("rejects invalid and unused pins", func(t *testing.T) {
		tests := []struct {
			name    string
			cfg     ToolConfig
			wantErr string
		}{
			{
				name: "unused image pin",
				cfg: ToolConfig{
					Languages: []string{"typescript"},
					Pins:      InstallPins{Image: &ReleasePin{Version: "24.1.0-bookworm-slim", SHA256: digest}},
				},
				wantErr: "tools.lsp.pins.image requires the corresponding built-in LSP consumer",
			},
			{
				name: "invalid typescript version expression",
				cfg: ToolConfig{
					Languages: []string{"typescript"},
					Pins:      InstallPins{TypeScript: &ReleasePin{Version: "${{ inputs.v }}", SHA256: digest}},
				},
				wantErr: "literal release version",
			},
			{
				name: "invalid digest",
				cfg: ToolConfig{
					Languages: []string{"typescript"},
					MCP:       true,
					Pins:      InstallPins{Image: &ReleasePin{Version: "24-bookworm-slim", SHA256: "short"}},
				},
				wantErr: "64-character lowercase hex SHA-256",
			},
			{
				name: "unused java pin",
				cfg: ToolConfig{
					Languages: []string{"typescript"},
					Pins:      InstallPins{Java: &ReleasePin{Version: "1.64.0-202612060730", SHA256: digest}},
				},
				wantErr: "tools.lsp.pins.java requires the corresponding built-in LSP consumer",
			},
			{
				name: "unused markdown pin",
				cfg: ToolConfig{
					Languages: []string{"go"},
					Pins:      InstallPins{Markdown: &MarksmanPin{Version: "2026-12-06", SHA256: map[string]string{"linux-x64": digest}}},
				},
				wantErr: "tools.lsp.pins.markdown requires the built-in Markdown LSP",
			},
			{
				name: "invalid markdown version format",
				cfg: ToolConfig{
					Languages: []string{"markdown"},
					Pins:      InstallPins{Markdown: &MarksmanPin{Version: "v1.0.0", SHA256: map[string]string{"linux-x64": digest}}},
				},
				wantErr: "literal YYYY-MM-DD release",
			},
			{
				name: "unsupported markdown platform",
				cfg: ToolConfig{
					Languages: []string{"markdown"},
					Pins:      InstallPins{Markdown: &MarksmanPin{Version: "2026-12-06", SHA256: map[string]string{"windows-x64": digest}}},
				},
				wantErr: `unsupported platform "windows-x64"`,
			},
			{
				name: "invalid markdown platform digest",
				cfg: ToolConfig{
					Languages: []string{"markdown"},
					Pins:      InstallPins{Markdown: &MarksmanPin{Version: "2026-12-06", SHA256: map[string]string{"linux-x64": "bad"}}},
				},
				wantErr: "tools.lsp.pins.markdown.sha256.linux-x64 requires a 64-character lowercase hex SHA-256",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := ResolveToolConfig(tc.cfg)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})
}

func TestDecodeExplicitAgentTrueRequiresCanonicalKey(t *testing.T) {
	canonicalCfg, err := Decode(Section{
		HasTools: true,
		Tools:    map[string]any{"languages": []any{"go"}, "agent": true},
	})
	require.NoError(t, err)
	canonicalResolved, err := Resolve(canonicalCfg)
	require.NoError(t, err)
	assert.True(t, canonicalResolved.WarnDeprecatedAgentTrue)

	mixedCaseCfg, err := Decode(Section{
		HasTools: true,
		Tools:    map[string]any{"languages": []any{"go"}, "Agent": true},
	})
	require.NoError(t, err)
	mixedCaseResolved, err := Resolve(mixedCaseCfg)
	require.NoError(t, err)
	assert.False(t, mixedCaseResolved.WarnDeprecatedAgentTrue)
}

func TestResolveLegacyValidatesServers(t *testing.T) {
	cfg, err := Decode(Section{
		HasLegacy: true,
		Legacy: map[string]any{
			"python": map[string]any{"command": "", "fileExtensions": map[string]any{".py": "python"}},
		},
	})
	require.NoError(t, err)
	_, err = Resolve(cfg)
	require.ErrorContains(t, err, "lsp.python.command is required")

	cfgNoExt, err := Decode(Section{
		HasLegacy: true,
		Legacy: map[string]any{
			"python": map[string]any{"command": "pyright-langserver"},
		},
	})
	require.NoError(t, err)
	_, err = Resolve(cfgNoExt)
	require.ErrorContains(t, err, "lsp.python.fileExtensions must define at least one file extension mapping")
}

func TestSupportedLanguagesAndBuiltIn(t *testing.T) {
	agentLangs := strings.Split(SupportedLanguages(false), ", ")
	assert.NotContains(t, agentLangs, "csharp")
	assert.Contains(t, agentLangs, "java")
	assert.Contains(t, agentLangs, "rust")

	diffLangs := strings.Split(SupportedLanguages(true), ", ")
	assert.Contains(t, diffLangs, "csharp")
	assert.NotContains(t, diffLangs, "java")
	assert.NotContains(t, diffLangs, "rust")

	tsCaps, ok := BuiltIn("typescript")
	require.True(t, ok)
	assert.Equal(t, BuiltInCapabilities{
		AgentSupported:    true,
		AnalysisSupported: true,
		MCPSupported:      true,
	}, tsCaps)

	csharpCaps, ok := BuiltIn("csharp")
	require.True(t, ok)
	assert.Equal(t, BuiltInCapabilities{
		AgentSupported:    false,
		AnalysisSupported: true,
		MCPSupported:      true,
	}, csharpCaps)

	_, ok = BuiltIn("unknown")
	assert.False(t, ok)
}

func falseBoolPtr() *bool {
	v := false
	return &v
}
