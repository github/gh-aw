//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func loadKiroWorkflowDefinition(t *testing.T) EngineDefinition {
	t.Helper()
	content, err := os.ReadFile("../../.github/workflows/shared/kiro.md")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(content), "---", 3)
	if len(parts) != 3 {
		t.Fatal("shared Kiro workflow has invalid frontmatter")
	}
	var frontmatter struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	if err := yaml.Unmarshal([]byte(parts[1]), &frontmatter); err != nil {
		t.Fatal(err)
	}
	if frontmatter.Engine.Behaviors == nil || frontmatter.Engine.Behaviors.MCP == nil {
		t.Fatal("shared Kiro workflow has no MCP behaviors")
	}
	return frontmatter.Engine
}

func TestKiroNetworkDefaultsExcludeOptionalVendorServices(t *testing.T) {
	definition := loadKiroWorkflowDefinition(t)
	engine, err := NewBehaviorDefinedEngine(&definition)
	require.NoError(t, err)
	data := &WorkflowData{
		Model: "kiro/auto", EngineConfig: &EngineConfig{},
		NetworkPermissions: &NetworkPermissions{Allowed: []string{}},
	}
	domains := domainSet(t, engine.allowedDomains(data))
	for _, host := range []string{
		"host.docker.internal", "github.com", "api.github.com",
		"raw.githubusercontent.com", "objects.githubusercontent.com",
	} {
		assert.Contains(t, domains, host)
	}
	vendorDomains := []string{
		"runtime.us-east-1.kiro.dev", "management.us-east-1.kiro.dev",
		"cognito-identity.us-east-1.amazonaws.com",
		"codewhisperer.us-east-1.amazonaws.com", "q.us-east-1.amazonaws.com",
	}
	for _, host := range append(vendorDomains, "prod.download.cli.kiro.dev") {
		for rule := range domains {
			assert.False(t, awfDomainAllowsHost(rule, host), "rule %q must not allow vendor host %q by default", rule, host)
		}
	}
	telemetry := []string{
		"client-telemetry.us-east-1.amazonaws.com", "prod.us-east-1.telemetry.kiro.aws.dev",
	}
	for _, host := range append(telemetry, "prod.assets.shortbread.aws.dev", "unrelated.kiro.dev") {
		for rule := range domains {
			assert.False(t, awfDomainAllowsHost(rule, host), "rule %q must not allow optional host %q", rule, host)
		}
	}
	data.NetworkPermissions.Allowed = []string{"kiro-vendor"}
	optedIn := domainSet(t, engine.allowedDomains(data))
	for _, host := range vendorDomains {
		assert.Contains(t, optedIn, host, "vendor API hosts must remain available through explicit opt-in")
	}
	data.NetworkPermissions.Allowed = telemetry
	telemetryOptedIn := domainSet(t, engine.allowedDomains(data))
	for _, host := range telemetry {
		assert.Contains(t, telemetryOptedIn, host, "telemetry must remain available through literal opt-in")
		for rule := range optedIn {
			assert.False(t, awfDomainAllowsHost(rule, host), "rule %q must not allow optional telemetry host %q", rule, host)
		}
	}
}

func TestKiroCLIStagingUsesPinnedChecksums(t *testing.T) {
	content, err := os.ReadFile("../../.github/workflows/shared/kiro.md")
	if err != nil {
		t.Fatal(err)
	}
	source := string(content)
	for _, expected := range []string{
		"Stage checksum-verified Kiro CLI",
		"https://prod.download.cli.kiro.dev/stable/2.31.1/kirocli-$arch-linux.tar.gz",
		"sha256sum --check --status",
		"22eef4c19c42782316b0e24cdd3399024760eec9056b4298751cb99f33795ace",
		"cf3fc7681cca9677e18c0d22371fe60d7921ca73ea9d751d78f9cb470c0dce6d",
	} {
		if !strings.Contains(source, expected) {
			t.Errorf("Kiro staging step must contain %q", expected)
		}
	}
	if strings.Count(source, "22eef4c19c42782316b0e24cdd3399024760eec9056b4298751cb99f33795ace") != 2 {
		t.Error("x86_64 CLI checksum must be shared by staging and harness verification")
	}
	if strings.Count(source, "cf3fc7681cca9677e18c0d22371fe60d7921ca73ea9d751d78f9cb470c0dce6d") != 2 {
		t.Error("aarch64 CLI checksum must be shared by staging and harness verification")
	}
}

