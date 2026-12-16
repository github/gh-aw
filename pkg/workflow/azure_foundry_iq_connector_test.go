//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const foundryIQQuestion = "What deployment rollback checks are documented?"
const foundryIQEndpoint = "https://example-search.search.windows.net/knowledgebases/operations-kb/mcp?api-version=2026-11-01-preview"

func foundryIQPlan(t *testing.T) *connectors.Plan {
	t.Helper()
	compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, nil)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.Nil(t, data.Connectors.Resolved["azure-foundry-iq"].SafeOutputs)
	return data.Connectors.Resolved["azure-foundry-iq"].Agent
}

func TestAzureFoundryIQDocumentationConsumer(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/connectors/azure-foundry-iq.md")
	require.NoError(t, err)
	comment := commentedConnectorDocumentation(t, string(source))
	var documentation struct {
		ID       string `xml:"id,attr"`
		Consumer struct {
			Frontmatter string `xml:"frontmatter"`
			Body        string `xml:"body"`
		} `xml:"consumer"`
	}
	require.NoError(t, xml.Unmarshal([]byte(comment), &documentation))
	require.Equal(t, "azure-foundry-iq", documentation.ID)
	golden, err := os.ReadFile("../cli/workflows/azure-foundry-iq-golden.md")
	require.NoError(t, err)
	embedded := "---\n" + strings.TrimSpace(documentation.Consumer.Frontmatter) + "\n---\n\n" + strings.TrimSpace(documentation.Consumer.Body) + "\n"
	require.Equal(t, string(golden), embedded, "the extracted XML consumer must be the golden compiled in local and pinned import tests")
	body, err := parser.ExtractMarkdownContent(parser.RemoveConnectorDocumentation(string(source)))
	require.NoError(t, err)
	require.Empty(t, strings.TrimSpace(body))
}

func TestAzureFoundryIQGrantLength(t *testing.T) {
	for _, test := range []struct {
		length int
		valid  bool
	}{{150, true}, {151, false}} {
		t.Run(strings.Repeat("x", test.length), func(t *testing.T) {
			compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, func(consumer, _ map[string]any) {
				imports := consumer["imports"].([]any)
				imports[0].(map[string]any)["with"].(map[string]any)["queries"] = []any{strings.Repeat("é", test.length)}
			})
			_, err := compiler.ParseWorkflowFile(path)
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "at most 150 Unicode characters")
			}
		})
	}
}

func TestAzureFoundryIQFederatedSelection(t *testing.T) {
	compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, func(consumer, _ map[string]any) {
		consumer["tools"].(map[string]any)["azure-foundry-iq"] = map[string]any{"knowledge-base-federated": []any{"knowledge_base_retrieve"}}
	})
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	config := data.Connectors.Resolved["azure-foundry-iq"]
	require.Equal(t, []string{"knowledge-base-federated__knowledge_base_retrieve"}, config.Agent.ToolNames())
	require.NotContains(t, config.Agent.Secrets(), "FOUNDRY_IQ_SEARCH_ACCESS_TOKEN", "federation must not provision the stored-token reader")
	env, err := connectorEnv(config.Agent, config)
	require.NoError(t, err)
	require.Contains(t, env, connectorAzureSocketPrefix+connectorAppSecret(config.Alias, "federated-reader"))
	output, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, output, "id-token: write")
	require.Contains(t, output, "https://search.azure.com/.default")
	require.Contains(t, output, "name: Start connector Azure OIDC broker azure-foundry-iq/federated-reader")
	require.Contains(t, output, `GH_AW_AZURE_SCOPE: "https://search.azure.com/.default"`)
	require.Contains(t, output, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_URL")
	require.Contains(t, output, "--exclude-env ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	require.NotContains(t, output, "FOUNDRY_IQ_SEARCH_ACCESS_TOKEN")
}

func TestAzureFoundryIQRejectsBothServers(t *testing.T) {
	compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, func(consumer, _ map[string]any) {
		consumer["tools"].(map[string]any)["azure-foundry-iq"] = map[string]any{
			"knowledge-base":           []any{"knowledge_base_retrieve"},
			"knowledge-base-federated": []any{"knowledge_base_retrieve"},
		}
	})
	_, err := compiler.ParseWorkflowFile(path)
	require.ErrorContains(t, err, "select either knowledge-base or knowledge-base-federated, not both")
}

