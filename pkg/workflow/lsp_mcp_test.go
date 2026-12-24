package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compileLSPMCPFixture(t *testing.T, source string) (string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "workflow.md")
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	if err := NewCompiler(WithVersion("dev")).CompileWorkflow(file); err != nil {
		return "", err
	}
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	return string(lock), err
}

func compileLSPMCPFixtureWithInclude(t *testing.T, source, include string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mcp.md"), []byte(include), 0o600))
	file := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	if err := NewCompiler(WithVersion("dev")).CompileWorkflow(file); err != nil {
		return "", err
	}
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	return string(lock), err
}

func requireLSPMCPExtensions(t *testing.T, agent, expected string) {
	t.Helper()
	_, value, ok := strings.Cut(agent, "GH_AW_LSP_MCP_EXTENSIONS: ")
	require.True(t, ok)
	quoted, _, _ := strings.Cut(value, "\n")
	extensions, err := strconv.Unquote(strings.TrimSpace(quoted))
	require.NoError(t, err)
	require.JSONEq(t, expected, extensions)
}

type testLSPMCPPolicy struct {
	MutationsAllowed      *bool
	ProtectedFiles        []string
	ProtectedPathPrefixes []string
}

func readLSPMCPPolicy(t *testing.T, agent string) testLSPMCPPolicy {
	t.Helper()
	_, value, ok := strings.Cut(agent, "GH_AW_LSP_MCP_REFACTOR_POLICY: ")
	require.True(t, ok)
	quoted, _, _ := strings.Cut(value, "\n")
	encoded, err := strconv.Unquote(strings.TrimSpace(quoted))
	require.NoError(t, err)
	var policy testLSPMCPPolicy
	require.NoError(t, json.Unmarshal([]byte(encoded), &policy))
	require.NotNil(t, policy.MutationsAllowed)
	require.NotNil(t, policy.ProtectedPathPrefixes)
	return policy
}

func TestLSPMCPCompilation(t *testing.T) {
	for _, engine := range NewEngineRegistry().GetSupportedEngines() {
		t.Run(engine, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nstrict: false\nengine: " + engine + "\ntools:\n  github: false\n  lsp:\n    languages: [typescript, javascript]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
			lock, err := compileLSPMCPFixture(t, source)
			require.NoError(t, err)
			agent := extractJobSection(lock, "agent")
			assert.Equal(t, 1, strings.Count(agent, "Install TypeScript LSP dependencies"))
			assert.NotContains(t, agent, "lspServers")
			assert.NotContains(t, lock, "Capture structural diff snapshots")
			for _, value := range []string{"Snapshot source for LSP MCP", isolatedLSPImage, `"lsp": {`, `"list_symbols"`, `"get_symbol"`, `"find_symbol"`, `"find_references"`, `_WORKSPACE}:/workspace:ro"`, `"--network"`, `"none"`, `"--read-only"`, `"--pull=never"`, `/snapshot.json:ro`, `/typescript:ro`} {
				assert.Contains(t, agent, value)
			}
			assert.Contains(t, agent, `"--memory=1024m"`)
			assert.Contains(t, agent, `"--memory-swap=1024m"`)
			assert.NotContains(t, agent, "/runtime/lsp_mcp_server.cjs:rw")
			assert.Contains(t, agent, "/runtime/mcp_logger.cjs:ro")
			assert.Contains(t, agent, "/runtime/error_helpers.cjs:ro")
			assert.Contains(t, agent, "/runtime/lsp_refactor.cjs:ro")
			assert.Contains(t, agent, "/refactor-policy.json:ro")
			assert.NotContains(t, agent, `"refactor"`)
			assert.False(t, *readLSPMCPPolicy(t, agent).MutationsAllowed)
			assert.Contains(t, agent, "export GH_AW_MCP_GATEWAY_WARM_LSP=1")
			assert.NotContains(t, agent, "DEBUG=lsp:workspace")
			assert.NotContains(t, agent, "export GH_AW_MCP_CLI_SERVERS=")
			switch engine {
			case "claude":
				assert.Contains(t, agent, "mcp__lsp__list_symbols,mcp__lsp__get_symbol,mcp__lsp__find_symbol,mcp__lsp__find_references")
			case "agy":
				assert.Contains(t, agent, "convert_gateway_config_agy.cjs")
				assert.Contains(t, agent, "GH_AW_MCP_CONFIG: ${{ github.workspace }}/.agents/mcp_config.json")
			case "gemini":
				assert.Contains(t, agent, "GH_AW_MCP_CONFIG: ${{ github.workspace }}/.gemini/settings.json")
			case "pi":
				assert.Contains(t, agent, "export GH_AW_PI_NATIVE_MCP=1")
			}

			assert.Less(t, strings.Index(agent, "Install TypeScript LSP dependencies"), strings.Index(agent, "Snapshot source for LSP MCP"))
			assert.Less(t, strings.Index(agent, "Snapshot source for LSP MCP"), strings.Index(agent, "Start MCP Gateway"))
			assert.Greater(t, strings.Index(agent, "Remove LSP MCP source snapshot"), strings.Index(agent, "Stop MCP Gateway"))
			assert.Contains(t, agent, `NPM_CONFIG_IGNORE_SCRIPTS: "true"`)
		})
	}
}

