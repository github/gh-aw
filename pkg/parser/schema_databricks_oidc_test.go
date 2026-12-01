//go:build !integration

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
		{"shell substitution", "anthropic", "`id`", false},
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

func TestSchemaEngineAuthAudience(t *testing.T) {
	for _, tt := range []struct {
		name, provider, audience string
		valid                    bool
	}{
		{"databricks account ID", "databricks", "account-id", true},
		{"azure URI", "azure", "https://example.com/audience", true},
		{"azure URI with expression", "azure", "https://example.com/${{ vars.AUDIENCE }}", true},
		{"azure standalone expression", "azure", "${{ vars.AUDIENCE }}", false},
		{"azure invalid URI", "azure", "not a uri", false},
		{"default provider URI", "", "https://example.com/audience", true},
		{"default provider invalid URI", "", "not a uri", false},
		{"openai invalid URI", "openai", "not a uri", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			auth := map[string]any{"type": "github-oidc", "audience": tt.audience}
			if tt.provider != "" {
				auth["provider"] = tt.provider
			}
			frontmatter := map[string]any{
				"on":     "workflow_dispatch",
				"engine": map[string]any{"id": "claude", "auth": auth},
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
