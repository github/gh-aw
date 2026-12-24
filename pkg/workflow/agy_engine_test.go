//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func agyDefinition(t *testing.T) *EngineDefinition {
	t.Helper()
	for _, def := range loadBuiltinEngineDefinitions() {
		if def.ID == string(constants.AgyEngine) {
			return def
		}
	}
	t.Fatal("missing embedded Agy definition")
	return nil
}

func TestAgyBuiltInRegistration(t *testing.T) {
	def := agyDefinition(t)
	engine := NewAgyEngine()
	assert.Nil(t, def.Behaviors)
	registered, err := NewEngineRegistry().GetEngine("agy")
	require.NoError(t, err)
	assert.IsType(t, engine, registered)
	assert.True(t, engine.IsExperimental())
	assert.Equal(t, "1.3.6", def.Version)
	assert.False(t, engine.GetCapabilities().BashCommandAllowlist)
	assert.False(t, engine.GetCapabilities().BashDisable)
	assert.Contains(t, NewEngineCatalog(NewEngineRegistry()).IDs(), "agy")
	assert.Equal(t, "copilot", def.DetectionEngine)
	assert.NotNil(t, constants.GetEngineOption("agy"))
	assert.Contains(t, constants.GetEngineOption("agy").Label, "Experimental")
	assert.Contains(t, engine.GetAgentManifestFiles(), "AGENTS.md")
	assert.Contains(t, engine.GetAgentManifestFiles(), "GEMINI.md")
	assert.Contains(t, engine.GetAgentManifestPathPrefixes(), ".agents/")
	assert.Contains(t, engine.GetAgentManifestPathPrefixes(), ".gemini/")
	assert.Contains(t, NewEngineRegistry().GetAllAgentManifestFolders(), ".agents")
	assert.Equal(t, "1.3.6", getVersionForSetup(&WorkflowData{Engine: &EngineConfig{ID: "agy"}}, NewEngineRegistry()))
	assert.Equal(t, string(constants.CopilotEngine), constants.EngineOptions[0].Value)
}

