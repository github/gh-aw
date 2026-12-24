//go:build !integration

package workflow

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenBrokerExperimentalWarning(t *testing.T) {
	const warning = "Using experimental feature: token-broker"
	for _, tc := range []struct {
		name    string
		request bool
		task    bool
	}{
		{name: "disabled"},
		{name: "request-only", request: true},
		{name: "task-only", task: true},
		{name: "both", request: true, task: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, batchMode := range []bool{false, true} {
				t.Run(map[bool]string{false: "single", true: "batch"}[batchMode], func(t *testing.T) {
					enabled := tc.request || tc.task
					compiler := NewFileCompiler(CompilerOptions{BatchMode: batchMode})
					var output bytes.Buffer
					emitExperimentalFeatureWarningsTo(&compiler.report, compiler.batchMode, &WorkflowData{
						TokenBroker: tokenbroker.Resolved{
							CopilotRequest: tc.request,
							CopilotTask:    tc.task,
						},
					}, &output)

					if enabled {
						assert.Equal(t, 1, compiler.BatchReport().WarningCount)
						if batchMode {
							assert.Empty(t, output.String())
							assert.Equal(t, 1, compiler.BatchReport().FeatureUsage[warning])
						} else {
							assert.Contains(t, output.String(), warning)
						}
					} else {
						assert.Empty(t, output.String())
						assert.Zero(t, compiler.BatchReport().WarningCount)
						assert.Zero(t, compiler.BatchReport().FeatureUsage[warning])
					}
				})
			}
		})
	}
}

func TestTokenBrokerSelfHostedJobs(t *testing.T) {
	var workflow map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(`
jobs:
  hosted:
    runs-on: ubuntu-latest
    steps:
      - env: {GH_AW_TOKEN_BROKER_URL: x}
  labelled:
    runs-on: [self-hosted, linux]
    steps:
      - run: echo
      - env: {GH_AW_TOKEN_BROKER_URL: x}
  group:
    runs-on: {group: runners}
    env: {GH_AW_TOKEN_BROKER_URL: x}
  no_broker:
    runs-on: self-hosted
    steps:
      - run: echo
`), &workflow))
	assert.Equal(t, []string{"group", "labelled"}, tokenBrokerSelfHostedJobs(workflow))
}

func TestTokenBrokerHelperPaths(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
	}
	for _, steps := range [][]actions.Step{
		compiler.jobRefs().buildTokenBrokerRequestStep(workflowEngineSettings(data), ""),
		compiler.jobRefs().buildTokenBrokerInvalidationStep(workflowEngineSettings(data)),
		compiler.jobRefs().buildGitHubBrokerTokenStep("broker-token"),
	} {
		script := workflowyaml.SharedSteps(steps...)
		assertStepOrderInSection(t, script, "const path = require('path');", "const actionsDir = path.join(", "require(path.join(actionsDir, 'token_broker.cjs'))")
		assert.NotContains(t, script, "/setup/js/token_broker.cjs")
	}
}

