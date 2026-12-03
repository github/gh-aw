//go:build !integration

package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDotNetUnixArguments(t *testing.T) {
	assert.Equal(t,
		[]string{"--mount", "/t/a:/t/a:ro", "--", `cd "$GITHUB_WORKSPACE" && exec bash -e /t/a`},
		parseDotNetUnixArguments(`--mount /t/a:/t/a:ro  -- "cd \"$GITHUB_WORKSPACE\" && exec bash -e /t/a"`))
	assert.Equal(t, []string{`a\b`, `c"d`, `e\"f`, "g h"}, parseDotNetUnixArguments(`a\b c\"d e\\\"f "g h"`))
}

// findWorkingPython returns the first python or python3 on PATH that runs;
// stub interpreters (such as the macOS xcrun shim) are skipped.
func findWorkingPython() string {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		for _, name := range []string{"python", "python3"} {
			candidate := filepath.Join(dir, name)
			if exec.Command(candidate, "-c", "pass").Run() == nil {
				return candidate
			}
		}
	}
	return ""
}

func TestSandboxedRunStepsRunnerEmulation(t *testing.T) {
	dataDir := testutil.TempDir(t, "sandboxed-run-data")
	dataFile := filepath.Join(dataDir, "data.txt")
	require.NoError(t, os.WriteFile(dataFile, []byte("data"), 0644))

	steps := compileSandboxedRunStepsLock(t, fmt.Sprintf(`  - name: Default shell
    run: |
      echo "hello $GREETING_NAME"
      printf '%%s\n' 'quotes "double" {braces} back\slash $dollar'
      pwd
    network:
      allowed: []
  - name: Working directory
    working-directory: packages/app
    run: pwd
    network:
      allowed: [node]
  - name: Fails fast
    run: |
      false
      echo unreachable
    network:
      allowed: []
  - name: Pipefail
    shell: bash
    run: false | true
    network:
      allowed: []
  - name: Exit code
    run: exit 3
    network:
      allowed: []
  - name: POSIX shell
    shell: sh
    run: echo "sh ok"
    sandbox:
      memory: 2g
  - name: Python
    shell: python
    run: print("python ok")
    network:
      allowed: []
  - name: Extra mount
    run: echo mounted
    sandbox:
      mounts:
        - %s:/opt/data/data.txt:ro
`, dataFile))

	// A fake awf checks the invocation, then runs the command argument with
	// bash -c, as AWF does inside its sandbox.
	binDir := testutil.TempDir(t, "sandboxed-run-bin")
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "awf"), []byte(`#!/bin/sh
[ "$1" = "--config" ] && [ -f "$2" ] && [ "$3" = "--" ] && [ $# -eq 4 ] || { echo "fake awf: unexpected arguments: $*" >&2; exit 90; }
exec /bin/bash -c "$4"
`), 0755))
	if python := findWorkingPython(); python != "" {
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "python"), []byte("#!/bin/sh\nexec \""+python+"\" \"$@\"\n"), 0755))
	}
	workspace := testutil.TempDir(t, "sandboxed-run-workspace")
	require.NoError(t, os.MkdirAll(filepath.Join(workspace, "packages", "app"), 0755))
	runnerTemp := testutil.TempDir(t, "sandboxed-run-runner-temp")
	sandboxDir := filepath.Join(testutil.TempDir(t, "sandboxed-run-dir"), "sandboxed-run")
	env := []string{"GITHUB_WORKSPACE=" + workspace, "GREETING_NAME=sandbox"}

	run := func(t *testing.T, name string) (string, AWFConfigFile, error) {
		t.Helper()
		step, ok := steps[name]
		require.True(t, ok, "missing compiled step %q", name)
		result := runSandboxedStepLikeRunner(t, step, binDir, runnerTemp, sandboxDir, env)
		require.NoError(t, validateAWFConfigJSON(result.ConfigJSON))
		var config AWFConfigFile
		require.NoError(t, json.Unmarshal([]byte(result.ConfigJSON), &config))
		require.NotNil(t, config.Container)
		assert.Contains(t, config.Container.Mounts, sandboxDir+":"+sandboxDir+":ro", "the script directory must be mounted into the sandbox")
		for _, mount := range config.Container.Mounts {
			_, err := os.Stat(strings.Split(mount, ":")[0])
			require.NoError(t, err, "AWF aborts when a mount host path does not exist")
		}
		script, err := os.ReadFile(filepath.Join(sandboxDir, "step"))
		require.NoError(t, err)
		assert.Equal(t, step["run"], string(script), "the runner script must be copied verbatim")
		return result.Output, config, result.Err
	}
	exitCode := func(err error) int {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return 0
	}

	t.Run("default shell passes env and script verbatim", func(t *testing.T) {
		out, config, err := run(t, "Default shell")
		require.NoError(t, err, out)
		assert.Equal(t, "hello sandbox\nquotes \"double\" {braces} back\\slash $dollar\n"+workspace+"\n", out)
		assert.Equal(t, []string{}, config.Network.AllowDomains)
	})
	t.Run("working directory", func(t *testing.T) {
		out, config, err := run(t, "Working directory")
		require.NoError(t, err, out)
		assert.Equal(t, filepath.Join(workspace, "packages", "app")+"\n", out)
		assert.Contains(t, config.Network.AllowDomains, "registry.npmjs.org")
	})
	t.Run("bash -e stops on first failure", func(t *testing.T) {
		out, _, err := run(t, "Fails fast")
		require.Error(t, err)
		assert.NotContains(t, out, "unreachable")
	})
	t.Run("bash shell uses pipefail", func(t *testing.T) {
		_, _, err := run(t, "Pipefail")
		require.Error(t, err)
	})
	t.Run("exit code propagates", func(t *testing.T) {
		_, _, err := run(t, "Exit code")
		assert.Equal(t, 3, exitCode(err))
	})
	t.Run("sh shell", func(t *testing.T) {
		out, config, err := run(t, "POSIX shell")
		require.NoError(t, err, out)
		assert.Equal(t, "sh ok\n", out)
		assert.Equal(t, "2g", config.Container.MemoryLimit)
	})
	t.Run("python shell", func(t *testing.T) {
		if _, err := os.Lstat(filepath.Join(binDir, "python")); err != nil {
			t.Skip("no working python interpreter is installed")
		}
		out, _, err := run(t, "Python")
		require.NoError(t, err, out)
		assert.Equal(t, "python ok\n", out)
	})
	t.Run("user mount", func(t *testing.T) {
		out, config, err := run(t, "Extra mount")
		require.NoError(t, err, out)
		assert.Contains(t, config.Container.Mounts, dataFile+":/opt/data/data.txt:ro")
	})
}
