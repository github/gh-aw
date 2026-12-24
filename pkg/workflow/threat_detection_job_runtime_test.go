//go:build !integration

package workflow

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestDetectionExecutionDecisionCoverage(t *testing.T) {
	// This checks decision completeness, not conformance. The behavior tests
	// exercise the detector's actual inheritance, overrides, and isolation.
	// Override includes selective inheritance, such as keeping blocked domains
	// without granting the agent's allowed domains. Decide per key, not per slice.
	inherit := []string{"env", "runner", "token-broker", "max-turn-cache-misses", "docker-image-pull-policy"}
	override := []string{
		"environment", "runs-on", "timeout-minutes",
		"engine", "model", "models", "connectors", "network", "sandbox", "tools", "checkout",
		"excluded-env", "runtimes", "max-turns", "max-runs", "max-ai-credits",
	}
	exclude := []string{
		"container", "services", "experiments",
		"model-routing", "ambient-folders", "skip-if-decision", "max-tool-denials", "max-tool-calls",
		"mcp-servers", "mcp-scripts", "tools.timeout", "tools.startup-timeout", "lsp", "tools.lsp",
		"tools.cache-memory", "tools.drive-memory", "tools.comment-memory", "tools.repo-memory",
		"tools.ledger", "tools.work-queue", "enclaves", "skills", "plugins",
	}
	var execution []string
	for _, entry := range authoredWorkflowFields {
		if entry.domain == "execution" {
			execution = append(execution, strings.Fields(entry.keys)...)
		}
	}
	assert.ElementsMatch(t, execution, slices.Concat(inherit, override, exclude),
		"every execution setting needs exactly one detection decision: inherit, override or exclude")
}

func TestDetectionEngineRunInheritance(t *testing.T) {
	c := NewCompiler()
	for _, engine := range []CodingAgentEngine{NewCopilotEngine(), NewClaudeEngine(), NewCodexEngine()} {
		t.Run(engine.GetID(), func(t *testing.T) {
			data := &WorkflowData{
				Engine:      &EngineConfig{ID: "copilot", Env: map[string]string{"MAIN": "value"}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{Model: "detector-model"}},
				Tools: &ToolsConfig{
					GitHub:             &GitHubToolConfig{},
					LSP:                lsp.Resolved{AgentServers: map[string]LSPServerConfig{"go": {}}, MCPExtensions: map[string]string{".go": "go"}},
					Custom:             map[string]MCPServerConfig{"private": {Command: "private-mcp"}},
					ResolvedMCPServers: map[string]*MCPServerConfig{"private": {Command: "private-mcp"}},
				},
			}
			data.Network = NetworkPermissions{
				Allowed: []string{"agent.example"}, Blocked: []string{"blocked.example"},
				Firewall: &FirewallConfig{Enabled: true, Version: "v0.29.22", Args: []string{"--debug"}},
			}
			data.Sandbox.Agent = &AgentSandboxConfig{Version: "v0.29.23", Mounts: []string{"/agent:/agent:rw"}}
			data.Budgets.MaxTurnCacheMisses = 3
			data.Budgets.MaxTurns = "7"
			data.ModelPolicy.Aliases = map[string][]string{"private-model": {"agent-model"}}

			main := NewMainEngineRun(data)
			before := getFirewallConfig(main)
			require.Equal(t, effectiveFirewallConfig(data.Sandbox, data.Network), before)
			require.Contains(t, main.EngineVisibleTools(), "private")
			require.Equal(t, data.Tools.LSP, main.Tools().LSP)
			require.NotContains(t, main.EngineVisibleTools(), "lsp")
			run := c.newDetectionEngineRun(data, engine, c.pinServices()).execution
			assert.Equal(t, runPhaseDetection, run.Phase())
			assert.Equal(t, "detector-model", run.Model())
			assert.Equal(t, "0", run.EngineConfig().HarnessMaxRetries)
			assert.Equal(t, 3, run.Budgets().MaxTurnCacheMisses)
			assert.Empty(t, run.Budgets().MaxTurns)
			assert.Empty(t, run.Network().Allowed)
			assert.Equal(t, data.Network.Blocked, run.Network().Blocked)
			assert.Equal(t, "v0.29.23", run.Sandbox().Agent.Version)
			assert.Empty(t, customAWFArgs(run.Sandbox(), run.Network()))
			assert.Equal(t, before, getFirewallConfig(NewMainEngineRun(data)))
			assert.Equal(t, "v0.29.22", data.Network.Firewall.Version)
			assert.NotContains(t, run.Sandbox().Agent.Mounts, "/agent:/agent:rw")
			assert.Empty(t, run.SkipQuestions())
			assert.Equal(t, map[string]any{"bash": []any{"*"}}, run.EngineVisibleTools())
			assert.Empty(t, run.Tools().ResolvedMCPServers)
			assert.Zero(t, run.Tools().LSP)
			if engine.GetID() == "copilot" {
				require.Equal(t, []string{"agent-model"}, run.ModelPolicy().Aliases["private-model"])
				data.ModelPolicy.Aliases["private-model"][0] = "changed"
				assert.Equal(t, "agent-model", run.ModelPolicy().Aliases["private-model"][0])
			} else {
				assert.NotContains(t, run.ModelPolicy().Aliases, "private-model")
				assert.NotContains(t, run.EngineConfig().Env, "MAIN")
			}

			assert.Nil(t, run.Network().Firewall)
			data.Network.Blocked[0] = "changed"
			assert.Equal(t, "blocked.example", run.Network().Blocked[0])
		})
	}
}

