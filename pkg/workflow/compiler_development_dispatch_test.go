//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDryRunWorkflowDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, on string
		roles    []string
	}{
		{name: "push", on: "on: push\n"},
		{name: "dispatch", on: "on: workflow_dispatch\n"},
		{name: "dispatch-list", on: "on: [push, workflow_dispatch]\n"},
		{name: "events", on: "on: [push, pull_request]\n"},
		{name: "schedule", on: "on:\n  schedule:\n    - cron: '0 0 * * *'\n"},
		{name: "existing-inputs", on: "on:\n  workflow_dispatch:\n    inputs:\n      note:\n        type: string\n        required: true\n        default: 2026-01-01\n"},
		{name: "reusable-inputs", on: "on:\n  workflow_call:\n    inputs:\n      note:\n        type: string\n        required: true\n"},
		{name: "unrestricted", on: "on: push\n", roles: []string{"all"}},
		{name: "admin-only", on: "on: push\n", roles: []string{"admin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var source map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(tc.on), &source))
			data := &WorkflowData{
				Triggers:          summarizeTriggers(source),
				Slices:            FeatureSlices{TriggerAccess: triggeraccess.Config{Roles: tc.roles, Bots: []string{"trusted[bot]"}}},
				ParsedFrontmatter: &FrontmatterConfig{},
				RawFrontmatter:    map[string]any{"on": map[string]any{"roles": "all", "bots": []string{"trusted[bot]"}}},
			}
			data.Triggers.YAML = tc.on
			compiler := NewCompiler()
			compiler.SetDryRun(true)
			result, err := compiler.prepareDryRunWorkflowData(data)
			require.NoError(t, err)
			var compiled struct{ On map[string]any }
			require.NoError(t, yaml.Unmarshal([]byte(result.Triggers.YAML), &compiled))
			assert.Contains(t, compiled.On, "workflow_dispatch")
			assert.Contains(t, result.Triggers.Names, "workflow_dispatch")
			assert.Equal(t, data.RawFrontmatter, result.RawFrontmatter)
			if tc.name == "existing-inputs" || tc.name == "reusable-inputs" {
				assert.True(t, result.Triggers.dispatchInputs["note"].required)
				assert.Contains(t, result.Triggers.YAML, "note:")
				assert.Contains(t, result.Triggers.YAML, "required: true")
			}
			if tc.name == "existing-inputs" {
				assert.Contains(t, result.Triggers.YAML, `default: 2026-01-01`)
				assert.NotContains(t, result.Triggers.YAML, "T00:00:00")
			}
			if tc.name == "admin-only" {
				assert.Equal(t, []string{"admin"}, result.Slices.TriggerAccess.Roles)
			} else {
				assert.Equal(t, []string{"admin", "maintainer"}, result.Slices.TriggerAccess.Roles)
			}
			assert.Empty(t, result.Slices.TriggerAccess.Bots)
			assert.True(t, compiler.needsRoleCheck(result))
			assert.Equal(t, tc.on, data.Triggers.YAML)
			assert.Equal(t, tc.roles, data.Slices.TriggerAccess.Roles)
			assert.Equal(t, []string{"trusted[bot]"}, data.Slices.TriggerAccess.Bots)
			assert.Equal(t, "all", data.RawFrontmatter["on"].(map[string]any)["roles"])
		})
	}
}

func TestDryRunWorkflowDispatchRejectsInvalidTriggers(t *testing.T) {
	for _, source := range []string{"on: 42\n", "on: true\n", "on: [push, 42]\n", "on: [push, {}]\n", "- push\n"} {
		t.Run(source, func(t *testing.T) {
			require.Error(t, prepareDryRunWorkflowDispatch(&WorkflowData{Triggers: TriggerSummary{YAML: source}}))
		})
	}
}

