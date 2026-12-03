//go:build integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSandboxedRunStepsRealAWF runs compiled sandboxed run steps through a real
// AWF binary, the way the GitHub Actions runner invokes a custom shell.
// GH_AW_TEST_AWF overrides the awf binary found on PATH.
func TestSandboxedRunStepsRealAWF(t *testing.T) {
	awfPath := os.Getenv("GH_AW_TEST_AWF")
	if awfPath == "" {
		var err error
		if awfPath, err = exec.LookPath("awf"); err != nil {
			t.Skip("awf is not installed; set GH_AW_TEST_AWF to an AWF binary")
		}
	}

	mountDir := testutil.TempDir(t, "sandboxed-run-mount")
	steps := compileSandboxedRunStepsLock(t, `  - name: Echo
    working-directory: sub
    run: |
      echo "hello $GREETING_NAME"
      pwd
    network:
      allowed: []
  - name: All options
    run: echo options
    network:
      allowed: [node, github]
      blocked: [blocked.example.com]
    sandbox:
      memory: 2g
      mounts: [`+mountDir+`:/opt/data:ro]
  - name: Denied egress
    run: curl -sS --max-time 20 https://example.com
    network:
      allowed: []
  - name: Home isolation
    run: |
      test "$HOME" != "$GH_AW_TEST_REAL_HOME"
      for dir in .cache .local .cargo .npm .config; do test ! -e "$GH_AW_TEST_REAL_HOME/$dir"; done
    network:
      allowed: []
  - name: Allowed egress
    run: curl -sS --max-time 30 -o /dev/null -w '%{http_code}' https://api.github.com/zen
    network:
      allowed: [github]
`)

	workspace := os.Getenv("GITHUB_WORKSPACE")
	if workspace == "" {
		workspace = testutil.TempDir(t, "sandboxed-run-workspace")
	}
	require.NoError(t, os.MkdirAll(filepath.Join(workspace, "sub"), 0755))
	runnerTemp := os.Getenv("RUNNER_TEMP")
	if runnerTemp == "" {
		runnerTemp = testutil.TempDir(t, "sandboxed-run-runner-temp")
	}
	env := []string{"GITHUB_WORKSPACE=" + workspace, "GREETING_NAME=sandbox"}
	// The compiled shell resolves `awf` on PATH.
	binDir := testutil.TempDir(t, "sandboxed-run-bin")
	require.NoError(t, os.Symlink(awfPath, filepath.Join(binDir, "awf")))
	run := func(t *testing.T, name string, env []string) (string, error) {
		t.Helper()
		result := runSandboxedStepLikeRunner(t, steps[name], binDir, runnerTemp, env)
		return result.Output, result.Err
	}

	t.Run("generated options pass AWF validation", func(t *testing.T) {
		// A host loopback proxy would be rejected by AWF's upstream proxy detection.
		proxyFree := append(slices.Clone(env), "HTTPS_PROXY=", "HTTP_PROXY=", "https_proxy=", "http_proxy=", "ALL_PROXY=", "all_proxy=")
		out, _ := run(t, "All options", proxyFree)
		assert.NotContains(t, out, "AWF_EARLY_STARTUP_FAILURE")
		assert.Contains(t, out, "Blocked domains: blocked.example.com")
	})

	if runtime.GOOS != "linux" {
		t.Skip("running AWF sandboxes requires Linux")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker daemon is not available")
	}

	t.Run("runs script in workspace with environment", func(t *testing.T) {
		out, err := run(t, "Echo", env)
		require.NoError(t, err, out)
		assert.Contains(t, out, "hello sandbox")
		assert.Contains(t, out, filepath.Join(workspace, "sub"))
	})
	t.Run("deny-all network blocks egress", func(t *testing.T) {
		out, err := run(t, "Denied egress", env)
		require.Error(t, err, out)
	})
	t.Run("runner home is not visible", func(t *testing.T) {
		realHome, err := os.UserHomeDir()
		require.NoError(t, err)
		out, err := run(t, "Home isolation", append(slices.Clone(env), "GH_AW_TEST_REAL_HOME="+realHome))
		require.NoError(t, err, out)
	})
	t.Run("allowed domain is reachable", func(t *testing.T) {
		out, err := run(t, "Allowed egress", env)
		require.NoError(t, err, out)
		assert.Contains(t, out, "200")
	})
}
