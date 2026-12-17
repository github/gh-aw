package workflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestMaintenanceWorkQueueCompactionUsesSingleJob(t *testing.T) {
	opts := buildMaintenanceWorkflowYAMLOptions{runsOnValue: "ubuntu-latest", workQueuePolicy: `{"version":6,"pools":{}}`}
	jobs := buildMaintenanceWorkQueueCompactionJobs(context.Background(), opts, "./actions/setup")
	assert.Contains(t, jobs, "  work_queue_compaction:")
	assert.Contains(t, jobs, "name: Reconcile and checkpoint work queue")
	assert.Contains(t, jobs, "contents: write")
	assert.Contains(t, jobs, "actions: read")
	assert.Contains(t, jobs, "issues: write")
	assert.Contains(t, jobs, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step maintain --project-issues`)
	assert.Contains(t, jobs, "GH_AW_WORK_QUEUE_TOKEN: ${{ github.token }}")
	assert.Contains(t, jobs, "uses: github/gh-aw-actions/setup-cli@")
	assert.Contains(t, jobs, "name: Copy gh-aw binary for MCP Server")
	assert.NotContains(t, jobs, ".cjs")
	assert.Contains(t, jobs, "GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}")
	assert.Contains(t, jobs, `GH_AW_WORKFLOW_ID: "agentics-maintenance"`)
	assert.Contains(t, jobs, `GH_AW_WORK_QUEUE_POLICY: "{\"version\":6,\"pools\":{}}"`)
	assert.Equal(t, 1, strings.Count(jobs, "work-queue step "))
	assert.Less(t, strings.Index(jobs, "setup-cli"), strings.Index(jobs, "work-queue step "))
	assert.Less(t, strings.Index(jobs, "GH_AW_WORK_QUEUE_POLICY"), strings.Index(jobs, "work-queue step "))
	assert.NotContains(t, jobs, "work_queue_compaction_plan")
	assert.NotContains(t, jobs, "work_queue_compaction_apply")
	assert.NotContains(t, jobs, "GH_AW_WORK_QUEUE_COMPACTION_PLAN_FILE")
	assert.NotContains(t, jobs, "core.setFailed(")
	assert.NotContains(t, jobs, "actions/upload-artifact")
	assert.NotContains(t, jobs, "actions/download-artifact")

	withoutPolicy := buildMaintenanceWorkQueueCompactionJobs(context.Background(), buildMaintenanceWorkflowYAMLOptions{runsOnValue: "ubuntu-latest"}, "./actions/setup")
	assert.NotContains(t, withoutPolicy, "GH_AW_WORK_QUEUE_POLICY")
}

func TestMaintenanceGeneratedForWorkQueueOnly(t *testing.T) {
	directory := t.TempDir()
	err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{{DisplayName: "queue", WorkflowID: "queue", Tools: &ToolsConfig{WorkQueue: workQueueObserverSlice()}}},
		WorkflowDir:      directory,
		Version:          "v1.0.0",
		ActionMode:       ActionModeDev,
	})
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(directory, "agentics-maintenance.yml"))
	require.NoError(t, err)
	var document struct {
		Jobs map[string]any `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(content, &document))
	jobs := document.Jobs
	assert.NotEmpty(t, jobs["work_queue_compaction"])
	assert.Empty(t, jobs["work_queue_compaction_plan"])
	assert.Empty(t, jobs["work_queue_compaction_apply"])
	assert.Empty(t, jobs["ledger_compaction_plan"])
}

func TestMaintenanceWorkQueueClosureIsHandledElsewhere(t *testing.T) {
	opts := buildMaintenanceWorkflowYAMLOptions{runsOnValue: "ubuntu-latest", hasWorkQueue: true}
	trigger := buildMaintenanceWorkflowTriggerYAML(opts, false, false, "", "")
	assert.NotContains(t, trigger, "issues:")
	assert.Contains(t, buildMaintenanceWorkflowTriggerYAML(opts, true, false, "", ""), "types: [labeled]")
	assert.NotContains(t, buildMaintenanceWorkflowTriggerYAML(buildMaintenanceWorkflowYAMLOptions{}, false, false, "", ""), "issues:")
}
