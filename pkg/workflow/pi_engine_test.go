//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPiSystemPromptSetupFailsClosed(t *testing.T) {
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "pi", Bare: true},
		Slices: FeatureSlices{
			Network:        NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"system-prompt": "lazy"}},
		},
	}
	require.True(t, lazySystemPromptSupported(data))
	for _, tc := range []struct {
		name, setup, runtime string
		launched             bool
	}{
		{"model failure", "false && ", "true", false},
		{"runtime failure", "true && ", "false", false},
		{"success", "true && ", "true", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := NewPiEngine().buildPiCommand(data, "pi", nil, tc.setup, false)
			_, command, found := strings.Cut(command, tc.setup)
			require.True(t, found)
			runtime := fmt.Sprintf(`%s "%s/pi_runtime.cjs"`, nodeRuntimeResolutionCommand, SetupActionDestinationShell)
			require.Contains(t, command, runtime)
			command = strings.Replace(command, runtime, tc.runtime, 1)
			command, _, found = strings.Cut(command, "cat /tmp/gh-aw/aw-prompts/user.txt")
			require.True(t, found)
			cmd := exec.Command("bash", "-c", tc.setup+command+`printf launched`)
			cmd.Env = append(os.Environ(), "GH_AW_SYSTEM_PROMPT_MODE=lazy", "RUNNER_TEMP=/runner")
			output, err := cmd.CombinedOutput()
			if tc.launched {
				require.NoError(t, err, string(output))
				assert.Equal(t, "launched", string(output))
			} else {
				require.Error(t, err)
				assert.NotContains(t, string(output), "launched")
			}
		})
	}
}

func TestNewPiEngine(t *testing.T) {
	engine := NewPiEngine()
	require.NotNil(t, engine, "NewPiEngine should return a non-nil engine")
	assert.Equal(t, "pi", engine.GetID(), "Engine ID should be 'pi'")
	assert.Equal(t, "Pi", engine.GetDisplayName(), "Display name should be 'Pi'")
	assert.False(t, engine.IsExperimental(), "Pi engine should not be experimental")
	capabilities := engine.GetCapabilities()
	assert.True(t, capabilities.ToolsAllowlist, "Pi should support tools allowlist (needed for gh-proxy/cli-proxy settings)")
	assert.True(t, capabilities.MCP, "Pi supports native MCP through the policy gateway")
	assert.True(t, capabilities.BashCommandAllowlist, "Pi enforces bash allowlists in its pre-tool hook")
	assert.True(t, capabilities.BashDisable, "Pi can disable bash")
	assert.True(t, capabilities.MaxTurns, "Pi should support max turns")
	assert.True(t, capabilities.ContextWindow, "Pi should support context-window")
}

func TestPiEngine_GetModelEnvVarName(t *testing.T) {
	engine := NewPiEngine()
	assert.Equal(t, "PI_MODEL", engine.GetModelEnvVarName(), "Model env var should be PI_MODEL")
}

func TestPiEngine_SystemPromptSetupGatesLaunch(t *testing.T) {
	e := NewPiEngine()
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "pi", Bare: true},
		Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
	}
	legacy := e.buildPiCommand(data, "stub_pi", nil, "", false)
	assert.Contains(t, legacy, "--append-system-prompt /tmp/gh-aw/aw-prompts/system.txt")
	assert.NotContains(t, legacy, "GH_AW_SYSTEM_PROMPT_MODE")
	data.Slices.WorkflowPolicy.Features = map[string]any{systemPromptFeature: "lazy"}
	modelSetup, _ := e.buildPiModelsJSONSetup(data, universalLLMBackendProfile{}, UniversalLLMBackendCopilot, nil, true, true, false)
	require.NotEmpty(t, modelSetup)
	command := e.buildPiCommand(data, "stub_pi", nil, modelSetup, false)
	command = strings.ReplaceAll(command, `"$GH_AW_NODE_EXEC"`, "stub_node")
	const stubs = `
mkdir() { :; }
cat() {
    case "$1" in
        */workflow-skill-args) printf '%s\n' --skill /from-eager/SKILL.md ;;
    esac
}
tee() { command cat; }
npm() { :; }
stub_pi() {
    while [ "$#" -gt 1 ]; do
        case "$1" in
            --skill) printf '%s\n' "$1" "$2"; shift ;;
            --append-system-prompt) printf '%s\n' "$2"; return ;;
        esac
        shift
    done
    return 99
}
stub_node() {
    case "$1" in
        */pi_models_json.cjs) return "$MODEL_STATUS" ;;
        */pi_runtime.cjs)
            if [ "$GH_AW_SYSTEM_PROMPT_MODE" = lazy ]; then printf '%s\n' --skill /from-runtime/SKILL.md; fi
            return "$RUNTIME_STATUS" ;;
        *) return 99 ;;
    esac
}
`
	for _, tc := range []struct {
		name, mode             string
		modelStatus, runStatus int
		wantCode               int
		wantOutput             string
		readOnlyPrompt         bool
	}{
		{name: "model setup failed", mode: "lazy", modelStatus: 23, wantCode: 23},
		{name: "runtime validation failed", mode: "lazy", runStatus: 24, wantCode: 24},
		{name: "missing validated mode", wantCode: 1, wantOutput: "Missing validated system prompt mode in sandbox\n"},
		{name: "prompt export failed", mode: "lazy", wantCode: 1, readOnlyPrompt: true},
		{name: "verified lazy mode", mode: "lazy", wantOutput: "--skill\n/from-runtime/SKILL.md\n/runner/gh-aw/trusted-system-prompt/system-prompt.md\n"},
		{name: "verified eager mode", mode: "eager", wantOutput: "--skill\n/from-eager/SKILL.md\n/tmp/gh-aw/aw-prompts/system.txt\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := stubs + command
			if tc.readOnlyPrompt {
				script = "readonly GH_AW_PI_SYSTEM_PROMPT\n" + script
			}
			cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc", "-o", "pipefail", "-c", script)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GITHUB_WORKSPACE=.", "RUNNER_TEMP=/runner", "GH_AW_NODE_BIN=/bin/bash",
				"GH_AW_PI_SYSTEM_PROMPT=/tmp/gh-aw/aw-prompts/system.txt", "GH_AW_SYSTEM_PROMPT_MODE=" + tc.mode,
				fmt.Sprintf("MODEL_STATUS=%d", tc.modelStatus), fmt.Sprintf("RUNTIME_STATUS=%d", tc.runStatus)}
			output, err := cmd.CombinedOutput()
			if tc.wantCode == 0 {
				require.NoError(t, err, "%s", output)
			} else {
				var exitErr *exec.ExitError
				require.ErrorAs(t, err, &exitErr)
				assert.Equal(t, tc.wantCode, exitErr.ExitCode(), "%s", output)
			}
			if tc.readOnlyPrompt {
				assert.Contains(t, string(output), "readonly variable")
				assert.NotContains(t, string(output), "/tmp/gh-aw/aw-prompts/system.txt")
			} else {
				assert.Equal(t, tc.wantOutput, string(output))
			}
		})
	}
}

