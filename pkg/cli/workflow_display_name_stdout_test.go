//go:build !integration

package cli

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolveWorkflowDisplayNameIgnoresGHStderrWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses a shell script")
	}
	writeFakeGHWithStderrWarning(t, "Daily report")
	// This path does not exist in the checkout, so the GitHub API fallback runs.
	got := resolveWorkflowDisplayName(t.Context(), ".github/workflows/sergo-missing-fixture.lock.yml", "owner", "repo", "")
	assert.Equal(t, "Daily report", got, "stderr warnings must not be prepended to the workflow display name")
}
