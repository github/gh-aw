//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreatePullRequestArtifactCompilation(t *testing.T) {
	for _, tt := range []struct {
		name, config, wantError string
		maxAttachmentsSize      int
		staged                  bool
	}{
		{name: "defaults", maxAttachmentsSize: 32 * 1024},
		{name: "maximum attachment size", config: "    max-attachments-size: 1mb\n", maxAttachmentsSize: 1024 * 1024},
		{name: "maximum attachment size in bytes", config: "    max-attachments-size: 1048576\n", maxAttachmentsSize: 1024 * 1024},
		{name: "restricted preview", config: "    target: '*'\n    max: 5\n    allowed-types: [embedded_html]\n    max-size: 1.5kb\n    allowed-extensions: [.html]\n    max-attachments-size: 1024\n    staged: true\n", maxAttachmentsSize: 1024, staged: true},
		{name: "oversized body", config: "    max-size: 33kb\n", wantError: "max-size"},
		{name: "fractional byte", config: "    max-size: 0.1kb\n", wantError: "max-size"},
		{name: "invalid attachment size", config: "    max-attachments-size: 0kb\n", wantError: "max-attachments-size"},
		{name: "oversized attachment", config: "    max-attachments-size: 1025kb\n", wantError: "max-attachments-size"},
		{name: "one byte over attachment limit", config: "    max-attachments-size: 1048577\n", wantError: "max-attachments-size"},
		{name: "too many attachments", config: "    max-attachments: 4\n", wantError: "max-attachments"},
		{name: "invalid extension", config: "    allowed-extensions: ['*.md']\n", wantError: "allowed-extensions"},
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
			assert.Contains(t, string(lock), "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT:")
			assert.NotContains(t, string(lock), "needs.agent.outputs.pr_artifact_images_requested != 'false'")
			if tt.staged {
				assert.Contains(t, string(lock), `\"create_pull_request_artifact\":{\"allowed_extensions\":[\".html\"],\"allowed_types\":[\"embedded_html\"],\"max\":5,\"max_attachments_size\":1024,\"max_size\":1536,\"staged\":true,\"target\":\"*\"`)
				assert.Contains(t, string(lock), "Allowed artifact types: embedded_html.")
				assert.Contains(t, string(lock), "Maximum artifact body size: 1536 UTF-8 bytes.")
				assert.NotContains(t, string(lock), "For Markdown PNG attachments")
				assert.Contains(t, string(lock), "Allowed file extensions: .html.")
			} else {
				assert.Contains(t, string(lock), fmt.Sprintf(`\"create_pull_request_artifact\":{\"allowed_types\":[\"generic\",\"embedded_html\"],\"max\":1,\"max_attachments_size\":%d,\"max_size\":32768,\"target\":\"triggering\"`, tt.maxAttachmentsSize))
				assert.Contains(t, string(lock), "For Markdown PNG attachments, pass each basename in attachments and reference it in content as ![description](filename.png).")
			}
		})
	}
}

func TestCreatePullRequestArtifactHostDetection(t *testing.T) {
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{CreatePullRequestArtifact: &CreatePullRequestArtifactConfig{}}}
	assert.Equal(t, actions.Literal("true"), buildPublishDetectionCandidateStep(data.SafeOutputs).Env["GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT"])

	maxArtifacts := 1
	data = &WorkflowData{SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{MaxArtifacts: &maxArtifacts}}}
	assert.Equal(t, actions.Literal("true"), buildPublishDetectionCandidateStep(data.SafeOutputs).Env["GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT"])

	data.SafeOutputs.CreatePullRequests.MaxArtifacts = new(int)
	assert.Contains(t, buildPublishDetectionCandidateStep(data.SafeOutputs).Env, "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT")
}

func TestCreatePullRequestArtifactWildcard(t *testing.T) {
	cfg := &SafeOutputsConfig{CreatePullRequestArtifact: &CreatePullRequestArtifactConfig{Target: "*"}}
	const tool = "create_pull_request_artifact"
	assert.Equal(t, []string{"pull_request_number"}, safeoutputs.NewToolsMeta(cfg).RequiredFieldAdditions[tool])
	assert.Nil(t, safeoutputs.ComputeRepoParamForTool(tool, cfg))

	cfg.CreatePullRequestArtifact.AllowedTypes = []string{"embedded_html"}
	assert.ElementsMatch(t, []string{"pull_request_number", "artifact_type"}, safeoutputs.NewToolsMeta(cfg).RequiredFieldAdditions[tool])
	prop := safeoutputs.NewToolsMeta(cfg).PropertyInjections[tool]["artifact_type"].(map[string]any)
	assert.Equal(t, []string{"embedded_html"}, prop["enum"])
}

func TestCreatePullRequestInlineArtifactsCompilation(t *testing.T) {
	for _, tt := range []struct {
		name, config, extra, wantError, wantConfig, wantConstraint string
	}{
		{name: "disabled by default", wantConfig: `\"max_artifacts\":0`, wantConstraint: "Pull request artifacts are disabled; omit artifacts."},
		{name: "opted in without artifact policy", config: "    max-artifacts: 1\n", wantConfig: `\"max_artifacts\":1`, wantConstraint: "Maximum 1 pull request artifact(s) can be published per pull request via artifacts."},
		{name: "opted in with artifact policy", config: "    max-artifacts: 1\n", extra: "  create-pull-request-artifact:\n    allowed-types: [generic]\n    allowed-extensions: [.md]\n    max-size: 1kb\n    max-attachments-size: 1kb\n", wantConfig: `\"max_artifacts\":1`, wantConstraint: "Maximum 1 pull request artifact(s) can be published per pull request via artifacts."},
		{name: "disabled", config: "    max-artifacts: 0\n", wantConfig: `\"max_artifacts\":0`, wantConstraint: "Pull request artifacts are disabled; omit artifacts."},
		{name: "disabled detection", config: "    max-artifacts: 1\n", extra: "  threat-detection: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "disabled AI", config: "    max-artifacts: 1\n", extra: "  threat-detection:\n    engine: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "over limit", config: "    max-artifacts: 6\n", wantError: "max-artifacts"},
		{name: "negative", config: "    max-artifacts: -1\n", wantError: "max-artifacts"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "create-pull-request-inline-artifacts")
			path := filepath.Join(dir, "pr.md")
			source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
safe-outputs:
  create-pull-request:
` + tt.config + tt.extra + `---
Open a pull request.
`
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			err := NewCompiler().CompileWorkflow(path)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			lock, err := os.ReadFile(filepath.Join(dir, "pr.lock.yml"))
			require.NoError(t, err)
			assert.Contains(t, string(lock), tt.wantConfig)
			assert.Contains(t, string(lock), tt.wantConstraint)
			var compiled struct {
				Jobs map[string]struct {
					Outputs map[string]string
				}
			}
			require.NoError(t, yaml.Unmarshal(lock, &compiled))
			if strings.Contains(tt.config, "max-artifacts: 1") {
				assert.Contains(t, string(lock), "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT:")
				assert.NotContains(t, string(lock), "needs.agent.outputs.pr_artifact_images_requested != 'false'")
				assert.NotContains(t, compiled.Jobs["agent"].Outputs, "output")
			} else {
				assert.Contains(t, string(lock), "GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT")
				assert.Contains(t, compiled.Jobs["agent"].Outputs, "output")
			}
			if tt.name == "opted in with artifact policy" {
				assert.Contains(t, string(lock), `\"artifact_policy\":{\"allowed_extensions\":[\".md\"],\"allowed_types\":[\"generic\"],\"max_attachments_size\":1024,\"max_size\":1024}`)
			}
		})
	}
}