func TestKiroWorkflowConfiguresContainerRuntime(t *testing.T) {
	for _, path := range []string{
		"../../.github/workflows/shared/kiro.md",
		"../../.github/workflows/smoke-kiro.lock.yml",
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read Kiro workflow file %s: %v", path, err)
		}
		config := string(content)

		if strings.Contains(config, `MCP_GATEWAY_HOST_DOMAIN || "localhost"`) {
			t.Errorf("expected %s to avoid the host-only MCP gateway domain", path)
		}
		if !strings.Contains(config, `MCP_GATEWAY_DOMAIN || "host.docker.internal"`) {
			t.Errorf("expected %s to use the container MCP gateway domain", path)
		}
		if !strings.Contains(config, "PATH: `${binDir}:${process.env.PATH || \"\"}`") {
			t.Errorf("expected %s to expose Kiro's sibling binaries on PATH", path)
		}
	}
}

func TestKiroSmokeExercisesNativeMCPAndGoBuild(t *testing.T) {
	content, err := os.ReadFile("../../.github/workflows/smoke-kiro.md")
	if err != nil {
		t.Fatal(err)
	}
	source := string(content)
	for _, expected := range []string{
		"    - go\n",
		"runtimes:\n  go:\n",
		"Do not substitute `gh`, curl, or another CLI",
		"`kiro-cli --version` matches `GH_AW_ENGINE_VERSION`",
	} {
		if !strings.Contains(source, expected) {
			t.Errorf("smoke-kiro must contain %q", expected)
		}
	}
	if strings.Contains(source, "shared/gh.md") {
		t.Error("smoke-kiro must not replace native GitHub MCP with gh-proxy")
	}

	lock, err := os.ReadFile("../../.github/workflows/smoke-kiro.lock.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"GH_AW_ENGINE_VERSION: " + loadKiroWorkflowDefinition(t).Version,
		"proxy.golang.org",
		"sum.golang.org",
		"storage.googleapis.com",
		`"container": "ghcr.io/github/github-mcp-server:`,
		`"GITHUB_READ_ONLY": "1"`,
	} {
		if !strings.Contains(string(lock), expected) {
			t.Errorf("compiled smoke-kiro must contain %q", expected)
		}
	}
	if strings.Contains(string(lock), "--enable-gh-proxy") {
		t.Error("compiled smoke-kiro must not replace native GitHub MCP with gh-proxy")
	}
}

