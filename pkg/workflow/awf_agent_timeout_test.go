//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func awfConfigAgentTimeout(t *testing.T, jsonStr string) (int, bool) {
	t.Helper()
	var parsed struct {
		Container *struct {
			AgentTimeout *int `json:"agentTimeout"`
		} `json:"container"`
	}
	require.NoError(t, json.Unmarshal([]byte(jsonStr), &parsed))
	if parsed.Container == nil || parsed.Container.AgentTimeout == nil {
		return 0, false
	}
	return *parsed.Container.AgentTimeout, true
}

func TestBuildAWFConfigJSON_AgentTimeoutDockerRuntime(t *testing.T) {
	supported := string(constants.AWFAgentTimeoutSteeringMinVersion)

	tests := []struct {
		name           string
		timeoutMinutes string
		version        string
		wantTimeout    int
		wantPresent    bool
	}{
		{name: "literal timeout on supported AWF", timeoutMinutes: "timeout-minutes: 45", version: supported, wantTimeout: 45, wantPresent: true},
		{name: "literal timeout on latest AWF", timeoutMinutes: "timeout-minutes: 45", version: "latest", wantTimeout: 45, wantPresent: true},
		{name: "omitted timeout uses the agent step default", timeoutMinutes: "", version: supported, wantTimeout: 20, wantPresent: true},
		{name: "expression timeout is omitted", timeoutMinutes: "timeout-minutes: ${{ inputs.timeout }}", version: supported},
		{name: "runtime-variable default timeout is omitted", timeoutMinutes: "timeout-minutes: " + compilerenv.BuildTimeoutMinutesExpression(compilerenv.DefaultTimeoutMinutes, 20), version: supported},
		{name: "unsupported AWF version", timeoutMinutes: "timeout-minutes: 45", version: "v0.28.50"},
		{name: "default AWF version", timeoutMinutes: "timeout-minutes: 45", version: "", wantTimeout: 45, wantPresent: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(compilerenv.DefaultTimeoutMinutes, "")
			jsonStr, err := BuildAWFConfigJSON(AWFCommandConfig{
				EngineName:     "copilot",
				AllowedDomains: "github.com",
				WorkflowData: &WorkflowData{
					EngineConfig:   &EngineConfig{ID: "copilot"},
					TimeoutMinutes: tt.timeoutMinutes,
					NetworkPermissions: &NetworkPermissions{
						Firewall: &FirewallConfig{Enabled: true, Version: tt.version},
					},
				},
			})
			require.NoError(t, err)
			got, present := awfConfigAgentTimeout(t, jsonStr)
			assert.Equal(t, tt.wantPresent, present, "agentTimeout presence: %s", jsonStr)
			assert.Equal(t, tt.wantTimeout, got)
		})
	}
}

func TestResolveAWFAgentTimeoutMinutesNeverBelowStepTimeout(t *testing.T) {
	t.Setenv(compilerenv.DefaultTimeoutMinutes, "")
	firewall := &FirewallConfig{Enabled: true, Version: string(constants.AWFAgentTimeoutSteeringMinVersion)}

	t.Run("raised to the literal step timeout", func(t *testing.T) {
		timeout := TemplatableInt32("60")
		data := &WorkflowData{
			TimeoutMinutes:    "timeout-minutes: 30",
			ParsedFrontmatter: &FrontmatterConfig{TimeoutMinutes: &timeout},
		}
		assert.Equal(t, 60, resolveAWFAgentTimeoutMinutes(data, firewall))
	})

	t.Run("omitted when the step timeout is an expression", func(t *testing.T) {
		timeout := TemplatableInt32("${{ inputs.timeout }}")
		data := &WorkflowData{
			TimeoutMinutes:    "timeout-minutes: 30",
			ParsedFrontmatter: &FrontmatterConfig{TimeoutMinutes: &timeout},
		}
		assert.Zero(t, resolveAWFAgentTimeoutMinutes(data, firewall))
	})
}

