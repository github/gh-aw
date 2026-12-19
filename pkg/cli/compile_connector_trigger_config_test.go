//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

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
        resources:
          /issue/id: issues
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
    resources:
      issues: [ISSUE-1]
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

	// The compile JSON document carries structured remediation diagnostics.
	encoded, err := formatValidationOutput([]ValidationResult{result.validationResult})
	require.NoError(t, err)
	var decoded []ValidationResult
	require.NoError(t, json.Unmarshal([]byte(encoded), &decoded))
	require.Len(t, decoded, 1)
	require.Len(t, decoded[0].ConnectorRemediation, 1)
	payload := decoded[0].ConnectorRemediation[0]
	require.Equal(t, "tracker", payload.Connector.Alias)
	require.Equal(t, "issue-created", payload.Trigger)
	require.Equal(t, "triage.md", payload.Workflow)
	require.Contains(t, payload.Remediation, "uppercase project key")
	require.NotContains(t, encoded, "lowercase-key", "configuration values are never recorded")
}

func TestCompileConnectorTriggerConfigStoresParsedConfigInManifest(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	enableWebhookTriggers(t, root)
	require.NoError(t, os.WriteFile(filepath.Join(root, "tracker.md"), []byte(connectorTriggerConfigShared), 0o600))
	path := filepath.Join(root, "triage.md")
	source := "---\non:\n  tracker-issue-created:\n    project: ENG\nimports:\n  - tracker.md\npermissions:\n  contents: read\nengine: copilot\n---\nTriage issues.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	result := compileWorkflowFile(context.Background(), workflow.NewCompiler(), path, compileWorkflowFileOptions{})
	require.True(t, result.success, "%+v", result.validationResult.Errors)

	lockContent, err := os.ReadFile(filepath.Join(root, "triage.lock.yml"))
	require.NoError(t, err)
	manifest, err := lockmanifest.Extract(string(lockContent))
	require.NoError(t, err)
	require.Equal(t, []lockmanifest.ConnectorConfig{{
		Alias: "tracker", Trigger: "issue-created", Config: map[string]any{"project": "ENG"},
	}}, manifest.ConnectorConfigs)

	manifestJSON, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NotContains(t, string(manifestJSON), "configSchema")
	require.NotContains(t, string(manifestJSON), "remediation")
	require.NotContains(t, string(manifestJSON), "connector_remediation")
}
