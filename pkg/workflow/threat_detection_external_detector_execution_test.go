//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSameEngineDetectorTargetsUseRuntimeEnvironmentBindings(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Targets: map[string]*AgentAPIProxyTargetConfig{
			"copilot": {
				ExtraHeaders:    map[string]string{"x-run": "${{ github.run_id }}"},
				ExtraBodyFields: map[string]string{"run_number": "${{ github.run_number }}"},
				SessionId:       "${{ github.run_id }}",
			},
		}}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}

	steps := detectionReviewSteps(t, strings.Join(newJobBuilderCompiler().buildExternalDetectorExecutionStep(data), ""))
	for _, step := range steps {
		if step["id"] != "detection_agentic_execution" {
			continue
		}
		run := step["run"].(string)
		env := step["env"].(map[string]any)
		require.NotContains(t, run, "${{")
		require.Equal(t, "${{ github.run_id }}", env["GH_AW_DETECTION_TARGET_VALUE_0"])
		require.Equal(t, "${{ github.run_number }}", env["GH_AW_DETECTION_TARGET_VALUE_1"])
		require.Equal(t, "${{ github.run_id }}", env["GH_AW_DETECTION_TARGET_VALUE_2"])
		require.Contains(t, run, "apiProxy")
		require.Contains(t, run, "sessionId")
		require.Contains(t, run, "unset GH_AW_DETECTION_TARGET_VALUE_0 GH_AW_DETECTION_TARGET_VALUE_1 GH_AW_DETECTION_TARGET_VALUE_2")
		for i := 0; i < 3; i++ {
			require.Contains(t, run, fmt.Sprintf("--exclude-env GH_AW_DETECTION_TARGET_VALUE_%d", i))
		}
		return
	}
	t.Fatal("missing external detector execution step")
}

func TestDetectionTargetConfigPatchUsesRuntimeValuesAsData(t *testing.T) {
	bindings := []detectionTargetConfigBinding{{
		Env:   "GH_AW_DETECTION_TARGET_VALUE_0",
		Path:  []string{"apiProxy", "targets", "copilot", "sessionId"},
		Value: "${{ github.run_id }}",
	}}
	root := t.TempDir()
	configDir := filepath.Join(root, "gh-aw")
	require.NoError(t, os.MkdirAll(configDir, 0o700))
	configPath := filepath.Join(configDir, "awf-config.json")
	require.NoError(t, os.WriteFile(configPath, []byte(`{"apiProxy":{"targets":{"copilot":{"sessionId":"__GH_AW_DETECTION_TARGET_VALUE_0__"}}}}`), 0o600))

	value := `quote" dollar$ semi; newline
next line`
	cmd := exec.Command("bash", "-e", "-c", buildDetectionTargetConfigPatch(bindings))
	cmd.Env = append(os.Environ(), "RUNNER_TEMP="+root, "GH_AW_DETECTION_TARGET_VALUE_0="+value)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))

	configBytes, err := os.ReadFile(configPath)
	require.NoError(t, err)
	var config struct {
		APIProxy struct {
			Targets map[string]struct {
				SessionID string `json:"sessionId"`
			} `json:"targets"`
		} `json:"apiProxy"`
	}
	require.NoError(t, json.Unmarshal(configBytes, &config))
	require.Equal(t, value, config.APIProxy.Targets["copilot"].SessionID)
}

func TestCodexDetectorRequiresAWFWritePolicy(t *testing.T) {
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "codex"},
		Network:     NetworkPermissions{Firewall: &FirewallConfig{Version: "v0.29.21"}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	steps := strings.Join(newJobBuilderCompiler().buildExternalDetectorExecutionStep(data), "")
	require.NotContains(t, steps, "--awf-codex-sandbox")
	require.NotContains(t, steps, "--candidate")
}

