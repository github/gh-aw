//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/stretchr/testify/require"
)

func TestJavaLSPInstallerRejectsUnverifiedDownload(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	require.NoError(t, os.Mkdir(bin, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "uname"), []byte(`#!/bin/bash
case "$1" in
  -s) echo Linux ;;
  -m) echo x86_64 ;;
esac
`), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "curl"), []byte(`#!/bin/bash
set -eu
while [[ "$1" != --output ]]; do shift; done
printf 'unverified download\n' > "$2"
if [[ "$2" == jdt.tar.gz ]]; then printf '%s\n' "$3" > "$RUNNER_TEMP/jdt-url"; fi
`), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "tar"), []byte("#!/bin/bash\n: > \"$RUNNER_TEMP/extraction-attempted\"\nexit 1\n"), 0o700))
	pathFile := filepath.Join(root, "github-path")
	for _, archive := range []string{"override", "jdt.tar.gz", "jdk.tar.gz"} {
		t.Run(archive, func(t *testing.T) {
			if archive == "jdk.tar.gz" {
				require.NoError(t, os.WriteFile(filepath.Join(bin, "sha256sum"), []byte(`#!/bin/bash
case "$1" in
  jdt.tar.gz) echo 'b1f2abe0b3cccb462cf64fb4a5587c7d09df60cf8be7748b152cbd89d018bdc4  jdt.tar.gz' ;;
  jdk.tar.gz) echo 'bad-digest  jdk.tar.gz' ;;
esac
`), 0o700))
			}
			args := []string{"../../actions/setup/sh/install_java_lsp.sh"}
			rejectedArchive := archive
			if archive == "override" {
				args = append(args, "1.64.0-202612060730", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
				rejectedArchive = "jdt.tar.gz"
			}
			cmd := exec.CommandContext(t.Context(), bash, args...)
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "RUNNER_TEMP="+root, "GITHUB_PATH="+pathFile)
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(output), "Trusted SHA256 verification failed for "+rejectedArchive)
			if archive == "override" {
				url, err := os.ReadFile(filepath.Join(root, "jdt-url"))
				require.NoError(t, err)
				require.Equal(t, "https://download.eclipse.org/jdtls/milestones/1.64.0/jdt-language-server-1.64.0-202612060730.tar.gz\n", string(url))
			}
			require.NoFileExists(t, filepath.Join(root, "extraction-attempted"))
			require.NoFileExists(t, pathFile)
			require.NoDirExists(t, filepath.Join(root, "gh-aw", "engine-cli", "java-lsp"))
		})
	}
}

func TestJavaLSPMCPBackendProvisioning(t *testing.T) {
	step := javaLSPMCPInstallSteps(&WorkflowData{Slices: FeatureSlices{LSP: lsp.Resolved{Pins: LSPInstallPins{Java: &lspReleasePin{Version: "1.64.0-202612060730", SHA256: "abc"}}}}})
	require.Len(t, step, 1)
	require.Contains(t, step[0], `        run: bash "`+SetupActionDestinationShell+`/install_java_lsp.sh" --mcp 1.64.0-202612060730 abc`)
	require.Equal(t, []string{"${RUNNER_TEMP}/gh-aw/lsp-mcp/java:/java:ro"}, javaLSPMCPMounts(nil))
	require.Equal(t, []string{"lsp_mcp_java.cjs"}, javaLSPMCPRuntimeFiles)
	// -Xmx640m, MaxMetaspaceSize=320m, code cache, direct memory and thread stacks must fit.
	require.GreaterOrEqual(t, javaLSPMCPMemoryMB, 640+320+64+64+64)
	require.GreaterOrEqual(t, javaLSPMCPScratchMB, 128)
	require.Greater(t, javaLSPMCPPidsLimit, 64)
}
