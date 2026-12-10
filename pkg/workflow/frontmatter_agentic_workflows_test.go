//go:build !integration

package workflow

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgenticWorkflowsToolConfigJSONTags(t *testing.T) {
	data, err := json.Marshal(&ToolsConfig{
		AgenticWorkflows: &AgenticWorkflowsToolConfig{Enabled: true, AllowWriteTools: true},
	})
	require.NoError(t, err)
	var tools map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &tools))
	require.Contains(t, tools, "agentic-workflows")
	assert.JSONEq(t, `{"allow-write-tools":true}`, string(tools["agentic-workflows"]))
}
