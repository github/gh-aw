package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileRejectsInvalidRunnerInstallation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		config    string
		wantError string
	}{
		{name: "unknown", config: "installation: unknown", wantError: "value must be one of 'rootless', 'privileged'"},
		{name: "boolean", config: "installation: true", wantError: "got boolean, want string"},
		{name: "expression", config: "installation: '${{ inputs.installation }}'", wantError: "value must be one of"},
		{name: "privileged ARC/DinD", config: "topology: arc-dind\n  installation: privileged", wantError: "not supported with runner.topology: arc-dind"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "runner.md")
			require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\nrunner:\n  "+tc.config+"\n---\nTest.\n"), 0600))
			require.ErrorContains(t, NewCompiler().CompileWorkflow(path), tc.wantError)
		})
	}
}

func TestParseWorkflowFileDecodesRunnerSlice(t *testing.T) {
	t.Run("decodes topology and installation into runner slice and propagates to threat detection", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runner.md")
		require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\nrunner:\n  topology: arc-dind\n  installation: rootless\n---\nTest.\n"), 0600))
		data, err := NewCompiler().ParseWorkflowFile(path)
		require.NoError(t, err)
		want := runner.Config{
			Topology:     runner.TopologyArcDind,
			Installation: runner.InstallationRootless,
		}
		assert.Equal(t, want, data.Slices.Runner)
		assert.True(t, isArcDindTopology(data))
		assert.True(t, data.Slices.Runner.UseRootlessCLIInstallation())

		detectionData := newDetectionBase(data, "", actionPinServices{})
		assert.Equal(t, want, detectionData.Slices.Runner)
	})

	t.Run("defers topology/installation compatibility error to compile validation", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runner-invalid.md")
		require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\nrunner:\n  topology: arc-dind\n  installation: privileged\n---\nTest.\n"), 0600))
		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err, "ParseWorkflowFile should succeed so parse-only callers work and CLI reports compilation_error")
		assert.Equal(t, runner.Config{
			Topology:     runner.TopologyArcDind,
			Installation: runner.InstallationPrivileged,
		}, data.Slices.Runner)
		require.ErrorContains(t, compiler.CompileWorkflowData(data, path), "not supported with runner.topology: arc-dind")
	})
}

func TestIsArcDindTopology(t *testing.T) {
	t.Run("false when nil workflow data", func(t *testing.T) {
		assert.False(t, isArcDindTopology(nil))
	})

	t.Run("false when runner slice is zero", func(t *testing.T) {
		assert.False(t, isArcDindTopology(&WorkflowData{}))
	})

	t.Run("true when topology is arc-dind", func(t *testing.T) {
		assert.True(t, isArcDindTopology(&WorkflowData{
			Slices: FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}},
		}))
	})
}

func TestGetRunnerTopology(t *testing.T) {
	t.Run("empty when nil workflow data", func(t *testing.T) {
		assert.Empty(t, getRunnerTopology(nil))
	})

	t.Run("returns topology when set", func(t *testing.T) {
		wd := &WorkflowData{
			Slices: FeatureSlices{Runner: runner.Config{Topology: "arc-dind"}},
		}
		assert.Equal(t, runner.TopologyArcDind, getRunnerTopology(NewMainEngineRun(wd)))
	})
}
