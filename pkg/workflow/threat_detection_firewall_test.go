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
			RunnerConfig: &RunnerConfig{Topology: RunnerTopologyArcDind},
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

func TestGetThreatDetectionAdditionalAllowedDomains_WithCustomProviderBaseURL(t *testing.T) {
	tests := []struct {
		name         string
		baseURLVar   string
		baseURLValue string
	}{
		{
			name:         "openai base URL",
			baseURLVar:   "OPENAI_BASE_URL",
			baseURLValue: "https://llm-router.internal.example.com/v1",
		},
		{
			name:         "anthropic base URL",
			baseURLVar:   "ANTHROPIC_BASE_URL",
			baseURLValue: "https://anthropic-router.internal.example.com/v1",
		},
		{
			name:         "copilot provider base URL",
			baseURLVar:   constants.CopilotProviderBaseURL,
			baseURLValue: "https://copilot-router.internal.example.com/v1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				EngineConfig: &EngineConfig{
					Env: map[string]string{
						tt.baseURLVar: tt.baseURLValue,
					},
				},
				NetworkPermissions: &NetworkPermissions{
					Allowed: []string{
						"llm-router.internal.example.com",
						"anthropic-router.internal.example.com",
						"copilot-router.internal.example.com",
						"api.openai.com",
						"registry.npmjs.org",
						"npmjs.org",
						"*.npmjs.org",
						"${{ inputs.allowed_domains }}",
						"chatgpt.com",
					},
				},
			}

			got := getThreatDetectionAdditionalAllowedDomains(data, ResolveEngineID(data))
			want := []string{
				"llm-router.internal.example.com",
				"anthropic-router.internal.example.com",
				"copilot-router.internal.example.com",
				"api.openai.com",
				"chatgpt.com",
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("expected additional allowed domains %v, got %v", want, got)
			}
		})
	}
}

