//go:build !integration

package workflow_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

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