func TestDetectionDockerInventoryForCloudHypervisor(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(map[bool]string{false: "deprecated-false", true: "bundled"}[external], func(t *testing.T) {
			agent := "registry.example.com/agent:v1@sha256:" + strings.Repeat("b", 64)
			data := &WorkflowData{
				Engine:         &EngineConfig{ID: "codex"},
				SafeOutputs:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				Network:        NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
				WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): external}},
				Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{
					Runtime: AgentRuntimeCloudHypervisor,
					Images: map[string]string{
						awfImageRoleSquid: testPinnedSquid, awfImageRoleAgent: agent, awfImageRoleAPIProxy: testPinnedAPIProxy,
					},
				}},
			}
			require.NoError(t, validateSandboxAgentImages(data))
			primary := collectDockerImages(nil, data, ActionModeRelease)
			assert.NotContains(t, primary, agent, "Cloud Hypervisor primary boots from its bundle")
			compiler := NewCompiler()
			run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, "detection.md"))
			steps := strings.Join(run.buildDetectionJobSteps(data, activationResult{hasActivation: true}), "")
			assert.Contains(t, steps, agent, "detection runs the configured Docker agent")
			assert.Contains(t, run.compileState.pins.dockerImages, agent)
			assert.Contains(t, run.compileState.pins.dockerImagePins, lockmanifest.Container{Image: agent})
		})
	}
}

func TestDockerImagePullPolicySteps(t *testing.T) {
	step := renderedSharedStep(generateDownloadDockerImagesStep([]string{"registry.example.com/app:v1"}, "never", ""))
	if !strings.Contains(step, "GH_AW_DOCKER_IMAGE_PULL_POLICY: \"never\"") {
		t.Fatalf("agent download step missing local-only policy: %s", step)
	}
	step = renderedSharedStep(generateDownloadDockerImagesStep([]string{"registry.example.com/app:v1"}, "always", ""))
	if !strings.Contains(step, "GH_AW_DOCKER_IMAGE_PULL_POLICY: \"always\"") {
		t.Fatalf("agent download step missing explicit pull policy: %s", step)
	}
	step = renderedSharedStep(generateDownloadDockerImagesStep([]string{"registry.example.com/app:v1"}, "", ""))
	if strings.Contains(step, "GH_AW_DOCKER_IMAGE_PULL_POLICY") {
		t.Fatalf("default download step must not override policy: %s", step)
	}

	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "codex"},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		WorkflowPolicy: workflowpolicy.Resolved{
			Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): true},
		},
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}, DockerImagePullPolicy: sandbox.DockerImagePullPolicyNever},
	}
	steps := strings.Join(newJobBuilderCompiler().buildDetectionJobSteps(data, activationResult{hasActivation: true}), "")
	if !strings.Contains(steps, "GH_AW_DOCKER_IMAGE_PULL_POLICY: \"never\"") {
		t.Fatalf("detection download step missing local-only policy: %s", steps)
	}
	data.WorkflowPolicy.Features[string(constants.GHAWDetectionFeatureFlag)] = false
	steps = strings.Join(newJobBuilderCompiler().buildDetectionJobSteps(data, activationResult{hasActivation: true}), "")
	if !strings.Contains(steps, "GH_AW_DOCKER_IMAGE_PULL_POLICY: \"never\"") {
		t.Fatalf("deprecated-flag detection download step missing local-only policy: %s", steps)
	}

	data.Sandbox.DockerImagePullPolicy = sandbox.DockerImagePullPolicyAlways
	for _, featureEnabled := range []bool{true, false} {
		data.WorkflowPolicy.Features[string(constants.GHAWDetectionFeatureFlag)] = featureEnabled
		steps = strings.Join(newJobBuilderCompiler().buildDetectionJobSteps(data, activationResult{hasActivation: true}), "")
		if !strings.Contains(steps, "GH_AW_DOCKER_IMAGE_PULL_POLICY: \"always\"") {
			t.Fatalf("detection download step missing explicit pull policy with feature enabled=%v: %s", featureEnabled, steps)
		}
	}
}

