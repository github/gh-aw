//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
)

func TestCompileDurableBuiltinEngines(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex", "gemini", "agy", "pi"} {
		for _, sdk := range []bool{false, true} {
			if sdk && engine != "copilot" {
				continue
			}
			t.Run(fmt.Sprintf("%s/sdk=%t", engine, sdk), func(t *testing.T) {
				dir := t.TempDir()
				extra := ""
				if sdk {
					extra = "  copilot-sdk: true\n"
				}
				source := filepath.Join(dir, "continuable.md")
				require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine:\n  id: "+engine+"\n  durable: {}\n"+extra+"---\nContinue the workflow task.\n"), 0o600))
				require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(source))
				lock, err := os.ReadFile(filepath.Join(dir, "continuable.lock.yml"))
				require.NoError(t, err)
				text := string(lock)
				agent := extractJobSection(text, "agent")
				const marker = `export GH_AW_AWF_EXECUTION_COMPONENT="agent"`
				require.Equal(t, 1, strings.Count(agent, marker))
				assertStepOrderInSection(t, agent, "id: agentic_execution", marker, "id: stage_durable_files")
				if strings.Contains(agent, "GH_AW_AWF_ENGINE_NAME=") {
					assertStepOrderInSection(t, agent, marker, "GH_AW_AWF_ENGINE_NAME=")
					require.Contains(t, agent, awfShellcheckDirective+"\n          GH_AW_AWF_ENGINE_NAME=")
				}
				assertStepOrderInSection(t, extractJobSection(text, "agent"),
					"id: durable_checkpoint", "id: agentic_execution", "id: stage_durable_files",
					"id: redact_secrets", "id: validate_durable_checkpoint", "id: upload_durable_checkpoint")
				for _, expected := range []string{"Restore durable workflow state", "Stage durable session files", "Upload durable checkpoint artifact", "GH_AW_DURABLE_RESUMED", "TRACEPARENT:", "Generate usage activity summary and unified session", "GH_AW_DURABLE_ENGINE:"} {
					require.Contains(t, text, expected)
				}
				require.Equal(t, 1, strings.Count(text, "- name: Restore durable workflow state"))
				require.NotContains(t, text, "Select durable checkpoint artifact")
				require.NotContains(t, text, "Restore durable checkpoint artifact")
				require.NotContains(t, text, "restore_durable_files")
				require.NotContains(t, text, "Prepare durable continuation prompt")
				require.Contains(t, text, "steps.durable_checkpoint.outputs.restored")
				require.Contains(t, text, "/tmp/gh-aw/agent/durable-session.jsonl")
				require.Contains(t, text, durableSessionDirectory(engine))
				require.Contains(t, text, "durable_artifact.cjs")
				require.NotContains(t, text, "gemini_durable_harness.cjs")
				require.NotContains(t, text, "Install Pi durable")
				require.NotContains(t, text, "pi_durable_")
				if engine == "copilot" {
					assertStepOrderInSection(t, agent, marker, "Collect Copilot durable session files",
						"Copy Copilot session state files to logs", "Scope Copilot session logs to current run",
						"id: stage_durable_files", "id: redact_secrets")
					require.Contains(t, text, "steps.capture_durable_sessions.outcome == 'success'")
					require.Contains(t, text, "steps.redact_secrets.outputs.durable_checkpoint_safe != 'false'")
				} else {
					require.NotContains(t, text, "steps.capture_durable_sessions")
				}
				if engine == "codex" {
					require.Contains(t, text, "CODEX_HOME: \"/tmp/gh-aw/agent/durable-sessions/codex\"")
				}
			})
		}
	}
}

type durablePreparationEngine struct {
	*configRenderingEngine
	plan  *DurableExecutionPlan
	calls int
}

func (e *durablePreparationEngine) GetDurableExecutionPlan(*WorkflowData, string) (*DurableExecutionPlan, error) {
	e.calls++
	return e.plan, nil
}

