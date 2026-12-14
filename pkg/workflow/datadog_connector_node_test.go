//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func datadogNode(t *testing.T) string {
	t.Helper()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required for bundled Datadog runtime coverage")
	}
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	return runtime
}

func TestDatadogConnectorBundledNodeFrozenPlans(t *testing.T) {
	runtime := datadogNode(t)
	source := strings.Replace(datadogFixture(t, "workflow.md"), `["12345678"]`, `["12345678", "12345679", "999999999999999"]`, 1)
	source = strings.Replace(source, "["+datadogIncidentID+"]", "["+datadogIncidentID+", 99999999-2222-4333-8444-555555555555]", 1)
	_, data, _, err := parseDatadogConsumer(t, source)
	require.NoError(t, err)
	config := data.Connectors.Resolved["datadog"]
	reader, err := config.Agent.Encode()
	require.NoError(t, err)
	writer, err := config.SafeOutputs.Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]string{
		"reader": reader, "writer": writer,
		"monitor": datadogFixture(t, "monitor.json"), "incident": datadogFixture(t, "incident.json"),
	})
	require.NoError(t, err)
	command := nodejstest.Command(t, "../connectors/testdata/providers/datadog/runtime.cjs", runtime)
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var result struct{ Checks int }
	require.NoError(t, json.Unmarshal(output, &result))
	require.Equal(t, 48, result.Checks, "the bundled runtime must execute every Datadog boundary case")
}

func TestDatadogConnectorGeneratedEffectStagesInBundledNode(t *testing.T) {
	runtime := datadogNode(t)
	_, data, _, err := parseDatadogConsumer(t, datadogFixture(t, "workflow.md"))
	require.NoError(t, err)
	effect := data.SafeOutputs.Scripts["datadog-rename-incident"]
	require.NotNil(t, effect)
	root := t.TempDir()
	scripts := filepath.Join(root, "gh-aw", "actions")
	require.NoError(t, os.MkdirAll(scripts, 0700))
	for _, file := range []string{"connector_runtime.cjs", "connector_regex.cjs", "error_codes.cjs", "wire_shapes.cjs", "wire_shapes.schema.json"} {
		content, err := os.ReadFile(filepath.Join(filepath.Dir(runtime), file))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(scripts, file), content, 0600))
	}
	input, err := json.Marshal(map[string]any{"script": effect.Script, "assets": filepath.Dir(runtime), "item": map[string]any{
		"type": "datadog_rename_incident", "incident-id": datadogIncidentID, "title": "Staged build evidence",
	}})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "datadog_connector_node_datadog_connector_generated_effect_stages_in_bundled_node.cjs"))
	command.Env = []string{"RUNNER_TEMP=" + root, connectorEnvPrefix("datadog") + "PLAN=" + data.Connectors.Resolved["datadog"].SafeOutputPlan}
	command.Stdin = strings.NewReader(string(input))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	request, err := data.Connectors.Resolved["datadog"].SafeOutputs.PrepareSafeOutput("rename-incident", map[string]any{
		"incident-id": datadogIncidentID, "title": "Staged build evidence",
	})
	require.NoError(t, err)
	expected, err := json.Marshal(map[string]any{"staged": true, "request": request})
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(output))
	require.NotContains(t, string(output), "OAUTH_TOKEN")
	require.NotContains(t, string(output), "createdResource")
}
