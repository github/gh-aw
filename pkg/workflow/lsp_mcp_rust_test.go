package workflow

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRustLSPInstallStepUsesOnlyPinnedServer(t *testing.T) {
	step := renderedSharedStep(generateRustLSPInstallStep())
	for _, required := range []string{
		"BASH_ENV: \"\"",
		`/install_rust_lsp.sh" ` + rustLSPVersion + " " + rustLSPSHA256,
		"timeout-minutes: 5",
	} {
		if !strings.Contains(step, required) {
			t.Fatalf("pinned installer step is missing %q:\n%s", required, step)
		}
	}
	for _, forbidden := range []string{"rustup", "cargo", "runtimes", "${{", "sudo"} {
		if strings.Contains(step, forbidden) {
			t.Fatalf("pinned server provisioning must not contain %q:\n%s", forbidden, step)
		}
	}
}

func TestRustLSPInstallRejectsUntrustedArguments(t *testing.T) {
	script, err := filepath.Abs("../../actions/setup/sh/install_rust_lsp.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		nil,
		{"latest", rustLSPSHA256},
		{"2026-11-30;echo unsafe", rustLSPSHA256},
		{rustLSPVersion, "invalid"},
		{rustLSPVersion, rustLSPSHA256, "extra"},
	} {
		cmd := exec.Command("bash", append([]string{script}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "RUNNER_OS=Linux", "RUNNER_ARCH=X64"}
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "::error::Rust LSP installer requires") {
			t.Fatalf("arguments %q: expected validation error, got %v: %s", args, err, output)
		}
	}
	cmd := exec.Command("bash", script, rustLSPVersion, rustLSPSHA256)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "RUNNER_OS=Linux", "RUNNER_ARCH=ARM64"}
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "requires a Linux X64 runner") {
		t.Fatalf("expected unsupported-platform error, got %v: %s", err, output)
	}
}

func TestLSPMCPRustBackend(t *testing.T) {
	const source = "---\non: workflow_dispatch\nstrict: false\ntools:\n  github: false\n  lsp:\n    languages: [rust]\n    agent: false\n    mcp: true\n---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	for _, value := range []string{
		`"/runtime/lsp_mcp_server.cjs",`, `"rust"`, "/lsp_mcp_rust.cjs:/runtime/lsp_mcp_rust.cjs:ro", "/lsp-mcp/rust:/rust:ro",
		"Install pinned read-only Rust LSP", rustLSPSHA256, `"--memory=1024m"`, `"--network"`, `"none"`, `"--read-only"`, "_WORKSPACE}:/workspace:ro",
	} {
		assert.Contains(t, agent, value)
	}
	assert.Less(t, strings.Index(agent, "Install pinned read-only Rust LSP"), strings.Index(agent, "Start MCP Gateway"))
	for _, forbidden := range []string{"Install TypeScript LSP dependencies", "/typescript:ro", "rustup", "cargo "} {
		assert.NotContains(t, agent, forbidden)
	}

	_, err = compileLSPMCPFixture(t, strings.Replace(source, "on: workflow_dispatch\n", "on: workflow_dispatch\nruns-on: ubuntu-24.04-arm\n", 1))
	require.ErrorContains(t, err, "with rust requires a Linux x64 runner")
}
