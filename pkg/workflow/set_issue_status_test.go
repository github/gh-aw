//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetIssueStatusConfig(t *testing.T) {
	assert.Nil(t, new(safeOutputDecoder).parseSetIssueStatusConfig(map[string]any{}))
	config := new(safeOutputDecoder).parseSetIssueStatusConfig(map[string]any{"set-issue-status": nil})
	require.NotNil(t, config)
	assert.False(t, config.AllowClose)
	assert.False(t, config.AllowReopen)

	config = new(safeOutputDecoder).parseSetIssueStatusConfig(map[string]any{"set-issue-status": map[string]any{
		"allowed": []any{"In progress", 12}, "allow-close": true, "allow-reopen": true,
		"target": "*", "target-repo": "owner/repo", "allowed-repos": []any{"other/repo"},
		"required-labels": []any{"triaged"}, "required-title-prefix": "[work]", "max": 7,
	}})
	require.NotNil(t, config)
	assert.Equal(t, []any{"In progress", uint64(12)}, config.Allowed)
	assert.True(t, config.AllowClose)
	assert.True(t, config.AllowReopen)
	assert.Equal(t, "*", config.Target)
	assert.Equal(t, "owner/repo", config.TargetRepoSlug)
	assert.Equal(t, []string{"other/repo"}, config.AllowedRepos)
	assert.Equal(t, []string{"triaged"}, config.RequiredLabels)
	assert.Equal(t, "[work]", config.RequiredTitlePrefix)
	assert.Equal(t, "7", *config.Max)

	built := runtimeSafeOutputBuilder("set_issue_status")(&SafeOutputsConfig{SetIssueStatus: config})
	assert.Equal(t, true, built["allow_close"])
	assert.Equal(t, true, built["allow_reopen"])
	assert.Equal(t, config.Allowed, built["allowed"])
	assert.Equal(t, config.RequiredLabels, built["required_labels"])
	assert.Equal(t, config.AllowedRepos, built["allowed_repos"])
	assert.Equal(t, "owner/repo", built["target-repo"])
	assert.Nil(t, runtimeSafeOutputBuilder("set_issue_status")(&SafeOutputsConfig{}))
	defaults := runtimeSafeOutputBuilder("set_issue_status")(&SafeOutputsConfig{SetIssueStatus: &SetIssueStatusConfig{}})
	assert.Equal(t, false, defaults["allow_close"])
	assert.Equal(t, false, defaults["allow_reopen"])
	assert.NotContains(t, defaults, "allowed")
}

func TestSetIssueStatusRegistration(t *testing.T) {
	config := &SetIssueStatusConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("3")}}
	outputs := &SafeOutputsConfig{SetIssueStatus: config}
	assert.True(t, HasSafeOutputsEnabled(outputs))
	assert.True(t, hasNonBuiltinSafeOutputsEnabled(outputs))
	assert.Contains(t, computeEnabledToolNames(&WorkflowData{SafeOutputs: outputs}), "set_issue_status")
	assert.Equal(t, "set_issue_status", safeOutputFieldMapping["SetIssueStatus"])
	descriptor, ok := getSafeOutputHandlerByKey("set-issue-status")
	require.True(t, ok)
	assert.Equal(t, "SetIssueStatus", descriptor.StructField)
	assert.NotNil(t, descriptor.NewConfig())
	assert.Equal(t, permissions.NewIssuesWrite(), descriptor.PermissionBuilder(outputs))
	config.Staged = templatableBoolPtr("true")
	stagedPermissions := permissions.New()
	stagedPermissions.Set(PermissionIssues, PermissionRead)
	assert.Equal(t, stagedPermissions, descriptor.PermissionBuilder(outputs))
	config.Staged = nil

	var prompt strings.Builder
	for _, section := range buildSafeOutputsSections(diagnosticSink{}, outputs, nil, nil) {
		prompt.WriteString(section.Content)
	}
	assert.Contains(t, prompt.String(), "set_issue_status(max:3)")
	description := enhanceToolDescription("set_issue_status", "Set native status.", outputs)
	assert.Contains(t, description, "Closing an open issue")
	assert.Contains(t, description, "Reopening a closed issue")
	assert.Contains(t, description, "Maximum 3")

	for _, target := range []string{"", "triggering", "*", "42", "${{ inputs.issue }}"} {
		config.Target = target
		require.NoError(t, validateSafeOutputsTarget(outputs), target)
	}
	config.Target = "invalid"
	require.ErrorContains(t, validateSafeOutputsTarget(outputs), "set-issue-status")
	config.Target = ""
	config.Max = strPtr("0")
	assert.Error(t, validateSafeOutputsMax(outputs))
}

