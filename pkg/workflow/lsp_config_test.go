//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
)

func TestResolveWorkflowLSPLanguageSelectors(t *testing.T) {
	resolved, err := resolveWorkflowLSP(nil, map[string]any{
		"lsp": map[string]any{
			"languages":        []any{"javascript", "yaml", "typescript", "go", "javascript"},
			"structural-diffs": true,
		},
	})
	require.NoError(t, err)
	require.True(t, resolved.StructuralDiffs)
	require.Len(t, resolved.AgentServers, 3)
	require.Len(t, resolved.AnalysisServers, 3)
	require.Equal(t, "typescript-language-server", resolved.AgentServers["typescript"].Command)
	require.Equal(t, "/typescript/node_modules/.bin/typescript-language-server", resolved.AnalysisServers["typescript"].Command)
	require.Equal(t, []string{"--stdio"}, resolved.AnalysisServers["typescript"].Args)
	require.Equal(t, map[string]string{
		".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript",
		".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript",
	}, resolved.AnalysisServers["typescript"].FileExtensions)
	require.Equal(t, map[string]string{".go": "go"}, resolved.AnalysisServers["go"].FileExtensions)
	require.Equal(t, map[string]string{".yaml": "yaml", ".yml": "yaml"}, resolved.AnalysisServers["yaml"].FileExtensions)

	onlyJavaScript, err := lsp.ResolveToolConfig(LSPToolConfig{Languages: []string{"javascript"}})
	require.NoError(t, err)
	require.False(t, onlyJavaScript.StructuralDiffs)
	require.Empty(t, onlyJavaScript.AnalysisServers)
	require.NotContains(t, onlyJavaScript.AgentServers["typescript"].FileExtensions, ".ts")
}

func TestMarkdownLSPOverrideDoesNotAffectAnalysis(t *testing.T) {
	override := LSPServerConfig{
		Command:        "./custom-server",
		Args:           []string{"--custom"},
		FileExtensions: map[string]string{".mdx": "mdx"},
		Version:        "2026-02-08",
	}
	resolved, err := lsp.ResolveToolConfig(LSPToolConfig{
		Languages:       []string{"markdown"},
		StructuralDiffs: new(true),
		Servers:         map[string]LSPServerConfig{"markdown": override},
	})
	require.NoError(t, err)
	require.Equal(t, override, resolved.AgentServers["markdown"])
	require.Equal(t, LSPServerConfig{
		Command:        "/tools/bin/marksman",
		Args:           []string{"server"},
		FileExtensions: map[string]string{".md": "markdown", ".markdown": "markdown"},
	}, resolved.AnalysisServers["markdown"])

	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, Tools: &ToolsConfig{LSP: lsp.Resolved{AgentServers: resolved.AgentServers, AgentConfigPath: resolved.AgentConfigPath}}}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	override.Version = "latest"
	data.Tools.LSP.AgentServers["markdown"] = override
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
	require.Equal(t, 1, strings.Count(agent, `NPM_CONFIG_IGNORE_SCRIPTS: "true"`))
	require.Contains(t, agent, javaLSPBinDir+`:$PATH`)
	require.NotContains(t, agent, "name: Setup Java")
	require.Empty(t, extractJobSection(lock, structuralDiffsJobName))
}