func TestKiroWorkflowLogParser(t *testing.T) {
	definition := loadKiroWorkflowDefinition(t)
	engine, err := NewBehaviorDefinedEngine(&definition)
	if err != nil {
		t.Fatal(err)
	}
	if engine.GetLogParserScriptId() != "kiro_log_parser" {
		t.Fatal("Kiro must use its canonical log parser")
	}
	for _, expected := range []string{"Write Kiro log parser", "Parse agent logs for step summary", "kiro_log_parser.cjs"} {
		lock, err := os.ReadFile("../../.github/workflows/smoke-kiro.lock.yml")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(lock), expected) {
			t.Errorf("compiled Kiro workflow must contain %q", expected)
		}
	}
	script := definition.Behaviors.LogParser + `
const fs = require("fs");
console.log(JSON.stringify(parseLog(fs.readFileSync(0, "utf8"))));
`
	cmd := exec.Command("node", "-e", script)
	cmd.Dir = "../../actions/setup/js"
	cmd.Stdin = strings.NewReader("kiro-cli 2.27.1\n[tool] Running: printf example\n[tool] status: Completed\nExample complete.")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Kiro log parser failed: %v\n%s", err, output)
	}
	var result struct {
		LogEntries []struct {
			Type string         `json:"type"`
			Data map[string]any `json:"data"`
		} `json:"logEntries"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatal(err)
	}
	want := []string{"session.init", "tool.execution_start", "tool.execution_complete", "assistant.message"}
	if len(result.LogEntries) != len(want) {
		t.Fatalf("expected canonical Kiro observations, got %s", output)
	}
	for index, event := range result.LogEntries {
		if event.Type != want[index] || event.Data == nil {
			t.Errorf("event %d = %v, want %s with data", index, event, want[index])
		}
	}
}

func TestKiroMCPAdapter(t *testing.T) {
	adapter := loadKiroWorkflowDefinition(t).Behaviors.MCP.ConfigAdapter
	t.Run("native config and secret-safe logging", func(t *testing.T) {
		workspace := t.TempDir()
		gateway := `{"mcpServers":{
				"github":{"url":"http://localhost:8080/mcp/github","headers":{"Authorization":"Bearer fixture-mcp-secret"},"tools":["search"]},
				"safeoutputs":{"url":"http://localhost:8080/mcp/safeoutputs"},
				"local":{"command":"node","args":["server.cjs"]}
			}}`
		output, err := runKiroAdapter(t, adapter, workspace, gateway, `["safeoutputs"]`)
		if err != nil {
			t.Fatalf("adapter failed: %v\n%s", err, output)
		}
		assertKiroMCPConfig(t, workspace)
		if !strings.Contains(output, "2 native MCP server(s), 1 HTTP server(s), skipped 1 CLI-mounted server(s); permissions=0600") {
			t.Fatalf("missing adapter diagnostics:\n%s", output)
		}
		if strings.Contains(output, "fixture-mcp-secret") || strings.Contains(output, "Authorization") {
			t.Fatalf("adapter logs exposed credentials:\n%s", output)
		}
	})
	for _, test := range []struct {
		name, gateway, cliServers, want string
	}{
		{"malformed gateway", `{"secret":"fixture-mcp-secret"`, `[]`, "must contain valid JSON"},
		{"missing servers", `{}`, `[]`, "must contain an mcpServers object"},
		{"array servers", `{"mcpServers":[]}`, `[]`, "must contain an mcpServers object"},
		{"invalid entry", `{"mcpServers":{"github":null}}`, `[]`, "invalid server entry"},
		{"malformed CLI list", `{"mcpServers":{}}`, `fixture-mcp-secret`, "must be a JSON array"},
		{"object CLI list", `{"mcpServers":{}}`, `{}`, "must be a JSON array"},
		{"non-string CLI name", `{"mcpServers":{}}`, `[1]`, "must be a JSON array"},
	} {
		t.Run(test.name, func(t *testing.T) {
			output, err := runKiroAdapter(t, adapter, t.TempDir(), test.gateway, test.cliServers)
			if err == nil || !strings.Contains(output, test.want) || strings.Contains(output, "fixture-mcp-secret") {
				t.Fatalf("expected secret-safe failure %q, got %v:\n%s", test.want, err, output)
			}
		})
	}
}

func runKiroAdapter(t *testing.T, adapter, workspace, gateway, cliServers string) (string, error) {
	t.Helper()
	scriptPath := filepath.Join(workspace, "adapter.cjs")
	gatewayPath := filepath.Join(workspace, "gateway.json")
	for path, content := range map[string]string{scriptPath: adapter, gatewayPath: gateway} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("node", scriptPath)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"GITHUB_WORKSPACE=" + workspace,
		"MCP_GATEWAY_OUTPUT=" + gatewayPath,
		"MCP_GATEWAY_PORT=8080",
		"GH_AW_MCP_CLI_SERVERS=" + cliServers,
	}
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func assertKiroMCPConfig(t *testing.T, workspace string) {
	t.Helper()
	configPath := filepath.Join(workspace, ".kiro", "settings", "mcp.json")
	content, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Type    string            `json:"type"`
			Headers map[string]string `json:"headers"`
			Tools   []string          `json:"tools"`
			Command string            `json:"command"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	github := config.MCPServers["github"]
	if len(config.MCPServers) != 2 || github.URL != "http://host.docker.internal:8080/mcp/github" ||
		github.Type != "http" || github.Headers["Authorization"] != "Bearer fixture-mcp-secret" || len(github.Tools) != 0 {
		t.Error("adapter did not preserve native HTTP MCP configuration")
	}
	if config.MCPServers["local"].Command != "node" {
		t.Error("adapter did not preserve the stdio server")
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("MCP config permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestKiroHarness(t *testing.T) {
	definition := loadKiroWorkflowDefinition(t)
	if definition.Version != "2.31.1" {
		t.Fatalf("expected verified Kiro release 2.31.1, got %q", definition.Version)
	}
	engine, err := NewBehaviorDefinedEngine(&definition)
	if err != nil {
		t.Fatal(err)
	}
	if engine.GetCapabilities().Plugins {
		t.Fatal("Kiro V2 must not advertise V3-only Powers plugins")
	}
	wantArgs := []string{"chat", "--v2", "--no-interactive", "--trust-all-tools", "--require-mcp-startup"}
	if strings.Join(definition.Behaviors.Execution.Args, "\n") != strings.Join(wantArgs, "\n") {
		t.Fatalf("Kiro must explicitly preserve its V2 headless contract: %v", definition.Behaviors.Execution.Args)
	}
	scriptPath := filepath.Join(t.TempDir(), "kiro_harness.cjs")
	if err := os.WriteFile(scriptPath, []byte(definition.Behaviors.HarnessScript), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{
		"success", "arm64", "secret-fallback", "no-mcp", "missing-key",
		"missing-prompt", "empty-prompt", "invalid-model", "empty-model",
		"version-mismatch", "unsupported-arch", "invalid-mcp", "missing-mcp-servers",
		"checksum", "extraction", "missing-archive", "missing-binary", "verification", "exit3", "exit7", "signal", "spawn",
	} {
		t.Run(scenario, func(t *testing.T) {
			cmd := exec.Command("node", "-e", kiroHarnessTestDriver, scriptPath, scenario)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Kiro harness scenario failed: %v\n%s", err, output)
			}
		})
	}
}

const kiroHarnessTestDriver = `
	const assert = require("node:assert/strict");
	const fs = require("node:fs");
	const vm = require("node:vm");
	const [scriptPath, scenario] = process.argv.slice(1);
	const calls = [];
	const logs = [];
	let cleaned = false;
	const prompt = "--fixture-private-prompt";
	const apiKey = "fixture-api-key";
	const mcpSecret = "fixture-mcp-secret";
	const arch = scenario === "arm64" ? "arm64" : scenario === "unsupported-arch" ? "riscv64" : "x64";
	const checksum = arch === "arm64"
	  ? "cf3fc7681cca9677e18c0d22371fe60d7921ca73ea9d751d78f9cb470c0dce6d"
	  : "22eef4c19c42782316b0e24cdd3399024760eec9056b4298751cb99f33795ace";
	const env = {
	  KIRO_API_KEY: apiKey, KIRO_MODEL: "kiro/auto", GH_AW_ENGINE_VERSION: "2.31.1",
	  GH_AW_PROMPT: "/prompt.md", GITHUB_WORKSPACE: "/workspace",
	  GH_AW_MCP_CONFIG: "/workspace/.kiro/settings/mcp.json", PATH: "/usr/bin",
	};
	if (scenario === "secret-fallback") {
	  delete env.KIRO_API_KEY;
	  env.SECRET_KIRO_API_KEY = apiKey;
	}
	if (scenario === "missing-key") delete env.KIRO_API_KEY;
	if (scenario === "missing-prompt") delete env.GH_AW_PROMPT;
	if (scenario === "invalid-model") env.KIRO_MODEL = "openai/auto";
	if (scenario === "empty-model") env.KIRO_MODEL = "kiro/ ";
	if (scenario === "version-mismatch") env.GH_AW_ENGINE_VERSION = "2.16.1";
	if (scenario === "no-mcp") delete env.GH_AW_MCP_CONFIG;
	const mockFS = {
	  mkdtempSync: () => "/tmp/kiro-fixture",
	  existsSync: path => {
	    if (path === "/workspace/.gh-aw-engine-cache/kiro/kiro-cli.tar.gz") return scenario !== "missing-archive";
	    return scenario !== "missing-binary";
	  },
	  readFileSync: path => {
	    if (path === "/prompt.md") return scenario === "empty-prompt" ? " \n" : prompt;
	    if (path.endsWith("mcp.json")) {
	      if (scenario === "invalid-mcp") return '{"secret":"' + mcpSecret;
	      if (scenario === "missing-mcp-servers") return "{}";
	      return JSON.stringify({mcpServers: {github: {
	        url: "http://host.docker.internal:8080/mcp/github",
	        headers: {Authorization: "Bearer " + mcpSecret},
	      }}});
	    }
	    assert.equal(path, "/workspace/.gh-aw-engine-cache/kiro/kiro-cli.tar.gz");
	    return Buffer.from("fixture-archive");
	  },
	  rmSync: (path, options) => {
	    if (path === "/tmp/kiro-fixture") assert.equal(options.recursive, true);
	    else assert.equal(path, "/workspace/.gh-aw-engine-cache/kiro/kiro-cli.tar.gz");
	    cleaned = true;
	  },
	};
	const spawnSync = (command, args, options) => {
	  calls.push({command, args, options});
	  assert.equal(options.shell, undefined);
	  assert.equal(options.stdio, "inherit");
	  if (scenario === "extraction" && command === "tar") return {status: 2};
	  if (scenario === "verification" && args[0] === "--version") return {status: 9};
	  if (args[0] === "chat") {
	    if (scenario === "exit3") return {status: 3};
	    if (scenario === "exit7") return {status: 7};
	    if (scenario === "signal") return {status: null, signal: "SIGTERM"};
	    if (scenario === "spawn") return {error: new Error("spawn ENOENT"), status: null};
	  }
	  return {status: 0};
	};
	const mockProcess = {
	  argv: ["node", scriptPath, "kiro-cli", "chat", "--v2", "--no-interactive", "--trust-all-tools", "--require-mcp-startup"],
	  env, arch, stderr: {write: text => logs.push(text)},
	};
	vm.runInNewContext(fs.readFileSync(scriptPath, "utf8"), {
	  require: name => {
	    if (name === "fs") return mockFS;
	    if (name === "child_process") return {spawnSync};
	    if (name === "crypto") return {createHash: algorithm => {
	      assert.equal(algorithm, "sha256");
	      return {update: data => {
	        assert.equal(data.toString(), "fixture-archive");
	        return {digest: encoding => {
	          assert.equal(encoding, "hex");
	          return scenario === "checksum" ? "bad-checksum" : checksum;
	        }};
	      }};
	    }};
	    return require(name);
	  },
	  process: mockProcess, Buffer,
	});
	assert.equal(cleaned, true);
	const output = logs.join("");
	for (const secret of [prompt, apiKey, mcpSecret, "Authorization"]) {
	  assert.equal(output.includes(secret), false, "logs exposed " + secret);
	}
	assert.ok(output.includes("[kiro-harness] Starting Kiro CLI 2.31.1"));
	assert.ok(output.includes("Cleaned up Kiro CLI installation; total duration="));
	const failures = {
	  "missing-key": [1, "KIRO_API_KEY is required"],
	  "missing-prompt": [1, "GH_AW_PROMPT is required"],
	  "empty-prompt": [1, "non-empty instruction"],
	  "invalid-model": [1, "kiro/model format"],
	  "empty-model": [1, "must include a model name"],
	  "version-mismatch": [1, "supports only engine.version 2.31.1"],
	  "unsupported-arch": [1, "Unsupported Kiro CLI architecture"],
	  "invalid-mcp": [1, "GH_AW_MCP_CONFIG must contain valid JSON"],
	  "missing-mcp-servers": [1, "must contain an mcpServers object"],
	  "checksum": [1, "checksum did not match"],
	  "missing-archive": [1, "Staged Kiro CLI archive was not found"],
	  "extraction": [2, "extraction failed with exit code 2"],
	  "missing-binary": [1, "executable was not found"],
	  "verification": [9, "verification failed with exit code 9"],
	  "exit3": [3, "required MCP server startup failed"],
	  "exit7": [7, "execution failed with exit code 7"],
	  "signal": [1, "execution failed with signal SIGTERM"],
	  "spawn": [1, "spawn ENOENT"],
	};
	if (failures[scenario]) {
	  const [code, detail] = failures[scenario];
	  assert.equal(mockProcess.exitCode, code);
	  assert.ok(output.includes(detail), output);
	  assert.equal(output.includes("Kiro CLI execution completed"), false);
	  if (["missing-key", "missing-prompt", "empty-prompt", "invalid-model", "empty-model",
	       "version-mismatch", "unsupported-arch", "invalid-mcp", "missing-mcp-servers"].includes(scenario)) {
	    assert.equal(calls.length, 0, "invalid input must fail before downloading");
	  }
	} else {
	  assert.equal(mockProcess.exitCode || 0, 0);
	  assert.equal(calls.length, 3);
	  assert.equal(calls[0].command, "tar");
	  assert.deepEqual(Array.from(calls[0].args), ["-xzf", "/workspace/.gh-aw-engine-cache/kiro/kiro-cli.tar.gz", "-C", "/tmp/kiro-fixture"]);
	  assert.deepEqual(Array.from(calls[1].args), ["--version"]);
	  assert.deepEqual(Array.from(calls[2].args), [
	    "chat", "--v2", "--no-interactive", "--trust-all-tools", "--require-mcp-startup",
	    "--model", "auto", "--", prompt,
	  ]);
	  assert.equal(calls[2].options.cwd, "/workspace");
	  assert.equal(calls[2].options.env.KIRO_API_KEY, apiKey);
	  assert.equal(calls[2].options.env.PATH, "/tmp/kiro-fixture/kirocli/bin:/usr/bin");
	  assert.ok(output.includes("Kiro CLI SHA-256 checksum verified"));
	  assert.ok(output.includes("Kiro CLI execution completed in "));
	  assert.ok(output.includes("Prompt loaded ("));
	  assert.ok(output.includes(scenario === "no-mcp"
	    ? "No GH_AW_MCP_CONFIG path supplied" : "Native MCP configuration loaded (1 server(s))"));
	}
	`
