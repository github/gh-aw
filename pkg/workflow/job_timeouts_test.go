//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveAgentJobTimeoutValue(t *testing.T) {
	t.Run("defaults to the built-in positive integer", func(t *testing.T) {
		assert.Equal(t, "60", resolveAgentJobTimeoutValue(&WorkflowData{}))
	})

	t.Run("ignores the agentic step timeout default", func(t *testing.T) {
		data := &WorkflowData{TimeoutMinutes: "timeout-minutes: ${{ fromJSON(vars.GH_AW_DEFAULT_TIMEOUT_MINUTES || '20') }}"}
		assert.Equal(t, "60", resolveAgentJobTimeoutValue(data))
	})

	t.Run("keeps the job default when the step timeout is shorter", func(t *testing.T) {
		data := &WorkflowData{TimeoutMinutes: "timeout-minutes: 30"}
		assert.Equal(t, "60", resolveAgentJobTimeoutValue(data))
	})

	t.Run("raises the job default to cover a longer step timeout", func(t *testing.T) {
		data := &WorkflowData{TimeoutMinutes: "timeout-minutes: 120"}
		assert.Equal(t, "120", resolveAgentJobTimeoutValue(data))
	})

	t.Run("uses jobs.agent.timeout-minutes when configured", func(t *testing.T) {
		data := &WorkflowData{
			TimeoutMinutes: "timeout-minutes: 120",
			Jobs: map[string]any{
				string(constants.AgentJobName): map[string]any{"timeout-minutes": 90},
			},
		}
		assert.Equal(t, "90", resolveAgentJobTimeoutValue(data))
	})

	t.Run("ignores a jobs.agent.timeout-minutes expression override", func(t *testing.T) {
		data := &WorkflowData{
			Jobs: map[string]any{
				string(constants.AgentJobName): map[string]any{"timeout-minutes": "${{ inputs.agent-timeout }}"},
			},
		}
		assert.Equal(t, "60", resolveAgentJobTimeoutValue(data))
	})
}

func TestResolveDetectionJobTimeoutValue(t *testing.T) {
	t.Run("defaults to the built-in positive integer", func(t *testing.T) {
		assert.Equal(t, "10", resolveDetectionJobTimeoutValue(&WorkflowData{}))
	})

	t.Run("is independent from jobs.agent.timeout-minutes", func(t *testing.T) {
		data := &WorkflowData{
			TimeoutMinutes: "timeout-minutes: 120",
			Jobs: map[string]any{
				string(constants.AgentJobName): map[string]any{"timeout-minutes": 90},
			},
		}
		assert.Equal(t, "10", resolveDetectionJobTimeoutValue(data))
	})

	t.Run("uses jobs.detection.timeout-minutes when configured", func(t *testing.T) {
		data := &WorkflowData{
			Jobs: map[string]any{
				string(constants.DetectionJobName): map[string]any{"timeout-minutes": 25},
			},
		}
		assert.Equal(t, "25", resolveDetectionJobTimeoutValue(data))
		run := newDetectionBase(data, "copilot", actionPinServices{})
		assert.Equal(t, "25", resolveStepTimeoutValue(run))
	})
}

func TestResolveStepTimeoutValueIgnoresAgentJobOverride(t *testing.T) {
	data := &WorkflowData{
		TimeoutMinutes: "timeout-minutes: 30",
		Jobs: map[string]any{
			string(constants.AgentJobName): map[string]any{"timeout-minutes": 90},
		},
	}
	assert.Equal(t, "30", resolveStepTimeoutValue(data))
}

