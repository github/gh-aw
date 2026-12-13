//go:build !integration

package workflow

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/require"
)

func TestCleanFirewallDirsStepPresent(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildDetectionJobSteps(data)
	stepsString := strings.Join(steps, "")

	// The cleanup step should be present
	if !strings.Contains(stepsString, "Clean stale firewall files from agent artifact") {
		t.Error("Expected 'Clean stale firewall files from agent artifact' step in detection steps")
	}

	// It should remove the firewall logs and audit directories
	if !strings.Contains(stepsString, constants.AWFProxyLogsDir.String()) {
		t.Errorf("Expected cleanup step to reference %s", constants.AWFProxyLogsDir.String())
	}
	if !strings.Contains(stepsString, constants.AWFAuditDir.String()) {
		t.Errorf("Expected cleanup step to reference %s", constants.AWFAuditDir.String())
	}
	if !strings.Contains(stepsString, "rm -rf /tmp/gh-aw/sandbox/firewall-audit-logs") {
		t.Error("Expected cleanup step to remove the inherited legacy firewall audit logs")
	}
}

func TestCleanFirewallDirsStepOrdering(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	steps := compiler.buildDetectionJobSteps(data)
	stepsString := strings.Join(steps, "")

	cleanIdx := strings.Index(stepsString, "Clean stale firewall files from agent artifact")
	guardIdx := strings.Index(stepsString, "Check if detection needed")

	if cleanIdx < 0 {
		t.Fatal("Expected 'Clean stale firewall files from agent artifact' step")
	}
	if guardIdx < 0 {
		t.Fatal("Expected 'Check if detection needed' step")
	}

	// The cleanup step must come before the detection guard
	if cleanIdx > guardIdx {
		t.Error("Cleanup firewall dirs step should appear before detection guard step")
	}
}

func TestBuildCopyDetectionFirewallLogsStep(t *testing.T) {
	compiler := NewCompiler()

	t.Run("returns nil when firewall disabled", func(t *testing.T) {
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}
		if steps := compiler.buildCopyDetectionFirewallLogsStep(data); steps != nil {
			t.Fatalf("expected nil steps when firewall is disabled, got %v", steps)
		}
	})

	t.Run("default topology copies from tmp paths and directory contents", func(t *testing.T) {
		data := &WorkflowData{
			NetworkPermissions: &NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true},
			},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := strings.Join(compiler.buildCopyDetectionFirewallLogsStep(data), "")
		if !strings.Contains(steps, "Copy detection firewall logs") {
			t.Fatalf("expected copy step to be present, got:\n%s", steps)
		}
		if !strings.Contains(steps, "continue-on-error: true") {
			t.Fatalf("expected continue-on-error in copy step, got:\n%s", steps)
		}
		if strings.Contains(steps, "|| true") {
			t.Fatalf("expected copy failures not to be suppressed, got:\n%s", steps)
		}
		if strings.Contains(steps, "cp ") {
			t.Fatalf("expected symlink-safe copies instead of cp, got:\n%s", steps)
		}
		if !strings.Contains(steps, `bash "${RUNNER_TEMP}/gh-aw/actions/safe_copy.sh" tree `+constants.AWFProxyLogsDir.String()+" "+detectionFirewallLogsDir+"/logs") {
			t.Fatalf("expected logs copy to use source contents and stable destination, got:\n%s", steps)
		}
		if !strings.Contains(steps, `bash "${RUNNER_TEMP}/gh-aw/actions/safe_copy.sh" tree `+constants.AWFAuditDir.String()+" "+detectionFirewallLogsDir+"/audit") {
			t.Fatalf("expected audit copy to use source contents and stable destination, got:\n%s", steps)
		}
	})

	t.Run("arc-dind topology copies from runner_temp paths", func(t *testing.T) {
		data := &WorkflowData{
			Slices: FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}},
			NetworkPermissions: &NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true},
			},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
			},
		}

		steps := strings.Join(compiler.buildCopyDetectionFirewallLogsStep(data), "")
		if !strings.Contains(steps, `${RUNNER_TEMP}/gh-aw/sandbox/firewall/logs`) {
			t.Fatalf("expected arc-dind logs source path under ${RUNNER_TEMP}/gh-aw, got:\n%s", steps)
		}
		if !strings.Contains(steps, `${RUNNER_TEMP}/gh-aw/sandbox/firewall/audit`) {
			t.Fatalf("expected arc-dind audit source path under ${RUNNER_TEMP}/gh-aw, got:\n%s", steps)
		}
	})
}

