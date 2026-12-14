//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	yamlv3 "go.yaml.in/yaml/v3"
)

func TestConclusionWarnsWhenDetectionHasNoVerdict(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}
	steps := strings.Join(compiler.buildConclusionSetupSteps(data), "")
	for _, want := range []string{
		"Warn if threat detection produced no verdict",
		"if: always() && needs.detection.result != 'skipped'",
		"needs.detection.outputs.detection_reason == 'agent_failure'",
		"needs.detection.outputs.detection_reason == 'parse_error'",
		"needs.detection.outputs.detection_conclusion == ''",
		"::warning::Threat detection produced no security verdict.",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("expected conclusion steps to contain %q", want)
		}
		data.SafeOutputs.AddComments = &AddCommentsConfig{}
		data.Slices.ActivationFeedback.StatusComment.Mode = activationfeedback.StatusCommentEnabled
		job, err := compiler.buildConclusionJob(data, "agent", []string{"add_comment"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(job.If, "!(needs.add_comment.outputs.comment_id) || needs.detection.result != 'skipped'") {
			t.Fatal("missing verdict must allow conclusion even after publishing a comment")
		}
		if !strings.Contains(strings.Join(job.Steps, ""), "if: always() && !(needs.add_comment.outputs.comment_id)") {
			t.Fatal("status-comment update must still suppress duplicate comments")
		}
	}
	data.SafeOutputs.ThreatDetection = nil
	steps = strings.Join(compiler.buildConclusionSetupSteps(data), "")
	if strings.Contains(steps, "Warn if threat detection produced no verdict") {
		t.Error("disabled detection must not produce a missing-verdict warning")
	}
	if strings.Contains(steps, "Report quota-blocked threat detection") {
		t.Error("disabled detection must not produce a quota-blocked report")
	}
}

// TestConclusionReportsQuotaBlockedDetection verifies that a detection deferred by
// GitHub API quota exhaustion reaches the final summary as an explicit, non-passing
// outcome without making further API calls.
func TestConclusionReportsQuotaBlockedDetection(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}
	steps := strings.Join(compiler.buildConclusionSetupSteps(data), "")
	for _, want := range []string{
		"- name: Report quota-blocked threat detection",
		"if: always() && needs.detection.outputs.detection_reason == 'github_api_quota_exhausted'",
		"::warning::GitHub API quota exhausted: threat detection was deferred and is not a security pass.",
		"### GitHub API quota exhausted",
		">> \"$GITHUB_STEP_SUMMARY\"",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("expected conclusion steps to contain %q", want)
		}
	}
}