func TestAzureFoundryIQRenameAliasSelection(t *testing.T) {
	for _, test := range []struct {
		name    string
		servers []string
	}{
		{"stored token", []string{"knowledge-base"}},
		{"federated", []string{"knowledge-base-federated"}},
		{"both", []string{"knowledge-base", "knowledge-base-federated"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, func(consumer, _ map[string]any) {
				tools := consumer["tools"].(map[string]any)
				delete(tools, "azure-foundry-iq")
				servers := map[string]any{}
				for _, server := range test.servers {
					servers[server] = []any{"knowledge_base_retrieve"}
				}
				tools["renamed-foundry"] = servers
			})
			declarationPath := filepath.Join(filepath.Dir(path), "connectors", "azure-foundry-iq.md")
			declaration, err := os.ReadFile(declarationPath)
			require.NoError(t, err)
			require.Contains(t, string(declaration), "\n  azure-foundry-iq:\n")
			renamed := strings.Replace(string(declaration), "\n  azure-foundry-iq:\n", "\n  renamed-foundry:\n", 1)
			require.NoError(t, os.WriteFile(declarationPath, []byte(renamed), 0600))

			data, err := compiler.ParseWorkflowFile(path)
			if len(test.servers) == 2 {
				require.ErrorContains(t, err, "select either knowledge-base or knowledge-base-federated, not both")
				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{test.servers[0] + "__knowledge_base_retrieve"}, data.Connectors.Resolved["renamed-foundry"].Agent.ToolNames())
		})
	}
}

func TestAzureFoundryIQStoredTokenCompatibility(t *testing.T) {
	compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, nil)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	config := data.Connectors.Resolved["azure-foundry-iq"]
	require.Equal(t, []string{"knowledge-base__knowledge_base_retrieve"}, config.Agent.ToolNames())
	require.Equal(t, []string{"FOUNDRY_IQ_SEARCH_ACCESS_TOKEN"}, config.Agent.Secrets())
	require.Equal(t, []string{"https://example-search.search.windows.net"}, config.Agent.Origins())
	output, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	require.NotContains(t, output, "Start connector Azure OIDC broker azure-foundry-iq/")
}

func TestAzureFoundryIQInvalidCallsBeforeCredentials(t *testing.T) {
	plan := foundryIQPlan(t)
	runtime := connectors.Runtime{
		Phase: "agent", AllowedOrigins: plan.Origins(),
		ResolveSecret: func(context.Context, string, string) (string, error) {
			t.Fatal("invalid arguments must not resolve credentials")
			return "", errors.New("forbidden")
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("invalid arguments must not make HTTP requests")
			return nil, errors.New("forbidden")
		})},
	}
	for _, args := range []map[string]any{
		{}, {"queries": []any{foundryIQQuestion}}, {"query_variants": nil}, {"query_variants": foundryIQQuestion}, {"query_variants": []any{}},
		{"query_variants": []any{foundryIQQuestion, foundryIQQuestion}},
		{"query_variants": []any{1}}, {"query_variants": []any{[]any{foundryIQQuestion}}},
		{"query_variants": []any{"An unapproved question"}},
		{"query_variants": []any{strings.Repeat("x", 151)}},
		{"query_variants": []any{foundryIQQuestion}, "knowledgeBase": "other-kb"},
	} {
		_, err := plan.CallMCP(t.Context(), runtime, "knowledge-base", "knowledge_base_retrieve", args)
		require.Error(t, err)
	}
	for _, tool := range []string{"*", "retrieve", "create_knowledge_base", "custom-retrieve"} {
		_, err := plan.CallMCP(t.Context(), runtime, "knowledge-base", tool, map[string]any{"query_variants": []string{foundryIQQuestion}})
		require.Error(t, err)
	}
	runtime.AllowedOrigins = []string{"https://other.search.windows.net"}
	_, err := plan.CallMCP(t.Context(), runtime, "knowledge-base", "knowledge_base_retrieve", map[string]any{"query_variants": []string{foundryIQQuestion}})
	require.Error(t, err, "importing an endpoint is not network approval")
}

