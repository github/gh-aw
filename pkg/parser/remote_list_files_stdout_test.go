//go:build !integration && !js && !wasm

package parser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// installFakeGit places a stub "git" first on PATH so listing helpers can be
// exercised without a network clone. The stub answers --exec-path with nothing
// and otherwise runs the provided shell body.
func installFakeGit(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake git shell script is not supported on Windows")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nfor arg in \"$@\"; do\n  if [ \"$arg\" = \"--exec-path\" ]; then exit 0; fi\ndone\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write fake git: %v", err)
	}
	t.Setenv("PATH", dir)
}

func TestGitLsTreeStdoutIgnoresStderrOnSuccess(t *testing.T) {
	installFakeGit(t, "echo 'warning: unable to access config.md' >&2\nprintf 'dir/a.md\\ndir/b.md\\n'")

	out, err := gitLsTreeStdout(t.Context(), "ls-tree", "-r", "--name-only", "HEAD", "dir/")
	if err != nil {
		t.Fatalf("gitLsTreeStdout() unexpected error: %v", err)
	}
	if got, want := string(out), "dir/a.md\ndir/b.md\n"; got != want {
		t.Errorf("gitLsTreeStdout() = %q, want %q (stderr must not leak into parsed paths)", got, want)
	}
}

func TestGitLsTreeStdoutIncludesStderrInError(t *testing.T) {
	installFakeGit(t, "echo 'fatal: not a tree object' >&2\nexit 128")

	_, err := gitLsTreeStdout(t.Context(), "ls-tree", "HEAD", "dir/")
	if err == nil {
		t.Fatal("gitLsTreeStdout() expected error, got nil")
	}
	if !strings.Contains(err.Error(), "fatal: not a tree object") {
		t.Errorf("gitLsTreeStdout() error = %q, want it to include git stderr", err.Error())
	}
}
