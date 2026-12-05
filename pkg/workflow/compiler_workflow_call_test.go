//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInheritWorkflowCallModelDefault(t *testing.T) {
	for _, tc := range []struct {
		name          string
		model         string
		importedModel string
		input         string
		trigger       string
		wantDefault   any
		wantPresent   bool
	}{
		{"direct reference", "${{ inputs.model }}", "copilot/gpt-6-luna", "type: string", "workflow_call", "copilot/gpt-6-luna", true},
		{"bracket reference", "${{ inputs['model'] }}", "copilot/gpt-6-luna", "type: string", "workflow_call", "copilot/gpt-6-luna", true},
		{"case-insensitive reference", "${{ inputs.MODEL }}", "copilot/gpt-6-luna", "type: string", "workflow_call", "copilot/gpt-6-luna", true},
		{"case-insensitive bracket reference", "${{ inputs['MODEL'] }}", "copilot/gpt-6-luna", "type: string", "workflow_call", "copilot/gpt-6-luna", true},
		{"case-insensitive explicit empty default", "${{ inputs.MODEL }}", "copilot/gpt-6-luna", "type: string\n        default: ''", "workflow_call", "", true},
		{"explicit default", "${{ inputs.model }}", "copilot/gpt-6-luna", "type: string\n        default: explicit-model", "workflow_call", "explicit-model", true},
		{"explicit empty default", "${{ inputs.model }}", "copilot/gpt-6-luna", "type: string\n        default: ''", "workflow_call", "", true},
		{"explicit null default", "${{ inputs.model }}", "copilot/gpt-6-luna", "type: string\n        default: null", "workflow_call", nil, true},
		{"no imported model", "${{ inputs.model }}", "", "type: string", "workflow_call", nil, false},
		{"blank imported model", "${{ inputs.model }}", "  ", "type: string", "workflow_call", nil, false},
		{"dynamic imported model", "${{ inputs.model }}", "${{ vars.MODEL }}", "type: string", "workflow_call", nil, false},
		{"interpolated imported model", "${{ inputs.model }}", "copilot/${{ vars.MODEL }}", "type: string", "workflow_call", nil, false},
		{"compound reference", "${{ inputs.model || 'fallback' }}", "copilot/gpt-6-luna", "type: string", "workflow_call", nil, false},
		{"interpolated reference", "prefix-${{ inputs.model }}", "copilot/gpt-6-luna", "type: string", "workflow_call", nil, false},
		{"literal model", "copilot/gpt-6-luna", "copilot/gpt-6-luna", "type: string", "workflow_call", nil, false},
		{"other context", "${{ vars.model }}", "copilot/gpt-6-luna", "type: string", "workflow_call", nil, false},
		{"undeclared input", "${{ inputs.other }}", "copilot/gpt-6-luna", "type: string", "workflow_call", nil, false},
		{"non-string input", "${{ inputs.model }}", "copilot/gpt-6-luna", "type: boolean", "workflow_call", nil, false},
		{"dispatch unchanged", "${{ inputs.model }}", "copilot/gpt-6-luna", "type: string", "workflow_dispatch", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var frontmatter map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(fmt.Sprintf("on:\n  %s:\n    inputs:\n      model:\n        %s\n", tc.trigger, tc.input)), &frontmatter))
			inheritWorkflowCallModelDefault(frontmatter, tc.model, tc.importedModel)
			trigger, ok := extractOnTriggerMap(frontmatter, tc.trigger)
			require.True(t, ok)
			inputs := trigger["inputs"].(map[string]any)
			input := inputs["model"].(map[string]any)
			value, present := input["default"]
			assert.Equal(t, tc.wantPresent, present)
			assert.Equal(t, tc.wantDefault, value)
			assert.Len(t, inputs, 1, "inheritance must not create inputs")
		})
	}
}

func TestInheritWorkflowCallModelDefaultAmbiguousInput(t *testing.T) {
	var frontmatter map[string]any
	require.NoError(t, yaml.Unmarshal([]byte("on:\n  workflow_call:\n    inputs:\n      model:\n        type: string\n      MODEL:\n        type: string\n"), &frontmatter))
	inheritWorkflowCallModelDefault(frontmatter, "${{ inputs.model }}", "copilot/gpt-6-luna")
	trigger, ok := extractOnTriggerMap(frontmatter, "workflow_call")
	require.True(t, ok)
	inputs := trigger["inputs"].(map[string]any)
	assert.NotContains(t, inputs["model"].(map[string]any), "default")
	assert.NotContains(t, inputs["MODEL"].(map[string]any), "default")
}

