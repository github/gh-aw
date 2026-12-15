//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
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

const (
	databricksJobID  = "123456789012345"
	databricksOrigin = "https://adb-1234567890123456.7.azuredatabricks.net"
	databricksReason = "Top ZIP 10001 has 1227 trips"
)

func databricksScenario() connectorCompilerScenario {
	for _, scenario := range connectorCompilerScenarios {
		if scenario.provider == "azure-databricks" {
			return scenario
		}
	}
	panic("azure-databricks scenario is not registered")
}

func databricksPlans(t *testing.T) (*connectors.Plan, *connectors.Plan) {
	t.Helper()
	compiler, path := prepareConnectorScenario(t, databricksScenario(), false, nil)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	connector := data.Connectors.Resolved["azure-databricks"]
	require.NotNil(t, connector)
	return connector.Agent, connector.SafeOutputs
}

func databricksRuntime(t *testing.T, phase, response string, status int, calls, secrets *int) connectors.Runtime {
	t.Helper()
	return connectors.Runtime{
		Phase: phase, AllowWrites: phase == "safe-output", AllowedOrigins: []string{databricksOrigin},
		ResolveSecret: func(_ context.Context, requestedPhase, _ string) (string, error) {
			*secrets++
			require.Equal(t, phase, requestedPhase)
			return "fixture-not-a-real-token", nil
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
			*calls++
			require.Equal(t, "POST", request.Method)
			require.Equal(t, "/api/2.1/jobs/run-now", request.URL.Path)
			require.Equal(t, "Bearer fixture-not-a-real-token", request.Header.Get("Authorization"))
			body, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			require.Contains(t, string(body), `"job_id":"`+databricksJobID+`"`)
			require.Contains(t, string(body), `"job_parameters":{"reason":"`+databricksReason)
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response)), Request: request}, nil
		})},
	}
}

func TestAzureDatabricksDocumentationConsumer(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/connectors/azure-databricks.md")
	require.NoError(t, err)
	var documentation struct {
		ID       string `xml:"id,attr"`
		Consumer struct {
			Frontmatter string `xml:"frontmatter"`
			Body        string `xml:"body"`
		} `xml:"consumer"`
	}
	require.NoError(t, xml.Unmarshal([]byte(commentedConnectorDocumentation(t, string(source))), &documentation))
	require.Equal(t, "azure-databricks", documentation.ID)
	golden, err := os.ReadFile("../cli/workflows/azure-databricks-golden.md")
	require.NoError(t, err)
	embedded := "---\n" + strings.TrimSpace(documentation.Consumer.Frontmatter) + "\n---\n\n" + strings.TrimSpace(documentation.Consumer.Body) + "\n"
	require.Equal(t, string(golden), embedded)
	body, err := parser.ExtractMarkdownContent(parser.RemoveConnectorDocumentation(string(source)))
	require.NoError(t, err)
	require.Empty(t, strings.TrimSpace(body))
}

func TestAzureDatabricksInvalidReadsBeforeCredentials(t *testing.T) {
	read, _ := databricksPlans(t)
	runtime := connectors.Runtime{
		Phase: "agent", AllowedOrigins: read.Origins(),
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
		{}, {"query": ""}, {"query": 1}, {"query": strings.Repeat("x", 4001)},
		{"query": "SELECT 1", "warehouse_id": "other"},
	} {
		_, err := read.CallMCP(t.Context(), runtime, "sql", "execute_sql_read_only", args)
		require.Error(t, err)
	}
	for tool, args := range map[string]map[string]any{
		"execute_sql":     {"query": "SELECT 1"},
		"poll_sql_result": {"statement_id": "abc-123"},
		"*":               {"query": "SELECT 1"},
	} {
		_, err := read.CallMCP(t.Context(), runtime, "sql", tool, args)
		require.ErrorContains(t, err, "not in the exact allowlist", "only the selected read-only native method is callable: %s", tool)
	}
	_, err := read.CallMCP(t.Context(), runtime, "genie", "query_space_genie-space-not-configured", map[string]any{"query": "q"})
	require.ErrorContains(t, err, "registration is not selected", "an unselected registration is pruned")
}