func TestBuildDetectionJobStepsCodexAvoidsDuplicateContainerPullStep(t *testing.T) {
	compiler := newJobBuilderCompiler()

	data := &WorkflowData{
		Engine: &EngineConfig{ID: "codex"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildDetectionJobSteps(data, activationResult{hasActivation: true})
	stepsString := strings.Join(steps, "")

	if count := strings.Count(stepsString, "name: Download container images"); count != 1 {
		t.Errorf("Expected exactly one 'Download container images' step for Codex detection, got %d.\n%s", count, stepsString)
	}
}

func TestBuildDetectionJobStepsCodexExternalDetectorIncludesContainerDownload(t *testing.T) {
	// Regression test: when engine=codex and gh-aw-detection feature is enabled (external
	// detector path), the detection job must include a "Download container images" step.
	// Previously the step was omitted under the incorrect assumption that MCP setup generation
	// would emit it — MCP setup is only called for the inline codex detection path.
	compiler := newJobBuilderCompiler()

	t.Run("codex with gh-aw-detection includes Download container images", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "codex"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
			WorkflowPolicy: workflowpolicy.Resolved{
				Features: map[string]any{
					string(constants.GHAWDetectionFeatureFlag): true,
				},
			},
			Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}},
		}

		steps := compiler.buildDetectionJobSteps(data, activationResult{hasActivation: true})
		joined := strings.Join(steps, "")

		if !strings.Contains(joined, "Download container images") {
			t.Errorf("expected 'Download container images' step in codex external detector detection job steps\ngot:\n%s", joined)
		}
		if !strings.Contains(joined, "download_docker_images.sh") {
			t.Errorf("expected 'download_docker_images.sh' in detection job steps\ngot:\n%s", joined)
		}
	})

	t.Run("codex with deprecated flag false emits exactly one bundled container download", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "codex"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
			WorkflowPolicy: workflowpolicy.Resolved{
				Features: map[string]any{
					string(constants.GHAWDetectionFeatureFlag): false,
				},
			},
			Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}},
		}

		steps := compiler.buildDetectionJobSteps(data, activationResult{hasActivation: true})
		joined := strings.Join(steps, "")

		// Bundled detection pulls containers directly, including when the deprecated
		// flag is false. It must not also invoke the retired MCP setup path.
		downloadCount := strings.Count(joined, "Download container images")
		if downloadCount != 1 {
			t.Errorf("expected exactly one 'Download container images' step for bundled codex with deprecated flag false, got %d\n%s", downloadCount, joined)
		}
	})
}

