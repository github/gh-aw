//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFakeGHForReleases installs a gh stub on PATH that writes stderrText to
// stderr and stdoutText to stdout, then exits with exitCode.
func writeFakeGHForReleases(t *testing.T, stdoutText, stderrText string, exitCode string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"printf '%s' '" + stderrText + "' >&2\n" +
		"printf '%s' '" + stdoutText + "'\n" +
		"exit " + exitCode + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), constants.FilePermExecutable), "should write gh stub")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestDefaultActionUpdateDeps_RunGHReleasesAPIIgnoresStderr(t *testing.T) {
	writeFakeGHForReleases(t, "v1.2.0\nv1.1.0\n", "A new release of gh is available: 2.0 -> 3.0\n", "0")

	deps := defaultActionUpdateDeps()
	output, err := deps.runGHReleasesAPI(t.Context(), "actions/cache")
	require.NoError(t, err, "gh stub should succeed")

	assert.Equal(t, "v1.2.0\nv1.1.0", strings.TrimSpace(string(output)),
		"release tag list should contain only stdout, not stderr notices")
}

func TestDefaultActionUpdateDeps_RunGHReleasesAPIErrorIncludesStderr(t *testing.T) {
	writeFakeGHForReleases(t, "", "HTTP 401: Bad credentials\n", "1")

	deps := defaultActionUpdateDeps()
	_, err := deps.runGHReleasesAPI(t.Context(), "actions/cache")
	require.Error(t, err, "gh stub should fail")

	assert.Contains(t, err.Error(), "Bad credentials",
		"error should be enriched with stderr so auth failures remain classifiable")
}