func TestAzureDatabricksImportValuesRejectedAtCompile(t *testing.T) {
	const host = "adb-1234567890123456.7.azuredatabricks.net"
	const pattern = "does not match its import-schema pattern"
	for _, test := range []struct{ host, space, want string }{
		{"adb-1.example.com/x", "", pattern},
		{"user@adb-1.example.com", "", pattern},
		{"adb-1.example.com?x=1", "", pattern},
		{"adb-1.example.com#x", "", pattern},
		{"evil.example.com", "", pattern},
		{host + ":8443", "", pattern},
		{"ADB-1234567890123456.7.azuredatabricks.net", "", pattern},
		{"adb-1.7.azuredatabricks.net.evil.example.com", "", pattern},
		{host, "../x", pattern},
		{host, "a/b", pattern},
		{host, "01F1F4E1BC531B09B5130C9849F28E86", pattern},
		{host, "01f1f4e1bc531b09b5130c9849f28e8", pattern},
	} {
		t.Run(test.host+" "+test.space, func(t *testing.T) {
			compiler, path := prepareConnectorScenario(t, databricksScenario(), false, func(consumer, _ map[string]any) {
				with := consumer["imports"].([]any)[0].(map[string]any)["with"].(map[string]any)
				with["host"] = test.host
				if test.space != "" {
					with["genie-space"] = test.space
					consumer["tools"].(map[string]any)["azure-databricks"] = map[string]any{"genie": []any{"query_space_" + test.space}}
				}
			})
			_, err := compiler.ParseWorkflowFile(path)
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestAzureDatabricksRunJob(t *testing.T) {
	_, write := databricksPlans(t)
	calls, secrets := 0, 0
	for _, args := range []map[string]any{
		{}, {"job-id": databricksJobID}, {"job-id": "999", "reason": databricksReason},
		{"job-id": "abc", "reason": databricksReason}, {"job-id": 123456789012345, "reason": databricksReason},
		{"job-id": databricksJobID, "reason": strings.Repeat("x", 2001)},
		{"job-id": databricksJobID, "reason": databricksReason, "notebook_params": "x"},
	} {
		_, err := write.PrepareSafeOutput("run-job", args)
		require.Error(t, err)
	}
	staged, err := write.PrepareSafeOutput("run-job", map[string]any{"job-id": databricksJobID, "reason": databricksReason})
	require.NoError(t, err)
	require.Zero(t, calls, "staging cannot perform a request")
	require.Zero(t, secrets, "staging cannot resolve a writer credential")

	result, err := write.ExecuteSafeOutput(t.Context(), databricksRuntime(t, "safe-output", `{"run_id":42,"number_in_job":42}`, 200, &calls, &secrets), *staged)
	require.NoError(t, err)
	require.JSONEq(t, `{"run-id":42}`, string(result.Data))
	require.Equal(t, 1, calls)

	for _, test := range []struct {
		response string
		status   int
	}{{`{"run_id":"42"}`, 200}, {`{}`, 200}, {`{"error_code":"TEMPORARILY_UNAVAILABLE"}`, 503}, {`{"error_code":"PERMISSION_DENIED"}`, 403}} {
		calls = 0
		_, err := write.ExecuteSafeOutput(t.Context(), databricksRuntime(t, "safe-output", test.response, test.status, &calls, &secrets), *staged)
		require.Error(t, err)
		require.Equal(t, 1, calls, "run-now is a non-idempotent POST and is never retried")
	}

	agent := databricksRuntime(t, "agent", "{}", 200, &calls, &secrets)
	calls, secrets = 0, 0
	_, err = write.ExecuteSafeOutput(t.Context(), agent, *staged)
	require.Error(t, err, "the writer never runs in the agent phase")
	require.Zero(t, calls)
	require.Zero(t, secrets)

	ungranted := *staged
	ungranted.Arguments = map[string]any{"job-id": "999", "reason": databricksReason}
	_, err = write.ExecuteSafeOutput(t.Context(), databricksRuntime(t, "safe-output", "{}", 200, &calls, &secrets), ungranted)
	require.Error(t, err, "execution re-checks the job grant, not only staging")
	require.Zero(t, calls)
	require.Zero(t, secrets)
}

const databricksGenieSpace = "0123456789abcdef0123456789abcdef"

func TestAzureDatabricksGenieAndPollSelection(t *testing.T) {
	compiler, path := prepareConnectorScenario(t, databricksScenario(), false, func(consumer, _ map[string]any) {
		consumer["imports"].([]any)[0].(map[string]any)["with"].(map[string]any)["genie-space"] = databricksGenieSpace
		consumer["tools"].(map[string]any)["azure-databricks"] = map[string]any{
			"sql":   []any{"execute_sql_read_only", "poll_sql_result"},
			"genie": []any{"query_space_" + databricksGenieSpace, "poll_response_" + databricksGenieSpace},
		}
	})
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	read := data.Connectors.Resolved["azure-databricks"].Agent

	denied := connectors.Runtime{
		Phase: "agent", AllowedOrigins: read.Origins(),
		ResolveSecret: func(context.Context, string, string) (string, error) {
			t.Fatal("invalid arguments must not resolve credentials")
			return "", errors.New("forbidden")
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("invalid arguments must not make HTTP requests")
			return nil, errors.New("forbidden")
		})},
	}
	for _, test := range []struct {
		registration, tool string
		args               map[string]any
	}{
		{"sql", "poll_sql_result", map[string]any{}},
		{"sql", "poll_sql_result", map[string]any{"statement_id": "a/b"}},
		{"genie", "query_space_" + databricksGenieSpace, map[string]any{}},
		{"genie", "query_space_" + databricksGenieSpace, map[string]any{"query": strings.Repeat("x", 1001)}},
		{"genie", "query_space_" + databricksGenieSpace, map[string]any{"query": "q", "conversation_id": "../x"}},
		{"genie", "poll_response_" + databricksGenieSpace, map[string]any{"conversation_id": "c1"}},
		{"genie", "query_space_ffffffffffffffffffffffffffffffff", map[string]any{"query": "q"}},
		{"sql", "execute_sql", map[string]any{"query": "SELECT 1"}},
	} {
		_, err := read.CallMCP(t.Context(), denied, test.registration, test.tool, test.args)
		require.Error(t, err, "%s %v", test.tool, test.args)
	}

	for _, test := range []struct {
		registration, tool, path string
		args                     map[string]any
	}{
		{"sql", "execute_sql_read_only", "/api/2.0/mcp/sql", map[string]any{"query": "SELECT 1"}},
		{"sql", "poll_sql_result", "/api/2.0/mcp/sql", map[string]any{"statement_id": "01f1-abc"}},
		{"genie", "query_space_" + databricksGenieSpace, "/api/2.0/mcp/genie/" + databricksGenieSpace, map[string]any{"query": "Top ZIP codes?"}},
		{"genie", "poll_response_" + databricksGenieSpace, "/api/2.0/mcp/genie/" + databricksGenieSpace, map[string]any{"conversation_id": "c1", "message_id": "m1"}},
	} {
		t.Run(test.tool, func(t *testing.T) {
			var calls atomic.Int32
			upstream := mcp.NewServer(&mcp.Implementation{Name: "azure-databricks-offline", Version: "1"}, nil)
			upstream.AddTool(&mcp.Tool{Name: test.tool, InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				calls.Add(1)
				var args map[string]any
				if err := json.Unmarshal(request.Params.Arguments, &args); err != nil {
					return nil, err
				}
				assert.Equal(t, test.args, args)
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"status":{"state":"SUCCEEDED"}}`}}}, nil
			})
			handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstream }, &mcp.StreamableHTTPOptions{Stateless: true})
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, test.path, r.URL.Path)
				assert.Equal(t, "Bearer fixture-reader-token", r.Header.Get("Authorization"))
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			destination, err := url.Parse(server.URL)
			require.NoError(t, err)
			client := server.Client()
			transport := client.Transport
			client.Transport = connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
				assert.Equal(t, databricksOrigin+test.path, request.URL.String())
				local := request.Clone(request.Context())
				local.URL.Scheme, local.URL.Host = destination.Scheme, destination.Host
				local.Host = destination.Host
				return transport.RoundTrip(local)
			})
			runtime := connectors.Runtime{
				Phase: "agent", AllowedOrigins: read.Origins(), Client: client,
				ResolveSecret: func(_ context.Context, phase, _ string) (string, error) {
					assert.Equal(t, "agent", phase)
					return "fixture-reader-token", nil
				},
			}
			result, err := read.CallMCP(t.Context(), runtime, test.registration, test.tool, test.args)
			require.NoError(t, err)
			require.Len(t, result.Content, 1)
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestAzureDatabricksConnectorBundledNodeParity(t *testing.T) {
	_, write := databricksPlans(t)
	encoded, err := write.Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{"plan": encoded, "origin": databricksOrigin, "job": databricksJobID, "reason": databricksReason})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Program(t, nodejs.Program{
		File:             nodejstest.Fixture(t, "azure_databricks_node_script.cjs"),
		Args:             []string{runtime},
		StrictRejections: true,
	})
	command.Env = []string{"PATH=" + os.Getenv("PATH")}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Empty(t, string(output))
}
