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

func TestConnectorPlainBodyPublication(t *testing.T) {
	_, err := nodejs.Executable()
	require.NoError(t, err)
	_, data, _, err := parseLinearConnectorWorkflow(t, jiraParityImport,
		"safe-outputs:\n  jira-add-comment:\n  jira-update-issue-description:\n")
	require.NoError(t, err)
	jira, err := data.Connectors.Resolved["jira"].SafeOutputs.Encode()
	require.NoError(t, err)
	zendesk, err := zendeskPlan(t, "safe-output").Encode()
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]string{"jira": jira, "zendesk": zendesk})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "connector_plain_publication_connector_plain_body_publication.cjs"), runtime)

	command.Env = []string{}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
