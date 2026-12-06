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

func TestSandboxedRunStepBlocksHostStartupHooks(t *testing.T) {
	step, _, err := expandSingleSandboxedRunStep(t, "- run: echo ok\n  network: {}\n")
	require.NoError(t, err)
	runnerTemp := testutil.TempDir(t, "sandboxed-run-startup")
	privateAWFDir := filepath.Join(runnerTemp, "gh-aw-sandboxed-run-awf", "bin")
	require.NoError(t, os.MkdirAll(privateAWFDir, 0700))
	record := filepath.Join(runnerTemp, "host-env")
	require.NoError(t, os.WriteFile(filepath.Join(privateAWFDir, "awf"), []byte("#!/bin/sh\nenv > \"$RUNNER_TEMP/host-env\"\n"), 0755))
	marker := filepath.Join(runnerTemp, "hook-ran")
	hook := filepath.Join(runnerTemp, "hook")
	require.NoError(t, os.WriteFile(hook, []byte("touch \""+marker+"\"\n"), 0600))

	baseline := exec.Command("/bin/bash", "-c", "true")
	baseline.Env = append(os.Environ(), "BASH_ENV="+hook)
	require.NoError(t, baseline.Run())
	require.FileExists(t, marker, "the inherited BASH_ENV must be a working startup hook")
	require.NoError(t, os.Remove(marker))

	result := runSandboxedStepLikeRunner(t, step, runnerTemp, runnerTemp, []string{
		"BASH_ENV=" + hook,
		"SHELLOPTS=xtrace",
		"LD_PRELOAD=/nonexistent/gh-aw-test-preload.so",
		"LD_AUDIT=/nonexistent/gh-aw-test-audit.so",
		"LD_LIBRARY_PATH=/nonexistent/gh-aw-test-libraries",
	})
	require.NoError(t, result.Err, result.Output)
	assert.Empty(t, result.Output)
	assert.NoFileExists(t, marker, "BASH_ENV must not execute before the launcher")
	assert.NotContains(t, result.Output, "gh-aw-test-preload.so")
	assert.NotContains(t, result.Output, "gh-aw-test-audit.so")
	hostEnv, err := os.ReadFile(record)
	require.NoError(t, err, "AWF must run")
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		assert.NotContains(t, string(hostEnv), name+"=")
	}
}