func TestLSPMCPFilesystemPolicyDeniesMutations(t *testing.T) {
	data := &WorkflowData{
		Tools: &ToolsConfig{LSP: lsp.Resolved{MCPRefactor: true}},
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{Config: &SandboxRuntimeConfig{Filesystem: &SRTFilesystemConfig{
				AllowWrite: []string{"/tmp"}, DenyWrite: []string{"**/protected.ts"},
			}}},
		},
	}
	mount, err := lspMCPWorkspaceMount(data)
	require.NoError(t, err)
	assert.Equal(t, "${GITHUB_WORKSPACE}:/workspace:ro", mount)
	assert.False(t, lspMCPMutationsAllowed(workflowEngineSettings(data)))
	assert.True(t, lspMCPMutationsAllowed(workflowEngineSettings(&WorkflowData{Tools: &ToolsConfig{LSP: lsp.Resolved{MCPRefactor: true}}})))
}

func TestLSPMCPRefactorOptIn(t *testing.T) {
	for _, tt := range []struct {
		name        string
		sandbox     string
		settings    string
		mcpSettings string
		mcp         bool
		writable    bool
	}{
		{name: "explicit opt-in independent of edit", settings: "  edit: false\n", mcpSettings: "    mcp: true\n    refactor: true\n", mcp: true, writable: true},
		{name: "explicit opt-out", mcpSettings: "    mcp: true\n    refactor: false\n", mcp: true},
		{name: "opt-in alone does not enable MCP", mcpSettings: "    refactor: true\n"},
		{name: "authored filesystem policy overrides opt-in", sandbox: "sandbox:\n  agent:\n    config:\n      filesystem:\n        deny-write: [protected.ts]\n", mcpSettings: "    mcp: true\n    refactor: true\n", mcp: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const prefix = "---\non: workflow_dispatch\nstrict: false\n"
			const tools = "tools:\n  github: false\n"
			const lsp = "  lsp:\n    languages: [typescript]\n    agent: false\n"
			lock, err := compileLSPMCPFixture(t, prefix+tt.sandbox+tools+tt.settings+lsp+tt.mcpSettings+"---\nInspect symbols.\n")
			require.NoError(t, err)
			agent := extractJobSection(lock, "agent")
			if !tt.mcp {
				assert.NotContains(t, agent, "Snapshot source for LSP MCP")
				assert.NotContains(t, agent, `"lsp": {`)
				return
			}
			assert.Contains(t, agent, `"list_symbols"`)
			assert.Equal(t, tt.writable, *readLSPMCPPolicy(t, agent).MutationsAllowed)
			assert.Equal(t, tt.writable, strings.Contains(agent, `_WORKSPACE}:/workspace:rw"`))
			assert.Equal(t, tt.writable, strings.Contains(agent, `"refactor"`))
			manifest, err := lockmanifest.Extract(lock)
			require.NoError(t, err)
			require.NotNil(t, manifest)
			var advertisedTools []string
			for _, server := range manifest.MCPServers {
				if server.Name == "lsp" {
					advertisedTools = server.Tools
				}
			}
			require.Contains(t, advertisedTools, "find_references")
			assert.Equal(t, tt.writable, slices.Contains(advertisedTools, "refactor"))
		})
	}
}

