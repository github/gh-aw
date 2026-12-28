//go:build !integration

package maintenance

import (
	"context"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"

	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
)

func TestAuxiliaryWorkflowPermissionComments(t *testing.T) {
	ctx := context.Background()
	maintenance, err := buildMaintenanceWorkflowYAML(ctx, buildMaintenanceWorkflowYAMLOptions{
		cronSchedule: "37 0 * * *", scheduleDesc: "Daily", runsOnValue: "ubuntu-latest",
		actionMode: actionrefs.ActionModeDev, version: "dev", defaultBranch: "main",
		hasCacheMemory: true, hasSteering: true, hasWorkQueue: true,
		compactionLedgers: []memory.LedgerConfig{{Name: "events"}},
	})
	require.NoError(t, err)
	sideRepo, err := buildSideRepoMaintenanceWorkflowYAML(newSideRepoMaintenanceRenderContext(ctx, generateSideRepoMaintenanceWorkflowOptions{
		target: SideRepoTarget{Repository: "owner/repo"}, actionMode: actionrefs.ActionModeDev,
		version: "dev", runsOnValue: "ubuntu-latest", hasExpires: true, minExpiresDays: 7,
	}))
	require.NoError(t, err)
	update, err := buildAutoUpdateWorkflowYAML("37 0 * * *", "./actions/setup", actionrefs.BundledPin("actions/github-script"), workflowyaml.RepositoryCheckoutStep(nil), nil, "gh aw", true, nil, false, workflowyaml.Build{}, workflowyaml.StepChanges{})
	require.NoError(t, err)
	for name, content := range map[string]string{"maintenance": maintenance, "side-repo": sideRepo, "update": update} {
		t.Run(name, func(t *testing.T) {
			var document yamlv3.Node
			require.NoError(t, yamlv3.Unmarshal([]byte(content), &document))
			requireDocumentedPermissionScopes(t, workflowyaml.MappingValue(document.Content[0], "permissions"))
			jobs := workflowyaml.MappingValue(document.Content[0], "jobs")
			require.NotNil(t, jobs)
			for i := 0; i+1 < len(jobs.Content); i += 2 {
				perms := workflowyaml.MappingValue(jobs.Content[i+1], "permissions")
				if perms == nil {
					continue
				}
				requireDocumentedPermissionScopes(t, perms)
			}

		})
	}
}

func requireDocumentedPermissionScopes(t *testing.T, perms *yamlv3.Node) {
	t.Helper()
	require.NotNil(t, perms)
	for j := 0; j+1 < len(perms.Content); j += 2 {
		key, value := perms.Content[j], perms.Content[j+1]
		if key.Value != "contents" || value.Value != "read" {
			require.True(t, workflowyaml.HasPermissionComment(key, value), "%s needs a reason", key.Value)
		}
	}
}
