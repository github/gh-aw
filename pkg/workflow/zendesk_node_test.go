//go:build !integration

package workflow

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestZendeskConnectorBundledNodeExecution(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required for bundled Zendesk execution")
	}
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	read, err := zendeskPlan(t, "agent").Encode()
	require.NoError(t, err)
	write, err := zendeskPlan(t, "safe-output").Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{
		"read": read, "write": write, "ticket": zendeskFixture(t, "ticket.json"),
		"note": zendeskFixture(t, "note.json"), "args": zendeskReadArgs(), "noteArgs": zendeskNoteArgs(),
	})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "zendesk_node_zendesk_connector_bundled_node_execution.cjs"), runtime)
	command.Env = []string{}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Equal(t, "Zendesk bundled Node execution verified\n", string(output))
}
