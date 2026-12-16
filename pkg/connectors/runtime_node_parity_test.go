package connectors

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

func connectorNodeRuntime(t *testing.T) string {
	t.Helper()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required for bundled connector runtime parity")
	}
	runtime, err := filepath.Abs(filepath.Join("..", "..", "actions", "setup", "js", "connector_runtime.cjs"))
	require.NoError(t, err)
	return runtime
}

func TestConnectorNodeDecodesGoPhaseSnapshots(t *testing.T) {
	runtime := connectorNodeRuntime(t)
	full := fixturePlan(t, "https://api.example.com")
	for _, phase := range []string{"agent", "context", "safe-output"} {
		t.Run(phase, func(t *testing.T) {
			plan, err := full.ForPhase(phase)
			require.NoError(t, err)
			for format, encode := range map[string]func() (string, error){"legacy": plan.Encode, "json": plan.EncodeJSON} {
				t.Run(format, func(t *testing.T) {
					encoded, err := encode()
					require.NoError(t, err)
					command := nodejstest.Command(t, nodejstest.Fixture(t, "runtime_node_parity_connector_node_decodes_go_phase_snapshots.cjs"), runtime)
					command.Stdin = strings.NewReader(encoded)
					output, err := command.CombinedOutput()
					require.NoError(t, err, "%s", output)
					require.Equal(t, plan.Digest, string(output))
				})
			}
		})
	}
}

func TestConnectorNodeStagesGoSafeOutputSnapshot(t *testing.T) {
	runtime := connectorNodeRuntime(t)
	full := fixturePlan(t, "https://api.example.com")
	plan, err := full.ForPhase("safe-output")
	require.NoError(t, err)
	args := map[string]any{"issue": "ISSUE-1", "text": "Untrusted <text> & ${{ data }}"}
	request, err := plan.PrepareSafeOutput("add-comment", args)
	require.NoError(t, err)
	expected, err := json.Marshal(map[string]any{"staged": true, "request": request})
	require.NoError(t, err)
	encoded, err := plan.EncodeJSON()
	require.NoError(t, err)
	input, err := json.Marshal(args)
	require.NoError(t, err)
	command := nodejstest.Command(t, runtime, "invoke", "safe-output", "add-comment", "--stage")
	command.Env = append(os.Environ(), "GH_AW_CONNECTOR_PLAN="+encoded)
	command.Stdin = strings.NewReader(string(input))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.JSONEq(t, string(expected), string(output))
}
