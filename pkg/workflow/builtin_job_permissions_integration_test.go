package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/testutil"
)

// TestBuiltinJobPermissionsAugmentation verifies that user-declared permissions under
// jobs.<built-in>.permissions (e.g. safe_outputs, conclusion) are merged additively into the
// compiled built-in jobs, so scopes such as id-token: write are retained in the lock file.
func TestBuiltinJobPermissionsAugmentation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-job-permissions-augmentation")
	compiler := NewCompiler()

	workflowContent := `---
on:
  issue_comment:
    types: [created]
engine: copilot
strict: false
permissions:
  contents: read
  id-token: write
safe-outputs:
  add-comment:
jobs:
  safe_outputs:
    permissions:
      id-token: write
      contents: read
      issues: write
  conclusion:
    permissions:
      id-token: write
      contents: read
      issues: write
---
Builtin job permissions augmentation
`

	workflowFile := filepath.Join(tmpDir, "builtin-job-permissions-augmentation.md")
	require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0644))
	require.NoError(t, compiler.CompileWorkflow(workflowFile))

	lockFile := filepath.Join(tmpDir, "builtin-job-permissions-augmentation.lock.yml")
	lockBytes, err := os.ReadFile(lockFile)
	require.NoError(t, err)

	var lock map[string]any
	require.NoError(t, yaml.Unmarshal(lockBytes, &lock))
	jobs, ok := lock["jobs"].(map[string]any)
	require.True(t, ok)

	for _, jobName := range []string{"safe_outputs", "conclusion"} {
		job, ok := jobs[jobName].(map[string]any)
		require.True(t, ok, "expected %s job in compiled workflow", jobName)
		perms, ok := job["permissions"].(map[string]any)
		require.True(t, ok, "expected %s permissions to be a map", jobName)
		assert.Equal(t, "write", perms["id-token"], "%s should retain id-token: write from jobs.%s.permissions", jobName, jobName)
	}
}

func TestConclusionJobPermissionsDerivedFromSafeOutputsIntegration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                 string
		safeOutputsConfig    string
		wantIssues           string
		wantActionsRead      bool
		wantPullRequestsRead bool
		wantDetection        bool
	}{
		{
			name: "report-failed-jobs default keeps issues write and actions read",
			safeOutputsConfig: `
  report-failure-as-issue: false
  report-incomplete: false
  noop:
    report-as-issue: false
  threat-detection: false
`,
			wantIssues:      "write",
			wantActionsRead: true,
		},
		{
			name: "report-failure-as-issue upgrades issues read to write",
			safeOutputsConfig: `
  report-failed-jobs: false
  report-failure-as-issue: true
  report-incomplete: false
  threat-detection: false
  create-project:
    target-owner: my-org
`,
			wantIssues:           "write",
			wantActionsRead:      true,
			wantPullRequestsRead: true,
		},
		{
			name: "detection reporting keeps issues write and session durations require actions read",
			safeOutputsConfig: `
  report-failed-jobs: false
  report-failure-as-issue: false
  report-incomplete: false
  noop:
    report-as-issue: false
  threat-detection: true
`,
			wantIssues:      "write",
			wantActionsRead: true,
			wantDetection:   true,
		},
		{
			name: "diagnostic-only workflow keeps detection without issues write",
			safeOutputsConfig: `
  create-issue: false
  report-failed-jobs: false
  report-failure-as-issue: false
  report-missing-tool: false
  report-missing-data: false
  report-incomplete:
    create-issue: false
  noop:
    report-as-issue: false
  threat-detection:
    report-as-issue: false
`,
			wantActionsRead: true,
			wantDetection:   true,
		},
		{
			name: "report-issues overrides reporting settings",
			safeOutputsConfig: `
  report-issues: false
  report-failed-jobs: true
  report-failure-as-issue: true
  report-missing-tool:
    create-issue: true
  report-incomplete:
    create-issue: true
  noop:
    report-as-issue: true
  threat-detection:
    report-as-issue: true
`,
			wantActionsRead: true,
			wantIssues:      "read",
			wantDetection:   true,
		},
		{
			name: "report-issues preserves absent issue and pull request permissions",
			safeOutputsConfig: `
  create-issue: false
  report-issues: false
`,
			wantActionsRead: true,
			wantDetection:   true,
		},
		{
			name: "safe output issue writes remain separate",
			safeOutputsConfig: `
  report-issues: false
  github-app:
    app-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_PRIVATE_KEY }}
  create-issue:
`,
			wantActionsRead: true,
			wantIssues:      "read",
			wantDetection:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			perms := compileConclusionPermissionsFromSafeOutputs(t, tc.safeOutputsConfig, tc.wantDetection)

			if tc.wantIssues == "" {
				assert.NotContains(t, perms, "issues")
			} else {
				assert.Equal(t, tc.wantIssues, perms["issues"])
			}

			if tc.wantActionsRead {
				assert.Equal(t, "read", perms["actions"])
			} else {
				assert.NotContains(t, perms, "actions")
			}
			if tc.wantPullRequestsRead {
				assert.Equal(t, "read", perms["pull-requests"])
			} else {
				assert.NotContains(t, perms, "pull-requests")
			}
		})
	}
}