func TestNativeCustomCopilotCommandKeepsStandardExternalDetectorInstallation(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{
			ID:      "copilot",
			Command: "/opt/custom/copilot",
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}
	assert.False(t, isArcDindTopology(data))
	for _, step := range NewCopilotEngine().GetInstallationSteps(NewMainEngineRun(data)) {
		assert.NotContains(t, strings.Join(step, "\n"), "install_copilot_cli.sh")
	}
	detection := bundledDetectorSetup(data, "copilot")
	assert.Empty(t, detection.EngineConfig().Command)
	assert.Equal(t, "/opt/custom/copilot", data.Engine.Command)
	install := strings.Join(compiler.buildInstallDetectionEngineForExternalDetectorStep(data), "")
	assert.Contains(t, install, "install_copilot_cli.sh")
	assert.Contains(t, install, "--checksums-sha256 "+constants.DefaultCopilotChecksumsSHA256)
	assert.Contains(t, install, "--prefer-toolcache")
	execution := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
	assert.Contains(t, execution, `command -v copilot`)
	assert.Contains(t, execution, `cp "$GH_AW_COPILOT_SRC" "$GH_AW_COPILOT_BIN"`)
	assert.True(t, containsExternalDetectorCopilotPathPrefix(execution))
	assert.NotContains(t, execution, "/opt/custom/copilot")
}

func TestExternalDetectorExecutionStepIncludesThreatDetectionContext(t *testing.T) {
	compiler := newJobBuilderCompiler()

	t.Run("configured prompt", func(t *testing.T) {
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "copilot"},
			DisplayName: "Threat Detection Test",
			Description: "Checks generated workflows for threats.",
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{
					ContinueOnError: boolPtr(false),
					Prompt:          "Treat credentials as sensitive.",
				},
			},
		}

		steps := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
		for _, want := range []string{
			`GH_AW_DETECTION_CONTINUE_ON_ERROR: "false"`,
			"HAS_PATCH: ${{ needs.agent.outputs.has_patch }}",
			`WORKFLOW_NAME: "Threat Detection Test"`,
			`WORKFLOW_DESCRIPTION: "Checks generated workflows for threats."`,
			`CUSTOM_PROMPT: "Treat credentials as sensitive."`,
		} {
			if !strings.Contains(steps, want) {
				t.Errorf("expected external detector execution step to contain %q:\n%s", want, steps)
			}
		}
	})

	t.Run("unset prompt", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
		if strings.Contains(steps, "CUSTOM_PROMPT:") {
			t.Errorf("expected external detector execution step to omit CUSTOM_PROMPT when unset:\n%s", steps)
		}
	})
}

func TestExternalDetectorMaxTurnsSetsAWFInvocationLimit(t *testing.T) {
	compiler := newJobBuilderCompiler()
	maxTurns := 3
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "claude"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{MaxTurns: &maxTurns},
		},
	}

	detection := bundledDetectorSetup(data, "claude")
	assert.Equal(t, 3, detection.Budgets().MaxRuns)
	assert.Contains(t, strings.Join(compiler.buildExternalDetectorExecutionStep(data), ""), `\"maxRuns\":3`)
}

func TestImportedDetectorProxyBudget(t *testing.T) {
	c := newJobBuilderCompiler()
	require.NoError(t, c.engines.registerNamedEngineDefinitionFromJSON(`{"id":"fixture-agent","display-name":"Fixture","models":{"default":"copilot/gpt-5.2"},"detection-engine":"fixture-agent","behaviors":{"execution":{"command-name":"fixture","step-name":"Run fixture"},"secret-strategy":"universal-llm-consumer","harness-script":"/* does not consume GH_AW_MAX_TURNS */"}}`))
	three, zero := 3, 0
	for _, tt := range []struct {
		name        string
		maxTurns    *int
		wantMaxRuns int
	}{
		{"explicit", &three, 3},
		{"unset", nil, 50},
		{"zero still caps proxy", &zero, 50},
	} {
		t.Run(tt.name, func(t *testing.T) {
			detector := &ThreatDetectionConfig{MaxTurns: tt.maxTurns}
			data := &WorkflowData{
				Model:       "copilot/gpt-5.2",
				Engine:      &EngineConfig{ID: "fixture-agent"},
				Budgets:     budgets.Config{MaxRuns: 700},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: detector},
			}
			step := strings.Join(c.buildExternalDetectorExecutionStep(data), "")
			require.Contains(t, step, `stage_threat_detection_runtime.cjs" fixture-agent`)
			require.Contains(t, step, fmt.Sprintf(`\"maxRuns\":%d,`, tt.wantMaxRuns))
			require.Equal(t, 700, data.Budgets.MaxRuns)
		})
	}
}

