//go:build !integration

package workflow

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestConnectorMinimalReadCommentExposure(t *testing.T) {
	for _, provider := range []string{"linear", "jira", "azure-devops"} {
		t.Run(provider, func(t *testing.T) {
			var data *WorkflowData
			var readers, secrets []string
			switch provider {
			case "linear":
				_, parsed, _, err := parseLinearConnectorWorkflow(t, linearConnectorImport, "tools:\n  linear: [get-issue]\nsafe-outputs:\n  linear-add-comment:\n")
				require.NoError(t, err)
				data, readers, secrets = parsed, []string{"get-issue"}, []string{"LINEAR_READ_API_KEY"}
			case "jira":
				imports := strings.Replace(jiraEmbeddedImport, "      queries: [project = APP ORDER BY created DESC]\n", "", 1)
				_, parsed, _, err := parseJiraMigrationWorkflow(t, imports+"tools:\n  jira:\n    personal: [getJiraIssue]\nsafe-outputs:\n  jira-add-comment:\n")
				require.NoError(t, err)
				data, readers, secrets = parsed, []string{"personal__getJiraIssue"}, []string{"JIRA_MCP_PERSONAL_BASIC_AUTH"}
			case "azure-devops":
				_, parsed, _ := parseAzureDevOpsConsumer(t, "tools:\n  azure-devops: [get-work-item-description]\nsafe-outputs:\n  azure-devops-comment-on-work-item:\n")
				data, readers, secrets = parsed, []string{"get_work_item_description"}, []string{"AZURE_DEVOPS_READ_TOKEN"}
			}
			connector := data.Connectors.Resolved[provider]
			require.Equal(t, readers, connector.Agent.ToolNames())
			require.Equal(t, secrets, connector.Agent.Secrets())
			effect := "add-comment"
			if provider == "azure-devops" {
				effect = "comment-on-work-item"
			}
			require.Equal(t, []string{effect}, connector.SafeOutputs.SafeOutputNames())
			require.Nil(t, connector.Context)
			require.False(t, usesSafeOutputsArtifactStaging(data.SafeOutputs), "unselected file capabilities must not enable their artifact channel")
			encoded, err := connector.Agent.Encode()
			require.NoError(t, err)
			checkMinimalConnectorAdvertisement(t, encoded, readers)
		})
	}
}

func checkMinimalConnectorAdvertisement(t *testing.T, encoded string, names []string) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"plan": encoded, "names": names})
	require.NoError(t, err)
	module, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "connector_minimal_exposure_check_minimal_connector_advertisement.cjs"), module)

	command.Stdin = bytes.NewReader(payload)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