func TestPiNativeSkillsSystemPromptLaunch(t *testing.T) {
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "pi"},
		Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
	}
	engine := NewPiEngine()
	const stubs = `
mkdir() { :; }
cat() {
    case "$1" in
        */workflow-skill-args) printf '%s\n' --skill /workflow/eager/SKILL.md ;;
    esac
}
tee() { command cat; }
stub_node() {
    if [ "$MODEL_STATUS" != 0 ]; then printf '%s\n' 'Pi runtime ran after model setup failed' >&2; fi
    if [ "$GH_AW_SYSTEM_PROMPT_MODE" = lazy ]; then printf '%s\n' --skill /trusted/workflow/SKILL.md; fi
    return "$RUNTIME_STATUS"
}
stub_pi() {
    while [ "$#" -gt 1 ]; do
        case "$1" in
            --no-skills) return 99 ;;
            --no-extensions) printf '%s\n' "$1" ;;
            --system-prompt|--append-system-prompt|--skill)
                printf '%s=<%s>\n' "$1" "$2"; shift ;;
        esac
        shift
    done
}
`
	for _, tc := range []struct {
		name, selection, mode      string
		modelStatus, runtimeStatus int
		wantCode                   int
		wantOutput                 string
	}{
		{name: "dynamic eager", mode: "eager", wantOutput: "--skill=</workflow/eager/SKILL.md>\n--append-system-prompt=</tmp/gh-aw/aw-prompts/system.txt>\n"},
		{name: "dynamic lazy", mode: "lazy", wantOutput: "--no-extensions\n--system-prompt=<>\n--skill=</trusted/workflow/SKILL.md>\n--append-system-prompt=</gh-aw-runtime/trusted-system-prompt/system-prompt.md>\n"},
		{name: "dynamic invalid", mode: "invalid", wantCode: 1, wantOutput: "Missing validated system prompt mode in sandbox\n"},
		{name: "dynamic eager model failure", mode: "eager", modelStatus: 23, wantCode: 23},
		{name: "dynamic lazy model failure", mode: "lazy", modelStatus: 23, wantCode: 23},
		{name: "dynamic eager runtime failure", mode: "eager", runtimeStatus: 24, wantCode: 24},
		{name: "dynamic lazy runtime failure", mode: "lazy", runtimeStatus: 24, wantCode: 24},
		{name: "literal lazy model failure", selection: "lazy", mode: "lazy", modelStatus: 23, wantCode: 23},
		{name: "literal lazy runtime failure", selection: "lazy", mode: "lazy", runtimeStatus: 24, wantCode: 24},
		{name: "literal lazy rejects eager", selection: "lazy", mode: "eager", wantCode: 1, wantOutput: "Missing validated lazy system prompt mode in sandbox\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selection := tc.selection
			if selection == "" {
				selection = "${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}"
			}
			data.Slices.WorkflowPolicy.Features = map[string]any{systemPromptFeature: selection}
			script := engine.buildPiCommand(data, "stub_pi", engine.buildPiArgs(data), `( exit "$MODEL_STATUS" ) && `, false)
			script = strings.ReplaceAll(script, `"$GH_AW_NODE_EXEC"`, "stub_node")
			cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc", "-o", "pipefail", "-c", stubs+script)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GITHUB_WORKSPACE=.", "RUNNER_TEMP=/runner", "GH_AW_NODE_BIN=/bin/bash",
				"GH_AW_SYSTEM_PROMPT_MODE=" + tc.mode, fmt.Sprintf("MODEL_STATUS=%d", tc.modelStatus), fmt.Sprintf("RUNTIME_STATUS=%d", tc.runtimeStatus)}
			output, err := cmd.CombinedOutput()
			if tc.wantCode == 0 {
				require.NoError(t, err, "%s", output)
			} else {
				var exitErr *exec.ExitError
				require.ErrorAs(t, err, &exitErr)
				assert.Equal(t, tc.wantCode, exitErr.ExitCode(), "%s", output)
			}
			assert.Equal(t, tc.wantOutput, string(output))
		})
	}
}

