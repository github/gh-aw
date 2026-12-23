//go:build !integration

package workflow

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPiDetectorLockedInstallPreservesVersionSelection(t *testing.T) {
	var manifest struct {
		Dependencies map[string]string
	}
	require.NoError(t, json.Unmarshal(setup.PiDetectionManifest, &manifest))
	var lock struct {
		Packages map[string]struct {
			Version   string
			Resolved  string
			Integrity string
			Link      bool
		}
	}
	require.NoError(t, json.Unmarshal(setup.PiDetectionLock, &lock))
	pin := string(constants.DefaultPiVersion)
	require.Equal(t, pin, manifest.Dependencies[piNpmPackageName])
	require.Equal(t, pin, lock.Packages["node_modules/"+piNpmPackageName].Version)
	for name, pkg := range lock.Packages {
		if name != "" {
			require.False(t, pkg.Link, name)
			require.Regexp(t, `^https://registry\.npmjs\.org/(?:@[\w.-]+/)?[\w.-]+/-/[\w.+-]+\.tgz$`, pkg.Resolved, name)
			require.Regexp(t, `^sha512-[A-Za-z0-9+/]{86}==$`, pkg.Integrity, name)
		}
	}
	c := newJobBuilderCompiler()
	for _, test := range []struct {
		name       string
		version    string
		command    string
		extensions []string
		wantLocked bool
	}{
		{name: "default", wantLocked: true},
		{name: "pinned default", version: pin, wantLocked: true},
		{name: "alternate version", version: "1.9.0"},
		{name: "command override", command: "custom-pi"},
		{name: "configured extensions", extensions: []string{"example-extension"}},
	} {
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "pi", Version: test.version, Command: test.command, Extensions: test.extensions},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		}
		steps := strings.Join(c.buildInstallDetectionEngineForExternalDetectorStep(data), "")
		if test.wantLocked {
			require.Contains(t, steps, fmt.Sprintf(`install_pi_detection.sh" %x %x`, sha256.Sum256(setup.PiDetectionManifest), sha256.Sum256(setup.PiDetectionLock)))
			require.NotContains(t, steps, "npm install")
			require.Contains(t, steps, "id: "+detectionPiInstallStepID)
			require.Contains(t, steps, "setup-node@")
			require.Less(t, strings.Index(steps, "setup-node@"), strings.Index(steps, "install_pi_detection.sh"))

			execution := strings.Join(c.buildExternalDetectorExecutionStep(data), "")
			require.Contains(t, execution, "steps."+detectionPiInstallStepID+".outcome == 'success'")
			require.Contains(t, execution, `GH_AW_PI_PACKAGE_ROOT="`+piDetectionProjectDir+`/node_modules/`+piNpmPackageName+`"`)
			require.Contains(t, execution, `PATH="`+piDetectionProjectDir+`/node_modules/.bin:$PATH"`)
			if test.name == "default" {
				job, err := c.assembleDetectionJob(c.engines, data, activationResult{hasActivation: true}, nil)
				require.NoError(t, err)
				require.NotNil(t, job)
				require.True(t, job.steps.HasTypedSteps())
				require.NoError(t, job.steps.Lower(job.Name, nil, nil, renderGeneratedStep))
				var rendered strings.Builder
				require.NoError(t, job.steps.WriteYAML(&rendered))
				setupIndex := strings.Index(rendered.String(), "- name: Setup Node.js")
				installIndex := strings.Index(rendered.String(), "id: "+detectionPiInstallStepID)
				require.NotEqual(t, -1, setupIndex)
				require.NotEqual(t, -1, installIndex)
				require.Less(t, setupIndex, installIndex)
			}
		} else {
			require.Contains(t, steps, piNpmPackageName+"@"+test.version)
			require.NotContains(t, steps, "install_pi_detection.sh")
		}
	}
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

	if !strings.Contains(allSteps, "GH_AW_HARNESS_MAX_RETRIES: 0") {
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

	if !strings.Contains(allSteps, "GH_AW_HARNESS_MAX_RETRIES: 5") {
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
	if !strings.Contains(joined, "GH_AW_TIMEOUT_MINUTES: "+expectedTimeout) {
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

	lines := compiler.standaloneSteps().buildInstallAWFForExternalDetectorStep(data)
	if len(lines) == 0 {
		t.Fatal("expected non-empty AWF install step")
	}
	joined := strings.Join(lines, "")

	if !strings.Contains(joined, "install_awf_binary.sh") {
		t.Fatalf("expected AWF install step to invoke install_awf_binary.sh;\ngot:\n%s", joined)
	}
	if !strings.Contains(joined, "--rootless") {
		t.Errorf("expected detection AWF install to pass --rootless like the agent job;\ngot:\n%s", joined)
	}
}
