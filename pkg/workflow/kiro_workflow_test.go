//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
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
		Slices: FeatureSlices{Network: NetworkPermissions{Allowed: []string{}}},
	}
	domains := domainSet(t, engine.allowedDomains(NewMainEngineRun(data)))
	for _, host := range []string{
		"host.docker.internal", "github.com", "api.github.com",
		"raw.githubusercontent.com", "objects.githubusercontent.com",
	} {
		assert.Contains(t, domains, host)
	}
	vendorDomains := []string{
		"runtime.us-east-1.kiro.dev", "management.us-east-1.kiro.dev",
		"prod.download.cli.kiro.dev", "cognito-identity.us-east-1.amazonaws.com",
		"codewhisperer.us-east-1.amazonaws.com", "q.us-east-1.amazonaws.com",
	}
	for _, host := range vendorDomains {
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
	data.Slices.Network.Allowed = []string{"kiro-vendor"}
	optedIn := domainSet(t, engine.allowedDomains(NewMainEngineRun(data)))
	for _, host := range vendorDomains {
		assert.Contains(t, optedIn, host, "vendor hosts must remain available through explicit opt-in")
	}
	data.Slices.Network.Allowed = telemetry
	telemetryOptedIn := domainSet(t, engine.allowedDomains(NewMainEngineRun(data)))
	for _, host := range telemetry {
		assert.Contains(t, telemetryOptedIn, host, "telemetry must remain available through explicit opt-in")
		for rule := range optedIn {
			assert.False(t, awfDomainAllowsHost(rule, host), "rule %q must not allow optional telemetry host %q", rule, host)
		}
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
	cmd := nodejstest.Command(t, nodejstest.Inline(t, script))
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
	cmd := nodejstest.Command(t, scriptPath)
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
		"checksum", "download", "missing-binary", "verification", "exit3", "exit7", "signal", "spawn",
	} {
		t.Run(scenario, func(t *testing.T) {
			cmd := nodejstest.Command(t, nodejstest.Fixture(t, "kiro_harness_test_driver.cjs"), scriptPath, scenario)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Kiro harness scenario failed: %v\n%s", err, output)
			}
		})
	}
}