func TestPiEngine_GetExecutionSteps_AutoModels(t *testing.T) {
	for _, model := range []string{"", "auto", "copilot/auto"} {
		t.Run(fmt.Sprintf("model=%q", model), func(t *testing.T) {
			workflowData := &WorkflowData{
				Name:         "test-pi-auto",
				Model:        model,
				EngineConfig: &EngineConfig{ID: "pi"},
				ParsedTools:  NewTools(map[string]any{}),
				Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
			}
			steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
			require.Len(t, steps, 1)
			stepText := strings.Join(steps[0], "\n")
			assert.Contains(t, stepText, `--model "aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
			assert.Less(t, strings.Index(stepText, "/pi_models_json.cjs"), strings.Index(stepText, "/pi_runtime.cjs"))
			expectedModel := model
			if expectedModel == "" {
				expectedModel = "copilot/auto"
			}
			assert.Contains(t, stepText, "GH_AW_PI_MODEL: "+expectedModel)
			assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
			assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=github")
			assert.Contains(t, stepText, "GH_AW_PI_GATEWAY_FALLBACK_PORT=10002")
			assert.NotContains(t, stepText, "aw-gateway/gpt-5.4")
			assert.Equal(t, model, workflowData.Model, "Defaulting must not mutate the caller's workflow data")
		})
	}
}

func TestPiEngine_GetExecutionSteps_DefaultWithOpenAIProvider(t *testing.T) {
	t.Run("v0.29.22+ defaults to openai/auto", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:         "test-pi-openai-default",
			EngineConfig: &EngineConfig{ID: "pi", LLMProvider: LLMProviderOpenAI},
			ParsedTools:  NewTools(map[string]any{}),
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		}
		steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
		require.Len(t, steps, 1)
		stepText := strings.Join(steps[0], "\n")
		assert.Contains(t, stepText, `--model "aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
		assert.Contains(t, stepText, "GH_AW_PI_MODEL: openai/auto")
		assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
		assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=openai")
		assert.NotContains(t, stepText, "--model aw-gateway/auto")
	})

	t.Run("older AWF pin without /select-model retains copilot/gpt-5.4 default", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:         "test-pi-openai-default-old-awf",
			EngineConfig: &EngineConfig{ID: "pi", LLMProvider: LLMProviderOpenAI},
			ParsedTools:  NewTools(map[string]any{}),
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: "v0.29.21"}}},
		}
		steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
		require.Len(t, steps, 1)
		stepText := strings.Join(steps[0], "\n")
		assert.Contains(t, stepText, "GH_AW_PI_MODEL: copilot/gpt-5.4")
		assert.NotContains(t, stepText, "openai/auto")
	})

	t.Run("custom API target retains copilot/gpt-5.4 default instead of openai/auto", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:         "test-pi-openai-default-custom-target",
			EngineConfig: &EngineConfig{ID: "pi", LLMProvider: LLMProviderOpenAI, APITarget: "https://custom.openai.example/v1"},
			ParsedTools:  NewTools(map[string]any{}),
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		}
		steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
		require.Len(t, steps, 1)
		stepText := strings.Join(steps[0], "\n")
		assert.Contains(t, stepText, "GH_AW_PI_MODEL: copilot/gpt-5.4")
		assert.NotContains(t, stepText, "openai/auto")
	})

	t.Run("authored models default alias is preserved instead of synthesizing auto", func(t *testing.T) {
		workflowData := &WorkflowData{
			Name:         "test-pi-authored-default-alias",
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}, ModelPolicy: modelpolicy.Resolved{Aliases: map[string][]string{"": {"copilot/not-in-live-catalog", "copilot/gpt-4o"}}}},
			EngineConfig: &EngineConfig{ID: "pi"},
			ParsedTools:  NewTools(map[string]any{}),
		}
		steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
		require.Len(t, steps, 1)
		stepText := strings.Join(steps[0], "\n")
		assert.Contains(t, stepText, `--model "aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
		assert.NotContains(t, stepText, "GH_AW_PI_MODEL: copilot/auto")
		assert.NotContains(t, stepText, "GH_AW_PI_MODEL: copilot/not-in-live-catalog")

		// Compatibility paths (model-catalog: false or unsandboxed) keep the first authored default entry.
		catalogFalse := &WorkflowData{
			Name:         "test-pi-default-alias-no-catalog",
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}, ModelPolicy: modelpolicy.Resolved{Aliases: map[string][]string{"": {"copilot/gpt-4o"}}}},
			EngineConfig: &EngineConfig{ID: "pi", ModelCatalogDisabled: true},
			ParsedTools:  NewTools(map[string]any{}),
		}
		assert.Contains(t, strings.Join(NewPiEngine().GetExecutionSteps(catalogFalse, "/tmp/gh-aw/agent-stdio.log")[0], "\n"), "GH_AW_PI_MODEL: copilot/gpt-4o")

		// Built-in RPC driver also receives the resolved model file when models[""] is deferred.
		rpcDefault := &WorkflowData{
			Name:         "test-pi-default-alias-rpc",
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}, ModelPolicy: modelpolicy.Resolved{Aliases: map[string][]string{"": {"copilot/not-in-live-catalog", "copilot/gpt-4o"}}}},
			EngineConfig: &EngineConfig{ID: "pi", Driver: "pi_rpc_driver.cjs"},
			ParsedTools:  NewTools(map[string]any{}),
		}
		assert.Contains(t, strings.Join(NewPiEngine().GetExecutionSteps(rpcDefault, "/tmp/gh-aw/agent-stdio.log")[0], "\n"), `GH_AW_PI_MODEL="aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
	})

	t.Run("CLI --thinking exports GH_AW_PI_ARGS for model setup and custom driver receives resolved model", func(t *testing.T) {
		cliData := &WorkflowData{
			Name:         "test-pi-cli-thinking",
			Model:        "copilot/auto",
			EngineConfig: &EngineConfig{ID: "pi", Args: []string{"--thinking", "high"}},
			ParsedTools:  NewTools(map[string]any{}),
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		}
		cliStep := strings.Join(NewPiEngine().GetExecutionSteps(cliData, "/tmp/gh-aw/agent-stdio.log")[0], "\n")
		assert.Contains(t, cliStep, "GH_AW_PI_ARGS:")
		assert.Contains(t, cliStep, "--thinking")

		customDriverData := &WorkflowData{
			Name:         "test-pi-custom-driver-auto",
			Model:        "copilot/auto",
			EngineConfig: &EngineConfig{ID: "pi", Driver: "custom_pi_driver.cjs"},
			ParsedTools:  NewTools(map[string]any{}),
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		}
		customStep := strings.Join(NewPiEngine().GetExecutionSteps(customDriverData, "/tmp/gh-aw/agent-stdio.log")[0], "\n")
		assert.Contains(t, customStep, `GH_AW_PI_MODEL="aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
	})
}

func TestPiEngine_GetExecutionSteps_DefaultWithAnthropicProvider(t *testing.T) {
	workflowData := &WorkflowData{
		Name:         "test-pi-anthropic-default",
		EngineConfig: &EngineConfig{ID: "pi", LLMProvider: LLMProviderAnthropic},
		ParsedTools:  NewTools(map[string]any{}),
		Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
	}
	steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1)
	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, `--model "aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
	assert.Contains(t, stepText, "GH_AW_PI_MODEL: anthropic/auto")
	assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=anthropic")
}

func TestPiEngine_GetExecutionSteps_DefaultWithoutGateway(t *testing.T) {
	workflowData := &WorkflowData{
		Name:         "test-pi-native-default",
		EngineConfig: &EngineConfig{ID: "pi"},
		ParsedTools:  NewTools(map[string]any{}),
	}
	steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1)
	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, `--model "${GH_AW_PI_NATIVE_PROVIDER}/${GH_AW_PI_MODEL#*/}"`)
	assert.Contains(t, stepText, "GH_AW_PI_NATIVE_PROVIDER: github-copilot")
	assert.Contains(t, stepText, "GH_AW_PI_MODEL: copilot/gpt-5.4")
	assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
	resolvedStepText := strings.ReplaceAll(stepText, "${GH_AW_PI_NATIVE_PROVIDER}", "github-copilot")
	resolvedStepText = strings.ReplaceAll(resolvedStepText, "${GH_AW_PI_MODEL#*/}", "gpt-5.4")
	assert.Contains(t, resolvedStepText, `--model "github-copilot/gpt-5.4"`)
	assert.NotContains(t, stepText, "--model github-copilot/auto")
}

func TestPiEngine_ResolveLLMProvider_DefaultGitHub(t *testing.T) {
	engine := NewPiEngine()
	assert.Equal(t, LLMProviderGitHub, engine.ResolveLLMProvider(&WorkflowData{EngineConfig: &EngineConfig{ID: "pi"}}))
}

func TestPiEngine_GetRequiredSecretNames(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{Name: "test-workflow"}
	secrets := engine.GetRequiredSecretNames(workflowData)
	assert.Contains(t, secrets, "COPILOT_GITHUB_TOKEN", "Required secrets should include COPILOT_GITHUB_TOKEN")
	assert.NotContains(t, secrets, "PI_API_KEY", "Required secrets should not include PI_API_KEY")
}

func TestPiEngine_GetRequiredSecretNames_CopilotProvider(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/claude-sonnet-4-20250514",
		EngineConfig: &EngineConfig{ID: "pi"},
	}
	secrets := engine.GetRequiredSecretNames(workflowData)
	assert.Contains(t, secrets, "COPILOT_GITHUB_TOKEN", "copilot/ prefix should require COPILOT_GITHUB_TOKEN")
}

func TestPiEngine_GetRequiredSecretNames_AnthropicProvider(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "anthropic/claude-sonnet-4-20250514",
		EngineConfig: &EngineConfig{ID: "pi"},
	}
	secrets := engine.GetRequiredSecretNames(workflowData)
	assert.Contains(t, secrets, "ANTHROPIC_API_KEY", "anthropic/ prefix should require ANTHROPIC_API_KEY")
	assert.NotContains(t, secrets, "COPILOT_GITHUB_TOKEN", "anthropic/ prefix should not require COPILOT_GITHUB_TOKEN")
}

