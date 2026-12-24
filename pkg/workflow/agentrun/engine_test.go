package agentrun

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/require"
)

func TestMainInputCopiesNestedSettings(t *testing.T) {
	values := []string{"original"}
	labels := []string{"linux"}
	ports := []int{5432}
	inference := &model.ResolvedConnectorInference{AllowedDomains: []string{"selected.example"}}
	data := &model.Workflow{
		RunsOn:    labels,
		Container: map[string]any{"ports": ports},
		Engine: &model.EngineConfig{Version: "1", Features: map[string]any{
			"nested": []any{map[string][]string{"values": values}}, "unset": nil,
		}},
		Connectors: model.ConnectorState{Resolved: map[string]*model.WorkflowConnector{
			"selected": {Inference: inference},
		}},
	}
	run := NewMain(data, MainOptions{})
	labels[0] = "source"
	ports[0] = 1234
	values[0] = "source"
	inference.AllowedDomains[0] = "source"
	for _, variant := range []*EngineRun{run, run.WithVersion("2")} {
		variant.RunsOn().([]string)[0] = "renderer"
		variant.Container().(map[string]any)["ports"].([]int)[0] = 9999
		require.Equal(t, []string{"linux"}, variant.RunsOn())
		require.Equal(t, map[string]any{"ports": []int{5432}}, variant.Container())
		cfg := variant.EngineConfig()
		require.Nil(t, cfg.Features["unset"])
		nested := cfg.Features["nested"].([]any)[0].(map[string][]string)
		require.Equal(t, "original", nested["values"][0])
		nested["values"][0] = "renderer"
		variant.ConnectorDomains()[0] = "renderer"
		require.Equal(t, []string{"selected.example"}, variant.ConnectorDomains())
	}
	require.Equal(t, "1", run.EngineConfig().Version)
	require.Equal(t, "source", values[0])
	require.Equal(t, "source", labels[0])
	require.Equal(t, 1234, ports[0])
}

func TestRunDiagnosticWithoutHost(t *testing.T) {
	run := NewMain(&model.Workflow{}, MainOptions{})
	require.NotPanics(t, func() { run.EmitDiagnostic("warning") })
}

func TestGatewayOnlyChangesMainMCPSettings(t *testing.T) {
	data := &model.Workflow{}
	main := NewMain(data, MainOptions{})
	detector := NewDetection(data, DetectionOptions{Agent: &sandbox.AgentConfig{Mounts: []string{"detector"}}})
	cfg := sandbox.Config{
		Agent: &sandbox.AgentConfig{Mounts: []string{"main"}},
		MCP:   &sandbox.MCPConfig{Mounts: []string{"gateway"}},
	}
	gateway := main.WithGatewaySandbox(cfg)
	restricted := detector.WithGatewaySandbox(cfg)
	cfg.MCP.Mounts[0] = "changed"
	require.Nil(t, main.Sandbox().MCP)
	require.Nil(t, gateway.Sandbox().Agent)
	require.Equal(t, []string{"gateway"}, gateway.Sandbox().MCP.Mounts)
	require.Nil(t, restricted.Sandbox().MCP)
	require.Equal(t, []string{"detector"}, restricted.Sandbox().Agent.Mounts)
	require.Empty(t, detector.ConnectorDomains())
}
