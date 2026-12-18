//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

const (
	cloudbrowserRequestedID = "br_0123456789abcdef0123456789abcdef"
	cloudbrowserOtherID     = "br_fedcba9876543210fedcba9876543210"
)

func cloudbrowserPublicPlan(t *testing.T) *connectors.Plan {
	t.Helper()
	compiler, root := awConnectorCompiler(t)
	installConnectorTestSources(t, root)
	path := filepath.Join(root, ".github", "workflows", "cloudbrowser-review.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	content := awConnectorHeader + `imports:
  - uses: ".github/workflows/connectors/cloudbrowser.md"
    with:
      reader-secret: CLOUDBROWSER_READ_TOKEN
      browsers: [` + cloudbrowserRequestedID + `, ` + cloudbrowserOtherID + `]
tools:
  cloudbrowser: [get-browser-status]
---
Read approved browser status only.
`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	config := data.Connectors.Resolved["cloudbrowser"]
	require.NotNil(t, config)
	require.NotNil(t, config.Agent)
	return config.Agent
}

func cloudbrowserPublicRuntime(t *testing.T, status int, body string, calls, resolutions *int) connectors.Runtime {
	t.Helper()
	return connectors.Runtime{
		Phase: "agent", AllowedOrigins: []string{"https://cloudbrowser.tv"},
		ResolveSecret: func(_ context.Context, phase, name string) (string, error) {
			*resolutions++
			require.Equal(t, "agent", phase)
			require.Equal(t, "CLOUDBROWSER_READ_TOKEN", name)
			return "fixture-only-token", nil
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
			*calls++
			require.Equal(t, "GET", request.Method)
			require.Equal(t, "cloudbrowser.tv", request.URL.Host)
			require.Equal(t, "/api/v1/browsers/"+cloudbrowserRequestedID, request.URL.Path)
			require.Empty(t, request.URL.RawQuery)
			require.Contains(t, request.Header.Get("Authorization"), "fixture-only-token")
			return &http.Response{
				StatusCode: status,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    request,
			}, nil
		})},
	}
}

func TestCloudbrowserPublicRejectsIDsBeforeCredentials(t *testing.T) {
	plan := cloudbrowserPublicPlan(t)
	calls, resolutions := 0, 0
	runtime := cloudbrowserPublicRuntime(t, http.StatusOK, `{}`, &calls, &resolutions)
	for _, fixture := range []struct{ id, message string }{
		{"br_not-a-browser-id", "value does not match the declared pattern"},
		{"br_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "outside approved resources"},
	} {
		_, err := plan.Execute(t.Context(), runtime, "mcp", "get-browser-status", map[string]any{"browser-id": fixture.id})
		require.ErrorContains(t, err, fixture.message)
		require.Zero(t, calls)
		require.Zero(t, resolutions)
	}
}

func TestCloudbrowserPublicProjectsOnlyRequestedStatus(t *testing.T) {
	plan := cloudbrowserPublicPlan(t)
	response := `{"id":"` + cloudbrowserRequestedID + `","status":"running","debug":"must-not-project","metadata":{"private":"fixture"}}`
	calls, resolutions := 0, 0
	result, err := plan.Execute(t.Context(), cloudbrowserPublicRuntime(t, http.StatusOK, response, &calls, &resolutions),
		"mcp", "get-browser-status", map[string]any{"browser-id": cloudbrowserRequestedID})
	require.NoError(t, err)
	require.True(t, result.Untrusted)
	require.JSONEq(t, `{"browser-id":"`+cloudbrowserRequestedID+`","status":"running"}`, string(result.Data))
	var projected map[string]any
	require.NoError(t, json.Unmarshal(result.Data, &projected))
	require.NotContains(t, projected, "debug")
	require.NotContains(t, projected, "metadata")
	require.Equal(t, 1, calls)
	require.Equal(t, 1, resolutions)
}

func TestCloudbrowserPublicRejectsResponseEvidenceFailures(t *testing.T) {
	plan := cloudbrowserPublicPlan(t)
	for _, fixture := range []struct {
		name, body, message string
		status              int
	}{
		{"another-granted-browser", `{"id":"` + cloudbrowserOtherID + `","status":"running"}`, `does not match request input at "/id"`, http.StatusOK},
		{"missing-status", `{"id":"` + cloudbrowserRequestedID + `"}`, `missing required evidence at "/status"`, http.StatusOK},
		{"non-string-status", `{"id":"` + cloudbrowserRequestedID + `","status":42}`, `unexpected type at "/status"`, http.StatusOK},
		{"unauthorized", `{"error":"private provider response"}`, "HTTP status 401", http.StatusUnauthorized},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			calls, resolutions := 0, 0
			_, err := plan.Execute(t.Context(), cloudbrowserPublicRuntime(t, fixture.status, fixture.body, &calls, &resolutions),
				"mcp", "get-browser-status", map[string]any{"browser-id": cloudbrowserRequestedID})
			require.ErrorContains(t, err, fixture.message)
			require.Equal(t, 1, calls)
			require.Equal(t, 1, resolutions)
			require.NotContains(t, err.Error(), "private provider response")
		})
	}
}

func TestCloudbrowserPublicBundledNodeRuntime(t *testing.T) {
	plan := cloudbrowserPublicPlan(t)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{
		"plan": encoded, "requested": cloudbrowserRequestedID, "other": cloudbrowserOtherID,
	})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Program(t, nodejs.Program{
		File:             nodejstest.Fixture(t, "cloudbrowser_public_connector_runtime_bundled_node.cjs"),
		Args:             []string{runtime},
		StrictRejections: true,
	})
	command.Env = []string{}
	command.Stdin = strings.NewReader(string(input))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Empty(t, string(output))
}