func TestPiEngine_GetRequiredSecretNames_CodexProvider(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "codex/gpt-4o",
		EngineConfig: &EngineConfig{ID: "pi"},
	}
	secrets := engine.GetRequiredSecretNames(workflowData)
	assert.Contains(t, secrets, "CODEX_API_KEY", "codex/ prefix should require CODEX_API_KEY")
	assert.Contains(t, secrets, "OPENAI_API_KEY", "codex/ prefix should also require OPENAI_API_KEY (from Codex backend profile)")
}

func TestPiEngineAzureOIDCUsesKeylessOpenAIGateway(t *testing.T) {
	data := &WorkflowData{
		Name:  "test-pi-azure-oidc",
		Model: "openai/gpt-5.4",
		EngineConfig: &EngineConfig{
			ID: "pi",
			Auth: &EngineAuthConfig{
				Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client",
			},
		},
		Slices: FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
	}

	engine := NewPiEngine()
	assert.True(t, isPiAzureOIDC(data))
	assert.NotContains(t, engine.GetRequiredSecretNames(data), "CODEX_API_KEY")
	assert.NotContains(t, engine.GetRequiredSecretNames(data), "OPENAI_API_KEY")

	profile := piProviderProfile(data)
	env := engine.buildPiExecutionEnv(data, profile, resolvePiBackend(data), true, true, true)
	assert.NotContains(t, env, "CODEX_API_KEY")
	assert.NotContains(t, env, "OPENAI_API_KEY")
	assert.Equal(t, "azure", env["GH_AW_PI_AZURE_OIDC_AUTH"])

	steps := engine.GetExecutionSteps(data, PiStreamingLogFile)
	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "GH_AW_PI_GATEWAY_SECRET_ENV=AWF_AZURE_OIDC")
	assert.NotContains(t, stepText, "secrets.CODEX_API_KEY")
	assert.NotContains(t, stepText, "secrets.OPENAI_API_KEY")

	otherProvider := *data
	otherProvider.Model = "anthropic/claude-sonnet-4"
	assert.False(t, isPiAzureOIDC(&otherProvider))
	assert.Contains(t, engine.GetRequiredSecretNames(&otherProvider), "ANTHROPIC_API_KEY")
}

func TestPiEngine_GetRequiredSecretNames_NoPrefix(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "claude-sonnet-4-20250514",
		EngineConfig: &EngineConfig{ID: "pi"},
	}
	secrets := engine.GetRequiredSecretNames(workflowData)
	assert.Contains(t, secrets, "COPILOT_GITHUB_TOKEN", "bare model (no prefix) should default to COPILOT_GITHUB_TOKEN")
}

func TestPiEngine_GetLogParserScriptId(t *testing.T) {
	engine := NewPiEngine()
	assert.Equal(t, "parse_pi_log", engine.GetLogParserScriptId(), "Log parser script ID should be parse_pi_log")
}

func TestPiEngine_GetLogFileForParsing(t *testing.T) {
	engine := NewPiEngine()
	assert.Equal(t, PiStreamingLogFile, engine.GetLogFileForParsing(), "Log file for parsing should be PiStreamingLogFile")
}

func TestPiEngine_GetAgentManifestFiles(t *testing.T) {
	engine := NewPiEngine()
	files := engine.GetAgentManifestFiles()
	assert.Contains(t, files, "PI.md", "Manifest files should include PI.md")
	assert.Contains(t, files, "AGENTS.md", "Manifest files should include AGENTS.md")
}

func TestPiEngine_GetAgentManifestPathPrefixes(t *testing.T) {
	engine := NewPiEngine()
	prefixes := engine.GetAgentManifestPathPrefixes()
	assert.Contains(t, prefixes, ".pi/", "Path prefixes should include .pi/")
}

func TestPiEngine_GetDeclaredOutputFiles(t *testing.T) {
	engine := NewPiEngine()
	files := engine.GetDeclaredOutputFiles()
	assert.Contains(t, files, PiStreamingLogFile, "Declared output files should include the streaming log")
}

func TestPiEngine_GetInstallationSteps_NoCustomCommand(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		EngineConfig: &EngineConfig{ID: "pi"},
	}
	steps := engine.GetInstallationSteps(workflowData)
	assert.NotEmpty(t, steps, "Installation steps should not be empty")

	// The steps should reference @earendil-works/pi-coding-agent
	found := false
	for _, step := range steps {
		for _, line := range step {
			if strings.Contains(line, "@earendil-works/pi-coding-agent") {
				found = true
				break
			}
		}
	}
	assert.True(t, found, "Installation steps should install @earendil-works/pi-coding-agent")

	var rendered strings.Builder
	for _, step := range steps {
		rendered.WriteString(strings.Join(step, "\n"))
		rendered.WriteString("\n")
	}
	assert.Contains(t, rendered.String(), "npm install -g @earendil-works/pi-coding-agent@"+string(constants.DefaultPiVersion))
	assert.Contains(t, rendered.String(), "NPM_CONFIG_MIN_RELEASE_AGE: '3'", "Pi installation should set the default release-age cooldown")
}

func TestPiEngine_GetInstallationSteps_WithCustomCommand(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		EngineConfig: &EngineConfig{ID: "pi", Command: "/custom/pi"},
	}
	steps := engine.GetInstallationSteps(workflowData)
	assert.Empty(t, steps, "Installation steps should be skipped when custom command is set")
}

func TestPiEngine_GetInstallationSteps_CustomCommandWithExtensions(t *testing.T) {
	engine := NewPiEngine()
	steps := engine.GetInstallationSteps(&WorkflowData{
		Name: "test-workflow",
		EngineConfig: &EngineConfig{
			ID:         "pi",
			Command:    "/custom/pi",
			Extensions: []string{"@pi/web-search"},
		},
	})
	stepContent := strings.Join(flattenSteps(steps), "\n")

	assert.Contains(t, stepContent, "/custom/pi install @pi/web-search")
	assert.NotContains(t, stepContent, "@earendil-works/pi-coding-agent")
}

func TestPiEngine_GetInstallationSteps_WithExtensions(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name: "test-workflow",
		EngineConfig: &EngineConfig{
			ID:         "pi",
			Extensions: []string{"@pi/web-search", "@pi/file-browser"},
		},
	}
	steps := engine.GetInstallationSteps(workflowData)
	require.NotEmpty(t, steps, "Steps should not be empty with extensions")

	// Find extension install steps
	var extensionSteps []GitHubActionStep
	for _, step := range steps {
		for _, line := range step {
			if strings.Contains(line, "Install Pi extension") {
				extensionSteps = append(extensionSteps, step)
				break
			}
		}
	}
	assert.Len(t, extensionSteps, 2, "Should have 2 extension install steps")
}

