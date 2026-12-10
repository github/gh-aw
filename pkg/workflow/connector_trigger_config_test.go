//go:build !integration

package workflow

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

const connectorConfigRemediation = "Run `gh aw compile --json` and read connector_remediation.\nSet project to an uppercase Jira key, then recompile."

func connectorConfigWorkflow(t *testing.T, on string) string {
	t.Helper()
	var document map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(awConnectorSource(t)), &document))
	trigger := document["connectors"].(map[string]any)["tracker"].(map[string]any)["triggers"].(map[string]any)["issue-created"].(map[string]any)
	trigger["resourceOrigins"] = []string{"https://api.example.com"}
	trigger["resources"] = map[string]string{"/issue/id": "issues"}
	trigger["configSchema"] = map[string]any{
		"type":                 "object",
		"required":             []string{"project"},
		"additionalProperties": false,
		"properties": map[string]any{
			"project": map[string]any{"type": "string", "pattern": "^[A-Z][A-Z0-9]+$"},
			"labels":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 2},
		},
	}
	trigger["remediation"] = connectorConfigRemediation
	source, err := yaml.Marshal(document)
	require.NoError(t, err)
	header := strings.Replace(awConnectorHeader, "on: workflow_dispatch\n", on, 1)
	return header + string(source) + "---\nRead approved event references only.\n"
}

func parseConnectorConfigWorkflow(t *testing.T, on string) (*WorkflowData, error) {
	t.Helper()
	compiler, root := awConnectorCompiler(t)
	compiler.repoConfig, compiler.repoConfigLoaded = &RepoConfig{GatewayDispatch: true}, true
	return compiler.ParseWorkflowString(connectorConfigWorkflow(t, on), filepath.Join(root, ".github", "workflows", "connector-config.md"))
}

func TestConnectorTriggerConfigSchemaAcceptsValidSubtree(t *testing.T) {
	for _, on := range []string{
		"on:\n  tracker-issue-created:\n    project: OPS\n    labels: [bug]\n",
		"on:\n  gateway-dispatch:\n    tracker:\n      issue-created:\n        project: OPS\n",
	} {
		data, err := parseConnectorConfigWorkflow(t, on)
		require.NoError(t, err, on)
		require.Len(t, data.WebhookSubscriptions, 1)
		encoded, err := data.Connectors["tracker"].Plan.EncodeJSON()
		require.NoError(t, err)
		require.Contains(t, encoded, `"project": "OPS"`, on)
	}
}

func TestConnectorTriggerConfigSchemaReportsLocatedDiagnostics(t *testing.T) {
	on := "on:\n  tracker-issue-created:\n    project: ops-secret-value\n    labels: [a, b, c]\n    extra: true\n"
	_, err := parseConnectorConfigWorkflow(t, on)
	require.Error(t, err)
	payloads := ConnectorRemediationPayloads(err)
	require.Len(t, payloads, 1)
	payload := payloads[0]
	require.Equal(t, "tracker", payload.Connector.Alias)
	require.NotEmpty(t, payload.Connector.ID)
	require.Contains(t, payload.Connector.Digest, "sha256:")
	require.Equal(t, "issue-created", payload.Trigger)
	require.Equal(t, "/on/tracker-issue-created", payload.Path)
	require.Equal(t, connectorConfigRemediation, payload.Remediation)
	require.Equal(t, "connector-config.md", payload.Workflow)

	keywords := map[string]ConnectorRemediationFailure{}
	for _, failure := range payload.Failures {
		keywords[failure.Keyword] = failure
		require.Regexp(t, `^GHAW-CTC-[0-9A-F]{12}$`, failure.ID)
		require.Positive(t, failure.Line, failure.Keyword)
		require.Positive(t, failure.Column, failure.Keyword)
	}
	require.Equal(t, "/on/tracker-issue-created/project", keywords["pattern"].Path)
	require.Equal(t, 4, keywords["pattern"].Line)
	require.Equal(t, "/on/tracker-issue-created/labels", keywords["maxItems"].Path)
	require.Equal(t, []string{"extra"}, keywords["additionalProperties"].Properties)
	require.Equal(t, 6, keywords["additionalProperties"].Line)

	message := err.Error()
	require.NotContains(t, message, "ops-secret-value", "diagnostics must not echo configuration values")
	require.Contains(t, message, "connector-config.md:4:")
	require.Contains(t, message, "Remediation for connector \"tracker\" trigger \"issue-created\"")
	require.Equal(t, 1, strings.Count(message, "\n  Set project to an uppercase Jira key"), "remediation is printed once per trigger")

	extracted, extractErr := ExtractConnectorRemediation(message)
	require.NoError(t, extractErr)
	require.Equal(t, payloads, extracted)
}

