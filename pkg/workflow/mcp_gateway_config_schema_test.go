//go:build !integration

package workflow

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

const mcpGatewayConfigSchemaPath = "../../docs/public/schemas/mcp-gateway-config.schema.json"

func compileMCPGatewayConfigSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaJSON, err := os.ReadFile(mcpGatewayConfigSchemaPath)
	require.NoError(t, err)
	schema, err := compileSchema(string(schemaJSON), "https://docs.github.com/gh-aw/schemas/mcp-gateway-config.schema.json")
	require.NoError(t, err)
	return schema
}

func TestMCPGatewayExpandedPayload(t *testing.T) {
	step := reviewBatchMCPGateway(t, "copilot", `tools:
  github: false
  bash: [echo]
  cli-proxy: true
mcp-servers:
  docs:
    type: http
    url: https://example.com/mcp
    headers:
      X-Ref: "${{ github.ref }}"
    allowed: [search]
    required: false
  local:
    container: example/mcp:v1
    entrypointArgs: ['--name=literal', '${{ github.run_id }}']
`)
	_, list, found := strings.Cut(step["run"].(string), "export GH_AW_MCP_CLI_SERVERS='")
	require.True(t, found)
	list, _, found = strings.Cut(list, "'")
	require.True(t, found)
	var mounted []string
	require.NoError(t, json.Unmarshal([]byte(list), &mounted))
	require.Contains(t, mounted, "docs")

	t.Setenv("MCP_GATEWAY_DOMAIN", "localhost")
	t.Setenv("MCP_GATEWAY_AGENT_ID", "test-agent")
	t.Setenv("MCP_GATEWAY_PAYLOAD_DIR", "/tmp/payloads")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://example.com/traces")
	t.Setenv("GITHUB_AW_OTEL_TRACE_ID", "0123456789abcdef0123456789abcdef")
	t.Setenv("GITHUB_AW_OTEL_PARENT_SPAN_ID", "0123456789abcdef")
	expanded := reviewBatchMCPJSON(t, step)
	payload := reviewBatchMCPResolve(t, expanded, step, map[string]string{
		"${{ github.ref }}":    "refs/heads/main",
		"${{ github.run_id }}": "123",
	})
	require.NoError(t, compileMCPGatewayConfigSchema(t).Validate(payload))
	gateway := requireObject(t, payload, "gateway")
	require.Equal(t, float64(8080), gateway["port"])
	require.Equal(t, "test-agent", gateway["agentId"])
	servers := requireObject(t, payload, "mcpServers")
	for _, name := range mounted {
		require.Contains(t, servers, name)
	}
	docs := requireObject(t, servers, "docs")
	require.Equal(t, "https://example.com/mcp", docs["url"])
	require.Equal(t, false, docs["required"])
	require.Equal(t, "refs/heads/main", requireObject(t, docs, "headers")["X-Ref"])
	local := requireObject(t, servers, "local")
	require.Equal(t, "example/mcp:v1", local["container"])
	require.Equal(t, []any{"--name=literal", "123"}, local["entrypointArgs"])
}

func TestMCPGatewayAzureAuthSchema(t *testing.T) {
	raw, err := os.ReadFile(mcpGatewayConfigSchemaPath)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	http := requireObject(t, requireObject(t, doc, "definitions"), "httpServerConfig")
	authSchema, err := json.Marshal(requireObject(t, requireObject(t, http, "properties"), "auth"))
	require.NoError(t, err)
	schema, err := compileSchema(string(authSchema), "auth.json")
	require.NoError(t, err)
	auth := map[string]any{
		"type": "github-oidc", "provider": "azure",
		"azureTenantId": "tenant", "azureClientId": "client",
		"azureScope": "https://ai.gateway.azure.com/.default", "azureCloud": "public",
	}
	require.NoError(t, schema.Validate(auth))
	delete(auth, "azureClientId")
	require.Error(t, schema.Validate(auth))
	require.NoError(t, schema.Validate(map[string]any{"type": "github-oidc"}))
}