func TestBuildInstallDetectionEngineForExternalDetectorStepIncludesNodeRuntime(t *testing.T) {
	compiler := newJobBuilderCompiler()

	tests := []struct {
		name                 string
		data                 *WorkflowData
		wantInstallStep      string
		wantArcDindSetup     bool
		wantCopilotInstalled bool
		wantNodeActionRef    string
		wantNodeVersion      string
	}{
		{
			name: "copilot on standard topology",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep:      "Install GitHub Copilot CLI",
			wantCopilotInstalled: true,
		},
		{
			name: "copilot on arc-dind",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "copilot"},
				Runner:      runner.Config{Topology: runner.TopologyArcDind},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep:      "Install GitHub Copilot CLI",
			wantArcDindSetup:     true,
			wantCopilotInstalled: true,
		},
		{
			name: "copilot detection custom command",
			data: &WorkflowData{
				Engine: &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
					EngineConfig: &EngineConfig{ID: "copilot", Command: "/opt/custom/copilot"},
				}},
			},
			wantInstallStep:      "Install GitHub Copilot CLI",
			wantCopilotInstalled: true,
		},
		{
			name: "copilot inherited custom command",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "copilot", Command: "/opt/custom/copilot"},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep:      "Install GitHub Copilot CLI",
			wantCopilotInstalled: true,
		},
		{
			name: "claude does not duplicate bundled node setup",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "claude"},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep: "Install Claude Code CLI",
		},
		{
			name: "codex does not duplicate bundled node setup",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "codex"},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep: "Install Codex CLI",
		},
		{
			name: "copilot injected node setup honors runtimes.node action override",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "copilot"},
				Runtimes:    runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/myrepo/.github/actions/setup-node", ActionVersion: "main"}}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep:      "Install GitHub Copilot CLI",
			wantCopilotInstalled: true,
			wantNodeActionRef:    "myorg/myrepo/.github/actions/setup-node@main",
		},
		{
			name: "claude bundled node setup honors runtimes.node action override",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "claude"},
				Runtimes:    runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/myrepo/.github/actions/setup-node", ActionVersion: "main"}}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep:   "Install Claude Code CLI",
			wantNodeActionRef: "myorg/myrepo/.github/actions/setup-node@main",
		},
		{
			name: "codex bundled node setup honors runtimes.node action override",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "codex"},
				Runtimes:    runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/myrepo/.github/actions/setup-node", ActionVersion: "main"}}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep:   "Install Codex CLI",
			wantNodeActionRef: "myorg/myrepo/.github/actions/setup-node@main",
		},
		{
			name: "external detector honors pinned node version",
			data: &WorkflowData{
				Engine:      &EngineConfig{ID: "claude"},
				Runtimes:    runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Version: "24.21.0"}}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			},
			wantInstallStep: "Install Claude Code CLI",
			wantNodeVersion: "24.21.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps := strings.Join(compiler.buildInstallDetectionEngineForExternalDetectorStep(tt.data), "")
			if strings.Contains(steps, "install_awf_binary.sh") {
				t.Errorf("external detection engine steps must filter out AWF installation:\n%s", steps)
			}

			wantNodeActionRef := tt.wantNodeActionRef
			if wantNodeActionRef == "" {
				wantNodeActionRef = getActionPin("actions/setup-node")
			}
			if !strings.Contains(steps, "uses: "+wantNodeActionRef+"\n") {
				t.Errorf("expected Setup Node.js to use %q:\n%s", wantNodeActionRef, steps)
			}

			if count := strings.Count(steps, "- name: Setup Node.js"); count != 1 {
				t.Fatalf("expected exactly one Setup Node.js step, got %d:\n%s", count, steps)
			}
			if tt.wantNodeVersion != "" && !strings.Contains(steps, "node-version: "+tt.wantNodeVersion) {
				t.Errorf("expected Node version %q:\n%s", tt.wantNodeVersion, steps)
			}
			if tt.wantInstallStep != "" {
				nodeIndex := strings.Index(steps, "- name: Setup Node.js")
				installIndex := strings.Index(steps, "- name: "+tt.wantInstallStep)
				if count := strings.Count(steps, "- name: "+tt.wantInstallStep); count != 1 {
					t.Fatalf("expected exactly one %q step, got %d:\n%s", tt.wantInstallStep, count, steps)
				}
				if nodeIndex > installIndex {
					t.Errorf("Setup Node.js must precede %q:\n%s", tt.wantInstallStep, steps)
				}
			}
			if got := strings.Contains(steps, "Redirect tool cache and install paths for ARC/DinD"); got != tt.wantArcDindSetup {
				t.Errorf("ARC/DinD tool cache redirect presence = %v, want %v:\n%s", got, tt.wantArcDindSetup, steps)
			}
			if got := strings.Contains(steps, "Ensure Node.js is at daemon-visible path"); got != tt.wantArcDindSetup {
				t.Errorf("daemon-visible Node staging presence = %v, want %v:\n%s", got, tt.wantArcDindSetup, steps)
			}
			if tt.wantArcDindSetup {
				redirectIndex := strings.Index(steps, "Redirect tool cache and install paths for ARC/DinD")
				nodeIndex := strings.Index(steps, "- name: Setup Node.js")
				stagingIndex := strings.Index(steps, "Ensure Node.js is at daemon-visible path")
				if redirectIndex >= nodeIndex || nodeIndex >= stagingIndex {
					t.Errorf("expected ARC/DinD redirect, Node setup, and staging in order:\n%s", steps)
				}
			}
			if got := strings.Contains(steps, "- name: Install GitHub Copilot CLI"); got != tt.wantCopilotInstalled {
				t.Errorf("Copilot installation presence = %v, want %v:\n%s", got, tt.wantCopilotInstalled, steps)
			}
		})
	}
}

func TestBuildPullAWFContainersStepPropagatesGitHubCLIMode(t *testing.T) {
	compiler := newJobBuilderCompiler()

	t.Run("cli-proxy image included when GitHub gh-proxy mode is enabled", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
			Tools: NewTools(map[string]any{
				"github": map[string]any{"mode": "gh-proxy"},
			}),
			Network: NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true, Version: "v0.26.0"},
			},
			Sandbox: SandboxConfig{
				Agent: &AgentSandboxConfig{
					Type: SandboxTypeAWF,
				},
			},
		}

		stepsString := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, data))

		if !strings.Contains(stepsString, "cli-proxy") {
			t.Error("Expected cli-proxy image in pull step when GitHub gh-proxy mode is enabled")
		}
	})

	t.Run("cli-proxy image excluded when feature flag is not set", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{}},
			Sandbox:        SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}},
		}

		stepsString := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, data))

		if strings.Contains(stepsString, "cli-proxy") {
			t.Error("Expected no cli-proxy image in pull step when GitHub gh-proxy mode is not enabled")
		}
	})
}

