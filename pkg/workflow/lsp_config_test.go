//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/require"
)

func TestResolveWorkflowLSPLanguageSelectors(t *testing.T) {
	resolved, err := resolveWorkflowLSP(nil, map[string]any{
		"lsp": map[string]any{
			"languages":        []any{"javascript", "yaml", "typescript", "go", "javascript"},
			"structural-diffs": true,
		},
	})
	require.NoError(t, err)
	require.True(t, resolved.structuralDiffs)
	require.Len(t, resolved.analysisServers, 3)
	require.Equal(t, "/typescript/node_modules/.bin/typescript-language-server", resolved.analysisServers["typescript"].Command)
	require.Equal(t, []string{"--stdio"}, resolved.analysisServers["typescript"].Args)
	require.Equal(t, map[string]string{
		".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript",
		".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript",
	}, resolved.analysisServers["typescript"].FileExtensions)
	require.Equal(t, map[string]string{".go": "go"}, resolved.analysisServers["go"].FileExtensions)
	require.Equal(t, map[string]string{".yaml": "yaml", ".yml": "yaml"}, resolved.analysisServers["yaml"].FileExtensions)

	onlyJavaScript, err := resolveLSPToolConfig(LSPToolConfig{Languages: []string{"javascript"}, MCP: true})
	require.NoError(t, err)
	require.False(t, onlyJavaScript.structuralDiffs)
	require.Empty(t, onlyJavaScript.analysisServers)
	require.NotContains(t, onlyJavaScript.mcpExtensions, ".ts")
}

func TestResolveWorkflowLSPRejectsMCPOnlyStructuralSelections(t *testing.T) {
	for _, language := range []string{"java", "rust"} {
		t.Run(language, func(t *testing.T) {
			_, err := resolveLSPToolConfig(LSPToolConfig{
				Languages:       []string{"go", language},
				StructuralDiffs: new(true),
			})
			require.ErrorContains(t, err, `"`+language+`" does not support tools.lsp.structural-diffs`)
			require.ErrorContains(t, err, "remove the structural diff configuration")

			_, err = resolveLSPToolConfig(LSPToolConfig{
				Languages:       []string{language},
				MCP:             true,
				StructuralDiffs: new(true),
			})
			require.ErrorContains(t, err, `"`+language+`" does not support tools.lsp.structural-diffs`)
		})
	}
}

func TestResolveWorkflowLSPRejectsInvalidConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name, message string
		legacy        map[string]any
		config        any
	}{
		{name: "top-level lsp", legacy: map[string]any{"lsp": map[string]any{}}, config: map[string]any{}, message: "gh aw fix --write"},
		{name: "engine.lsp", legacy: map[string]any{"engine": map[string]any{"lsp": map[string]any{}}}, message: "gh aw fix --write"},
		{name: "non-list languages", config: map[string]any{"languages": "typescript"}, message: "invalid tools.lsp configuration"},
		{name: "non-string language", config: map[string]any{"languages": []any{42}}, message: "invalid tools.lsp configuration"},
		{name: "removed agent flag", config: map[string]any{"agent": false}, message: "tools.lsp.agent: native Copilot LSP was removed"},
		{name: "no consumer", config: map[string]any{"languages": []any{"go"}}, message: "requires tools.lsp.mcp: true or structural diffs"},
		{name: "unknown language", config: map[string]any{"languages": []any{"unregistered"}}, message: `unknown language "unregistered"`},
		{name: "removed Bash built-in", config: map[string]any{"languages": []any{"bash"}}, message: `unknown language "bash"`},
		{name: "removed PHP built-in", config: map[string]any{"languages": []any{"php"}}, message: `unknown language "php"`},
		{name: "removed Ruby built-in", config: map[string]any{"languages": []any{"ruby"}}, message: `unknown language "ruby"`},
		{name: "removed PHP structural selection", config: map[string]any{"languages": []any{"php"}, "structural-diffs": true}, message: `unknown language "php"`},
		{name: "no languages for analysis", config: map[string]any{"structural-diffs": true}, message: "requires at least one language"},
		{
			name: "removed server overrides", message: "tools.lsp.servers: native Copilot LSP was removed",
			config: map[string]any{
				"languages": []any{"go"}, "structural-diffs": true,
				"servers": map[string]any{"go": map[string]any{"command": "./project-lsp", "fileExtensions": map[string]any{".go": "go"}}},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := resolveWorkflowLSP(tt.legacy, map[string]any{"lsp": tt.config})
			require.ErrorContains(t, err, tt.message)
		})
	}
}