// TestGeneratedAgentJobTimeoutMinutes verifies that the generated agent job is
// bounded by its own timeout, independently from the agentic step timeout.
func TestGeneratedAgentJobTimeoutMinutes(t *testing.T) {
	tests := []struct {
		name            string
		frontmatter     string
		wantJobTimeout  any
		wantStepTimeout any
	}{
		{
			name:            "defaults",
			frontmatter:     "",
			wantJobTimeout:  uint64(60),
			wantStepTimeout: "${{ fromJSON(vars.GH_AW_DEFAULT_TIMEOUT_MINUTES || '20') }}",
		},
		{
			name:            "top-level timeout bounds the step with AWF teardown headroom",
			frontmatter:     "timeout-minutes: 45\n",
			wantJobTimeout:  uint64(60),
			wantStepTimeout: uint64(47),
		},
		{
			name:            "jobs.agent.timeout-minutes bounds the job only",
			frontmatter:     "jobs:\n  agent:\n    timeout-minutes: 90\n",
			wantJobTimeout:  uint64(90),
			wantStepTimeout: "${{ fromJSON(vars.GH_AW_DEFAULT_TIMEOUT_MINUTES || '20') }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "agent-job-timeout")
			workflowPath := filepath.Join(tmpDir, "agent-job-timeout.md")
			workflow := "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\n" + tt.frontmatter + "---\n\n# Test workflow\n"
			require.NoError(t, os.WriteFile(workflowPath, []byte(workflow), 0o644))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

			lockContent, err := os.ReadFile(filepath.Join(tmpDir, "agent-job-timeout.lock.yml"))
			require.NoError(t, err)

			var lock map[string]any
			require.NoError(t, yaml.Unmarshal(lockContent, &lock))
			jobs, ok := lock["jobs"].(map[string]any)
			require.True(t, ok)
			agent, ok := jobs[string(constants.AgentJobName)].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, tt.wantJobTimeout, agent["timeout-minutes"])

			steps, ok := agent["steps"].([]any)
			require.True(t, ok)
			for _, rawStep := range steps {
				step, ok := rawStep.(map[string]any)
				if !ok || step["id"] != "agentic_execution" {
					continue
				}
				assert.Equal(t, tt.wantStepTimeout, step["timeout-minutes"])
				return
			}
			t.Fatal("agentic_execution step not found")
		})
	}
}

