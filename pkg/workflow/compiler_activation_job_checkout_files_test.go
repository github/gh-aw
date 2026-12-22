package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActivationCheckoutFilesIgnoreGitStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake git uses a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err, "git is required for this test")

	repo := t.TempDir()
	initCmd := exec.Command(realGit, "-C", repo, "init", "-q")
	require.NoError(t, initCmd.Run(), "git init should succeed")
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte("content\n"), constants.FilePermSensitive))
	}

	// The fake git emits a warning on stderr before delegating to the real git.
	// With CombinedOutput the warning was merged into the first NUL-separated path.
	fakeDir := t.TempDir()
	script := "#!/bin/sh\nprintf 'warning: simulated git stderr\\n' >&2\nexec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(fakeDir, "git"), []byte(script), constants.FilePermExecutable))
	t.Setenv("PATH", fakeDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	scan := activationSymlinkScan{repoRoot: repo}
	scan.loadCheckoutFiles()

	assert.Equal(t, map[string]struct{}{
		filepath.Join(repo, "alpha.txt"): {},
		filepath.Join(repo, "beta.txt"):  {},
	}, scan.checkoutFiles, "stderr warnings must not be spliced into checkout file paths")
}