func TestAgyCompilerSelectionAndRestrictions(t *testing.T) {
	for _, tt := range []struct {
		name, selection, tools, failure string
	}{
		{"short form", "agy", "bash: [\"*\"]", ""},
		{"object form", "\n  id: agy\n  model: gemini-3.8-flash-medium", "bash: [\"*\"]", ""},
		{"custom trusted executable", "\n  id: agy\n  command: /opt/trusted/agy", "bash: [\"*\"]", ""},
		{"verified latest version", "\n  id: agy\n  version: \"1.3.6\"", "bash: [\"*\"]", ""},
		{"previous default version", "\n  id: agy\n  version: \"1.3.3\"", "bash: [\"*\"]", ""},
		{"verified legacy version", "\n  id: agy\n  version: \"1.3.1\"", "bash: [\"*\"]", ""},
		{"WIF", "\n  id: agy\n  auth:\n    type: github-oidc\n    provider: gcp\n    workload-identity-provider: projects/1/locations/global/workloadIdentityPools/test/providers/test\n    service-account: test@example.iam.gserviceaccount.com", "bash: [\"*\"]", "Retain engine: gemini"},
		{"extra CLI arguments", "\n  id: agy\n  args: [\"--prompt\", \"override\"]", "bash: [\"*\"]", "headless profile"},
		{"custom harness", "\n  id: agy\n  harness: custom.cjs", "bash: [\"*\"]", "engine.harness"},
		{"harness watchdog", "\n  id: agy\n  harness:\n    watchdog-timeout: 1", "bash: [\"*\"]", "engine.harness"},
		{"subdirectory", "\n  id: agy\n  cwd: packages/app", "bash: [\"*\"]", "engine.cwd"},
		{"native turn limit", "\n  id: agy\n  max-turns: 3", "bash: [\"*\"]", "max-turns"},
		{"top-level turn limit", "agy\nmax-turns: 3", "bash: [\"*\"]", "max-turns"},
		{"unverified version", "\n  id: agy\n  version: \"9.9.9\"", "bash: [\"*\"]", "verified native archive"},
		{"shell allowlist", "agy", "bash: [\"echo\"]", "allow-list"},
		{"disabled shell", "agy", "bash: false", "bash"},
		{"disabled edit", "agy", "edit: false", "cannot enforce"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "agy.md")
			require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nconcurrency:\n  job-discriminator: ${{ github.run_id }}\npermissions:\n  contents: read\nengine: "+tt.selection+"\ntools:\n  github: false\n  "+tt.tools+"\n---\nSay hello.\n"), 0o600))
			compiler := NewCompiler()
			err := compiler.CompileWorkflow(source)
			if tt.failure != "" {
				require.Error(t, err)
				assert.Contains(t, strings.ToLower(err.Error()), strings.ToLower(tt.failure))
				return
			}
			require.NoError(t, err)
			lock, err := os.ReadFile(filepath.Join(dir, "agy.lock.yml"))
			require.NoError(t, err)
			assert.Contains(t, string(lock), "agy_harness.cjs")
			version := "1.3.6"
			if tt.name == "previous default version" {
				version = "1.3.3"
			}
			if tt.name == "verified legacy version" {
				version = "1.3.1"
			}
			assert.Contains(t, string(lock), "GH_AW_ENGINE_VERSION: \""+version+"\"")
			assert.Contains(t, string(lock), "GH_AW_AGY_MODEL: \"gemini-3.8-flash-medium\"")
			assert.Contains(t, string(lock), "--exclude-env GEMINI_API_KEY")
			assert.Contains(t, string(lock), "convert_gateway_config_agy.cjs")
			assert.Contains(t, string(lock), "parse_agy_log.cjs")
			assert.NotContains(t, string(lock), "GHAW_HARNESS_SCRIPT")
			assert.NotContains(t, string(lock), "GHAW_MCP_CONFIG_ADAPTER_SCRIPT")
			assert.Contains(t, string(lock), "generativelanguage.googleapis.com")
			assert.Contains(t, string(lock), `GH_AW_INFO_FIREWALL_ENABLED: "true"`)
			if tt.name == "custom trusted executable" {
				assert.Contains(t, string(lock), "agy_harness.cjs /opt/trusted/agy")
				assert.NotContains(t, string(lock), "agy_harness.cjs agy'")
			}
		})
	}
}

func TestAgyExperimentalDiagnosticIsInformational(t *testing.T) {
	compiler := NewCompiler()
	engine, err := compiler.newEngineResolution().resolveEngineRuntimeConfig("agy", &EngineConfig{ID: "agy"}, budgets.Config{})
	require.NoError(t, err)
	assert.True(t, engine.IsExperimental())
	assert.Zero(t, compiler.BatchReport().WarningCount)
}

func TestAgyInstallationDoesNotMutateOptionalConfiguration(t *testing.T) {
	engine := NewAgyEngine()
	for _, tt := range []struct {
		name string
		data *WorkflowData
	}{
		{"nil workflow", nil},
		{"nil engine config", &WorkflowData{Engine: &EngineConfig{ID: "agy"}}},
		{"empty version", &WorkflowData{Engine: &EngineConfig{ID: "agy"}}},
		{"explicit version", &WorkflowData{Engine: &EngineConfig{ID: "agy", Version: "1.3.6"}}},
		{"previous default version", &WorkflowData{Engine: &EngineConfig{ID: "agy", Version: "1.3.3"}}},
		{"legacy version", &WorkflowData{Engine: &EngineConfig{ID: "agy", Version: "1.3.1"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var version string
			if tt.data != nil && tt.data.Engine != nil {
				version = tt.data.Engine.Version
			}
			steps := engine.GetInstallationSteps(NewMainEngineRun(tt.data))
			require.NotEmpty(t, steps)
			assert.Equal(t, GenerateNodeJsSetupStep(), steps[0])
			if tt.data != nil {
				expected := "1.3.6"
				if version != "" {
					expected = version
				}
				assert.Equal(t, expected, getInstallationVersion(tt.data, engine, NewEngineRegistry()))
				if tt.data.Engine != nil {
					assert.Equal(t, version, tt.data.Engine.Version)
				}
			}
		})
	}
}

func TestAgyStepSummaryIsolation(t *testing.T) {
	for _, firewallEnabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("firewall=%t", firewallEnabled), func(t *testing.T) {
			data := &WorkflowData{
				Engine:  &EngineConfig{ID: "agy"},
				Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: firewallEnabled}},
			}
			steps := NewAgyEngine().GetExecutionSteps(NewMainEngineRun(data), "agent-stdio.log")
			require.Len(t, steps, 1)
			content := strings.Join(steps[0], "\n")
			assert.Equal(t, AgentStepSummaryPath, renderedStepEnvByID(t, content, "agentic_execution")["GITHUB_STEP_SUMMARY"])
			assert.Contains(t, content, "touch "+AgentStepSummaryPath)
			assert.Less(t, strings.Index(content, "touch "+AgentStepSummaryPath), strings.Index(content, "agy_harness.cjs"))
		})
	}
}

