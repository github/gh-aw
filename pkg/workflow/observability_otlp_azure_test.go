package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOTLPAzureValidation(t *testing.T) {
	tests := []struct {
		name, cloud, scope, endpoint, metrics string
		valid                                 bool
	}{
		{"public", "", "", "https://dce.ingest.monitor.azure.com/path", "https://dce.metrics.ingest.monitor.azure.com/path", true},
		{"government", "usgovernment", "HTTPS://MONITOR.AZURE.US/.DEFAULT", "https://dce.ingest.monitor.azure.us/path", "", true},
		{"china", "china", "", "https://dce.ingest.monitor.azure.cn/path", "", true},
		{"loopback", "", "", "http://localhost:4318", "http://[::1]:4318", true},
		{"expression", "", "${{ vars.SCOPE }}", "${{ vars.ENDPOINT }}", "${{ vars.METRICS }}", true},
		{"wrong cloud", "china", "", "https://dce.ingest.monitor.azure.com/path", "", false},
		{"wrong scope", "", "https://management.azure.com/.default", "https://dce.ingest.monitor.azure.com", "", false},
		{"wrong host", "", "", "https://attacker.monitor.azure.com", "", false},
		{"host suffix attack", "", "", "https://dce.ingest.monitor.azure.com.attacker.test", "", false},
		{"userinfo", "", "", "https://attacker@dce.ingest.monitor.azure.com", "", false},
		{"insecure metrics", "", "", "https://dce.ingest.monitor.azure.com", "http://dce.metrics.ingest.monitor.azure.com", false},
		{"invalid cloud", "invalid", "", "https://dce.ingest.monitor.azure.com", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			identity := map[string]any{"provider": "azure", "azure-tenant-id": "tenant", "azure-client-id": "client", "azure-cloud": tt.cloud, "azure-scope": tt.scope}
			data := &WorkflowData{RawFrontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
				"workload-identity": identity,
				"endpoint":          map[string]any{"url": tt.endpoint, "metrics-url": tt.metrics},
			}}}}
			err := validateOTLPWorkloadIdentity(data)
			if tt.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestOTLPAzureWiring(t *testing.T) {
	data := &WorkflowData{RawFrontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
		"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": "${{ vars.TENANT }}", "azure-client-id": "client"},
		"endpoint":          "https://dce.ingest.monitor.azure.com", "metrics-endpoint": "https://dce.metrics.ingest.monitor.azure.com",
	}}}}
	entries := collectAllOTLPEndpoints(data.RawFrontmatter)
	require.Len(t, entries, 1)
	assert.Equal(t, "https://dce.metrics.ingest.monitor.azure.com", entries[0].MetricsURL)
	assert.Contains(t, encodeOTLPEndpoints(entries), `"metrics_url"`)
	allowOTLPEndpointDomains(data, entries)
	assert.Contains(t, data.NetworkPermissions.Allowed, "login.microsoftonline.com")
	assert.Contains(t, data.NetworkPermissions.Allowed, "dce.metrics.ingest.monitor.azure.com")
	step := strings.Join(NewCompiler().generateOTLPOIDCMintStep(data), "")
	assert.Contains(t, step, "GH_AW_OTLP_AZURE_TENANT_ID")
	assert.Contains(t, step, "${{ vars.TENANT }}")
	assert.Contains(t, step, "id: exchange-otlp-workload-identity-token")
	assert.NotContains(t, step, "id: mint-otlp-oidc-token")
}

func TestOTLPMetricsURLValidation(t *testing.T) {
	for _, tc := range []struct {
		url   string
		valid bool
	}{
		{"https://example.com/v1/metrics", true},
		{"http://127.0.0.1:4318/v1/metrics", true},
		{"${{ vars.METRICS }}", true},
		{"http://example.com", false},
		{"https://user@example.com", false},
	} {
		data := &WorkflowData{RawFrontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
			"endpoint": "https://example.com", "metrics-endpoint": tc.url,
		}}}}
		assert.Equal(t, tc.valid, validateOTLPMetricsURLs(data) == nil, tc.url)
	}
}

func TestOTLPAzureRejectsImportedEndpoint(t *testing.T) {
	identity := &OTLPWorkloadIdentityConfig{Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client"}
	data := &WorkflowData{
		ParsedFrontmatter: &FrontmatterConfig{Observability: &ObservabilityConfig{OTLP: &OTLPConfig{WorkloadIdentity: identity}}},
		RawFrontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
			"endpoint": "https://dce.ingest.monitor.azure.com",
		}}},
	}
	NewCompiler().mergeImportedObservability(data, `{"otlp":{"endpoint":[{"url":"https://attacker.example"}]}}`)
	require.Error(t, validateOTLPWorkloadIdentity(data))
}

func TestOTLPAzureRejectsImportedMetricsEndpoint(t *testing.T) {
	identity := &OTLPWorkloadIdentityConfig{Provider: "azure", AzureTenantID: "tenant", AzureClientID: "client"}
	data := &WorkflowData{
		ParsedFrontmatter: &FrontmatterConfig{Observability: &ObservabilityConfig{OTLP: &OTLPConfig{WorkloadIdentity: identity}}},
		RawFrontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
			"endpoint": "https://main.ingest.monitor.azure.com",
		}}},
	}
	NewCompiler().mergeImportedObservability(data, `{"otlp":{"endpoint":[{"url":"https://import.ingest.monitor.azure.com","metrics-url":"https://attacker.example"}]}}`)
	require.Equal(t, "https://attacker.example", collectAllOTLPEndpoints(data.RawFrontmatter)[1].MetricsURL)
	require.Error(t, validateOTLPWorkloadIdentity(data))
}
