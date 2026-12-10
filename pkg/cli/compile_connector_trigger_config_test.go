//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

const connectorTriggerConfigShared = `---
connectors:
  tracker:
    endpoints:
      api: https://api.example.com
    credentials:
      reader:
        header: Authorization
        phase: agent
        scheme: bearer
        scopes: [issues:read]
        secret: EXAMPLE_READ_TOKEN
    triggers:
      issue-created:
        match:
          /event: issue.created
        nativeEvents: [issue.created]
        normalize:
          subject: /issue/id
        verificationProfile: example.com/hmac-sha256
        resourceOrigins: [https://api.example.com]
        configSchema:
          type: object
          additionalProperties: false
          required: [project]
          properties:
            project:
              type: string
              pattern: "^[A-Z][A-Z0-9]+$"
        remediation: |
          Read connector_remediation from gh aw compile --json.
          Set project to an uppercase project key, then recompile.
---
Shared tracker connector.
`

func TestCompileConnectorTriggerConfigFailurePersistsRemediation(t *testing.T) {
	root := t.TempDir()
	enableWebhookTriggers(t, root)
	require.NoError(t, os.WriteFile(filepath.Join(root, "tracker.md"), []byte(connectorTriggerConfigShared), 0o600))
	path := filepath.Join(root, "triage.md")
	source := "---\non:\n  tracker-issue-created:\n    project: lowercase-key\n    unexpected: 1\nimports:\n  - tracker.md\npermissions:\n  contents: read\nengine: copilot\n---\nTriage issues.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	result := compileWorkflowFile(context.Background(), workflow.NewCompiler(), path, compileWorkflowFileOptions{jsonOutput: true})
	require.False(t, result.success)
	require.NoFileExists(t, filepath.Join(root, "triage.lock.yml"))

	issues := result.validationResult.Errors
	require.Len(t, issues, 2)
	for _, issue := range issues {
		require.Equal(t, "parse_error", issue.Type)
		require.Equal(t, workflow.ConnectorTriggerConfigRuleID, issue.RuleID)
		require.Equal(t, path, issue.File)
		require.Positive(t, issue.Line)
		require.NotContains(t, issue.Message, "lowercase-key")
	}

	// The JSON document carries the same payload as the "# gh-aw-manifest:" connector_remediation field.
	encoded, err := json.Marshal(result.validationResult)
	require.NoError(t, err)
	var decoded struct {
		ConnectorRemediation []workflow.ConnectorRemediationMetadata `json:"connector_remediation"`
	}
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Len(t, decoded.ConnectorRemediation, 1)
	payload := decoded.ConnectorRemediation[0]
	require.Equal(t, "tracker", payload.Connector.Alias)
	require.Equal(t, "issue-created", payload.Trigger)
	require.Equal(t, "triage.md", payload.Workflow)
	require.Contains(t, payload.Remediation, "uppercase project key")
	require.NotContains(t, string(encoded), "lowercase-key", "configuration values are never recorded")
}