func TestAgyUsesExistingGeminiProviderTarget(t *testing.T) {
	data := &WorkflowData{Engine: &EngineConfig{ID: "agy",
		Env: map[string]string{"GOOGLE_GEMINI_BASE_URL": "https://gemini-proxy.example/api"},
	}}
	engine, err := NewEngineRegistry().GetEngine("agy")
	require.NoError(t, err)
	assert.Equal(t, []string{"gemini-proxy.example"}, getEngineAPIHosts(data, engine))
	assert.Equal(t, DefaultGeminiAPITarget, GetGeminiAPITarget(data, "gemini"), "Agy endpoint configuration must not change Gemini behavior")
	assert.Equal(t, DefaultGeminiAPITarget, GetGeminiAPITarget(nil, "agy"))
}

func TestBehaviorDefinedUnknownInferenceHostsPreservePriorBehavior(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(&EngineDefinition{
		ID: "unknown-hosts",
		Behaviors: &EngineBehaviorDefinition{
			SecretStrategy: behaviorSecretStrategyUniversalLLMConsumer,
		},
	})
	require.NoError(t, err)
	assert.Nil(t, getEngineAPIHosts(nil, engine), "installation and infrastructure domains are not inference hosts")
	data := &WorkflowData{Engine: &EngineConfig{APITarget: "explicit.example"}}
	assert.Equal(t, []string{"explicit.example"}, getEngineAPIHosts(data, engine))
	assert.IsType(t, &PiEngine{}, NewPiEngine(), "Pi retains its dedicated runtime")
	assert.Nil(t, getEngineAPIHosts(nil, NewPiEngine()), "Pi's unknown-host behavior is unchanged")
}

func TestAgyDryRunAllowsBuiltInNativePermissions(t *testing.T) {
	for _, selection := range []string{"agy", "\n  id: agy", "\n  id: agy\n  command: /opt/trusted/agy"} {
		t.Run(selection, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "agy.md")
			require.NoError(t, os.WriteFile(source, []byte("---\nstrict: false\non: workflow_dispatch\nengine: "+selection+"\n---\nSay hello.\n"), 0o600))
			compiler := NewFileCompiler(CompilerOptions{DryRun: true, StrictMode: true})
			require.NoError(t, compiler.CompileWorkflow(source))
			content, err := os.ReadFile(filepath.Join(dir, "agy.lock.yml"))
			require.NoError(t, err)
			assert.Contains(t, string(content), "agy_harness.cjs")
			assert.Contains(t, string(content), "awf --config")
		})
	}
}

func TestAgyNativeRuntimeDefaults(t *testing.T) {
	engine := NewAgyEngine()
	data := &WorkflowData{
		Engine:  &EngineConfig{ID: "agy"},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	}
	steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1)
	content := strings.Join(steps[0], "\n")
	assert.Contains(t, content, "agy_harness.cjs agy")
	assert.Contains(t, content, "awf --config")
	env := renderedStepEnvByID(t, content, "agentic_execution")
	assert.Equal(t, "1", env["AWF_REFLECT_ENABLED"])
	assert.Equal(t, "1.3.6", env["GH_AW_ENGINE_VERSION"])
	assert.Equal(t, "gemini-3.8-flash-medium", env["GH_AW_AGY_MODEL"])
	assert.Contains(t, content, "--exclude-env GEMINI_API_KEY")
	assert.Equal(t, "parse_agy_log", engine.GetLogParserScriptId())
	assert.Nil(t, engine.GetMCPConfigAdapterWriteStep())
	assert.Equal(t, []string{"GEMINI_API_KEY"}, engine.GetRequiredSecretNames(nil))
}