func TestConclusionIssueReportingRejectsExplicitWrite(t *testing.T) {
	for _, permission := range []string{"write", "read"} {
		t.Run(permission, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "workflow.md")
			content := `---
on: workflow_dispatch
engine: copilot
strict: false
permissions:
  contents: read
safe-outputs:
  report-issues: false
jobs:
  conclusion:
    permissions:
      issues: ` + permission + `
---
Test.
`
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			err := NewCompiler().CompileWorkflow(path)
			if permission == "write" {
				require.ErrorContains(t, err, "report-issues: false")
				require.ErrorContains(t, err, "jobs.conclusion.permissions")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func compileConclusionPermissionsFromSafeOutputs(t *testing.T, safeOutputsConfig string, wantDetection bool) map[string]any {
	t.Helper()

	tmpDir := testutil.TempDir(t, "conclusion-permissions-integration")
	workflowFile := filepath.Join(tmpDir, "workflow.md")
	lockFile := filepath.Join(tmpDir, "workflow.lock.yml")

	workflowContent := `---
on:
  workflow_dispatch:
engine: copilot
strict: false
permissions:
  contents: read
safe-outputs:
` + strings.Trim(safeOutputsConfig, "\n") + `
---
Conclusion permissions integration fixture
`

	require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0644))

	compiler := NewCompiler()
	compiler.SetSkipValidation(false)
	require.NoError(t, compiler.CompileWorkflow(workflowFile))

	lockBytes, err := os.ReadFile(lockFile)
	require.NoError(t, err)

	var lock map[string]any
	require.NoError(t, yaml.Unmarshal(lockBytes, &lock))

	jobs, ok := lock["jobs"].(map[string]any)
	require.True(t, ok)
	_, hasDetection := jobs["detection"]
	assert.Equal(t, wantDetection, hasDetection, "detection job presence")

	conclusion, ok := jobs["conclusion"].(map[string]any)
	require.True(t, ok, "expected conclusion job in compiled workflow")

	env, ok := conclusion["env"].(map[string]any)
	require.True(t, ok)
	displayNames, ok := env["GH_AW_JOB_DISPLAY_NAMES"].(string)
	require.True(t, ok, "job display-name inventory must be a JSON string, not a YAML mapping")
	require.True(t, json.Valid([]byte(displayNames)))

	perms, ok := conclusion["permissions"].(map[string]any)
	require.True(t, ok, "expected conclusion permissions to be a map")
	parts := strings.SplitN(string(lockBytes), "\n  conclusion:\n", 2)
	require.Len(t, parts, 2)
	var conclusionLines []string
	for line := range strings.SplitSeq(parts[1], "\n") {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "    ") {
			break
		}
		conclusionLines = append(conclusionLines, line)
	}
	conclusionYAML := strings.Join(conclusionLines, "\n")
	if strings.Contains(safeOutputsConfig, "report-failed-jobs: true") {
		assert.NotContains(t, conclusionYAML, "Log detection run")
		assert.NotContains(t, conclusionYAML, "Report failed jobs")
		assert.Contains(t, conclusionYAML, `GH_AW_NOOP_REPORT_AS_ISSUE: "false"`)
		assert.Contains(t, conclusionYAML, `GH_AW_MISSING_TOOL_CREATE_ISSUE: "false"`)
		assert.Contains(t, conclusionYAML, `GH_AW_REPORT_INCOMPLETE_CREATE_ISSUE: "false"`)
		assert.Contains(t, conclusionYAML, `GH_AW_FAILURE_REPORT_AS_ISSUE: "false"`)
	}
	if strings.Contains(safeOutputsConfig, "github-app:") {
		assert.NotContains(t, conclusionYAML, "permission-issues: write")
		safeOutputs := jobs["safe_outputs"].(map[string]any)
		assert.Equal(t, "write", safeOutputs["permissions"].(map[string]any)["issues"])
	}
	if perms["issues"] == "write" {
		assert.Contains(t, conclusionYAML, "issues: write # Enabled by issue reporting, safe outputs, steering, work queues, reaction cleanup, or explicit job permissions.")
	} else {
		assert.NotContains(t, conclusionYAML, "issues: write # Enabled by issue reporting")
	}
	return perms
}