func TestAzureFoundryIQHostedMCP(t *testing.T) {
	plan := foundryIQPlan(t)
	for _, test := range []struct {
		name        string
		size        int
		status      int
		toolError   bool
		wantSuccess bool
		wantError   string
	}{
		{"grounding", 100, 200, false, true, ""},
		{"oversize", 262145, 200, false, false, ""},
		{"tool-error", 100, 200, true, false, `argument "query_variants" is required and must be a JSON array`},
		{"private-tool-error", 100, 200, true, false, "upstream tool error; provider details withheld"},
		{"interactive", 100, 200, false, false, "requires unsupported interactive input"},
		{"interactive-state", 100, 200, false, false, "requires unsupported interactive input"},
		{"interactive-load-shedding", 100, 200, false, false, "requires unsupported interactive input"},
		{"authorization-denial", 100, 403, false, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls, failures atomic.Int32
			upstream := mcp.NewServer(&mcp.Implementation{Name: "azure-foundry-iq-offline", Version: "1"}, nil)
			upstream.AddTool(&mcp.Tool{Name: "knowledge_base_retrieve", InputSchema: map[string]any{
				"type": "object", "properties": map[string]any{"query_variants": map[string]any{"type": "array", "items": map[string]any{"type": "string", "maxLength": 150}, "minItems": 1, "maxItems": 1}}, "required": []string{"query_variants"}, "additionalProperties": false,
			}}, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				calls.Add(1)
				var args map[string]any
				if err := json.Unmarshal(request.Params.Arguments, &args); err != nil {
					return nil, err
				}
				assert.Equal(t, map[string]any{"query_variants": []any{foundryIQQuestion}}, args)
				if test.name == "interactive" {
					return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{
						"confirm": &mcp.ElicitParams{Message: "Continue?"},
					}}, nil
				}
				if test.name == "interactive-state" {
					return &mcp.CallToolResult{RequestState: "fixture-state"}, nil
				}
				if test.name == "interactive-load-shedding" {
					return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{}}, nil
				}
				text := strings.Repeat("x", test.size)
				if test.name == "tool-error" {
					text = "private fixture diagnostic: The 'arguments.query_variants' field for the tool call is required and must be a JSON array."
				} else if test.toolError {
					text = "private fixture diagnostic"
				}
				return &mcp.CallToolResult{IsError: test.toolError, Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
			})
			handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstream }, &mcp.StreamableHTTPOptions{Stateless: true})
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/knowledgebases/operations-kb/mcp", r.URL.Path)
				assert.Equal(t, "api-version=2026-11-01-preview", r.URL.RawQuery)
				assert.Equal(t, "Bearer fixture-search-token", r.Header.Get("Authorization"))
				if test.status != 200 {
					var message struct{ Method string }
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&message))
					assert.Contains(t, []string{"server/discover", "initialize"}, message.Method)
					if message.Method == "initialize" {
						failures.Add(1)
					}
					w.WriteHeader(test.status)
					return
				}
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			destination, err := url.Parse(server.URL)
			require.NoError(t, err)
			client := server.Client()
			transport := client.Transport
			client.Transport = connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
				assert.Equal(t, foundryIQEndpoint, request.URL.String())
				local := request.Clone(request.Context())
				local.URL.Scheme, local.URL.Host = destination.Scheme, destination.Host
				local.Host = destination.Host
				return transport.RoundTrip(local)
			})
			runtime := connectors.Runtime{
				Phase: "agent", AllowedOrigins: plan.Origins(), Client: client,
				ResolveSecret: func(_ context.Context, phase, name string) (string, error) {
					assert.Equal(t, "agent", phase)
					assert.Equal(t, "FOUNDRY_IQ_SEARCH_ACCESS_TOKEN", name)
					return "fixture-search-token", nil
				},
			}
			result, err := plan.CallMCP(t.Context(), runtime, "knowledge-base", "knowledge_base_retrieve", map[string]any{"query_variants": []string{foundryIQQuestion}})
			if test.wantSuccess {
				require.NoError(t, err)
				require.Len(t, result.Content, 1)
			} else {
				require.Error(t, err)
				if test.wantError != "" {
					require.ErrorContains(t, err, test.wantError)
					require.NotContains(t, err.Error(), "private fixture diagnostic")
				}
			}
			if test.status == 403 {
				require.EqualValues(t, 1, failures.Load(), "authorization denial must not retry")
				require.Zero(t, calls.Load())
			} else {
				require.EqualValues(t, 1, calls.Load())
			}
		})
	}
}

func TestAzureFoundryIQBundledNodeRuntime(t *testing.T) {
	plan := foundryIQPlan(t)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	_, err = nodejs.Executable()
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{"plan": encoded, "question": foundryIQQuestion, "endpoint": foundryIQEndpoint})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "azure_foundry_iq_connector_azure_foundry_iq_bundled_node_runtime.cjs"), runtime)

	command.Env = []string{}
	command.Stdin = strings.NewReader(string(input))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func TestAzureFoundryIQFederatedBundledNodeRuntime(t *testing.T) {
	compiler, path := prepareConnectorScenario(t, azureFoundryIQCompilerScenario, false, func(consumer, _ map[string]any) {
		consumer["tools"].(map[string]any)["azure-foundry-iq"] = map[string]any{"knowledge-base-federated": []any{"knowledge_base_retrieve"}}
	})
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	config := data.Connectors.Resolved["azure-foundry-iq"]
	encoded, err := config.Agent.Encode()
	require.NoError(t, err)
	env, err := connectorEnv(config.Agent, config)
	require.NoError(t, err)
	socketKey := connectorAzureSocketPrefix + connectorAppSecret(config.Alias, "federated-reader")
	require.Contains(t, env, socketKey)
	payload, err := json.Marshal(map[string]any{
		"plan": encoded, "question": foundryIQQuestion, "endpoint": foundryIQEndpoint, "socketKey": socketKey,
	})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "azure_foundry_iq_connector_azure_foundry_iq_federated_bundled_node_runtime.cjs"), runtime)
	command.Env = []string{}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
