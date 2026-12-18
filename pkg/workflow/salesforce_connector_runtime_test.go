//go:build !integration

package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

const salesforceCaseID = "500000000000001AAA"

func salesforcePlans(t *testing.T) (*connectors.Plan, *connectors.Plan) {
	t.Helper()
	scenario := connectorCompilerScenario{"salesforce", []string{"get_case"}, "SALESFORCE_READ_ACCESS_TOKEN", "salesforce-add-case-comment", connectorWriter}
	compiler, path := prepareConnectorScenario(t, scenario, false, func(consumer, _ map[string]any) {
		imports := consumer["imports"].([]any)
		bindings := imports[0].(map[string]any)["with"].(map[string]any)
		bindings["case-ids"] = []any{salesforceCaseID, "500000000000002AAA"}
	})
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	var plans []*connectors.Plan
	for _, plan := range []*connectors.Plan{data.Connectors.Resolved["salesforce"].Agent, data.Connectors.Resolved["salesforce"].SafeOutputs} {
		encoded, err := plan.Encode()
		require.NoError(t, err)
		frozen, err := connectors.DecodePlan(encoded)
		require.NoError(t, err)
		plans = append(plans, frozen)
	}
	return plans[0], plans[1]
}

func TestSalesforceConnectorRuntime(t *testing.T) {
	read, write := salesforcePlans(t)
	calls, secrets := 0, 0
	response := `{"Id":"` + salesforceCaseID + `","CaseNumber":"42","Status":"New"}`
	runtime := connectors.Runtime{
		Phase: "agent", AllowedOrigins: []string{"https://example.my.salesforce.com"},
		ResolveSecret: func(_ context.Context, phase, name string) (string, error) {
			secrets++
			if phase == "agent" {
				require.Equal(t, "SALESFORCE_READ_ACCESS_TOKEN", name)
			} else {
				require.Equal(t, "SALESFORCE_WRITE_ACCESS_TOKEN", name)
			}
			return "fixture-token", nil
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "example.my.salesforce.com", req.URL.Host)
			require.Equal(t, "Bearer "+"fixture-token", req.Header.Get("Authorization"))
			if req.Method == http.MethodGet {
				require.Equal(t, "/services/data/v67.0/sobjects/Case/"+salesforceCaseID, req.URL.Path)
				require.Equal(t, "Id,CaseNumber,Status", req.URL.Query().Get("fields"))
			} else {
				require.Equal(t, http.MethodPost, req.Method)
				require.Equal(t, "/services/data/v67.0/sobjects/CaseComment", req.URL.Path)
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.JSONEq(t, `{"ParentId":"`+salesforceCaseID+`","CommentBody":"Reviewed.","IsPublished":false}`, string(body))
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(response)), Request: req}, nil
		})},
	}
	readArgs := map[string]any{"case-id": salesforceCaseID}
	writeArgs := map[string]any{"case-id": salesforceCaseID, "comment": "Reviewed."}
	result, err := read.Execute(t.Context(), runtime, "mcp", "get-case", readArgs)
	require.NoError(t, err)
	require.True(t, result.Untrusted)
	require.JSONEq(t, `{"case-number":"42","status":"New"}`, string(result.Data))
	intent, err := write.PrepareSafeOutput("add-case-comment", writeArgs)
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, 1, secrets)
	response = `{"id":"comment-id","success":true,"errors":[]}`
	runtime.Phase, runtime.AllowWrites = "safe-output", true
	result, err = write.ExecuteSafeOutput(t.Context(), runtime, *intent)
	require.NoError(t, err)
	require.JSONEq(t, `{"comment-id":"comment-id","success":true}`, string(result.Data))
	require.Equal(t, 2, calls)
	require.Equal(t, 2, secrets)

	runtime.Phase, runtime.AllowWrites = "agent", false
	for _, bad := range []any{"500000000000003AAA", "../Case", "", 12} {
		_, err := read.Execute(t.Context(), runtime, "mcp", "get-case", map[string]any{"case-id": bad})
		require.Error(t, err)
		_, err = write.PrepareSafeOutput("add-case-comment", map[string]any{"case-id": bad, "comment": "Reviewed."})
		require.Error(t, err)
	}
	for _, text := range []string{"", strings.Repeat("x", 851)} {
		_, err := write.PrepareSafeOutput("add-case-comment", map[string]any{"case-id": salesforceCaseID, "comment": text})
		require.Error(t, err)
	}
	require.Equal(t, 2, calls)
	require.Equal(t, 2, secrets)

	runtime.Phase, runtime.AllowWrites = "agent", false
	for _, invalid := range []string{
		`{"Id":"500000000000002AAA","CaseNumber":"42","Status":"New"}`,
		`{"Id":"` + salesforceCaseID + `","CaseNumber":42,"Status":"New"}`,
		`{"Id":"` + salesforceCaseID + `","Status":"New"}`,
	} {
		response = invalid
		_, err := read.Execute(t.Context(), runtime, "mcp", "get-case", readArgs)
		require.Error(t, err)
	}
	runtime.Phase, runtime.AllowWrites = "safe-output", true
	for _, invalid := range []string{
		`{"id":"x","success":false,"errors":[]}`, `{"id":"x","success":true,"errors":["failure"]}`,
		`{"success":true,"errors":[]}`, `{"id":"x","success":true}`, `not json`,
	} {
		response = invalid
		_, err := write.ExecuteSafeOutput(t.Context(), runtime, *intent)
		require.Error(t, err)
	}
}

func TestSalesforceConnectorBundledNodeRuntime(t *testing.T) {
	read, write := salesforcePlans(t)
	readEncoded, err := read.Encode()
	require.NoError(t, err)
	writeEncoded, err := write.Encode()
	require.NoError(t, err)
	input, err := json.Marshal(map[string]string{"read": readEncoded, "write": writeEncoded})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	content, err := filepath.Abs("../../actions/setup/js/connector_content.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, "testdata/salesforce/runtime.cjs", runtime, content)
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