func containsExternalDetectorCopilotPathPrefix(steps string) bool {
	return strings.Contains(steps, `export PATH="${RUNNER_TEMP}/gh-aw/bin:$PATH"`) ||
		strings.Contains(steps, `export PATH=\"${RUNNER_TEMP}/gh-aw/bin:$PATH\"`)
}

func TestBuildExternalDetectorPathSetup(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name              string
		data              *WorkflowData
		engineID          string
		wantHostSetup     bool
		wantCommandPrefix bool
	}{
		{
			name: "copilot on standard topology stages binary and prepends PATH",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			engineID:          "copilot",
			wantHostSetup:     true,
			wantCommandPrefix: true,
		},
		{
			name: "copilot on arc-dind prepends PATH without host staging",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: "copilot"},
				Runner: runner.Config{Topology: runner.TopologyArcDind},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			engineID:          "copilot",
			wantHostSetup:     false,
			wantCommandPrefix: true,
		},
		{
			name: "copilot custom command still stages standard binary",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{
							ID:      "copilot",
							Command: "/opt/custom/copilot",
						},
					},
				},
			},
			engineID:          "copilot",
			wantHostSetup:     true,
			wantCommandPrefix: true,
		},
		{
			name: "non-copilot engine skips setup",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: "claude"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			engineID:          "claude",
			wantHostSetup:     false,
			wantCommandPrefix: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compiler.standaloneSteps().buildExternalDetectorPathSetup(bundledDetectorSetup(tt.data, tt.engineID), tt.engineID)
			if hasHostSetup := strings.Contains(got.hostSetup, "GH_AW_COPILOT_SRC"); hasHostSetup != tt.wantHostSetup {
				t.Errorf("host setup presence = %v, want %v; setup:\n%s", hasHostSetup, tt.wantHostSetup, got.hostSetup)
			}
			if hasCommandPrefix := containsExternalDetectorCopilotPathPrefix(got.commandPrefix); hasCommandPrefix != tt.wantCommandPrefix {
				t.Errorf("command prefix presence = %v, want %v; prefix:\n%s", hasCommandPrefix, tt.wantCommandPrefix, got.commandPrefix)
			}
		})
	}
}

func TestExternalDetectorExecutionStepStagesInstalledCopilotBinary(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
	if !containsExternalDetectorCopilotPathPrefix(steps) {
		t.Errorf("expected external detector execution to prepend staged Copilot bin dir to PATH;\ngot:\n%s", steps)
	}
	if !strings.Contains(steps, "GH_AW_COPILOT_SRC") {
		t.Errorf("expected external detector execution to stage installed Copilot binary;\ngot:\n%s", steps)
	}
	if !strings.Contains(steps, `cp "$GH_AW_COPILOT_SRC" "$GH_AW_COPILOT_BIN"`) {
		t.Errorf("expected external detector execution to copy installed Copilot binary;\ngot:\n%s", steps)
	}
}

func TestExternalDetectorExecutionStepStagesInstalledCopilotBinaryForCustomCommand(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{
				EngineConfig: &EngineConfig{
					ID:      "copilot",
					Command: "/opt/custom/copilot",
				},
			},
		},
	}

	steps := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
	if !containsExternalDetectorCopilotPathPrefix(steps) {
		t.Errorf("expected external detector execution to prepend standard Copilot bin dir for custom command;\ngot:\n%s", steps)
	}
	if !strings.Contains(steps, "GH_AW_COPILOT_SRC") {
		t.Errorf("expected external detector execution to stage standard Copilot binary for custom command;\ngot:\n%s", steps)
	}
}

