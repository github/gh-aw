package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/stretchr/testify/require"
)

func testRun(phase string, data *WorkflowData) *EngineRun {
	var proxy GitHubMCPMode
	if tools := data.EffectiveTools(); tools.GitHub != nil {
		proxy = tools.GitHub.Mode
	}
	switch phase {
	case runPhaseDetection:
		opts := detectorSettings{
			Host: actionPinServices{}.runHost(), EngineConfig: data.Engine, Model: data.Model,
			Agent: data.Sandbox.Agent, Firewall: data.Network.Firewall, Budgets: data.Budgets, GitHubMode: proxy,
		}
		return agentrun.NewDetection(data, opts)
	case runPhaseEvals:
		return agentrun.NewEvalsEngine(data, actionPinServices{}.runHost(), proxy)
	default:
		return NewMainEngineRun(data)
	}
}

func TestRoleInputSnapshots(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{Env: map[string]string{"KEY": "original"}},
		Tools:  &ToolsConfig{Bash: &BashToolConfig{AllowedCommands: []string{"echo"}}},
	}
	data.Evals.Questions = []evals.Question{{ID: "original"}}
	decisions := NewCompiler().standaloneSteps().buildEvalsDecisionData(data)
	run := NewMainEngineRun(data)
	data.Engine.Env["KEY"] = "source"
	data.Tools.Bash.AllowedCommands[0] = "source"
	data.Evals.Questions[0].ID = "source"
	run.EngineConfig().Env["KEY"] = "renderer"
	run.EffectiveTools().Bash.AllowedCommands[0] = "renderer"
	decisions.Questions()[0].ID = "renderer"
	require.Equal(t, "original", run.EngineConfig().Env["KEY"])
	require.Equal(t, "echo", run.Tools().Bash.AllowedCommands[0])
	require.Equal(t, "original", decisions.Questions()[0].ID)
}

func testRunPhase(detection, evals bool) string {
	if detection {
		return runPhaseDetection
	}
	if evals {
		return runPhaseEvals
	}
	return runPhaseAgent
}