func TestAgyCLIOverrideUsesBuiltInDefaults(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "override.md")
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine: gemini\ntools:\n  github: false\n  bash: [\"*\"]\n---\nSay hello.\n"), 0o600))
	require.NoError(t, NewCompiler(WithEngineOverride("agy")).CompileWorkflow(source))
	lock, err := os.ReadFile(filepath.Join(dir, "override.lock.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), `GH_AW_ENGINE_VERSION: "1.3.6"`)
	assert.Contains(t, string(lock), `GH_AW_AGY_MODEL: "gemini-3.8-flash-medium"`)
	assert.Contains(t, string(lock), "agy_harness.cjs")
	assert.NotContains(t, string(lock), "@google/gemini-cli")
}

func TestAgyNativeRuntimeConfiguration(t *testing.T) {
	engine := NewAgyEngine()
	data := &WorkflowData{
		Model: "gemini-3.8-pro-high",
		Engine: &EngineConfig{
			ID:      "agy",
			Command: "/opt/trusted/agy",
			Version: "1.3.1",
			Env:     map[string]string{"CONFORMANCE_MARKER": "agy"},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{ID: "awf", Runtime: AgentRuntimeCloudHypervisor},
		},
	}
	steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1)
	content := strings.Join(steps[0], "\n")
	assert.Contains(t, content, "agy_harness.cjs /opt/trusted/agy")
	assert.Contains(t, content, "engine-cli/bin:$PATH")
	env := renderedStepEnvByID(t, content, "agentic_execution")
	assert.Equal(t, "gemini-3.8-pro-high", env["GH_AW_AGY_MODEL"])
	assert.Equal(t, "agy", env["CONFORMANCE_MARKER"])

	data.Network.Firewall.Enabled = false
	data.Sandbox.Agent.Disabled = true
	steps = engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1)
	content = strings.Join(steps[0], "\n")
	assert.NotContains(t, content, "awf --config")
	assert.NotContains(t, content, "AWF_REFLECT_ENABLED")
	assert.Contains(t, content, "GEMINI_API_KEY: ${{ secrets.GEMINI_API_KEY }}")
	assert.Contains(t, content, "agy_harness.cjs /opt/trusted/agy")
	assert.Equal(t, "gemini-3.8-pro-high", renderedStepEnvByID(t, content, "agentic_execution")["GH_AW_AGY_MODEL"])
}

type agyConformanceJob struct {
	Permissions    map[string]string `yaml:"permissions"`
	TimeoutMinutes int               `yaml:"timeout-minutes"`
	Secrets        map[string]string `yaml:"secrets"`
	Uses           string            `yaml:"uses"`
	If             string            `yaml:"if"`
	Steps          []map[string]any  `yaml:"steps"`
}

type agyConformanceWorkflow struct {
	On          map[string]any               `yaml:"on"`
	Permissions map[string]string            `yaml:"permissions"`
	Concurrency map[string]string            `yaml:"concurrency"`
	Jobs        map[string]agyConformanceJob `yaml:"jobs"`
}

