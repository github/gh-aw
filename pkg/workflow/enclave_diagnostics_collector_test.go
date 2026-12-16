//go:build integration

package workflow

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

// Network-backed acceptance runs the unchanged released collector, not a local
// copy of its validator. Its exported fixture options keep all I/O unprivileged.
func TestEnclaveDiagnosticsReleasedCollector(t *testing.T) {
	if os.Getenv("GH_AW_TEST_RELEASED_COLLECTOR") != "1" {
		t.Skip("set GH_AW_TEST_RELEASED_COLLECTOR=1 to fetch and verify the immutable released collector")
	}
	_, err := nodejs.Executable()
	require.NoError(t, err)
	client := &http.Client{Timeout: 30 * time.Second}
	response, err := client.Get("https://raw.githubusercontent.com/github/gh-aw-firewall/3929c9a15c0f239b772affcaae6e55fec92f41c2/scripts/ci/collect-enclave-smoke-debug.cjs")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	source, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	require.NoError(t, err)
	require.LessOrEqual(t, len(source), 1024*1024)
	require.Equal(t, "7722affc5c076d79692d4268a543ef267281424ad4b374eb8f80c24cbec08cae", fmt.Sprintf("%x", sha256.Sum256(source)))
	dir := testutil.TempDir(t, "released-collector")
	collector := filepath.Join(dir, "collector.cjs")
	require.NoError(t, os.WriteFile(collector, source, 0600))
	command := nodejstest.Command(t, nodejstest.Fixture(t, "enclave_diagnostics_collector_enclave_diagnostics_released_collector.cjs"), collector, dir)

	command.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C"}
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
}
