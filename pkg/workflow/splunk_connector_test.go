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
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

const (
	splunkOrigin        = "https://splunk.example.com:8089"
	splunkApprovedQuery = "search index=main earliest=-24h latest=now (error OR critical) | head 20 | table _time host source sourcetype index"
)

func splunkScenario() connectorCompilerScenario {
	for _, scenario := range connectorCompilerScenarios {
		if scenario.provider == "splunk" {
			return scenario
		}
	}
	panic("splunk scenario is not registered")
}

func splunkPlans(t *testing.T) (*connectors.Plan, string) {
	t.Helper()
	compiler, path := prepareConnectorScenario(t, splunkScenario(), false, nil)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	connector := data.Connectors.Resolved["splunk"]
	require.NotNil(t, connector)
	require.NotNil(t, connector.Agent)
	return connector.Agent, path
}

func TestSplunkDocumentationConsumer(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/connectors/splunk.md")
	require.NoError(t, err)
	var documentation struct {
		ID       string `xml:"id,attr"`
		Consumer struct {
			Frontmatter string `xml:"frontmatter"`
			Body        string `xml:"body"`
		} `xml:"consumer"`
	}
	require.NoError(t, xml.Unmarshal([]byte(commentedConnectorDocumentation(t, string(source))), &documentation))
	require.Equal(t, "splunk", documentation.ID)
	golden, err := os.ReadFile("../cli/workflows/splunk-golden.md")
	require.NoError(t, err)
	require.Contains(t, documentation.Consumer.Frontmatter, "uses: connector:splunk")
	require.Contains(t, documentation.Consumer.Frontmatter, splunkApprovedQuery)
	require.Contains(t, documentation.Consumer.Body, "platform__splunk_run_query")
	require.Contains(t, string(golden), splunkApprovedQuery)
	require.Contains(t, string(golden), "platform__splunk_run_query")
	require.Contains(t, string(source), `<source url="https://help.splunk.com/en/splunk-cloud-platform/mcp-server-for-splunk-platform/2.2/set-up-and-connect-to-splunk-mcp-server/connecting-to-the-mcp-server-and-settings">`)
}

func TestSplunkRejectsInvalidHostnameAndToolAtCompile(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{
			name: "uppercase-hostname",
			mutate: func(consumer map[string]any) {
				with := consumer["imports"].([]any)[0].(map[string]any)["with"].(map[string]any)
				with["host"] = "SPLUNK.example.com"
			},
		},
		{
			name: "unknown-tool",
			mutate: func(consumer map[string]any) {
				consumer["tools"].(map[string]any)["splunk"].(map[string]any)["platform"] = []any{"unknown_tool"}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler, path := prepareConnectorScenario(t, splunkScenario(), false, func(consumer, _ map[string]any) {
				test.mutate(consumer)
			})
			_, err := compiler.ParseWorkflowFile(path)
			require.Error(t, err)
			if test.name == "uppercase-hostname" {
				require.ErrorContains(t, err, "does not match its import-schema pattern")
			}
		})
	}
}

func TestSplunkQueryExecutionAndInvalidArguments(t *testing.T) {
	read, _ := splunkPlans(t)
	var calls, secrets atomic.Int32
	denied := connectors.Runtime{
		Phase: "agent", AllowedOrigins: read.Origins(),
		ResolveSecret: func(context.Context, string, string) (string, error) {
			secrets.Add(1)
			t.Fatal("invalid arguments must not resolve credentials")
			return "", errors.New("forbidden")
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			t.Fatal("invalid arguments must not make HTTP requests")
			return nil, errors.New("forbidden")
		})},
	}
	for _, args := range []map[string]any{
		{"query": strings.Replace(splunkApprovedQuery, "index=main", "index=other", 1)},
		{"query": strings.Repeat("x", 4097)},
		{"query": splunkApprovedQuery, "extra": "argument"},
	} {
		_, err := read.CallMCP(t.Context(), denied, "platform", "splunk_run_query", args)
		require.Error(t, err)
	}
	_, err := read.CallMCP(t.Context(), denied, "platform", "unknown_tool", map[string]any{"query": splunkApprovedQuery})
	require.ErrorContains(t, err, "not in the exact allowlist")
	require.Zero(t, calls.Load())
	require.Zero(t, secrets.Load())

	var upstreamCalls atomic.Int32
	upstream := mcp.NewServer(&mcp.Implementation{Name: "splunk-offline", Version: "1"}, nil)
	upstream.AddTool(&mcp.Tool{
		Name: "splunk_run_query",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string"},
			},
			"required": []string{"query"},
		},
	}, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		upstreamCalls.Add(1)
		var args map[string]any
		if err := json.Unmarshal(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		require.Equal(t, map[string]any{"query": splunkApprovedQuery}, args)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"count":1}`}}}, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstream }, &mcp.StreamableHTTPOptions{Stateless: true})
	var invalidHTTPRequest atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/services/mcp" || !strings.Contains(r.Header.Get("Authorization"), "fixture-splunk-token") {
			invalidHTTPRequest.Store(true)
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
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
		require.Equal(t, splunkOrigin+"/services/mcp", request.URL.String())
		local := request.Clone(request.Context())
		local.URL.Scheme, local.URL.Host = destination.Scheme, destination.Host
		local.Host = destination.Host
		return transport.RoundTrip(local)
	})
	runtime := connectors.Runtime{
		Phase: "agent", AllowedOrigins: read.Origins(), Client: client,
		ResolveSecret: func(_ context.Context, phase, name string) (string, error) {
			secrets.Add(1)
			require.Equal(t, "agent", phase)
			require.Equal(t, "SPLUNK_MCP_READ_TOKEN", name)
			return "fixture-splunk-token", nil
		},
	}
	result, err := read.CallMCP(t.Context(), runtime, "platform", "splunk_run_query", map[string]any{"query": splunkApprovedQuery})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.EqualValues(t, 1, upstreamCalls.Load())
	require.Positive(t, secrets.Load())
	require.False(t, invalidHTTPRequest.Load())
}

func TestSplunkBundledNodeRuntimeParity(t *testing.T) {
	read, _ := splunkPlans(t)
	encoded, err := read.Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{
		"plan": encoded, "endpoint": splunkOrigin + "/services/mcp", "query": splunkApprovedQuery,
	})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Program(t, nodejs.Program{
		File:             nodejstest.Fixture(t, "splunk_connector_node_runtime.cjs"),
		Args:             []string{runtime},
		StrictRejections: true,
	})
	command.Env = []string{"PATH=" + os.Getenv("PATH")}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Empty(t, string(output))
}