// TestBuildDetectionEngineExecutionStepPropagatesAPITarget verifies that when engine.api-target
// is configured on the main engine, the threat detection AWF invocation also receives
// --copilot-api-target and the GHE domains in --allow-domains.
// Regression test for: Threat detection AWF run missing --copilot-api-target on data residency.
func TestBuildDetectionEngineExecutionStepPropagatesAPITarget(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name             string
		data             *WorkflowData
		expectedTarget   string
		unexpectedTarget string
	}{
		{
			name: "api-target from main engine config is propagated to detection step",
			data: &WorkflowData{

				EngineConfig: &EngineConfig{
					ID:        "copilot",
					APITarget: "copilot-api.contoso-aw.ghe.com",
				},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			expectedTarget: "copilot-api.contoso-aw.ghe.com",
		},
		{
			name: "api-target inherited when threat detection has its own engine config without api-target",
			data: &WorkflowData{

				EngineConfig: &EngineConfig{
					ID:        "copilot",
					APITarget: "api.acme.ghe.com",
				},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						Model: "gpt-4",
						EngineConfig: &EngineConfig{
							ID: "copilot",
							// No APITarget set - should be inherited from main engine config
						},
					},
				},
			},
			expectedTarget: "api.acme.ghe.com",
		},
		{
			name: "detection engine config api-target takes precedence over main engine config",
			data: &WorkflowData{

				EngineConfig: &EngineConfig{
					ID:        "copilot",
					APITarget: "api.acme.ghe.com",
				},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{
							ID:        "copilot",
							APITarget: "api.custom-detection.ghe.com",
						},
					},
				},
			},
			expectedTarget:   "api.custom-detection.ghe.com",
			unexpectedTarget: "api.acme.ghe.com",
		},
		{
			name: "no api-target when main engine config has none",
			data: &WorkflowData{

				EngineConfig: &EngineConfig{
					ID: "copilot",
				},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps := compiler.buildDetectionEngineExecutionStep(tt.data)

			if len(steps) == 0 {
				t.Fatal("Expected non-empty steps")
			}

			allSteps := strings.Join(steps, "")

			if tt.expectedTarget != "" {
				// With config file support, copilot API target is in the JSON config
				if !strings.Contains(allSteps, `\"copilot\"`) {
					t.Errorf("Expected detection steps to contain copilot target in config JSON.\nGenerated steps:\n%s", allSteps)
				}
				if !strings.Contains(allSteps, tt.expectedTarget) {
					t.Errorf("Expected detection steps to contain api-target %q.\nGenerated steps:\n%s", tt.expectedTarget, allSteps)
				}
			}

			if tt.unexpectedTarget != "" {
				if strings.Contains(allSteps, tt.unexpectedTarget) {
					t.Errorf("Expected detection steps to NOT contain api-target %q, but found it.\nGenerated steps:\n%s", tt.unexpectedTarget, allSteps)
				}
			}
		})
	}
}

func TestBuildDetectionEngineExecutionStepDoesNotInheritBYOKProviderHost(t *testing.T) {
	compiler := NewCompiler()
	const providerHost = "llm.corp.example.com"
	for _, baseURL := range []string{"", "${{ secrets.PROVIDER_BASE_URL }}", "https://llm.corp.example.com/v1"} {
		for name, build := range map[string]func(*WorkflowData) []string{
			"inline":  compiler.buildDetectionEngineExecutionStep,
			"bundled": compiler.buildExternalDetectorExecutionStep,
		} {
			t.Run(name+"/"+baseURL, func(t *testing.T) {
				data := &WorkflowData{

					EngineConfig: &EngineConfig{ID: "copilot", Env: map[string]string{}},
					SafeOutputs:  &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
					Slices: FeatureSlices{
						Network:        NetworkPermissions{Allowed: []string{"defaults", providerHost}},
						WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): name == "bundled"}},
					},
				}
				if baseURL != "" {
					data.EngineConfig.Env[constants.CopilotProviderBaseURL] = baseURL
				}
				command := strings.Join(build(data), "")
				for _, rule := range firewallDomainRules(t, command, "allowDomains") {
					if awfDomainAllowsHost(rule, providerHost) {
						t.Errorf("main-agent BYOK grant must not allow detector access via %q", rule)
					}
				}
				if baseURL != "" && !strings.Contains(command, baseURL) {
					t.Error("BYOK inference configuration must remain available to the proxy")
				}
			})
		}
	}
}