func TestBuildExternalDetectorExecutionStepDefaultsHarnessMaxRetriesToZero(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		Engine: &EngineConfig{ID: "codex"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildExternalDetectorExecutionStep(data)
	allSteps := strings.Join(steps, "")

	if !strings.Contains(allSteps, `GH_AW_HARNESS_MAX_RETRIES: "0"`) {
		t.Fatalf("expected external detector execution to default GH_AW_HARNESS_MAX_RETRIES to 0, got:\n%s", allSteps)
	}
}

func TestBuildExternalDetectorExecutionStepRespectsExplicitHarnessMaxRetries(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		Engine: &EngineConfig{
			ID:                "codex",
			HarnessMaxRetries: "5",
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildExternalDetectorExecutionStep(data)
	allSteps := strings.Join(steps, "")

	if !strings.Contains(allSteps, `GH_AW_HARNESS_MAX_RETRIES: "5"`) {
		t.Fatalf("expected external detector execution to honor explicit GH_AW_HARNESS_MAX_RETRIES=5, got:\n%s", allSteps)
	}
}

func TestBuildExternalDetectorExecutionStepPropagatesRunnerTopology(t *testing.T) {
	compiler := newJobBuilderCompiler()

	t.Run("arc-dind uses daemon-visible AWF paths", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			Runner: runner.Config{Topology: runner.TopologyArcDind},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := compiler.buildExternalDetectorExecutionStep(data)
		if len(steps) == 0 {
			t.Fatal("expected non-empty steps")
		}
		allSteps := strings.Join(steps, "")

		if !strings.Contains(allSteps, `--mount "${RUNNER_TEMP}/gh-aw:${RUNNER_TEMP}/gh-aw:ro"`) {
			t.Errorf("expected arc-dind external detector execution to mount ${RUNNER_TEMP}/gh-aw read-only;\ngot:\n%s", allSteps)
		}
		if !strings.Contains(allSteps, `--mount "${RUNNER_TEMP}/gh-aw/home:${RUNNER_TEMP}/gh-aw/home:rw"`) {
			t.Errorf("expected arc-dind external detector execution to mount ${RUNNER_TEMP}/gh-aw/home read-write;\ngot:\n%s", allSteps)
		}
		if !strings.Contains(allSteps, `\"proxyLogsDir\":\"${RUNNER_TEMP}/gh-aw/sandbox/firewall/logs\"`) {
			t.Errorf("expected arc-dind external detector execution to rewrite proxyLogsDir under ${RUNNER_TEMP}/gh-aw;\ngot:\n%s", allSteps)
		}
		if !strings.Contains(allSteps, `\"auditDir\":\"${RUNNER_TEMP}/gh-aw/sandbox/firewall/audit\"`) {
			t.Errorf("expected arc-dind external detector execution to rewrite auditDir under ${RUNNER_TEMP}/gh-aw;\ngot:\n%s", allSteps)
		}
		if !strings.Contains(allSteps, "export HOME=${RUNNER_TEMP}/gh-aw/home") {
			t.Errorf("expected arc-dind external detector execution to export HOME under ${RUNNER_TEMP}/gh-aw/home;\ngot:\n%s", allSteps)
		}
		if !containsExternalDetectorCopilotPathPrefix(allSteps) {
			t.Errorf("expected arc-dind external detector execution to prepend staged Copilot bin dir to PATH;\ngot:\n%s", allSteps)
		}
		if strings.Contains(allSteps, "GH_AW_COPILOT_SRC") {
			t.Errorf("did not expect arc-dind external detector execution to stage Copilot binary on the host;\ngot:\n%s", allSteps)
		}
	})

	t.Run("non-arc-dind keeps standard AWF paths", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := compiler.buildExternalDetectorExecutionStep(data)
		if len(steps) == 0 {
			t.Fatal("expected non-empty steps")
		}
		allSteps := strings.Join(steps, "")

		if strings.Contains(allSteps, `--mount "${RUNNER_TEMP}/gh-aw/home:${RUNNER_TEMP}/gh-aw/home:rw"`) {
			t.Errorf("did not expect non-arc-dind external detector execution to mount ${RUNNER_TEMP}/gh-aw/home read-write;\ngot:\n%s", allSteps)
		}
		if strings.Contains(allSteps, "export HOME=${RUNNER_TEMP}/gh-aw/home") {
			t.Errorf("did not expect non-arc-dind external detector execution to export HOME under ${RUNNER_TEMP}/gh-aw/home;\ngot:\n%s", allSteps)
		}
		if strings.Contains(allSteps, `\"proxyLogsDir\":\"${RUNNER_TEMP}/gh-aw/sandbox/firewall/logs\"`) {
			t.Errorf("did not expect non-arc-dind external detector execution to rewrite proxyLogsDir under ${RUNNER_TEMP}/gh-aw;\ngot:\n%s", allSteps)
		}
	})
}