func TestLSPMCPCloudHypervisorKeepsRefactorReadOnly(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\nengine: copilot\nsandbox:\n  agent:\n    runtime: cloud-hypervisor\n"
	const lsp = "tools:\n  github: false\n  lsp:\n    languages: [typescript]\n    agent: false\n    mcp: true\n    refactor: true\n---\nInspect symbols.\n"
	for _, tt := range []struct{ name, policy string }{
		{name: "compiler defaults"},
		{name: "authored restriction", policy: "    config:\n      filesystem:\n        deny-write: [/workspace/protected.ts]\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiled := compileDefaultRoutingSource(t, source+tt.policy+lsp)
			require.NoError(t, compiled.err)
			filesystem := compiled.data.Sandbox.Agent.Config.Filesystem
			require.Contains(t, filesystem.AllowWrite, cloudHypervisorWorkspaceWritePath)
			assert.Equal(t, tt.policy != "", slices.Contains(filesystem.DenyWrite, "/workspace/protected.ts"))
			agent := extractJobSection(compiled.lock, "agent")
			assert.False(t, *readLSPMCPPolicy(t, agent).MutationsAllowed)
			assert.Contains(t, agent, `_WORKSPACE}:/workspace:ro"`)
			assert.NotContains(t, agent, `"refactor"`)
		})
	}
}

func TestLSPMCPImportedEngineTransport(t *testing.T) {
	for _, tc := range []struct {
		engine string
		cli    bool
	}{
		{engine: "opencode"},
		{engine: "aider", cli: true},
		{engine: "deepseek-harness", cli: true},
		{engine: "langgraph", cli: true},
		{engine: "mini-swe-agent", cli: true},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			file := "shared/" + tc.engine + ".md"
			definition, err := os.ReadFile("../../.github/workflows/" + file)
			require.NoError(t, err)
			definitionSource := string(definition)
			if tc.engine == "aider" {
				const manifestPrefix = "      path-prefixes:\n        - .aider/\n"
				require.Contains(t, definitionSource, manifestPrefix)
				definitionSource = strings.Replace(definitionSource, manifestPrefix, manifestPrefix+"        - instructions/aider/\n", 1)
			}
			source := "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\n  copilot-requests: write\n" +
				"imports: [" + file + "]\nmodel: copilot/auto\nengine:\n  id: " + tc.engine + "\ntools:\n  lsp:\n    languages: [typescript]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
			compiled := compileDefaultRoutingFiles(t, map[string]string{"main.md": source, file: definitionSource})
			require.NoError(t, compiled.err)
			agent := extractJobSection(compiled.lock, "agent")
			assert.Contains(t, agent, `"lsp": {`)
			assert.Contains(t, agent, "export GH_AW_MCP_GATEWAY_WARM_LSP=1")
			assert.Contains(t, agent, `"find_references"`)
			if tc.engine == "aider" {
				policy := readLSPMCPPolicy(t, agent)
				assert.Contains(t, policy.ProtectedFiles, "CONVENTIONS.md")
				assert.Contains(t, policy.ProtectedPathPrefixes, "instructions/aider/")
			}
			if tc.cli {
				assert.Contains(t, agent, `GH_AW_MCP_CLI_MOUNT_SERVERS: "[\"lsp\",\"safeoutputs\"]"`)
				assert.Contains(t, agent, `export GH_AW_MCP_CLI_SERVERS='["lsp","safeoutputs"]'`)
				assert.Contains(t, agent, `export PATH="${RUNNER_TEMP}/gh-aw/mcp-cli/bin:$PATH"`)
				prompt := buildMCPCLIPromptSection(workflowEngineSettings(compiled.data))
				require.NotNil(t, prompt)
				assert.Contains(t, prompt.EnvVars["GH_AW_MCP_CLI_SERVERS_LIST"], "lsp --help")
			} else {
				assert.NotContains(t, agent, "export GH_AW_MCP_CLI_SERVERS=")
				assert.Contains(t, agent, "opencode_mcp_config_adapter.cjs")
				assert.Contains(t, agent, `GH_AW_MCP_CONFIG: "/tmp/gh-aw/opencode-mcp.json"`)
			}
		})
	}
}

