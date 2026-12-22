//go:build !integration

package workflow_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

// TestSpec_Types_RepositorySettings derives from the README's exact reflection
// package path and bidirectional assignment contract for all six documented types.
func TestSpec_Types_RepositorySettings(t *testing.T) {
	t.Parallel()
	var repo repoconfig.RepoConfig
	var maintenance repoconfig.MaintenanceConfig
	var compile repoconfig.MaintenanceCompileConfig
	var protected repoconfig.RepoProtectedFilesConfig
	var container repoconfig.ContainerPinTarget
	var runsOn repoconfig.RunsOnValue

	var legacyRepo workflow.RepoConfig
	var legacyMaintenance workflow.MaintenanceConfig
	var legacyCompile workflow.MaintenanceCompileConfig
	var legacyProtected workflow.RepoProtectedFilesConfig
	var legacyContainer workflow.ContainerPinTarget
	var legacyRunsOn workflow.RunsOnValue
	legacyRepo, legacyMaintenance, legacyCompile = repo, maintenance, compile
	legacyProtected, legacyContainer, legacyRunsOn = protected, container, runsOn
	repo, maintenance, compile = legacyRepo, legacyMaintenance, legacyCompile
	protected, container, runsOn = legacyProtected, legacyContainer, legacyRunsOn

	tests := []struct {
		name    string
		current any
		legacy  any
	}{
		{name: "RepoConfig", current: repo, legacy: legacyRepo},
		{name: "MaintenanceConfig", current: maintenance, legacy: legacyMaintenance},
		{name: "MaintenanceCompileConfig", current: compile, legacy: legacyCompile},
		{name: "RepoProtectedFilesConfig", current: protected, legacy: legacyProtected},
		{name: "ContainerPinTarget", current: container, legacy: legacyContainer},
		{name: "RunsOnValue", current: runsOn, legacy: legacyRunsOn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			current := reflect.TypeOf(tt.current)
			assert.Equal(t, tt.name, current.Name(), "the documented type name should remain available")
			assert.Equal(t, "github.com/github/gh-aw/pkg/workflow/repoconfig", current.PkgPath(),
				"reflection should report repoconfig as the defining package")
			assert.Equal(t, current, reflect.TypeOf(tt.legacy),
				"the workflow alias should retain direct assignment compatibility")
		})
	}
}

// TestSpec_PublicAPI_WorkflowEntryPoint derives from the README guarantee that
// workflow retains its existing repository-settings entry point.
func TestSpec_PublicAPI_WorkflowEntryPoint(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	current, err := repoconfig.LoadRepoConfig(root)
	require.NoError(t, err, "the defining package should load missing-file defaults")
	legacy, err := workflow.LoadRepoConfig(root)
	require.NoError(t, err, "the retained workflow entry point should load defaults")
	assert.Equal(t, current, legacy, "the existing workflow entry point should retain the same behavior")
}
