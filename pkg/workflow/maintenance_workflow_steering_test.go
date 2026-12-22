//go:build !integration

package workflow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/maintenance"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestMaintenanceWorkflowSteeringGeneration(t *testing.T) {
	for _, tt := range []struct {
		name            string
		safeOutputs     *SafeOutputsConfig
		config          *RepoConfig
		wantMaintenance bool
		wantCleanup     bool
	}{
		{
			name: "steering only", safeOutputs: &SafeOutputsConfig{Steer: true},
			wantMaintenance: true, wantCleanup: true,
		},
		{
			name: "steering job disabled", safeOutputs: &SafeOutputsConfig{Steer: true},
			config: &RepoConfig{Maintenance: &MaintenanceConfig{
				DisabledJobs: []string{"cleanup-stale-steering-issues"},
			}},
			wantMaintenance: true,
		},
		{
			name: "maintenance disabled", safeOutputs: &SafeOutputsConfig{Steer: true},
			config: &RepoConfig{MaintenanceDisabled: true},
		},
		{name: "no steering", safeOutputs: &SafeOutputsConfig{}},
		{name: "staged steering", safeOutputs: &SafeOutputsConfig{Steer: true, Staged: templatableBoolPtr("true")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			directory := t.TempDir()
			data := &WorkflowData{DisplayName: "test", WorkflowID: "test", SafeOutputs: tt.safeOutputs}
			hasExpires, _, _ := maintenance.ScanWorkflowsForExpires(summarizeMaintenance([]*WorkflowData{data}), tt.config)
			require.False(t, hasExpires, "steering must trigger generation without expiring outputs")
			require.NoError(t, GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
				WorkflowDataList: []*WorkflowData{nil, data},
				WorkflowDir:      directory,
				Version:          "v1.0.0",
				ActionMode:       ActionModeRelease,
				RepoConfig:       tt.config,
			}))
			content, err := os.ReadFile(filepath.Join(directory, "agentics-maintenance.yml"))
			if !tt.wantMaintenance {
				require.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			require.Contains(t, string(content), `cron: "37 0 * * *"`)
			require.Contains(t, string(content), "for steering issue cleanup")
			var document struct {
				Jobs map[string]any `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &document))
			_, hasCleanup := document.Jobs["cleanup-stale-steering-issues"]
			require.Equal(t, tt.wantCleanup, hasCleanup)
		})
	}
}

func TestLoadRepoConfigDisabledSteeringCleanup(t *testing.T) {
	for _, jobID := range []string{"cleanup-stale-steering-issues", "CLEANUP_STALE_STEERING_ISSUES"} {
		t.Run(jobID, func(t *testing.T) {
			directory := t.TempDir()
			writeAWJSON(t, directory, `{"maintenance":{"disabled_jobs":["`+jobID+`"]}}`)
			config, err := LoadRepoConfig(directory)
			require.NoError(t, err)
			require.True(t, config.Maintenance.IsJobDisabled("cleanup-stale-steering-issues"))
		})
	}
}