func TestLSPMCPJavaBackend(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n  lsp:\n    languages: [java]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	for _, value := range []string{
		`"/runtime/lsp_mcp_server.cjs",`, `"java"`, "/lsp_mcp_java.cjs:/runtime/lsp_mcp_java.cjs:ro", "/lsp-mcp/java:/java:ro",
		"--pids-limit=256", "--memory=1280m", "size=160m", `install_java_lsp.sh" --mcp`,
	} {
		assert.Contains(t, agent, value)
	}
	assert.Less(t, strings.Index(agent, "Install Java language server for LSP MCP"), strings.Index(agent, "Start MCP Gateway"))
	assert.NotContains(t, agent, "lsp_mcp_typescript.cjs")
	assert.NotContains(t, agent, "engine-cli/java-lsp", "MCP Java must not be installed onto the agent PATH")
}

func TestLSPMCPGoAndTypeScriptBackends(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n  lsp:\n    languages: [typescript, go]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	for _, value := range []string{
		`"/runtime/lsp_mcp_server.cjs",`, `"go",`, `"typescript"`,
		"/lsp_mcp_common.cjs:/runtime/lsp_mcp_common.cjs:ro", "/lsp_mcp_go.cjs:/runtime/lsp_mcp_go.cjs:ro",
		"/lsp_mcp_typescript.cjs:/runtime/lsp_mcp_typescript.cjs:ro", "/lsp-mcp/go/bin:/gopls:ro", "/lsp-mcp/go/goroot:/goroot:ro", "/typescript:ro",
		`"--pids-limit=192"`, `"--memory=2048m"`, `"--memory-swap=2048m"`, "size=160m",
		"Install pinned gopls for LSP MCP", "golang.org/x/tools/gopls@v" + goplsVersion, "GOTOOLCHAIN=local", "GOFLAGS= ",
		"actions/setup-go",
	} {
		assert.Contains(t, agent, value)
	}
	assert.Less(t, strings.Index(agent, `"go",`), strings.Index(agent, `"typescript"`), "backend names are sorted")
	assert.Less(t, strings.Index(agent, "Install pinned gopls for LSP MCP"), strings.Index(agent, "Start MCP Gateway"))
	assert.NotContains(t, agent, "GITHUB_PATH", "gopls must not be added to the agent PATH")

	goOnly, err := compileLSPMCPFixture(t, strings.Replace(source, "[typescript, go]", "[go]", 1))
	require.NoError(t, err)
	goAgent := extractJobSection(goOnly, "agent")
	assert.NotContains(t, goAgent, "Install TypeScript LSP dependencies")
	assert.NotContains(t, goAgent, "/typescript:ro")
	assert.Contains(t, goAgent, `"--memory=1024m"`)
}

