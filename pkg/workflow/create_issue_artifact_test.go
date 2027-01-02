//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateIssueArtifactCompilation(t *testing.T) {
	for _, tt := range []struct {
		name, options, config, wantError string
		wantWrite                        bool
	}{
		{name: "defaults", wantWrite: true},
		{name: "custom guardrails", options: "    max: 5\n    max-size: 32kb\n    allowed-types: [generic, plan]\n", wantWrite: true},
		{name: "staged", config: "    staged: true\n"},
		{name: "disabled", config: "  threat-detection: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "no AI engine", config: "  threat-detection:\n    engine: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "count above ceiling", options: "    max: 6\n", wantError: "max"},
		{name: "unknown type", options: "    allowed-types: [zip]\n", wantError: "allowed-types"},
		{name: "empty type allowlist", options: "    allowed-types: []\n", wantError: "allowed-types"},
		{name: "invalid size", options: "    max-size: 0mb\n", wantError: "max-size"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "create-issue-artifact")
			path := filepath.Join(dir, "artifact.md")
			source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
safe-outputs:
  report-incomplete: false
  create-issue-artifact:
    target: '*'
` + tt.options + tt.config + `---
Attach a report to an issue.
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
			assert.Equal(t, tt.wantWrite, compiled.Jobs["safe_outputs"].Permissions["issues"] == "write")
			assert.Contains(t, string(lock), `github-token: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}`)
			assert.NotEqual(t, "write", compiled.Jobs["detection"].Permissions["issues"])
			assert.NotContains(t, compiled.Jobs["agent"].Outputs, "output")
			assert.Contains(t, compiled.Jobs["agent"].Outputs, "output_types")
			assert.Contains(t, string(lock), "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT:")
			assert.NotContains(t, string(lock), "needs.agent.outputs.pr_artifact_images_requested != 'false'")
			if tt.options == "" {
				assert.Contains(t, string(lock), `\"create_issue_artifact\":{\"max\":1,\"max_size\":1048576`)
			} else {
				assert.Contains(t, string(lock), "Maximum 5 artifact(s) can be created.")
				assert.Contains(t, string(lock), "Maximum artifact body size: 32768 UTF-8 bytes.")
				assert.Contains(t, string(lock), "Allowed artifact types: generic, plan.")
				assert.Contains(t, string(lock), `\"create_issue_artifact\":{\"allowed_types\":[\"generic\",\"plan\"],\"max\":5,\"max_size\":32768`)
			}
		})
	}
}

func TestUpdateIssueArtifactDetectionEvidence(t *testing.T) {
	config := &SafeOutputsConfig{UpdateIssues: &UpdateIssuesConfig{}}
	assert.Equal(t, actions.Literal("true"), buildPublishDetectionCandidateStep(config).Env["GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT"])
	zero := 0
	config.UpdateIssues.MaxIssueArtifacts = &zero
	assert.Contains(t, buildPublishDetectionCandidateStep(config).Env, "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT")
	config = &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}}
	assert.Equal(t, actions.Literal("true"), buildPublishDetectionCandidateStep(config).Env["GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT"])
	config.CreateIssues.MaxIssueArtifacts = &zero
	assert.Contains(t, buildPublishDetectionCandidateStep(config).Env, "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT")
}