func firewallDomainRules(t *testing.T, command, field string) []string {
	t.Helper()
	command = strings.ReplaceAll(command, `\"`, `"`)
	match := regexp.MustCompile(`"` + field + `"\s*:\s*(\[[^\]]*\])`).FindStringSubmatch(command)
	if len(match) != 2 {
		t.Fatalf("expected firewall network.%s in generated command:\n%s", field, command)
	}
	var rules []string
	if err := json.Unmarshal([]byte(match[1]), &rules); err != nil {
		t.Fatalf("invalid firewall network.%s: %v", field, err)
	}
	return rules
}

func TestCopilotDetectionGitHubPackageEffectiveRules(t *testing.T) {
	for _, tt := range githubTransportNetworkConfigs {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				AI:                 "copilot",
				Slices:             FeatureSlices{WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): false}}},
				SafeOutputs:        &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				NetworkPermissions: &NetworkPermissions{Allowed: tt.allowed, Blocked: tt.blocked, ExplicitlyDefined: true},
			}
			command := strings.Join(NewCompiler().buildDetectionEngineExecutionStep(data), "")
			allowed := firewallDomainRules(t, command, "allowDomains")
			for _, host := range githubPackageRegistryDomains {
				if slices.Contains(allowed, host) {
					t.Errorf("detector must not inherit package ecosystem rule %q: %v", host, allowed)
				}
			}
			if slices.Contains(allowed, "registry.npmjs.org") {
				t.Errorf("main-agent node opt-in must not grant detector registry access: %v", allowed)
			}
			var blocked []string
			if len(tt.blocked) > 0 {
				blocked = firewallDomainRules(t, command, "blockDomains")
				if !slices.Equal(blocked, tt.blocked) {
					t.Fatalf("block rules = %v, want %v", blocked, tt.blocked)
				}
			}
			assertGitHubTransportReachability(t, allowed, blocked)
		})
	}
}

func TestExternalDetectorRuntimeOverridesDoNotChangeFirewall(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {
			compiler := NewCompiler()
			data := &WorkflowData{
				AI:          engine,
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			}
			allowedDomains := func() []string {
				t.Helper()
				command := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
				if !strings.Contains(command, "awf-config.json") {
					t.Fatal("expected generated AWF configuration")
				}
				if !strings.Contains(command, "allowDomains") {
					return nil
				}
				return firewallDomainRules(t, command, "allowDomains")
			}
			want := allowedDomains()
			data.Runtimes = map[string]any{"node": map[string]any{"version": "24.21.0"}}
			got := allowedDomains()
			if !slices.Equal(got, want) {
				t.Errorf("Node.js version pin changed detector firewall rules: got %v, want %v", got, want)
			}
			for _, rule := range got {
				if awfDomainAllowsHost(rule, "registry.npmjs.org") {
					t.Errorf("Node.js version pin allowed npm registry via %q", rule)
				}
			}
			data.NetworkPermissions = &NetworkPermissions{Allowed: []string{"copilot-vendor"}}
			data.Runtimes = nil
			optIn := allowedDomains()
			if !slices.Equal(optIn, want) {
				t.Fatalf("main network opt-in must not change detector allowlist, got %v", optIn)
			}
			data.Runtimes = map[string]any{"node": map[string]any{"version": "24.21.0"}}
			if got := allowedDomains(); !slices.Equal(got, optIn) {
				t.Errorf("Node.js version pin changed opted-in detector firewall rules: got %v, want %v", got, optIn)
			}
			steps := strings.Join(compiler.buildInstallDetectionEngineForExternalDetectorStep(data), "")
			if !strings.Contains(steps, "- name: Setup Node.js") || !strings.Contains(steps, "node-version: '24.21.0'") {
				t.Errorf("expected detector setup to use pinned Node.js version:\n%s", steps)
			}
		})
	}
}

