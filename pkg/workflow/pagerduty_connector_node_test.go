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

func TestPagerDutyConnectorBundledNodeExecution(t *testing.T) {
	read, write := pagerDutyPlans(t)
	reader, err := read.Encode()
	require.NoError(t, err)
	writer, err := write.Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{
		"reader": reader, "writer": writer,
		"incident": json.RawMessage(pagerDutyFixture(t, "incident.json")),
		"note":     json.RawMessage(pagerDutyFixture(t, "note.json")),
		"readArgs": pagerDutyReadArgs(), "noteArgs": pagerDutyNoteArgs(),
	})
	require.NoError(t, err)
	_, err = nodejs.Executable()
	require.NoError(t, err, "Node.js is required to verify the bundled execution host")
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "pager_duty_node_checks.cjs"), runtime)
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.JSONEq(t, `{"reads":2,"writes":1,"staged":true}`, string(output))
}