func TestSandboxedRunStepsRunnerEmulation(t *testing.T) {
	steps := compileSandboxedRunStepsLock(t, `  - name: Default shell
    env:
      GREETING_NAME: sandbox
      MULTILINE: "first = line\n second line "
      EMPTY: ""
    run: |
      test -z "$AMBIENT_SECRET"
      test -z "$ACTIONS_RUNTIME_TOKEN"
      test -z "$OPENAI_API_TARGET"
      test -z "$OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
      echo "hello $GREETING_NAME"
      printf '[%s][%s]\n' "$MULTILINE" "$EMPTY"
      printf '%s\n' 'quotes "double" {braces} back\slash $dollar'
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
`)

	// A fake awf records its invocation, then runs the command argument with
	// bash -c, as AWF does inside its sandbox, with the script mount applied.
	runnerTemp := testutil.TempDir(t, "sandboxed-run-runner-temp")
	binDir := filepath.Join(runnerTemp, "test-bin")
	require.NoError(t, os.Mkdir(binDir, 0700))
	privateAWFDir := filepath.Join(runnerTemp, "gh-aw-sandboxed-run-awf", "bin")
	require.NoError(t, os.MkdirAll(privateAWFDir, 0700))
	record := filepath.Join(privateAWFDir, "record")
	require.NoError(t, os.Mkdir(record, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(privateAWFDir, "awf"), []byte(`#!/bin/bash
fail() { echo "fake awf: $*" >&2; exit 90; }
FAKE_AWF_RECORD="${0%/*}/record"
env > "$FAKE_AWF_RECORD/host-env" || fail "could not record host environment"
config= home= mounts=() separator=
while [ $# -gt 0 ] && [ -z "$separator" ]; do
  case "$1" in
    --config) config=$2; shift 2 ;;
    --home) home=$2; shift 2 ;;
    --mount) mounts+=("$2"); shift 2 ;;
    --) separator=1; shift ;;
    *) fail "unexpected argument: $1" ;;
  esac
done
[ -n "$separator" ] && [ $# -eq 1 ] && [ -f "$config" ] && [ -d "$home" ] || fail "unexpected arguments"
[ "$(ls -A "$home")" = "" ] || fail "home is not empty"
[ -d "$DOCKER_CONFIG" ] && [ "$(ls -A "$DOCKER_CONFIG")" = "" ] || fail "Docker config is not private and empty"
cp "$config" "$FAKE_AWF_RECORD/config.json" || fail "could not record config"
printf '%s\n' "${mounts[@]}" > "$FAKE_AWF_RECORD/mounts"
ls -ld "$home" | cut -c1-10 > "$FAKE_AWF_RECORD/home-mode"
ls -ld "$DOCKER_CONFIG" | cut -c1-10 > "$FAKE_AWF_RECORD/docker-mode"
printf '%s\n' "$DOCKER_CONFIG" > "$FAKE_AWF_RECORD/docker-path"
command=$1
for mount in "${mounts[@]}"; do
  source=${mount%%:*}
  [ -e "$source" ] || fail "mount host path does not exist: $source"
  rest=${mount#*:}
  target=${rest%%:*}
  if [ "$target" = /tmp/gh-aw-sandboxed-run ]; then
    ls -l "$source/step" | cut -c1-10 > "$FAKE_AWF_RECORD/step-mode"
    ls -l "$source/env" | cut -c1-10 > "$FAKE_AWF_RECORD/env-mode"
    cp "$source/step" "$FAKE_AWF_RECORD/step"
    command=${command//$target/$source}
  fi
done
exec /usr/bin/env -i "HOME=$home" "PATH=$RUNNER_TEMP/test-bin:$PATH" "TMPDIR=$TMPDIR" /bin/bash -c "$command"
`), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "awf"), []byte("#!/bin/sh\necho 'untrusted AWF found on PATH' >&2\nexit 91\n"), 0755))
	if python := findWorkingPython(); python != "" {
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "python"), []byte("#!/bin/sh\nexec \""+python+"\" \"$@\"\n"), 0755))
	}
	workspace := testutil.TempDir(t, "sandboxed-run-workspace")
	require.NoError(t, os.MkdirAll(filepath.Join(workspace, "packages", "app"), 0755))
	hostHome := testutil.TempDir(t, "sandboxed-run-host-home")
	require.NoError(t, os.Mkdir(filepath.Join(hostHome, ".docker"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(hostHome, ".docker", "config.json"), []byte(`{"credsStore":"host"}`), 0600))
	hostDockerConfig := testutil.TempDir(t, "sandboxed-run-host-docker")
	require.NoError(t, os.WriteFile(filepath.Join(hostDockerConfig, "config.json"), []byte(`{"credsStore":"host"}`), 0600))
	hook := filepath.Join(hostHome, "bash-env")
	marker := filepath.Join(hostHome, "hook-ran")
	require.NoError(t, os.WriteFile(hook, []byte("touch \""+marker+"\"\n"), 0600))
	env := []string{
		"GITHUB_WORKSPACE=" + workspace,
		"AMBIENT_SECRET=not forwarded",
		"ACTIONS_RUNTIME_TOKEN=not forwarded",
		"HOME=" + hostHome,
		"DOCKER_CONFIG=" + hostDockerConfig,
		"BASH_ENV=" + hook,
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=https://otlp.example.test:4317",
		"OTEL_EXPORTER_OTLP_TRACES_HEADERS=traces-secret",
		"OTEL_EXPORTER_OTLP_METRICS_HEADERS=metrics-secret",
		"OTEL_EXPORTER_OTLP_LOGS_HEADERS=logs-secret",
		"COPILOT_PROVIDER_BASE_URL=https://copilot.example.test",
		"OPENAI_BASE_URL_ENV=https://openai.example.test",
		"OPENAI_API_TARGET=https://api.example.test",
		"GITHUB_SERVER_URL=https://tenant.ghe.com",
	}

	type recorded struct {
		Config AWFConfigFile
		Mounts []string
	}
	run := func(t *testing.T, name string) (string, recorded, error) {
		t.Helper()
		step, ok := steps[name]
		require.True(t, ok, "missing compiled step %q", name)
		result := runSandboxedStepLikeRunner(t, step, binDir, runnerTemp, env)
		readRecord := func(file string) string {
			data, err := os.ReadFile(filepath.Join(record, file))
			require.NoError(t, err, "fake awf did not record %s: %s", file, result.Output)
			return string(data)
		}
		configJSON := readRecord("config.json")
		hostEnv := readRecord("host-env")
		assert.NotContains(t, hostEnv, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=")
		for _, name := range []string{"OTEL_EXPORTER_OTLP_TRACES_HEADERS", "OTEL_EXPORTER_OTLP_METRICS_HEADERS", "OTEL_EXPORTER_OTLP_LOGS_HEADERS", "COPILOT_PROVIDER_BASE_URL", "OPENAI_BASE_URL_ENV", "AMBIENT_SECRET", "ACTIONS_RUNTIME_TOKEN", "GREETING_NAME", "MULTILINE"} {
			assert.NotContains(t, hostEnv, name+"=")
		}
		assert.NotContains(t, hostEnv, "OPENAI_API_TARGET=")
		assert.NotContains(t, hostEnv, "GITHUB_SERVER_URL=")
		assert.Contains(t, hostEnv, "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n")
		require.NoError(t, validateAWFConfigJSON(configJSON))
		var rec recorded
		require.NoError(t, json.Unmarshal([]byte(configJSON), &rec.Config))
		assert.False(t, rec.Config.Environment.EnvAll)
		assert.Empty(t, rec.Config.Environment.ExcludeEnv)
		require.NotNil(t, rec.Config.Container)
		assert.Empty(t, rec.Config.Container.Mounts, "mounts are passed with --mount, which replaces config mounts")
		rec.Mounts = strings.Fields(readRecord("mounts"))
		require.NotEmpty(t, rec.Mounts)
		assert.True(t, strings.HasPrefix(rec.Mounts[0], filepath.Join(runnerTemp, "gh-aw-sandboxed-run.")), "the script must be staged under RUNNER_TEMP: %s", rec.Mounts[0])
		assert.True(t, strings.HasSuffix(rec.Mounts[0], "/input:"+sandboxedRunStepContainerDir+":ro"), "step inputs must be mounted read-only: %s", rec.Mounts[0])
		assert.Equal(t, "drwx------\n", readRecord("home-mode"), "AWF rejects a --home writable by others")
		assert.Equal(t, "drwx------\n", readRecord("docker-mode"))
		assert.True(t, strings.HasPrefix(readRecord("docker-path"), filepath.Join(runnerTemp, "gh-aw-sandboxed-run.")))
		assert.NoFileExists(t, marker, "BASH_ENV must not execute before or during launcher execution")
		assert.Equal(t, "-rw-------\n", readRecord("step-mode"), "the staged script must be private")
		assert.Equal(t, "-rw-------\n", readRecord("env-mode"), "the staged environment must be private")
		assert.Equal(t, step["run"], readRecord("step"), "the runner script must be copied verbatim")
		return result.Output, rec, result.Err
	}
	exitCode := func(err error) int {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return 0
	}

	t.Run("default shell passes env and script verbatim", func(t *testing.T) {
		out, rec, err := run(t, "Default shell")
		require.NoError(t, err, out)
		assert.Equal(t, "hello sandbox\n[first = line\n second line ][]\nquotes \"double\" {braces} back\\slash $dollar\n"+workspace+"\n", out)
		assert.Equal(t, []string{}, rec.Config.Network.AllowDomains)
		assert.Len(t, rec.Mounts, 1)
	})
	t.Run("working directory", func(t *testing.T) {
		assert.NotContains(t, steps["Working directory"], "working-directory")
		out, rec, err := run(t, "Working directory")
		require.NoError(t, err, out)
		assert.Equal(t, filepath.Join(workspace, "packages", "app")+"\n", out)
		assert.Contains(t, rec.Config.Network.AllowDomains, "registry.npmjs.org")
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
		out, rec, err := run(t, "POSIX shell")
		require.NoError(t, err, out)
		assert.Equal(t, "sh ok\n", out)
		assert.Equal(t, "2g", rec.Config.Container.MemoryLimit)
	})
	t.Run("python shell", func(t *testing.T) {
		if _, err := os.Lstat(filepath.Join(binDir, "python")); err != nil {
			t.Skip("no working python interpreter is installed")
		}
		out, _, err := run(t, "Python")
		require.NoError(t, err, out)
		assert.Equal(t, "python ok\n", out)
	})
	t.Run("fails closed when the staging directory cannot be created", func(t *testing.T) {
		require.NoError(t, os.RemoveAll(record))
		require.NoError(t, os.Mkdir(record, 0700))

		step := steps["Default shell"]
		command, argv, _ := runnerCustomShellInvocation(t, step, runnerTemp)
		// Keep the fake executable reachable even when RUNNER_TEMP is missing.
		awfRef := `"` + sandboxedRunStepAWFPath + `"`
		require.Contains(t, argv[1], awfRef)
		argv[1] = strings.Replace(argv[1], awfRef, shellEscapeArg(filepath.Join(privateAWFDir, "awf")), 1)
		runWithTemp := func(temp string) ([]byte, error) {
			cmd := exec.Command(command, argv...)
			cmd.Env = append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"RUNNER_TEMP="+temp)
			cmd.Env = append(cmd.Env, env...)
			for name, value := range step["env"].(map[string]any) {
				cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", name, value))
			}
			return cmd.CombinedOutput()
		}

		out, err := runWithTemp(runnerTemp)
		require.NoError(t, err, string(out))
		configRecord := filepath.Join(record, "config.json")
		hostEnvRecord := filepath.Join(record, "host-env")
		require.NoError(t, os.Remove(configRecord))
		require.NoError(t, os.Remove(hostEnvRecord))

		out, err = runWithTemp(filepath.Join(runnerTemp, "missing"))
		require.Error(t, err, string(out))
		assert.Contains(t, string(out), "mktemp:")
		assert.NoFileExists(t, configRecord, "awf must not run without a private staging directory")
		assert.NoFileExists(t, hostEnvRecord, "awf must not run without a private staging directory")
	})
}
