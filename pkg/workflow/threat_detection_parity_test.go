//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestBundledDetectionBuiltinParity(t *testing.T) {
	require.ElementsMatch(t, NewEngineRegistry().GetSupportedEngines(), bundledDetectionEngineIDs, "every built-in engine needs a bundled detection adapter")
	// Check the runtime registry independently of the compiler's list.
	runtime, err := os.ReadFile("../../actions/setup/js/threat_engines.cjs")
	require.NoError(t, err)
	for _, id := range bundledDetectionEngineIDs {
		require.Contains(t, string(runtime), id+": { harness:")
	}
	for _, id := range bundledDetectionEngineIDs {
		t.Run(id, func(t *testing.T) {
			lock := compileWorkflowAndReadLock(t, fmt.Sprintf("---\non: workflow_dispatch\nengine: %s\nsafe-outputs:\n  noop:\n---\nInspect.\n", id))
			detection := extractJobSection(lock, "detection")
			require.Contains(t, detection, "stage_threat_detection_runtime.cjs\" "+id)
			if id == "gemini" || id == "agy" {
				require.Contains(t, detection, "secrets.GEMINI_API_KEY")
				require.Contains(t, detection, "--exclude-env GEMINI_API_KEY")
				require.Contains(t, detection, `--mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:ro"`)
				require.Contains(t, detection, "Validate and publish detector candidate")
				require.NotContains(t, detection, "secrets.COPILOT_GITHUB_TOKEN")
			}
			if id == "gemini" {
				require.Contains(t, detection, "GEMINI_API_BASE_URL:")
				require.Contains(t, detection, "GH_AW_GEMINI_BASE_CONFIG:")
				require.Contains(t, detection, "run_shell_command(threat_detection_result)")
			}
			if id == "agy" {
				require.Contains(t, detection, "GH_AW_AGY_MODEL:")
				require.Contains(t, detection, "GH_AW_ENGINE_VERSION:")
			}
		})
	}
}

func TestBundledDetectionNewEnginesArcDind(t *testing.T) {
	for _, id := range []string{"pi", "gemini", "agy"} {
		t.Run(id, func(t *testing.T) {
			lock := compileWorkflowAndReadLock(t, fmt.Sprintf("---\non: workflow_dispatch\nengine: %s\nruns-on: arc-scale-set\nrunner:\n  topology: arc-dind\nsafe-outputs:\n  noop:\n---\nInspect.\n", id))
			detection := extractJobSection(lock, "detection")
			require.Contains(t, detection, "stage_threat_detection_runtime.cjs\" "+id)
			require.Contains(t, detection, "stage_threat_detection_arc_dind.sh\" stage")
			require.Contains(t, detection, "Validate and publish detector candidate")
			require.Contains(t, detection, `--mount "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:ro"`)
		})
	}
}

func TestBundledDetectionRejectsUnsupportedAgyConfiguration(t *testing.T) {
	for _, config := range []string{"version: '0.0.0'", "args: ['--unknown']", "model-provider: github"} {
		t.Run(config, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "invalid.md")
			source := "---\non: push\nengine: agy\nsafe-outputs:\n  noop:\n  threat-detection:\n    engine:\n      id: agy\n      " + config + "\n---\nInspect.\n"
			require.NoError(t, os.WriteFile(file, []byte(source), 0600))
			require.ErrorContains(t, NewCompiler().CompileWorkflow(file), "experimental agy")
		})
	}
}

func TestBundledDetectionGoogleSettingsShareMainToolPolicy(t *testing.T) {
	data := bundledDetectorSetup(&WorkflowData{Engine: &EngineConfig{ID: "gemini"}}, "gemini")
	var settings struct {
		Tools struct {
			Core []string `json:"core"`
		} `json:"tools"`
	}

	require.NoError(t, json.Unmarshal([]byte(data.EngineConfig().Env["GH_AW_GEMINI_BASE_CONFIG"]), &settings))
	require.ElementsMatch(t, computeGeminiToolsCore(data.Tools().ToMap()), settings.Tools.Core)
}