func TestWorkflowCallImportedModelDefaultEndToEnd(t *testing.T) {
	for _, tc := range []struct {
		name        string
		inputName   string
		model       string
		defaultYAML string
		want        string
	}{
		{"model input", "model", "${{ inputs.model }}", "", ""},
		{"custom input", "agent-model", "${{ inputs['agent-model'] }}", "", ""},
		{"case-insensitive input", "model", "${{ inputs.MODEL }}", "", ""},
		{"case-insensitive bracket input", "agent-model", "${{ inputs['AGENT-MODEL'] }}", "", ""},
		{"explicit default", "model", "${{ inputs.model }}", "        default: copilot/gpt-6-luna\n", "copilot/gpt-6-luna"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "workflow-call-model-default")
			fragment := filepath.Join(dir, "defaults.md")
			require.NoError(t, os.WriteFile(filepath.Join(dir, "later.md"), []byte("---\nmodel: copilot/gpt-6-luna\n---\n"), 0644))
			source := fmt.Sprintf(`---
on:
  workflow_call:
    inputs:
      %s:
        type: string
%sengine:
  id: copilot
  model: %s
imports:
  - defaults.md
  - later.md
strict: false
---
Test model override.
`, tc.inputName, tc.defaultYAML, tc.model)
			file := filepath.Join(dir, "test.md")
			require.NoError(t, os.WriteFile(file, []byte(source), 0644))
			for _, imported := range []string{"copilot/gpt-6-luna", "copilot/gpt-6.1-sol"} {
				require.NoError(t, os.WriteFile(fragment, []byte("---\nmodel: "+imported+"\n---\n"), 0644))
				compiler := NewCompiler()
				data, err := compiler.ParseWorkflowFile(file)
				require.NoError(t, err)
				require.NotNil(t, data.EngineConfig.ModelRouting)
				assert.Equal(t, tc.model, data.EngineConfig.ModelRouting.selector, "runtime binding must remain intact")
				output, _, _, err := compiler.generateYAML(data, file)
				require.NoError(t, err)
				var compiled map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
				trigger, ok := extractOnTriggerMap(compiled, "workflow_call")
				require.True(t, ok)
				input := trigger["inputs"].(map[string]any)[tc.inputName].(map[string]any)
				want := tc.want
				if want == "" {
					want = imported
				}
				assert.Equal(t, want, input["default"])
				content, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.Equal(t, source, string(content), "compilation must not rewrite the source")
			}
		})
	}
}