func TestBuildThreatDetectionAWFConfigCACert(t *testing.T) {
	tests := []struct {
		name            string
		sandbox         *SandboxConfig
		safe            *SafeOutputsConfig
		detectionEngine string
		want            string
	}{
		{name: "no sandbox or safe outputs"},
		{name: "no agent sandbox", sandbox: &SandboxConfig{}},
		{name: "no certificate", sandbox: &SandboxConfig{Agent: &AgentSandboxConfig{}}},
		{
			name:    "inherits agent certificate",
			sandbox: &SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			want:    "/tmp/agent-ca.pem",
		},
		{
			name:    "inherits with default detection settings",
			sandbox: &SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			safe:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			want:    "/tmp/agent-ca.pem",
		},
		{
			name:    "inherits without detection config",
			sandbox: &SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			safe:    &SafeOutputsConfig{},
			want:    "/tmp/agent-ca.pem",
		},
		{
			name:    "detection override",
			sandbox: &SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			safe:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{CACert: "/tmp/detection-ca.pem"}},
			want:    "/tmp/detection-ca.pem",
		},
		{
			name:    "explicitly disables inheritance",
			sandbox: &SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			safe:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{DisableCACert: true}},
		},
		{
			name:            "different detection engine does not inherit",
			sandbox:         &SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			safe:            &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{ID: "copilot"}}},
			detectionEngine: "copilot",
		},
		{
			name: "detection certificate without agent sandbox",
			safe: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{CACert: "/tmp/detection-ca.pem"}},
			want: "/tmp/detection-ca.pem",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{ID: "claude"}, SafeOutputs: tt.safe}
			if tt.sandbox != nil {
				data.Sandbox = *tt.sandbox
			}
			originalCACert := extractAPIProxyCACert(data.Sandbox.Agent)
			detectionData := newDetectionBase(data, tt.detectionEngine, actionPinServices{})
			engineName := tt.detectionEngine
			if engineName == "" {
				engineName = "claude"
			}
			if got := detectionData.Sandbox().Agent.CACert; got != tt.want {
				t.Fatalf("detection CA certificate = %q, want %q", got, tt.want)
			}
			configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
				EngineName: engineName,
				Run:        detectionData,
			})
			if err != nil {
				t.Fatalf("BuildAWFConfigJSON() error = %v", err)
			}
			var config struct {
				APIProxy struct {
					CACert string `json:"caCert"`
				} `json:"apiProxy"`
			}
			if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
				t.Fatalf("unmarshal AWF config: %v", err)
			}
			if config.APIProxy.CACert != tt.want {
				t.Errorf("apiProxy.caCert = %q, want %q", config.APIProxy.CACert, tt.want)
			}
			if tt.want == "" && strings.Contains(configJSON, `"caCert"`) {
				t.Error("apiProxy.caCert must be omitted when not configured")
			}
			assert.Equal(t, originalCACert, extractAPIProxyCACert(data.Sandbox.Agent))
			if data.Sandbox.Agent != nil {
				data.Sandbox.Agent.CACert = "/tmp/changed.pem"
				assert.Equal(t, tt.want, detectionData.Sandbox().Agent.CACert)
			}
		})
	}
}

