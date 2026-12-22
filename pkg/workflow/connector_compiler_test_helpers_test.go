//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func parseConnectorConsumer(t *testing.T, filename, source string) (*Compiler, *WorkflowData, string, error) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, ".github", "workflows", filename)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := NewCompiler(WithNoEmit(true), WithVersion("v0.0.0-1-gabcdef0"))
	compiler.gitRoot = root
	installConnectorTestSources(t, root)
	compiler.actionMode = ActionModeDev
	data, err := compiler.ParseWorkflowFile(path)
	return compiler, data, path, err
}

func connectorPhaseJobJSON(t *testing.T, output string) (agent, effects string) {
	t.Helper()
	var document struct {
		Jobs map[string]any `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(output), &document))
	require.NotEmpty(t, document.Jobs)
	agentJSON, err := json.Marshal(document.Jobs["agent"])
	require.NoError(t, err)
	effectsJSON, err := json.Marshal(document.Jobs["safe_outputs"])
	require.NoError(t, err)
	return string(agentJSON), string(effectsJSON)
}

// renameConnectorDeclaration rewrites the scenario's local declaration of
// provider to alias, optionally applying rewrite, to exercise renamed imports.
func renameConnectorDeclaration(t *testing.T, workflowPath, provider, alias string, rewrite func(string) string) {
	t.Helper()
	declarationPath := filepath.Join(filepath.Dir(workflowPath), "connectors", provider+".md")
	declaration, err := os.ReadFile(declarationPath)
	require.NoError(t, err)
	header := "\n  " + provider + ":\n"
	require.Contains(t, string(declaration), header)
	updated := strings.Replace(string(declaration), header, "\n  "+alias+":\n", 1)
	if rewrite != nil {
		rewritten := rewrite(updated)
		require.NotEqual(t, updated, rewritten, "declaration rewrite must apply")
		updated = rewritten
	}
	require.NoError(t, os.WriteFile(declarationPath, []byte(updated), 0600))
}

// runFederatedConnectorNode runs the shared azure-oidc federated runtime fixture
// for server/tool of config; input supplies endpoint, args, invalid, unselected
// and env (stored credentials that must never be sent).
func runFederatedConnectorNode(t *testing.T, config *WorkflowConnector, server, tool string, input map[string]any) {
	t.Helper()
	encoded, err := config.Agent.Encode()
	require.NoError(t, err)
	env, err := connectorEnv(config.Agent, config)
	require.NoError(t, err)
	socketKey := connectorAzureSocketPrefix + connectorAppSecret(config.Alias, "federated-reader")
	require.Contains(t, env, socketKey)
	payload := map[string]any{"plan": encoded, "socketKey": socketKey, "server": server, "tool": tool, "invalid": []map[string]any{}}
	for key, value := range input {
		payload[key] = value
	}
	encodedPayload, err := json.Marshal(payload)
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "azure_oidc_federated_connector_node_runtime.cjs"), runtime)
	command.Env = []string{}
	command.Stdin = strings.NewReader(string(encodedPayload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