func TestAgyProductionConformancePermissionsAreBoundedAndScoped(t *testing.T) {
	var caller agyConformanceWorkflow
	parent, err := os.ReadFile("../../.github/workflows/credentials-check.yml")
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(parent, &caller))
	binding := caller.Jobs["agy-conformance"]
	assert.Equal(t, map[string]string{"GEMINI_API_KEY": "${{ secrets.GEMINI_API_KEY }}"}, binding.Secrets)
	assert.Equal(t, map[string]string{"actions": "read", "contents": "read", "id-token": "write", "pull-requests": "read"}, binding.Permissions)
	assert.Equal(t, "${{ inputs['agy-conformance'] }}", binding.If)
	assert.Equal(t, "./.github/workflows/agy-conformance-reusable.lock.yml", binding.Uses)
	for _, entry := range []struct {
		id, trigger string
		credits     int
	}{
		{"engine-conformance-agy", "workflow_dispatch", 5},
		{"agy-conformance-reusable", "workflow_call", 5},
		{"smoke-agy", "workflow_dispatch", 50},
	} {
		t.Run(entry.id, func(t *testing.T) {
			lock, err := os.ReadFile("../../.github/workflows/" + entry.id + ".lock.yml")
			require.NoError(t, err)
			var callee agyConformanceWorkflow
			require.NoError(t, yaml.Unmarshal(lock, &callee))
			require.Len(t, callee.On, 1)
			assert.Contains(t, callee.On, entry.trigger)
			assert.Empty(t, callee.Permissions)
			if entry.trigger == "workflow_call" {
				assert.Contains(t, callee.Concurrency["group"], "${{ github.run_id }}")
			}
			if entry.id == "smoke-agy" {
				assert.Contains(t, callee.Jobs, "evals")
				assert.Contains(t, callee.Jobs, "push_evals_state")
			}
			for name, config := range callee.Jobs {
				allowedPermissions := map[string]string{"actions": "read", "contents": "read"}
				if entry.id == "smoke-agy" && name == "push_evals_state" {
					allowedPermissions = map[string]string{"contents": "write"}
				}
				if entry.id == "smoke-agy" && name == "push_evals_state" {
					allowedPermissions = map[string]string{"contents": "write"}
				}
				if entry.id == "agy-conformance-reusable" && name == "safe_outputs" {
					allowedPermissions["issues"] = "read"
					allowedPermissions["pull-requests"] = "read"
					assert.Equal(t, map[string]string{"issues": "read", "pull-requests": "read"}, config.Permissions)
				}
				if entry.id == "smoke-agy" && name == "safe_outputs" {
					allowedPermissions["issues"] = "read"
				}
				if entry.id == "smoke-agy" && (name == "pre_activation" || name == "activation") {
					allowedPermissions = map[string]string{
						"actions": "read", "contents": "read", "issues": "read", "pull-requests": "read",
					}
				}
				if entry.id == "smoke-agy" && name == "push_evals_state" {
					allowedPermissions = map[string]string{"contents": "write"}
					assert.Equal(t, allowedPermissions, config.Permissions, "only the eval state publisher may persist smoke eval results")
				}
				if entry.id == "engine-conformance-agy" {
					switch name {
					case "activation":
						// Binding writes only the queue branch; Issue projection runs later.
						allowedPermissions = map[string]string{"actions": "read", "contents": "write", "id-token": "write"}
					case "conclusion":
						allowedPermissions = map[string]string{"actions": "read", "contents": "write", "issues": "write", "id-token": "write"}
					case "safe_outputs":
						allowedPermissions = map[string]string{"actions": "write", "contents": "write", "issues": "write"}
					}
					if name == "activation" || name == "safe_outputs" {
						assert.Equal(t, allowedPermissions, config.Permissions, "%s must have only its required queue permissions", name)
						continue
					}
				}
				if name == "activation" {
					allowedPermissions["id-token"] = "write"
					assert.Equal(t, "write", config.Permissions["id-token"])
				}
				if name == "conclusion" {
					if entry.id != "engine-conformance-agy" {
						allowedPermissions = map[string]string{"actions": "read", "id-token": "write"}
						if entry.id == "agy-conformance-reusable" || entry.id == "smoke-agy" {
							allowedPermissions["issues"] = "read"
						}
					}
					for _, step := range config.Steps {
						if step["id"] == "mint-otlp-oidc-token" {
							allowedPermissions["id-token"] = "write"
						}
					}
					assert.Equal(t, allowedPermissions, config.Permissions, "conclusion must have only its required reporting permissions")
				}
				for permission, level := range config.Permissions {
					expectedLevel, allowed := allowedPermissions[permission]
					assert.True(t, allowed, "%s must not grant unscoped %s permission", name, permission)
					assert.Equal(t, expectedLevel, level, "%s must use the scoped %s permission", name, permission)
				}
				if entry.id == "engine-conformance-agy" {
					assert.Equal(t, allowedPermissions, config.Permissions, "%s must retain queue-worker permissions", name)
				}
			}
			steps, _, _ := agyConformanceStepContent(callee)
			callback := steps["Report admission conclusion"]
			require.NotNil(t, callback)
			assert.Equal(t, "always() && vars.GH_AW_DEFAULT_ADMISSION_URL != ''", callback["if"])
			callbackWith, ok := callback["with"].(map[string]any)
			require.True(t, ok)
			assert.Contains(t, callbackWith["script"], "conclusion_admission.cjs")
			callbackEnv, ok := callback["env"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "${{ steps.upload-usage-artifact.outputs.artifact-id }}", callbackEnv["GH_AW_USAGE_ARTIFACT_ID"])
			assert.Equal(t, "${{ steps.upload-usage-artifact-retry.outputs.artifact-id }}", callbackEnv["GH_AW_USAGE_ARTIFACT_RETRY_ID"])
			assert.Equal(t, 10, callee.Jobs["agent"].TimeoutMinutes)
			assert.Equal(t, 2, callee.Jobs["safe_outputs"].TimeoutMinutes)
			assert.Contains(t, string(lock), fmt.Sprintf(`GH_AW_MAX_AI_CREDITS="%d"`, entry.credits))
			assert.Contains(t, string(lock), `GH_AW_ADMISSION_MAX_AI_CREDITS`)
			assert.Contains(t, string(lock), `\"maxCacheMisses\":12`)
			if entry.id == "engine-conformance-agy" {
				assert.NotContains(t, string(lock), `GH_AW_SAFE_OUTPUTS_STAGED: "true"`,
					"queue workers must settle Claims without workflow-wide staging")
				assert.Contains(t, string(lock), `\"noop\":{\"max\":2,\"report-as-issue\":\"false\"}`,
					"the conformance noop must remain probe-only")
			} else {
				assert.Contains(t, string(lock), `GH_AW_SAFE_OUTPUTS_STAGED: "true"`)
			}
			assert.Contains(t, string(lock), `"threat_detection":{"mode":"disabled"}`)
			assert.NotContains(t, callee.Jobs, "detection")
			assertAgyConformanceProbes(t, callee, false)
		})
	}
}

