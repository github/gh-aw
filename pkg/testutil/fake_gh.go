package testutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
)

// FakeGHBin writes a shell script to a temp dir, prepends the dir to PATH, and restores PATH after the test.
func FakeGHBin(t *testing.T, searchPath, script string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), constants.FilePermExecutable); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+searchPath)
}
