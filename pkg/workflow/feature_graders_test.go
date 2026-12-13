//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGradersSliceMergesPartialImportedDeclarationsWithoutMutatingRawFrontmatter(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "graders.md"), []byte(`---
graders:
  loops:
    threshold: 2
    enabled: true
    direction: sideways
  trajectory-ndtw: {}
  operational-value:
    script: "return [{id: 'score', value: 1}]"
    direction: higher_is_better
---
`), 0o600))

	mainPath := filepath.Join(dir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
imports:
  - shared/graders.md
graders:
  loops:
    threshold: 8
    direction: lower_is_better
  operational-value:
    threshold: 1
---
Test.
`), 0o600))

	compiler := NewCompiler(WithVersion("dev"))
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	require.NotNil(t, data.Graders)

	assert.InDelta(t, 8.0, *data.Slices.Graders.Graders["loops"].Threshold, 1e-9)
	assert.Equal(t, "lower_is_better", data.Slices.Graders.Graders["loops"].Direction)
	assert.Contains(t, data.Slices.Graders.EnabledGraderIDs(), "trajectory-ndtw")
	assert.Equal(t, "return [{id: 'score', value: 1}]", data.Slices.Graders.Graders["operational-value"].Script)
	assert.InDelta(t, 1.0, *data.Slices.Graders.Graders["operational-value"].Threshold, 1e-9)

	// Compatibility copy matches the resolved slice.
	assert.Equal(t, data.Slices.Graders, *data.Graders)

	// RawFrontmatter was not patched with imported graders.
	rawGraders, ok := data.RawFrontmatter["graders"].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, rawGraders, "trajectory-ndtw")
}

func TestGradersSliceRejectsImportedRunEvenWhenMainProvidesScript(t *testing.T) {
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "legacy.md"), []byte(`---
graders:
  operational-value:
    run: ./score.sh
    threshold: 1
---
`), 0o600))

	mainPath := filepath.Join(dir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
imports:
  - shared/legacy.md
graders:
  operational-value:
    script: "return [{id: 'score', value: 1}]"
---
Test.
`), 0o600))

	_, err := NewCompiler(WithVersion("dev")).ParseWorkflowFile(mainPath)
	require.ErrorContains(t, err, `import "shared/legacy.md"`)
	require.ErrorContains(t, err, "graders.operational-value.run has been removed")
	assert.Contains(t, err.Error(), "graders.operational-value.script")
}
