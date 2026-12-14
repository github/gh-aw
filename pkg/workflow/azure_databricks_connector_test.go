//go:build !integration

package workflow

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/parser"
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
	for _, tool := range []string{"execute_sql", "poll_sql_result", "*"} {
		_, err := read.CallMCP(t.Context(), runtime, "sql", tool, map[string]any{"query": "SELECT 1"})
		require.Error(t, err, "only the selected read-only native method is callable")
	}
	_, err := read.CallMCP(t.Context(), runtime, "genie", "query_space_genie-space-not-configured", map[string]any{"query": "q"})
	require.Error(t, err, "an unselected registration is pruned")
}

func TestAzureDatabricksImportValuesRejectedAtCompile(t *testing.T) {
	const host = "adb-1234567890123456.7.azuredatabricks.net"
	for _, test := range []struct{ host, space, want string }{
		{"adb-1.example.com/x", "", "must be a named HTTPS origin"},
		{"user@adb-1.example.com", "", "must be a named HTTPS origin"},
		{"adb-1.example.com?x=1", "", "must be a named HTTPS origin"},
		{"adb-1.example.com#x", "", "must be a named HTTPS origin"},
		{host, "../x", "invalid exact tool name"},
		{host, "a/b", "invalid exact tool name"},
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
}
