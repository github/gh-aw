//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestCompileWorkflow_ArcDindStagesCopilotCLIOnlyForCopilot(t *testing.T) {
	const copilotStagingStepName = "Copy Copilot CLI to daemon-visible path"

	for _, tc := range []struct {
		engine    string
		wantStage bool
	}{
		{engine: "claude"},
		{engine: "gemini"},
		{engine: "pi"},
		{engine: "copilot", wantStage: true},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			workflow := fmt.Sprintf(`---
on: workflow_dispatch
engine: %s
runner:
  topology: arc-dind
network:
  allowed:
    - defaults
---

# Test
`, tc.engine)
			testFile := filepath.Join(testutil.TempDir(t, tc.engine+"-arc-dind-test"), "test-workflow.md")
			if err := os.WriteFile(testFile, []byte(workflow), 0644); err != nil {
				t.Fatal(err)
			}

			if err := NewCompiler().CompileWorkflow(testFile); err != nil {
				t.Fatalf("compile %s workflow: %v", tc.engine, err)
			}

			lockFile := stringutil.MarkdownToLockFile(testFile)
			lockContent, err := os.ReadFile(lockFile)
			if err != nil {
				t.Fatalf("read lock file: %v", err)
			}
			if got := strings.Contains(string(lockContent), copilotStagingStepName); got != tc.wantStage {
				t.Fatalf("Copilot CLI staging = %v, want %v", got, tc.wantStage)
			}
		})
	}

	t.Run("behavior-defined", func(t *testing.T) {
		engine, err := NewBehaviorDefinedEngine(&EngineDefinition{
			ID:          "custom",
			DisplayName: "Custom",
			Behaviors: &EngineBehaviorDefinition{
				Installation: &EngineInstallationDefinition{
					PackageManager:   "npm",
					PackageName:      "custom",
					Version:          "1.0.0",
					StepName:         "Install Custom",
					IncludeNodeSetup: true,
				},
				Execution: &EngineExecutionDefinition{
					CommandName: "custom",
					StepName:    "Execute Custom",
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		steps := engine.GetInstallationSteps(&WorkflowData{
			Name:         "test",
			EngineConfig: &EngineConfig{ID: "custom"},
			Slices:       FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}},
			NetworkPermissions: &NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true},
			},
		})
		if strings.Contains(strings.Join(flattenSteps(steps), "\n"), copilotStagingStepName) {
			t.Fatal("behavior-defined workflow must not stage the Copilot CLI")
		}
	})
}

func TestCompileWorkflow_ArcDindDetectionCopilotStaging(t *testing.T) {
	for _, engine := range []string{"copilot", "pi"} {
		t.Run(engine, func(t *testing.T) {
			source := fmt.Sprintf(`---
on: workflow_dispatch
engine: %s
runner:
  topology: arc-dind
safe-outputs:
  noop:
  threat-detection:
    engine: copilot
---
Assess the changes.
`, engine)
			testFile := filepath.Join(t.TempDir(), "workflow.md")
			require.NoError(t, os.WriteFile(testFile, []byte(source), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(testFile))
			compiled, err := os.ReadFile(stringutil.MarkdownToLockFile(testFile))
			require.NoError(t, err)

			var workflow struct {
				Jobs map[string]struct {
					Steps []struct {
						Name string `yaml:"name"`
						Run  string `yaml:"run"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(compiled, &workflow))
			var script string
			for _, step := range workflow.Jobs["detection"].Steps {
				if step.Name == "Copy Copilot CLI to daemon-visible path" {
					script = step.Run
					break
				}
			}
			require.NotEmpty(t, script, "detection job must stage the Copilot CLI")

			for _, name := range []string{"same-file", "symlink", "hardlink", "distinct-source", "copy-error"} {
				t.Run(name, func(t *testing.T) {
					runnerTemp := filepath.Join(t.TempDir(), "runner temp")
					dest := filepath.Join(runnerTemp, "gh-aw", "bin", "copilot")
					require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0755))
					content := []byte("#!/bin/sh\nexit 0\n")
					require.NoError(t, os.WriteFile(dest, content, 0755))
					src := dest
					if name != "same-file" {
						src = filepath.Join(t.TempDir(), "copilot")
						switch name {
						case "symlink":
							require.NoError(t, os.Symlink(dest, src))
						case "hardlink":
							require.NoError(t, os.Link(dest, src))
						default:
							require.NoError(t, os.WriteFile(src, content, 0755))
							require.NoError(t, os.WriteFile(dest, []byte("old CLI"), 0600))
							require.NoError(t, os.Chmod(dest, 0600))
						}
					}

					run := script
					if name == "copy-error" {
						run = "cp() { return 42; }\n" + run
					}
					cmd := exec.Command("bash", "-e", "-o", "pipefail", "-c", run)
					cmd.Env = append(os.Environ(), "RUNNER_TEMP="+runnerTemp, "PATH="+filepath.Dir(src)+string(os.PathListSeparator)+os.Getenv("PATH"))
					output, err := cmd.CombinedOutput()
					if name == "copy-error" {
						require.Error(t, err, "%s", output)
						require.Equal(t, 42, cmd.ProcessState.ExitCode(), "copy errors must propagate")
						return
					}
					require.NoError(t, err, "%s", output)
					staged, err := os.ReadFile(dest)
					require.NoError(t, err)
					require.Equal(t, content, staged)
					info, err := os.Stat(dest)
					require.NoError(t, err)
					require.NotZero(t, info.Mode().Perm()&0111, "staged CLI must remain executable")
				})
			}
		})
	}
}
