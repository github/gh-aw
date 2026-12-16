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

func TestServiceNowBundledNodeRuntime(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required to exercise the shipped connector host")
	}
	compiler, path := serviceNowImportCompiler(t, serviceNowImportGrants,
		"tools:\n  servicenow: [get-incident, get-requested-item]\nsafe-outputs:\n  staged: true\n  servicenow-append-incident-work-note:\n  servicenow-append-requested-item-work-note:\n")
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	config := data.Connectors.Resolved["servicenow"]
	agent, err := config.Agent.Encode()
	require.NoError(t, err)
	effects, err := config.SafeOutputs.Encode()
	require.NoError(t, err)
	setup, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	runner := t.TempDir()
	assets := filepath.Join(runner, "gh-aw", "actions")
	require.NoError(t, os.MkdirAll(assets, 0700))
	for _, name := range []string{"connector_runtime.cjs", "connector_regex.cjs", "error_codes.cjs", "wire_shapes.cjs", "wire_shapes.schema.json"} {
		content, err := os.ReadFile(filepath.Join(setup, name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(assets, name), content, 0600))
	}
	scripts := map[string]string{}
	expected := map[string]any{}
	for _, target := range []struct{ name, record string }{
		{"incident", serviceNowImportIncident},
		{"requested-item", serviceNowImportItem},
	} {
		operation := "append-" + target.name + "-work-note"
		scripts[operation] = data.SafeOutputs.Scripts["servicenow-"+operation].Script
		intent, err := config.SafeOutputs.PrepareSafeOutput(operation, map[string]any{
			"record": target.record, "note": "Synthetic review\n${{ secrets.NOT_A_SECRET }} $(not-code)",
		})
		require.NoError(t, err)
		expected[operation] = map[string]any{"staged": true, "request": intent}
	}
	input, err := json.Marshal(map[string]any{
		"agent": agent, "effects": effects, "setup": setup, "runner": runner,
		"scripts": scripts, "expected": expected, "plan": config.SafeOutputPlan,
	})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "service_now_node_driver.cjs"), filepath.Join(assets, "connector_runtime.cjs"))
	command.Stdin = strings.NewReader(string(input))
	command.Env = []string{}
	var diagnostics strings.Builder
	command.Stderr = &diagnostics
	output, err := command.Output()
	require.NoError(t, err, "%s\n%s", output, diagnostics.String())
	require.JSONEq(t, `{"tables":2,"generatedStagedEffects":2}`, string(output))
}