func TestInjectWorkflowCallOutputs(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name            string
		onSection       string
		safeOutputs     *SafeOutputsConfig
		expectContains  []string
		expectAbsent    []string
		expectUnchanged bool
	}{
		{
			name: "no workflow_call - no injection",
			onSection: `"on":
  push:
  workflow_dispatch:`,
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectUnchanged: true,
		},
		{
			name: "nil safe outputs - no injection",
			onSection: `"on":
  workflow_call:`,
			safeOutputs:     nil,
			expectUnchanged: true,
		},
		{
			name: "empty SafeOutputsConfig - no injection",
			onSection: `"on":
  workflow_call:`,
			safeOutputs:     &SafeOutputsConfig{},
			expectUnchanged: true,
		},
		{
			name: "workflow_call with create-issue outputs",
			onSection: `"on":
  workflow_call:
  workflow_dispatch:`,
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectContains: []string{
				"workflow_call:",
				"outputs:",
				"created_issue_number:",
				"created_issue_url:",
				"jobs.safe_outputs.outputs.created_issue_number",
				"jobs.safe_outputs.outputs.created_issue_url",
			},
		},
		{
			name: "workflow_call with create-pull-request outputs",
			onSection: `"on":
  workflow_call:`,
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{},
			},
			expectContains: []string{
				"created_pr_number:",
				"created_pr_url:",
				"jobs.safe_outputs.outputs.created_pr_number",
				"jobs.safe_outputs.outputs.created_pr_url",
			},
			expectAbsent: []string{
				"created_issue_number:",
			},
		},
		{
			name: "workflow_call with add-comment outputs",
			onSection: `"on":
  workflow_call:`,
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{},
			},
			expectContains: []string{
				"comment_id:",
				"comment_url:",
				"jobs.safe_outputs.outputs.comment_id",
				"jobs.safe_outputs.outputs.comment_url",
			},
		},
		{
			name: "workflow_call with push-to-pull-request-branch outputs",
			onSection: `"on":
  workflow_call:`,
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{},
			},
			expectContains: []string{
				"push_commit_sha:",
				"push_commit_url:",
				"jobs.safe_outputs.outputs.push_commit_sha",
				"jobs.safe_outputs.outputs.push_commit_url",
			},
		},
		{
			name: "workflow_call with multiple safe output types",
			onSection: `"on":
  workflow_call:
  issues:
    types: [opened]`,
			safeOutputs: &SafeOutputsConfig{
				CreateIssues:       &CreateIssuesConfig{},
				CreatePullRequests: &CreatePullRequestsConfig{},
				AddComments:        &AddCommentsConfig{},
			},
			expectContains: []string{
				"created_issue_number:",
				"created_issue_url:",
				"created_pr_number:",
				"created_pr_url:",
				"comment_id:",
				"comment_url:",
			},
		},
		{
			name: "workflow_call with no relevant safe output types",
			onSection: `"on":
  workflow_call:`,
			safeOutputs: &SafeOutputsConfig{
				AssignToAgent: &AssignToAgentConfig{},
			},
			expectUnchanged: true,
		},
		{
			name: "schedule sequence stays indented and cron stays quoted",
			onSection: `"on":
  schedule:
    - cron: "0 0 */2 * *"
  workflow_call:`,
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectContains: []string{
				"  schedule:\n    - cron: \"0 0 */2 * *\"",
			},
			expectAbsent: []string{
				"  schedule:\n  - cron:",
				"- cron: 0 0",
			},
		},
		{
			name: "user-defined outputs are preserved when merged",
			onSection: `"on":
  workflow_call:
    outputs:
      my_custom_output:
        description: Custom output
        value: ${{ jobs.my_job.outputs.my_value }}`,
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectContains: []string{
				"my_custom_output:",
				"created_issue_number:",
				"created_issue_url:",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := compiler.injectWorkflowCallOutputs(tt.onSection, tt.safeOutputs)

			if tt.expectUnchanged {
				assert.Equal(t, tt.onSection, result, "on section should be unchanged")
				return
			}

			require.NotEmpty(t, result, "result should not be empty")

			for _, expected := range tt.expectContains {
				assert.Contains(t, result, expected,
					"expected result to contain %q", expected)
			}
			for _, absent := range tt.expectAbsent {
				assert.NotContains(t, result, absent,
					"expected result NOT to contain %q", absent)
			}
		})
	}
}

func TestBuildWorkflowCallOutputsMap(t *testing.T) {
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
		expectKeys  []string
		absentKeys  []string
	}{
		{
			name:        "create-issue adds 2 outputs",
			safeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}},
			expectKeys:  []string{"created_issue_number", "created_issue_url"},
			absentKeys:  []string{"created_pr_number", "comment_id", "push_commit_sha"},
		},
		{
			name:        "create-pull-request adds 2 outputs",
			safeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}},
			expectKeys:  []string{"created_pr_number", "created_pr_url"},
			absentKeys:  []string{"created_issue_number"},
		},
		{
			name:        "add-comment adds 2 outputs",
			safeOutputs: &SafeOutputsConfig{AddComments: &AddCommentsConfig{}},
			expectKeys:  []string{"comment_id", "comment_url"},
		},
		{
			name:        "push-to-pull-request-branch adds 2 outputs",
			safeOutputs: &SafeOutputsConfig{PushToPullRequestBranch: &PushToPullRequestBranchConfig{}},
			expectKeys:  []string{"push_commit_sha", "push_commit_url"},
		},
		{
			name:        "no relevant types returns empty map",
			safeOutputs: &SafeOutputsConfig{AssignToAgent: &AssignToAgentConfig{}},
			absentKeys:  []string{"created_issue_number", "created_pr_number", "comment_id", "push_commit_sha"},
		},
		{
			name: "multiple types produce all outputs",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues:            &CreateIssuesConfig{},
				CreatePullRequests:      &CreatePullRequestsConfig{},
				AddComments:             &AddCommentsConfig{},
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{},
			},
			expectKeys: []string{
				"created_issue_number", "created_issue_url",
				"created_pr_number", "created_pr_url",
				"comment_id", "comment_url",
				"push_commit_sha", "push_commit_url",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := buildWorkflowCallOutputsMap(tt.safeOutputs)

			for _, key := range tt.expectKeys {
				entry, ok := result[key]
				assert.True(t, ok, "expected key %q in outputs map", key)
				assert.NotEmpty(t, entry.Description, "description for %q should not be empty", key)
				assert.NotEmpty(t, entry.Value, "value for %q should not be empty", key)
				assert.Contains(t, entry.Value, "jobs.safe_outputs.outputs.",
					"value for %q should reference safe_outputs job", key)
			}
			for _, key := range tt.absentKeys {
				_, ok := result[key]
				assert.False(t, ok, "key %q should not be in outputs map", key)
			}
		})
	}
}