func TestResolveAWFAgentTimeoutMinutesUsesEffectiveStepTimeout(t *testing.T) {
	for _, runtime := range []AgentRuntime{"", AgentRuntimeCloudHypervisor, AgentRuntimeNVX} {
		name := string(runtime)
		if name == "" {
			name = "docker"
		}
		t.Run(name, func(t *testing.T) {
			firewall := &FirewallConfig{Enabled: true, Version: string(constants.AWFAgentTimeoutSteeringMinVersion)}
			data := &WorkflowData{
				TimeoutMinutes: "timeout-minutes: 60",
				NetworkPermissions: &NetworkPermissions{
					Firewall: firewall,
				},
				SandboxConfig: &SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf", Runtime: runtime}},
			}

			literal := TemplatableInt32("30")
			data.ParsedFrontmatter = &FrontmatterConfig{TimeoutMinutes: &literal}
			assert.Equal(t, 30, resolveAWFAgentTimeoutMinutes(data, firewall))

			expression := TemplatableInt32("${{ fromJSON(vars.AGENT_TIMEOUT || '30') }}")
			data.ParsedFrontmatter.TimeoutMinutes = &expression
			assert.Zero(t, resolveAWFAgentTimeoutMinutes(data, firewall))
			assert.Equal(t, expression.String(), awfRuntimeAgentTimeoutExpression(data))
		})
	}

	t.Run("step default is independent of the compiler environment", func(t *testing.T) {
		t.Setenv(compilerenv.DefaultTimeoutMinutes, "45")
		firewall := &FirewallConfig{Enabled: true, Version: string(constants.AWFAgentTimeoutSteeringMinVersion)}
		assert.Equal(t, 20, resolveAWFAgentTimeoutMinutes(&WorkflowData{}, firewall))
	})
}

func TestBuildAWFConfigJSON_AgentTimeoutThreatDetection(t *testing.T) {
	tests := []struct {
		name        string
		version     string
		jobs        map[string]any
		wantTimeout int
		wantPresent bool
	}{
		{name: "default detection job timeout", version: string(constants.AWFAgentTimeoutSteeringMinVersion), wantTimeout: 10, wantPresent: true},
		{
			name:        "configured detection job timeout",
			version:     string(constants.AWFAgentTimeoutSteeringMinVersion),
			jobs:        map[string]any{string(constants.DetectionJobName): map[string]any{"timeout-minutes": 15}},
			wantTimeout: 15,
			wantPresent: true,
		},
		{name: "unsupported AWF version", version: "v0.28.50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &WorkflowData{
				AI:             "copilot",
				TimeoutMinutes: "timeout-minutes: 45",
				Jobs:           tt.jobs,
				NetworkPermissions: &NetworkPermissions{
					Firewall: &FirewallConfig{Enabled: true, Version: tt.version},
				},
			}
			detection := buildThreatDetectionWorkflowData(source, "copilot")
			jsonStr, err := BuildAWFConfigJSON(AWFCommandConfig{
				EngineName:     "copilot",
				AllowedDomains: "github.com",
				WorkflowData:   detection,
			})
			require.NoError(t, err)
			got, present := awfConfigAgentTimeout(t, jsonStr)
			assert.Equal(t, tt.wantPresent, present, "agentTimeout presence: %s", jsonStr)
			assert.Equal(t, tt.wantTimeout, got)
		})
	}
}

