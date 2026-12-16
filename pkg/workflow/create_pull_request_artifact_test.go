//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreatePullRequestArtifactCompilation(t *testing.T) {
	for _, tt := range []struct {
		name, config, wantError string
		staged                  bool
	}{
		{name: "defaults"},
		{name: "restricted preview", config: "    target: '*'\n    max: 5\n    allowed-types: [embedded_html]\n    staged: true\n", staged: true},
		{name: "disabled detection", config: "  threat-detection: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "disabled AI", config: "  threat-detection:\n    engine: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "over limit", config: "    max: 6\n", wantError: "max"},
		{name: "empty allowlist", config: "    allowed-types: []\n", wantError: "allowed-types"},
		{name: "unsupported type", config: "    allowed-types: [plan]\n", wantError: "allowed-types"},
		{name: "invalid target", config: "    target: 0\n", wantError: "target"},
		{name: "repository override", config: "    target-repo: org/other\n", wantError: "target-repo"},
		{name: "repository allowlist", config: "    allowed-repos: [org/other]\n", wantError: "allowed-repos"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "create-pull-request-artifact")
			path := filepath.Join(dir, "artifact.md")
			source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
safe-outputs:
  report-incomplete: false
  create-pull-request-artifact:
` + tt.config + `---
Attach a report to a pull request.
`
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			compiler := NewCompiler()
			err := compiler.CompileWorkflow(path)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 1, compiler.BatchReport().ExperimentalWarnings)
			lock, err := os.ReadFile(filepath.Join(dir, "artifact.lock.yml"))
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]struct {
					Needs       any
					Permissions map[string]string
					Outputs     map[string]string
				}
			}
			require.NoError(t, yaml.Unmarshal(lock, &compiled))
			assert.Contains(t, compiled.Jobs["safe_outputs"].Needs, "detection")
			assert.Equal(t, !tt.staged, compiled.Jobs["safe_outputs"].Permissions["pull-requests"] == "write")
			for _, job := range []string{"agent", "detection"} {
				assert.NotEqual(t, "write", compiled.Jobs[job].Permissions["pull-requests"])
			}
			assert.NotContains(t, compiled.Jobs["agent"].Outputs, "output")
			assert.Contains(t, string(lock), `GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "true"`)
			if tt.staged {
				assert.Contains(t, string(lock), `\"create_pull_request_artifact\":{\"allowed_types\":[\"embedded_html\"],\"max\":5,\"staged\":true,\"target\":\"*\"`)
				assert.Contains(t, string(lock), "Allowed artifact types: embedded_html.")
			} else {
				assert.Contains(t, string(lock), `\"create_pull_request_artifact\":{\"allowed_types\":[\"generic\",\"embedded_html\"],\"max\":1,\"target\":\"triggering\"`)
			}
		})
	}
}

func TestCreatePullRequestArtifactHostDetection(t *testing.T) {
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{CreatePullRequestArtifact: &CreatePullRequestArtifactConfig{}}}
	assert.Contains(t, buildPublishDetectionCandidateStep(data), "          GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: \"true\"\n")
}

func TestCreatePullRequestArtifactWildcard(t *testing.T) {
	cfg := &SafeOutputsConfig{CreatePullRequestArtifact: &CreatePullRequestArtifactConfig{Target: "*"}}
	const tool = "create_pull_request_artifact"
	assert.Equal(t, []string{"pull_request_number"}, computeRequiredFieldAdditions(cfg)[tool])
	assert.Nil(t, computeRepoParamForTool(tool, cfg))

	cfg.CreatePullRequestArtifact.AllowedTypes = []string{"embedded_html"}
	assert.ElementsMatch(t, []string{"pull_request_number", "artifact_type"}, computeRequiredFieldAdditions(cfg)[tool])
	prop := computePropertyInjections(cfg)[tool]["artifact_type"].(map[string]any)
	assert.Equal(t, []string{"embedded_html"}, prop["enum"])
}