func TestWorkflowLSPConsumerSetup(t *testing.T) {
	resolved, err := resolveWorkflowLSP(nil, map[string]any{
		"lsp": map[string]any{
			"languages":        []any{"go", "javascript", "typescript", "yaml"},
			"structural-diffs": true,
		},
	})
	require.NoError(t, err)
	data := &WorkflowData{
		AI:                 "codex",
		LSPStructuralDiffs: resolved.structuralDiffs,
		LSPAnalysisServers: resolved.analysisServers,
		RunInstallScripts:  true,
		Runtimes:           map[string]any{"go": map[string]any{"version-file": "project-go.mod"}},
	}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	require.Empty(t, DetectRuntimeRequirements(&WorkflowData{LSPAnalysisServers: data.LSPAnalysisServers, LSPStructuralDiffs: true}))
	analysis := stepsToString(buildLSPAnalysisSetupSteps(data))
	for _, expected := range []string{
		"- name: Setup Go\n", "- name: Setup Node.js\n", "Install TypeScript LSP dependencies",
		"Install Go LSP dependencies", "Install YAML LSP dependencies",
		"actions/setup-go@", "actions/setup-node@", "package-manager-cache: false", "          cache: false\n",
		"GOWORK=off GOTOOLCHAIN=local go install golang.org/x/tools/gopls@v" + goplsVersion,
		`npm install -g --prefix "${RUNNER_TEMP}/gh-aw/lsp-analysis" yaml-language-server@1.15.0`,
		typescriptLSPManifestSHA256 + " " + typescriptLSPLockSHA256,
	} {
		require.Equal(t, 1, strings.Count(analysis, expected), expected)
	}
	require.NotContains(t, analysis, "project-go.mod")
	require.Equal(t, 2, strings.Count(analysis, "NPM_CONFIG_IGNORE_SCRIPTS: 'true'"))
	require.Less(t, strings.Index(analysis, "- name: Setup Node.js"), strings.Index(analysis, "Install TypeScript LSP dependencies"))
}

func TestWorkflowLSPToolDoesNotEnterMCPConfiguration(t *testing.T) {
	frontmatter := map[string]any{"tools": map[string]any{
		"lsp": map[string]any{"languages": []any{"typescript"}, "structural-diffs": true},
	}}
	typed, err := ParseFrontmatterConfig(frontmatter)
	require.NoError(t, err)
	require.Equal(t, []string{"typescript"}, typed.Tools.LSP.Languages)

	compiler := NewCompiler()
	engine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)
	result := &parser.FrontmatterResult{Frontmatter: frontmatter}
	config, err := compiler.resolveToolsConfiguration(result, "", t.TempDir(), &parser.ImportsResult{}, engine, "copilot")
	require.NoError(t, err)
	require.NotContains(t, config.tools, "lsp")
	require.Contains(t, config.lsp.analysisServers, "typescript")
	require.Contains(t, extractToolsMapFromFrontmatter(frontmatter), "lsp")

	frontmatter["mcp-servers"] = map[string]any{"lsp": map[string]any{"command": "my-mcp-tool"}}
	config, err = compiler.resolveToolsConfiguration(result, "", t.TempDir(), &parser.ImportsResult{}, engine, "copilot")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"command": "my-mcp-tool"}, config.tools["lsp"])
	require.Contains(t, config.lsp.analysisServers, "typescript")
	require.Contains(t, NewTools(config.tools).Custom, "lsp")
}
