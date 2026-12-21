//go:build !integration

package cli

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFakeGHWithStderrWarning installs a fake gh on PATH that writes a warning to
// stderr and the given payload to stdout, then exits 0. This mirrors gh printing a
// notice on a successful API call; the payload must not contain single quotes.
func writeFakeGHWithStderrWarning(t *testing.T, payload string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	require.NoError(t, os.Mkdir(bin, 0o700))
	script := "#!/bin/sh\necho 'warning: this flag is deprecated' >&2\nprintf '%s' '" + payload + "'\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700))
	t.Setenv("GH_HOST", "github.com")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestFetchRunEvidenceIgnoresGHStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	const payload = `[[{"number":7,"state":"closed"}]]`
	writeFakeGHWithStderrWarning(t, payload)

	for _, repo := range []string{"", "owner/repo"} {
		t.Run(repo, func(t *testing.T) {
			output, err := fetchRunEvidence(t.Context(), repo, "Checking PR lifecycle...", "commits/abc/pulls?per_page=100")
			require.NoError(t, err)
			assert.Equal(t, payload, string(output), "stderr warnings must not be spliced into the JSON evidence payload")
		})
	}
}

func TestDownloadWorkflowContentIgnoresGHStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	const content = "---\non: push\n---\n# Workflow\n"
	writeFakeGHWithStderrWarning(t, base64.StdEncoding.EncodeToString([]byte(content)))

	got, err := downloadWorkflowContent(t.Context(), "owner/repo", ".github/workflows/example.md", "main", false)
	require.NoError(t, err)
	assert.Equal(t, content, string(got), "stderr warnings must not corrupt the base64 workflow payload")
}