func TestExternalDetectorPreservesBlocksWithoutAllowDomains(t *testing.T) {
	for _, engine := range []string{"copilot", "claude"} {
		t.Run(engine, func(t *testing.T) {
			data := &WorkflowData{
				AI:                 engine,
				SafeOutputs:        &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				NetworkPermissions: &NetworkPermissions{Blocked: []string{"blocked.example.com"}},
				Runtimes:           map[string]any{"node": map[string]any{"version": "24.21.0"}},
			}
			command := strings.Join(NewCompiler().buildExternalDetectorExecutionStep(data), "")
			require.Empty(t, firewallDomainRules(t, command, "allowDomains"), "expected an explicitly empty detector allowlist")
			if got := firewallDomainRules(t, command, "blockDomains"); !slices.Equal(got, []string{"blocked.example.com"}) {
				t.Errorf("detector block rules = %v", got)
			}
		})
	}
}

func TestThreatDetectionExecutionPreservesBlockedVendorDomains(t *testing.T) {
	compiler := NewCompiler()
	for _, blocked := range []string{"auth.openai.com", "openai.com"} {
		for name, build := range map[string]func(*WorkflowData) []string{
			"inline":   compiler.buildDetectionEngineExecutionStep,
			"external": compiler.buildExternalDetectorExecutionStep,
		} {
			t.Run(name+"/"+blocked, func(t *testing.T) {
				data := &WorkflowData{
					AI: "codex",
					SafeOutputs: &SafeOutputsConfig{
						ThreatDetection: &ThreatDetectionConfig{},
					},
					NetworkPermissions: &NetworkPermissions{
						Allowed: []string{"codex-vendor"},
						Blocked: []string{blocked},
					},
				}
				command := strings.Join(build(data), "")
				allowedRules := firewallDomainRules(t, command, "allowDomains")
				blockedRules := firewallDomainRules(t, command, "blockDomains")
				if slices.Contains(allowedRules, "auth.openai.com") {
					t.Fatal("vendor opt-in must not expand detector access")
				}
				if !reflect.DeepEqual(blockedRules, []string{blocked}) {
					t.Fatalf("expected inherited block rule %q, got %v", blocked, blockedRules)
				}
				// Preserve explicit restrictions even though vendor grants are not inherited.
				if !awfDomainAllowsHost(blockedRules[0], "auth.openai.com") {
					t.Fatal("inherited block rule must deny the opted-in auth host")
				}
				if !reflect.DeepEqual(data.NetworkPermissions.Blocked, []string{blocked}) {
					t.Fatal("building detection must not mutate source block rules")
				}
			})
		}
	}
}

func TestAppendThreatDetectionRWMount(t *testing.T) {
	threatDetectionMount := constants.ThreatDetectionDir + ":" + constants.ThreatDetectionDir + ":rw"

	t.Run("appends missing mount without clobbering existing mounts", func(t *testing.T) {
		existingMounts := []string{
			"/tmp/existing:/tmp/existing:ro",
			"/tmp/other:/tmp/other:rw",
		}

		got := appendThreatDetectionRWMount(append([]string(nil), existingMounts...))

		want := append(append([]string(nil), existingMounts...), threatDetectionMount)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected mounts %v, got %v", want, got)
		}
	})

	t.Run("does not duplicate existing threat-detection mount", func(t *testing.T) {
		existingMounts := []string{
			"/tmp/existing:/tmp/existing:ro",
			threatDetectionMount,
		}

		got := appendThreatDetectionRWMount(append([]string(nil), existingMounts...))

		if !reflect.DeepEqual(got, existingMounts) {
			t.Fatalf("expected mounts %v, got %v", existingMounts, got)
		}
	})
}