func TestAgyConformanceEntryPointsShareConfiguration(t *testing.T) {
	var canonical map[string]any
	readConformanceFrontmatter(t, "../../.github/workflows/engine-conformance-agy.md", &canonical)
	assert.Equal(t, map[string]any{"workflow_dispatch": nil}, canonical["on"])
	assert.Equal(t, []any{"shared/agy-conformance.md", "shared/engine-conformance-worker.md"}, canonical["imports"])
	assert.Equal(t, map[string]any{
		"cli-proxy":  false,
		"work-queue": map[string]any{"worker": true, "require-assignment": true},
	}, canonical["tools"])
	canonical["imports"] = []any{"shared/agy-conformance.md"}
	delete(canonical, "tools")
	assert.EqualValues(t, 5, canonical["max-ai-credits"])
	canonical["imports"] = []any{"shared/agy-conformance.md"}
	delete(canonical, "tools")
	delete(canonical, "name")
	delete(canonical, "description")
	delete(canonical, "on")
	delete(canonical, "max-ai-credits")
	delete(canonical, "imports")
	delete(canonical, "tools")
	safeOutputs, ok := canonical["safe-outputs"].(map[string]any)
	require.True(t, ok)
	require.NotContains(t, safeOutputs, "staged", "queue workers must keep Claim settlement live")
	safeOutputs["staged"] = true
	for _, entry := range []struct {
		id, trigger string
		credits     int
	}{
		{"agy-conformance-reusable", "workflow_call", 5},
		{"smoke-agy", "workflow_dispatch", 50},
	} {
		t.Run(entry.id, func(t *testing.T) {
			var source map[string]any
			readConformanceFrontmatter(t, "../../.github/workflows/"+entry.id+".md", &source)
			expectedTriggers := map[string]any{entry.trigger: nil}
			if entry.id == "smoke-agy" {
				assert.Equal(t, []any{
					map[string]any{
						"id":       "native_challenge_transport",
						"question": "Does the output show native MCP invocation of agy-native native_challenge with the fixture fileNonce rather than a CLI or HTTP substitute?",
					},
					map[string]any{
						"id":       "native_infrastructure_transport",
						"question": "Does the output show native MCP invocation of mcpscripts native_infrastructure_challenge with the same fixture fileNonce?",
					},
					map[string]any{
						"id":       "native_completion",
						"question": "Does the agent emit exactly one final native safeoutputs noop with message Conformance probes completed after the probes?",
					},
				}, source["evals"], "the smoke entry point must retain its native conformance evals")
				expectedTriggers["slash_command"] = map[string]any{
					"name":     "smoke-agy",
					"strategy": "centralized",
					"events":   []any{"issues", "issue_comment", "pull_request", "pull_request_comment"},
				}
				expectedTriggers["label_command"] = map[string]any{
					"name":         "smoke",
					"events":       []any{"pull_request"},
					"remove_label": false,
				}
				expectedTriggers["reaction"] = "none"
				expectedTriggers["status-comment"] = false
			}
			assert.Equal(t, expectedTriggers, source["on"])
			assert.Equal(t, []any{"shared/agy-conformance.md"}, source["imports"])
			assert.EqualValues(t, entry.credits, source["max-ai-credits"])
			delete(source, "name")
			delete(source, "description")
			delete(source, "on")
			delete(source, "max-ai-credits")
			delete(source, "imports")
			delete(source, "tools")
			if entry.id == "smoke-agy" {
				evals, ok := source["evals"].([]any)
				require.True(t, ok)
				require.Len(t, evals, 3)
				for index, expectedID := range []string{
					"native_challenge_transport",
					"native_infrastructure_transport",
					"native_completion",
				} {
					eval, ok := evals[index].(map[string]any)
					require.True(t, ok)
					assert.Equal(t, expectedID, eval["id"])
				}
				delete(source, "evals")
			}
			delete(source, "evals")
			assert.Equal(t, canonical, source, "all compilation paths must retain identical gate configuration")
		})
	}
}

