package maintenance

import (
	"context"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// buildMaintenanceWorkQueueCompactionJobs emits the job that releases stranded
// dispatches, checkpoints the ledger and updates tracker Issues.
func buildMaintenanceWorkQueueCompactionJobs(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	var b strings.Builder
	b.WriteString(`
  work_queue_compaction:
    name: Reconcile and checkpoint work queue
    if: ${{ ` + conditions.RenderCondition(buildNotForkAndScheduleOnly()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    permissions:
      actions: read
      contents: write
      issues: write
    steps:
`)
	workflowyaml.WriteConditionalActionsCheckoutStep(&b, opts.actionMode, opts.resolver)
	workflowyaml.WriteSetupScriptsStep(&b, setupActionRef)
	var env []workflowyaml.WorkQueueEnv
	if opts.workQueuePolicy != "" {
		env = append(env,
			workflowyaml.WorkQueueEnv{Key: "GH_AW_JOB_CHECK_RUN_ID", Value: "${{ job.check_run_id }}"},
			workflowyaml.WorkQueueEnv{Key: "GH_AW_WORKFLOW_ID", Value: "agentics-maintenance"},
		)
		env = append(env, workflowyaml.WorkQueuePolicyJSONEnvironment(opts.workQueuePolicy)...)
	}
	workflowyaml.WorkQueueStep{
		Name:    "Reconcile and checkpoint work queue",
		Uses:    actionrefs.CachedPin("actions/github-script", opts.resolver),
		Token:   workflowyaml.WorkQueueDefaultToken,
		Env:     env,
		Step:    "maintain",
		Options: "{ projectIssues: true }",
	}.WriteToWorkflow(&b)
	return b.String()
}