func TestBuildDetectionEngineExecutionStepEmitsNodeSetupForCopilot(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name                string
		data                *WorkflowData
		expectedInstallStep string
	}{
		{
			name: "copilot main engine emits Setup Node.js once before install",
			data: &WorkflowData{
				EngineConfig: &EngineConfig{ID: "copilot"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			expectedInstallStep: "Install GitHub Copilot CLI",
		},
		{
			name: "copilot via threat-detection engine override emits Setup Node.js once",
			data: &WorkflowData{
				EngineConfig: &EngineConfig{ID: "claude"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{
							ID: "copilot",
						},
					},
				},
			},
			expectedInstallStep: "Install GitHub Copilot CLI",
		},
		{
			name: "claude main engine already bundles Setup Node.js — no duplicate",
			data: &WorkflowData{
				EngineConfig: &EngineConfig{ID: "claude"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			expectedInstallStep: "Install Claude Code CLI",
		},
		{
			name: "codex main engine already bundles Setup Node.js — no duplicate",
			data: &WorkflowData{
				EngineConfig: &EngineConfig{ID: "codex"},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			},
			expectedInstallStep: "Install Codex CLI",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps := compiler.buildDetectionEngineExecutionStep(tt.data)
			if len(steps) == 0 {
				t.Fatal("expected non-empty steps")
			}
			s := strings.Join(steps, "")

			if c := strings.Count(s, "- name: Setup Node.js"); c != 1 {
				t.Errorf("want exactly one Setup Node.js, got %d.\n%s", c, s)
			}

			nodeIdx := strings.Index(s, "- name: Setup Node.js")
			installIdx := strings.Index(s, "- name: "+tt.expectedInstallStep)
			if installIdx == -1 {
				t.Fatalf("missing %q step in:\n%s", tt.expectedInstallStep, s)
			}
			if nodeIdx > installIdx {
				t.Errorf("Setup Node.js (at %d) must precede %q (at %d)", nodeIdx, tt.expectedInstallStep, installIdx)
			}
		})
	}
}

func TestBuildDetectionEngineExecutionStepHonorsNodeActionOverride(t *testing.T) {
	compiler := NewCompiler()
	const customRef = "myorg/myrepo/.github/actions/setup-node@main"

	for _, engineID := range []string{"copilot", "claude", "codex"} {
		t.Run(engineID, func(t *testing.T) {
			data := &WorkflowData{
				EngineConfig: &EngineConfig{ID: engineID},
				Slices:       FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/myrepo/.github/actions/setup-node", ActionVersion: "main"}}}},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			}
			s := strings.Join(compiler.buildDetectionEngineExecutionStep(data), "")
			if c := strings.Count(s, "- name: Setup Node.js"); c != 1 {
				t.Fatalf("want exactly one Setup Node.js, got %d.\n%s", c, s)
			}
			if !strings.Contains(s, "uses: "+customRef) {
				t.Errorf("expected Setup Node.js to use %q, got:\n%s", customRef, s)
			}
			if strings.Contains(s, "uses: actions/setup-node@") {
				t.Errorf("expected no default actions/setup-node reference, got:\n%s", s)
			}
		})
	}
}

func TestBuildDetectionEngineExecutionStepHonorsNodeVersion(t *testing.T) {
	compiler := NewCompiler()
	for _, engineID := range []string{"copilot", "claude", "codex"} {
		t.Run(engineID, func(t *testing.T) {
			data := &WorkflowData{
				EngineConfig: &EngineConfig{ID: engineID},
				Slices:       FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Version: "24.21.0"}}}},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
			}
			steps := strings.Join(compiler.buildDetectionEngineExecutionStep(data), "")
			if count := strings.Count(steps, "- name: Setup Node.js"); count != 1 {
				t.Fatalf("expected one Setup Node.js step, got %d:\n%s", count, steps)
			}
			if !strings.Contains(steps, "node-version: '24.21.0'") {
				t.Errorf("expected pinned Node version in detection steps:\n%s", steps)
			}
		})
	}
}

func TestBundledDetectorKeepsMainNodePinWhenImportOmitsVersion(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "codex"},
		SafeOutputs:  &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		Slices: FeatureSlices{Runtimes: runtimes.Resolve(
			runtimes.Config{Entries: map[string]runtimes.Entry{"node": {Version: "22.13.0"}}},
			[]runtimes.Config{{Entries: map[string]runtimes.Entry{"node": {Cooldown: new(false)}}}},
		)},
	}
	for name, build := range map[string]func(*WorkflowData) []string{
		"inline":   compiler.buildDetectionEngineExecutionStep,
		"external": compiler.buildInstallDetectionEngineForExternalDetectorStep,
	} {
		if !strings.Contains(strings.Join(build(data), ""), "node-version: '22.13.0'") {
			t.Errorf("%s detector lost the main Node pin", name)
		}
	}
}