func TestPiEngine_GetExecutionSteps_Basic(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		EngineConfig: &EngineConfig{ID: "pi"},
		ParsedTools:  NewTools(map[string]any{}),
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "Execute Pi CLI", "Step should be named 'Execute Pi CLI'")
	assert.Contains(t, stepText, "--print", "Step should use --print flag (non-interactive mode)")
	assert.Contains(t, stepText, "--mode json", "Step should use --mode json for structured JSONL output")
	assert.NotContains(t, stepText, "pi run", "Step should not use the removed 'pi run' subcommand")
	assert.NotContains(t, stepText, "--json-log", "Step should not use the removed --json-log flag")
	assert.Contains(t, stepText, "agentic_execution", "Step should have agentic_execution id")
	assert.Contains(t, stepText, "pi_provider.cjs", "Step should load the provider extension")
	assert.Contains(t, stepText, "pi_steering_extension.cjs", "Step should automatically load the steering extension")
	assert.Contains(t, stepText, "pi_tool_policy.cjs", "Step must enforce tool policy")
	assert.Contains(t, stepText, "builtin:mcp", "Step loads native MCP")
	assert.Contains(t, stepText, "--no-approve", "Untrusted project resources must not load implicitly")
	assert.Contains(t, stepText, "shell_harness.cjs", "Step should run Pi through the shared shell harness")
	assert.Contains(t, stepText, "GH_AW_TIMEOUT_MINUTES: 20", "Step should expose the timeout to the shared harness")
}

func TestPiEngine_GetExecutionSteps_WithModel(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/claude-sonnet-4",
		EngineConfig: &EngineConfig{ID: "pi"},
		ParsedTools:  NewTools(map[string]any{}),
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.NotEmpty(t, steps, "Steps should not be empty")

	stepText := strings.Join(steps[0], "\n")
	// When firewall is not enabled, Pi is invoked with the --model flag using the
	// native github-copilot provider (Pi's built-in provider for GitHub Copilot).
	assert.Contains(t, stepText, "--model", "Step should pass --model flag to Pi CLI")
	assert.Contains(t, stepText, "github-copilot", "Non-firewall copilot model should use github-copilot/ provider prefix")
	assert.Contains(t, stepText, "claude-sonnet-4", "Step should include the model ID portion")
	assert.Contains(t, stepText, "GH_AW_PI_MODEL", "Step should expose the original workflow model to Pi extensions")
	assert.NotContains(t, stepText, "\n          PI_MODEL:", "Step should not set PI_MODEL in the environment when the CLI model is passed via --model")
}

func TestPiEngine_GetExecutionSteps_IgnoresRedundantYoloArg(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name: "test-workflow",
		EngineConfig: &EngineConfig{
			ID:   "pi",
			Args: []string{"--yolo", "--custom-flag", "value", "--yolo=true"},
		},
		ParsedTools: NewTools(map[string]any{}),
	}

	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.NotEmpty(t, steps, "Steps should not be empty")

	stepText := strings.Join(steps[0], "\n")
	assert.NotContains(t, stepText, "--yolo", "Pi should not pass a redundant --yolo flag")
	assert.Contains(t, stepText, "--custom-flag value", "Pi should preserve non-yolo engine args")
}

func TestFilterPiArgs(t *testing.T) {
	t.Run("empty args", func(t *testing.T) {
		require.Empty(t, filterPiArgs(nil, false))
		require.Empty(t, filterPiArgs([]string{}, false))
	})

	t.Run("drops yolo variants only", func(t *testing.T) {
		filtered := filterPiArgs([]string{"--yolo", "--custom-flag", "value", "--yolo=true", "--yolo=false"}, false)
		assert.Equal(t, []string{"--custom-flag", "value"}, filtered)
	})

	t.Run("drops all redundant args", func(t *testing.T) {
		filtered := filterPiArgs([]string{"--yolo", "--yolo=false"}, false)
		assert.Equal(t, []string{}, filtered)
	})

	t.Run("drops model and thinking overrides when routing", func(t *testing.T) {
		filtered := filterPiArgs([]string{"--model", "fixed-model", "--thinking=high", "--custom-flag", "value"}, true)
		assert.Equal(t, []string{"--custom-flag", "value"}, filtered)
	})

	t.Run("keeps managed flags before real double-dash after unknown boolean flags and handles short value aliases", func(t *testing.T) {
		// --config and --mode do not consume `--` in Pi 1.6.0; -xt and -t do.
		assert.Equal(t, 1, findPiDoubleDash([]string{"--config", "--", "message"}))
		assert.Equal(t, 1, findPiDoubleDash([]string{"--mode", "--", "message"}))
		assert.Equal(t, -1, findPiDoubleDash([]string{"-xt", "--", "--model", "gpt-4o"}))
		assert.Equal(t, -1, findPiDoubleDash([]string{"-t", "--", "--model", "gpt-4o"}))
		assert.Equal(t, []string{"-xt", "--"}, stripPiModelFlags([]string{"-xt", "--", "--model", "gpt-4o"}))

		engine := NewPiEngine()
		steps := engine.GetExecutionSteps(&WorkflowData{
			Name:  "test-pi-config-double-dash",
			Model: "copilot/gpt-5.4",
			EngineConfig: &EngineConfig{
				ID:   "pi",
				Args: []string{"--config", "--", "message"},
			},
			ParsedTools: NewTools(map[string]any{}),
		}, "/tmp/gh-aw/agent-stdio.log")
		require.NotEmpty(t, steps)
		stepText := strings.Join(steps[0], "\n")
		modelIdx := strings.Index(stepText, "--model ")
		sepIdx := strings.Index(stepText, " -- message")
		require.Greater(t, modelIdx, -1)
		require.Greater(t, sepIdx, modelIdx, "managed --model and extensions must appear before `-- message`")
	})
}