func TestBundledDetectionGeminiDetectorEnv(t *testing.T) {
	c := newJobBuilderCompiler()
	overrides := map[string]string{"GEMINI_API_KEY": "${{ secrets.DETECTOR_KEY }}"}
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "gemini"},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
			EngineConfig: &EngineConfig{ID: "gemini", Env: overrides},
		}},
	}
	c.buildInstallDetectionEngineForExternalDetectorStep(data)
	step := strings.Join(c.buildExternalDetectorExecutionStep(data), "")
	require.Contains(t, detectorEnv(t, step)["GH_AW_GEMINI_BASE_CONFIG"], `"environmentVariableRedaction":{"allowed":["GH_AW_GEMINI_BASE_CONFIG","GH_AW_GEMINI_PROXY_URL"],"enabled":true}`)
	require.Len(t, overrides, 1, "generated Gemini settings must stay out of the authored detector environment")
	require.Contains(t, step, "GEMINI_API_KEY: ${{ secrets.DETECTOR_KEY }}")
	require.Contains(t, step, "--exclude-env GEMINI_API_KEY")

	data.Engine = &EngineConfig{ID: "gemini", Env: map[string]string{"LANG": "C"}}
	c.buildInstallDetectionEngineForExternalDetectorStep(data)
	step = strings.Join(c.buildExternalDetectorExecutionStep(data), "")
	require.Contains(t, detectorEnv(t, step)["GH_AW_GEMINI_BASE_CONFIG"], `"environmentVariableRedaction":{"allowed":["LANG"],"enabled":true}`)
}

type replacementDetector struct{ *CopilotEngine }

func (e *replacementDetector) GetExecutionSteps(*EngineRun, string) []GitHubActionStep {
	return []GitHubActionStep{
		{"      - name: Setup", "        env:", "          ADAPTER: wrong", "        run: |", "          echo 'id: agentic_execution'"},
		{"        # Registered execution", "        id: agentic_execution", "        env:", "          ADAPTER: replacement", "          SINGLE: |", "            one", "          MULTI: |-", "            two", "            three", "        run: adapter"},
	}
}

func TestBuiltinDetectorUsesRegisteredReplacement(t *testing.T) {
	c := NewCompiler()
	require.NoError(t, c.engineRegistry.Register(&replacementDetector{NewCopilotEngine()}))
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	detector := strings.Join(withTestJobs(c).buildExternalDetectorExecutionStep(data), "")
	env := detectorEnv(t, detector)
	require.Equal(t, "replacement", env["ADAPTER"])
	require.Equal(t, "one\n", env["SINGLE"])
	require.Equal(t, "two\nthree", env["MULTI"])
	require.Contains(t, env, "GH_AW_DETECTION_INPUT_DIR")
}

