//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

const (
	sharepointSiteID      = "contoso.sharepoint.com,11111111-2222-4333-8444-555555555555,66666666-7777-4888-8999-aaaaaaaaaaaa"
	sharepointPageID      = "bbbbbbbb-cccc-4ddd-8eee-ffffffffffff"
	sharepointOtherPageID = "dddddddd-eeee-4fff-8aaa-bbbbbbbbbbbb"
	sharepointContent     = `{"id":"bbbbbbbb-cccc-4ddd-8eee-ffffffffffff","title":"Deployment runbook","webUrl":"https://contoso.sharepoint.com/sites/ops/SitePages/runbook.aspx","lastModifiedDateTime":"2026-10-12T10:00:00Z","canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]},"private":"not projected"}`
)

var sharepointScenario = connectorCompilerScenario{
	provider: "sharepoint",
	readers:  []string{"get_page"},
	output:   "create-issue",
}

func sharepointPlan(t *testing.T, extraPageGrant bool) *connectors.Plan {
	t.Helper()
	compiler, path := prepareConnectorScenario(t, sharepointScenario, false, func(consumer, _ map[string]any) {
		if extraPageGrant {
			imports := consumer["imports"].([]any)
			bindings := imports[0].(map[string]any)["with"].(map[string]any)
			bindings["pages"] = []any{sharepointPageID, sharepointOtherPageID}
		}
	})
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	return data.Connectors.Resolved["sharepoint"].Agent
}

func sharepointArguments() map[string]any {
	return map[string]any{"site-id": sharepointSiteID, "page-id": sharepointPageID}
}

func sharepointInvalidArguments() []map[string]any {
	return []map[string]any{
		{},
		{"site-id": sharepointSiteID},
		{"site-id": sharepointSiteID, "page-id": 123},
		{"site-id": "../" + sharepointSiteID, "page-id": sharepointPageID},
		{"site-id": "other.sharepoint.com,11111111-2222-4333-8444-555555555555,66666666-7777-4888-8999-aaaaaaaaaaaa", "page-id": sharepointPageID},
		{"site-id": sharepointSiteID, "page-id": "eeeeeeee-aaaa-4bbb-8ccc-111111111111"},
		{"site-id": sharepointSiteID, "page-id": sharepointPageID, "url": "https://untrusted.invalid"},
	}
}

func TestSharePointDocumentationConsumerMatchesGolden(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/connectors/sharepoint.md")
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
	require.Equal(t, "sharepoint", documentation.ID)
	golden, err := os.ReadFile("../cli/workflows/sharepoint-golden.md")
	require.NoError(t, err)
	consumer, err := parser.ExtractFrontmatterFromContent("---\n" + strings.TrimSpace(documentation.Consumer.Frontmatter) + "\n---\n")
	require.NoError(t, err)
	goldenFrontmatter, err := parser.ExtractFrontmatterFromContent(string(golden))
	require.NoError(t, err)
	require.Equal(t, goldenFrontmatter.Frontmatter, consumer.Frontmatter)
	goldenBody, err := parser.ExtractMarkdownContent(string(golden))
	require.NoError(t, err)
	_, goldenBody, found := strings.Cut(goldenBody, "-->")
	require.True(t, found, "the golden consumer setup note must precede its prompt")
	require.Equal(t, strings.TrimSpace(goldenBody), strings.TrimSpace(documentation.Consumer.Body))
	body, err := parser.ExtractMarkdownContent(parser.RemoveConnectorDocumentation(string(source)))
	require.NoError(t, err)
	require.Empty(t, strings.TrimSpace(body))
}

func TestSharePointFederatedReaderConfiguration(t *testing.T) {
	compiler, path := prepareConnectorScenario(t, sharepointScenario, false, nil)
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	config := data.Connectors.Resolved["sharepoint"]
	require.True(t, config.Experimental)
	require.Equal(t, []string{"get_page"}, config.Agent.ToolNames())
	require.Len(t, config.Agent.Secrets(), 1)
	require.True(t, strings.HasPrefix(config.Agent.Secrets()[0], "GH_AW_CONNECTOR_APP_"))
	require.Nil(t, config.SafeOutputs, "the SharePoint declaration has no provider writer")
	require.NotNil(t, data.SafeOutputs.ReportIssues)
	require.False(t, *data.SafeOutputs.ReportIssues)
	output, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, output, "id-token: write")
	require.Contains(t, output, `GH_AW_AZURE_SCOPE: "https://graph.microsoft.com/.default"`)
	require.NotContains(t, output, "SHAREPOINT_READ_ACCESS_TOKEN")
	var compiled struct {
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
	conclusion, ok := compiled.Jobs["conclusion"]
	require.True(t, ok)
	require.NotEqual(t, "write", conclusion.Permissions["issues"])
}