func TestConnectorTriggerConfigSchemaRequiresConfigurationForBareSelections(t *testing.T) {
	for _, on := range []string{
		"on:\n  tracker-issue-created:\n",
		"on:\n  gateway-dispatch:\n    tracker: [issue-created]\n",
	} {
		_, err := parseConnectorConfigWorkflow(t, on)
		payloads := ConnectorRemediationPayloads(err)
		require.Len(t, payloads, 1, on)
		require.Equal(t, "type", payloads[0].Failures[0].Keyword, on)
	}
}

func TestConnectorTriggerConfigDiagnosticIDsAreStable(t *testing.T) {
	first, err := parseConnectorConfigWorkflow(t, "on:\n  tracker-issue-created:\n    project: bad\n")
	require.Nil(t, first)
	a := ConnectorRemediationPayloads(err)
	_, err = parseConnectorConfigWorkflow(t, "on:\n  gateway-dispatch:\n    tracker:\n      issue-created:\n        project: worse\n")
	b := ConnectorRemediationPayloads(err)
	require.Len(t, a, 1)
	require.Len(t, b, 1)
	require.Equal(t, a[0].Failures[0].ID, b[0].Failures[0].ID, "IDs ignore selection syntax and values")
}

func TestConnectorTriggerConfigErrorDeduplicatesRemediation(t *testing.T) {
	payload := ConnectorRemediationMetadata{
		Connector:   ConnectorRemediationConnector{Alias: "jira", ID: "aw.github.com/jira"},
		Trigger:     "issue-created",
		Remediation: "Fix the project key.",
		Failures:    []ConnectorRemediationFailure{{ID: "GHAW-CTC-000000000001", Path: "/on/jira-issue-created", Keyword: "type", Message: "must be object"}},
	}
	other := payload
	other.Trigger = "issue-updated"
	message := (&ConnectorTriggerConfigError{Triggers: []ConnectorRemediationMetadata{payload, payload, other}}).Error()
	require.Equal(t, 2, strings.Count(message, "Remediation for connector"))
	extracted, err := ExtractConnectorRemediation(message)
	require.NoError(t, err)
	require.Len(t, extracted, 3, "every failure keeps its machine-readable payload")
	require.Equal(t, 1, strings.Count(message, "# gh-aw-manifest: "), "payloads share one manifest header")
	require.NotContains(t, message, "gh-aw-metadata")
}

func TestExtractConnectorRemediationReadsManifestPayloads(t *testing.T) {
	content := "# gh-aw-metadata: {\"schema_version\":\"v3\",\"frontmatter_hash\":\"abc\"}\n" +
		"# gh-aw-manifest: {\"version\":1,\"secrets\":[],\"actions\":[],\"mcp_servers\":[],\"admission\":false,\"agent_metadata\":{}}\n" +
		"# gh-aw-manifest: {\"version\":1,\"connector_remediation\":[{\"connector\":{\"alias\":\"jira\",\"id\":\"aw.github.com/jira\"},\"trigger\":\"issue-created\",\"path\":\"/on/jira-issue-created\",\"failures\":[]}]}\n"
	payloads, err := ExtractConnectorRemediation(content)
	require.NoError(t, err)
	require.Len(t, payloads, 1)
	require.Equal(t, "jira", payloads[0].Connector.Alias)

	manifest, err := ExtractGHAWManifestFromLockFile(strings.SplitN(content, "\n", 3)[2])
	require.NoError(t, err)
	require.Len(t, manifest.ConnectorRemediation, 1, "the standard manifest parser decodes the payload")
}
