//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmitCustomStepsDoesNotRestoreSharedLogsCache(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{YAML: "schedule: daily"},
		Steps:    testSteps(t, "steps:\n  - name: Download logs\n    run: gh aw logs"),
	}

	customResult := new(agentResult)
	require.NoError(t, emitCustomSteps(customResult, data.Steps, false, customStepLayout{}, (&Compiler{}).report.Warning))

	assert.NotContains(t, renderAgentSteps(t, customResult), "Restore shared agentic logs cache")
}