func TestCreateIssuePlanningStatusConfig(t *testing.T) {
	for _, status := range []any{"In progress", 12} {
		config := new(safeOutputDecoder).parseCreateIssuesConfig(map[string]any{"create-issue": map[string]any{
			"planning-status": status, "allowed-statuses": []any{"In progress", 12},
		}})
		require.NotNil(t, config)
		require.NotNil(t, config.PlanningStatus)
		require.Len(t, config.AllowedStatuses, 2)
		built := runtimeSafeOutputBuilder("create_issue")(&SafeOutputsConfig{CreateIssues: config})
		assert.Equal(t, config.PlanningStatus, built["planning_status"])
		assert.Equal(t, config.AllowedStatuses, built["allowed_statuses"])
		description := enhanceToolDescription("create_issue", "Create issue.", &SafeOutputsConfig{CreateIssues: config})
		assert.Contains(t, description, "Default native planning status:")
		assert.Contains(t, description, "backlog, planned, or started")
	}
	built := runtimeSafeOutputBuilder("create_issue")(&SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}})
	assert.NotContains(t, built, "planning_status")
	assert.NotContains(t, built, "allowed_statuses")
}

func TestSetIssueStatusToolContract(t *testing.T) {
	var tools []struct {
		Name        string `json:"name"`
		InputSchema struct {
			Required   []string                  `json:"required"`
			Properties map[string]map[string]any `json:"properties"`
		} `json:"inputSchema"`
	}
	require.NoError(t, decodeSafeOutputsToolsJSON(&tools))
	found := map[string]bool{}
	for _, tool := range tools {
		switch tool.Name {
		case "set_issue_status":
			found[tool.Name] = true
			assert.Equal(t, []string{"status"}, tool.InputSchema.Required)
			assert.Equal(t, []any{"string", "integer"}, tool.InputSchema.Properties["status"]["type"])
			assert.Equal(t, "integer", tool.InputSchema.Properties["duplicate_of"]["type"])
			assert.NotContains(t, tool.InputSchema.Properties, "suggest")
		case "create_issue":
			found[tool.Name] = true
			assert.Equal(t, []any{"string", "integer"}, tool.InputSchema.Properties["planning_status"]["type"])
		case "update_issue":
			found[tool.Name] = true
			assert.Equal(t, []any{"open", "closed"}, tool.InputSchema.Properties["status"]["enum"])
		}
	}
	assert.Len(t, found, 3)
	assert.True(t, safeoutputs.ValidationConfig["set_issue_status"].Fields["status"].StringOrInteger)
	assert.True(t, safeoutputs.ValidationConfig["create_issue"].Fields["planning_status"].StringOrInteger)
}

func TestCompileSetIssueStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: issues
engine: copilot
safe-outputs:
  set-issue-status:
    allowed: [Backlog, 12]
    target: "*"
    required-labels: [triaged]
    github-app:
      app-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_PRIVATE_KEY }}
  create-issue:
    planning-status: Backlog
    allowed-statuses: [Backlog, 12]