func TestDurableAgentPreparation(t *testing.T) {
	c := newJobBuilderCompiler()
	engine := &durablePreparationEngine{configRenderingEngine: newConfigRenderingEngine(nil)}
	require.NoError(t, c.engines.engineRegistry.Register(engine))
	data := &WorkflowData{Engine: &EngineConfig{ID: engine.GetID(), Durable: &DurableConfig{RetentionDays: 7}}}
	prepare := func() (*preparedAgent, error) {
		return c.generateEngineInstallAndPreAgentSteps(new(agentResult), new(appTokenOrigins), c.builderInputs(), data, nil, nil, false, nil)
	}
	_, err := prepare()
	require.ErrorContains(t, err, "incomplete durable execution plan")
	engine.plan = &DurableExecutionPlan{ExecutionSteps: []GitHubActionStep{{"      - name: Continue session"}}}
	_, err = prepare()
	require.ErrorContains(t, err, "requires engine-declared session files")

	engine.plan.Files = []string{"/tmp/gh-aw/agent/example/sessions"}
	engine.calls = 0
	agent, err := prepare()
	require.NoError(t, err)
	require.Same(t, engine.plan, agent.durablePlan.DurableExecutionPlan)

	// Preparing a different job must not clear the first agent's execution steps.
	ordinary := &WorkflowData{Engine: &EngineConfig{ID: engine.GetID()}}
	other, err := c.generateEngineInstallAndPreAgentSteps(new(agentResult), new(appTokenOrigins), c.builderInputs(), ordinary, nil, nil, false, nil)
	require.NoError(t, err)
	require.Nil(t, other.durablePlan)
	var execution strings.Builder
	c.generateEngineExecutionSteps(data, c.engines, &execution, agent, constants.AgentStdioLogPath)
	require.Equal(t, "      - name: Continue session\n", execution.String())
	require.Equal(t, 1, engine.calls)

	copilot, err := NewEngineRegistry().GetEngine("copilot")
	require.NoError(t, err)
	engine.plan, err = copilot.GetDurableExecutionPlan(&WorkflowData{
		WorkflowID: "test", Engine: &EngineConfig{ID: "copilot", Durable: data.Engine.Durable},
	}, constants.AgentStdioLogPath)
	require.NoError(t, err)
	agent, err = prepare()
	require.NoError(t, err)
	execution.Reset()
	c.generateEngineExecutionSteps(data, c.engines, &execution, agent, constants.AgentStdioLogPath)
	require.Equal(t, 1, strings.Count(execution.String(), "id: capture_durable_sessions"))
}

func TestDurableBuiltinSessionDeclarations(t *testing.T) {
	registry := NewEngineRegistry()
	for _, id := range []string{"copilot", "claude", "codex", "gemini", "agy", "pi"} {
		t.Run(id, func(t *testing.T) {
			engine, err := registry.GetEngine(id)
			require.NoError(t, err)
			data := &WorkflowData{WorkflowID: "test", Engine: &EngineConfig{ID: id, Durable: &DurableConfig{RetentionDays: 7}}}
			plan, err := engine.GetDurableExecutionPlan(data, constants.AgentStdioLogPath)
			require.NoError(t, err)
			require.NoError(t, validateDurableFiles(plan.Files))
			require.NotEmpty(t, plan.Files)
			require.Empty(t, plan.InstallationSteps)
			require.NotEmpty(t, plan.ExecutionSteps)
			for _, step := range plan.ExecutionSteps {
				require.NotContains(t, strings.Join(step, "\n"), agentExecutionEvidencePath)
			}
			require.NotContains(t, plan.Files, durableSessionDirectory(id)+"/capture-offset.json")
			for _, file := range plan.Files {
				require.True(t, strings.HasPrefix(file, durableSessionDirectory(id)+"/"))
				require.NotContains(t, file, "settings.json")
				require.NotContains(t, file, "config.toml")
			}

			data.Engine.Args = []string{"--custom-supported-flag"}
			_, err = engine.GetDurableExecutionPlan(data, constants.AgentStdioLogPath)
			require.NoError(t, err)
			data.Engine.Driver = "custom.cjs"
			_, err = engine.GetDurableExecutionPlan(data, constants.AgentStdioLogPath)
			require.ErrorContains(t, err, "drivers")
		})
	}
}

func TestDurableSessionOwnedArguments(t *testing.T) {
	for _, engine := range []string{"claude", "codex", "copilot", "pi"} {
		t.Run(engine, func(t *testing.T) {
			args := []string{"--continue", "--session-id=some-session"}
			switch engine {
			case "codex":
				args = []string{"resume", "--last", "--ephemeral"}
			case "pi":
				args = []string{"--session=other.jsonl", "--session-dir", "--session-id", "--resume", "-r", "--continue", "-c", "--fork", "--no-session"}
			}
			for _, arg := range args {
				require.ErrorContains(t, validateDurableSessionArgs(engine, []string{arg}), "remove")
			}
			require.NoError(t, validateDurableSessionArgs(engine, []string{"--model", "custom-model"}))
		})
	}
}

func TestDurableThreatDetectionStartsFresh(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "codex", "pi"} {
		t.Run(id, func(t *testing.T) {
			data := &WorkflowData{
				Engine: &EngineConfig{
					ID: id, Durable: &DurableConfig{RetentionDays: 7},
				},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			}
			detection := bundledDetectorSetup(data, id)
			require.Nil(t, detection.EngineConfig().Durable, "detection must not inherit the primary agent's continuation")
			text := strings.Join(newJobBuilderCompiler().buildExternalDetectorExecutionStep(data), "")
			require.NotContains(t, text, "GH_AW_DURABLE_STORAGE")
			require.NotContains(t, text, durableSessionDirectory(id))
			require.NotNil(t, data.Engine.Durable)
		})
	}
}