func TestCompileWorkflow_AgentTimeoutDockerRuntime(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    []string
	}{
		{name: "supported AWF version", version: string(constants.AWFAgentTimeoutSteeringMinVersion), want: []string{"45", "10"}},
		{name: "unsupported AWF version", version: "v0.28.50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowsDir := t.TempDir()
			markdown := `---
on:
  workflow_dispatch:
engine:
  id: copilot
  model-routing: false
strict: false
timeout-minutes: 45
sandbox:
  agent:
    id: awf
    version: ` + tt.version + `
safe-outputs:
  create-issue:
---

# Test agentTimeout
`
			testFile := filepath.Join(workflowsDir, "test-agent-timeout.md")
			require.NoError(t, os.WriteFile(testFile, []byte(markdown), 0o644))
			require.NoError(t, NewCompiler().CompileWorkflow(testFile))

			lockContent, err := os.ReadFile(filepath.Join(workflowsDir, "test-agent-timeout.lock.yml"))
			require.NoError(t, err)
			matches := regexp.MustCompile(`\\"agentTimeout\\":(\d+)`).FindAllStringSubmatch(string(lockContent), -1)
			got := make([]string, 0, len(matches))
			for _, match := range matches {
				got = append(got, match[1])
			}
			if len(tt.want) == 0 {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, tt.want, got, "agent and detection AWF configs should carry their own step timeouts")
		})
	}
}

func TestCompileWorkflow_AgentTimeoutExpressionStepTimeout(t *testing.T) {
	const agentTimeoutArg = `${GH_AW_ENGINE_STEP_TIMEOUT_MINUTES:+--agent-timeout "$GH_AW_ENGINE_STEP_TIMEOUT_MINUTES"}`
	stepTimeoutExpr := compilerenv.BuildTimeoutMinutesExpression(compilerenv.DefaultTimeoutMinutes, int(constants.DefaultAgenticWorkflowTimeout.Minutes()))

	tests := []struct {
		name    string
		engine  string
		version string
		want    bool
	}{
		{name: "copilot on supported AWF version", engine: "copilot", version: string(constants.AWFAgentTimeoutSteeringMinVersion), want: true},
		{name: "claude on supported AWF version", engine: "claude", version: string(constants.AWFAgentTimeoutSteeringMinVersion), want: true},
		{name: "codex on supported AWF version", engine: "codex", version: string(constants.AWFAgentTimeoutSteeringMinVersion), want: true},
		{name: "unsupported AWF version", engine: "copilot", version: "v0.28.50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(compilerenv.DefaultTimeoutMinutes, "")
			workflowsDir := t.TempDir()
			markdown := `---
on:
  workflow_dispatch:
engine: ` + tt.engine + `
strict: false
sandbox:
  agent:
    id: awf
    version: ` + tt.version + `
---

# Test runtime agentTimeout
`
			testFile := filepath.Join(workflowsDir, "test-agent-timeout.md")
			require.NoError(t, os.WriteFile(testFile, []byte(markdown), 0o644))
			require.NoError(t, NewCompiler().CompileWorkflow(testFile))

			lockBytes, err := os.ReadFile(filepath.Join(workflowsDir, "test-agent-timeout.lock.yml"))
			require.NoError(t, err)
			lockContent := string(lockBytes)
			assert.NotRegexp(t, `\\"agentTimeout\\":\d+`, lockContent, "expression timeouts cannot be emitted as integer container.agentTimeout")

			agentStepStart := strings.Index(lockContent, "id: agentic_execution")
			require.NotEqual(t, -1, agentStepStart, "agent step should be present")
			agentStep := lockContent[agentStepStart:]
			if next := strings.Index(agentStep, "\n      - name:"); next != -1 {
				agentStep = agentStep[:next]
			}
			assert.Contains(t, agentStep, "timeout-minutes: "+stepTimeoutExpr)

			if !tt.want {
				assert.NotContains(t, lockContent, "--agent-timeout")
				assert.NotContains(t, agentStep, "GH_AW_ENGINE_STEP_TIMEOUT_MINUTES")
				return
			}
			assert.Contains(t, agentStep, agentTimeoutArg, "awf should receive the runtime step timeout")
			assert.Contains(t, agentStep, "GH_AW_ENGINE_STEP_TIMEOUT_MINUTES: "+stepTimeoutExpr, "agent step env should carry the runtime step timeout")
		})
	}
}