func TestDryRunWorkflowDispatchPreservesTriggers(t *testing.T) {
	for _, source := range []string{
		`on:
  workflow_run:
    # zizmor: ignore[dangerous-triggers] - secured with role and fork validation
    workflows: [CI, "Lint: checks"]
    types: [completed]
    branches: [main, "release/**"]
  schedule:
    - cron: '0 0 * * *' # keep the schedule
`,
		`on:
  workflow_dispatch: # keep manual inputs
    inputs:
      note:
        type: string
        default: 2026-01-01
  workflow_run:
    # zizmor: ignore[dangerous-triggers] - secured with role and fork validation
    workflows: [CI]
    types: [completed]
`,
		`on: {workflow_run: {workflows: [CI], types: [completed]}} # zizmor: ignore[dangerous-triggers]
`,
	} {
		t.Run(source, func(t *testing.T) {
			data := &WorkflowData{Triggers: TriggerSummary{YAML: source}, ParsedFrontmatter: &FrontmatterConfig{}}
			var before struct{ On map[string]any }
			require.NoError(t, yaml.Unmarshal([]byte(source), &before))
			require.NoError(t, prepareDryRunWorkflowDispatch(data))
			var after struct{ On map[string]any }
			require.NoError(t, yaml.Unmarshal([]byte(data.Triggers.YAML), &after))
			require.Contains(t, after.On, "workflow_dispatch")
			for event, config := range before.On {
				assert.Equal(t, config, after.On[event], event)
			}
			assert.Contains(t, data.Triggers.YAML, "# zizmor: ignore[dangerous-triggers]")
			if _, exists := before.On["workflow_dispatch"]; exists {
				assert.Equal(t, source, data.Triggers.YAML, "existing dispatch should not rewrite triggers")
			}
			first := data.Triggers.YAML
			require.NoError(t, prepareDryRunWorkflowDispatch(data))
			assert.Equal(t, first, data.Triggers.YAML, "dispatch preparation should be idempotent")
		})
	}
}

func TestDryRunCompiledWorkflowDispatchRoleGate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dispatch.md")
	source := "---\non:\n  push: {}\n  roles: all\n  bots: [trusted-bot]\nengine: copilot\nstrict: false\npermissions:\n  contents: read\n---\nDiagnostic.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	compiler.SetApprove(true)
	var normal string
	for _, dryRun := range []bool{false, true, false} {
		compiler.SetDryRun(dryRun)
		require.NoError(t, compiler.CompileWorkflow(path))
		content, err := os.ReadFile(filepath.Join(dir, "dispatch.lock.yml"))
		require.NoError(t, err)
		compiled := string(content)
		if dryRun {
			var workflow struct{ On map[string]any }
			require.NoError(t, yaml.Unmarshal(content, &workflow))
			assert.Contains(t, workflow.On, "workflow_dispatch")
			assert.Contains(t, compiled, `GH_AW_REQUIRED_ROLES: "admin,maintainer"`)
			assert.Contains(t, compiled, "check_membership.cjs")
			assert.Contains(t, compiled, "steps.check_membership.outputs.is_team_member")
			assert.NotContains(t, compiled, "GH_AW_ALLOWED_BOTS:")
		} else if normal == "" {
			normal = compiled
		} else {
			assert.Equal(t, normal, compiled)
		}

	}
}

func TestDryRunCompiledDispatchPreservesDangerousTriggerSuppression(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hawk.md")
	const source = `---
on:
  workflow_run:
    workflows: [CI]
    types: [completed]
    branches: [main]
engine: copilot
strict: false
permissions:
  contents: read
---
Inspect completed runs.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := NewCompiler()
	compiler.SetSkipValidation(true)
	compiler.SetApprove(true)
	for _, dryRun := range []bool{false, true} {
		compiler.SetDryRun(dryRun)
		require.NoError(t, compiler.CompileWorkflow(path))
		content, err := os.ReadFile(filepath.Join(dir, "hawk.lock.yml"))
		require.NoError(t, err)
		assert.Contains(t, string(content), "# zizmor: ignore[dangerous-triggers] - workflow_run trigger is secured with role and fork validation")
		var workflow struct{ On map[string]any }
		require.NoError(t, yaml.Unmarshal(content, &workflow))
		assert.Equal(t, map[string]any{
			"workflows": []any{"CI"},
			"types":     []any{"completed"},
			"branches":  []any{"main"},
		}, workflow.On["workflow_run"])
		if dryRun {
			assert.Contains(t, workflow.On, "workflow_dispatch")
		}
	}
}
