// Package nodejstest provides test helpers for running JavaScript files via pkg/nodejs.
package nodejstest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
)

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
