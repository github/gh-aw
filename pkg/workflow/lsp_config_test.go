//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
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
	require.Len(t, resolved.agentServers, 3)
	require.Len(t, resolved.analysisServers, 3)
	require.Equal(t, "typescript-language-server", resolved.agentServers["typescript"].Command)
	require.Equal(t, "/typescript/node_modules/.bin/typescript-language-server", resolved.analysisServers["typescript"].Command)
	require.Equal(t, []string{"--stdio"}, resolved.analysisServers["typescript"].Args)
	require.Equal(t, map[string]string{
		".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript",
		".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript",
	}, resolved.analysisServers["typescript"].FileExtensions)
	require.Equal(t, map[string]string{".go": "go"}, resolved.analysisServers["go"].FileExtensions)
	require.Equal(t, map[string]string{".yaml": "yaml", ".yml": "yaml"}, resolved.analysisServers["yaml"].FileExtensions)

	onlyJavaScript, err := resolveLSPToolConfig(LSPToolConfig{Languages: []string{"javascript"}})
	require.NoError(t, err)
	require.False(t, onlyJavaScript.structuralDiffs)
	require.Empty(t, onlyJavaScript.analysisServers)
	require.NotContains(t, onlyJavaScript.agentServers["typescript"].FileExtensions, ".ts")
}

func TestMarkdownLSPOverrideDoesNotAffectAnalysis(t *testing.T) {
	override := LSPServerConfig{
		Command:        "./custom-server",
		Args:           []string{"--custom"},
		FileExtensions: map[string]string{".mdx": "mdx"},
		Version:        "2026-02-08",
	}
	resolved, err := resolveLSPToolConfig(LSPToolConfig{
		Languages:       []string{"markdown"},
		StructuralDiffs: new(true),
		Servers:         map[string]LSPServerConfig{"markdown": override},
	})
	require.NoError(t, err)
	require.Equal(t, override, resolved.agentServers["markdown"])
	require.Equal(t, LSPServerConfig{
		Command:        "/tools/bin/marksman",
		Args:           []string{"server"},
		FileExtensions: map[string]string{".md": "markdown", ".markdown": "markdown"},
	}, resolved.analysisServers["markdown"])

	data := &WorkflowData{AI: "copilot", LSP: resolved.agentServers, lspAgentConfigPath: resolved.agentConfigPath}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	override.Version = "latest"
	data.LSP["markdown"] = override
	require.ErrorContains(t, NewCompiler().validateLSPSupport(data), "only supports pinned release 2026-02-08")
}

