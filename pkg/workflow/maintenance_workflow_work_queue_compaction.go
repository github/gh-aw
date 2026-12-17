package workflow

import (
	"context"
	"strings"
)

// buildMaintenanceWorkQueueCompactionJobs emits the trusted job that converts a
// v3 ledger, releases stranded dispatches, checkpoints a long ledger and projects Issues.
func buildMaintenanceWorkQueueCompactionJobs(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	var b strings.Builder
	b.WriteString(`
  work_queue_compaction:
    name: Reconcile and checkpoint work queue
    if: ${{ ` + RenderCondition(buildNotForkAndScheduleOnly()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    permissions:
      actions: read
      contents: write
      issues: write
    steps:
`)
	writeWorkQueueActionsCheckoutStep(&b, opts.actionMode)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeWorkQueueCLISteps(&b, opts.actionMode, generatedWorkQueueCLISetupConfig(ctx, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(`
      - name: Reconcile and checkpoint work queue
        env:
          GH_AW_WORK_QUEUE_TOKEN: ` + workQueueCLIDefaultToken + "\n")
	if opts.workQueuePolicy != "" {
		b.WriteString(`          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}
          GH_AW_WORKFLOW_ID: "agentics-maintenance"
`)
		for _, line := range workQueuePolicyJSONEnvironment(opts.workQueuePolicy) {
			b.WriteString(line)
		}
	}
	b.WriteString(strings.Join(workQueueStepRun("maintain", "--project-issues"), ""))
	return b.String()
}

// repositoryPolicyJSON selects the compiled policy for repository-level
// queue jobs. Every participant in a directory compiles the same aw.json settings
// and worker set; a workflow-level Issues setting is preferred when present.
func (policies WorkQueuePolicies) repositoryPolicyJSON() string {
	selected := ""
	for _, policy := range policies {
		if policy.PolicyJSON == "" {
			continue
		}
		if policy.Issues != nil {
			return policy.PolicyJSON
		}
		if selected == "" {
			selected = policy.PolicyJSON
		}
	}
	return selected
}