func TestGenerateNodeJsSetupStepForWorkflow(t *testing.T) {
	defaultStep := strings.Join(GenerateNodeJsSetupStep(), "\n")

	tests := []struct {
		name         string
		data         *WorkflowData
		expectedUses string
		version      string
	}{
		{
			name:         "nil data uses default",
			data:         nil,
			expectedUses: "uses: " + getActionPin("actions/setup-node"),
			version:      string(constants.DefaultNodeVersion),
		},
		{
			name:         "merged runtime override",
			data:         &WorkflowData{Slices: FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/setup-node", ActionVersion: "v1", Version: "24.21.0"}}}}},
			expectedUses: "uses: myorg/setup-node@v1",
			version:      "24.21.0",
		},
		{
			name:         "configured action version override",
			data:         &WorkflowData{Slices: FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionVersion: "v6.0.0"}}}}},
			expectedUses: "uses: actions/setup-node@v6.0.0",
			version:      string(constants.DefaultNodeVersion),
		},
		{
			name: "merged node entry without action override supersedes main override",
			data: &WorkflowData{
				Slices: FeatureSlices{Runtimes: runtimes.Resolved{Main: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/setup-node", ActionVersion: "v2", Version: "22.13.0"}}, Merged: map[string]runtimes.Entry{"node": {Version: "22"}}}},
			},
			expectedUses: "uses: " + getActionPin("actions/setup-node"),
			version:      "22",
		},
		{
			name: "merged node entry without version supersedes main override",
			data: &WorkflowData{
				Slices: FeatureSlices{Runtimes: runtimes.Resolved{Main: map[string]runtimes.Entry{"node": {Version: "22.13.0"}}, Merged: map[string]runtimes.Entry{"node": {ActionVersion: "v7"}}}},
			},
			expectedUses: "uses: " + getActionPin("actions/setup-node"),
			version:      string(constants.DefaultNodeVersion),
		},
		{
			name:         "omitted version uses default",
			data:         &WorkflowData{Slices: FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {}}}}},
			expectedUses: "uses: " + getActionPin("actions/setup-node"),
			version:      string(constants.DefaultNodeVersion),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agentStep := strings.Join(generateNodeJsSetupStep(tt.data), "\n")
			if !strings.Contains(agentStep, "node-version: '"+tt.version+"'") {
				t.Errorf("expected Node version %q in agent setup step:\n%s", tt.version, agentStep)
			}
			data := tt.data
			if data == nil {
				data = &WorkflowData{}
			}
			installSteps := NewClaudeEngine().GetInstallationSteps(NewMainEngineRun(data))
			installStep := strings.Join(installSteps[0], "\n")
			if !strings.Contains(installStep, "node-version: '"+tt.version+"'") {
				t.Errorf("expected Node version %q in Claude installation step:\n%s", tt.version, installStep)
			}
			step := strings.Join(generateNodeJsSetupStepForWorkflow(tt.data), "\n")
			if !strings.Contains(step, tt.expectedUses) {
				t.Errorf("expected %q in step:\n%s", tt.expectedUses, step)
			}
			if !strings.Contains(step, "node-version: '"+tt.version+"'") {
				t.Errorf("expected Node version %q in step:\n%s", tt.version, step)
			}
			if tt.data == nil && step != defaultStep {
				t.Errorf("expected default step, got:\n%s", step)
			}
		})
	}
}