func TestLSPMCPPythonBackend(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nstrict: false\nengine: " + engine + "\ntools:\n  github: false\n  lsp:\n    languages: [python]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
			lock, err := compileLSPMCPFixture(t, source)
			require.NoError(t, err)
			agent := extractJobSection(lock, "agent")
			for _, value := range []string{
				`"/runtime/lsp_mcp_server.cjs",`, `"python"`,
				"/lsp_mcp_common.cjs:/runtime/lsp_mcp_common.cjs:ro",
				"/lsp_mcp_python.cjs:/runtime/lsp_mcp_python.cjs:ro",
				"/lsp_mcp_python_guard.cjs:/runtime/lsp_mcp_python_guard.cjs:ro",
				"/lsp-mcp/python:/pyright:ro", "_WORKSPACE}:/workspace:ro", "/snapshot.json:ro",
				"Install Python LSP MCP dependencies", "npm pack --ignore-scripts --silent pyright@1.1.399",
				pythonLSPMCPArchiveSHA512, "sha512sum -c -", "--offline --omit=optional --ignore-scripts",
				`NPM_CONFIG_IGNORE_SCRIPTS: "true"`, "Setup Node.js",
				`"--network"`, `"none"`, `"--read-only"`, `"--pull=never"`,
				`"--pids-limit=64"`, `"--memory=512m"`, `"--memory-swap=512m"`, "size=32m",
			} {
				assert.Contains(t, agent, value)
			}
			requireLSPMCPExtensions(t, agent, `{".py":"python",".pyi":"python"}`)
			assert.NotContains(t, agent, "lspServers")
			assert.NotContains(t, agent, "Install TypeScript LSP dependencies")
			assert.NotContains(t, agent, "Install pinned gopls")
			assert.Less(t, strings.Index(agent, "Install Python LSP MCP dependencies"), strings.Index(agent, "Start MCP Gateway"))
		})
	}
}

func TestLSPMCPPythonMixedBackends(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n  lsp:\n    languages: [python, javascript, go]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	for _, value := range []string{
		`"go",`, `"python",`, `"typescript"`,
		"/lsp_mcp_go.cjs:/runtime/lsp_mcp_go.cjs:ro",
		"/lsp_mcp_python.cjs:/runtime/lsp_mcp_python.cjs:ro",
		"/lsp_mcp_python_guard.cjs:/runtime/lsp_mcp_python_guard.cjs:ro",
		"/lsp_mcp_typescript.cjs:/runtime/lsp_mcp_typescript.cjs:ro",
		"/lsp-mcp/python:/pyright:ro", "/lsp-mcp/go/bin:/gopls:ro", "/typescript:ro",
		`"--pids-limit=256"`, `"--memory=2560m"`, `"--memory-swap=2560m"`, "size=192m",
		"Install pinned gopls", "Install Python LSP MCP dependencies", "Install TypeScript LSP dependencies",
	} {
		assert.Contains(t, agent, value)
	}
	requireLSPMCPExtensions(t, agent, `{".go":"go",".py":"python",".pyi":"python",".js":"javascript",".jsx":"javascriptreact",".mjs":"javascript",".cjs":"javascript"}`)
	assert.Less(t, strings.Index(agent, `"go",`), strings.Index(agent, `"python",`))
	assert.Less(t, strings.Index(agent, `"python",`), strings.Index(agent, `"typescript"`))
}

func TestLSPMCPPythonIgnoresNativeOverrides(t *testing.T) {
	const source = `---
on: workflow_dispatch
engine: copilot
tools:
  lsp:
    languages: [python]
    mcp: true
    servers:
      python:
        command: custom-python-server
        args: ["--project-config"]
        version: "1.1.398"
        fileExtensions:
          ".py": python
---
Inspect symbols.
`
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, `npm install -g pyright@1.1.398`)
	assert.Contains(t, agent, `"command":"custom-python-server"`)
	assert.Contains(t, agent, `npm pack --ignore-scripts --silent pyright@1.1.399`)
	assert.Contains(t, agent, pythonLSPMCPArchiveSHA512)
	requireLSPMCPExtensions(t, agent, `{".py":"python",".pyi":"python"}`)
	assert.Contains(t, agent, "/lsp_mcp_python_guard.cjs:/runtime/lsp_mcp_python_guard.cjs:ro")
}

