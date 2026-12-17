//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestCompileBundledDetectionFeature(t *testing.T) {
	for _, flag := range []string{"absent", "true", "false"} {
		t.Run(flag, func(t *testing.T) {
			feature := ""
			if flag != "absent" {
				feature = "features:\n  gh-aw-detection: " + flag + "\n"
			}
			source := filepath.Join(t.TempDir(), "detection.md")
			require.NoError(t, os.WriteFile(source, []byte("---\non: push\nengine: copilot\nsafe-outputs:\n  noop:\n"+feature+"---\nAssess.\n"), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(source))
			lock, err := os.ReadFile(strings.TrimSuffix(source, ".md") + ".lock.yml")
			require.NoError(t, err)
			detection := extractJobSection(string(lock), "detection")
			require.NotEmpty(t, detection)
			require.NotContains(t, detection, "install_threat_detect_binary")
			require.NotContains(t, detection, "threat_detect_install")
			require.Contains(t, detection, "/actions/detect_threats.cjs")
			require.Contains(t, detection, "conclude_threat_detection.sh")
			require.NotContains(t, detection, "parse_threat_detection_results.cjs")
		})
	}
}

func TestCompileArcDindThreatDetectionStaging(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {

			for _, tc := range []struct {
				name, detectionRunner, installation string
				arc                                 bool
			}{
				{name: "standard"},
				{name: "native rootless", installation: "rootless"},
				{name: "native privileged", installation: "privileged"},
				{name: "arc with default detection runner", arc: true},
				{name: "arc detection runner", arc: true, detectionRunner: "    runs-on: arc-scale-set\n"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					runner := ""
					if tc.arc {
						runner = "runs-on: arc-scale-set\nrunner:\n  topology: arc-dind\n"
					} else if tc.installation != "" {
						runner = "runs-on: linux64-selfhosted\nrunner:\n  installation: " + tc.installation + "\n"
					}
					source := fmt.Sprintf("---\non: workflow_dispatch\nengine: %s\n%ssafe-outputs:\n  create-issue:\n  threat-detection:\n%s    continue-on-error: true\nfeatures:\n  gh-aw-detection: true\n---\nReport a finding.\n", engine, runner, tc.detectionRunner)
					path := filepath.Join(t.TempDir(), "detection.md")
					require.NoError(t, os.WriteFile(path, []byte(source), 0600))
					require.NoError(t, NewCompiler().CompileWorkflow(path))
					compiled, err := os.ReadFile(strings.TrimSuffix(path, ".md") + ".lock.yml")
					require.NoError(t, err)
					var workflow struct {
						Jobs map[string]struct {
							Steps []map[string]any `yaml:"steps"`
						} `yaml:"jobs"`
					}
					require.NoError(t, yaml.Unmarshal(compiled, &workflow))
					steps := workflow.Jobs["detection"].Steps
					find := func(name string) (int, map[string]any) {
						for i, step := range steps {
							if step["name"] == name {
								return i, step
							}
						}
						return -1, nil
					}
					reset, resetStep := find("Reset threat detection staging")
					prepare, preparation := find("Prepare threat detection files")
					_, metadataRestore := find("Restore activation metadata")
					_, setup := find("Setup Scripts")
					_, guard := find("Check if detection needed")
					require.Equal(t, "setup", setup["id"])
					require.Equal(t, "detection_guard", guard["id"])
					require.Contains(t, preparation["run"], `prepare_detection_inputs.sh" "${RUNNER_TEMP}/gh-aw-detection-activation" "/tmp/gh-aw"`)
					require.Contains(t, metadataRestore["run"], `restore_detection_activation_metadata.sh" "${RUNNER_TEMP}/gh-aw-detection-activation" "/tmp/gh-aw"`)
					require.Equal(t, "always() && steps.setup.outcome == 'success'", metadataRestore["if"])
					require.Equal(t, metadataRestore["if"], guard["if"])
					install, _ := find("Install threat-detect binary")
					require.Equal(t, -1, install)
					execute, execution := find("Execute threat detection with AWF")
					collect, collection := find("Collect ARC/DinD threat detection results")
					upload, _ := find("Upload threat detection artifact")
					_, conclusion := find("Conclude threat detection")
					require.NotNil(t, conclusion)
					_, skipped := find("Upload skipped detection execution evidence")
					_, redaction := find("Redact secrets in detection logs")
					skippedGuard := map[string]string{"steps.detection_guard.outputs.run_detection": ""}
					for _, step := range []map[string]any{redaction, skipped, conclusion} {
						condition, err := ParseExpression(step["if"].(string))
						require.NoError(t, err)
						require.False(t, evaluateDetectionRedactionGate(t, condition, skippedGuard), "%s must skip when detection_guard emits no output", step["name"])
					}
					executionEnv := execution["env"].(map[string]any)
					if engine == "copilot" {
						inputDir := "/tmp/gh-aw/threat-detection-inputs"
						if tc.arc {
							inputDir = "${{ runner.temp }}/gh-aw/threat-detection-inputs"
						}
						require.Equal(t, inputDir, executionEnv["GH_AW_DETECTION_INPUT_DIR"])
						require.Equal(t, "detection", executionEnv["GH_AW_PHASE"])
					} else {
						require.NotContains(t, executionEnv, "GH_AW_DETECTION_INPUT_DIR")
					}
					rootless := tc.arc || tc.installation == "rootless"
					if engine == "copilot" {
						_, copilotInstall := find("Install GitHub Copilot CLI")
						require.NotNil(t, copilotInstall)
						require.Equal(t, rootless, strings.Contains(copilotInstall["run"].(string), "--rootless"))
						foundAgentInstaller := false
						for _, step := range workflow.Jobs["agent"].Steps {
							if step["name"] == "Install GitHub Copilot CLI" {
								foundAgentInstaller = true
								require.Equal(t, rootless, strings.Contains(step["run"].(string), "--rootless"))
							}
						}
						require.True(t, foundAgentInstaller)
					}
					if engine == "codex" {
						publish, _ := find("Validate and publish detector candidate")
						validate, _ := find("Validate threat detection verdict files")
						require.Greater(t, publish, execute)
						require.Greater(t, validate, publish)
						require.Greater(t, upload, validate)
						run := execution["run"].(string)
						require.Contains(t, run, "--awf-codex-sandbox")
						require.Contains(t, run, `--candidate "`+detectorCandidateDir+`/report.json"`)
						require.Contains(t, run, `--mount "`+detectorCandidateDir+`:`+detectorCandidateDir+`:rw"`)
						require.Contains(t, run, `\"allowWrite\":[\"`+detectorCandidateDir+`\"]`)
						require.NotContains(t, run, "--output /tmp/gh-aw/threat-detection")
						if tc.arc {
							require.Contains(t, run, `"${RUNNER_TEMP}/gh-aw/threat-detection-inputs"`)
						}
						return
					}
					if !tc.arc {
						require.Less(t, reset, prepare)
						require.GreaterOrEqual(t, reset, 0)
						require.Equal(t, -1, collect)
						require.NotContains(t, execution["run"], "stage_threat_detection_arc_dind.sh")
						require.Contains(t, execution["run"], "--output /tmp/gh-aw/threat-detection/detection_result.json /tmp/gh-aw/threat-detection-inputs")
						if rootless {
							require.NotContains(t, string(compiled), `"topology":"arc-dind"`)
							require.NotContains(t, string(compiled), "Redirect tool cache to shared volume")
						}
						return
					}
					require.Contains(t, conclusion["env"], "DETECTION_COLLECTION_OUTCOME")
					require.GreaterOrEqual(t, reset, 0)
					require.Less(t, reset, prepare)
					require.Equal(t, metadataRestore["if"], resetStep["if"], "ARC reset uses a script installed by setup")
					require.Contains(t, resetStep["run"], "stage_threat_detection_arc_dind.sh\" reset")
					require.Greater(t, execute, prepare)
					require.Greater(t, collect, execute)
					require.Greater(t, upload, collect)
					require.Contains(t, collection["if"], "steps.detection_agentic_execution.outcome == 'failure'")
					require.Contains(t, execution["if"], "steps.detection_staging_reset.outcome == 'success'")
					run := execution["run"].(string)
					require.Contains(t, run, `bash "${RUNNER_TEMP}/gh-aw/actions/stage_threat_detection_arc_dind.sh" stage`)
					require.Contains(t, run, `export PATH="${RUNNER_TEMP}/gh-aw/bin:$PATH"`)
					require.Contains(t, run, `--mount "${RUNNER_TEMP}/gh-aw:${RUNNER_TEMP}/gh-aw:ro"`)
					require.Contains(t, run, `--mount "${RUNNER_TEMP}/gh-aw/threat-detection:${RUNNER_TEMP}/gh-aw/threat-detection:rw"`)
					require.NotContains(t, run, "--mount /tmp/gh-aw/threat-detection:")
					require.Contains(t, run, `--output "${RUNNER_TEMP}/gh-aw/threat-detection/detection_result.json" "${RUNNER_TEMP}/gh-aw/threat-detection-inputs"`)

				})
			}
		})
	}
}
