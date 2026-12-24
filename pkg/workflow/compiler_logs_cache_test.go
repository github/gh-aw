//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmitCustomStepsDoesNotRestoreSharedLogsCache(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{YAML: "schedule: daily"},
		Steps:    testSteps(t, "steps:\n  - name: Download logs\n    run: gh aw logs"),
	}
	var yaml strings.Builder

	require.NoError(t, (&Compiler{}).standaloneSteps().emitCustomSteps(new(agentResult), &yaml, data.Steps, false, customStepLayout{data: data}))

	assert.NotContains(t, yaml.String(), "Restore shared agentic logs cache")
}
