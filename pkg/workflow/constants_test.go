//go:build !integration

package workflow_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestCompileConstantsInputDefaults(t *testing.T) {
	dir := testutil.TempDir(t, "compile-constants-*")
	fragment := filepath.Join(dir, "defaults.md")
	source := `---
constants:
  timeout: &timeout 17
timeout-minutes: *timeout
on:
  workflow_call:
    inputs:
      model:
        type: string
        default: *fleet-model
      explicit-model:
        type: string
        default: gpt-4.1
imports: [defaults.md]
engine:
  id: copilot
  model: ${{ inputs.model }}
permissions:
  contents: read
network: defaults
---
Summarize the repository.
`
	path := filepath.Join(dir, "agent.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := workflow.NewCompiler()
	for _, model := range []string{"gpt-5", "gpt-5.1"} {
		require.NoError(t, os.WriteFile(fragment, []byte("---\nconstants:\n  model: &fleet-model "+model+"\nmodel: *fleet-model\n---\n"), 0600))
		require.NoError(t, compiler.CompileWorkflow(path))
		content, err := os.ReadFile(filepath.Join(dir, "agent.lock.yml"))
		require.NoError(t, err)
		var lock map[string]any
		require.NoError(t, yaml.Unmarshal(content, &lock))
		inputs := lock["on"].(map[string]any)["workflow_call"].(map[string]any)["inputs"].(map[string]any)
		require.Equal(t, model, inputs["model"].(map[string]any)["default"])
		require.Equal(t, "gpt-4.1", inputs["explicit-model"].(map[string]any)["default"])
		require.NotContains(t, lock, "constants")
		require.NotContains(t, string(content), "*fleet-model")
		data, err := compiler.ParseWorkflowString(source, path)
		require.NoError(t, err)
		require.Equal(t, "${{ inputs.model }}", data.Document.Source.Frontmatter()["engine"].(map[string]any)["model"])
		generated, err := compiler.CompileToYAML(data, path)
		require.NoError(t, err)
		require.Contains(t, generated, "default: "+model)
		require.Contains(t, data.Document.FrontmatterYAML, "timeout: &timeout 17")
	}
	explicitSource := strings.Replace(source, "default: *fleet-model", "default: gpt-4.1", 1)
	data, err := compiler.ParseWorkflowString(explicitSource, path)
	require.NoError(t, err)
	inputs := data.Document.Source.Frontmatter()["on"].(map[string]any)["workflow_call"].(map[string]any)["inputs"].(map[string]any)
	require.Equal(t, "gpt-4.1", inputs["model"].(map[string]any)["default"])
}

func TestCompileConstantsNestedReference(t *testing.T) {
	dir := testutil.TempDir(t, "compile-nested-constants-*")
	require.NoError(t, os.Mkdir(filepath.Join(dir, "shared"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "defaults.md"), []byte("---\nconstants:\n  model: &fleet-model gpt-5\n---\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "wrapper.md"), []byte(`---
imports: [./defaults.md]
import-schema:
  label:
    type: string
    default: original
env:
  FLEET_MODEL: *fleet-model
  LABEL: ${{ github.aw.import-inputs.label }}
---
Shared instructions.
`), 0600))
	source := `---
on: workflow_dispatch
imports:
  - uses: shared/wrapper.md
    with:
      label: *fleet-model
engine: copilot
permissions: {contents: read}
network: defaults
---
Summarize the repository.
`
	path := filepath.Join(dir, "agent.md")
	compiler := workflow.NewCompiler()
	data, err := compiler.ParseWorkflowString(source, path)
	require.NoError(t, err)
	generated, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Contains(t, generated, "FLEET_MODEL: gpt-5")
	require.Contains(t, generated, "LABEL: gpt-5")
}

func TestCompileConstantsDoesNotBypassImportValidation(t *testing.T) {
	dir := testutil.TempDir(t, "invalid-constant-import-*")
	root := filepath.Join(dir, ".github", "workflows")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "shared"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared", "defaults.md"), []byte("---\nconstants:\n  model: &model gpt-5\n---\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared", "wrapper.md"), []byte("---\nimports: [./defaults.md]\nenv: {MODEL: *model}\ntoolz: {}\n---\nShared prompt.\n"), 0600))
	_, err := workflow.NewCompiler().ParseWorkflowString("---\non: workflow_dispatch\nimports: [shared/wrapper.md]\nengine: copilot\n---\nPrompt.\n", filepath.Join(root, "agent.md"))
	require.ErrorContains(t, err, "toolz")
}

func TestCompileConstantsResolutionMatrix(t *testing.T) {
	tests := []struct {
		name      string
		fragments map[string]string
		extra     string
		inputs    string
		defaults  map[string]any
	}{
		{
			name:  "local values",
			extra: "constants: {text: &text hello, number: &number 42, flag: &flag false}\n",
			inputs: "      text: {type: string, default: *text}\n" +
				"      number: {type: number, default: *number}\n" +
				"      flag: {type: boolean, default: *flag}\n",
			defaults: map[string]any{"text": "hello", "number": uint64(42), "flag": false},
		},
		{
			name: "direct imports and explicit default",
			fragments: map[string]string{
				"defaults.md": "constants: {value: &shared imported}\n",
			},
			extra: "imports: [defaults.md]\n",
			inputs: "      inherited: {type: string, default: *shared}\n" +
				"      explicit: {type: string, default: local}\n",
			defaults: map[string]any{"inherited": "imported", "explicit": "local"},
		},
		{
			name: "nested diamond imports",
			fragments: map[string]string{
				"base.md":  "constants: {value: &shared nested}\n",
				"left.md":  "imports: [base.md]\n",
				"right.md": "imports: [base.md]\n",
			},
			extra:    "imports: [left.md, right.md]\n",
			inputs:   "      inherited: {type: string, default: *shared}\n",
			defaults: map[string]any{"inherited": "nested"},
		},
		{
			name: "nested re-export",
			fragments: map[string]string{
				"base.md":    "constants: {value: &base nested}\n",
				"wrapper.md": "imports: [base.md]\nconstants: {values: &exported {FLEET_VALUE: *base}}\n",
			},
			extra:    "imports: [wrapper.md]\nenv: *exported\n",
			inputs:   "      inherited: {type: string, default: *base}\n",
			defaults: map[string]any{"inherited": "nested"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "compile-constants-matrix-*")
			for name, fragment := range tt.fragments {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("---\n"+fragment+"---\n"), 0600))
			}
			source := "---\n" + tt.extra + "on:\n  workflow_call:\n    inputs:\n" + tt.inputs +
				"engine: copilot\npermissions: {contents: read}\nnetwork: defaults\n---\nPrompt.\n"
			path := filepath.Join(dir, "agent.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			require.NoError(t, workflow.NewCompiler().CompileWorkflow(path))
			content, err := os.ReadFile(filepath.Join(dir, "agent.lock.yml"))
			require.NoError(t, err)
			var lock map[string]any
			require.NoError(t, yaml.Unmarshal(content, &lock))
			inputs := lock["on"].(map[string]any)["workflow_call"].(map[string]any)["inputs"].(map[string]any)
			for name, expected := range tt.defaults {
				require.Equal(t, expected, inputs[name].(map[string]any)["default"], name)
			}
			require.NotContains(t, lock, "constants")
			if tt.name == "nested re-export" {
				require.Contains(t, string(content), "FLEET_VALUE: nested")
			}
		})
	}
}

func TestCompileConstantsResolutionErrors(t *testing.T) {
	tests := []struct {
		name, fragment, extra, input, want string
	}{
		{"missing alias", "constants: {value: &value hello}", "", "*missing", "missing"},
		{"private anchor", "model: &value hello", "", "*value", "value"},
		{"duplicate exports", "constants: {value: &value hello}", "constants: {other: &value local}\n", "*value", "duplicate constant anchor"},
		{"runtime expression", "constants: {value: &value '${{ inputs.text }}'}", "", "*value", "compile-time literals"},
		{"nested runtime expression", "constants: {value: &value {nested: '${{ inputs.text }}'}}", "", "hello", "compile-time literals"},
		{"invalid constants", "constants: [hello]", "", "hello", "constants must be a mapping"},
		{"cyclic constant", "constants: {value: &value {self: *value}}", "", "*value", "resolving constants"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "compile-invalid-constants-*")
			require.NoError(t, os.WriteFile(filepath.Join(dir, "defaults.md"), []byte("---\n"+tt.fragment+"\n---\n"), 0600))
			source := "---\nimports: [defaults.md]\n" + tt.extra + "on:\n  workflow_call:\n    inputs:\n      text: {type: string, default: " + tt.input + "}\n" +
				"engine: copilot\npermissions: {contents: read}\nnetwork: defaults\n---\nPrompt.\n"
			path := filepath.Join(dir, "agent.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			err := workflow.NewCompiler().CompileWorkflow(path)
			require.ErrorContains(t, err, tt.want)
			require.NoFileExists(t, filepath.Join(dir, "agent.lock.yml"))
		})
	}
}
