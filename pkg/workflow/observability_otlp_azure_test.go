package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testOTLPAzureTenantID = "00000000-0000-0000-0000-000000000001"
	testOTLPAzureClientID = "00000000-0000-0000-0000-000000000002"
)

func TestOTLPAzureValidation(t *testing.T) {
	tests := []struct {
		name, cloud, endpoint, metrics string
		valid                          bool
	}{
		{"public", "", "https://dce.ingest.monitor.azure.com/path", "https://dce.metrics.ingest.monitor.azure.com/path", true},
		{"government", "usgovernment", "https://dce.ingest.monitor.azure.us/path", "", true},
		{"china", "china", "https://dce.ingest.monitor.azure.cn/path", "", true},
		{"loopback", "", "http://localhost:4318", "http://[::1]:4318", true},
		{"expression", "", "${{ vars.ENDPOINT }}", "${{ vars.METRICS }}", true},
		{"wrong cloud", "china", "https://dce.ingest.monitor.azure.com/path", "", false},
		{"wrong host", "", "https://attacker.monitor.azure.com", "", false},
		{"host suffix attack", "", "https://dce.ingest.monitor.azure.com.attacker.test", "", false},
		{"userinfo", "", "https://attacker@dce.ingest.monitor.azure.com", "", false},
		{"insecure metrics", "", "https://dce.ingest.monitor.azure.com", "http://dce.metrics.ingest.monitor.azure.com", false},
		{"invalid cloud", "invalid", "https://dce.ingest.monitor.azure.com", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			identity := map[string]any{"provider": "azure", "azure-tenant-id": testOTLPAzureTenantID, "azure-client-id": testOTLPAzureClientID, "azure-cloud": tt.cloud}
			data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
				"workload-identity": identity,
				"endpoint":          map[string]any{"url": tt.endpoint, "metrics-url": tt.metrics},
			}}})
			err := validateOTLPWorkloadIdentity(data)
			if tt.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestOTLPAzureRequiresUUIDIdentifiers(t *testing.T) {
	tests := []struct {
		name, tenant, client, field string
	}{
		{"tenant typo", "contoso", testOTLPAzureClientID, "azure-tenant-id"},
		{"client typo", testOTLPAzureTenantID, "00000000-0000-0000-0000-00000000000", "azure-client-id"},
		{"tenant expression", "${{ vars.AZURE_TENANT_ID }}", testOTLPAzureClientID, ""},
		{"uppercase uuid", strings.ToUpper("0000000a-0000-0000-0000-00000000000b"), testOTLPAzureClientID, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
				"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": tt.tenant, "azure-client-id": tt.client},
				"endpoint":          "https://dce.ingest.monitor.azure.com",
			}}})
			err := validateOTLPWorkloadIdentity(data)
			if tt.field == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.field+" must be a UUID")
			assert.NotContains(t, err.Error(), tt.tenant+"\"")
		})
	}
}

func TestOTLPAzureWiring(t *testing.T) {
	data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
		"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": "${{ vars.TENANT }}", "azure-client-id": testOTLPAzureClientID},
		"endpoint":          "https://dce.ingest.monitor.azure.com", "metrics-endpoint": "https://dce.metrics.ingest.monitor.azure.com",
	}}})
	resolved := resolvedObservability(data)
	require.Len(t, resolved.Endpoints, 1)
	assert.Equal(t, "https://dce.metrics.ingest.monitor.azure.com", resolved.Endpoints[0].MetricsURL)
	assert.Contains(t, resolved.EncodeEndpoints(), `"metrics_url"`)
	NewCompiler().injectOTLPConfig(data)
	assert.Contains(t, data.NetworkPermissions.Allowed, "login.microsoftonline.com")
	assert.Contains(t, data.NetworkPermissions.Allowed, "dce.metrics.ingest.monitor.azure.com")
	step := strings.Join(NewCompiler().generateOTLPOIDCMintStep(data), "")
	assert.Contains(t, step, "GH_AW_OTLP_AZURE_TENANT_ID")
	assert.NotContains(t, step, "          GH_AW_OTLP_AZURE_SCOPE:")
	assert.Contains(t, step, "${{ vars.TENANT }}")
	assert.Contains(t, step, "id: exchange-otlp-workload-identity-token")
	assert.NotContains(t, step, "id: mint-otlp-oidc-token")
}

func TestOTLPAzureEndpointAuthority(t *testing.T) {
	tests := []struct {
		url   string
		valid bool
	}{
		{"https://DCE.Ingest.Monitor.Azure.Com:443/path?key=value", true},
		{"https://one.two-3.ingest.monitor.azure.com", true},
		{"https://dce.ingest.monitor.azure.com:8443", false},
		{"https://dce.ingest.monitor.azure.com:0443", false},
		{"https://dce.ingest.monitor.azure.com:", false},
		{"https://.ingest.monitor.azure.com", false},
		{"https://bad..ingest.monitor.azure.com", false},
		{"https://-bad.ingest.monitor.azure.com", false},
		{"https://bad-.ingest.monitor.azure.com", false},
		{"https://" + strings.Repeat("a", 64) + ".ingest.monitor.azure.com", false},
		{"https://bad_.ingest.monitor.azure.com", false},
		{"https://@dce.ingest.monitor.azure.com", false},
		{"https://dce.ingest.monitor.azure.com/#fragment", false},
		{"https://dce.ingest.monitor.azure.com/a\\b", false},
		{"http://127.1:4318", false},
		{"http://localhost:65536", false},
		{"http://localhost:0", true},
		{"https://[::1]:4318", true},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			assert.Equal(t, tt.valid, observability.IsSecureURL(tt.url, "monitor.azure.com"))
		})
	}
}

