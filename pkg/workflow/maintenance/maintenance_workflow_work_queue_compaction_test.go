package maintenance

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func TestMaintenanceWorkQueueCompactionUsesSingleJob(t *testing.T) {
	opts := buildMaintenanceWorkflowYAMLOptions{hasWorkQueue: true, runsOnValue: "ubuntu-latest", workQueuePolicy: `{"version":6,"pools":{}}`}
	jobs := renderMaintenanceJob(t, opts, "work_queue_compaction")
	assert.Contains(t, jobs, "  work_queue_compaction:")
	assert.Contains(t, jobs, "name: Reconcile and checkpoint work queue")
	assert.Contains(t, jobs, "contents: write")
	assert.Contains(t, jobs, "actions: read")
	assert.Contains(t, jobs, "issues: write")
	assert.Contains(t, jobs, `await main("maintain", { projectIssues: true });`)
	assert.Contains(t, jobs, "GH_AW_WORK_QUEUE_TOKEN: ${{ github.token }}")
	assert.NotContains(t, jobs, "setup-cli")
	assert.NotContains(t, jobs, "name: Copy gh-aw binary for MCP Server")
	assert.Contains(t, jobs, "GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}")
	assert.Contains(t, jobs, `GH_AW_WORKFLOW_ID: "agentics-maintenance"`)
	assert.Contains(t, jobs, `GH_AW_WORK_QUEUE_POLICY: "{\"version\":6,\"pools\":{}}"`)
	assert.Equal(t, 1, strings.Count(jobs, "work_queue_step.cjs"))
	assert.Less(t, strings.Index(jobs, "Setup Scripts"), strings.Index(jobs, "work_queue_step.cjs"))
	assert.Less(t, strings.Index(jobs, "GH_AW_WORK_QUEUE_POLICY"), strings.Index(jobs, "work_queue_step.cjs"))
	assert.NotContains(t, jobs, "work_queue_compaction_plan")
	assert.NotContains(t, jobs, "work_queue_compaction_apply")
	assert.NotContains(t, jobs, "GH_AW_WORK_QUEUE_COMPACTION_PLAN_FILE")
	assert.NotContains(t, jobs, "core.setFailed(")
	assert.NotContains(t, jobs, "actions/upload-artifact")
	assert.NotContains(t, jobs, "actions/download-artifact")

	withoutPolicy := renderMaintenanceJob(t, buildMaintenanceWorkflowYAMLOptions{hasWorkQueue: true, runsOnValue: "ubuntu-latest"}, "work_queue_compaction")
	assert.NotContains(t, withoutPolicy, "GH_AW_WORK_QUEUE_POLICY")
}

func TestMaintenanceWorkQueueClosureIsHandledElsewhere(t *testing.T) {
	opts := buildMaintenanceWorkflowYAMLOptions{runsOnValue: "ubuntu-latest", hasWorkQueue: true}
	trigger := buildMaintenanceWorkflowTriggerYAML(opts, false, false, "", "")
	assert.NotContains(t, trigger, "issues:")
	assert.Contains(t, buildMaintenanceWorkflowTriggerYAML(opts, true, false, "", ""), "types: [labeled]")
	assert.NotContains(t, buildMaintenanceWorkflowTriggerYAML(buildMaintenanceWorkflowYAMLOptions{}, false, false, "", ""), "issues:")
}

func renderMaintenanceJob(t *testing.T, opts buildMaintenanceWorkflowYAMLOptions, id string) string {
	t.Helper()
	jobs, err := maintenanceJobs(t.Context(), opts, "./actions/setup")
	require.NoError(t, err)
	for _, j := range jobs {
		if j.id == id {
			var out strings.Builder
			require.NoError(t, j.write(&out, workflowyaml.StepChanges{}))
			return out.String()
		}
	}
	t.Fatalf("missing job %s", id)
	return ""
}