func TestBuildThreatDetectionAWFConfigTargets(t *testing.T) {
	tests := []struct {
		name            string
		detectionEngine string
		wantTargets     bool
	}{
		{name: "same engine inherits targets", detectionEngine: "copilot", wantTargets: true},
		{name: "different engine does not inherit targets", detectionEngine: "claude"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agentTargets := map[string]*AgentAPIProxyTargetConfig{
				"copilot": {
					ExtraHeaders:    map[string]string{"x-gateway-id": "my-id"},
					ExtraBodyFields: map[string]string{"provider": "anthropic"},
					SessionId:       "agent-session",
				},
			}
			data := &WorkflowData{
				Engine: &EngineConfig{ID: "copilot"},
				Sandbox: SandboxConfig{
					Agent: &AgentSandboxConfig{Targets: agentTargets},
				},
			}

			detectionData := newDetectionBase(data, tt.detectionEngine, actionPinServices{})
			configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
				EngineName: tt.detectionEngine,
				Run:        detectionData,
			})
			if err != nil {
				t.Fatalf("BuildAWFConfigJSON() error = %v", err)
			}

			var config struct {
				APIProxy struct {
					Targets map[string]struct {
						ExtraHeaders    map[string]string `json:"extraHeaders"`
						ExtraBodyFields map[string]string `json:"extraBodyFields"`
						SessionID       string            `json:"sessionId"`
					} `json:"targets"`
				} `json:"apiProxy"`
			}
			if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
				t.Fatalf("unmarshal AWF config: %v", err)
			}

			target, exists := config.APIProxy.Targets["copilot"]
			if !tt.wantTargets {
				if exists {
					t.Fatal("detection config must not inherit targets for a different engine")
				}
				return
			}
			if !exists {
				t.Fatal("detection config is missing inherited Copilot target")
			}
			if target.ExtraHeaders["x-gateway-id"] != "my-id" {
				t.Errorf("extraHeaders = %v, want gateway header", target.ExtraHeaders)
			}
			if target.ExtraBodyFields["provider"] != "anthropic" {
				t.Errorf("extraBodyFields = %v, want provider field", target.ExtraBodyFields)
			}
			if target.SessionID != "agent-session" {
				t.Errorf("sessionId = %q, want agent-session", target.SessionID)
			}

			agentTargets["copilot"].ExtraHeaders["x-gateway-id"] = "changed"
			agentTargets["copilot"].ExtraBodyFields["provider"] = "changed"
			inherited := detectionData.Sandbox().Agent.Targets["copilot"]
			assert.Equal(t, "my-id", inherited.ExtraHeaders["x-gateway-id"])
			assert.Equal(t, "anthropic", inherited.ExtraBodyFields["provider"])
		})
	}
}

func TestDetectionExecutionStepsCACert(t *testing.T) {
	compiler := newJobBuilderCompiler()
	for _, engine := range []string{"claude", "codex", "copilot"} {
		for _, override := range []string{"", "/tmp/detection-ca.pem"} {
			data := &WorkflowData{
				Engine:      &EngineConfig{ID: engine},
				Sandbox:     SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{CACert: override}},
			}
			want := "/tmp/agent-ca.pem"
			if override != "" {
				want = override
			}
			for name, build := range map[string]func(*WorkflowData) []string{
				"external": compiler.buildExternalDetectorExecutionStep,
			} {
				t.Run(engine+"/"+name+"/"+want, func(t *testing.T) {
					steps := strings.ReplaceAll(strings.Join(build(data), ""), `\"`, `"`)
					if !strings.Contains(steps, `"caCert":"`+want+`"`) {
						t.Errorf("detection execution steps missing apiProxy.caCert %q", want)
					}
					if override != "" && strings.Contains(steps, "/tmp/agent-ca.pem") {
						t.Error("detection execution steps must not use the overridden agent certificate")
					}
				})
			}
		}
	}

	t.Run("different detection engine does not inherit", func(t *testing.T) {
		data := &WorkflowData{
			Engine:  &EngineConfig{ID: "claude"},
			Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
				EngineConfig: &EngineConfig{ID: "copilot"},
			}},
		}
		for name, build := range map[string]func(*WorkflowData) []string{
			"external": compiler.buildExternalDetectorExecutionStep,
		} {
			t.Run(name, func(t *testing.T) {
				steps := strings.Join(build(data), "")
				if strings.Contains(steps, `"caCert":`) || strings.Contains(steps, "/tmp/agent-ca.pem") {
					t.Errorf("different-engine detection must not inherit the agent CA: %s", steps)
				}
			})
		}
	})

	t.Run("public endpoint override can disable inherited CA", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{
				ID:        "claude",
				APITarget: "private-upstream.example.com",
			},
			Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{CACert: "/tmp/agent-ca.pem"}},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
				DisableCACert: true,
				EngineConfig: &EngineConfig{
					ID:        "claude",
					APITarget: "public-upstream.example.com",
				},
			}},
		}
		for name, build := range map[string]func(*WorkflowData) []string{
			"external": compiler.buildExternalDetectorExecutionStep,
		} {
			t.Run(name, func(t *testing.T) {
				steps := strings.Join(build(data), "")
				if strings.Contains(steps, `"caCert":`) || strings.Contains(steps, "/tmp/agent-ca.pem") {
					t.Errorf("public-upstream detection must not inherit the agent CA: %s", steps)
				}
				if !strings.Contains(steps, "public-upstream.example.com") {
					t.Errorf("expected detection to use its public endpoint override: %s", steps)
				}
			})
		}
	})
}