// TestGetThreatDetectionAdditionalAllowedDomains_DetectionOnlyBaseURL verifies that
// a custom base URL configured only in safe-outputs.threat-detection.engine.env (not
// in the main engine env) still triggers domain propagation. This is the case where
// the effective merged detection env must be evaluated, not just data.EngineConfig.Env.
func TestGetThreatDetectionAdditionalAllowedDomains_DetectionOnlyBaseURL(t *testing.T) {
	data := &WorkflowData{
		// Main engine has no custom base URL.
		EngineConfig: &EngineConfig{
			Env: map[string]string{
				"SOME_OTHER_VAR": "value",
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{
				EngineConfig: &EngineConfig{
					Env: map[string]string{
						"OPENAI_BASE_URL": "https://detection-router.internal.example.com/v1",
					},
				},
			},
		},
		NetworkPermissions: &NetworkPermissions{
			Allowed: []string{
				"detection-router.internal.example.com",
				"api.openai.com",
			},
		},
	}

	got := getThreatDetectionAdditionalAllowedDomains(data, ResolveEngineID(data))
	want := []string{
		"detection-router.internal.example.com",
		"api.openai.com",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected additional allowed domains %v, got %v (detection-only base URL must also trigger propagation)", want, got)
	}
}

func TestGetThreatDetectionAdditionalAllowedDomains_OpenAIWIFDoesNotAllowTokenHost(t *testing.T) {
	data := &WorkflowData{
		EngineConfig: &EngineConfig{
			ID: "codex",
			Auth: &EngineAuthConfig{
				Type:                     "github-oidc",
				Provider:                 "openai",
				OpenAIIdentityProviderID: "idp",
				ServiceAccountID:         "service-account",
				Audience:                 "https://api.openai.com/v1",
			},
		},
		NetworkPermissions: &NetworkPermissions{
			Allowed: []string{"defaults"},
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	got := getThreatDetectionAdditionalAllowedDomains(data, string(constants.CodexEngine))
	if slices.Contains(got, "auth.openai.com") {
		t.Fatalf("OpenAI WIF exchange host is reached through the API proxy, not the detector allowlist; got %v", got)
	}
}

func TestThreatDetectionExecutionPreservesVendorOptIn(t *testing.T) {
	compiler := NewCompiler()
	for _, tt := range []struct {
		engine, domainSet, host string
	}{
		{"copilot", "copilot-vendor", "telemetry.enterprise.githubcopilot.com"},
		{"codex", "codex-vendor", "auth.openai.com"},
	} {
		t.Run(tt.engine, func(t *testing.T) {
			data := &WorkflowData{
				AI: tt.engine,
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{},
				},
				NetworkPermissions: &NetworkPermissions{
					Allowed: []string{tt.domainSet},
				},
			}

			for name, build := range map[string]func(*WorkflowData) []string{
				"inline":   compiler.buildDetectionEngineExecutionStep,
				"external": compiler.buildExternalDetectorExecutionStep,
			} {
				t.Run(name, func(t *testing.T) {
					command := strings.Join(build(data), "")
					if !strings.Contains(command, "allowDomains") {
						t.Fatalf("expected generated detection command to configure allowDomains, got:\n%s", command)
					}
					if !strings.Contains(command, tt.host) {
						t.Fatalf("expected explicit %s opt-in in generated detection command, got:\n%s", tt.domainSet, command)
					}
				})
			}
		})
	}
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

func TestDetectorProxyFirewallVendorOptIn(t *testing.T) {
	compiler := NewCompiler()
	require.NoError(t, compiler.registerNamedEngineDefinitionFromJSON(`{"id":"fixture-agent","display-name":"Fixture","models":{"default":"copilot/gpt-5.2"},"detection-engine":"fixture-agent","behaviors":{"execution":{"command-name":"fixture","provider-env-mode":"universal-llm-consumer"},"secret-strategy":"universal-llm-consumer","harness-script":"fixture","network":{"defaults":["browsing.example"],"provider-domains":{"copilot":"api.githubcopilot.com","openai":"api.openai.com"}}}}`))

	vendorHosts := []string{
		"api.business.githubcopilot.com",
		"api.enterprise.githubcopilot.com",
		"api.githubcopilot.com",
		"api.individual.githubcopilot.com",
	}
	for _, tt := range []struct {
		name, engine string
		build        func(*WorkflowData) []string
	}{
		{"inline", "copilot", compiler.buildDetectionEngineExecutionStep},
		{"imported", "fixture-agent", compiler.buildExternalDetectorExecutionStep},
	} {
		for _, optIn := range []bool{false, true} {
			name := "baseline"
			if optIn {
				name = "vendor opt-in"
			}
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				data := &WorkflowData{
					AI:                 tt.engine,
					Model:              "copilot/gpt-5.2",
					SafeOutputs:        &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
					NetworkPermissions: &NetworkPermissions{},
				}
				if optIn {
					data.NetworkPermissions.Allowed = []string{"copilot-vendor"}
				}
				command := strings.Join(tt.build(data), "")
				require.Contains(t, command, "awf-config.json")
				require.Contains(t, strings.ReplaceAll(command, `\"`, `"`), `"apiProxy":{"enabled":true`)
				if tt.name == "imported" {
					require.Contains(t, command, "http://api-proxy:10002")
				}
				var rules []string
				if strings.Contains(command, "allowDomains") {
					rules = firewallDomainRules(t, command, "allowDomains")
				}
				for _, host := range vendorHosts {
					allowed := false
					for _, rule := range rules {
						allowed = allowed || awfDomainAllowsHost(rule, host)
					}
					if allowed != optIn {
						t.Errorf("host %s allowed = %t, want %t; rules: %v", host, allowed, optIn, rules)
					}
				}
				if slices.Contains(rules, "browsing.example") {
					t.Errorf("detector inherited engine browsing defaults: %v", rules)
				}
			})
		}
	}
	for _, tt := range []struct {
		name    string
		allowed []string
		want    bool
	}{
		{"openai baseline", nil, false},
		{"openai vendor opt-in", []string{"codex-vendor"}, true},
		{"openai host opt-in", []string{"api.openai.com"}, true},
	} {
		t.Run("imported/"+tt.name, func(t *testing.T) {
			data := &WorkflowData{
				AI:                 "fixture-agent",
				Model:              "openai/gpt-5.2",
				SafeOutputs:        &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				NetworkPermissions: &NetworkPermissions{Allowed: tt.allowed},
			}
			command := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
			require.Contains(t, command, "http://api-proxy:10000")
			var rules []string
			if strings.Contains(command, "allowDomains") {
				rules = firewallDomainRules(t, command, "allowDomains")
			}
			allowed := false
			for _, rule := range rules {
				allowed = allowed || awfDomainAllowsHost(rule, "api.openai.com")
			}
			if allowed != tt.want {
				t.Errorf("OpenAI host allowed = %t, want %t; rules: %v", allowed, tt.want, rules)
			}
		})
	}
}

func TestDetectorExplicitProviderRules(t *testing.T) {
	compiler := NewCompiler()
	require.NoError(t, compiler.registerNamedEngineDefinitionFromJSON(`{"id":"fixture-agent","display-name":"Fixture","models":{"default":"copilot/gpt-5.2"},"detection-engine":"fixture-agent","behaviors":{"execution":{"command-name":"fixture","provider-env-mode":"universal-llm-consumer"},"secret-strategy":"universal-llm-consumer","harness-script":"fixture","network":{"provider-domains":{"copilot":"api.githubcopilot.com","openai":"api.openai.com","cursor":"api2.cursor.sh"}}}}`))

	for _, tt := range []struct {
		name, engine, model string
		allowed             []string
		want, absent        []string
	}{
		{"inline hostname", "copilot", "", []string{"api.githubcopilot.com"}, []string{"api.githubcopilot.com"}, []string{"api.business.githubcopilot.com"}},
		{"inline https suffix", "copilot", "", []string{"https://*.githubcopilot.com"}, []string{"https://*.githubcopilot.com"}, nil},
		{"imported copilot", "fixture-agent", "copilot/gpt-5.2", []string{"cursor-vendor", "api.openai.com", "copilot-vendor"}, []string{"api.githubcopilot.com"}, []string{"downloads.cursor.com", "api.openai.com"}},
		{"imported openai https", "fixture-agent", "openai/gpt-5.2", []string{"https://api.openai.com", "copilot-vendor"}, []string{"https://api.openai.com"}, []string{"api.githubcopilot.com"}},
		{"imported openai wildcard", "fixture-agent", "openai/gpt-5.2", []string{"*.openai.com", "api.githubcopilot.com"}, []string{"*.openai.com"}, []string{"api.githubcopilot.com"}},
		{"imported suffix boundary", "fixture-agent", "openai/gpt-5.2", []string{"notopenai.com", "https://registry.npmjs.org"}, nil, []string{"notopenai.com", "https://registry.npmjs.org"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				AI:                 tt.engine,
				Model:              tt.model,
				SafeOutputs:        &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				NetworkPermissions: &NetworkPermissions{Allowed: tt.allowed},
			}
			build := compiler.buildExternalDetectorExecutionStep
			if tt.engine == "copilot" {
				build = compiler.buildDetectionEngineExecutionStep
			}
			command := strings.Join(build(data), "")
			var rules []string
			if strings.Contains(command, "allowDomains") {
				rules = firewallDomainRules(t, command, "allowDomains")
			}
			for _, rule := range tt.want {
				require.Contains(t, rules, rule)
			}
			for _, rule := range tt.absent {
				require.NotContains(t, rules, rule)
			}
		})
	}
}