func TestLSPMCPDoesNotReplaceOtherConsumers(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [typescript]\n    structural-diffs: true\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, "lspServers")
	assert.Contains(t, agent, "Snapshot source for LSP MCP")
	assert.Equal(t, 1, strings.Count(agent, "Install TypeScript LSP dependencies"))
	assert.Contains(t, extractJobSection(lock, structuralDiffsJobName), "Analyze structural changes offline")
}

func TestLSPMCPCLIProxyAndCopilotSDKPermissions(t *testing.T) {
	t.Run("restricted CLI proxy", func(t *testing.T) {
		source := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\ntools:\n  bash: [echo]\n  cli-proxy: true\n  lsp:\n    languages: [typescript]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
		lock, err := compileLSPMCPFixture(t, source)
		require.NoError(t, err)
		agent := extractJobSection(lock, "agent")
		assert.Contains(t, agent, "lsp:*")
		assert.Contains(t, agent, `export GH_AW_MCP_CLI_SERVERS='["github","lsp","safeoutputs"]'`)
	})

	t.Run("Copilot SDK", func(t *testing.T) {
		source := "---\non: workflow_dispatch\nstrict: false\nengine:\n  id: copilot\n  copilot-sdk: true\ntools:\n  lsp:\n    languages: [typescript]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
		lock, err := compileLSPMCPFixture(t, source)
		require.NoError(t, err)
		agent := extractJobSection(lock, "agent")
		assert.Contains(t, agent, `\"mcp\":true`)
		assert.Contains(t, agent, "lsp(list_symbols)")
		assert.Contains(t, agent, "lsp(get_symbol)")
		assert.Contains(t, agent, "lsp(find_symbol)")
		assert.Contains(t, agent, "lsp(find_references)")
	})
}

func TestLSPMCPCLIProxyMountSelection(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex"} {
		for _, tc := range []struct {
			name, proxy, mcp, mounted string
		}{
			{"enabled", "true", "true", `["lsp","safeoutputs"]`},
			{"proxy disabled", "false", "true", `["safeoutputs"]`},
			{"MCP disabled", "true", "false", `["safeoutputs"]`},
			{"both disabled", "false", "false", `["safeoutputs"]`},
		} {
			t.Run(engine+"/"+tc.name, func(t *testing.T) {
				bash := "[echo]"
				if engine == "codex" {
					bash = `["*"]`
				}
				source := "---\non: workflow_dispatch\nstrict: false\nengine: " + engine + "\ntools:\n  github: false\n  bash: " + bash + "\n  cli-proxy: " + tc.proxy + "\n  lsp:\n    languages: [typescript]\n    agent: false\n    mcp: " + tc.mcp + "\n---\nInspect symbols.\n"
				lock, err := compileLSPMCPFixture(t, source)
				require.NoError(t, err)
				agent := extractJobSection(lock, "agent")
				assert.Contains(t, agent, "GH_AW_MCP_CLI_MOUNT_SERVERS: "+strconv.Quote(tc.mounted))
				assert.Contains(t, agent, `export PATH="${RUNNER_TEMP}/gh-aw/mcp-cli/bin:$PATH"`)
				if tc.mcp == "true" {
					assert.Contains(t, agent, `"lsp": {`)
					assert.Contains(t, agent, `"list_symbols"`)
				} else {
					assert.NotContains(t, agent, `"lsp": {`)
				}
				if tc.proxy == "true" && tc.mcp == "true" && engine != "codex" {
					assert.Contains(t, agent, "lsp:*")
				} else {
					assert.NotContains(t, agent, "lsp:*")
				}
				if tc.proxy == "false" {
					assert.NotContains(t, agent, "export GH_AW_MCP_CLI_SERVERS=")
				}
			})
		}
	}
}

