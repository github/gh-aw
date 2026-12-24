//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
)

func TestLSPMCPBackendMounts(t *testing.T) {
	if got := markdownLSPMCPMounts(nil); len(got) != 1 || got[0] != "${RUNNER_TEMP}/gh-aw/lsp-mcp/markdown:/lsp-mcp/markdown:ro" {
		t.Fatalf("markdown mounts = %v", got)
	}
	if got := yamlLSPMCPMounts(nil); len(got) != 1 || got[0] != "${RUNNER_TEMP}/gh-aw/lsp-mcp/yaml:/lsp-mcp/yaml:ro" {
		t.Fatalf("yaml mounts = %v", got)
	}
}

func TestMarkdownLSPMCPInstallStepHonoursPins(t *testing.T) {
	pin := &lspMarksmanPin{Version: "2030-01-01", SHA256: map[string]string{"linux-x64": strings.Repeat("a", 64)}}
	for _, tc := range []struct {
		data         *WorkflowData
		version, sum string
	}{
		{nil, markdownLSPVersion, "be5098e8213219269c47fc0d916a66fa31ce0602ec967475c722260aabf26087"},
		{&WorkflowData{Tools: &ToolsConfig{LSP: lsp.Resolved{Pins: LSPInstallPins{Markdown: pin}}}}, "2030-01-01", strings.Repeat("a", 64)},
	} {
		step := renderedSharedStep(markdownLSPMCPInstallSteps(lspInstallOptions{pins: tc.data.EffectiveTools().LSP.Pins})[0])
		for _, want := range []string{"/download/" + tc.version + "/", "digest=" + tc.sum, `install -m 0755 "$download" "${RUNNER_TEMP}/gh-aw/lsp-mcp/markdown/marksman"`} {
			if !strings.Contains(step, want) {
				t.Errorf("markdown step missing %q:\n%s", want, step)
			}
		}
	}
}

func TestYAMLLSPMCPInstallStep(t *testing.T) {
	if yamlLSPPinsErr != nil {
		t.Fatal(yamlLSPPinsErr)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to run the generated installer")
	}
	steps := yamlLSPMCPInstallSteps(lspInstallOptions{})
	if len(steps) != 1 || !strings.Contains(renderedSharedStep(steps[0]), "NPM_CONFIG_IGNORE_SCRIPTS: \"true\"") {
		t.Fatalf("yaml install steps = %v", steps)
	}
	fields, ok := parseWindowsStep(renderedSharedStep(steps[0]) + "\n")
	if !ok {
		t.Fatal("could not parse the YAML LSP install step")
	}
	for _, mismatch := range []bool{false, true} {
		temp := t.TempDir()
		actionDir := filepath.Join(temp, "gh-aw", "actions")
		bin := filepath.Join(temp, "mock-bin")
		for _, dir := range []string{filepath.Join(actionDir, "yaml-lsp"), bin} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		for _, file := range []string{"sh/install_yaml_lsp.sh", "sh/release_integrity.sh", "yaml-lsp/package.json", "yaml-lsp/package-lock.json"} {
			contents, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", file))
			if err != nil {
				t.Fatal(err)
			}
			if mismatch && strings.HasSuffix(file, "package-lock.json") {
				contents = append(contents, ' ')
			}
			if err := os.WriteFile(filepath.Join(actionDir, strings.TrimPrefix(file, "sh/")), contents, 0600); err != nil {
				t.Fatal(err)
			}
		}
		installDir := filepath.Join(temp, "gh-aw", "lsp-mcp", "yaml")
		const mockNpm = `#!/bin/bash
[[ "$*" == "ci --replace-registry-host=npmjs --ignore-scripts --no-audit --no-fund" && "$PWD" == "$EXPECTED_DIR" ]] || exit 1
mkdir -p node_modules/yaml-language-server/bin && touch node_modules/yaml-language-server/bin/yaml-language-server
`
		if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(mockNpm), 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", fields["run"].(string))
		cmd.Env = []string{"RUNNER_TEMP=" + temp, "EXPECTED_DIR=" + installDir, "PATH=" + bin + ":/usr/bin:/bin"}
		output, err := cmd.CombinedOutput()
		if mismatch {
			if err == nil || !strings.Contains(string(output), "SHA256 verification failed for package-lock.json") {
				t.Fatalf("installer did not reject the mismatched lock: %v\n%s", err, output)
			}
			if _, err := os.Stat(filepath.Join(installDir, "node_modules")); !os.IsNotExist(err) {
				t.Fatalf("mismatched lock should fail before npm, stat err = %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("run installer: %v\n%s", err, output)
		}
	}
}