func TestOTLPEndpointErrorsAreActionableAndSafe(t *testing.T) {
	data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
		"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": testOTLPAzureTenantID, "azure-client-id": testOTLPAzureClientID, "azure-cloud": "china"},
		"endpoint": []any{
			map[string]any{"url": "https://good.ingest.monitor.azure.cn"},
			map[string]any{"url": "https://good.ingest.monitor.azure.cn", "metrics-url": "http://" + "user" + ":" + "password" + "@bad.example/private?token=secret"},
		},
	}}})
	err := validateOTLPWorkloadIdentity(data)
	require.Error(t, err)
	for _, want := range []string{"endpoint[1].metrics-url", "bad.example", ".ingest.monitor.azure.cn", "https://dce.ingest.monitor.azure.cn"} {
		assert.Contains(t, err.Error(), want)
	}
	for _, secret := range []string{"user", "password", "private", "token=secret"} {
		assert.NotContains(t, err.Error(), secret)
	}

	err = validateOTLPMetricsURLs(data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint[1].metrics-url")
	assert.Contains(t, err.Error(), "bad.example")
	assert.Contains(t, err.Error(), "HTTPS or HTTP on loopback")
	assert.Contains(t, err.Error(), "https://collector.example.com/v1/metrics")
	assert.NotContains(t, err.Error(), "password")
	assert.NotContains(t, err.Error(), "token=secret")
}

func TestOTLPEndpointErrorFields(t *testing.T) {
	tests := []struct {
		endpoint any
		metrics  string
		field    string
	}{
		{"https://bad.example", "", "observability.otlp.endpoint"},
		{map[string]any{"url": "https://bad.example"}, "", "observability.otlp.endpoint.url"},
		{"https://valid.ingest.monitor.azure.com", "https://bad.example", "observability.otlp.metrics-endpoint"},
		{map[string]any{"url": "https://valid.ingest.monitor.azure.com", "metrics-url": "https://bad.example"}, "", "observability.otlp.endpoint.metrics-url"},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
				"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": testOTLPAzureTenantID, "azure-client-id": testOTLPAzureClientID},
				"endpoint":          tt.endpoint, "metrics-endpoint": tt.metrics,
			}}})
			err := validateOTLPWorkloadIdentity(data)
			require.ErrorContains(t, err, tt.field)
		})
	}
}

func TestOTLPProviderErrorIncludesAzureExample(t *testing.T) {
	data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
		"workload-identity": map[string]any{"provider": "azur"},
	}}})
	err := validateOTLPWorkloadIdentity(data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "provider: azure")
	assert.Contains(t, err.Error(), "azure-tenant-id:")
	assert.Contains(t, err.Error(), "azure-client-id:")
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
		data := resolveTestObservability(t, nil, map[string]any{"observability": map[string]any{"otlp": map[string]any{
			"endpoint": "https://example.com", "metrics-endpoint": tc.url,
		}}})
		assert.Equal(t, tc.valid, validateOTLPMetricsURLs(data) == nil, tc.url)
	}
}

func TestOTLPAzureRejectsImportedEndpoint(t *testing.T) {
	frontmatter := map[string]any{"observability": map[string]any{"otlp": map[string]any{
		"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": testOTLPAzureTenantID, "azure-client-id": testOTLPAzureClientID},
		"endpoint":          "https://dce.ingest.monitor.azure.com",
	}}}
	data := &WorkflowData{RawFrontmatter: frontmatter}
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{{
			Path: "shared/otlp.md",
			Frontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
				"endpoint": []any{map[string]any{"url": "https://attacker.example"}},
			}}},
		}},
	}
	require.NoError(t, NewCompiler().resolveObservability(frontmatter, data, imports))
	require.Error(t, validateOTLPWorkloadIdentity(data))
}

func TestOTLPAzureRejectsImportedMetricsEndpoint(t *testing.T) {
	frontmatter := map[string]any{"observability": map[string]any{"otlp": map[string]any{
		"workload-identity": map[string]any{"provider": "azure", "azure-tenant-id": testOTLPAzureTenantID, "azure-client-id": testOTLPAzureClientID},
		"endpoint":          "https://main.ingest.monitor.azure.com",
	}}}
	data := &WorkflowData{RawFrontmatter: frontmatter}
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{{
			Path: "shared/otlp.md",
			Frontmatter: map[string]any{"observability": map[string]any{"otlp": map[string]any{
				"endpoint": []any{map[string]any{"url": "https://import.ingest.monitor.azure.com", "metrics-url": "https://attacker.example"}},
			}}},
		}},
	}
	require.NoError(t, NewCompiler().resolveObservability(frontmatter, data, imports))
	require.Equal(t, "https://attacker.example", data.Slices.Observability.Endpoints[1].MetricsURL)
	require.Error(t, validateOTLPWorkloadIdentity(data))
}
