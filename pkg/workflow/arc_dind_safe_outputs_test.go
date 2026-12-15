//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestArcDindSafeOutputsArtifactHandoff(t *testing.T) {
	const exchange = "${RUNNER_TEMP}/gh-aw-safeoutputs-exchange"
	const handoffName = "Collect safe-output patches and bundles for ARC/DinD"
	for _, tc := range []struct {
		name, tool, extension   string
		arc, claimOnly, refused bool
	}{
		{name: "standard", tool: "create-pull-request"},
		{name: "patch", tool: "create-pull-request", extension: "patch", arc: true},
		{name: "bundle", tool: "push-to-pull-request-branch", extension: "bundle", arc: true},
		{name: "claim patch", tool: "create-pull-request", extension: "patch", arc: true, claimOnly: true},
		{name: "claim bundle", tool: "push-to-pull-request-branch", extension: "bundle", arc: true, claimOnly: true},
		{name: "refused first destination", tool: "create-pull-request", extension: "patch", arc: true, refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "workflow.md")
			runner := ""
			if tc.arc {
				runner = "runs-on: arc-scale-set\nrunner:\n  topology: arc-dind\n"
			}
			require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine: copilot\n"+runner+"safe-outputs:\n  "+tc.tool+":\n---\nUpdate the repository.\n"), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(source))
			lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
			require.NoError(t, err)
			compiled := string(lock)
			gateway := extractWorkflowStepByName(t, compiled, "Start MCP Gateway")
			if !tc.arc {
				require.Contains(t, gateway, `"/tmp/gh-aw:/tmp/gh-aw:rw"`)
				require.NotContains(t, gateway, exchange)
				require.NotContains(t, compiled, handoffName)
				return
			}
			require.Contains(t, gateway, `"`+exchange+`:/tmp/gh-aw-safeoutputs-exchange:rw"`)
			require.Contains(t, gateway, `"/tmp/gh-aw:/tmp/gh-aw:rw"`)
			require.Contains(t, gateway, "GH_AW_PR_TRANSPORT_EXCHANGE=1")
			require.Contains(t, gateway, `mkdir -m 700 "`+exchange+`"`)
			require.Contains(t, gateway, `-v '"${RUNNER_TEMP}"'/gh-aw-safeoutputs-exchange:'"${RUNNER_TEMP}"'/gh-aw-safeoutputs-exchange:rw`)
			_, roots, ok := strings.Cut(gateway, `export MCP_GATEWAY_ALLOWED_MOUNT_ROOTS="`)
			require.True(t, ok)
			roots, _, _ = strings.Cut(roots, `"`)
			require.Contains(t, strings.Split(roots, ","), exchange+":rw")

			var workflow struct {
				Jobs map[string]struct {
					Steps []struct {
						Name string `yaml:"name"`
						Run  string `yaml:"run"`
						With struct {
							Path string `yaml:"path"`
						} `yaml:"with"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(lock, &workflow))
			positions, scripts := map[string]int{}, map[string]string{}
			var uploadPaths string
			for i, step := range workflow.Jobs["agent"].Steps {
				positions[step.Name] = i
				scripts[step.Name] = step.Run
				if step.Name == "Upload agent artifacts" {
					uploadPaths = step.With.Path
				}
			}
			require.NotEmpty(t, scripts[handoffName])
			require.Less(t, positions[handoffName], positions["Redact secrets in logs"])
			require.Less(t, positions[handoffName], positions["Ingest agent output"])

			setup, err := filepath.Abs("../../actions/setup")
			require.NoError(t, err)
			sharedTemp := filepath.Join(dir, "shared")
			runnerPrivate := filepath.Join(dir, "private")
			exchangeDir := filepath.Join(sharedTemp, "gh-aw-safeoutputs-exchange")
			require.NoError(t, os.MkdirAll(exchangeDir, 0700))
			require.NoError(t, os.Mkdir(runnerPrivate, 0700))
			actions := filepath.Join(sharedTemp, "gh-aw", "actions")
			require.NoError(t, os.MkdirAll(actions, 0700))
			for _, name := range []string{"safe_copy.sh", "safe_copy_lib.sh"} {
				content, err := os.ReadFile(filepath.Join(setup, "sh", name))
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(actions, name), content, 0600))
			}
			name := "aw-branch." + tc.extension
			if !tc.claimOnly {
				require.NoError(t, os.WriteFile(filepath.Join(exchangeDir, name), []byte("patch or bundle bytes"), 0600))
			}
			claimDir := filepath.Join("claims", strings.Repeat("a", 64))
			require.NoError(t, os.MkdirAll(filepath.Join(exchangeDir, claimDir), 0700))
			require.NoError(t, os.WriteFile(filepath.Join(exchangeDir, claimDir, name), []byte("claim-scoped transport"), 0600))
			require.NoError(t, os.Symlink(name, filepath.Join(exchangeDir, "aw-link."+tc.extension)))
			require.NoError(t, os.WriteFile(filepath.Join(exchangeDir, "unrelated.txt"), nil, 0600))
			logFile := filepath.Join(exchangeDir, "mcp-logs", "safeoutputs", "server.log")
			require.NoError(t, os.MkdirAll(filepath.Dir(logFile), 0700))
			require.NoError(t, os.WriteFile(logFile, []byte("server log"), 0600))
			invalidClaim := filepath.Join("claims", "invalid", name)
			require.NoError(t, os.MkdirAll(filepath.Join(exchangeDir, filepath.Dir(invalidClaim)), 0700))
			require.NoError(t, os.WriteFile(filepath.Join(exchangeDir, invalidClaim), []byte("invalid"), 0600))
			if tc.refused {
				require.NoError(t, os.WriteFile(filepath.Join(exchangeDir, "aw-aaa.patch"), []byte("refused"), 0600))
				require.NoError(t, os.Symlink(filepath.Join(dir, "outside"), filepath.Join(runnerPrivate, "aw-aaa.patch")))
			}
			runStep := func(stepName string) {
				t.Helper()
				require.NotEmpty(t, scripts[stepName])
				run := strings.ReplaceAll(scripts[stepName], "/tmp/gh-aw", runnerPrivate)
				cmd := exec.CommandContext(t.Context(), "bash", "-eu", "-o", "pipefail", "-c", run)
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+sharedTemp)
				output, err := cmd.CombinedOutput()
				if stepName == handoffName && tc.refused {
					require.Error(t, err)
					require.Contains(t, string(output), "symlinked-destination")
					return
				}
				require.NoError(t, err, "%s", output)
			}

			runStep(handoffName)
			require.NoDirExists(t, exchangeDir)
			logContent, err := os.ReadFile(filepath.Join(runnerPrivate, "mcp-logs", "safeoutputs", "server.log"))
			require.NoError(t, err)
			require.Equal(t, "server log", string(logContent))
			require.NoFileExists(t, filepath.Join(dir, "outside"))
			require.NoFileExists(t, filepath.Join(runnerPrivate, invalidClaim))
			require.NoFileExists(t, filepath.Join(runnerPrivate, "unrelated.txt"))
			link := filepath.Join(runnerPrivate, "aw-link."+tc.extension)
			_, err = os.Lstat(link)
			require.ErrorIs(t, err, os.ErrNotExist)
			collector := filepath.Join(setup, "js", "collect_ndjson_output.cjs")
			cmd := nodejstest.Command(t, nodejstest.Fixture(t, "arc_dind_collect_ndjson_output.cjs"), collector, runnerPrivate)
			cmd.Env = append(os.Environ(), "RUNNER_TEMP="+sharedTemp, "GH_AW_SAFE_OUTPUTS=", "GH_AW_WORK_QUEUE_ENABLED=false")
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			require.Equal(t, "true", strings.TrimSpace(string(output)), "has_patch")

			runStep("Consolidate artifacts for ARC/DinD")
			glob := "${{ runner.temp }}/gh-aw/aw-*." + tc.extension
			require.Contains(t, strings.Split(strings.TrimSpace(uploadPaths), "\n"), glob)
			matches, err := filepath.Glob(strings.Replace(glob, "${{ runner.temp }}", sharedTemp, 1))
			require.NoError(t, err)
			if tc.claimOnly {
				require.Empty(t, matches)
			} else {
				require.Equal(t, []string{filepath.Join(sharedTemp, "gh-aw", name)}, matches)
				content, err := os.ReadFile(matches[0])
				require.NoError(t, err)
				require.Equal(t, "patch or bundle bytes", string(content))
			}
			scoped, err := os.ReadFile(filepath.Join(sharedTemp, "gh-aw", claimDir, name))
			require.NoError(t, err)
			require.Equal(t, "claim-scoped transport", string(scoped))
		})
	}
}