// TestWorkflowCallOutputsEndToEnd tests that compiling a workflow with workflow_call + safe-outputs
// produces the correct on.workflow_call.outputs section in the compiled YAML.
func TestWorkflowCallOutputsEndToEnd(t *testing.T) {
	workflowContent := `---
on:
  workflow_call:
  workflow_dispatch:
engine: copilot
safe-outputs:
  create-issue:
    title-prefix: "[ai] "
  add-comment:
    max: 1
---

# Test Workflow

Create an issue and add a comment.
`

	tmpDir := testutil.TempDir(t, "workflow-call-outputs-test")
	testFile := filepath.Join(tmpDir, "test.md")
	err := os.WriteFile(testFile, []byte(workflowContent), 0644)
	require.NoError(t, err, "failed to write test file")

	compiler := NewCompiler()
	workflowData, err := compiler.ParseWorkflowFile(testFile)
	require.NoError(t, err, "failed to parse workflow file")

	yamlOutput, _, _, err := compiler.generateYAML(workflowData, testFile)
	require.NoError(t, err, "failed to generate YAML")

	// Verify workflow_call outputs section is present
	assert.Contains(t, yamlOutput, "workflow_call:", "should contain workflow_call trigger")
	assert.Contains(t, yamlOutput, "outputs:", "should contain outputs section")
	assert.Contains(t, yamlOutput, "GH_AW_ACTIVATION_CHECK_RUN_ID: ${{ job.check_run_id }}", "artifact names should bind to the activation execution, not the caller inputs")

	// Verify create-issue outputs
	assert.Contains(t, yamlOutput, "created_issue_number:", "should contain created_issue_number")
	assert.Contains(t, yamlOutput, "created_issue_url:", "should contain created_issue_url")
	assert.Contains(t, yamlOutput, "jobs.safe_outputs.outputs.created_issue_number", "should reference safe_outputs job created_issue_number")

	// Verify add-comment outputs
	assert.Contains(t, yamlOutput, "comment_id:", "should contain comment_id")
	assert.Contains(t, yamlOutput, "comment_url:", "should contain comment_url")

	// Verify safe_outputs job outputs contain the new individual outputs
	assert.Contains(t, yamlOutput, "created_issue_number: ${{ steps.process_safe_outputs.outputs.created_issue_number }}",
		"safe_outputs job should expose created_issue_number")
	assert.Contains(t, yamlOutput, "comment_id: ${{ steps.process_safe_outputs.outputs.comment_id }}",
		"safe_outputs job should expose comment_id")
}