func TestPiBackendMappings(t *testing.T) {
	tests := []struct {
		name     string
		data     *WorkflowData
		backend  UniversalLLMBackend
		provider string
		secret   string
	}{
		{"nil", nil, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"no config", &WorkflowData{Model: "anthropic/model"}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"bare model", &WorkflowData{Model: "model", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"copilot", &WorkflowData{Model: "copilot/model", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"github-copilot alias", &WorkflowData{Model: " GITHUB-COPILOT/ ", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"anthropic", &WorkflowData{Model: "anthropic/model", EngineConfig: &EngineConfig{}}, UniversalLLMBackendAnthropic, "anthropic", "ANTHROPIC_API_KEY"},
		{"openai", &WorkflowData{Model: "openai/model", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCodex, "openai", "CODEX_API_KEY"},
		{"codex", &WorkflowData{Model: "codex/model", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCodex, "openai", "CODEX_API_KEY"},
		{"google", &WorkflowData{Model: "google/model", EngineConfig: &EngineConfig{}}, piBackendGoogle, "google", "GEMINI_API_KEY"},
		{"gemini alias", &WorkflowData{Model: "gemini/model", EngineConfig: &EngineConfig{}}, piBackendGoogle, "google", "GEMINI_API_KEY"},
		{"unknown", &WorkflowData{Model: "unknown/model", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"invalid standard model", &WorkflowData{Model: "anthropic/", EngineConfig: &EngineConfig{}}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"default alias", &WorkflowData{EngineConfig: &EngineConfig{}, Slices: FeatureSlices{ModelPolicy: modelpolicy.Resolved{Aliases: map[string][]string{"": {"gemini/model"}}}}}, piBackendGoogle, "google", "GEMINI_API_KEY"},
		{"github override", &WorkflowData{Model: "anthropic/model", EngineConfig: &EngineConfig{LLMProvider: "github-copilot"}}, UniversalLLMBackendCopilot, "github", "COPILOT_GITHUB_TOKEN"},
		{"anthropic override", &WorkflowData{Model: "openai/model", EngineConfig: &EngineConfig{LLMProvider: " ANTHROPIC "}}, UniversalLLMBackendAnthropic, "anthropic", "ANTHROPIC_API_KEY"},
		{"openai override", &WorkflowData{Model: "google/model", EngineConfig: &EngineConfig{LLMProvider: "openai"}}, UniversalLLMBackendCodex, "openai", "CODEX_API_KEY"},
		{"google override", &WorkflowData{Model: "openai/model", EngineConfig: &EngineConfig{LLMProvider: "google"}}, piBackendGoogle, "google", "GEMINI_API_KEY"},
		{"gemini override", &WorkflowData{Model: "openai/model", EngineConfig: &EngineConfig{LLMProvider: " GEMINI "}}, piBackendGoogle, "google", "GEMINI_API_KEY"},
		{"unknown override", &WorkflowData{Model: "anthropic/model", EngineConfig: &EngineConfig{LLMProvider: "unknown"}}, UniversalLLMBackendAnthropic, "anthropic", "ANTHROPIC_API_KEY"},
		{"whitespace override", &WorkflowData{Model: "openai/model", EngineConfig: &EngineConfig{LLMProvider: " "}}, UniversalLLMBackendAnthropic, "anthropic", "ANTHROPIC_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := resolvePiBackend(tt.data)
			assert.Equal(t, tt.backend, backend)
			assert.Equal(t, tt.provider, piReflectProviderName(backend))
			assert.Equal(t, tt.secret, resolvePiGatewaySecretEnvVar(universalLLMBackendProfile{}, backend, tt.data))
		})
	}
	assert.Equal(t, "github", piReflectProviderName("unknown"))
	assert.Equal(t, "COPILOT_GITHUB_TOKEN", resolvePiGatewaySecretEnvVar(universalLLMBackendProfile{}, "unknown", nil))
}

func TestResolvePiGatewaySecretEnvVar(t *testing.T) {
	t.Run("uses first core secret when present", func(t *testing.T) {
		profile := universalLLMBackendProfile{coreSecretNames: []string{"CUSTOM_API_KEY", "SECOND"}}
		assert.Equal(t, "CUSTOM_API_KEY", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendAnthropic, nil))
	})

	t.Run("falls back to backend defaults when core secrets are empty", func(t *testing.T) {
		profile := universalLLMBackendProfile{}
		assert.Equal(t, "ANTHROPIC_API_KEY", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendAnthropic, nil))
		assert.Equal(t, "CODEX_API_KEY", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendCodex, nil))
		assert.Equal(t, "GEMINI_API_KEY", resolvePiGatewaySecretEnvVar(profile, piBackendGoogle, nil))
		assert.Equal(t, "COPILOT_GITHUB_TOKEN", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendCopilot, nil))
	})

	t.Run("azure oidc takes precedence only for codex with firewall", func(t *testing.T) {
		data := &WorkflowData{
			Model:        "openai/model",
			EngineConfig: &EngineConfig{Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client"}},
			Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		}
		profile := universalLLMBackendProfile{coreSecretNames: []string{"CUSTOM_API_KEY"}}
		assert.Equal(t, "AWF_AZURE_OIDC", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendCodex, data))
		assert.Equal(t, "CUSTOM_API_KEY", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendAnthropic, data))
		data.Slices.Network.Firewall.Enabled = false
		assert.Equal(t, "CUSTOM_API_KEY", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendCodex, data))
		data.Slices.Network.Firewall.Enabled = true
		data.Model = "anthropic/model"
		assert.Equal(t, "CUSTOM_API_KEY", resolvePiGatewaySecretEnvVar(profile, UniversalLLMBackendCodex, data))
	})
}

func TestPiEngine_GetExecutionSteps_ProviderPrefixCopilot(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/claude-sonnet-4-20250514",
		EngineConfig: &EngineConfig{ID: "pi"},
		ParsedTools:  NewTools(map[string]any{}),
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "COPILOT_GITHUB_TOKEN", "copilot/ prefix should inject COPILOT_GITHUB_TOKEN")
	// OPENAI_API_KEY must not be injected: Pi reads it and routes to api.openai.com,
	// bypassing the github-copilot provider and the AWF firewall.
	assert.NotContains(t, stepText, "OPENAI_API_KEY", "copilot/ prefix must not inject OPENAI_API_KEY (causes Pi to use OpenAI instead of github-copilot)")
	assert.Contains(t, stepText, "pi_provider.cjs", "Step should load the provider extension")
	assert.Contains(t, stepText, "--model", "Step should pass --model flag to Pi CLI")
}

func TestPiEngine_GetExecutionSteps_ProviderPrefixAnthropic(t *testing.T) {
	engine := NewPiEngine()
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "anthropic/claude-sonnet-4-20250514",
		EngineConfig: &EngineConfig{ID: "pi"},
		ParsedTools:  NewTools(map[string]any{}),
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "ANTHROPIC_API_KEY", "anthropic/ prefix should inject ANTHROPIC_API_KEY")
	assert.NotContains(t, stepText, "COPILOT_GITHUB_TOKEN", "anthropic/ prefix should not inject COPILOT_GITHUB_TOKEN")
}

func TestPiEngine_ImplementsCodingAgentEngine(t *testing.T) {
	var _ CodingAgentEngine = NewPiEngine()
}