func TestLSPMCPRejectsUnsupportedConfiguration(t *testing.T) {
	for _, tc := range []struct{ name, language, extra, message string }{
		{"custom collision", "typescript", "mcp-servers:\n  lsp:\n    url: https://example.com/mcp\n", "conflicts with mcp-servers.lsp"},
		{"removed language", "ruby", "", `unknown language "ruby"`},
		{"no language", "", "", "requires at least one language"},
		{"unsupported runner", "javascript", "runs-on: windows-latest\n", "requires a Linux runner"},
		{"slim runner", "javascript", "runs-on: ubuntu-slim\n", "requires a Linux runner"},
		{"unpinned gateway", "javascript", "sandbox:\n  mcp:\n    version: latest\n", "requires a pinned MCP Gateway"},
		{"custom gateway", "javascript", "sandbox:\n  mcp:\n    container: ghcr.io/example/gateway\n", "requires the built-in MCP gateway"},
		{"no checkout", "javascript", "checkout: false\n", "requires a primary repository checkout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nstrict: false\n" + tc.extra + "tools:\n  lsp:\n    languages: [" + tc.language + "]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
			_, err := compileLSPMCPFixture(t, source)
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestLSPMCPAllowsExplicitCurrentCheckoutWhenDefaultIsSkipped(t *testing.T) {
	source := "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: none\ncheckout:\n  - repository: owner/target\n    current: true\n    path: repo/\ntools:\n  lsp:\n    languages: [javascript]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, `GH_AW_LSP_MCP_CHECKOUT: "repo"`)
	assert.Contains(t, agent, `_WORKSPACE}/repo:/workspace:ro"`)
}

func TestLSPMCPWorkspaceMountRejectsUnsafeCheckoutPaths(t *testing.T) {
	for _, path := range []string{"../outside", "/abs", "repo:rw", "repo,x", "re po", "-repo"} {
		t.Run(path, func(t *testing.T) {
			_, err := lspMCPWorkspaceMount(&WorkflowData{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{Current: true, Path: path}}}})
			require.Error(t, err)
		})
	}
	mount, err := lspMCPWorkspaceMount(&WorkflowData{
		Tools:    &ToolsConfig{LSP: lsp.Resolved{MCPRefactor: true}},
		Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{Current: true, Path: "./nested/repo/"}}},
	})
	require.NoError(t, err)
	assert.Equal(t, "${GITHUB_WORKSPACE}/nested/repo:/workspace:rw", mount)
}

func TestLSPMCPDisabledDoesNotReserveCustomServer(t *testing.T) {
	const source = `---
on: workflow_dispatch
strict: false
engine: copilot
mcp-servers:
  lsp:
    url: https://example.com/mcp
    allowed: [search_custom]
tools:
  lsp:
    languages: [go]
    mcp: false
---
Inspect symbols.
`
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, "Install Go LSP dependencies")
	assert.Contains(t, agent, `"lspServers":{"go":{"command":"gopls"`)
	assert.Contains(t, agent, `"lsp": {`)
	assert.Contains(t, agent, "https://example.com/mcp")
	assert.NotContains(t, agent, "Snapshot source for LSP MCP")

	manifest, err := lockmanifest.Extract(lock)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	assert.Contains(t, manifest.MCPServers, lockmanifest.MCPServer{Name: "lsp", Tools: []string{"search_custom"}})
}

func TestIncludedMCPServersRemainSeparateFromTools(t *testing.T) {
	const include = "---\nmcp-servers:\n  lsp:\n    url: https://example.com/mcp\n---\n"
	t.Run("preserves custom server", func(t *testing.T) {
		source := "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n---\nInspect.\n@include mcp.md\n"
		lock, err := compileLSPMCPFixtureWithInclude(t, source, include)
		require.NoError(t, err)
		assert.Contains(t, extractJobSection(lock, "agent"), "https://example.com/mcp")
	})
	t.Run("rejects generated server collision", func(t *testing.T) {
		source := "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [javascript]\n    agent: false\n    mcp: true\n---\nInspect.\n@include mcp.md\n"
		_, err := compileLSPMCPFixtureWithInclude(t, source, include)
		require.ErrorContains(t, err, "conflicts with mcp-servers.lsp")
	})
}