func TestWorkflowLSPPopularRuntimeDefaults(t *testing.T) {
	dir := testutil.TempDir(t, "workflow-lsp-runtimes")
	path := filepath.Join(dir, "workflow.md")
	const source = `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
tools:
  lsp:
    languages: [java, python, rust]
---
Inspect the code.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	require.NoError(t, NewCompiler().CompileWorkflow(path))
	content, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	lock := string(content)
	agent := extractJobSection(lock, "agent")
	for _, tt := range []struct {
		name, settings, install string
	}{
		{"java", `"java":{"command":"gh-aw-jdtls","fileExtensions":{".java":"java"}}`, "/install_java_lsp.sh"},
		{"python", `"python":{"command":"pyright-langserver","args":["--stdio"],"fileExtensions":{".py":"python",".pyi":"python"}}`, "npm install -g pyright@1.1.399"},
		{"rust", `"rust":{"command":"rust-analyzer","fileExtensions":{".rs":"rust"}}`, "rustup component add rust-analyzer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Contains(t, agent, tt.settings)
			require.Equal(t, 1, strings.Count(agent, tt.install))
			require.Less(t, strings.Index(agent, tt.install), strings.Index(agent, tt.settings))
		})
	}
	require.Equal(t, 1, strings.Count(agent, "- name: Setup Node.js\n"))
	require.NotContains(t, agent, "Setup Ruby")
	require.Equal(t, 1, strings.Count(agent, "NPM_CONFIG_IGNORE_SCRIPTS: 'true'"))
	require.Contains(t, agent, javaLSPBinDir+`:$PATH`)
	require.NotContains(t, agent, "name: Setup Java")
	require.Empty(t, extractJobSection(lock, structuralDiffsJobName))
}

func TestResolveWorkflowLSPRejectsAgentOnlyStructuralSelections(t *testing.T) {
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
				Agent:           new(false),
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
		{name: "both declarations", legacy: map[string]any{"lsp": map[string]any{}}, config: map[string]any{}, message: "cannot be combined"},
		{name: "non-list languages", config: map[string]any{"languages": "typescript"}, message: "invalid tools.lsp configuration"},
		{name: "non-string language", config: map[string]any{"languages": []any{42}}, message: "invalid tools.lsp configuration"},
		{name: "non-boolean agent", config: map[string]any{"agent": "false"}, message: "invalid tools.lsp configuration"},
		{name: "non-boolean refactor", config: map[string]any{"refactor": "true"}, message: "invalid tools.lsp configuration"},
		{name: "unknown language", config: map[string]any{"languages": []any{"unregistered"}}, message: `unknown language "unregistered"`},
		{name: "removed Bash built-in", config: map[string]any{"languages": []any{"bash"}}, message: `unknown language "bash"`},
		{name: "removed PHP built-in", config: map[string]any{"languages": []any{"php"}}, message: `unknown language "php"`},
		{name: "removed Ruby built-in", config: map[string]any{"languages": []any{"ruby"}}, message: `unknown language "ruby"`},
		{name: "removed PHP structural selection", config: map[string]any{"languages": []any{"php"}, "structural-diffs": true}, message: `unknown language "php"`},
		{name: "no languages for analysis", config: map[string]any{"structural-diffs": true}, message: "requires at least one language"},
		{
			name: "overrides require agent LSP", message: "tools.lsp.servers requires agent LSP",
			config: map[string]any{
				"agent": false, "languages": []any{"go"}, "structural-diffs": true,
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

func TestWorkflowLSPExplicitAgentTrueDeprecation(t *testing.T) {
	for _, tt := range []struct {
		name, setting string
		enabled, warn bool
	}{
		{name: "omitted", enabled: true},
		{name: "true", setting: "    agent: true\n", enabled: true, warn: true},
		{name: "false", setting: "    agent: false\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const source = "---\non: workflow_dispatch\nstrict: false\nengine: copilot\ntools:\n  github: false\n  lsp:\n    languages: [typescript]\n"
			compiled := compileDefaultRoutingSource(t, source+tt.setting+"---\nInspect symbols.\n")
			require.NoError(t, compiled.err)
			require.Equal(t, tt.enabled, len(compiled.data.LSP) > 0)
			require.Equal(t, tt.warn, strings.Contains(compiled.stderr, "'tools.lsp.agent: true' is deprecated"))
		})
	}
}

func TestWorkflowLSPConsumerSetup(t *testing.T) {
	resolved, err := resolveWorkflowLSP(nil, map[string]any{
		"lsp": map[string]any{
			"languages":        []any{"go", "javascript", "typescript", "yaml"},
			"agent":            false,
			"structural-diffs": true,
		},
	})
	require.NoError(t, err)
	data := &WorkflowData{
		AI:                 "codex",
		LSP:                resolved.agentServers,
		LSPStructuralDiffs: resolved.structuralDiffs,
		LSPAnalysisServers: resolved.analysisServers,
		RunInstallScripts:  true,
		Runtimes:           map[string]any{"go": map[string]any{"version-file": "project-go.mod"}},
	}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	require.Empty(t, NewLSPManager(data.LSP).GenerateInstallSteps(data))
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

func TestWorkflowLSPAgentProvisionedOnce(t *testing.T) {
	dir := testutil.TempDir(t, "workflow-lsp-agent")
	path := filepath.Join(dir, "workflow.md")
	const source = `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
lsp:
  typescript:
    command: typescript-language-server
    args: ["--stdio"]
    fileExtensions:
      ".js": javascript
      ".ts": typescript
---
Inspect the JavaScript and TypeScript code.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	require.NoError(t, NewCompiler().CompileWorkflow(path))
	content, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
	require.NoError(t, err)
	yaml := string(content)
	require.Equal(t, 1, strings.Count(yaml, "- name: Install TypeScript LSP dependencies"))
	require.Equal(t, 1, strings.Count(yaml, "- name: Setup Node.js\n"))
	require.Contains(t, yaml, `"lspServers"`)
	require.Less(t, strings.Index(yaml, "- name: Install TypeScript LSP dependencies"), strings.Index(yaml, `"lspServers"`))
	require.Contains(t, yaml, `".js":"javascript"`)
	require.NotContains(t, yaml, "lsp-analysis/bin")
}