func TestImportedDetectorUsesDetectionModelForProviderRules(t *testing.T) {
	compiler := NewCompiler()
	require.NoError(t, compiler.registerNamedEngineDefinitionFromJSON(`{"id":"fixture-agent","display-name":"Fixture","models":{"default":"copilot/gpt-5.2"},"detection-engine":"fixture-agent","behaviors":{"execution":{"command-name":"fixture","provider-env-mode":"universal-llm-consumer"},"secret-strategy":"universal-llm-consumer","harness-script":"fixture","network":{"provider-domains":{"copilot":"api.githubcopilot.com","openai":"api.openai.com"}}}}`))
	data := &WorkflowData{
		AI:    "fixture-agent",
		Model: "openai/gpt-5.2",
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
			Model: "copilot/gpt-5.2",
		}},
		NetworkPermissions: &NetworkPermissions{Allowed: []string{"api.openai.com", "api.githubcopilot.com"}},
	}
	command := strings.Join(compiler.buildExternalDetectorExecutionStep(data), "")
	rules := firewallDomainRules(t, command, "allowDomains")
	require.Contains(t, rules, "api.githubcopilot.com")
	require.NotContains(t, rules, "api.openai.com")
}

func TestImportedDetectorCustomTargetRule(t *testing.T) {
	compiler := NewCompiler()
	require.NoError(t, compiler.registerNamedEngineDefinitionFromJSON(`{"id":"fixture-agent","display-name":"Fixture","models":{"default":"openai/gpt-5.2"},"detection-engine":"fixture-agent","behaviors":{"execution":{"command-name":"fixture","provider-env-mode":"universal-llm-consumer"},"secret-strategy":"universal-llm-consumer","harness-script":"fixture","network":{"provider-domains":{"openai":"api.openai.com","copilot":"api.githubcopilot.com"}}}}`))
	data := &WorkflowData{
		AI:    "fixture-agent",
		Model: "openai/gpt-5.2",
		EngineConfig: &EngineConfig{ID: "fixture-agent", Env: map[string]string{
			"OPENAI_BASE_URL": "https://router.example.com:8443/v1", "ANTHROPIC_BASE_URL": "https://other.example.com/v1",
		}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		NetworkPermissions: &NetworkPermissions{Allowed: []string{
			"https://router.example.com", "api.githubcopilot.com", "unrelated.example.com", "other.example.com", "cursor-vendor",
		}},
	}
	rules := firewallDomainRules(t, strings.Join(compiler.buildExternalDetectorExecutionStep(data), ""), "allowDomains")
	require.Contains(t, rules, "https://router.example.com")
	require.NotContains(t, rules, "api.githubcopilot.com")
	require.NotContains(t, rules, "unrelated.example.com")
	require.NotContains(t, rules, "other.example.com")
	require.NotContains(t, rules, "downloads.cursor.com")
}

func TestInlineCopilotExplicitHostnameCompiled(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
features:
  gh-aw-detection: false
network:
  allowed: [api.githubcopilot.com]
safe-outputs:
  create-issue:
---
Report a finding.
`)
	detection := extractJobSection(lock, "detection")
	rules := firewallDomainRules(t, detection, "allowDomains")
	require.Contains(t, rules, "api.githubcopilot.com")
	require.NotContains(t, rules, "api.business.githubcopilot.com")
}

func TestCopilotDetectionNpmRegistryOptIn(t *testing.T) {
	compiler := NewCompiler()
	for _, tt := range []struct {
		name    string
		allowed []string
		blocked []string
		want    bool
	}{
		{name: "default"},
		{name: "compatibility alias", allowed: []string{"threat-detection"}},
		{name: "unrelated ecosystem", allowed: []string{"python"}},
		{name: "node", allowed: []string{"node"}, want: true},
		{name: "explicit host", allowed: []string{"registry.npmjs.org"}, want: true},
		{name: "blocked host", allowed: []string{"node"}, blocked: []string{"registry.npmjs.org"}, want: true},
		{name: "blocked parent", allowed: []string{"node"}, blocked: []string{"npmjs.org"}, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				AI:                 "copilot",
				SafeOutputs:        &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				NetworkPermissions: &NetworkPermissions{Allowed: tt.allowed, Blocked: tt.blocked},
				Runtimes:           map[string]any{"node": map[string]any{"version": "24"}},
			}
			command := strings.Join(compiler.buildDetectionEngineExecutionStep(data), "")
			var allowed []string
			if strings.Contains(command, "allowDomains") {
				allowed = firewallDomainRules(t, command, "allowDomains")
			} else if !strings.Contains(command, "awf-config.json") {
				t.Fatal("expected generated AWF configuration")
			}
			reachable := false
			for _, rule := range allowed {
				reachable = reachable || awfDomainAllowsHost(rule, "registry.npmjs.org")
			}
			if reachable != tt.want {
				t.Fatalf("registry allowed = %t, want %t; rules: %v", reachable, tt.want, allowed)
			}
			if slices.Contains(allowed, "yarnpkg.com") || slices.Contains(allowed, "nodejs.org") {
				t.Fatalf("detection should inherit only the npm registry, got %v", allowed)
			}
			if len(tt.blocked) > 0 {
				blocked := firewallDomainRules(t, command, "blockDomains")
				if !reflect.DeepEqual(blocked, tt.blocked) || !awfDomainAllowsHost(blocked[0], "registry.npmjs.org") {
					t.Fatalf("expected effective registry block %v, got %v", tt.blocked, blocked)
				}
			}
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
			if !slices.Contains(optIn, "telemetry.enterprise.githubcopilot.com") {
				t.Fatalf("expected explicit vendor opt-in in detector allowlist, got %v", optIn)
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
			if strings.Contains(command, "allowDomains") {
				t.Fatal("expected an empty detector allowlist")
			}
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
				if !slices.Contains(allowedRules, "auth.openai.com") {
					t.Fatal("vendor opt-in must still expand to the auth host")
				}
				if !reflect.DeepEqual(blockedRules, []string{blocked}) {
					t.Fatalf("expected inherited block rule %q, got %v", blocked, blockedRules)
				}
				// AWF deny rules take precedence even when a vendor opt-in allows
				// the same host; parent-domain blocks also deny their subdomains.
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