func TestMCPGatewayConfigSchemaContainerImages(t *testing.T) {
	digest := strings.Repeat("aB012345", 8)
	tests := []struct {
		name      string
		container string
		wantErr   bool
	}{
		{name: "untagged", container: "ghcr.io/github/github-mcp-server"},
		{name: "tagged", container: "ghcr.io/github/github-mcp-server:v1.0.0"},
		{name: "tagged digest", container: "ghcr.io/github/github-mcp-server:v1.0.0@sha256:" + digest},
		{name: "digest only", container: "ghcr.io/github/github-mcp-server@sha256:" + digest},
		{name: "short digest", container: "ghcr.io/github/github-mcp-server@sha256:abc123", wantErr: true},
		{name: "tagged short digest", container: "ghcr.io/github/github-mcp-server:v1.0.0@sha256:abc123", wantErr: true},
		{name: "long digest", container: "ghcr.io/github/github-mcp-server@sha256:" + digest + "a", wantErr: true},
		{name: "non-hex digest", container: "ghcr.io/github/github-mcp-server@sha256:" + strings.Repeat("g", 64), wantErr: true},
		{name: "unsupported algorithm", container: "ghcr.io/github/github-mcp-server@sha512:" + digest, wantErr: true},
		{name: "trailing characters", container: "ghcr.io/github/github-mcp-server@sha256:" + digest + ";echo", wantErr: true},
		{name: "missing image", container: "@sha256:" + digest, wantErr: true},
		{name: "empty image", container: "", wantErr: true},
	}

	schemaJSON, err := os.ReadFile(mcpGatewayConfigSchemaPath)
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(schemaJSON, &document); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}
	definitions := requireObject(t, document, "definitions")
	stdio := requireObject(t, definitions, "stdioServerConfig")
	properties := requireObject(t, stdio, "properties")
	containerJSON, err := json.Marshal(requireObject(t, properties, "container"))
	if err != nil {
		t.Fatalf("failed to marshal container schema: %v", err)
	}
	containerSchema, err := compileSchema(string(containerJSON), "container.json")
	if err != nil {
		t.Fatalf("failed to compile container schema: %v", err)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := containerSchema.Validate(tc.container); (err != nil) != tc.wantErr {
				t.Fatalf("container validation error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}

	schema := compileMCPGatewayConfigSchema(t)
	for _, tc := range tests {
		t.Run("config/"+tc.name, func(t *testing.T) {
			config := map[string]any{
				"mcpServers": map[string]any{
					"test": map[string]any{"container": tc.container},
				},
				"gateway": map[string]any{
					"port": 8080, "domain": "localhost", "agentId": "test-agent",
				},
			}
			if err := schema.Validate(config); (err != nil) != tc.wantErr {
				t.Fatalf("config validation error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestMCPGatewayConfigSchemaAcceptsHTTPOTLPEndpoint(t *testing.T) {
	pattern := mcpGatewayOTLPEndpointPattern(t, mcpGatewayConfigSchemaPath)
	matched, err := regexp.MatchString(pattern, "http://127.0.0.1:4318/v1/traces")
	if err != nil {
		t.Fatalf("invalid endpoint pattern: %v", err)
	}
	if !matched {
		t.Fatal("expected endpoint pattern to accept HTTP OTLP endpoint")
	}
	matched, err = regexp.MatchString(pattern, "ftp://127.0.0.1:4318/v1/traces")
	if err != nil {
		t.Fatalf("invalid endpoint pattern: %v", err)
	}
	if matched {
		t.Fatal("expected endpoint pattern to reject non-HTTP(S) OTLP endpoint")
	}

	schema := compileMCPGatewayConfigSchema(t)

	config := map[string]any{
		"mcpServers": map[string]any{},
		"gateway": map[string]any{
			"port":    8080,
			"domain":  "localhost",
			"agentId": "test-agent",
			"opentelemetry": map[string]any{
				"endpoint": "http://127.0.0.1:4318/v1/traces",
			},
		},
	}
	if err := schema.Validate(config); err != nil {
		t.Fatalf("expected HTTP OTLP endpoint to validate: %v", err)
	}

	config["gateway"].(map[string]any)["opentelemetry"].(map[string]any)["endpoint"] = "ftp://127.0.0.1:4318/v1/traces"
	if err := schema.Validate(config); err == nil {
		t.Fatal("expected non-HTTP(S) OTLP endpoint to fail validation")
	}
}

func TestMCPGatewayConfigSchemaAgentIdentifiers(t *testing.T) {
	baseConfig := func() map[string]any {
		return map[string]any{
			"mcpServers": map[string]any{},
			"gateway": map[string]any{
				"port":   8080,
				"domain": "localhost",
			},
		}
	}

	tests := []struct {
		name    string
		gateway map[string]any
		wantErr bool
	}{
		{
			name:    "valid single agentId",
			gateway: map[string]any{"agentId": "primary-agent"},
			wantErr: false,
		},
		{
			name:    "valid single-entry agentIds",
			gateway: map[string]any{"agentIds": []any{"primary-agent"}},
			wantErr: false,
		},
		{
			name:    "valid multi-entry agentIds",
			gateway: map[string]any{"agentIds": []any{"primary-agent", "enclave-agent"}},
			wantErr: false,
		},
		{
			name:    "empty agentIds array",
			gateway: map[string]any{"agentIds": []any{}},
			wantErr: true,
		},
		{
			name:    "empty string entry in agentIds",
			gateway: map[string]any{"agentIds": []any{""}},
			wantErr: true,
		},
		{
			name:    "empty agentId string",
			gateway: map[string]any{"agentId": ""},
			wantErr: true,
		},
		{
			name:    "both agentId and agentIds",
			gateway: map[string]any{"agentId": "primary-agent", "agentIds": []any{"enclave-agent"}},
			wantErr: true,
		},
		{
			name:    "neither agentId nor agentIds",
			gateway: map[string]any{},
			wantErr: true,
		},
		{
			name:    "removed apiKey field",
			gateway: map[string]any{"apiKey": "gateway-secret-token"},
			wantErr: true,
		},
	}

	schema := compileMCPGatewayConfigSchema(t)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config := baseConfig()
			gateway := config["gateway"].(map[string]any)
			maps.Copy(gateway, tc.gateway)

			err := schema.Validate(config)
			if tc.wantErr && err == nil {
				t.Fatalf("expected validation error for gateway config %+v, got none", tc.gateway)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected gateway config %+v to validate, got error: %v", tc.gateway, err)
			}
		})
	}
}

func TestMCPGatewayConfigSchemaServerTypes(t *testing.T) {
	schema := compileMCPGatewayConfigSchema(t)
	const gateway = `"gateway":{"port":8080,"domain":"localhost","agentId":"a"}`
	for _, test := range []struct {
		name, config string
		valid        bool
	}{
		{"stdio optional at startup", `{"mcpServers":{"s":{"type":"stdio","container":"ghcr.io/x/y","required":false}},` + gateway + `}`, true},
		{"http optional at startup", `{"mcpServers":{"s":{"type":"http","url":"https://example.com/mcp","required":false}},` + gateway + `}`, true},
		{"required must be boolean", `{"mcpServers":{"s":{"container":"ghcr.io/x/y","required":"no"}},` + gateway + `}`, false},
		{"stdio without container", `{"mcpServers":{"s":{"type":"stdio"}},` + gateway + `}`, false},
		{"http without url", `{"mcpServers":{"s":{"type":"http"}},` + gateway + `}`, false},
		{"registered custom type", `{"mcpServers":{"s":{"type":"safeinputs","tools":{}}},` + gateway + `,"customSchemas":{"safeinputs":"https://docs.github.com/gh-aw/schemas/mcp-scripts-config.schema.json"}}`, true},
		{"custom type without validation", `{"mcpServers":{},` + gateway + `,"customSchemas":{"safeinputs":""}}`, true},
		{"custom names may extend reserved names", `{"mcpServers":{},` + gateway + `,"customSchemas":{"stdio-x":"https://example.com/s.json","httpx":""}}`, true},
		{"stdio is reserved", `{"mcpServers":{},` + gateway + `,"customSchemas":{"stdio":"https://example.com/s.json"}}`, false},
		{"http is reserved", `{"mcpServers":{},` + gateway + `,"customSchemas":{"http":"https://example.com/s.json"}}`, false},
		{"custom name must be lowercase", `{"mcpServers":{},` + gateway + `,"customSchemas":{"Safe":"https://example.com/s.json"}}`, false},
		{"custom schema must be HTTPS", `{"mcpServers":{},` + gateway + `,"customSchemas":{"safeinputs":"http://example.com/s.json"}}`, false},
		{"custom server type must be lowercase", `{"mcpServers":{"s":{"type":"Safe"}},` + gateway + `}`, false},
		{"removed delegationControllers", `{"mcpServers":{},"gateway":{"port":8080,"domain":"localhost","agentId":"a","delegationControllers":{}}}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var config any
			require.NoError(t, json.Unmarshal([]byte(test.config), &config))
			err := schema.Validate(config)
			if test.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func mcpGatewayOTLPEndpointPattern(t *testing.T, schemaPath string) string {
	t.Helper()

	schemaJSON, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}

	var schema map[string]any
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}

	definitions := requireObject(t, schema, "definitions")
	otlpConfig := requireObject(t, definitions, "opentelemetryConfig")
	properties := requireObject(t, otlpConfig, "properties")
	endpoint := requireObject(t, properties, "endpoint")
	pattern, ok := endpoint["pattern"].(string)
	if !ok {
		t.Fatalf("expected endpoint pattern to be a string")
	}
	return pattern
}

func requireObject(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()

	value, ok := object[key]
	if !ok {
		t.Fatalf("missing %q in schema", key)
	}
	nested, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected %q to be an object", key)
	}
	return nested
}