// TestBuildExternalDetectorExecutionStepEmitsTimeoutMinutes verifies that the external
// detector execution step is bounded by a step-level timeout, matching the inline
// detection path. Without it the detection job only relies on GH_AW_TIMEOUT_MINUTES,
// which the binary can only honour once it is running.
func TestBuildExternalDetectorExecutionStepEmitsTimeoutMinutes(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildExternalDetectorExecutionStep(data)
	if len(steps) == 0 {
		t.Fatal("expected non-empty steps")
	}
	joined := strings.Join(steps, "")

	expectedTimeout := resolveDetectionJobTimeoutValue(data)
	if !strings.Contains(joined, "        timeout-minutes: "+expectedTimeout+"\n") {
		t.Errorf("expected external detector execution step to declare timeout-minutes: %s;\ngot:\n%s", expectedTimeout, joined)
	}
	if detectorEnv(t, joined)["GH_AW_TIMEOUT_MINUTES"] != expectedTimeout {
		t.Errorf("expected external detector execution step to keep GH_AW_TIMEOUT_MINUTES aligned with the step timeout;\ngot:\n%s", joined)
	}
}

func TestBuildThreatDetectCommandOmitsUnsetOptionalFlags(t *testing.T) {
	cmd := buildThreatDetectCommand("setup-path", &ThreatDetectionConfig{}, false, false)

	if strings.Contains(cmd, "--engine-timeout") {
		t.Fatalf("expected --engine-timeout to be omitted when unset, got: %s", cmd)
	}
	if strings.Contains(cmd, "--max-turns") {
		t.Fatalf("expected --max-turns to be omitted when unset, got: %s", cmd)
	}
	if strings.Contains(cmd, "--retries") {
		t.Fatalf("expected --retries to be omitted when unset, got: %s", cmd)
	}
}

func TestBuildThreatDetectCommandEmitsConfiguredOptionalFlags(t *testing.T) {
	cmd := buildThreatDetectCommand("setup-path", &ThreatDetectionConfig{
		EngineTimeout: strPtr("10m"),
		MaxTurns: func() *int {
			v := 100
			return &v
		}(),
		Retries: func() *int {
			v := 1
			return &v
		}(),
	}, false, false)

	for _, want := range []string{
		"--engine-timeout 10m",
		"--max-turns 100",
		"--retries 1",
		"--output /tmp/gh-aw/threat-detection/detection_result.json /tmp/gh-aw/threat-detection-inputs",
	} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("expected command to contain %q, got: %s", want, cmd)
		}
	}
}

// TestBuildInstallAWFForExternalDetectorStepUsesRootless verifies that the detection
// job installs the AWF binary in the same mode used to invoke awf in that job.
func TestBuildInstallAWFForExternalDetectorStepUsesRootless(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	step := compiler.standaloneSteps().buildInstallAWFForExternalDetectorStep(data)
	if step == nil {
		t.Fatal("expected non-empty AWF install step")
	}
	joined := stepsToString(step.actions())

	if !strings.Contains(joined, "install_awf_binary.sh") {
		t.Fatalf("expected AWF install step to invoke install_awf_binary.sh;\ngot:\n%s", joined)
	}
	if !strings.Contains(joined, "--rootless") {
		t.Errorf("expected detection AWF install to pass --rootless like the agent job;\ngot:\n%s", joined)
	}
}
