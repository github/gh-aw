package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/stretchr/testify/require"
)

func TestPythonLSPMCPProvisioning(t *testing.T) {
	data := &WorkflowData{Slices: FeatureSlices{Runtimes: runtimes.Resolved{RunInstallScripts: true}}}
	steps := pythonLSPMCPInstallSteps(data)
	require.Len(t, steps, 1)
	step := strings.Join(steps[0], "\n")
	require.Contains(t, step, `cd "${RUNNER_TEMP}/gh-aw/lsp-mcp/python"`)
	require.Contains(t, step, `npm pack --ignore-scripts --silent pyright@1.1.399`)
	require.Contains(t, step, pythonLSPMCPArchiveSHA512+` pyright-1.1.399.tgz | sha512sum -c -`)
	require.Contains(t, step, `npm install -g --prefix "${RUNNER_TEMP}/gh-aw/lsp-mcp/python" --offline --omit=optional --ignore-scripts --no-audit --no-fund "./pyright-1.1.399.tgz"`)
	require.Less(t, strings.Index(step, "sha512sum -c"), strings.Index(step, "npm install"))
	require.Contains(t, step, "NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
	require.Contains(t, step, "NPM_CONFIG_MIN_RELEASE_AGE:")
	require.Equal(t, []string{`${RUNNER_TEMP}/gh-aw/lsp-mcp/python:/pyright:ro`}, pythonLSPMCPMounts(data))
}

func TestPythonLSPMCPRejectsTamperedArchive(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	if _, err := exec.LookPath("sha512sum"); err != nil {
		t.Skip("sha512sum is unavailable")
	}
	temp := t.TempDir()
	bin := filepath.Join(temp, "bin")
	require.NoError(t, os.Mkdir(bin, 0o700))
	npm := "#!/bin/sh\ncase \"$1\" in\npack) printf 'tampered' > pyright-1.1.399.tgz ;;\ninstall) touch \"$RUNNER_TEMP/install-ran\" ;;\nesac\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "npm"), []byte(npm), 0o700))

	var script strings.Builder
	script.WriteString("set -euo pipefail\n")
	for _, line := range pythonLSPMCPInstallSteps(nil)[0][3:] {
		if !strings.HasPrefix(line, "          ") {
			break
		}
		script.WriteString(strings.TrimPrefix(line, "          ") + "\n")
	}
	cmd := exec.Command(bash, "-c", script.String())
	cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(output), "FAILED")
	require.NoFileExists(t, filepath.Join(temp, "install-ran"))
}