func TestHasWorkflowCallTrigger(t *testing.T) {
	tests := []struct {
		name      string
		onSection string
		expected  bool
	}{
		{
			name: "workflow_call present in map format",
			onSection: `"on":
  workflow_call:`,
			expected: true,
		},
		{
			name: "workflow_call present with inputs",
			onSection: `"on":
  workflow_call:
    inputs:
      issue_number:
        required: true
        type: number`,
			expected: true,
		},
		{
			name: "workflow_call absent - push and workflow_dispatch only",
			onSection: `"on":
  push:
  workflow_dispatch:`,
			expected: false,
		},
		{
			name: "workflow_call with other triggers - issue_comment and workflow_call",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:`,
			expected: true,
		},
		{
			name:      "empty string",
			onSection: "",
			expected:  false,
		},
		{
			name: "workflow_dispatch only - not workflow_call",
			onSection: `"on":
  workflow_dispatch:`,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := hasWorkflowCallTrigger(tt.onSection)
			assert.Equal(t, tt.expected, result, "hasWorkflowCallTrigger() result mismatch for %q", tt.name)
		})
	}
}

// TestInjectWorkflowCallSecretsSection tests that secrets are correctly injected into
// the on.workflow_call.secrets section of the on: YAML string.
func TestInjectWorkflowCallSecretsSection(t *testing.T) {
	tests := []struct {
		name        string
		onSection   string
		secrets     []string
		wantContain []string
		wantAbsent  []string
		unchanged   bool
	}{
		{
			name: "injects secrets into workflow_call trigger",
			onSection: `"on":
  workflow_call:
    inputs:
      payload:
        type: string`,
			secrets:     []string{"MY_TOKEN", "ANOTHER_SECRET"},
			wantContain: []string{"MY_TOKEN", "ANOTHER_SECRET", "required: false"},
		},
		{
			name: "excludes GITHUB_TOKEN",
			onSection: `"on":
  workflow_call: {}`,
			secrets:     []string{"GITHUB_TOKEN", "MY_TOKEN"},
			wantContain: []string{"MY_TOKEN"},
			wantAbsent:  []string{"GITHUB_TOKEN"},
		},
		{
			name: "no-op when only GITHUB_TOKEN",
			onSection: `"on":
  workflow_call: {}`,
			secrets:   []string{"GITHUB_TOKEN"},
			unchanged: true,
		},
		{
			name: "no-op when no secrets",
			onSection: `"on":
  workflow_call: {}`,
			secrets:   []string{},
			unchanged: true,
		},
		{
			name: "no-op when no workflow_call trigger",
			onSection: `"on":
  workflow_dispatch: {}`,
			secrets:   []string{"MY_TOKEN"},
			unchanged: true,
		},
		{
			name: "user-defined secrets are preserved",
			onSection: `"on":
  workflow_call:
    secrets:
      USER_SECRET:
        required: true`,
			secrets:     []string{"AUTO_SECRET"},
			wantContain: []string{"USER_SECRET", "AUTO_SECRET"},
		},
		{
			name: "schedule sequence stays indented and cron stays quoted",
			onSection: `"on":
  schedule:
    - cron: "0 0 */2 * *"
  workflow_call: {}`,
			secrets:     []string{"MY_TOKEN"},
			wantContain: []string{"MY_TOKEN", "  schedule:\n    - cron: \"0 0 */2 * *\""},
			wantAbsent:  []string{"  schedule:\n  - cron:", "- cron: 0 0"},
		},
		{
			name:        "handles string shorthand on: workflow_call",
			onSection:   `"on": workflow_call`,
			secrets:     []string{"MY_TOKEN"},
			wantContain: []string{"MY_TOKEN", "required: false"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := injectWorkflowCallSecretsSection(tt.onSection, tt.secrets)
			if tt.unchanged {
				assert.Equal(t, tt.onSection, result, "on section should be unchanged")
				return
			}
			for _, want := range tt.wantContain {
				assert.Contains(t, result, want, "should contain %q", want)
			}
			for _, absent := range tt.wantAbsent {
				assert.NotContains(t, result, absent, "should not contain %q", absent)
			}
		})
	}
}

func TestWorkflowCallDynamicSecretSelectionRequiresExplicitBoundedNames(t *testing.T) {
	t.Parallel()
	directory := testutil.TempDir(t, "workflow-call-dynamic-secret-test")
	workflow := `---
on:
  workflow_call:
engine: copilot
steps:
  - name: Use computed secret
    env:
      SELECTED_SECRET: "${{ secrets[vars.SECRET_NAME] }}"
    run: echo "using secret"
---
Run the workflow.
`
	path := filepath.Join(directory, "dynamic-secret.md")
	require.NoError(t, os.WriteFile(path, []byte(workflow), 0644))
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)

	_, _, _, err = compiler.generateYAML(data, path)
	require.ErrorContains(t, err, "explicitly declared on.workflow_call.secrets names")
}

func TestWorkflowCallDynamicSecretSelectionIsInventoriedAndRedacted(t *testing.T) {
	t.Parallel()
	directory := testutil.TempDir(t, "workflow-call-dynamic-secret-inventory-test")
	workflow := `---
on:
  workflow_call:
    secrets:
      DEPLOY_TOKEN:
        required: false
engine: copilot
steps:
  - name: Use computed secret
    env:
      SELECTED_SECRET: "${{ secrets[vars.SECRET_NAME] }}"
    run: echo "using secret"
---
Run the workflow.
`
	path := filepath.Join(directory, "dynamic-secret.md")
	require.NoError(t, os.WriteFile(path, []byte(workflow), 0644))
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)

	yamlOutput, secrets, _, err := compiler.generateYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, secrets, "DEPLOY_TOKEN")
	require.Contains(t, yamlOutput, `GH_AW_DYNAMIC_SECRET_VALUE_0: "${{ secrets[vars.SECRET_NAME] }}"`)
	require.Contains(t, yamlOutput, "SECRET_DEPLOY_TOKEN: ${{ secrets.DEPLOY_TOKEN }}")
	require.Contains(t, yamlOutput, `"dynamic_secret_references":["sha256:`)
}
