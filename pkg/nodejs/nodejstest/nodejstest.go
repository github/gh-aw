// Package nodejstest provides test helpers for running JavaScript files via pkg/nodejs.
package nodejstest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
)

var (
	workQueueCLIOnce sync.Once
	workQueueCLIPath string
	workQueueCLIErr  string
)

// WorkQueueCLI returns the gh-aw binary work_queue_client.cjs runs: the
// GH_AW_WORK_QUEUE_CLI binary when set, else one built once per test process
// from this module.
func WorkQueueCLI(t testing.TB) string {
	t.Helper()
	if path := os.Getenv("GH_AW_WORK_QUEUE_CLI"); path != "" { //nolint:osgetenvlibrary // test helper: CI hands its prebuilt binary to every test process
		return path
	}
	workQueueCLIOnce.Do(func() {
		module, err := exec.Command("go", "env", "GOMOD").Output()
		if err != nil {
			workQueueCLIErr = "go env GOMOD: " + err.Error()
			return
		}
		dir, err := os.MkdirTemp("", "gh-aw-cli-")
		if err != nil {
			workQueueCLIErr = err.Error()
			return
		}
		binary := filepath.Join(dir, "gh-aw")
		build := exec.Command("go", "build", "-o", binary, "./cmd/gh-aw")
		build.Dir = filepath.Dir(strings.TrimSpace(string(module)))
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if output, err := build.CombinedOutput(); err != nil {
			workQueueCLIErr = "go build ./cmd/gh-aw: " + err.Error() + "\n" + string(output)
			return
		}
		workQueueCLIPath = binary
	})
	if workQueueCLIErr != "" {
		t.Fatalf("nodejstest.WorkQueueCLI: %s", workQueueCLIErr)
	}
	return workQueueCLIPath
}

// EvalCompat gives a JavaScript file the argv layout and working-directory
// require() resolution that inline `node -e` scripts expect.
const EvalCompat = "process.argv.splice(1, 1);\nrequire = require(\"node:module\").createRequire(require(\"node:path\").join(process.cwd(), \"inline.cjs\"));\n"

const scriptFilePerm os.FileMode = 0o600

// Command builds an *exec.Cmd for file with args using t.Context().
func Command(t testing.TB, file string, args ...string) *exec.Cmd {
	t.Helper()
	cmd, err := nodejs.Command(t.Context(), file, args...)
	if err != nil {
		t.Fatalf("nodejstest.Command(%q): %v", file, err)
	}
	return cmd
}

// Program builds an *exec.Cmd for program using t.Context().
func Program(t testing.TB, program nodejs.Program) *exec.Cmd {
	t.Helper()
	cmd, err := program.Command(t.Context())
	if err != nil {
		t.Fatalf("nodejstest.Program(%q): %v", program.File, err)
	}
	return cmd
}

// Fixture returns the absolute path of testdata/nodejs/<name> and verifies it exists.
func Fixture(t testing.TB, name string) string {
	t.Helper()
	rel := filepath.Join("testdata", "nodejs", filepath.FromSlash(name))
	if _, err := os.Stat(rel); err != nil {
		t.Fatalf("nodejstest.Fixture(%q): %v", name, err)
	}
	abs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatalf("nodejstest.Fixture(%q): %v", name, err)
	}
	return abs
}

// Script writes source to a new temporary directory under name and returns its path.
func Script(t testing.TB, name, source string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(source), scriptFilePerm); err != nil {
		t.Fatalf("nodejstest.Script(%q): %v", name, err)
	}
	return path
}

// Inline writes source prefixed with EvalCompat to a temporary file and returns its path.
func Inline(t testing.TB, source string) string {
	t.Helper()
	return Script(t, "inline.cjs", EvalCompat+source)
}