func TestGeneratedAgentJobTimeoutMinutes_ImportedFromSharedWorkflow(t *testing.T) {
	tmpDir := testutil.TempDir(t, "agent-job-timeout-imported")
	sharedPath := filepath.Join(tmpDir, "shared-timeout.md")
	sharedWorkflow := `---
jobs:
  agent:
    timeout-minutes: 75
---
`
	require.NoError(t, os.WriteFile(sharedPath, []byte(sharedWorkflow), 0o644))

	mainWorkflowPath := filepath.Join(tmpDir, "agent-job-timeout-imported.md")
	mainWorkflow := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
imports:
  - ./shared-timeout.md
---

# Test workflow
`
	require.NoError(t, os.WriteFile(mainWorkflowPath, []byte(mainWorkflow), 0o644))
	require.NoError(t, NewCompiler().CompileWorkflow(mainWorkflowPath))

	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "agent-job-timeout-imported.lock.yml"))
	require.NoError(t, err)

	var lock map[string]any
	require.NoError(t, yaml.Unmarshal(lockContent, &lock))
	jobs, ok := lock["jobs"].(map[string]any)
	require.True(t, ok)
	agent, ok := jobs[string(constants.AgentJobName)].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, uint64(75), agent["timeout-minutes"])
}

func TestClaudeAndCodexEnginesTimeoutEnv(t *testing.T) {
	defaultTimeout := strconv.Itoa(int(constants.DefaultAgenticWorkflowTimeout / time.Minute))
	literalTimeout := TemplatableInt32("35")
	exprTimeout := TemplatableInt32("${{ inputs.timeout }}")

	engines := []struct {
		id     string
		engine WorkflowExecutor
	}{
		{id: "claude", engine: NewClaudeEngine()},
		{id: "codex", engine: NewCodexEngine()},
	}

	cases := []struct {
		name     string
		build    func(engineID string) *WorkflowData
		expected string
	}{
		{
			name: "default timeout",
			build: func(engineID string) *WorkflowData {
				return &WorkflowData{
					DisplayName: "default-timeout-" + engineID,
					Engine:      &EngineConfig{ID: engineID},
				}
			},
			expected: defaultTimeout,
		},
		{
			name: "explicit literal timeout",
			build: func(engineID string) *WorkflowData {
				return &WorkflowData{
					DisplayName:    "literal-timeout-" + engineID,
					Engine:         &EngineConfig{ID: engineID},
					TimeoutMinutes: "timeout-minutes: " + literalTimeout.String(),
				}
			},
			expected: "35",
		},
		{
			name: "expression timeout",
			build: func(engineID string) *WorkflowData {
				return &WorkflowData{
					DisplayName:    "expr-timeout-" + engineID,
					Engine:         &EngineConfig{ID: engineID},
					TimeoutMinutes: "timeout-minutes: " + exprTimeout.String(),
				}
			},
			expected: "${{ inputs.timeout }}",
		},
		{
			name: "dynamic enclave workflow",
			build: func(engineID string) *WorkflowData {
				data := dynamicEnclaveWorkflowData()
				data.Engine = &EngineConfig{ID: engineID}
				data.TimeoutMinutes = "timeout-minutes: 25"
				return data
			},
			expected: "25",
		},
	}

	for _, eng := range engines {
		for _, tc := range cases {
			t.Run(eng.id+"/"+tc.name, func(t *testing.T) {
				steps := eng.engine.GetExecutionSteps(NewMainEngineRun(tc.build(eng.id)), "test-log")
				require.Len(t, steps, 1)
				stepContent := strings.Join([]string(steps[0]), "\n")
				assert.Contains(t, stepContent, "timeout-minutes: "+tc.expected)
				assert.True(t, containsEnvValue(stepContent, "GH_AW_TIMEOUT_MINUTES", tc.expected),
					"expected GH_AW_TIMEOUT_MINUTES=%s in step env, got:\n%s", tc.expected, stepContent)
				assert.Equal(t, 1, strings.Count(stepContent, "GH_AW_TIMEOUT_MINUTES:"))
			})
		}
	}
}

func TestAWFStepAndJobTimeoutHeadroom(t *testing.T) {
	awfSupported := &FirewallConfig{Enabled: true, Version: string(constants.AWFAgentTimeoutSteeringMinVersion)}
	awfLegacy := &FirewallConfig{Enabled: true, Version: "v0.28.50"}

	tests := []struct {
		name            string
		timeout         string
		mutate          func(*WorkflowData)
		wantBudget      string
		wantAgentTO     int
		wantStepTimeout string
		wantJobTimeout  string
	}{
		{
			name:            "20m literal with AWF adds 2m step headroom inside 60m job default",
			timeout:         "timeout-minutes: 20",
			wantBudget:      "20",
			wantAgentTO:     20,
			wantStepTimeout: "22",
			wantJobTimeout:  "60",
		},
		{
			name:            "48m literal with AWF fits within 60m default job timeout",
			timeout:         "timeout-minutes: 48",
			wantBudget:      "48",
			wantAgentTO:     48,
			wantStepTimeout: "50",
			wantJobTimeout:  "60",
		},
		{
			name:            "49m literal with AWF raises implicit job timeout for setup and upload headroom",
			timeout:         "timeout-minutes: 49",
			wantBudget:      "49",
			wantAgentTO:     49,
			wantStepTimeout: "51",
			wantJobTimeout:  "61",
		},
		{
			name:            "60m literal with AWF pads step to 62 and implicit job to 72",
			timeout:         "timeout-minutes: 60",
			wantBudget:      "60",
			wantAgentTO:     60,
			wantStepTimeout: "62",
			wantJobTimeout:  "72",
		},
		{
			name:            "120m literal with AWF pads step to 122 and implicit job to 132",
			timeout:         "timeout-minutes: 120",
			wantBudget:      "120",
			wantAgentTO:     120,
			wantStepTimeout: "122",
			wantJobTimeout:  "132",
		},
		{
			name:    "explicit jobs.agent.timeout-minutes equal to budget clamps step headroom without shrinking budget",
			timeout: "timeout-minutes: 60",
			mutate: func(d *WorkflowData) {
				d.Jobs = map[string]any{string(constants.AgentJobName): map[string]any{"timeout-minutes": 60}}
			},
			wantBudget:      "60",
			wantAgentTO:     60,
			wantStepTimeout: "60",
			wantJobTimeout:  "60",
		},
		{
			name:    "explicit jobs.agent.timeout-minutes leaving 1m margin clamps step headroom to 1m",
			timeout: "timeout-minutes: 60",
			mutate: func(d *WorkflowData) {
				d.Jobs = map[string]any{string(constants.AgentJobName): map[string]any{"timeout-minutes": 61}}
			},
			wantBudget:      "60",
			wantAgentTO:     60,
			wantStepTimeout: "61",
			wantJobTimeout:  "61",
		},
		{
			name:    "explicit jobs.agent.timeout-minutes with room preserves full 2m step headroom",
			timeout: "timeout-minutes: 60",
			mutate: func(d *WorkflowData) {
				d.Jobs = map[string]any{string(constants.AgentJobName): map[string]any{"timeout-minutes": 90}}
			},
			wantBudget:      "60",
			wantAgentTO:     60,
			wantStepTimeout: "62",
			wantJobTimeout:  "90",
		},
		{
			name:    "explicit jobs.agent.timeout-minutes below budget is honored without shrinking agentTimeout",
			timeout: "timeout-minutes: 120",
			mutate: func(d *WorkflowData) {
				d.Jobs = map[string]any{string(constants.AgentJobName): map[string]any{"timeout-minutes": 90}}
			},
			wantBudget:      "120",
			wantAgentTO:     120,
			wantStepTimeout: "120",
			wantJobTimeout:  "90",
		},
		{
			name:            "GitHub-hosted runner caps implicit job headroom at 360 minutes",
			timeout:         "timeout-minutes: 355",
			wantBudget:      "355",
			wantAgentTO:     355,
			wantStepTimeout: "357",
			wantJobTimeout:  "360",
		},
		{
			name:            "GitHub-hosted runner at 360m does not exceed 360 or shrink budget",
			timeout:         "timeout-minutes: 360",
			wantBudget:      "360",
			wantAgentTO:     360,
			wantStepTimeout: "360",
			wantJobTimeout:  "360",
		},
		{
			name:            "GitHub-hosted ARM runner caps implicit job headroom",
			timeout:         "timeout-minutes: 355",
			mutate:          func(d *WorkflowData) { d.RunsOn = "runs-on: ubuntu-latest-arm" },
			wantBudget:      "355",
			wantAgentTO:     355,
			wantStepTimeout: "357",
			wantJobTimeout:  "360",
		},
		{
			name:            "self-hosted runner caps step at 360m while reserving job headroom beyond 360m",
			timeout:         "timeout-minutes: 360",
			mutate:          func(d *WorkflowData) { d.RunsOn = "runs-on: self-hosted" },
			wantBudget:      "360",
			wantAgentTO:     360,
			wantStepTimeout: "360",
			wantJobTimeout:  "370",
		},
		{
			name:            "custom ubuntu-prefixed runner label keeps full job headroom beyond 360m",
			timeout:         "timeout-minutes: 355",
			mutate:          func(d *WorkflowData) { d.RunsOn = "runs-on: ubuntu-build" },
			wantBudget:      "355",
			wantAgentTO:     355,
			wantStepTimeout: "357",
			wantJobTimeout:  "367",
		},
		{
			name:            "ubuntu-slim caps step headroom at 15 minutes without shrinking budget",
			timeout:         "timeout-minutes: 14",
			mutate:          func(d *WorkflowData) { d.RunsOn = "runs-on: ubuntu-slim" },
			wantBudget:      "14",
			wantAgentTO:     14,
			wantStepTimeout: "15",
			wantJobTimeout:  "60",
		},
		{
			name:    "non-AWF workflow leaves step and job timeouts unpadded",
			timeout: "timeout-minutes: 60",
			mutate: func(d *WorkflowData) {
				d.Network = NetworkPermissions{}
				d.Sandbox = SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}}
			},
			wantBudget:      "60",
			wantAgentTO:     0,
			wantStepTimeout: "60",
			wantJobTimeout:  "60",
		},
		{
			name:            "samples replay leaves job timeout unpadded without running AWF",
			timeout:         "timeout-minutes: 60",
			mutate:          func(d *WorkflowData) { d.WorkflowPolicy.Features = map[string]any{"samples": true} },
			wantBudget:      "60",
			wantAgentTO:     0,
			wantStepTimeout: "60",
			wantJobTimeout:  "60",
		},
		{
			name:            "legacy Docker AWF without agentTimeout leaves step and job timeouts unpadded",
			timeout:         "timeout-minutes: 60",
			mutate:          func(d *WorkflowData) { d.Network = NetworkPermissions{Firewall: awfLegacy} },
			wantBudget:      "60",
			wantAgentTO:     0,
			wantStepTimeout: "60",
			wantJobTimeout:  "60",
		},
		{
			name:    "cloud-hypervisor on legacy AWF still enforces literal agentTimeout and adds headroom",
			timeout: "timeout-minutes: 60",
			mutate: func(d *WorkflowData) {
				d.Network = NetworkPermissions{Firewall: awfLegacy}
				d.Sandbox = SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf", Runtime: AgentRuntimeCloudHypervisor}}
			},
			wantBudget:      "60",
			wantAgentTO:     60,
			wantStepTimeout: "62",
			wantJobTimeout:  "72",
		},

		{
			name:            "expression timeout passes through unchanged",
			timeout:         "timeout-minutes: ${{ inputs.timeout }}",
			wantBudget:      "${{ inputs.timeout }}",
			wantAgentTO:     0,
			wantStepTimeout: "${{ inputs.timeout }}",
			wantJobTimeout:  "60",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				TimeoutMinutes: tt.timeout,
				RunsOn:         "runs-on: ubuntu-latest",
				Network:        NetworkPermissions{Firewall: awfSupported},
			}
			if tt.mutate != nil {
				tt.mutate(data)
			}
			assert.Equal(t, tt.wantBudget, resolveStepTimeoutValue(data))
			assert.Equal(t, tt.wantAgentTO, awfEnforcedAgentTimeoutMinutes(data))
			assert.Equal(t, tt.wantStepTimeout, resolveExecutionStepTimeoutValue(NewMainEngineRun(data)))
			assert.Equal(t, tt.wantJobTimeout, resolveAgentJobTimeoutValue(data))
		})
	}
}

func TestEngineLaunchTimeout(t *testing.T) {
	harness, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)
	engines := map[string]WorkflowExecutor{harness.GetID(): harness}
	for _, id := range NewEngineRegistry().GetSupportedEngines() {
		engines[id] = builtinEngine(id)
	}
	for id, engine := range engines {
		for _, tc := range []struct {
			name, budget, want string
			disabled           bool
		}{
			{"firewall", "20", "22", false},
			{"expression", "${{ inputs.timeout }}", "${{ inputs.timeout }}", false},
			{"no firewall", "20", "20", true},
		} {
			t.Run(id+"/"+tc.name, func(t *testing.T) {
				data := &WorkflowData{
					Engine:         &EngineConfig{ID: id},
					TimeoutMinutes: "timeout-minutes: " + tc.budget,
					Network:        NetworkPermissions{Firewall: &FirewallConfig{Enabled: !tc.disabled, Version: string(constants.AWFAgentTimeoutSteeringMinVersion)}},
					Sandbox:        SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf", Disabled: tc.disabled}},
				}
				steps := engine.GetExecutionSteps(NewMainEngineRun(data), "test.log")
				require.NotEmpty(t, steps)
				launch := steps[len(steps)-1]
				require.Contains(t, launch, "        id: agentic_execution")
				assert.Contains(t, launch, "        timeout-minutes: "+tc.want)
			})
		}
	}
}

func TestDetectionStepTimeoutWithoutHeadroom(t *testing.T) {
	run := newDetectionBase(&WorkflowData{}, "copilot", actionPinServices{})
	assert.Equal(t, "10", resolveStepTimeoutValue(run))
	assert.Zero(t, awfEnforcedAgentTimeoutMinutes(run))
	assert.Equal(t, "10", resolveExecutionStepTimeoutValue(run))
}
func TestCompileWorkflow_AWFStepTimeoutHeadroomOrdering(t *testing.T) {
	tests := []struct {
		name              string
		frontmatter       string
		wantJobTimeout    any
		wantStepTimeout   any
		wantEnvTimeout    any
		wantAWFAgentTO    string
		wantDetectionStep any
		wantDetectionJob  any
	}{
		{
			name: "copilot 20m literal with AWF and detection",
			frontmatter: `engine: copilot
model-routing: false
timeout-minutes: 20
safe-outputs:
  create-issue:
`,
			wantJobTimeout:    uint64(60),
			wantStepTimeout:   uint64(22),
			wantEnvTimeout:    uint64(20),
			wantAWFAgentTO:    `\"agentTimeout\":20`,
			wantDetectionJob:  uint64(10),
			wantDetectionStep: uint64(10),
		},
		{
			name: "claude 60m literal raises implicit agent job timeout to 72",
			frontmatter: `engine: claude
timeout-minutes: 60
`,
			wantJobTimeout:  uint64(72),
			wantStepTimeout: uint64(62),
			wantEnvTimeout:  uint64(60),
			wantAWFAgentTO:  `\"agentTimeout\":60`,
		},
		{
			name: "codex 120m literal raises implicit agent job timeout to 132",
			frontmatter: `engine: codex
timeout-minutes: 120
`,
			wantJobTimeout:  uint64(132),
			wantStepTimeout: uint64(122),
			wantEnvTimeout:  uint64(120),
			wantAWFAgentTO:  `\"agentTimeout\":120`,
		},
		{
			name: "pi 25m literal pads step to 27 while keeping env and agentTimeout at 25",
			frontmatter: `engine: pi
timeout-minutes: 25
`,
			wantJobTimeout:  uint64(60),
			wantStepTimeout: uint64(27),
			wantEnvTimeout:  uint64(25),
			wantAWFAgentTO:  `\"agentTimeout\":25`,
		},
		{
			name: "gemini 30m literal pads step to 32 while keeping env and agentTimeout at 30",
			frontmatter: `engine: gemini
timeout-minutes: 30
`,
			wantJobTimeout:  uint64(60),
			wantStepTimeout: uint64(32),
			wantEnvTimeout:  uint64(30),
			wantAWFAgentTO:  `\"agentTimeout\":30`,
		},
		{
			name: "explicit jobs.agent.timeout-minutes cap is honored without shrinking budget",
			frontmatter: `engine: copilot
model-routing: false
timeout-minutes: 60
jobs:
  agent:
    timeout-minutes: 60
`,
			wantJobTimeout:  uint64(60),
			wantStepTimeout: uint64(60),
			wantEnvTimeout:  uint64(60),
			wantAWFAgentTO:  `\"agentTimeout\":60`,
		},
		{
			name: "non-AWF workflow leaves step and job timeouts unpadded",
			frontmatter: `engine: copilot
model-routing: false
timeout-minutes: 60
features:
  dangerously-disable-sandbox-agent: true
sandbox:
  agent: false
`,
			wantJobTimeout:  uint64(60),
			wantStepTimeout: uint64(60),
			wantEnvTimeout:  uint64(60),
		},
		{
			name: "expression timeout compiles unchanged without headroom",
			frontmatter: `engine: copilot
model-routing: false
timeout-minutes: ${{ fromJSON(vars.AGENT_TIMEOUT || '30') }}
`,
			wantJobTimeout:  uint64(60),
			wantStepTimeout: "${{ fromJSON(vars.AGENT_TIMEOUT || '30') }}",
			wantEnvTimeout:  "${{ fromJSON(vars.AGENT_TIMEOUT || '30') }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "awf-timeout-headroom")
			workflowPath := filepath.Join(tmpDir, "test.md")
			markdown := "---\non: workflow_dispatch\npermissions:\n  contents: read\nstrict: false\n" + tt.frontmatter + "---\n\n# Test workflow\n"
			require.NoError(t, os.WriteFile(workflowPath, []byte(markdown), 0o644))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

			lockBytes, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
			require.NoError(t, err)

			var lock map[string]any
			require.NoError(t, yaml.Unmarshal(lockBytes, &lock))
			jobs, ok := lock["jobs"].(map[string]any)
			require.True(t, ok)

			agent, ok := jobs[string(constants.AgentJobName)].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, tt.wantJobTimeout, agent["timeout-minutes"])

			steps, ok := agent["steps"].([]any)
			require.True(t, ok)
			var agentStep map[string]any
			for _, rawStep := range steps {
				step, ok := rawStep.(map[string]any)
				if ok && step["id"] == "agentic_execution" {
					agentStep = step
					break
				}
			}
			require.NotNil(t, agentStep, "agentic_execution step not found")
			assert.Equal(t, tt.wantStepTimeout, agentStep["timeout-minutes"])

			env, ok := agentStep["env"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, tt.wantEnvTimeout, env["GH_AW_TIMEOUT_MINUTES"])

			runScript, _ := agentStep["run"].(string)
			if tt.wantAWFAgentTO != "" {
				assert.Contains(t, runScript, tt.wantAWFAgentTO)
			} else {
				assert.NotContains(t, runScript, `\"agentTimeout\":`)
			}

			if tt.wantDetectionJob != nil {
				detection, ok := jobs[string(constants.DetectionJobName)].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, tt.wantDetectionJob, detection["timeout-minutes"])
				detSteps, ok := detection["steps"].([]any)
				require.True(t, ok)
				var detExec map[string]any
				for _, rawStep := range detSteps {
					step, ok := rawStep.(map[string]any)
					if ok && step["id"] == "detection_agentic_execution" {
						detExec = step
						break
					}
				}
				require.NotNil(t, detExec, "detection_agentic_execution step not found")
				assert.Equal(t, tt.wantDetectionStep, detExec["timeout-minutes"])
			}
		})
	}
}