func TestThreatDetectionNetworkIsolation(t *testing.T) {
	compiler := NewCompiler()
	require.NoError(t, compiler.registerNamedEngineDefinitionFromJSON(`{"id":"fixture-agent","display-name":"Fixture","models":{"default":"copilot/gpt-5.2"},"detection-engine":"fixture-agent","behaviors":{"execution":{"command-name":"fixture","provider-env-mode":"universal-llm-consumer"},"secret-strategy":"universal-llm-consumer","harness-script":"fixture","network":{"defaults":["browsing.example"],"provider-domains":{"copilot":"api.githubcopilot.com","openai":"api.openai.com"}}}}`))
	for _, engine := range []string{"copilot", "claude", "codex", "fixture-agent"} {
		literalModel := "copilot/gpt-5.2"
		if engine == "codex" {
			literalModel = "openai/gpt-5.2"
		}
		if engine == "claude" {
			literalModel = "anthropic/claude-sonnet-4.5"
		}
		for _, model := range []string{"", literalModel, "${{ inputs.model }}"} {
			for name, build := range map[string]func(*WorkflowData) []string{"inline": compiler.buildDetectionEngineExecutionStep, "bundled": compiler.buildExternalDetectorExecutionStep} {
				// Imported engines use the bundled harness; inline detection falls back
				// to a built-in engine with a separate provider configuration.
				if engine == "fixture-agent" && name == "inline" {
					continue
				}
				t.Run(engine+"/"+model+"/"+name, func(t *testing.T) {
					data := &WorkflowData{AI: engine, Model: model, Slices: FeatureSlices{WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): name == "bundled"}}}, EngineConfig: &EngineConfig{ID: engine}, SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}}
					rules := func() []string {
						command := strings.Join(build(data), "")
						require.Contains(t, command, "awf-config.json")
						if engine == "copilot" && name == "inline" {
							require.NotContains(t, command, "--allow-all-tools", "empty detector grants must remain an explicit network restriction")
						}
						require.Contains(t, strings.ReplaceAll(command, `\"`, `"`), `"apiProxy":{"enabled":true`)
						if !strings.Contains(command, "allowDomains") {
							return nil
						}
						return firewallDomainRules(t, command, "allowDomains")
					}
					baseline := rules()
					if engine == "codex" && name == "inline" {
						require.Empty(t, baseline, "legacy Codex must not gain transport domains")
					}
					grants := []string{"copilot-vendor", "codex-vendor", "cursor-vendor", "node", "api.githubcopilot.com", "https://api.openai.com", "*.anthropic.com", "registry.npmjs.org", "router.example.com", "unrelated.example.com"}
					data.NetworkPermissions = &NetworkPermissions{Allowed: grants, Blocked: []string{"blocked.example.com"}}
					data.Tools = map[string]any{"playwright": map[string]any{}}
					data.Runtimes = map[string]any{"node": map[string]any{"version": "24"}}
					data.EngineConfig.APITarget = "router.example.com"
					data.EngineConfig.Env = map[string]string{"OPENAI_BASE_URL": "https://router.example.com/v1", "ANTHROPIC_BASE_URL": "https://router.example.com/v1", "COPILOT_PROVIDER_BASE_URL": "https://router.example.com/v1"}
					require.Equal(t, baseline, rules(), "main-agent grants, tools and custom targets must not expand detector access")
					for _, rule := range baseline {
						for _, host := range []string{"api.githubcopilot.com", "api.openai.com", "api.anthropic.com", "registry.npmjs.org", "router.example.com", "browsing.example"} {
							require.False(t, awfDomainAllowsHost(rule, host), "rule %s grants %s", rule, host)
						}
					}
					command := strings.Join(build(data), "")
					require.Equal(t, []string{"blocked.example.com"}, firewallDomainRules(t, command, "blockDomains"))
					require.Contains(t, strings.ReplaceAll(command, `\"`, `"`), `"host":"router.example.com"`, "custom inference target must remain available to the proxy")
					require.Equal(t, grants, data.NetworkPermissions.Allowed, "detector construction must not mutate the main policy")
				})
			}
		}
	}
}