func TestEngineInstallationStepsHonorNodeRuntimeOverrides(t *testing.T) {
	tests := []struct {
		name            string
		getSteps        func(*EngineRun) []GitHubActionStep
		expectNodeSetup bool
	}{
		{name: "Claude", getSteps: NewClaudeEngine().GetInstallationSteps, expectNodeSetup: true},
		{name: "Codex", getSteps: NewCodexEngine().GetInstallationSteps, expectNodeSetup: true},
		{name: "Gemini", getSteps: NewGeminiEngine().GetInstallationSteps, expectNodeSetup: true},
		{name: "Pi", getSteps: NewPiEngine().GetInstallationSteps, expectNodeSetup: true},
		{name: "Copilot", getSteps: NewCopilotEngine().GetInstallationSteps},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				Name:   tt.name,
				Slices: FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {ActionRepo: "myorg/setup-node", ActionVersion: "v1", Version: "24.22.1"}}}},
			}
			steps := tt.getSteps(NewMainEngineRun(data))

			var setupNodeStep GitHubActionStep
			for _, step := range steps {
				if extractStepName(strings.Join(step, "\n")) == "Setup Node.js" {
					setupNodeStep = step
					break
				}
			}

			if !tt.expectNodeSetup {
				if setupNodeStep != nil {
					t.Fatalf("unexpected Setup Node.js step:\n%s", strings.Join(setupNodeStep, "\n"))
				}
				if len(steps) == 0 || !strings.Contains(strings.Join(steps[0], "\n"), "Install GitHub Copilot CLI") {
					t.Fatalf("Copilot installer step was not preserved:\n%s", strings.Join(flattenSteps(steps), "\n"))
				}
				if strings.Contains(strings.Join(flattenSteps(steps), "\n"), "myorg/setup-node@v1") {
					t.Fatalf("unrelated Copilot installer step was rewritten with the Node action override:\n%s", strings.Join(flattenSteps(steps), "\n"))
				}
				return
			}

			if setupNodeStep == nil {
				t.Fatalf("Setup Node.js step not found:\n%s", strings.Join(flattenSteps(steps), "\n"))
			}
			nodeSetup := strings.Join(setupNodeStep, "\n")
			if !strings.Contains(nodeSetup, "uses: myorg/setup-node@v1") {
				t.Errorf("expected Node action override in engine installation:\n%s", nodeSetup)
			}
			if !strings.Contains(nodeSetup, "node-version: '24.22.1'") {
				t.Errorf("expected Node version override in engine installation:\n%s", nodeSetup)
			}
		})
	}
}

func TestRewriteNodeSetupStepSafelySerializesNodeVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    string
	}{
		{
			name:    "embedded quote stays in scalar",
			version: "24' }} evil: true #",
			want:    "24' }} evil: true #",
		},
		{
			name:    "control character is ignored",
			version: "24\n  evil: true #",
			want:    string(constants.DefaultNodeVersion),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step := generateNodeJsSetupStep(&WorkflowData{Slices: FeatureSlices{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Version: tt.version}}}}})
			var workflow struct {
				Steps []struct {
					Name string         `yaml:"name"`
					Uses string         `yaml:"uses"`
					With map[string]any `yaml:"with"`
				} `yaml:"steps"`
			}
			var document strings.Builder
			document.WriteString("steps:\n")
			for _, line := range step {
				document.WriteString("  ")
				document.WriteString(strings.TrimPrefix(line, "      "))
				document.WriteByte('\n')
			}
			decoder := yamlv3.NewDecoder(strings.NewReader(document.String()))
			decoder.KnownFields(true)
			if err := decoder.Decode(&workflow); err != nil {
				t.Fatalf("generated setup step is not valid YAML: %v\n%s", err, document.String())
			}
			if len(workflow.Steps) != 1 {
				t.Fatalf("expected one Setup Node.js step, got %d", len(workflow.Steps))
			}
			if got := workflow.Steps[0].With["node-version"]; got != tt.want {
				t.Errorf("node-version = %#v, want %q", got, tt.want)
			}
		})
	}
}

