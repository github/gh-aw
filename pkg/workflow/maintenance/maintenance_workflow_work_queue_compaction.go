package maintenance

import (
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func (s maintenanceSteps) workQueueJob(runner, policy string) maintenanceJob {
	j := maintenanceJob{id: "work_queue_compaction", name: "Reconcile and checkpoint work queue", runner: runner,
		condition:   conditions.RenderCondition(buildNotForkAndScheduleOnly()),
		permissions: []jobEntry{{"actions", "read"}, {"contents", "write"}, {"issues", "write"}}}
	s.setupJob(&j)
	var env []workflowyaml.WorkQueueEnv
	if policy != "" {
		env = append(env,
			workflowyaml.WorkQueueEnv{Key: "GH_AW_JOB_CHECK_RUN_ID", Value: "${{ job.check_run_id }}"},
			workflowyaml.WorkQueueEnv{Key: "GH_AW_WORKFLOW_ID", Value: "agentics-maintenance"},
		)
		env = append(env, workflowyaml.WorkQueuePolicyJSONEnvironment(policy)...)
	}
	j.add(workflowyaml.WorkQueueStep{
		Name:    "Reconcile and checkpoint work queue",
		Uses:    actionrefs.CachedPin("actions/github-script", s.resolver),
		Token:   workflowyaml.WorkQueueDefaultToken,
		Env:     env,
		Step:    "maintain",
		Options: "{ projectIssues: true }",
	}.Action())
	return j
}