func TestBuildThreatDetectionWorkflowDataPropagatesImageOverrides(t *testing.T) {
	images := map[string]string{
		awfImageRoleSquid:    "mirror.example.com/awf/squid:v1@sha256:" + strings.Repeat("a", 64),
		awfImageRoleAgent:    "mirror.example.com/awf/agent:v1@sha256:" + strings.Repeat("b", 64),
		awfImageRoleAPIProxy: "mirror.example.com/awf/api-proxy:v1@sha256:" + strings.Repeat("c", 64),
	}
	containerPins := map[string]string{
		"ghcr.io/github/gh-aw-firewall/squid:v1": images[awfImageRoleSquid],
	}
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				Type:   SandboxTypeAWF,
				Images: images,
			},
		},
	}
	pins := actionPinServices{containers: containerPins}

	detectionData := newDetectionBase(data, "", pins)

	for role, image := range images {
		if detectionData.Sandbox().Agent.Images[role] != image {
			t.Errorf("detection image %q = %q, want %q", role, detectionData.Sandbox().Agent.Images[role], image)
		}
	}
	for source, target := range containerPins {
		if detectionData.ContainerPinMappings()[source] != target {
			t.Errorf("detection container pin %q = %q, want %q", source, detectionData.ContainerPinMappings()[source], target)
		}
	}

	const source = "ghcr.io/github/gh-aw-firewall/squid:v1"
	want := images[awfImageRoleSquid]
	images[awfImageRoleSquid] = "changed"
	containerPins[source] = "changed"
	assert.Equal(t, want, detectionData.Sandbox().Agent.Images[awfImageRoleSquid])
	assert.Equal(t, want, detectionData.ContainerPinMappings()[source])
}

func TestBuildThreatDetectionWorkflowDataPropagatesModelCosts(t *testing.T) {
	modelCostOverrides := map[string]any{
		"providers": map[string]any{
			"openai": map[string]any{
				"models": map[string]any{
					"authored-model": map[string]any{"cost": map[string]any{"input": "0"}},
				},
			},
		},
	}
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "codex"},
		ModelPolicy: modelpolicy.Resolved{
			Costs: modelCostOverrides,
		},
	}

	detectionData := newDetectionBase(data, "", actionPinServices{})
	if !reflect.DeepEqual(detectionData.ModelPolicy().Costs, modelCostOverrides) {
		t.Fatal("detection workflow should inherit authored model cost overrides")
	}
	if got := extractModelCostProviders(detectionData); !reflect.DeepEqual(got, modelCostOverrides["providers"]) {
		t.Fatalf("detection proxy providers = %#v, want authored overrides %#v", got, modelCostOverrides["providers"])
	}

	withoutCosts := newDetectionBase(&WorkflowData{
		Engine: &EngineConfig{ID: "codex"},
	}, "", actionPinServices{})
	if got := extractModelCostProviders(withoutCosts); got != nil {
		t.Fatalf("absent model costs must not become proxy providers: %#v", got)
	}
}

func TestBuildPullAWFContainersStepUsesSandboxAgentImages(t *testing.T) {
	compiler := newJobBuilderCompiler()
	mirrorRegistry := "mirror.example.com/awf/"
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				Type: SandboxTypeAWF,
				Images: map[string]string{
					awfImageRoleSquid:    mirrorRegistry + "squid:v1@sha256:" + strings.Repeat("a", 64),
					awfImageRoleAgent:    mirrorRegistry + "agent:v1@sha256:" + strings.Repeat("b", 64),
					awfImageRoleAPIProxy: mirrorRegistry + "api-proxy:v1@sha256:" + strings.Repeat("c", 64),
				},
			},
		},
	}

	steps := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, data))

	if !strings.Contains(steps, mirrorRegistry) {
		t.Errorf("expected detection pull step to use sandbox.agent.images overrides; got:\n%s", steps)
	}
	if strings.Contains(steps, constants.DefaultFirewallRegistry) {
		t.Errorf("expected detection pull step not to use default AWF registry; got:\n%s", steps)
	}
}

func TestBuildPullAWFContainersStepUsesContainerPinMappings(t *testing.T) {
	compiler := newJobBuilderCompiler()
	source := constants.DefaultFirewallRegistry + "/squid:1.2.3"
	target := "mirror.example.com/awf/squid:1.2.3@sha256:" + strings.Repeat("a", 64)
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				Type:    SandboxTypeAWF,
				Version: "v1.2.3",
			},
		},
	}
	pins := actionPinServices{containers: map[string]string{
		source: target,
	}}

	compiler.settings.repositoryPins.containers = pins.containers
	steps := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, data))

	if !strings.Contains(steps, target) {
		t.Errorf("expected detection pull step to use container_pins mapping %q; got:\n%s", target, steps)
	}
	if strings.Contains(steps, source) {
		t.Errorf("expected detection pull step not to use mapped source image %q; got:\n%s", source, steps)
	}
}