func TestCompileWorkflow_AgentTimeoutExpressionMicroVM(t *testing.T) {
	defaultExpression := compilerenv.BuildTimeoutMinutesExpression(compilerenv.DefaultTimeoutMinutes, int(constants.DefaultAgenticWorkflowTimeout.Minutes()))
	const customExpression = "${{ fromJSON(vars.AGENT_TIMEOUT || '35') }}"
	const agentTimeoutArg = `${GH_AW_ENGINE_STEP_TIMEOUT_MINUTES:+--agent-timeout "$GH_AW_ENGINE_STEP_TIMEOUT_MINUTES"}`
	const nvxConfig = `
    nvx:
      preview: true
      network-isolation: true
      api-proxy: true
      layer-path: /tmp/nvx/guest-layer
      openvmm-path: /tmp/nvx/openvmm
      kernel-path: /tmp/nvx/vmlinux
      initramfs-path: /tmp/nvx/initramfs.cpio.gz
      artifact-manifest-path: /tmp/nvx/nvx-test-x86_64.manifest.json
      artifact-manifest-bundle-path: /tmp/nvx/nvx-test-x86_64.manifest.sigstore.jsonl`

	tests := []struct {
		name        string
		runtime     string
		version     string
		extra       string
		timeoutLine string
		expression  string
	}{
		{name: "cloud default", runtime: "cloud-hypervisor", version: "v0.29.23", expression: defaultExpression},
		{name: "cloud explicit expression", runtime: "cloud-hypervisor", version: "v0.29.23", timeoutLine: "timeout-minutes: " + customExpression, expression: customExpression},
		{name: "cloud legacy hard timeout", runtime: "cloud-hypervisor", version: "v0.28.11", expression: defaultExpression},
		{name: "nvx default", runtime: "nvx", version: "v0.29.23", extra: nvxConfig, expression: defaultExpression},
		{name: "nvx explicit expression", runtime: "nvx", version: "v0.29.23", extra: nvxConfig, timeoutLine: "timeout-minutes: " + customExpression, expression: customExpression},
		{name: "nvx legacy hard timeout", runtime: "nvx", version: "v0.28.49", extra: nvxConfig, expression: defaultExpression},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(compilerenv.DefaultTimeoutMinutes, "")
			workflowsDir := t.TempDir()
			markdown := `---
on:
  workflow_dispatch:
engine:
  id: copilot
  model-routing: false
strict: false
` + tt.timeoutLine + `
sandbox:
  agent:
    id: awf
    runtime: ` + tt.runtime + `
    version: ` + tt.version + tt.extra + `
---

# Test runtime agentTimeout
`
			testFile := filepath.Join(workflowsDir, "test-agent-timeout.md")
			require.NoError(t, os.WriteFile(testFile, []byte(markdown), 0o644))
			require.NoError(t, NewCompiler().CompileWorkflow(testFile))

			lockBytes, err := os.ReadFile(filepath.Join(workflowsDir, "test-agent-timeout.lock.yml"))
			require.NoError(t, err)
			lockContent := string(lockBytes)
			agentStepStart := strings.Index(lockContent, "id: agentic_execution")
			require.NotEqual(t, -1, agentStepStart)
			agentStep := lockContent[agentStepStart:]
			if next := strings.Index(agentStep, "\n      - name:"); next != -1 {
				agentStep = agentStep[:next]
			}

			assert.Contains(t, agentStep, "timeout-minutes: "+tt.expression, "agent step should use its timeout expression")
			assert.NotRegexp(t, `\\"agentTimeout\\":\d+`, agentStep)
			assert.Contains(t, agentStep, "GH_AW_ENGINE_STEP_TIMEOUT_MINUTES: "+tt.expression, "agent step should expose the timeout expression")
			assert.Contains(t, agentStep, agentTimeoutArg, "AWF should receive the resolved timeout")
		})
	}
}
