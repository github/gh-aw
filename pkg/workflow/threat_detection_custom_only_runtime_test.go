//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

// Execute the compiled custom-only conclusion with real verdict files and a
// minimal Actions core shim. No detector or provider is involved.
func TestCustomOnlyDetectionVerdictRuntime(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is required")
	}
	root := t.TempDir()
	host := filepath.Join(root, "gh-aw")
	actions := filepath.Join(host, "actions")
	require.NoError(t, os.MkdirAll(actions, 0700))
	for _, glob := range []string{"*.cjs", "*.json"} {
		files, err := filepath.Glob(filepath.Join("../../actions/setup/js", glob))
		require.NoError(t, err)
		for _, file := range files {
			content, err := os.ReadFile(file)
			require.NoError(t, err)
			writeConclusionInput(t, filepath.Join(actions, filepath.Base(file)), strings.ReplaceAll(string(content), "/tmp/gh-aw", host))
		}
	}
	verdictDir := filepath.Join(host, "threat-detection")
	require.NoError(t, os.MkdirAll(verdictDir, 0700))
	for _, flag := range []string{"", "true", "false"} {
		for _, policy := range []string{"true", "false"} {
			t.Run("flag="+flag+"/warn="+policy, func(t *testing.T) {
				source := "---\non: push\nengine: copilot\nsafe-outputs:\n  noop:\n  threat-detection:\n    engine: false\n    continue-on-error: " + policy + "\n    steps:\n      - run: echo custom-scanner\n"
				if flag != "" {
					source += "features:\n  gh-aw-detection: " + flag + "\n"
				}
				lock := compileWorkflowAndReadLock(t, source+"---\nInspect the repository.\n")
				detection := extractJobSection(lock, "detection")
				require.NotContains(t, detection, "validate_threat_detection_results.cjs")
				require.NotContains(t, detection, "stage_threat_detection_runtime.cjs")
				require.NotContains(t, detection, "Upload threat detection artifact")
				require.NotContains(t, detection, "Upload threat detection log")
				var compiled struct {
					Jobs map[string]struct {
						Steps []struct {
							ID   string
							With map[string]string
							Env  map[string]string
						}
					}
				}
				require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
				var script, configuredPolicy string
				for _, step := range compiled.Jobs["detection"].Steps {
					if step.ID == "detection_conclusion" {
						script = step.With["script"]
						configuredPolicy = step.Env["GH_AW_DETECTION_CONTINUE_ON_ERROR"]
					}
				}
				require.NotEmpty(t, script)
				require.Contains(t, script, "try {\n  const path = require('path');\n  const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');")
				require.NotContains(t, script, "\nconst path = require('path');")
				require.Equal(t, policy, configuredPolicy)
				shim := `const fs = require("node:fs");
const record = (file, key, value) => fs.appendFileSync(file, key + "=" + value + "\n");
const core = {
  info: console.log, warning: console.log, error: console.error, debug() {},
  setOutput: (key, value) => record(process.env.GITHUB_OUTPUT, key, value),
  exportVariable: (key, value) => record(process.env.GITHUB_ENV, key, value),
  setFailed: message => { console.error(message); process.exitCode = 1; }
};
const github = {hook: {before() {}}, rest: {}}, context = {}, exec = {}, io = {}, getOctokit = () => github;
(async () => {
` + strings.ReplaceAll(script, "/tmp/gh-aw", host) + "\n})().catch(error => { console.error(error); process.exitCode = 1; });\n"
				entry := filepath.Join(t.TempDir(), "conclude.cjs")
				writeConclusionInput(t, entry, shim)
				for _, input := range []string{"detection_result.json", "detection.log"} {
					for _, scenario := range []string{"clean", "finding", "malformed", "missing", "skipped"} {
						t.Run(input+"/"+scenario, func(t *testing.T) {
							for _, file := range []string{"detection_result.json", "detection.log"} {
								err := os.Remove(filepath.Join(verdictDir, file))
								require.True(t, err == nil || os.IsNotExist(err))
							}
							verdict := cleanDetectionVerdict
							switch scenario {
							case "finding":
								verdict = strings.Replace(verdict, `"secret_leak":false`, `"secret_leak":true`, 1)
							case "malformed":
								verdict = "{"
							}
							if input == "detection.log" {
								verdict = "THREAT_DETECTION_RESULT:" + verdict
							}
							if scenario != "missing" {
								writeConclusionInput(t, filepath.Join(verdictDir, input), verdict)
							}
							run := "true"
							want, exit := "success", 0
							if scenario == "skipped" {
								run, want = "false", "skipped"
							} else if scenario != "clean" {
								want = "warning"
								if policy == "false" {
									want, exit = "failure", 1
								}
							}
							got := runConclusion(t, "node", []string{entry}, "GH_AW_DETECTION_CONTINUE_ON_ERROR="+configuredPolicy, "DETECTION_AGENTIC_EXECUTION_OUTCOME=", "RUN_DETECTION="+run, "RUNNER_TEMP="+root, "GITHUB_WORKSPACE="+root)
							require.Equal(t, exit, got.exit, got.log)
							require.Equal(t, want, got.outputs["conclusion"], got.log)
							if scenario == "finding" {
								require.Equal(t, "secret_leak", got.outputs["threat_kinds"], got.log)
							}
							require.NoFileExists(t, filepath.Join(verdictDir, "detection_result_full.json"))
						})
					}
				}
			})
		}
	}
}
