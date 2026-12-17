//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"encoding/xml"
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

const backstageEntity = `{"kind":"Component","metadata":{"namespace":"default","name":"payments","description":"private metadata"},"spec":{"type":"service","lifecycle":"production","owner":"group:default/payments"}}`

func backstagePlan(t *testing.T) *connectors.Plan {
	t.Helper()
	source, err := os.ReadFile("../cli/workflows/backstage-golden.md")
	require.NoError(t, err)
	_, data, _, err := parseConnectorConsumer(t, "backstage.md", string(source))
	require.NoError(t, err)
	config := data.Connectors.Resolved["backstage"]
	require.NotNil(t, config)
	require.True(t, config.Experimental)
	require.Nil(t, config.SafeOutputs)
	encoded, err := config.Agent.Encode()
	require.NoError(t, err)
	plan, err := connectors.DecodePlan(encoded)
	require.NoError(t, err)
	return plan
}

func TestBackstageConnectorDocumentationExample(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/connectors/backstage.md")
	require.NoError(t, err)
	var document struct {
		ID      string `xml:"id,attr"`
		Version string `xml:"version,attr"`
		Example struct {
			Frontmatter string `xml:"frontmatter"`
			Body        string `xml:"body"`
		} `xml:"example"`
	}
	require.NoError(t, xml.Unmarshal([]byte(commentedConnectorDocumentation(t, string(source))), &document))
	require.Equal(t, "backstage", document.ID)
	require.Equal(t, "1", document.Version)
	require.NotEmpty(t, strings.TrimSpace(document.Example.Body))
	consumer := "---\n" + strings.TrimSpace(document.Example.Frontmatter) + "\n---\n" + document.Example.Body
	compiler, data, path, err := parseConnectorConsumer(t, "backstage-example.md", consumer)
	require.NoError(t, err)
	require.True(t, data.Connectors.Resolved["backstage"].Experimental)
	require.True(t, templatableBoolIsTrue(data.SafeOutputs.Staged))
	_, err = compiler.CompileToYAML(data, path)
	require.NoError(t, err)
}

func TestBackstageConnectorReadBoundaries(t *testing.T) {
	plan := backstagePlan(t)
	args := map[string]any{"namespace": "default", "component": "payments"}
	secrets, requests := 0, 0
	body := backstageEntity
	runtime := connectors.Runtime{
		Phase:          "agent",
		AllowedOrigins: []string{"https://backstage.example.com"},
		ResolveSecret: func(_ context.Context, phase, name string) (string, error) {
			secrets++
			require.Equal(t, "agent", phase)
			require.Equal(t, "BACKSTAGE_CATALOG_READ_TOKEN", name)
			return "fixture-token", nil
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
			requests++
			require.Equal(t, http.MethodGet, request.Method)
			require.Equal(t, "/api/catalog/entities/by-name/component/default/payments", request.URL.Path)
			require.Equal(t, "Bearer fixture-token", request.Header.Get("Authorization"))
			return &http.Response{StatusCode: 200, Request: request, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	}
	for _, invalid := range []map[string]any{
		{"namespace": "other", "component": "payments"},
		{"namespace": "default", "component": "other"},
		{"namespace": "default", "component": "../payments"},
		{"namespace": "default", "component": 123},
		{"namespace": "default"},
		{"namespace": "default", "component": "payments", "url": "https://evil.invalid"},
	} {
		_, err := plan.Execute(t.Context(), runtime, "mcp", "get-component", invalid)
		require.Error(t, err)
	}
	require.Zero(t, secrets)
	require.Zero(t, requests)
	result, err := plan.Execute(t.Context(), runtime, "mcp", "get-component", args)
	require.NoError(t, err)
	require.True(t, result.Untrusted)
	require.JSONEq(t, `{"namespace":"default","component":"payments","type":"service","lifecycle":"production","owner":"group:default/payments"}`, string(result.Data))
	require.NotContains(t, string(result.Data), "private metadata")
	for _, invalid := range []string{
		strings.Replace(backstageEntity, `"name":"payments"`, `"name":"other"`, 1),
		strings.Replace(backstageEntity, `"namespace":"default"`, `"namespace":"other"`, 1),
		strings.Replace(backstageEntity, `"kind":"Component"`, `"kind":"Resource"`, 1),
		strings.Replace(backstageEntity, `"type":"service"`, `"type":"website"`, 1),
		strings.Replace(backstageEntity, `"owner":"group:default/payments"`, `"owner":42`, 1),
		strings.Replace(backstageEntity, `"owner":"group:default/payments"`, `"owner":null`, 1),
		"{", strings.Repeat("x", 65537),
	} {
		body = invalid
		_, err := plan.Execute(t.Context(), runtime, "mcp", "get-component", args)
		require.Error(t, err)
	}
}

func TestBackstageConnectorNodeParity(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required")
	}
	plan := backstagePlan(t)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]string{"plan": encoded, "entity": backstageEntity})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, "../connectors/testdata/providers/backstage/runtime.cjs", runtime)
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Contains(t, string(output), "backstage parity passed")
}