---
Triage issues using native planning status.
`), 0600))
	compiler := NewCompiler(WithVersion("1.0.0"))
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.NotNil(t, data.SafeOutputs.SetIssueStatus)
	assert.NotNil(t, data.SafeOutputs.SetIssueStatus.GitHubApp)
	compiled, _, _, err := compiler.generateYAML(data, path)
	require.NoError(t, err)
	assert.Contains(t, compiled, "set_issue_status")
	assert.Contains(t, compiled, "issues: write")
	assert.Contains(t, compiled, "planning_status")
	var config map[string]any
	bytes, err := json.Marshal(runtimeSafeOutputBuilder("set_issue_status")(data.SafeOutputs))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(bytes, &config))
	assert.Equal(t, false, config["allow_close"])
	assert.Equal(t, false, config["allow_reopen"])
}

func TestCompileDraftIssueStatus(t *testing.T) {
	const feature = "features:\n  draft-issues: true\n"
	const draftPolicy = "  create-issue:\n    draft: true\n"
	const draftCreateAllowlist = "  create-issue:\n    allowed-statuses: [Draft]\n"
	const draftUpdateAllowlist = "  set-issue-status:\n    allowed: [Draft, Todo]\n"
	for _, tt := range []struct {
		name, features, outputs, wantError string
	}{
		{"enabled", feature, draftPolicy + draftUpdateAllowlist, ""},
		{"normal statuses", "", "  create-issue:\n    planning-status: Todo\n  set-issue-status:\n", ""},
		{"draft false without opt-in", "", "  create-issue:\n    draft: false\n  set-issue-status:\n", ""},
		{"missing flag", "", draftPolicy, "safe-outputs.create-issue.draft: Draft requires features.draft-issues: true"},
		{"former flag", "features:\n  issues-draft: true\n", draftPolicy, "safe-outputs.create-issue.draft: Draft requires features.draft-issues: true"},
		{"disabled flag", "features:\n  draft-issues: false\n", draftCreateAllowlist, "safe-outputs.create-issue.allowed-statuses: Draft requires features.draft-issues: true"},
		{"environment is not an opt-in", "", draftUpdateAllowlist, "safe-outputs.set-issue-status.allowed: Draft requires features.draft-issues: true"},
		{"string value", "features:\n  draft-issues: 'true'\n", draftPolicy, "draft-issues"},
		{"conflicting status", feature, draftPolicy + "    planning-status: Todo\n", "safe-outputs.create-issue.planning-status conflicts with draft: true"},
		{"conflicting non-draft policy", feature, "  create-issue:\n    draft: false\n    planning-status: ' dRaFt '\n", "safe-outputs.create-issue.planning-status conflicts with draft: false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "environment is not an opt-in" {
				t.Setenv("GH_AW_FEATURES", "draft-issues")
			}
			compiler := NewCompiler(WithVersion("1.0.0"))
			path := filepath.Join(t.TempDir(), "status.md")
			source := "---\non: issues\nengine: copilot\n" + tt.features + "safe-outputs:\n" + tt.outputs + "---\nTriage issues.\n"
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			data, err := compiler.ParseWorkflowFile(path)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			compiled, _, _, err := compiler.generateYAML(data, path)
			require.NoError(t, err)
			wantFlags := 0
			if tt.features == feature {
				wantFlags = 2
			}
			job := extractJobSection(compiled, "safe_outputs")
			assert.Equal(t, wantFlags, strings.Count(job, `\"allow_draft\":true`))
			switch tt.name {
			case "enabled":
				assert.Contains(t, job, `\"draft\":true`)
				assert.Contains(t, enhanceToolDescription("create_issue", "Create issue.", data.SafeOutputs), "omit planning_status")
				assert.Contains(t, enhanceToolDescription("set_issue_status", "Update issue.", data.SafeOutputs), `Use the name "Draft"`)
			case "draft false without opt-in":
				assert.Contains(t, job, `\"draft\":false`)
			default:
				assert.NotContains(t, job, `\"draft\":`)
			}
		})
	}

	t.Run("an import cannot opt in", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\n"+feature+"safe-outputs:\n"+draftPolicy+"---\nDraft issues.\n"), 0600))
		path := filepath.Join(dir, "status.md")
		require.NoError(t, os.WriteFile(path, []byte("---\non: issues\nengine: copilot\nimports:\n  - ./shared.md\n---\nTriage issues.\n"), 0600))
		_, err := NewCompiler().ParseWorkflowFile(path)
		require.ErrorContains(t, err, "Draft requires features.draft-issues: true in the main workflow")
	})
}

func TestPublicAgentOutputIssuePlanningStatus(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "schemas", "agent-output.json"))
	require.NoError(t, err)
	schema, err := parser.CompileSchema(string(content), "https://github.com/github/gh-aw/schemas/agent-output.json")
	require.NoError(t, err)
	for _, test := range []struct {
		name  string
		item  string
		valid bool
	}{
		{"set-name", `{"type":"set_issue_status","status":"In progress"}`, true},
		{"set-id", `{"type":"set_issue_status","status":12,"issue_number":"aw_1","repo":"owner/repo"}`, true},
		{"set-duplicate", `{"type":"set_issue_status","status":"Duplicate","duplicate_of":42}`, true},
		{"set-missing", `{"type":"set_issue_status"}`, false},
		{"set-zero", `{"type":"set_issue_status","status":0}`, false},
		{"set-unsafe-id", `{"type":"set_issue_status","status":9007199254740992}`, false},
		{"set-fraction", `{"type":"set_issue_status","status":1.5}`, false},
		{"set-null", `{"type":"set_issue_status","status":null}`, false},
		{"set-blank", `{"type":"set_issue_status","status":"  "}`, false},
		{"set-suggestion", `{"type":"set_issue_status","status":"Done","suggest":true}`, false},
		{"set-invalid-duplicate", `{"type":"set_issue_status","status":"Duplicate","duplicate_of":-1}`, false},
		{"create-name", `{"type":"create_issue","title":"Issue","body":"Issue body","planning_status":"Backlog"}`, true},
		{"create-id", `{"type":"create_issue","title":"Issue","body":"Issue body","planning_status":12}`, true},
		{"create-omitted", `{"type":"create_issue","title":"Issue","body":"Issue body"}`, true},
		{"create-blank", `{"type":"create_issue","title":"Issue","body":"Issue body","planning_status":""}`, false},
		{"create-unsafe-id", `{"type":"create_issue","title":"Issue","body":"Issue body","planning_status":9007199254740992}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var data any
			require.NoError(t, json.Unmarshal([]byte(`{"items":[`+test.item+`],"errors":[]}`), &data))
			err := schema.Validate(data)
			if test.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}
