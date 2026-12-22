//go:build !integration

package maintenance

import (
	"context"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestMaintenanceWorkflowOptionalSteeringCleanup(t *testing.T) {
	opts := buildMaintenanceWorkflowYAMLOptions{
		cronSchedule: "37 0 * * *", scheduleDesc: "Daily", runsOnValue: "ubuntu-slim",
		actionMode: actionrefs.ActionModeRelease, version: "v1.0.0", minExpiresDays: 7,
	}
	for _, tt := range []struct {
		name        string
		hasSteering bool
		disabled    []string
		wantCleanup bool
	}{
		{name: "no steering"},
		{name: "steering enabled", hasSteering: true, wantCleanup: true},
		{name: "steering disabled", hasSteering: true, disabled: []string{"CLEANUP_STALE_STEERING_ISSUES"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			opts.hasSteering = tt.hasSteering
			opts.maintenanceConfig = &repoconfig.MaintenanceConfig{DisabledJobs: tt.disabled}
			generated, err := buildMaintenanceWorkflowYAML(context.Background(), opts)
			require.NoError(t, err)
			var document struct {
				Jobs map[string]any `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(generated), &document))
			_, hasCleanup := document.Jobs["cleanup-stale-steering-issues"]
			require.Equal(t, tt.wantCleanup, hasCleanup)
			require.Contains(t, document.Jobs, "close-expired-issues")
			require.Contains(t, document.Jobs, "run_operation")
		})
	}
}

func TestMaintenanceSteeringCleanupCheckoutModes(t *testing.T) {
	for _, mode := range []actionrefs.ActionMode{actionrefs.ActionModeRelease, actionrefs.ActionModeAction, actionrefs.ActionModeDev, actionrefs.ActionModeScript} {
		t.Run(string(mode), func(t *testing.T) {
			opts := buildMaintenanceWorkflowYAMLOptions{
				actionMode: mode, runsOnValue: "ubuntu-slim", version: "v1.0.0",
			}
			setupRef := actionrefs.Setup(t.Context(), mode, opts.version, "", nil, "")
			generated := buildMaintenanceCleanupStaleSteeringIssuesJob(opts, setupRef)
			var jobs map[string]struct {
				If          string            `yaml:"if"`
				Permissions map[string]string `yaml:"permissions"`
				Steps       []struct {
					Name string `yaml:"name"`
					Uses string `yaml:"uses"`
					With struct {
						PersistCredentials bool `yaml:"persist-credentials"`
					} `yaml:"with"`
				} `yaml:"steps"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(generated), &jobs))
			job := jobs["cleanup-stale-steering-issues"]
			require.Contains(t, job.If, "github.event_name == 'schedule'")
			require.Contains(t, job.If, "github.event.repository.fork")
			permissions := map[string]string{"actions": "read", "issues": "write"}
			if mode == actionrefs.ActionModeDev || mode == actionrefs.ActionModeScript {
				permissions["contents"] = "read"
				require.Equal(t, "Checkout actions folder", job.Steps[0].Name)
				require.False(t, job.Steps[0].With.PersistCredentials)
				require.Equal(t, setupRef, job.Steps[1].Uses)
			} else {
				require.Len(t, job.Steps, 2)
				require.Equal(t, "Setup Scripts", job.Steps[0].Name)
				require.Equal(t, setupRef, job.Steps[0].Uses)
				require.NotContains(t, generated, "actions/checkout")
			}
			require.Equal(t, permissions, job.Permissions)
			opts.maintenanceConfig = &repoconfig.MaintenanceConfig{DisabledJobs: []string{"cleanup-stale-steering-issues"}}
			require.Empty(t, buildMaintenanceCleanupStaleSteeringIssuesJob(opts, setupRef))
		})
	}
}