func TestInstallStepsContainNodeSetup(t *testing.T) {
	tests := []struct {
		name     string
		steps    []GitHubActionStep
		expected bool
	}{
		{
			name:     "empty input",
			steps:    nil,
			expected: false,
		},
		{
			name:     "canonical setup-node step from GenerateNodeJsSetupStep",
			steps:    []GitHubActionStep{GenerateNodeJsSetupStep()},
			expected: true,
		},
		{
			name: "install-only step without node setup",
			steps: []GitHubActionStep{
				{"      - name: Install Some CLI", "        run: npm install -g some-cli"},
			},
			expected: false,
		},
		{
			name: "setup-node preceded by unrelated step",
			steps: []GitHubActionStep{
				{"      - name: Checkout", "        uses: actions/checkout@v4"},
				GenerateNodeJsSetupStep(),
			},
			expected: true,
		},
		{
			name: "differently indented setup-node (extractStepName whitespace tolerance)",
			steps: []GitHubActionStep{
				{"    - name: Setup Node.js", "      uses: actions/setup-node@v4"},
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := installStepsContainNodeSetup(tt.steps)
			if got != tt.expected {
				t.Errorf("installStepsContainNodeSetup() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestBuildDetectionEngineExecutionStepPropagatesHarnessScriptOverride(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{
				EngineConfig: &EngineConfig{
					ID:            "copilot",
					HarnessScript: "custom_copilot_harness.cjs",
				},
			},
		},
	}

	steps := compiler.buildDetectionEngineExecutionStep(data)
	if len(steps) == 0 {
		t.Fatal("expected non-empty steps")
	}

	s := strings.Join(steps, "")

	if !strings.Contains(s, "custom_copilot_harness.cjs") {
		t.Errorf("expected custom harness script in detection steps, got:\n%s", s)
	}
	if strings.Contains(s, "actions/copilot_harness.cjs") {
		t.Errorf("expected default harness to be replaced by custom override, got:\n%s", s)
	}
}

func TestBuildDetectionEngineExecutionStepUsesExplicitCopilotForPi(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{

		Slices: FeatureSlices{WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": false}}},
		EngineConfig: &EngineConfig{
			ID: "pi",
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{EngineConfig: &EngineConfig{ID: "copilot"}},
		},
	}

	steps := compiler.buildDetectionEngineExecutionStep(data)
	if len(steps) == 0 {
		t.Fatal("expected non-empty steps")
	}

	rendered := strings.Join(steps, "")
	if !strings.Contains(rendered, "Install GitHub Copilot CLI") {
		t.Fatal("expected detection steps to include the Copilot install step for pi workflows")
	}
	if strings.Contains(rendered, "Install Pi CLI") {
		t.Fatal("expected detection steps to avoid Pi install step")
	}
}

// TestBuildDetectionEngineExecutionStepArcDindTopology verifies that the detection job
// correctly propagates arc-dind runner topology from the main workflow data.
// Regression: before the fix, RunnerConfig was not propagated to threatDetectionData,
// so isArcDindTopology(threatDetectionData) was always false — the Copilot staging step
// was never emitted and the engine was spawned as /usr/local/bin/copilot (ENOENT inside
// the AWF chroot which uses the dind daemon's filesystem).
func TestBuildDetectionEngineExecutionStepArcDindTopology(t *testing.T) {
	compiler := NewCompiler()

	t.Run("arc-dind: emits daemon-visible staging step and uses RUNNER_TEMP copilot path", func(t *testing.T) {
		data := &WorkflowData{
			EngineConfig: &EngineConfig{ID: "copilot"},
			Slices:       FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := compiler.buildDetectionEngineExecutionStep(data)
		if len(steps) == 0 {
			t.Fatal("expected non-empty steps")
		}
		allSteps := strings.Join(steps, "")

		// The staging step copies the Copilot CLI to a daemon-visible path.
		if !strings.Contains(allSteps, "Copy Copilot CLI to daemon-visible path") {
			t.Errorf("expected 'Copy Copilot CLI to daemon-visible path' step in detection job for arc-dind;\ngot:\n%s", allSteps)
		}

		// The copilot_harness.cjs invocation must use the daemon-visible path specifically.
		// Note: constants.GhAwRootDirShell+"/bin/copilot" also appears in the staging step's
		// copy command ("cp /usr/local/bin/copilot ..."), so checking the harness line
		// directly avoids a false positive from the staging step.
		harnessArcDindPath := `copilot_harness.cjs" "` + constants.GhAwRootDirShell + `/bin/copilot"`
		if !strings.Contains(allSteps, harnessArcDindPath) {
			t.Errorf("expected copilot_harness.cjs to be invoked with daemon-visible path %q for arc-dind;\ngot:\n%s", harnessArcDindPath, allSteps)
		}
		if strings.Contains(allSteps, `copilot_harness.cjs" `+constants.CopilotBinaryPath) {
			t.Errorf("copilot_harness.cjs must NOT be invoked with %q for arc-dind (ENOENT inside chroot);\ngot:\n%s", constants.CopilotBinaryPath, allSteps)
		}
	})

	t.Run("non-arc-dind: resolves activated Copilot CLI binary", func(t *testing.T) {
		data := &WorkflowData{
			EngineConfig: &EngineConfig{ID: "copilot"},
			// Slices.Runner is zero → default topology
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := compiler.buildDetectionEngineExecutionStep(data)
		if len(steps) == 0 {
			t.Fatal("expected non-empty steps")
		}
		allSteps := strings.Join(steps, "")

		// No daemon-visible staging step for standard runners.
		if strings.Contains(allSteps, "Copy Copilot CLI to daemon-visible path") {
			t.Errorf("unexpected 'Copy Copilot CLI to daemon-visible path' step for non-arc-dind detection job;\ngot:\n%s", allSteps)
		}

		if !strings.Contains(allSteps, `GH_AW_COPILOT_SRC="$(command -v copilot 2>/dev/null || true)"`) {
			t.Errorf("expected detection execution to resolve the activated Copilot CLI binary;\ngot:\n%s", allSteps)
		}
		if !strings.Contains(allSteps, `cp "$GH_AW_COPILOT_SRC" "$GH_AW_COPILOT_BIN"`) {
			t.Errorf("expected detection execution to stage the Copilot CLI binary in its mounted directory;\ngot:\n%s", allSteps)
		}
		mountedCopilotPath := `copilot_harness.cjs" "` + constants.GhAwRootDirShell + `/bin/copilot"`
		if !strings.Contains(allSteps, mountedCopilotPath) {
			t.Errorf("expected detection harness to use mounted Copilot CLI path %q;\ngot:\n%s", mountedCopilotPath, allSteps)
		}
		if strings.Contains(allSteps, `copilot_harness.cjs" `+constants.CopilotBinaryPath) {
			t.Errorf("expected detection harness to avoid fixed path %q;\ngot:\n%s", constants.CopilotBinaryPath, allSteps)
		}
	})
}

// TestBuildDetectionEngineExecutionStepPropagatesModelMappings verifies that the
// model aliases from the main WorkflowData are propagated to the threat detection
// WorkflowData so the detection awf-config.json includes the apiProxy.models alias map.
// Without this, copilot_harness.cjs cannot resolve alias model names (e.g. "small")
// to concrete ids before spawning the Copilot CLI in the detection job.
func TestBuildDetectionEngineExecutionStepPropagatesModelMappings(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{

		Model: "small",
		EngineConfig: &EngineConfig{
			ID: "copilot",
		},
		Slices: FeatureSlices{
			ModelPolicy: modelpolicy.Resolved{
				Aliases: map[string][]string{
					"small": {"mini"},
					"mini":  {"copilot/claude-haiku-4.5"},
				},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildDetectionEngineExecutionStep(data)
	if len(steps) == 0 {
		t.Fatal("expected non-empty detection steps")
	}

	allSteps := strings.Join(steps, "")

	// The awf-config.json shell command embeds the JSON with escaped quotes (\"key\").
	// Search for the plain key names as substrings: they appear inside \"small\" etc.
	// Both entries must be present in the models section so copilot_harness.cjs can resolve
	// the alias chain small → mini → copilot/claude-haiku-4.5.
	if !strings.Contains(allSteps, "models") {
		t.Errorf("expected detection awf-config.json to contain a models section; got:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "small") {
		t.Errorf("expected detection awf-config.json to contain model alias 'small'; got:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "mini") {
		t.Errorf("expected detection awf-config.json to contain model alias 'mini'; got:\n%s", allSteps)
	}
}

func TestBuildDetectionEngineExecutionStepPropagatesModelCostsProviders(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{

		Model: "accounts/fireworks/models/minimax-m3",
		EngineConfig: &EngineConfig{
			ID: "claude",
		},
		Slices: FeatureSlices{
			Network: NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true, Version: string(constants.AWFAPIProxyProvidersMinVersion)},
			},
			Sandbox: SandboxConfig{
				Agent: &AgentSandboxConfig{
					Version: string(constants.AWFAPIProxyProvidersMinVersion),
				},
			},
			ModelPolicy: modelpolicy.Resolved{
				Costs: map[string]any{
					"providers": map[string]any{
						"anthropic": map[string]any{
							"models": map[string]any{
								"accounts/fireworks/models/minimax-m3": map[string]any{
									"cost": map[string]any{
										"input":  "3e-07",
										"output": "1.5e-06",
									},
								},
							},
						},
					},
				},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildDetectionEngineExecutionStep(data)
	if len(steps) == 0 {
		t.Fatal("expected non-empty detection steps")
	}

	allSteps := strings.Join(steps, "")

	if !strings.Contains(allSteps, "providers") {
		t.Errorf("expected detection awf-config.json to contain apiProxy.providers; got:\n%s", allSteps)
	}
	if !strings.Contains(allSteps, "accounts/fireworks/models/minimax-m3") {
		t.Errorf("expected detection awf-config.json to contain custom model pricing key; got:\n%s", allSteps)
	}
}

// compileClaudeOnCopilotDetectionWorkflow compiles a workflow shaped like
// daily-byok-ollama-test: a Copilot agent whose threat detection runs Claude on
// the GitHub (Copilot) provider. externalDetector selects the external
// threat-detect path (gh-aw-detection: true) or inline detection.
func compileClaudeOnCopilotDetectionWorkflow(t *testing.T, externalDetector bool) string {
	t.Helper()
	workflowPath := filepath.Join(t.TempDir(), "claude-detection.md")
	content := fmt.Sprintf(`---
on:
  workflow_dispatch:
permissions:
  contents: read
  issues: read
engine:
  id: copilot
strict: true
safe-outputs:
  threat-detection:
    engine:
      id: claude
      model-provider: github
      model: claude-haiku-4.5
  create-issue:
features:
  gh-aw-detection: %t
sandbox:
  agent:
    id: awf
---
Test workflow.
`, externalDetector)
	if err := os.WriteFile(workflowPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := NewCompiler().CompileWorkflow(workflowPath); err != nil {
		t.Fatal(err)
	}
	result, err := os.ReadFile(strings.TrimSuffix(workflowPath, ".md") + ".lock.yml")
	if err != nil {
		t.Fatal(err)
	}
	detection := extractJobSection(string(result), "detection")
	if detection == "" {
		t.Fatal("detection job missing")
	}
	return detection
}

func TestDetectionClaudeNonAnthropicProviderUsesAPIProxyGateway(t *testing.T) {
	for _, tt := range []struct {
		name             string
		externalDetector bool
	}{
		{name: "inline detection", externalDetector: false},
		{name: "external threat-detect", externalDetector: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			detection := compileClaudeOnCopilotDetectionWorkflow(t, tt.externalDetector)
			if !strings.Contains(detection, "ANTHROPIC_BASE_URL: http://api-proxy:10002\n") {
				t.Fatalf("expected detection job to set ANTHROPIC_BASE_URL to the api-proxy gateway.\nDetection job:\n%s", detection)
			}
			if strings.Contains(detection, "host.docker.internal:10002") {
				t.Fatal("detection job must not use the unreachable host gateway URL")
			}
		})
	}
}
