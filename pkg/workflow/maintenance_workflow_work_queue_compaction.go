package workflow

import (
	"context"
	"strings"
)

// buildMaintenanceWorkQueueCompactionJobs emits the job that releases stranded
// dispatches, checkpoints the ledger and updates tracker Issues.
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
	writeConditionalActionsCheckoutStep(&b, opts.actionMode, []string{"actions"}, opts.resolver)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	var env []string
	if opts.workQueuePolicy != "" {
		env = append(env,
			"          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}\n",
			"          GH_AW_WORKFLOW_ID: \"agentics-maintenance\"\n",
		)
		env = append(env, workQueuePolicyJSONEnvironment(opts.workQueuePolicy)...)
	}
	b.WriteString(strings.Join(workQueueStep{
		Name:    "Reconcile and checkpoint work queue",
		Uses:    getCachedActionPinFromResolver("actions/github-script", opts.resolver),
		Token:   workQueueDefaultToken,
		Env:     env,
		Step:    "maintain",
		Options: "{ projectIssues: true }",
	}.lines(), ""))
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