func TestWorkflowLSPToolDoesNotEnterMCPConfiguration(t *testing.T) {
	frontmatter := map[string]any{"tools": map[string]any{
		"lsp": map[string]any{"languages": []any{"typescript"}},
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
	require.Contains(t, config.lsp.agentServers, "typescript")
	require.Contains(t, extractToolsMapFromFrontmatter(frontmatter), "lsp")

	frontmatter["mcp-servers"] = map[string]any{"lsp": map[string]any{"command": "my-mcp-tool"}}
	config, err = compiler.resolveToolsConfiguration(result, "", t.TempDir(), &parser.ImportsResult{}, engine, "copilot")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"command": "my-mcp-tool"}, config.tools["lsp"])
	require.Contains(t, config.lsp.agentServers, "typescript")
	require.Contains(t, NewTools(config.tools).Custom, "lsp")
}

func TestWorkflowLSPAdvancedAgentOverrides(t *testing.T) {
	resolved, err := resolveWorkflowLSP(nil, map[string]any{
		"lsp": map[string]any{
			"languages":        []any{"yaml"},
			"structural-diffs": true,
			"servers": map[string]any{
				"python": map[string]any{"command": "pyright-langserver", "args": []any{"--stdio"}, "version": "1.1.398", "fileExtensions": map[string]any{".py": "python"}},
				"yaml":   map[string]any{"command": "custom-yaml", "version": "1.16.0", "fileExtensions": map[string]any{".yml": "yaml"}},
			},
		},
	})
	require.NoError(t, err)
	data := &WorkflowData{AI: "copilot", LSP: resolved.agentServers, lspAgentConfigPath: resolved.agentConfigPath}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	settings := buildCopilotSettingsContent(data)
	require.Contains(t, settings, `"command":"custom-yaml"`)
	require.Contains(t, settings, `"command":"pyright-langserver"`)
	require.NotContains(t, settings, `".yaml"`)
	agentSteps := stepsToString(NewLSPManager(data.LSP).GenerateInstallSteps(data))
	require.Contains(t, agentSteps, "yaml-language-server@1.16.0")
	require.Contains(t, agentSteps, "pyright@1.1.398")
	require.NotContains(t, resolved.analysisServers, "python")
	require.Equal(t, "/tools/bin/yaml-language-server", resolved.analysisServers["yaml"].Command)
	require.Contains(t, resolved.analysisServers["yaml"].FileExtensions, ".yaml")
	data.LSPAnalysisServers = resolved.analysisServers
	data.LSPStructuralDiffs = true
	analysisSteps := stepsToString(buildLSPAnalysisSetupSteps(data))
	require.Contains(t, analysisSteps, "yaml-language-server@1.15.0")
	require.NotContains(t, analysisSteps, "yaml-language-server@1.16.0")
	require.NotContains(t, analysisSteps, "pyright")
	data.AI = "codex"
	require.ErrorContains(t, NewCompiler().validateLSPSupport(data), "set tools.lsp.agent: false")
}
