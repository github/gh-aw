package workflow

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

// Helpers that emulate how the GitHub Actions runner executes a step with a
// custom shell, shared by the unit and integration sandboxed run step tests.

// compileSandboxedRunStepsLock compiles a workflow with the given pre-steps YAML
// and returns the agent job steps keyed by name.
func compileSandboxedRunStepsLock(t *testing.T, preSteps string) map[string]map[string]any {
	t.Helper()
	tmpDir := testutil.TempDir(t, "sandboxed-run-runner")
	content := "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: claude\npre-steps:\n" + preSteps + "---\n\n# Sandboxed run steps\n"
	workflowFile := filepath.Join(tmpDir, "runner.md")
	require.NoError(t, os.WriteFile(workflowFile, []byte(content), 0644))
	require.NoError(t, NewCompiler().CompileWorkflow(workflowFile))
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "runner.lock.yml"))
	require.NoError(t, err)

	var lock struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(lockContent, &lock))
	steps := make(map[string]map[string]any)
	for _, step := range lock.Jobs["agent"].Steps {
		if name, ok := step["name"].(string); ok {
			steps[name] = step
		}
	}
	return steps
}

// runnerCustomShellInvocation mirrors actions/runner ScriptHandler for a custom
// shell: split the shell on the first space, write the script to RUNNER_TEMP
// without an extension, apply string.Format with the script path and split the
// resulting argument string with .NET's Unix argument parser.
func runnerCustomShellInvocation(t *testing.T, step map[string]any, runnerTemp string) (string, []string, string) {
	t.Helper()
	shell, ok := step["shell"].(string)
	require.True(t, ok, "step %v has no custom shell", step["name"])
	run, ok := step["run"].(string)
	require.True(t, ok, "step %v has no run script", step["name"])

	command, argFormat, found := strings.Cut(shell, " ")
	require.True(t, found, "custom shell must have arguments: %s", shell)
	require.Contains(t, argFormat, "{0}", "the runner rejects custom shells without {0}")

	guid := make([]byte, 16)
	_, err := rand.Read(guid)
	require.NoError(t, err)
	scriptPath := filepath.Join(runnerTemp, hex.EncodeToString(guid))
	require.NoError(t, os.WriteFile(scriptPath, []byte(run), 0644))

	formatted := strings.ReplaceAll(argFormat, "{0}", strings.ReplaceAll(scriptPath, `"`, `\"`))
	require.NotContains(t, formatted, "{", "string.Format would reject stray braces")
	require.NotContains(t, formatted, "}", "string.Format would reject stray braces")
	return command, parseDotNetUnixArguments(formatted), scriptPath
}

// parseDotNetUnixArguments ports System.Diagnostics.Process.ParseArgumentsIntoList,
// which the runner uses on Linux to turn the argument string into argv.
func parseDotNetUnixArguments(arguments string) []string {
	var results []string
	for i := 0; i < len(arguments); i++ {
		for i < len(arguments) && (arguments[i] == ' ' || arguments[i] == '\t') {
			i++
		}
		if i == len(arguments) {
			break
		}
		var current strings.Builder
		inQuotes := false
		for i < len(arguments) {
			backslashes := 0
			for i < len(arguments) && arguments[i] == '\\' {
				i++
				backslashes++
			}
			if backslashes > 0 {
				if i >= len(arguments) || arguments[i] != '"' {
					current.WriteString(strings.Repeat(`\`, backslashes))
				} else {
					current.WriteString(strings.Repeat(`\`, backslashes/2))
					if backslashes%2 != 0 {
						current.WriteByte('"')
						i++
					}
				}
				continue
			}
			c := arguments[i]
			if c == '"' {
				if inQuotes && i < len(arguments)-1 && arguments[i+1] == '"' {
					current.WriteByte('"')
					i++
				} else {
					inQuotes = !inQuotes
				}
				i++
				continue
			}
			if (c == ' ' || c == '\t') && !inQuotes {
				break
			}
			current.WriteByte(c)
			i++
		}
		results = append(results, current.String())
	}
	return results
}

// withSandboxedRunStepDir returns a copy of a compiled sandboxed run step whose
// fixed sandbox directory is moved to dir, since tests cannot write /tmp.
func withSandboxedRunStepDir(t *testing.T, step map[string]any, dir string) map[string]any {
	t.Helper()
	moved := maps.Clone(step)
	shell, ok := step["shell"].(string)
	require.True(t, ok)
	moved["shell"] = strings.ReplaceAll(shell, sandboxedRunStepDir, dir)
	env, ok := step["env"].(map[string]any)
	require.True(t, ok)
	movedEnv := make(map[string]any, len(env))
	for name, value := range env {
		if text, ok := value.(string); ok {
			value = strings.ReplaceAll(text, sandboxedRunStepDir, dir)
		}
		movedEnv[name] = value
	}
	moved["env"] = movedEnv
	return moved
}

// sandboxedRunResult is the outcome of running a step like the runner.
type sandboxedRunResult struct {
	Output     string
	ConfigJSON string
	ScriptPath string
	Err        error
}

// runSandboxedStepLikeRunner executes a compiled sandboxed run step the way the
// runner would: the step env is applied, binDir (holding `awf`) leads PATH and
// the sandbox directory is moved to sandboxDir.
func runSandboxedStepLikeRunner(t *testing.T, step map[string]any, binDir, runnerTemp, sandboxDir string, env []string) sandboxedRunResult {
	t.Helper()
	step = withSandboxedRunStepDir(t, step, sandboxDir)
	command, argv, scriptPath := runnerCustomShellInvocation(t, step, runnerTemp)
	require.Equal(t, "bash", command)
	cmd := exec.Command(command, argv...)
	cmd.Env = append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	for name, value := range step["env"].(map[string]any) {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", name, value))
	}
	out, err := cmd.CombinedOutput()
	configJSON, readErr := os.ReadFile(filepath.Join(sandboxDir, "config.json"))
	require.NoError(t, readErr, "the custom shell must write the AWF config file: %s", out)
	return sandboxedRunResult{Output: string(out), ConfigJSON: string(configJSON), ScriptPath: scriptPath, Err: err}
}
