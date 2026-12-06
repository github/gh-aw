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
		require.Equal(t, "${{ inputs.model }}", data.RawFrontmatter["engine"].(map[string]any)["model"])
		generated, err := compiler.CompileToYAML(data, path)
		require.NoError(t, err)
		require.Contains(t, generated, "default: "+model)
		require.Contains(t, data.FrontmatterYAML, "timeout: &timeout 17")
	}
	explicitSource := strings.Replace(source, "default: *fleet-model", "default: gpt-4.1", 1)
	data, err := compiler.ParseWorkflowString(explicitSource, path)
	require.NoError(t, err)
	inputs := data.RawFrontmatter["on"].(map[string]any)["workflow_call"].(map[string]any)["inputs"].(map[string]any)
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