func TestLSPMCPMarkdownAndYAMLBackends(t *testing.T) {
	digest := strings.Repeat("b", 64)
	source := "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n  lsp:\n    languages: [markdown, yaml]\n    agent: false\n    mcp: true\n    pins:\n      markdown:\n        version: '2026-12-06'\n        sha256: {linux-x64: " + digest + "}\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	for _, value := range []string{
		`"/runtime/lsp_mcp_server.cjs",`, `"markdown",`, `"yaml"`,
		"/lsp_mcp_markdown.cjs:/runtime/lsp_mcp_markdown.cjs:ro", "/lsp_mcp_yaml.cjs:/runtime/lsp_mcp_yaml.cjs:ro",
		"/lsp-mcp/markdown:/lsp-mcp/markdown:ro", "/lsp-mcp/yaml:/lsp-mcp/yaml:ro",
		`"--memory=1024m"`, `"--pids-limit=128"`, "size=64m",
		"Install Markdown LSP for LSP MCP", `marksman/releases/download/2026-12-06/$asset`, "asset=marksman-linux-x64; digest=" + digest,
		"Install YAML LSP for LSP MCP", "install_yaml_lsp.sh", `NPM_CONFIG_IGNORE_SCRIPTS: "true"`,
		`\".md\"`, `\".markdown\"`, `\".yaml\"`, `\".yml\"`,
	} {
		assert.Contains(t, agent, value)
	}
	assert.NotContains(t, agent, "/typescript:ro")
	assert.Less(t, strings.Index(agent, "Install YAML LSP for LSP MCP"), strings.Index(agent, "Start MCP Gateway"))
}

func TestLSPMCPCSharpBackend(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n  lsp:\n    languages: [csharp]\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	for _, value := range []string{
		`"csharp"`, `GH_AW_LSP_MCP_EXTENSIONS: "{\".cs\":\"csharp\"}"`, "/lsp_mcp_csharp.cjs:/runtime/lsp_mcp_csharp.cjs:ro", "/lsp-mcp/csharp/dotnet:/dotnet:ro", "/lsp-mcp/csharp/roslyn:/roslyn:ro",
		"Install pinned Roslyn C# language server for LSP MCP", roslynMCPVersion, dotnetMCPSDKVersion, "sha512sum -c", "sha256sum -c", "--proto '=https'", `"--network"`, `"none"`, `"--memory=2048m"`, `"--pids-limit=256"`, "size=256m",
	} {
		assert.Contains(t, agent, value)
	}
	for _, pin := range csharpMCPPins {
		assert.Contains(t, agent, pin.sdkSHA512)
		assert.Contains(t, agent, pin.roslynSHA256)
	}
	assert.Less(t, strings.Index(agent, "Install pinned Roslyn C# language server for LSP MCP"), strings.Index(agent, "Start MCP Gateway"))
	assert.NotContains(t, agent, "lspServers", "C# is not offered as an agent LSP server")
	assert.NotContains(t, agent, "GITHUB_PATH")
	assert.NotContains(t, agent, "dotnet restore")
}

func TestLSPMCPCSharpWithStructuralDiffs(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [csharp]\n    mcp: true\n    structural-diffs: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	assert.Contains(t, extractJobSection(lock, "agent"), "Install pinned Roslyn C# language server for LSP MCP")
	assert.Contains(t, extractJobSection(lock, structuralDiffsJobName), `root="${RUNNER_TEMP}/gh-aw/lsp-analysis/csharp"`)
}