func TestPiEngine_GetExecutionSteps_FirewallCopilotProvider(t *testing.T) {
	engine := NewPiEngine()
	toolsRaw := map[string]any{
		"github":    map[string]any{"mode": "gh-proxy"},
		"cli-proxy": true,
	}
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/claude-sonnet-4-20250514",
		EngineConfig: &EngineConfig{ID: "pi"},
		Tools:        toolsRaw,
		ParsedTools:  NewTools(toolsRaw),
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	// When firewall is enabled, Pi uses models.json to route through the api-proxy gateway.
	assert.Contains(t, stepText, "PI_CODING_AGENT_DIR", "Firewall mode should set PI_CODING_AGENT_DIR for models.json config")
	assert.Contains(t, stepText, "shell_harness.cjs", "Firewall mode should run Pi through the shared shell harness")
	assert.Contains(t, stepText, "GH_AW_NODE_BIN=$(command -v node 2>/dev/null || true)", "Firewall mode should capture node path before AWF chroot execution")
	assert.Contains(t, stepText, "export GH_AW_NODE_BIN", "Firewall mode should export GH_AW_NODE_BIN for AWF container")
	assert.Contains(t, stepText, "PI_CODING_AGENT_DIR: /tmp/gh-aw/pi-agent-dir", "PI_CODING_AGENT_DIR should point to the models.json directory")
	assert.Contains(t, stepText, "models.json", "Firewall mode should write a models.json gateway config")
	assert.Contains(t, stepText, "aw-gateway", "Firewall mode should register the aw-gateway provider in models.json")
	assert.Contains(t, stepText, "claude-sonnet-4-20250514", "Step should include the model ID in models.json")
	// AWF config JSON embedded in step must enable the api-proxy sidecar.
	assert.Contains(t, stepText, `\"enabled\":true`, "Firewall mode should enable the api-proxy in AWF config JSON")
	// The models.json is generated at runtime by pi_models_json.cjs, which resolves the
	// live api-proxy port via AWF's /reflect endpoint and falls back to the compile-time
	// gatewayPort otherwise. Verify the setup command exports the expected inputs.
	assert.Contains(t, stepText, "pi_models_json.cjs", "Firewall mode should invoke pi_models_json.cjs to generate models.json at runtime")
	assert.Contains(t, stepText, "GH_AW_PI_MODEL: copilot/claude-sonnet-4-20250514", "Should expose the configured model for pi_models_json.cjs")
	assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
	assert.Contains(t, stepText, "GH_AW_PI_GATEWAY_SECRET_ENV=COPILOT_GITHUB_TOKEN", "Should export the gateway secret env var name for pi_models_json.cjs")
	assert.Contains(t, stepText, fmt.Sprintf("GH_AW_PI_GATEWAY_FALLBACK_PORT=%d", constants.CopilotLLMGatewayPort), "Should export the compile-time fallback port")
	assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=github", "Should export the reflect provider name for pi_models_json.cjs")
	assert.NotContains(t, stepText, "GH_AW_PI_CONTEXT_WINDOW", "Should not export context window when engine.context-window is not configured")
}

func TestPiEngine_GetExecutionSteps_FirewallContextWindow(t *testing.T) {
	engine := NewPiEngine()
	toolsRaw := map[string]any{
		"github":    map[string]any{"mode": "gh-proxy"},
		"cli-proxy": true,
	}
	workflowData := &WorkflowData{
		Name:  "test-workflow",
		Model: "copilot/custom-model",
		EngineConfig: &EngineConfig{
			ID:            "pi",
			ContextWindow: 256000,
		},
		Tools:       toolsRaw,
		ParsedTools: NewTools(toolsRaw),
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "GH_AW_PI_CONTEXT_WINDOW=256000", "Should export configured context window for pi_models_json.cjs")
}

func TestPiEngine_GetExecutionSteps_FirewallAnthropicProvider(t *testing.T) {
	engine := NewPiEngine()
	toolsRaw := map[string]any{
		"github":    map[string]any{"mode": "gh-proxy"},
		"cli-proxy": true,
	}
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "anthropic/claude-opus-4-20251101",
		EngineConfig: &EngineConfig{ID: "pi"},
		Tools:        toolsRaw,
		ParsedTools:  NewTools(toolsRaw),
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "PI_CODING_AGENT_DIR", "Firewall mode should set PI_CODING_AGENT_DIR for models.json config")
	assert.Contains(t, stepText, "aw-gateway", "Firewall mode should register the aw-gateway provider in models.json")
	assert.Contains(t, stepText, `--model "aw-gateway/${GH_AW_PI_MODEL#*/}"`, "Firewall mode should route model via aw-gateway provider")
	assert.NotContains(t, stepText, " --model anthropic/claude-opus-4-20251101", "Firewall mode must not use native provider resolution")
	assert.Contains(t, stepText, "claude-opus-4-20251101", "Step should include the model ID in models.json")
	assert.Contains(t, stepText, `\"enabled\":true`, "Firewall mode should enable the api-proxy in AWF config JSON")
	// Anthropic provider routes through the Claude LLM gateway port as a fallback; the live
	// port is resolved at runtime via /reflect by pi_models_json.cjs.
	assert.Contains(t, stepText, "pi_models_json.cjs", "Firewall mode should invoke pi_models_json.cjs to generate models.json at runtime")
	assert.Contains(t, stepText, "GH_AW_PI_MODEL: anthropic/claude-opus-4-20251101", "Should expose the configured model for pi_models_json.cjs")
	assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
	assert.Contains(t, stepText, "GH_AW_PI_GATEWAY_SECRET_ENV=ANTHROPIC_API_KEY", "Should export the gateway secret env var name for pi_models_json.cjs")
	assert.Contains(t, stepText, fmt.Sprintf("GH_AW_PI_GATEWAY_FALLBACK_PORT=%d", constants.ClaudeLLMGatewayPort), "Should export the compile-time fallback port")
	assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=anthropic", "Should export the reflect provider name for pi_models_json.cjs")
}

func TestPiEngine_GetExecutionSteps_FirewallCodexProvider(t *testing.T) {
	engine := NewPiEngine()
	toolsRaw := map[string]any{
		"github":    map[string]any{"mode": "gh-proxy"},
		"cli-proxy": true,
	}
	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "codex/gpt-4.1",
		EngineConfig: &EngineConfig{ID: "pi"},
		Tools:        toolsRaw,
		ParsedTools:  NewTools(toolsRaw),
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	assert.Contains(t, stepText, "PI_CODING_AGENT_DIR", "Firewall mode should set PI_CODING_AGENT_DIR for models.json config")
	assert.Contains(t, stepText, "aw-gateway", "Firewall mode should register the aw-gateway provider in models.json")
	assert.Contains(t, stepText, `--model "aw-gateway/${GH_AW_PI_MODEL#*/}"`, "Firewall mode should route model via aw-gateway provider")
	assert.NotContains(t, stepText, " --model openai/gpt-4.1", "Firewall mode must not use native provider resolution")
	assert.Contains(t, stepText, "gpt-4.1", "Step should include the model ID in models.json")
	assert.Contains(t, stepText, `\"enabled\":true`, "Firewall mode should enable the api-proxy in AWF config JSON")
	// Codex/OpenAI provider routes through the Codex LLM gateway port as a fallback; the live
	// port is resolved at runtime via /reflect by pi_models_json.cjs.
	assert.Contains(t, stepText, "pi_models_json.cjs", "Firewall mode should invoke pi_models_json.cjs to generate models.json at runtime")
	assert.Contains(t, stepText, "GH_AW_PI_MODEL: codex/gpt-4.1", "Should expose the configured model for pi_models_json.cjs")
	assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
	assert.Contains(t, stepText, "GH_AW_PI_GATEWAY_SECRET_ENV=CODEX_API_KEY", "Should export the gateway secret env var name for pi_models_json.cjs")
	assert.Contains(t, stepText, fmt.Sprintf("GH_AW_PI_GATEWAY_FALLBACK_PORT=%d", constants.CodexLLMGatewayPort), "Should export the compile-time fallback port")
	assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=openai", "Should export the reflect provider name for pi_models_json.cjs")
}

