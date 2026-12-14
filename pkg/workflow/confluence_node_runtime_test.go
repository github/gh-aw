//go:build !integration

package workflow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func confluenceNodeCommand(t *testing.T, file string, payload any) []byte {
	t.Helper()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required for bundled Confluence runtime tests")
	}
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	input, err := json.Marshal(payload)
	require.NoError(t, err)
	command := nodejstest.Command(t, file, runtime)
	command.Env = []string{}
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	return output
}

func TestConfluenceBundledNodeCompilation(t *testing.T) {
	compiler, data, path, err := confluencePublicWorkflow(t, confluencePublicImport, confluencePublicSelections)
	require.NoError(t, err)
	require.NotContains(t, data.Tools.ToMap(), "connector-confluence")
	tool := data.Tools.ToMap()["confluence"].(map[string]any)
	require.Equal(t, "node", tool["entrypoint"])
	require.Equal(t, []string{"get-page"}, data.Connectors.Resolved["confluence"].Agent.ToolNames())
	require.Contains(t, fmt.Sprint(tool["entrypointArgs"]), "/actions/connector_runtime.cjs serve")
	for operation, qualified := range map[string]string{
		"create-runbook": "confluence_create_runbook", "add-review-comment": "confluence_add_review_comment",
	} {
		script := data.SafeOutputs.Scripts["confluence-"+operation]
		require.NotNil(t, script)
		definition := generateCustomScriptToolDefinition("confluence-"+operation, script)
		require.Equal(t, strings.ReplaceAll(qualified, "_", "-"), definition["name"])
		schema := definition["inputSchema"].(map[string]any)
		require.Equal(t, false, schema["additionalProperties"])
		properties := schema["properties"].(map[string]any)
		require.Contains(t, properties, "cloud-id")
		require.NotContains(t, properties, "body")
		require.NotContains(t, properties, "title")
		require.Contains(t, script.Script, "spawnSync(process.execPath")
		require.Contains(t, script.Script, "'actions', 'connector_runtime.cjs'")
		wrapped := generateSafeOutputScriptContent("confluence-"+operation, script)
		confluenceNodeCommand(t, nodejstest.Fixture(t, "confluence_node_runtime_confluence_bundled_node_compilation.cjs"), wrapped)
	}
	output, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, output, "confluence_create_runbook")
	require.Contains(t, output, "confluence_add_review_comment")
	for _, removed := range []string{"connector_10_confluence_", "connector-confluence", "Build connector runtime", "go build", "get-confluence-page", "CONFLUENCE_CONTEXT"} {
		require.NotContains(t, output, removed)
	}
}

func TestConfluenceBundledNodeSafeOutputs(t *testing.T) {
	_, data, _, err := confluencePublicWorkflow(t, confluencePublicImport, confluencePublicSelections)
	require.NoError(t, err)
	plan := data.Connectors.Resolved["confluence"].SafeOutputs
	encoded, err := plan.Encode()
	require.NoError(t, err)
	for _, operation := range []string{"create-runbook", "add-review-comment"} {
		for _, staged := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/staged=%t", operation, staged), func(t *testing.T) {
				args := map[string]any{"cloud-id": confluenceFixtureCloudID}
				response := map[string]any{"id": "789", "version": map[string]int{"number": 1}}
				if operation == "create-runbook" {
					args["space-id"], args["parent-id"] = "123", "456"
					response["spaceId"], response["parentId"] = "123", "456"
				} else {
					args["page-id"], response["pageId"] = "456", "456"
				}
				expected, err := plan.PrepareSafeOutput(operation, args)
				require.NoError(t, err)
				output := confluenceNodeCommand(t, nodejstest.Fixture(t, "confluence_node_runtime_confluence_bundled_node_safe_outputs.cjs"), map[string]any{"encoded": encoded, "operation": operation, "args": args, "staged": staged, "response": response})
				if staged {
					want, err := json.Marshal(map[string]any{"staged": true, "request": expected})
					require.NoError(t, err)
					require.JSONEq(t, string(want), string(output))
				} else {
					var result connectors.Result
					require.NoError(t, json.Unmarshal(output, &result))
					require.True(t, result.Untrusted)
					want, err := json.Marshal(response)
					require.NoError(t, err)
					require.JSONEq(t, string(want), string(result.Data))
				}
			})
		}
	}
}

func TestConfluenceBundledNodeMCP(t *testing.T) {
	_, data, _, err := confluencePublicWorkflow(t, confluencePublicImport, "tools:\n  confluence: [get-page]\n")
	require.NoError(t, err)
	encoded, err := data.Connectors.Resolved["confluence"].Agent.Encode()
	require.NoError(t, err)
	response, err := os.ReadFile("../connectors/testdata/providers/confluence/pages-response.json")
	require.NoError(t, err)
	output := confluenceNodeCommand(t, nodejstest.Fixture(t, "confluence_node_runtime_confluence_bundled_node_mcp.cjs"), map[string]any{"encoded": encoded, "response": string(response)})
	require.Equal(t, "confluence/get-page", string(output))
}

func TestConfluenceBundledNodeResponseGuards(t *testing.T) {
	_, data, _, err := confluencePublicWorkflow(t, confluencePublicImport, "tools:\n  confluence: [get-page]\n")
	require.NoError(t, err)
	encoded, err := data.Connectors.Resolved["confluence"].Agent.Encode()
	require.NoError(t, err)
	fixture, err := os.ReadFile("../connectors/testdata/providers/confluence/pages-response.json")
	require.NoError(t, err)
	cases := []map[string]any{
		{"response": strings.ReplaceAll(string(fixture), `"456"`, `"999"`)},
		{"response": strings.ReplaceAll(string(fixture), `"123"`, `"999"`)},
		{"response": strings.ReplaceAll(string(fixture), `"storage"`, `"view"`)},
		{"response": `{"results":[]}`},
		{"response": string(fixture), "status": 429},
	}
	for _, size := range []int{65535, 65536, 65537} {
		cases = append(cases, map[string]any{
			"response": strings.Repeat(" ", size-len(fixture)) + string(fixture), "valid": size <= 65536,
		})
	}
	output := confluenceNodeCommand(t, nodejstest.Fixture(t, "confluence_node_runtime_confluence_bundled_node_response_guards.cjs"), map[string]any{"encoded": encoded, "cases": cases})
	require.Equal(t, strconv.Itoa(len(cases)), string(output))
}

func TestConfluenceBundledNodeDeniesBeforeCredentials(t *testing.T) {
	_, data, _, err := confluencePublicWorkflow(t, confluencePublicImport, confluencePublicSelections)
	require.NoError(t, err)
	encoded, err := data.Connectors.Resolved["confluence"].SafeOutputs.Encode()
	require.NoError(t, err)
	output := confluenceNodeCommand(t, nodejstest.Fixture(t, "confluence_node_runtime_confluence_bundled_node_denies_before_credentials.cjs"), map[string]string{"encoded": encoded})

	require.Equal(t, "denied", string(output))
}
