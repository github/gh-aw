//go:build !integration

package workflow_test

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestExternalLSPInstallSteps(t *testing.T) {
	manager := workflow.NewLSPManager(map[string]workflow.LSPServerConfig{"yaml": {}})
	var steps []workflow.GitHubActionStep = manager.GenerateInstallSteps(nil)
	require.Len(t, steps, 1)
	install := strings.Join(steps[0], "\n")
	require.Contains(t, install, `NPM_CONFIG_IGNORE_SCRIPTS: "true"`)
	require.Contains(t, install, "NPM_CONFIG_MIN_RELEASE_AGE:")
	data := &workflow.WorkflowData{}
	data.Runtimes.RunInstallScripts = true
	require.NotContains(t, strings.Join(manager.GenerateInstallSteps(data)[0], "\n"), "NPM_CONFIG_IGNORE_SCRIPTS")
}

type customEngine struct{ *workflow.CopilotEngine }

func (customEngine) GetID() string { return "custom" }
func (customEngine) GetRequiredSecretNames(*workflow.EngineRun) []string {
	return []string{"CUSTOM_KEY"}
}
func (customEngine) UsesWebFetchFallback(*workflow.EngineRun) bool { return true }

func TestExternalEngineHooks(t *testing.T) {
	registry := workflow.NewEngineRegistry()
	require.NoError(t, registry.Register(customEngine{workflow.NewCopilotEngine()}))
	engine, err := registry.GetEngine("custom")
	require.NoError(t, err)
	run := workflow.NewMainEngineRun(&workflow.WorkflowData{})
	require.Equal(t, []string{"CUSTOM_KEY"}, engine.GetRequiredSecretNames(run))
	require.True(t, engine.UsesWebFetchFallback(run))
}