func TestResolveWorkflowLSPRejectsAgentOnlyStructuralSelections(t *testing.T) {
	for _, language := range []string{"java", "rust"} {
		t.Run(language, func(t *testing.T) {
			_, err := lsp.ResolveToolConfig(LSPToolConfig{
				Languages:       []string{"go", language},
				StructuralDiffs: new(true),
			})
			require.ErrorContains(t, err, `"`+language+`" does not support tools.lsp.structural-diffs`)
			require.ErrorContains(t, err, "remove the structural diff configuration")

			_, err = lsp.ResolveToolConfig(LSPToolConfig{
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

func TestResolveWorkflowLSPPreservesValidationDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		name, field, reason, suggestion string
		config                          map[string]any
	}{
		{
			name: "invalid structural-diff glob",
			config: map[string]any{
				"structural-diff": map[string]any{"includes": []string{"../outside/**"}},
			},
			field:      "tools.lsp.structural-diff.includes[0]",
			reason:     "pattern must use normalized checkout-relative path segments",
			suggestion: "Use a checkout-relative path or glob",
		},
		{
			name: "conflicting structural-diff settings",
			config: map[string]any{
				"structural-diffs": false,
				"structural-diff":  map[string]any{},
			},
			field:      "tools.lsp.structural-diff",
			reason:     "structural diff capture is explicitly disabled by structural-diffs: false",
			suggestion: "Remove structural-diffs: false to enable structural-diff",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := resolveWorkflowLSP(nil, map[string]any{"lsp": tt.config})
			var diagnostic *WorkflowValidationError
			require.ErrorAs(t, err, &diagnostic)
			require.Equal(t, tt.field, diagnostic.Field)
			require.Equal(t, tt.reason, diagnostic.Reason)
			require.Contains(t, diagnostic.Suggestion, tt.suggestion)
			require.NotEmpty(t, diagnostic.Category)
		})
	}
}

func TestWorkflowLSPServerValidationOrder(t *testing.T) {
	const header = "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\n"
	const legacy = `lsp:
  custom:
    command: '   '
    fileExtensions:
      .x: x
`
	const toolsLSP = `  lsp:
    servers:
      custom:
        command: '   '
        fileExtensions:
          .x: x
`
	for _, tt := range []struct{ name, settings, want string }{
		{"legacy", legacy, "lsp.custom.command is required"},
		{"tools", "tools:\n" + toolsLSP, "tools.lsp.servers.custom.command is required"},
		{"earlier engine-setting error", "tools:\n  playwright:\n    mode: mcp\n" + toolsLSP, "built-in Playwright MCP support has been removed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(testutil.TempDir(t, "lsp-validation"), "workflow.md")
			require.NoError(t, os.WriteFile(path, []byte(header+tt.settings+"---\nInspect the code.\n"), 0o600))
			_, err := NewCompiler().ParseWorkflowFile(path)
			require.ErrorContains(t, err, tt.want)
			require.Contains(t, err.Error(), "workflow.md:")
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
			require.Equal(t, tt.enabled, len(compiled.data.Tools.LSP.AgentServers) > 0)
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
		Engine: &EngineConfig{ID: "codex"},
		Tools:  &ToolsConfig{LSP: resolved},
		Runtimes: runtimes.Resolved{
			RunInstallScripts: true,
			Merged:            map[string]runtimes.Entry{"go": {Version: "1.22.4"}},
		},
	}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	require.Empty(t, NewLSPManager(data.Tools.LSP.AgentServers).generateInstallSteps(lspInstallOptions{pins: data.Tools.LSP.Pins}))
	require.Empty(t, DetectRuntimeRequirements(&WorkflowData{Tools: &ToolsConfig{LSP: lsp.Resolved{AnalysisServers: data.Tools.LSP.AnalysisServers, StructuralDiffs: true}}}))
	analysis := renderAnalysisSetup(data)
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
	require.NotContains(t, analysis, "1.22.4")
	require.Equal(t, 2, strings.Count(analysis, "NPM_CONFIG_IGNORE_SCRIPTS: \"true\""))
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

func TestLSPDeclarationIsSeparateFromResolvedTools(t *testing.T) {
	var tools ToolsConfig
	require.NoError(t, json.Unmarshal([]byte(`{"lsp":{"languages":["go"]}}`), &tools))
	require.Zero(t, tools.LSP)
	tools.LSP.AgentServers = map[string]LSPServerConfig{"go": {Command: "gopls"}}
	require.Equal(t, &LSPToolConfig{Languages: []string{"go"}}, tools.ToMap()["lsp"])
	encoded, err := json.Marshal(tools)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"lsp":{"languages":["go"]}`)
	require.NotContains(t, string(encoded), "gopls")
}

func TestWorkflowLSPToolDoesNotEnterMCPConfiguration(t *testing.T) {
	frontmatter := map[string]any{"tools": map[string]any{
		"lsp": map[string]any{"languages": []any{"typescript"}},
	}}

	compiler := NewCompiler()
	engine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)
	result := &parser.FrontmatterResult{Frontmatter: frontmatter}
	setup := &engineSetupResult{importsResult: &parser.ImportsResult{}, agenticEngine: engine}
	config, err := compiler.resolveToolsConfiguration(result, "", t.TempDir(), setup)
	require.NoError(t, err)
	require.NotContains(t, config.tools, "lsp")
	require.Contains(t, config.lsp.AgentServers, "typescript")
	require.Contains(t, extractToolsMapFromFrontmatter(frontmatter), "lsp")

	frontmatter["mcp-servers"] = map[string]any{"lsp": map[string]any{"command": "my-mcp-tool"}}
	config, err = compiler.resolveToolsConfiguration(result, "", t.TempDir(), setup)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"command": "my-mcp-tool"}, config.tools["lsp"])
	require.Contains(t, config.lsp.AgentServers, "typescript")
	tools := buildEffectiveTools(&toolsProcessingResult{tools: config.tools, lsp: config.lsp, resolvedMCPServers: config.resolvedMCPServers})
	require.Contains(t, tools.LSP.AgentServers, "typescript")
	require.Equal(t, config.tools["lsp"], tools.MCPServerDeclarations()["lsp"])
	require.Equal(t, config.tools["lsp"], tools.ToMap()["lsp"])
	require.Equal(t, config.tools["lsp"], tools.EngineVisibleTools(false)["lsp"])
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
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, Tools: &ToolsConfig{LSP: lsp.Resolved{AgentServers: resolved.AgentServers, AgentConfigPath: resolved.AgentConfigPath}}}
	require.NoError(t, NewCompiler().validateLSPSupport(data))
	settings := buildCopilotSettingsContent(NewMainEngineRun(data))
	require.Contains(t, settings, `"command":"custom-yaml"`)
	require.Contains(t, settings, `"command":"pyright-langserver"`)
	require.NotContains(t, settings, `".yaml"`)
	agentSteps := renderLSPInstalls(NewLSPManager(data.Tools.LSP.AgentServers).generateInstallSteps(lspInstallOptions{pins: data.Tools.LSP.Pins}))
	require.Contains(t, agentSteps, "yaml-language-server@1.16.0")
	require.Contains(t, agentSteps, "pyright@1.1.398")
	require.NotContains(t, resolved.AnalysisServers, "python")
	require.Equal(t, "/tools/bin/yaml-language-server", resolved.AnalysisServers["yaml"].Command)
	require.Contains(t, resolved.AnalysisServers["yaml"].FileExtensions, ".yaml")
	data.Tools.LSP.AnalysisServers = resolved.AnalysisServers
	data.Tools.LSP.StructuralDiffs = true
	analysisSteps := renderAnalysisSetup(data)
	require.Contains(t, analysisSteps, "yaml-language-server@1.15.0")
	require.NotContains(t, analysisSteps, "yaml-language-server@1.16.0")
	require.NotContains(t, analysisSteps, "pyright")
	data.Engine = &EngineConfig{ID: "codex"}
	require.ErrorContains(t, NewCompiler().validateLSPSupport(data), "set tools.lsp.agent: false")
}

func TestLSPMatchesWorkflowRegistriesAndPopulatesTools(t *testing.T) {
	builtInKeys := lsp.BuiltInKeys()
	require.Equal(t, builtInKeys, sliceutil.SortedKeys(lspInstallSpecs))

	var mcpSupported []string
	for _, key := range builtInKeys {
		spec, ok := lsp.BuiltIn(key)
		require.True(t, ok)
		if spec.MCPSupported {
			mcpSupported = append(mcpSupported, key)
		}
	}
	require.Equal(t, mcpSupported, sliceutil.SortedKeys(lspMCPBackends))

	const source = `---
on: workflow_dispatch
strict: false
engine: copilot
tools:
  lsp:
    languages: [go, yaml]
    mcp: true
    refactor: true
    structural-diff:
      excludes: ['**/*.gen.go']
      cross-run-fingerprints: true
---
Inspect code.
`
	data, err := NewCompiler().ParseWorkflowString(source, "lsp-tools.md")
	require.NoError(t, err)
	require.NotContains(t, data.Tools.ToMap(), "lsp")
	require.Contains(t, data.Tools.LSP.AgentServers, "go")
	require.Contains(t, data.Tools.LSP.AgentServers, "yaml")
	require.Contains(t, data.Tools.LSP.AnalysisServers, "go")
	require.Contains(t, data.Tools.LSP.AnalysisServers, "yaml")
	require.Equal(t, map[string]string{".go": "go", ".yaml": "yaml", ".yml": "yaml"}, data.Tools.LSP.MCPExtensions)
	require.Equal(t, []string{"go", "yaml"}, data.Tools.LSP.MCPBackends)
	require.True(t, data.Tools.LSP.MCPRefactor)
	require.True(t, data.Tools.LSP.StructuralDiffs)
	require.Equal(t, &LSPStructuralDiffConfig{
		Excludes:             []string{"**/*.gen.go"},
		CrossRunFingerprints: true,
	}, data.Tools.LSP.StructuralDiffFiles)
	require.Equal(t, "tools.lsp.servers", data.Tools.LSP.AgentConfigPath)
	require.True(t, data.Tools.LSP.Enabled())
	require.True(t, data.Tools.LSP.MCPEnabled())
}

func renderAnalysisSetup(data *WorkflowData) string {
	runtimes, steps := buildLSPAnalysisSetupSteps(data.EffectiveTools().LSP)
	return stepsToString(runtimes.actions()) + renderLSPInstalls(steps)
}

func renderLSPInstalls(steps []actions.RunStep) string {
	var out strings.Builder
	for _, step := range steps {
		out.WriteString(renderedSharedStep(step))
	}
	return out.String()
}
