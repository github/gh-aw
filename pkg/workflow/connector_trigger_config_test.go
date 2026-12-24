//go:build !integration

package workflow

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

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
	document["connectors"].(map[string]any)["tracker"].(map[string]any)["triggers"].(map[string]any)["issue-updated"] = trigger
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
		require.Len(t, data.Connectors.WebhookSubscriptions, 1)
		encoded, err := data.Connectors.Resolved["tracker"].Plan.EncodeJSON()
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
	require.NotContains(t, message, "# gh-aw-manifest:")
}

func TestConnectorTriggerConfigLocatesShorthandAndRepeatedProperties(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, on, failingLine string
		wantPath              string
	}{
		{
			name:        "shorthand",
			on:          "on: tracker-issue-created\n",
			wantPath:    "/on/tracker-issue-created",
			failingLine: "on: tracker-issue-created",
		},
		{
			name: "repeated property",
			on: "on:\n  gateway-dispatch:\n    tracker:\n      issue-created:\n        project: OPS\n" +
				"      issue-updated:\n        project: bad\n",
			wantPath:    "/on/gateway-dispatch/tracker/issue-updated/project",
			failingLine: "        project: bad",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler, root := awConnectorCompiler(t)
			compiler.repoConfig, compiler.repoConfigLoaded = &RepoConfig{GatewayDispatch: true}, true
			source := connectorConfigWorkflow(t, test.on)
			_, err := compiler.ParseWorkflowString(source, filepath.Join(root, ".github", "workflows", "connector-config.md"))
			require.Error(t, err)
			payloads := ConnectorRemediationPayloads(err)
			require.Len(t, payloads, 1)
			require.NotEmpty(t, payloads[0].Failures)
			require.Equal(t, test.wantPath, payloads[0].Failures[0].Path)
			expectedLine := strings.Count(source[:strings.Index(source, test.failingLine)], "\n") + 1
			require.Equal(t, expectedLine, payloads[0].Failures[0].Line)
		})
	}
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

func TestConnectorTriggerConfigSchemaValidatesEmptyMappings(t *testing.T) {
	for _, on := range []string{
		"on:\n  tracker-issue-created: {}\n",
		"on:\n  gateway-dispatch:\n    tracker:\n      issue-created: {}\n",
	} {
		_, err := parseConnectorConfigWorkflow(t, on)
		payloads := ConnectorRemediationPayloads(err)
		require.Len(t, payloads, 1, on)
		require.Len(t, payloads[0].Failures, 1, on)
		require.Equal(t, "required", payloads[0].Failures[0].Keyword, on)
	}
}

func TestConnectorTriggerConfigSchemaPreservesExplicitEmptySchema(t *testing.T) {
	compiler, root := awConnectorCompiler(t)
	compiler.repoConfig, compiler.repoConfigLoaded = &RepoConfig{GatewayDispatch: true}, true
	source := connectorConfigWorkflow(t, "on:\n  tracker-issue-created:\n    project: 9007199254740993\n")
	var document map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(strings.Split(source, "---\n")[1]), &document))
	trigger := document["connectors"].(map[string]any)["tracker"].(map[string]any)["triggers"].(map[string]any)["issue-created"].(map[string]any)
	trigger["configSchema"] = map[string]any{}
	frontmatter, err := yaml.Marshal(document)
	require.NoError(t, err)

	data, err := compiler.ParseWorkflowString("---\n"+string(frontmatter)+"---\nRead approved event references only.\n", filepath.Join(root, ".github", "workflows", "connector-config.md"))
	require.NoError(t, err)
	config, ok := data.Connectors.Resolved["tracker"].Plan.TriggerConfig("issue-created")
	require.True(t, ok)
	require.Equal(t, map[string]any{"project": json.Number("9007199254740993")}, config)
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

func TestConnectorTriggerConfigDigestIgnoresEarlierSelectionValues(t *testing.T) {
	firstOn := "on:\n  gateway-dispatch:\n    tracker:\n      issue-created:\n        project: ENG\n      issue-updated:\n        project: bad\n"
	secondOn := strings.Replace(firstOn, "project: ENG", "project: OPS", 1)
	_, firstErr := parseConnectorConfigWorkflow(t, firstOn)
	_, secondErr := parseConnectorConfigWorkflow(t, secondOn)
	first, second := ConnectorRemediationPayloads(firstErr), ConnectorRemediationPayloads(secondErr)
	require.Len(t, first, 1)
	require.Len(t, second, 1)
	require.Equal(t, first[0].Connector.Digest, second[0].Connector.Digest)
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
	require.NotContains(t, message, "# gh-aw-manifest:")
	require.NotContains(t, message, "gh-aw-metadata")
}

func TestConnectorTriggerConfigRemediationStripsTerminalControls(t *testing.T) {
	t.Parallel()
	payload := ConnectorRemediationMetadata{
		Connector:   ConnectorRemediationConnector{Alias: "tracker", ID: "example.com/tracker"},
		Trigger:     "issue-created",
		Remediation: "Set PROJECT_KEY.\t\r\x1b[2J\x07Then recompile.\n",
	}
	message := RenderConnectorRemediation([]ConnectorRemediationMetadata{payload})
	require.NotContains(t, message, "\r")
	require.NotContains(t, message, "\x1b")
	require.NotContains(t, message, "\x07")
	require.Contains(t, message, "Set PROJECT_KEY.\t[2JThen recompile.")
}

func TestConnectorTriggerConfigErrorRedactsTokenShapedPaths(t *testing.T) {
	t.Parallel()
	payload := ConnectorRemediationMetadata{
		Connector: ConnectorRemediationConnector{Alias: "tracker", ID: "example.com/tracker"},
		Trigger:   "issue-created",
		Failures: []ConnectorRemediationFailure{{
			Path: "/on/PRIVATE_TOKEN", SchemaPath: "/properties/PRIVATE_TOKEN/type",
			Keyword: "type", Message: "must be string",
		}},
	}
	message := (&ConnectorTriggerConfigError{Triggers: []ConnectorRemediationMetadata{payload}}).Error()
	require.NotContains(t, message, "PRIVATE_TOKEN")
	require.Contains(t, message, "/on/[REDACTED]")
	require.Contains(t, message, "/properties/[REDACTED]/type")
}

func TestCollectConnectorConfigsForManifest(t *testing.T) {
	data, err := parseConnectorConfigWorkflow(t, "on:\n  tracker-issue-created:\n    project: ENG\n")
	require.NoError(t, err)

	configs := collectConnectorConfigsForManifest(data.Connectors)
	require.Equal(t, []lockmanifest.ConnectorConfig{{
		Alias: "tracker", Trigger: "issue-created", Config: map[string]any{"project": "ENG"},
	}}, configs)
}
