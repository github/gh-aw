//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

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
`), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "tar"), []byte("#!/bin/bash\n: > \"$RUNNER_TEMP/extraction-attempted\"\nexit 1\n"), 0o700))
	pathFile := filepath.Join(root, "github-path")
	for _, archive := range []string{"jdt.tar.gz", "jdk.tar.gz"} {
		t.Run(archive, func(t *testing.T) {
			if archive == "jdk.tar.gz" {
				require.NoError(t, os.WriteFile(filepath.Join(bin, "sha256sum"), []byte(`#!/bin/bash
case "$1" in
  jdt.tar.gz) echo 'b1f2abe0b3cccb462cf64fb4a5587c7d09df60cf8be7748b152cbd89d018bdc4  jdt.tar.gz' ;;
  jdk.tar.gz) echo 'bad-digest  jdk.tar.gz' ;;
esac
`), 0o700))
			}
			cmd := exec.CommandContext(t.Context(), bash, "../../actions/setup/sh/install_java_lsp.sh")
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "RUNNER_TEMP="+root, "GITHUB_PATH="+pathFile)
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(output), "Trusted SHA256 verification failed for "+archive)
			require.NoFileExists(t, filepath.Join(root, "extraction-attempted"))
			require.NoFileExists(t, pathFile)
			require.NoDirExists(t, filepath.Join(root, "gh-aw", "engine-cli", "java-lsp"))
		})
	}
}