func TestBuildThreatDetectionAWFConfigUsesContainerPinMappings(t *testing.T) {
	const version = "1.2.3"
	containerPins := map[string]string{}
	expectedImages := map[string]string{}
	for i, role := range []string{awfImageRoleSquid, awfImageRoleAgent, awfImageRoleAPIProxy} {
		source := defaultAWFImageForRole(role, version)
		target := "mirror.example.com/awf/" + strings.TrimPrefix(source, constants.DefaultFirewallRegistry+"/") +
			"@sha256:" + strings.Repeat(string(rune('a'+i)), 64)
		containerPins[source] = target
		expectedImages[role] = target
	}
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true, Version: version},
		},
	}
	pins := actionPinServices{containers: containerPins}

	data.Sandbox.Agent = &AgentSandboxConfig{Args: []string{"--legacy-security", "--dns-over-https"}}
	require.Contains(t, requiredAWFImageRoles(pins.settings(data)), awfImageRoleDohProxy)
	configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
		EngineName:     "copilot",
		AllowedDomains: "github.com",
		Run:            newDetectionBase(data, "", pins),
	})
	if err != nil {
		t.Fatalf("BuildAWFConfigJSON() error = %v", err)
	}

	var config struct {
		Container AWFContainerConfig `json:"container"`
	}
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		t.Fatalf("unmarshal AWF config: %v", err)
	}
	if config.Container.ImageTag != "" {
		t.Errorf("detection imageTag = %q, want empty when mapped images are emitted", config.Container.ImageTag)
	}
	require.NotContains(t, config.Container.Images, awfImageRoleDohProxy)
	for role, target := range expectedImages {
		if config.Container.Images[role] != target {
			t.Errorf("detection runtime image %q = %q, want %q", role, config.Container.Images[role], target)
		}
	}
	if strings.Contains(configJSON, constants.DefaultFirewallRegistry) {
		t.Errorf("detection AWF config must not use the default registry when all required roles are mapped: %s", configJSON)
	}
}

func TestBuildThreatDetectionContainerImagesRequiresPinnedOptionalRoles(t *testing.T) {
	const version = "1.2.3"
	data := &WorkflowData{
		Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true, Version: version},
		},
		Runner: runner.Config{Topology: runner.TopologyArcDind},
	}
	pins := actionPinServices{containers: map[string]string{
		defaultAWFImageForRole(awfImageRoleSquid, version): "mirror.example.com/awf/squid:" + version +
			"@sha256:" + strings.Repeat("a", 64),
	}}

	if images := buildThreatDetectionContainerImagesWithPins(newDetectionBase(data, "", pins), pins); images != nil {
		t.Errorf("got %v, want nil for unpinned buildTools role", images)
	}
}

func TestBuildPullAWFContainersStepPropagatesRunnerTopology(t *testing.T) {
	compiler := newJobBuilderCompiler()
	buildToolsImagePrefix := constants.DefaultFirewallRegistry + "/build-tools:"

	t.Run("arc-dind includes build-tools image", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			Runner: runner.Config{Topology: runner.TopologyArcDind},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		stepsString := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, data))

		if !strings.Contains(stepsString, buildToolsImagePrefix) {
			t.Errorf("expected build-tools image prefix %q in detection pull step for arc-dind;\ngot:\n%s", buildToolsImagePrefix, stepsString)
		}
	})

	t.Run("non-arc-dind excludes build-tools image", func(t *testing.T) {
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		stepsString := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, data))

		if strings.Contains(stepsString, buildToolsImagePrefix) {
			t.Errorf("did not expect build-tools image prefix %q in detection pull step without arc-dind;\ngot:\n%s", buildToolsImagePrefix, stepsString)
		}
	})

	t.Run("permissions do not change pulled images", func(t *testing.T) {
		baseData := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}
		withPermissions := &WorkflowData{
			Engine:      &EngineConfig{ID: ResolveEngineID(baseData)},
			SafeOutputs: baseData.SafeOutputs,
			Permissions: permissions.NewContentsRead(),
		}

		baseSteps := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, baseData))
		permissionSteps := renderedSharedStep(compiler.buildPullAWFContainersStep(compiler.engines, withPermissions))

		if permissionSteps != baseSteps {
			t.Errorf("expected detection pull step to ignore permissions when collecting images;\nwithout permissions:\n%s\nwith permissions:\n%s", baseSteps, permissionSteps)
		}
	})
}