func TestBuiltinDetectorUsesLaunchEnvironment(t *testing.T) {
	for _, main := range bundledDetectionEngineIDs {
		for _, id := range bundledDetectionEngineIDs {
			if id != main && !slices.Contains(declarableDetectionEngineIDs, id) {
				continue
			}
			t.Run(main+"/"+id, func(t *testing.T) {
				c := NewCompiler()
				engine := builtinEngine(id)
				require.Implements(t, (*builtinDetectorEnv)(nil), engine)
				config := &EngineConfig{ID: id, Env: map[string]string{
					"LANG": "first\n# id: agentic_execution\nlast",
				}}
				detection := &ThreatDetectionConfig{}
				data := &WorkflowData{Engine: config, SafeOutputs: &SafeOutputsConfig{ThreatDetection: detection}}
				if main != id {
					data.Engine = &EngineConfig{ID: main, Env: map[string]string{"LANG": "main-only"}}
					detection.EngineConfig = config
				}
				run := c.newDetectionEngineRun(data, engine, c.pinServices()).execution
				steps := engine.GetExecutionSteps(run, "detection.log")
				launch := steps[len(steps)-1]
				var expected []struct {
					Env map[string]string `yaml:"env"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(strings.Join(launch, "\n")+"\n"), &expected))
				require.Len(t, expected, 1)
				require.NotEmpty(t, expected[0].Env)
				detector := strings.Join(withTestJobs(c).buildExternalDetectorExecutionStep(data), "")
				env := detectorEnv(t, detector)
				for key, value := range expected[0].Env {
					require.Equal(t, value, env[key], key)
				}
				require.NotContains(t, detector, "main-only")
			})
		}
	}
}

func TestBundledDetectionGeminiSetupIsRepeatable(t *testing.T) {
	c := NewCompiler()
	env := map[string]string{"LANG": "C"}
	data := &WorkflowData{Engine: &EngineConfig{ID: "gemini", Env: env}}
	first := c.newDetectionEngineRun(data, NewGeminiEngine(), c.pinServices()).execution
	second := c.newDetectionEngineRun(data, NewGeminiEngine(), c.pinServices()).execution
	require.Equal(t, map[string]string{"LANG": "C"}, env, "generated bindings must stay out of the run's environment")
	require.Contains(t, first.EngineConfig().Env["GH_AW_GEMINI_BASE_CONFIG"], `"allowed":["LANG"]`)
	require.Equal(t, first.EngineConfig().Env, second.EngineConfig().Env)
}

func TestBundledDetectionOverrideMatrix(t *testing.T) {
	for _, main := range bundledDetectionEngineIDs {
		for _, detector := range bundledDetectionEngineIDs {
			t.Run(main+"/"+detector, func(t *testing.T) {
				data := &WorkflowData{Engine: &EngineConfig{ID: main}, SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{ID: detector}}}}
				err := NewCompiler().validateBundledDetectionEngine(data)
				if main == detector || slices.Contains(declarableDetectionEngineIDs, detector) {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, "cannot replace main engine")
				}
			})
		}
	}
}

func TestBundledDetectionRejectsCrossEnginePiAtCompileTime(t *testing.T) {
	for _, flag := range []string{"", "true", "false"} {
		t.Run("flag="+flag, func(t *testing.T) {
			feature := ""
			if flag != "" {
				feature = "features:\n  gh-aw-detection: " + flag + "\n"
			}
			file := filepath.Join(t.TempDir(), "invalid.md")
			require.NoError(t, os.WriteFile(file, []byte("---\non: push\nengine: claude\n"+feature+"safe-outputs:\n  noop:\n  threat-detection:\n    engine: pi\n---\nInspect.\n"), 0600))
			require.ErrorContains(t, NewCompiler().CompileWorkflow(file), `"pi" cannot replace main engine "claude"`)
		})
	}
}

func TestBundledDetectionImportedRequirements(t *testing.T) {
	for _, test := range []struct{ name, change, replacement, want string }{
		{name: "valid"},
		{name: "missing harness", change: "    harness-script: 'process.exit(0)'\n", want: "behaviors.harness-script"},
		{name: "missing command", change: "      command-name: harness-engine\n", want: "behaviors.execution.command-name"},
		{name: "direct auth", change: "    secret-strategy: universal-llm-consumer\n", want: "universal-llm-consumer authentication"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := writeCustomEngineWorkflow(t, "")
			definition := filepath.Join(filepath.Dir(file), "shared", "engine.md")
			contents, err := os.ReadFile(definition)
			require.NoError(t, err)
			source := strings.Replace(string(contents), "  behaviors:\n", "  behaviors:\n    harness-script: 'process.exit(0)'\n", 1)
			if test.change != "" {
				source = strings.Replace(source, test.change, test.replacement, 1)
			}
			require.NoError(t, os.WriteFile(definition, []byte(source), 0600))
			err = NewCompiler().CompileWorkflow(file)
			if test.want != "" {
				require.ErrorContains(t, err, test.want)
				return
			}
			require.NoError(t, err)
			lock, err := os.ReadFile(strings.TrimSuffix(file, ".md") + ".lock.yml")
			require.NoError(t, err)
			require.Contains(t, extractJobSection(string(lock), "detection"), "stage_threat_detection_runtime.cjs\" harness-engine")
		})
	}
}