func TestSharePointConnectorRequestAndResponseEvidence(t *testing.T) {
	plan := sharepointPlan(t, true)
	for name, body := range map[string]string{
		"valid":            sharepointContent,
		"empty-layout":     strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":{}`, 1),
		"wrong-identity":   strings.Replace(sharepointContent, sharepointPageID, sharepointOtherPageID, 1),
		"wrong-title-type": strings.Replace(sharepointContent, `"title":"Deployment runbook"`, `"title":7`, 1),
		"missing-layout":   strings.Replace(sharepointContent, `,"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, "", 1),
		"layout-null":      strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":null`, 1),
		"layout-boolean":   strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":true`, 1),
		"layout-string":    strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":"invalid"`, 1),
		"layout-array":     strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":[]`, 1),
		"layout-number":    strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":1`, 1),
		"wrong-url-type":   strings.Replace(sharepointContent, `"webUrl":"https://contoso.sharepoint.com/sites/ops/SitePages/runbook.aspx"`, `"webUrl":false`, 1),
		"malformed":        `{`,
		"oversized":        strings.TrimSuffix(sharepointContent, "}") + `,"private":"` + strings.Repeat("x", 65536) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			resolutions, requests := 0, 0
			runtime := connectors.Runtime{
				Phase: "agent", AllowedOrigins: plan.Origins(),
				ResolveSecret: func(_ context.Context, phase, _ string) (string, error) {
					resolutions++
					require.Equal(t, "agent", phase)
					return "synthetic-token", nil
				},
				Client: &http.Client{Transport: connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
					requests++
					require.Equal(t, http.MethodGet, request.Method)
					require.Equal(t, "graph.microsoft.com", request.URL.Host)
					require.Equal(t, "/v1.0/sites/"+sharepointSiteID+"/pages/"+sharepointPageID+"/microsoft.graph.sitePage", request.URL.Path)
					require.Equal(t, "canvasLayout", request.URL.Query().Get("$expand"))
					require.Len(t, request.URL.Query(), 1)
					require.Equal(t, "Bearer synthetic-token", request.Header.Get("Authorization"))
					require.True(t, request.Body == nil || request.Body == http.NoBody)
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(body)),
						Request:    request,
					}, nil
				})},
			}
			result, err := plan.Execute(t.Context(), runtime, "mcp", "get-page", sharepointArguments())
			if name == "valid" || name == "empty-layout" {
				require.NoError(t, err)
				require.True(t, result.Untrusted)
				if name == "valid" {
					require.JSONEq(t, `{"canvas-layout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]},"last-modified":"2026-10-12T10:00:00Z","page":"`+sharepointPageID+`","title":"Deployment runbook","web-url":"https://contoso.sharepoint.com/sites/ops/SitePages/runbook.aspx"}`, string(result.Data))
				} else {
					require.JSONEq(t, `{"canvas-layout":{},"last-modified":"2026-10-12T10:00:00Z","page":"`+sharepointPageID+`","title":"Deployment runbook","web-url":"https://contoso.sharepoint.com/sites/ops/SitePages/runbook.aspx"}`, string(result.Data))
				}
			} else {
				require.Error(t, err)
			}
			require.Equal(t, 1, resolutions)
			require.Equal(t, 1, requests)
		})
	}
}

func TestSharePointInvalidArgumentsFailBeforeCredentials(t *testing.T) {
	plan := sharepointPlan(t, false)
	runtime := connectors.Runtime{
		Phase: "agent", AllowedOrigins: plan.Origins(),
		ResolveSecret: func(context.Context, string, string) (string, error) {
			t.Fatal("invalid arguments must not resolve credentials")
			return "", errors.New("forbidden")
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("invalid arguments must not access HTTP")
			return nil, errors.New("forbidden")
		})},
	}
	for _, args := range sharepointInvalidArguments() {
		_, err := plan.Execute(t.Context(), runtime, "mcp", "get-page", args)
		require.Error(t, err, "%v", args)
	}
}

func TestSharePointConnectorBundledNodeParity(t *testing.T) {
	plan := sharepointPlan(t, true)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	secrets := plan.Secrets()
	require.Len(t, secrets, 1)
	var wrongLayouts []string
	for _, value := range []string{"null", "true", `"invalid"`, "[]", "1"} {
		wrongLayouts = append(wrongLayouts, strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":`+value, 1))
	}
	payload, err := json.Marshal(map[string]any{
		"plan": encoded, "secret": secrets[0], "site": sharepointSiteID, "page": sharepointPageID,
		"response": sharepointContent, "invalidArgs": sharepointInvalidArguments(),
		"wrongLayouts":   wrongLayouts,
		"emptyLayout":    strings.Replace(sharepointContent, `"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, `"canvasLayout":{}`, 1),
		"wrongIdentity":  strings.Replace(sharepointContent, sharepointPageID, sharepointOtherPageID, 1),
		"wrongTitleType": strings.Replace(sharepointContent, `"title":"Deployment runbook"`, `"title":7`, 1),
		"missingLayout":  strings.Replace(sharepointContent, `,"canvasLayout":{"horizontalSections":[{"columns":[{"webparts":[{"innerHtml":"Rollback checks"}]}]}]}`, "", 1),
		"oversized":      strings.TrimSuffix(sharepointContent, "}") + `,"private":"` + strings.Repeat("x", 65536) + `"}`,
	})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Program(t, nodejs.Program{
		File:             nodejstest.Fixture(t, "sharepoint_connector_node_script.cjs"),
		Args:             []string{runtime},
		StrictRejections: true,
	})
	command.Env = []string{"PATH=" + os.Getenv("PATH")}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Empty(t, string(output))
}