func TestAgySmokeSlashCommandIsCentrallyRouted(t *testing.T) {
	router, err := os.ReadFile("../../.github/workflows/agentic_commands.yml")
	require.NoError(t, err)
	assert.Contains(t, routeEnv(t, string(router))["GH_AW_SLASH_ROUTING"], `"smoke-agy":[{"workflow":"smoke-agy","events":["issue_comment","issues","pull_request","pull_request_comment"]}]`)
	lock, err := os.ReadFile("../../.github/workflows/smoke-agy.lock.yml")
	require.NoError(t, err)
	assert.Contains(t, string(lock), `GH_AW_COMMANDS: "[\"smoke-agy\"]"`)
}

func TestAgySmokeLabelCommandIsCentrallyRouted(t *testing.T) {
	router, err := os.ReadFile("../../.github/workflows/agentic_commands.yml")
	require.NoError(t, err)
	assert.Contains(t, routeEnv(t, string(router))["GH_AW_LABEL_ROUTING"], `"smoke":[{"workflow":"smoke-agy","events":["pull_request"]}`)
	lock, err := os.ReadFile("../../.github/workflows/smoke-agy.lock.yml")
	require.NoError(t, err)
	assert.Contains(t, string(lock), `fromJSON(github.event.inputs.aw_context || '{}').trigger_label == 'smoke'`)
	assert.NotContains(t, string(lock), "remove_trigger_label")
}

