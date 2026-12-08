package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/testutil"
)

func TestBuiltinJobNeedsAugmentation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-job-needs-augmentation")
	compiler := NewCompiler()

	workflowContent := `---
on:
  issue_comment:
    types: [created]
  needs: [select_model]
engine: copilot
strict: false
safe-outputs:
  add-comment:
jobs:
  activation:
    needs: [select_model]
  agent:
    needs: [select_model]
  detection:
    needs: [select_model]
  safe_outputs:
    needs: [select_model]
  conclusion:
    needs: [select_model]
  select_model:
    runs-on: ubuntu-latest
    steps:
      - id: pick
        run: |
          echo "model=claude-sonnet-4.6" >> "$GITHUB_OUTPUT"
    outputs:
      model: ${{ steps.pick.outputs.model }}
---
Builtin job needs augmentation
`

	workflowFile := filepath.Join(tmpDir, "builtin-job-needs-augmentation.md")
	require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0644))
	require.NoError(t, compiler.CompileWorkflow(workflowFile))

	lockFile := filepath.Join(tmpDir, "builtin-job-needs-augmentation.lock.yml")
	lockBytes, err := os.ReadFile(lockFile)
	require.NoError(t, err)

	var lock map[string]any
	require.NoError(t, yaml.Unmarshal(lockBytes, &lock))
	jobs, ok := lock["jobs"].(map[string]any)
	require.True(t, ok)

	for _, jobName := range []string{"activation", "agent", "detection", "safe_outputs", "conclusion"} {
		job, ok := jobs[jobName].(map[string]any)
		require.True(t, ok, "expected %s job in compiled workflow", jobName)
		assert.Contains(t, job["needs"], "select_model", "%s should include jobs.%s.needs augmentation", jobName, jobName)
	}
}

func TestBuiltinJobNeedsAugmentationUnknownJob(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-job-needs-unknown")
	compiler := NewCompiler()

	workflowContent := `---
on:
  issue_comment:
    types: [created]
engine: copilot
strict: false
safe-outputs:
  add-comment:
jobs:
  detection:
    needs: [missing_job]
---
Builtin job needs augmentation validation
`

	workflowFile := filepath.Join(tmpDir, "builtin-job-needs-unknown.md")
	require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0644))

	err := compiler.CompileWorkflow(workflowFile)
	require.Error(t, err)
	require.ErrorContains(t, err, `jobs.detection.needs: unknown job "missing_job"`)
}

func TestRepoFactoryPublicationPattern(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "..", ".github", "aw", "repo-factory.md"))
	require.NoError(t, err)
	_, fragment, ok := strings.Cut(string(guide), "```yaml\n")
	require.True(t, ok)
	fragment, _, ok = strings.Cut(fragment, "\n```")
	require.True(t, ok)

	tmpDir := testutil.TempDir(t, "repo-factory-publication")
	workflowFile := filepath.Join(tmpDir, "labelops.md")
	content := "---\non: workflow_dispatch\nengine: pi\npermissions:\n  contents: read\n  copilot-requests: write\nnetwork: defaults\n" + fragment + "\n---\nImplement the authorized issue as a draft PR.\n"
	require.NoError(t, os.WriteFile(workflowFile, []byte(content), 0644))
	require.NoError(t, NewCompiler().CompileWorkflow(workflowFile))
	lockBytes, err := os.ReadFile(filepath.Join(tmpDir, "labelops.lock.yml"))
	require.NoError(t, err)
	var lock map[string]any
	require.NoError(t, yaml.Unmarshal(lockBytes, &lock))
	jobs := lock["jobs"].(map[string]any)
	agent := jobs["agent"].(map[string]any)
	recheck := jobs["publication_recheck"].(map[string]any)
	publication := jobs["safe_outputs"].(map[string]any)

	assert.Contains(t, agent["needs"], "admit")
	assert.Contains(t, recheck["needs"], "agent")
	assert.Contains(t, recheck["needs"], "detection")
	assert.Contains(t, publication["needs"], "publication_recheck")
	assert.Contains(t, recheck["if"], "needs.detection.result == 'success'")
	for _, job := range []map[string]any{agent, publication} {
		assert.Contains(t, job["if"], "github.run_attempt == 1")
		assert.Contains(t, job["if"], "format('{0}', github.run_attempt)")
	}
	assert.Contains(t, publication["if"], "needs.publication_recheck.result == 'success'")
	assert.Contains(t, publication["if"], "needs.publication_recheck.outputs.allowed == 'true'")
	assert.Contains(t, publication["if"], "needs.detection.result == 'success'")
	assert.Contains(t, publication["if"], "&&")
}