// TestPiEngine_GetExecutionSteps_FirewallCopilotProvider_CopilotRequestsWrite verifies that
// when copilot-requests: write permission is set, Pi still routes LLM calls through the AWF
// api-proxy gateway (models.json) instead of using the native github-copilot provider.
// Without this, Pi would bypass the firewall and call api.individual.githubcopilot.com
// directly, which is blocked, causing a "no safe outputs" failure.
func TestPiEngine_GetExecutionSteps_FirewallCopilotProvider_CopilotRequestsWrite(t *testing.T) {
	engine := NewPiEngine()
	toolsRaw := map[string]any{
		"github":    map[string]any{"mode": "gh-proxy"},
		"cli-proxy": true,
	}

	workflowData := &WorkflowData{
		Name:         "test-workflow",
		Model:        "copilot/gpt-5.4",
		EngineConfig: &EngineConfig{ID: "pi"},
		Tools:        toolsRaw,
		ParsedTools:  NewTools(toolsRaw),
		Permissions:  "permissions:\n  copilot-requests: write",
		Slices: FeatureSlices{Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		}},
	}
	steps := engine.GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
	require.Len(t, steps, 1, "Should produce exactly one execution step")

	stepText := strings.Join(steps[0], "\n")
	// Pi must route through the AWF api-proxy gateway even when copilot-requests: write is set.
	// The native provider (github-copilot/gpt-5.4) hits api.individual.githubcopilot.com
	// directly, which is blocked by the firewall.
	assert.Contains(t, stepText, "PI_CODING_AGENT_DIR", "Firewall mode should set PI_CODING_AGENT_DIR for models.json config")
	assert.Contains(t, stepText, "models.json", "Firewall mode should write a models.json gateway config")
	assert.Contains(t, stepText, "aw-gateway", "Should use aw-gateway provider (api-proxy) not native github-copilot provider")
	assert.NotContains(t, stepText, "github-copilot/gpt-5.4", "Should not pass github-copilot provider directly to Pi CLI (would bypass firewall)")
	assert.Contains(t, stepText, `--model "aw-gateway/${GH_AW_PI_MODEL#*/}"`, "Should use aw-gateway model flag")
	// The models.json must route through the Copilot gateway port using COPILOT_GITHUB_TOKEN
	// (set to ${{ github.token }} in copilot-requests: write mode); pi_models_json.cjs
	// resolves the live port via /reflect at runtime and falls back to this compile-time port.
	assert.Contains(t, stepText, "pi_models_json.cjs", "Firewall mode should invoke pi_models_json.cjs to generate models.json at runtime")
	assert.Contains(t, stepText, "GH_AW_PI_MODEL: copilot/gpt-5.4", "Should expose the configured model for pi_models_json.cjs")
	assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
	assert.Contains(t, stepText, "GH_AW_PI_GATEWAY_SECRET_ENV=COPILOT_GITHUB_TOKEN", "Should export the gateway secret env var name for pi_models_json.cjs")
	assert.Contains(t, stepText, fmt.Sprintf("GH_AW_PI_GATEWAY_FALLBACK_PORT=%d", constants.CopilotLLMGatewayPort), "Should export the compile-time fallback port")
	assert.Contains(t, stepText, "GH_AW_LLM_PROVIDER=github", "Should export the reflect provider name for pi_models_json.cjs")
}

func TestPiEngine_GetExecutionSteps_ModelRouting(t *testing.T) {
	workflowData := &WorkflowData{
		Name:  "routed-workflow",
		Model: "gpt-5.6-sol",
		EngineConfig: &EngineConfig{
			ID:          "pi",
			LLMProvider: LLMProviderGitHub,
			Args:        []string{"--model", "fixed-model", "--thinking", "high", "--custom-flag", "kept"},
			ModelRouting: &CopilotModelRoutingConfig{
				Goal: "cost", Mode: "balanced", AllowedModels: []string{"gpt-5.6-sol"},
			},
		},
		Slices:      FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}},
		ParsedTools: NewTools(map[string]any{}),
	}

	step := strings.Join(NewPiEngine().GetExecutionSteps(workflowData, "test-log")[0], "\n")
	assert.Contains(t, step, "GH_AW_MODEL_ROUTING")
	assert.Contains(t, step, "candidateModels")
	assert.Contains(t, step, "pi_models_json.cjs")
	assert.Contains(t, step, "pi_runtime.cjs")
	assert.Contains(t, step, "pi_subagent_extension.cjs")
	assert.Equal(t, 1, strings.Count(step, "/pi_models_json.cjs"))
	assert.Less(t, strings.Index(step, "/pi_models_json.cjs"), strings.Index(step, "/pi_runtime.cjs"))
	assert.NotContains(t, step, "GH_AW_PI_MODEL:")
	assert.NotContains(t, step, "GH_AW_PI_NATIVE_PROVIDER:")
	assert.NotContains(t, step, "GH_AW_PI_MODEL_ID:")
	assert.NotContains(t, step, "--model aw-gateway/gpt-5.6-sol")
	assert.NotContains(t, step, "--thinking high")
	assert.NotContains(t, step, "--model fixed-model")
	assert.Contains(t, step, "--custom-flag kept")
	assert.Contains(t, step, `--model "aw-gateway/$(cat /tmp/gh-aw/pi-routing-model)"`)
}

func TestPiEngineUsesAgentErrorDetection(t *testing.T) {
	assert.Equal(t, "detect_agent_errors", NewPiEngine().GetErrorDetectionScriptId(), "Pi must run detect_agent_errors so an unavailable model produces the model-not-supported failure issue")
}

func TestPiEngine_GetExecutionSteps_AliasModelResolvedAtRuntime(t *testing.T) {
	for _, tt := range []struct {
		model     string
		wantAlias bool
	}{
		{model: "copilot/opus", wantAlias: true},
		{model: "copilot/claude-opus-5.5"},
		{model: "copilot/auto", wantAlias: true},
	} {
		t.Run(tt.model, func(t *testing.T) {
			workflowData := &WorkflowData{
				Name:         "test-pi-alias",
				Model:        tt.model,
				Slices:       FeatureSlices{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}}, ModelPolicy: modelpolicy.Resolved{Aliases: BuiltinModelAliases()}},
				EngineConfig: &EngineConfig{ID: "pi"},
				ParsedTools:  NewTools(map[string]any{}),
			}
			steps := NewPiEngine().GetExecutionSteps(workflowData, "/tmp/gh-aw/agent-stdio.log")
			require.Len(t, steps, 1)
			stepText := strings.Join(steps[0], "\n")
			modelID := strings.TrimPrefix(tt.model, "copilot/")
			if tt.wantAlias {
				assert.Contains(t, stepText, `--model "aw-gateway/$(cat /tmp/gh-aw/pi-model)"`)
				assert.NotContains(t, stepText, "--model aw-gateway/"+modelID)
			} else {
				assert.Contains(t, stepText, `--model "aw-gateway/${GH_AW_PI_MODEL#*/}"`)
				assert.Contains(t, stepText, "GH_AW_PI_MODEL: "+tt.model)
				assert.NotContains(t, stepText, "GH_AW_PI_MODEL_ID:")
				assert.Contains(t, strings.ReplaceAll(stepText, "${GH_AW_PI_MODEL#*/}", modelID),
					fmt.Sprintf(`--model "aw-gateway/%s"`, modelID))
				assert.NotContains(t, stepText, "/tmp/gh-aw/pi-model")
			}
		})
	}
}
