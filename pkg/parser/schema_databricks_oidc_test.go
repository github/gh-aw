package parser

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSchemaDatabricksOIDCAndAuthScheme(t *testing.T) {
	for _, tt := range []struct {
		name, provider, scheme string
		valid                  bool
	}{
		{"anthropic bearer", "anthropic", "Bearer", true},
		{"openai token", "openai", "custom-token", true},
		{"invalid scheme", "anthropic", "not a scheme", false},
		{"invalid provider", "copilot", "Bearer", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			frontmatter := map[string]any{
				"on": "workflow_dispatch",
				"engine": map[string]any{"id": "claude", "auth": map[string]any{
					"type": "github-oidc", "provider": "databricks",
					"databricks-host": "https://workspace.example.com", "audience": "account-id",
				}},
				"sandbox": map[string]any{"agent": map[string]any{"targets": map[string]any{
					tt.provider: map[string]any{"auth-scheme": tt.scheme},
				}}},
			}
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "test.md")
			if tt.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