func TestTokenBrokerCompileOptIn(t *testing.T) {
	t.Setenv(tokenBrokerURLEnv, "https://compile-time.invalid/never")
	for _, tc := range []struct {
		name    string
		optIn   string
		request bool
		task    bool
		broker  bool
		fail    bool
	}{
		{name: "disabled"},
		{name: "task-only", optIn: "token-broker:\n  copilot-task: true\n", task: true, broker: true},
		{name: "request-only", optIn: "token-broker:\n  copilot-request: true\n", request: true, broker: true, fail: true},
		{name: "both", optIn: "token-broker:\n  copilot-request: true\n  copilot-task: true\n", request: true, task: true, broker: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler := NewCompiler()
			source := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\n" + tc.optIn + "safe-outputs:\n  noop:\n  threat-detection: false\n---\nTest broker."
			data, err := compiler.ParseWorkflowString(source, "broker.md")
			require.NoError(t, err)
			assert.Equal(t, tc.broker, data.TokenBroker.Enabled())
			assert.Equal(t, tc.request, data.TokenBroker.CopilotRequest)
			assert.Equal(t, tc.task, data.TokenBroker.CopilotTask)
			output, err := compiler.CompileToYAML(data, "broker.md")
			if tc.fail {
				require.ErrorContains(t, err, "renewable credential provider")
				assert.Empty(t, output)
				return
			}
			require.NoError(t, err)
			assert.NotContains(t, output, "https://compile-time.invalid")
			var compiled struct {
				Jobs map[string]struct {
					Permissions map[string]string `yaml:"permissions"`
					Steps       []struct {
						Env map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
			consumers := 0
			for name, job := range compiled.Jobs {
				usesBroker := false
				for _, step := range job.Steps {
					if url, ok := step.Env[tokenBrokerURLEnv]; ok {
						assert.Equal(t, "${{ secrets.GH_AW_TOKEN_BROKER_URL }}", url)
						assert.NotContains(t, step.Env, "COPILOT_GITHUB_TOKEN")
						usesBroker = true
						consumers++
					}
				}
				if usesBroker {
					assert.Equal(t, "write", job.Permissions["id-token"], name)
				} else if name != "activation" && name != "conclusion" {
					assert.NotContains(t, job.Permissions, "id-token", name)
				}
			}
			assert.Zero(t, consumers)
			assert.Contains(t, output, "secrets.COPILOT_GITHUB_TOKEN")
		})
	}
}

func TestTokenBrokerBootstrapExcluded(t *testing.T) {
	for _, tc := range []struct {
		name string
		data *WorkflowData
	}{
		{
			name: "resolved copilot-request",
			data: &WorkflowData{TokenBroker: tokenbroker.Resolved{CopilotRequest: true}},
		},
		{
			name: "resolved github-tool",
			data: &WorkflowData{TokenBroker: tokenbroker.Resolve(tokenbroker.Config{}, true, false)},
		},
		{
			name: "resolved safe-outputs",
			data: &WorkflowData{TokenBroker: tokenbroker.Resolve(tokenbroker.Config{}, false, true)},
		},
		{
			name: "unresolved programmatic github-tool",
			data: &WorkflowData{Tools: &ToolsConfig{GitHub: &GitHubToolConfig{TokenBroker: true}}},
		},
		{
			name: "unresolved programmatic safe-outputs",
			data: &WorkflowData{SafeOutputs: &SafeOutputsConfig{TokenBroker: true}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := ComputeAWFExcludeEnvVarNames(tc.data, nil)
			assert.Contains(t, env, tokenBrokerURLEnv)
			assert.Contains(t, env, "ACTIONS_ID_TOKEN_REQUEST_URL")
			assert.Contains(t, env, "ACTIONS_ID_TOKEN_REQUEST_TOKEN")
		})
	}
	disabledEnv := ComputeAWFExcludeEnvVarNamesForRun(&EngineRun{}, nil)
	assert.NotContains(t, disabledEnv, tokenBrokerURLEnv)
	assert.Contains(t, disabledEnv, "ACTIONS_ID_TOKEN_REQUEST_URL")
	assert.Contains(t, disabledEnv, "ACTIONS_ID_TOKEN_REQUEST_TOKEN")
}

func TestTokenBrokerHandlerConfigExplicitOptIn(t *testing.T) {
	t.Setenv(tokenBrokerURLEnv, "https://inherited.invalid")
	for _, field := range []string{"", "token-broker:\n  copilot-task: true\n"} {
		t.Run(strings.TrimSpace(field), func(t *testing.T) {
			compiler := NewCompiler()
			source := "---\non: workflow_dispatch\nstrict: false\nengine: claude\n" + field + "safe-outputs:\n  assign-to-agent:\n  threat-detection: false\n---\nTest."
			data, err := compiler.ParseWorkflowString(source, "broker.md")
			require.NoError(t, err)
			output, err := compiler.CompileToYAML(data, "broker.md")
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]struct {
					Steps []struct {
						ID  string            `yaml:"id"`
						Env map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
			found := false
			for _, step := range compiled.Jobs["safe_outputs"].Steps {
				if step.ID != "process_safe_outputs" {
					continue
				}
				found = true
				var config map[string]any
				require.NoError(t, json.Unmarshal([]byte(step.Env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"]), &config))
				if data.TokenBroker.Enabled() {
					assert.Equal(t, map[string]any{"copilot-task": true}, config["_token_broker"])
					assert.Equal(t, "${{ secrets.GH_AW_TOKEN_BROKER_URL }}", step.Env[tokenBrokerURLEnv])
				} else {
					assert.NotContains(t, config, "_token_broker")
					assert.NotContains(t, step.Env, tokenBrokerURLEnv)
				}
			}
			require.True(t, found)
			assert.NotContains(t, output, "https://inherited.invalid")
		})
	}
}

func TestTokenBrokerTaskOnly(t *testing.T) {
	t.Setenv(tokenBrokerURLEnv, "https://compile-time.invalid/never")
	for _, handler := range []string{
		"  assign-to-agent:\n",
		"  create-agent-session:\n",
		"  create-issue:\n    assignees: [copilot]\n",
		"  create-pull-request:\n    assignees: [copilot]\n",
	} {
		t.Run(strings.TrimSpace(handler), func(t *testing.T) {
			compiler := NewCompiler()
			source := "---\non: workflow_dispatch\nstrict: false\nengine: claude\ntoken-broker:\n  copilot-task: true\nsafe-outputs:\n  threat-detection: false\n" + handler + "---\nTest task."
			data, err := compiler.ParseWorkflowString(source, "broker.md")
			require.NoError(t, err)
			assert.False(t, usesTokenBrokerInference(workflowEngineSettings(data)))
			assert.True(t, usesTokenBrokerTasks(data.TokenBroker.CopilotTask, data.SafeOutputs))
			output, err := compiler.CompileToYAML(data, "broker.md")
			require.NoError(t, err)
			assert.Contains(t, output, tokenBrokerURLEnv+": "+tokenBrokerURLExpression)
			assert.NotContains(t, output, "https://compile-time.invalid")
			assert.NotContains(t, output, "GH_AW_ASSIGN_TO_AGENT_TOKEN:")
			assert.NotContains(t, output, "GH_AW_AGENT_SESSION_TOKEN:")
			var compiled struct {
				Jobs map[string]struct {
					Permissions map[string]string `yaml:"permissions"`
					Steps       []struct {
						ID   string            `yaml:"id"`
						Name string            `yaml:"name"`
						If   string            `yaml:"if"`
						Env  map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
			consumers := 0
			invalidations := 0
			for name, job := range compiled.Jobs {
				for _, step := range job.Steps {
					if step.ID == "process_safe_outputs" {
						assert.Equal(t, "${{ secrets.GH_AW_TOKEN_BROKER_URL }}", step.Env[tokenBrokerURLEnv])
						assert.Equal(t, "process_safe_outputs", step.ID)
						assert.Equal(t, "write", job.Permissions["id-token"])
						var config map[string]any
						require.NoError(t, json.Unmarshal([]byte(step.Env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"]), &config))
						assert.Equal(t, map[string]any{"copilot-task": true}, config["_token_broker"])
						consumers++
					}
					if step.Name == "Invalidate brokered Copilot credentials" {
						assert.Equal(t, "always()", step.If)
						assert.Equal(t, "${{ secrets.GH_AW_TOKEN_BROKER_URL }}", step.Env[tokenBrokerURLEnv])
						assert.Equal(t, "write", job.Permissions["id-token"])
						invalidations++
					}
				}
				if name != "safe_outputs" && name != "activation" && name != "conclusion" {
					assert.NotContains(t, job.Permissions, "id-token", name)
				}
			}
			assert.Equal(t, 1, consumers)
			assert.Equal(t, 1, invalidations)
		})
	}
}

func TestTokenBrokerRequestOnlyPreservesTaskCredentials(t *testing.T) {
	for _, tc := range []struct {
		handler string
		env     string
	}{
		{handler: "  assign-to-agent:\n", env: "GH_AW_ASSIGN_TO_AGENT_TOKEN"},
		{handler: "  create-agent-session:\n", env: "GH_AW_AGENT_SESSION_TOKEN"},
		{handler: "  create-issue:\n    assignees: [copilot]\n", env: "GH_AW_ASSIGN_TO_AGENT_TOKEN"},
		{handler: "  create-pull-request:\n    assignees: [copilot]\n", env: "GH_AW_ASSIGN_TO_AGENT_TOKEN"},
	} {
		t.Run(strings.TrimSpace(tc.handler), func(t *testing.T) {
			compiler := NewCompiler()
			source := "---\non: workflow_dispatch\nstrict: false\nengine: claude\ntoken-broker:\n  copilot-request: true\nsafe-outputs:\n  threat-detection: false\n" + tc.handler + "---\nTest."
			data, err := compiler.ParseWorkflowString(source, "broker.md")
			require.NoError(t, err)
			output, err := compiler.CompileToYAML(data, "broker.md")
			require.NoError(t, err)
			steps := extractJobSection(output, "safe_outputs")
			assert.Contains(t, steps, tc.env+": ${{ secrets.GH_AW_AGENT_TOKEN")
			assert.NotContains(t, steps, tokenBrokerURLEnv+":")
			assert.NotContains(t, steps, `\"_token_broker\"`)
		})
	}
}

func TestTokenBrokerTaskOnlyDoesNotInvalidateEvalsCredentials(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "claude"},
		TokenBroker: tokenbroker.Resolved{CopilotTask: true},
		Evals:       evals.Config{Questions: []evals.Question{{ID: "result", Question: "Done?"}}},
		SafeOutputs: &SafeOutputsConfig{
			AssignToAgent: &AssignToAgentConfig{},
		},
	}
	require.True(t, usesTokenBrokerTasks(data.TokenBroker.CopilotTask, data.SafeOutputs))
	assert.NotEqual(t, tokenBrokerCopilotRequestOutput, compiler.buildEvalsDecisionData(data).APIKey())
	assert.NotNil(t, data.SafeOutputs)
	job, err := compiler.buildEvalsJob(data)
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.NotContains(t, job.Permissions.RenderToYAML(), "id-token")
	assert.NotContains(t, strings.Join(job.stepFragments(), ""), tokenBrokerURLEnv+":")
	assert.NotContains(t, strings.Join(job.stepFragments(), ""), "Invalidate brokered Copilot credentials")
}

func TestTokenBrokerDetectionInheritance(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		detection := newDetectionBase(&WorkflowData{
			TokenBroker: tokenbroker.Resolved{
				CopilotRequest: enabled,
				CopilotTask:    enabled,
			},
			Engine: &EngineConfig{ID: "claude"},
		}, "copilot", actionPinServices{})
		assert.Equal(t, enabled, detection.TokenBroker().Enabled())
		assert.Equal(t, enabled, detection.TokenBroker().CopilotRequest)
		assert.Equal(t, enabled, detection.TokenBroker().CopilotTask)
		assert.Equal(t, enabled, usesTokenBrokerInference(detection))
	}
}

func TestTokenBrokerStrictDefault(t *testing.T) {
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nengine: claude\ntoken-broker:\n  copilot-task: true\nsafe-outputs:\n  assign-to-agent:\n  threat-detection: false\n---\nTest.", "broker.md")
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(data, "broker.md")
	require.NoError(t, err)
}

func TestTokenBrokerRejectsUnsupportedInference(t *testing.T) {
	data := &WorkflowData{
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{
			Type: SandboxTypeAWF, Version: "v0.25.0",
		}},
		Engine: &EngineConfig{ID: "copilot"},
	}
	require.ErrorIs(t, validateTokenBrokerInference(workflowEngineSettings(data)), errTokenBrokerInferenceRequiresRenewal)
	data.TokenBroker.CopilotRequest = false
	require.NoError(t, validateTokenBrokerInference(workflowEngineSettings(data)))
}

func TestTokenBrokerDoesNotReplaceBYOK(t *testing.T) {
	data := &WorkflowData{
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
		Engine: &EngineConfig{ID: "copilot", Env: map[string]string{
			"COPILOT_PROVIDER_BASE_URL": "https://provider.invalid",
		}},
	}
	assert.False(t, usesTokenBrokerInference(workflowEngineSettings(data)))
	steps := NewCopilotEngine().GetExecutionSteps(NewMainEngineRun(data), "broker.log")
	assert.NotContains(t, strings.Join(steps[0], "\n"), tokenBrokerURLEnv+":")
}

func TestTokenBrokerRejectsLegacyInferenceFallback(t *testing.T) {
	data := &WorkflowData{
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
		Engine: &EngineConfig{ID: "copilot", Env: map[string]string{
			"COPILOT_GITHUB_TOKEN": "${{ secrets.LEGACY_TOKEN }}",
			tokenBrokerURLEnv:      "https://not-runtime.invalid",
		}},
	}
	require.ErrorContains(t, validateTokenBrokerInference(workflowEngineSettings(data)), "renewable credential provider")
}

func TestTokenBrokerWithoutTaskConsumer(t *testing.T) {
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nstrict: false\nengine: claude\ntoken-broker:\n  copilot-task: true\nsafe-outputs:\n  noop:\n  threat-detection: false\n---\nTest.", "broker.md")
	require.NoError(t, err)
	output, err := compiler.CompileToYAML(data, "broker.md")
	require.NoError(t, err)
	assert.NotContains(t, output, tokenBrokerURLEnv+":")
	assert.NotContains(t, output, `\"_token_broker\"`)
}

func TestTokenBrokerDoesNotGrantOIDCToCustomJobs(t *testing.T) {
	compiler := NewCompiler()
	source := "---\non: workflow_dispatch\nstrict: false\nengine: claude\ntoken-broker:\n  copilot-task: true\nsafe-outputs:\n  assign-to-agent:\n  threat-detection: false\njobs:\n  custom:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo custom\n        env:\n          GH_AW_TOKEN_BROKER_URL: ${{ secrets.GH_AW_TOKEN_BROKER_URL }}\n---\nTest."
	data, err := compiler.ParseWorkflowString(source, "broker.md")
	require.NoError(t, err)
	output, err := compiler.CompileToYAML(data, "broker.md")
	require.NoError(t, err)
	job, exists := lockJobs(t, output)["custom"]
	require.True(t, exists)
	assert.NotContains(t, ExtractMapField(job, "permissions"), "id-token")
}

func TestTokenBrokerSupportsDetectionInference(t *testing.T) {
	compiler := NewCompiler()
	source := "---\non: workflow_dispatch\nstrict: false\ntoken-broker:\n  copilot-request: true\nengine: claude\nsafe-outputs:\n  noop:\n  threat-detection:\n    engine: copilot\n---\nTest."
	data, err := compiler.ParseWorkflowString(source, "broker.md")
	require.NoError(t, err)
	output, err := compiler.CompileToYAML(data, "broker.md")
	require.NoError(t, err)
	assert.Contains(t, output, "name: detection")
	assert.Contains(t, output, "id-token: write")
	assert.Contains(t, output, "id: token_broker_copilot_request")
	assert.Contains(t, output, "getBrokerToken('copilot-request', { mask: token => core.setSecret(token) }, 'github')")
	assert.Contains(t, output, "COPILOT_GITHUB_TOKEN: "+tokenBrokerCopilotRequestOutput)
	assert.Contains(t, output, "name: Invalidate brokered Copilot credentials\n        if: always()")
	assert.NotContains(t, output, "copilot-requests: write")
	_, steps, ok := strings.Cut(extractJobSection(output, "detection"), "\n    steps:\n")
	require.True(t, ok)
	assertTokenBrokerInvalidationLast(t, steps)
}

func TestTokenBrokerSupportsEvalsInference(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
		Evals:       evals.Config{Questions: []evals.Question{{ID: "result", Question: "Done?"}}},
	}
	job, err := compiler.buildEvalsJob(data)
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.Contains(t, job.Permissions.RenderToYAML(), "id-token: write")
	assert.NotContains(t, job.Permissions.RenderToYAML(), "copilot-requests: write")
	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "id: token_broker_copilot_request")
	assert.Contains(t, steps, "GH_AW_DECISIONS_API_KEY: "+tokenBrokerCopilotRequestOutput)
	assert.Contains(t, strings.Join(job.stepFragments(), ""), "name: Invalidate brokered Copilot credentials\n        if: always()")
	assertTokenBrokerInvalidationLast(t, steps)
	data.Evals.Model = "codex/gpt-6-luna"
	job, err = compiler.buildEvalsJob(data)
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.NotContains(t, job.Permissions.RenderToYAML(), "id-token")
	steps = strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, `GH_AW_DECISIONS_PROVIDER: "openai"`)
	assert.NotContains(t, steps, tokenBrokerURLEnv)
}

func assertTokenBrokerInvalidationLast(t *testing.T, steps string) {
	t.Helper()
	var compiled struct {
		Steps []struct {
			ID   string            `yaml:"id"`
			Name string            `yaml:"name"`
			If   string            `yaml:"if"`
			Env  map[string]string `yaml:"env"`
		} `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+steps), &compiled))
	require.NotEmpty(t, compiled.Steps)
	requestIndex := -1
	invalidationIndex := -1
	for index, step := range compiled.Steps {
		if step.ID == "token_broker_copilot_request" {
			assert.Equal(t, "${{ secrets.GH_AW_TOKEN_BROKER_URL }}", step.Env[tokenBrokerURLEnv])
			requestIndex = index
		}
		if step.Name == "Invalidate brokered Copilot credentials" {
			assert.Equal(t, "always()", step.If)
			assert.Equal(t, "${{ secrets.GH_AW_TOKEN_BROKER_URL }}", step.Env[tokenBrokerURLEnv])
			invalidationIndex = index
		}
	}
	require.NotEqual(t, -1, requestIndex)
	assert.Greater(t, invalidationIndex, requestIndex)
	assert.Equal(t, len(compiled.Steps)-1, invalidationIndex)
}

func TestTokenBrokerGitHubProviderInAgentRemainsUnsupported(t *testing.T) {
	for _, engineID := range []string{"copilot", "claude", "codex", "pi"} {
		t.Run(engineID, func(t *testing.T) {
			compiler := NewCompiler()
			source := "---\non: workflow_dispatch\nstrict: false\ntoken-broker:\n  copilot-request: true\nengine:\n  id: " + engineID + "\n  model-provider: github\nsafe-outputs:\n  noop:\n  threat-detection: false\n---\nTest."
			data, err := compiler.ParseWorkflowString(source, "broker.md")
			require.NoError(t, err)
			output, err := compiler.CompileToYAML(data, "broker.md")
			require.ErrorContains(t, err, "renewable credential provider")
			assert.Empty(t, output)
		})
	}
}

func TestTokenBrokerRejectsCopilotFallback(t *testing.T) {
	data := &WorkflowData{
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
		Engine: &EngineConfig{
			ID: "claude", FallbackModels: []string{"copilot/claude-sonnet-4.5"},
		},
	}
	require.ErrorContains(t, validateTokenBrokerInference(workflowEngineSettings(data)), "main agent job")
}

func TestTokenBrokerDoesNotReplaceNonGitHubCopilotProvider(t *testing.T) {
	for _, provider := range []string{"openai", "anthropic"} {
		t.Run(provider, func(t *testing.T) {
			compiler := NewCompiler()
			source := "---\non: workflow_dispatch\nstrict: false\ntoken-broker:\n  copilot-request: true\nengine:\n  id: copilot\n  model-provider: " + provider + "\nsafe-outputs:\n  noop:\n  threat-detection: false\n---\nTest."
			data, err := compiler.ParseWorkflowString(source, "broker.md")
			require.NoError(t, err)
			output, err := compiler.CompileToYAML(data, "broker.md")
			require.NoError(t, err)
			assert.NotContains(t, output, "id: token_broker_copilot_request")
		})
	}
}

func TestTokenBrokerRequestRejectsCopilotRequestsPermission(t *testing.T) {
	data := &WorkflowData{
		TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
	}
	permissions := tokenperms.New()
	permissions.Set(PermissionCopilotRequests, PermissionWrite)
	require.ErrorIs(t, validateTokenBrokerRequestPermissions(data.TokenBroker.CopilotRequest, permissions), errTokenBrokerRequestPermissionConflict)
	permissions.Set(PermissionCopilotRequests, PermissionNone)
	require.NoError(t, validateTokenBrokerRequestPermissions(data.TokenBroker.CopilotRequest, permissions))
}

func TestTokenBrokerRequestPermissionCompilerError(t *testing.T) {
	compiler := NewCompiler()
	source := "---\non: workflow_dispatch\nstrict: false\ntoken-broker:\n  copilot-request: true\npermissions:\n  copilot-requests: write\nengine: claude\nsafe-outputs:\n  noop:\n  threat-detection: false\n---\nTest."
	data, err := compiler.ParseWorkflowString(source, "broker.md")
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(data, "broker.md")
	require.ErrorContains(t, err, "token-broker.copilot-request is incompatible")
}
