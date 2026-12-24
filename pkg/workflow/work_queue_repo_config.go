package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workqueue"
)

var workQueueRepoConfigLog = logger.New("workflow:work_queue_repo_config")

// workQueueRepositoryTemplate is bound by Actions at run time; worker effects stay in the run's repository.
const workQueueRepositoryTemplate = "${{ github.repository }}"

// PrepareWorkQueuePolicy is shared by compilation and init. Repository
// conflicts precede declaration validation, which precedes worker discovery.
func (c *Compiler) PrepareWorkQueuePolicy(data *WorkflowData, markdownPath string) (workqueueslice.Bound, error) {
	if data.EffectiveTools().WorkQueue.Enabled() {
		if _, err := c.loadRepoConfig(c.gitRoot, &c.report); err != nil {
			return workqueueslice.Bound{}, fmt.Errorf("work-queue: cannot resolve %s: %w", RepoConfigFileName, err)
		}
	}
	build := c.standaloneSteps()
	build.settings.workflowReads = c.workflowReads
	_, err := bindWorkflow(build, data, markdownPath, queueBinding)
	c.workflowReads = build.settings.workflowReads
	return build.compileState.features.queue, err
}

func (c *compilerServices) workQueueDefaults(queue workqueueslice.Resolved, gitRoot string, report *diagnostics.Reporter, repository bool) (workqueue.Settings, workqueueslice.Bound, error) {
	var bound workqueueslice.Bound
	var settings workqueue.Settings
	if repository && queue.Enabled() {
		config, err := c.loadRepoConfig(gitRoot, report)
		if err != nil {
			return settings, bound, fmt.Errorf("work-queue: cannot resolve %s: %w", RepoConfigFileName, err)
		}
		settings, err = workqueue.ParseSettings(config.WorkQueue)
		if err != nil {
			return settings, bound, fmt.Errorf("%s: %w", RepoConfigFileName, err)
		}
		var fields struct {
			Issues any `json:"issues"`
		}
		if len(config.WorkQueue) != 0 {
			if err := json.Unmarshal(config.WorkQueue, &fields); err != nil {
				return settings, bound, fmt.Errorf("%s work_queue: %w", RepoConfigFileName, err)
			}
		}
		bound, err = workqueueslice.Bind(queue, fields.Issues, RepoConfigFileName)
		if err != nil {
			return settings, bound, err
		}
		if fields.Issues == nil && queue.Config.WorkflowIssuesDeclared {
			report.Warning(formatCompilerMessage(RepoConfigFileName, "warning", "tools.work-queue.issues is deprecated; move global Issue projection and label settings to aw.json work_queue.issues"))
		}
	}
	return settings, bound, nil
}

func (op *operation) finishWorkQueuePolicy(engines engineBinding, data *WorkflowData, markdownPath string, settings workqueue.Settings, bound workqueueslice.Bound) (workqueueslice.Bound, error) {
	if !isWorkQueueParticipant(data) || !data.EffectiveTools().WorkQueue.HasPolicy() {
		return bound, nil
	}
	workers, err := discoverWorkQueueWorkers(&op.workflowReads, markdownPath, data.EffectiveTools().WorkQueue.IsWorker(), op.getSharedImportCache())
	if err != nil {
		return bound, err
	}
	workQueueRepoConfigLog.Printf("Configuring work queue policy: path=%s, workers=%d", markdownPath, len(workers))
	if workQueueRuntimeRole(data) == "dispatcher" {
		bound.ApprovalReads, err = op.workQueueApprovalReads(engines, markdownPath, workers)
		if err != nil {
			return bound, err
		}
	}
	bound.PolicyJSON, err = renderWorkQueuePolicy(data, settings, workers, bound.Issues)
	return bound, err
}

func renderWorkQueuePolicy(data *WorkflowData, settings workqueue.Settings, workers []string, issues *workqueue.IssuesSettings) (string, error) {
	env, err := workqueue.BuildPolicyEnv(settings, workQueueRepositoryTemplate, workers)
	if err != nil {
		return "", fmt.Errorf("%s %w", RepoConfigFileName, err)
	}
	env.Issues = nil
	if issues != nil {
		env.Issues = &workqueue.IssuesEnv{Label: issues.Label, TitlePrefix: issues.TitlePrefix, OrphanedAfterDays: issues.OrphanedAfterDays}
	}
	if isScheduledWorkQueueWorker(data) {
		pool := workQueueSchedulePool(data)
		if _, configured := env.Pools[pool]; !configured {
			return "", fmt.Errorf("tools.work-queue.schedule-pool: pool %q is not configured in %s work_queue.pools", pool, RepoConfigFileName)
		}
	}
	if err := workqueue.ValidatePolicyEnv(bindWorkQueuePolicyValidationRepository(env)); err != nil {
		return "", fmt.Errorf("work-queue: invalid compiled policy: %w", err)
	}
	encoded, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("work-queue: encode compiled policy: %w", err)
	}
	return string(encoded), nil
}

// Dispatchers read approval Issues only for workers with an issue continuation route.
func (op *operation) workQueueApprovalReads(engines engineBinding, markdownPath string, workers []string) (bool, error) {
	for _, worker := range workers {
		path := filepath.Join(filepath.Dir(markdownPath), worker+".md")
		route, err := op.workQueueWorkerContinuationRoute(engines, path)
		if err != nil {
			return false, fmt.Errorf("work-queue: resolve request-continuation route of worker %s: %w", worker, err)
		}
		if route == safeoutputs.RequestContinuationRouteIssue {
			workQueueRepoConfigLog.Printf("Worker %s uses issue-gated continuations; dispatcher reads approval Issues", worker)
			return true, nil
		}
	}
	return false, nil
}

// bindWorkQueuePolicyValidationRepository binds the run-time repository
// template on a copy so the closed policy shape can be validated at compile time.
func bindWorkQueuePolicyValidationRepository(env workqueue.PolicyEnv) workqueue.PolicyEnv {
	if env.EffectScope == workQueueRepositoryTemplate {
		env.EffectScope = "owner/repo"
	}
	return env
}

// discoverWorkQueueWorkers returns the workflow IDs in the workflow's directory
// that declare tools.work-queue.worker: true, including the compiled workflow itself.
func discoverWorkQueueWorkers(reads *workflowReadRecorder, markdownPath string, worker bool, caches ...*parser.ImportCache) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(filepath.Dir(markdownPath), "*.md"))
	if err != nil {
		return nil, fmt.Errorf("work-queue: discover workers: %w", err)
	}
	var workers []string
	for _, path := range paths {
		reads.recordPath(path)
		declared, err := mdHasWorkQueueWorker(path, caches...)
		if err != nil {
			return nil, fmt.Errorf("work-queue: inspect worker %s: %w", path, err)
		}
		if declared {
			workers = append(workers, GetWorkflowIDFromPath(path))
		}
	}
	if worker {
		workers = append(workers, GetWorkflowIDFromPath(markdownPath))
	}
	workQueueRepoConfigLog.Printf("Discovered %d worker(s) from %d markdown file(s)", len(workers), len(paths))
	if len(workers) == 0 {
		return nil, errors.New("work-queue: declare at least one worker with tools.work-queue.worker: true and approve it in safe-outputs.dispatch-workflow.workflows")
	}
	return workers, nil
}
