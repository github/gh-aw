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

func TestCreateIssueArtifactCompilation(t *testing.T) {
	for _, tt := range []struct {
		name, config, wantError string
		wantWrite               bool
	}{
		{name: "live", wantWrite: true},
		{name: "staged", config: "    staged: true\n"},
		{name: "disabled", config: "  threat-detection: false\n", wantError: "requires threat detection with an AI engine enabled"},
		{name: "no AI engine", config: "  threat-detection:\n    engine: false\n", wantError: "requires threat detection with an AI engine enabled"},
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
    max-issue-artifact-size: 32kb
` + tt.config + `---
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
			assert.Equal(t, 1, compiler.GetExperimentalWarningCount())
			lock, err := os.ReadFile(filepath.Join(dir, "artifact.lock.yml"))
			require.NoError(t, err)

			var compiled struct {
				Jobs map[string]struct {
					Needs       any
					Permissions map[string]string
				}
			}
			require.NoError(t, yaml.Unmarshal(lock, &compiled))
			assert.Contains(t, compiled.Jobs["safe_outputs"].Needs, "detection")
			assert.Equal(t, tt.wantWrite, compiled.Jobs["safe_outputs"].Permissions["issues"] == "write")
			assert.NotEqual(t, "write", compiled.Jobs["detection"].Permissions["issues"])
			assert.Contains(t, string(lock), `GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "true"`)
			assert.Contains(t, string(lock), "Maximum artifact body size: 32768 UTF-8 bytes.")
			assert.Contains(t, string(lock), `\"create_issue_artifact\":{\"max\":1,\"max_issue_artifact_size\":32768`)
		})
	}
}
