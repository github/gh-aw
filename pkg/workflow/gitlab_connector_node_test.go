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

func gitLabNodeAssets(t *testing.T) string {
	t.Helper()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required to exercise the bundled GitLab connector host")
	}
	assets, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	return assets
}

//nolint:misspell // GitLab's JSON wire fields use noteable, not notable.
func TestGitLabConnectorBundledNodeStagingAndReads(t *testing.T) {
	assets := gitLabNodeAssets(t)
	source := strings.NewReplacer(
		`projects: ["42"]`, `projects: ["42", "43"]`,
		`merge-requests: ["7"]`, `merge-requests: ["7", "8"]`,
		`pipelines: ["900"]`, `pipelines: ["900", "901"]`,
	).Replace(gitLabConsumerSource(t,
		"tools:\n  gitlab: [get-merge-request, get-pipeline]\nsafe-outputs:\n  gitlab-add-merge-request-note:\n"))
	_, data, _, err := parseGitLabConsumer(t, source)
	require.NoError(t, err)
	agent, err := data.Connectors.Resolved["gitlab"].Agent.Encode()
	require.NoError(t, err)
	writer, err := data.Connectors.Resolved["gitlab"].SafeOutputs.Encode()
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{
		"agent": agent, "writer": writer, "mr": gitLabResponseFixture(t, "merge-request"),
		"pipeline": gitLabResponseFixture(t, "pipeline"), "note": gitLabResponseFixture(t, "note"),
	})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "gitlab_connector_node_gitlab_connector_bundled_node_staging_and_reads.cjs"), filepath.Join(assets, "connector_runtime.cjs"))
	command.Stdin = strings.NewReader(string(input))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Contains(t, string(output), "boundaries passed")
}

func TestGitLabConnectorGeneratedNodeHostStagesWithoutSecretsOrNetwork(t *testing.T) {
	assets := gitLabNodeAssets(t)
	root := t.TempDir()
	target := filepath.Join(root, "gh-aw", "actions")
	require.NoError(t, os.MkdirAll(target, 0700))
	for _, file := range []string{"connector_runtime.cjs", "connector_regex.cjs", "error_codes.cjs", "wire_shapes.cjs", "wire_shapes.schema.json"} {
		content, err := os.ReadFile(filepath.Join(assets, file))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(target, file), content, 0600))
	}
	for _, mode := range []string{"authored-staged", "forced-staged"} {
		t.Run(mode, func(t *testing.T) {
			selection := "safe-outputs:\n  gitlab-add-merge-request-note:\n"
			if mode == "authored-staged" {
				selection = "safe-outputs:\n  staged: true\n  gitlab-add-merge-request-note:\n"
			}
			compiler, data, path, err := parseGitLabConsumer(t, gitLabConsumerSource(t, selection))
			require.NoError(t, err)
			if mode == "forced-staged" {
				compiler.forceStaged = true
				data, err = compiler.ParseWorkflowFile(path)
				require.NoError(t, err)
			}
			lock, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			require.Contains(t, lock, "gitlab_add_merge_request_note")
			require.NotContains(t, lock, "${{ secrets.APPROVED_GITLAB_WRITER }}")
			for _, obsolete := range []string{"connector_6_gitlab", "Checkout trusted connector runtime", "Build trusted connector runtime", ".gh-aw-connector-runtime"} {
				require.NotContains(t, lock, obsolete)
			}
			script := data.SafeOutputs.Scripts["gitlab-add-merge-request-note"]
			require.NotNil(t, script)
			configuration, err := json.Marshal(map[string]any{
				"script": script.Script, "root": root, "assets": assets, "authored": mode == "authored-staged",
				"secret":  connectorCredentialEnvPrefix("gitlab") + "APPROVED_GITLAB_WRITER",
				"planEnv": connectorEnvPrefix("gitlab") + "PLAN", "plan": data.Connectors.Resolved["gitlab"].SafeOutputPlan,
			})
			require.NoError(t, err)
			command := nodejstest.Command(t, nodejstest.Fixture(t, "gitlab_connector_node_gitlab_connector_generated_node_host_stages_without_secrets_or_network.cjs"))
			command.Stdin = strings.NewReader(string(configuration))
			command.Env = []string{}
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			require.Contains(t, string(output), "without credentials or network")
		})
	}
}