func assertAgyConformanceProbes(t *testing.T, compiled agyConformanceWorkflow, workQueueCLIServer bool) {
	t.Helper()
	steps, environment, commands := agyConformanceStepContent(compiled)
	execution := steps["Execute experimental Agy CLI"]
	require.NotNil(t, execution)
	assert.Equal(t, "agentic_execution", execution["id"])
	assert.EqualValues(t, 10, execution["timeout-minutes"])
	for _, path := range []string{"shared/agy-conformance.md", "shared/engine-conformance.md"} {
		var source struct {
			PreAgentSteps []map[string]any `yaml:"pre-agent-steps"`
			PostSteps     []map[string]any `yaml:"post-steps"`
			MCPScripts    map[string]struct {
				Script string `yaml:"script"`
			} `yaml:"mcp-scripts"`
		}
		readConformanceFrontmatter(t, "../../.github/workflows/"+path, &source)
		for _, expected := range append(source.PreAgentSteps, source.PostSteps...) {
			assertAgyConformanceStep(t, steps[expected["name"].(string)], expected)
		}
		for name, tool := range source.MCPScripts {
			indented := strings.ReplaceAll(strings.TrimSpace(tool.Script), "\n", "\n    ")
			assert.Contains(t, commands, indented, "%s handler must survive compilation", name)
		}
	}
	for _, expected := range []string{"conformance-agy", "mcpscripts conformance_challenge", "safeoutputs noop", "native MCP server `agy-native`", "native MCP server\n`mcpscripts`", "native MCP server\n`safeoutputs`"} {
		assert.Contains(t, environment, expected, "compiled environment/prompt must retain %s", expected)
	}
	for _, expected := range []string{`"agy-native"`, `"native-challenge"`, "--exclude-env GEMINI_API_KEY"} {
		assert.Contains(t, commands, expected, "compiled commands must retain %s", expected)
	}
	if workQueueCLIServer {
		assert.Contains(t, commands, `export GH_AW_MCP_CLI_SERVERS='["agy-native","mcpscripts","safeoutputs","work-queue"]'`)
		assert.Contains(t, environment, "Without a valid matching assignment, stop with an error; never run standalone.")
	} else {
		assert.NotContains(t, commands, "export GH_AW_MCP_CLI_SERVERS=")
	}
}

func agyConformanceStepContent(compiled agyConformanceWorkflow) (map[string]map[string]any, string, string) {
	steps := make(map[string]map[string]any)
	var environment, commands strings.Builder
	for _, config := range compiled.Jobs {
		for _, step := range config.Steps {
			if name, ok := step["name"].(string); ok {
				steps[name] = step
			}
			if env, ok := step["env"].(map[string]any); ok {
				for _, value := range env {
					if text, ok := value.(string); ok {
						environment.WriteString(text + "\n")
					}
				}
			}
			if run, ok := step["run"].(string); ok {
				commands.WriteString(run + "\n")
			}
		}
	}
	return steps, environment.String(), commands.String()
}

func assertAgyConformanceStep(t *testing.T, actual, expected map[string]any) {
	t.Helper()
	name := expected["name"].(string)
	require.NotNil(t, actual, "compiled gate must retain %s", name)
	encoded, err := yaml.Marshal(expected)
	require.NoError(t, err)
	encoded = []byte(strings.ReplaceAll(string(encoded), "${{ github.aw.import-inputs.engine-id }}", "agy"))
	require.NoError(t, yaml.Unmarshal(encoded, &expected))
	if with, ok := expected["with"].(map[string]any); ok {
		with["retention-days"] = "${{ vars.GH_AW_DEFAULT_ARTIFACT_RETENTION_DAYS || '2' }}"
	}
	for _, key := range []string{"run", "if", "env", "with"} {
		if value, exists := expected[key]; exists {
			assert.Equal(t, value, actual[key], "%s must retain %s", name, key)
		}
	}
}

func TestAgyRejectsUnverifiedEngineProfiles(t *testing.T) {
	for _, tt := range []struct {
		name    string
		config  EngineConfig
		budgets budgets.Config
		field   string
	}{
		{"provider", EngineConfig{LLMProvider: "openai"}, budgets.Config{}, "engine.provider"},
		{"permission mode", EngineConfig{PermissionMode: "plan"}, budgets.Config{}, "engine.permission-mode"},
		{"configuration", EngineConfig{Config: `{"modelProvider":"vertex"}`}, budgets.Config{}, "engine.config"},
		{"driver", EngineConfig{Driver: "custom.cjs"}, budgets.Config{}, "engine.driver"},
		{"retry policy", EngineConfig{HarnessMaxRetries: "3"}, budgets.Config{}, "engine.harness"},
		{"max turns", EngineConfig{}, budgets.Config{MaxTurns: "5"}, "max-turns"},
		{"continuations", EngineConfig{MaxContinuations: 3}, budgets.Config{}, "max-continuations"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validateAgyEngineConfig(&tt.config, tt.budgets)
			require.ErrorContains(t, err, tt.field)
		})
	}
}
