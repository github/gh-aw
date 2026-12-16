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

func TestTeamsConnectorPublicNodeExecution(t *testing.T) {
	_, err := nodejs.Executable()
	require.NoError(t, err, "Node.js is required to verify the deployed Teams connector runtime")
	source, _ := teamsPublicDocumentation(t)
	source = strings.Replace(source, `threads: ["1730000000000"]`, `threads: ["1730000000000", "1730000000999"]`, 1)
	_, data, _, err := teamsPublicCompiler(t, source, false)
	require.NoError(t, err)
	config := data.Connectors.Resolved["teams"]
	reader, err := config.Agent.Encode()
	require.NoError(t, err)
	writer, err := config.SafeOutputs.Encode()
	require.NoError(t, err)
	message, err := os.ReadFile("../connectors/testdata/providers/teams/message.json")
	require.NoError(t, err)
	staged, err := config.SafeOutputs.PrepareSafeOutput("reply-to-activity", teamsPublicWriteArguments("Fixture reply"))
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{
		"reader": reader, "writer": writer, "message": json.RawMessage(message),
		"readArgs": teamsPublicReadArguments(), "writeArgs": teamsPublicWriteArguments("Fixture reply"),
		"staged": map[string]any{"staged": true, "request": staged},
	})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "teams_node_execution_driver.cjs"), runtime)
	command.Stdin = strings.NewReader(string(input))
	command.Env = []string{"PATH=" + os.Getenv("PATH")}
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Equal(t, "Teams Node reads, replies, boundaries, and staging verified\n", string(output))
}

func TestTeamsConnectorPublicNodeStagingCLI(t *testing.T) {
	_, err := nodejs.Executable()
	require.NoError(t, err)
	source, _ := teamsPublicDocumentation(t)
	_, data, _, err := teamsPublicCompiler(t, source, false)
	require.NoError(t, err)
	plan := data.Connectors.Resolved["teams"].SafeOutputs
	encoded, err := plan.Encode()
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	args := teamsPublicWriteArguments("Fixture reply")
	input, err := json.Marshal(args)
	require.NoError(t, err)
	for _, operation := range plan.SafeOutputNames() {
		t.Run(operation, func(t *testing.T) {
			prepared, err := plan.PrepareSafeOutput(operation, args)
			require.NoError(t, err)
			expected, err := json.Marshal(map[string]any{"staged": true, "request": prepared})
			require.NoError(t, err)
			command := nodejstest.Command(t, runtime, "invoke", "safe-output", operation, "--stage")
			command.Stdin = strings.NewReader(string(input))
			command.Env = []string{"GH_AW_CONNECTOR_PLAN=" + encoded}
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			require.JSONEq(t, string(expected), string(output))
		})
	}
}
