//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func azureDevOpsMutationArguments(operation string) map[string]any {
	args := azureDevOpsConsumerArgs()
	switch operation {
	case "create-work-item":
		delete(args, "work-item")
		args["title"] = "literal ${{ text }} $(not-code)"
	case "update-work-item":
		args["title"] = "literal ${{ text }} $(not-code)"
	case "comment-on-work-item":
		args["text"] = "literal ${{ text }} $(not-code)"
	case "assign-work-item":
		args["assignee"] = "approved@example.invalid"
	}
	return args
}

func runAzureDevOpsNode(t *testing.T, file string, input any) {
	t.Helper()
	_, err := nodejs.Executable()
	require.NoError(t, err, "bundled Azure host checks require Node.js")
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	payload, err := json.Marshal(input)
	require.NoError(t, err)
	command := nodejstest.Program(t, nodejs.Program{
		File:             file,
		Args:             []string{runtime},
		StrictRejections: true,
	})
	command.Env = []string{"PATH=" + os.Getenv("PATH")}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Empty(t, string(output), "successful fixture checks must not log credentials or provider content")
}

func TestAzureDevOpsConnectorBundledNodeMutations(t *testing.T) {
	t.Parallel()
	_, data, _ := parseAzureDevOpsConsumer(t, azureDevOpsWriteSelection)
	plan := data.Connectors.Resolved["azure-devops"].SafeOutputs
	encoded, err := plan.Encode()
	require.NoError(t, err)
	var cases []map[string]any
	for _, operation := range plan.SafeOutputNames() {
		args := azureDevOpsMutationArguments(operation)
		request, err := plan.PrepareSafeOutput(operation, args)
		require.NoError(t, err)
		cases = append(cases, map[string]any{"operation": operation, "args": args, "request": request})
		field, limit := "title", 256
		if operation == "comment-on-work-item" {
			field, limit = "text", 4000
		}
		if operation == "create-work-item" || operation == "update-work-item" || operation == "comment-on-work-item" {
			unicodeArgs := azureDevOpsMutationArguments(operation)
			unicodeArgs[field] = strings.Repeat("\U0001f600", limit)
			request, err := plan.PrepareSafeOutput(operation, unicodeArgs)
			require.NoError(t, err)
			cases = append(cases, map[string]any{"operation": operation, "args": unicodeArgs, "request": request})
		}
	}
	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_connector_node_azure_devops_connector_bundled_node_mutations.cjs"), map[string]any{"plan": encoded, "cases": cases})
}

func TestAzureDevOpsConnectorBundledNodeResponseIdentity(t *testing.T) {
	t.Parallel()
	_, data, _ := parseAzureDevOpsConsumer(t, azureDevOpsWriteSelection)
	encoded, err := data.Connectors.Resolved["azure-devops"].SafeOutputs.Encode()
	require.NoError(t, err)
	args := map[string]any{}
	for _, operation := range []string{"update-work-item", "comment-on-work-item", "assign-work-item", "link-work-items"} {
		args[operation] = azureDevOpsMutationArguments(operation)
	}
	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_connector_node_azure_devops_connector_bundled_node_response_identity.cjs"), map[string]any{"plan": encoded, "args": args})
}

func TestAzureDevOpsConnectorBundledNodeMetadata(t *testing.T) {
	t.Parallel()
	_, data, _ := parseAzureDevOpsConsumer(t, "tools:\n  azure-devops: [azure-devops]\n")
	encoded, err := data.Connectors.Resolved["azure-devops"].Agent.Encode()
	require.NoError(t, err)
	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_connector_node_azure_devops_connector_bundled_node_metadata.cjs"), map[string]any{"plan": encoded})
}

func TestAzureDevOpsConnectorBundledNodeStagingCLI(t *testing.T) {
	t.Parallel()
	_, data, _ := parseAzureDevOpsConsumer(t, azureDevOpsWriteSelection)
	plan := data.Connectors.Resolved["azure-devops"].SafeOutputs
	encoded, err := plan.Encode()
	require.NoError(t, err)
	_, err = nodejs.Executable()
	require.NoError(t, err)
	for _, operation := range plan.SafeOutputNames() {
		t.Run(operation, func(t *testing.T) {
			args := azureDevOpsMutationArguments(operation)
			request, err := plan.PrepareSafeOutput(operation, args)
			require.NoError(t, err)
			expected, err := json.Marshal(map[string]any{"staged": true, "request": request})
			require.NoError(t, err)
			input, err := json.Marshal(args)
			require.NoError(t, err)
			command := nodejstest.Command(t, "../../actions/setup/js/connector_runtime.cjs", "invoke", "safe-output", operation, "--stage")

			command.Env = []string{"PATH=" + os.Getenv("PATH"), "GH_AW_CONNECTOR_PLAN=" + encoded}
			command.Stdin = strings.NewReader(string(input))
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			require.JSONEq(t, string(expected), string(output))
		})
	}
}
