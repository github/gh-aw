package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

const workQueueWorkerRunName = workqueueslice.WorkerRunName

func workQueueSubmitDisabled(data *WorkflowData) bool {
	return data != nil && data.EffectiveTools().WorkQueue.Config.DisableSubmit
}

// captureWorkQueue decodes tools.work-queue from the merged tools map and
// captures the facts needed for policy validation at the parse boundary.
func captureWorkQueue(frontmatter, tools map[string]any, triggers TriggerSummary) workqueueslice.Resolved {
	return workqueueslice.Capture(tools, captureWorkQueueParseFacts(frontmatter, triggers))
}

func captureWorkQueueParseFacts(frontmatter map[string]any, triggers TriggerSummary) workqueueslice.ParseFacts {
	if frontmatter == nil {
		return workqueueslice.ParseFacts{}
	}
	_, hasRunName := frontmatter["run-name"]
	ifCond, _ := frontmatter["if"].(string)
	return workqueueslice.ParseFacts{
		HasRunName:           hasRunName,
		IfCondition:          ifCond,
		HasOnWithoutDispatch: triggers.HasOn && !slices.Contains(triggers.Names, "workflow_dispatch"),
	}
}

func applyDryRunWorkQueue(result *WorkflowData) {
	result.Tools.WorkQueue = result.Tools.WorkQueue.DryRun()
	result.RunName = workqueueslice.SuppressWorkerRunName(result.RunName)
}

func hasWorkQueueDispatchTargets(data *WorkflowData) bool {
	return data != nil && data.SafeOutputs != nil && data.SafeOutputs.DispatchWorkflow != nil && len(data.SafeOutputs.DispatchWorkflow.Workflows) > 0
}

func hasWorkQueueScheduleTrigger(data *WorkflowData) bool {
	if data == nil {
		return false
	}
	return slices.Contains(data.Triggers.Names, "schedule")
}

func validateWorkQueueConfiguration(data *WorkflowData) error {
	if data == nil {
		return nil
	}
	if err := data.EffectiveTools().WorkQueue.DecodeError(); err != nil {
		return err
	}
	if err := configureWorkQueueMemory(data); err != nil {
		return err
	}

	opts := workqueueslice.ResolveOptions{
		ParseFacts:           data.EffectiveTools().WorkQueue.ParseFacts,
		HasScheduleTrigger:   hasWorkQueueScheduleTrigger(data),
		HasDispatchTargets:   hasWorkQueueDispatchTargets(data),
		StatusCommentEnabled: data.Triggers.ActivationFeedback.StatusComment.Enabled(),
		ScheduleSourceCount:  len(data.Triggers.ScheduleSources),
	}
	if data.SafeOutputs != nil {
		opts.ClaimAdaptersParseError = data.SafeOutputs.ClaimAdaptersParseError
		opts.HasClaimAdapters = len(data.SafeOutputs.ClaimAdapters) > 0
	}
	if len(data.Triggers.ScheduleSources) == 1 && data.Triggers.ScheduleSources[0].FuzzyCron != "" {
		source := data.Triggers.ScheduleSources[0]
		opts.HasFuzzySchedule = true
		opts.BuildBackoffSchedules = func() ([]string, error) {
			return workQueueBackoffSchedules(source)
		}
	}

	resolved, err := workqueueslice.Resolve(data.EffectiveTools().WorkQueue.Config, opts)
	if err != nil {
		return err
	}
	tools := *data.EffectiveTools()
	tools.WorkQueue = resolved
	data.Tools = &tools
	if resolved.Backoff != nil {
		workQueueBackoffLog.Printf("Compiled work queue backoff: size=%d, step=%d, schedules=%v", resolved.Backoff.Size, resolved.Backoff.Step, resolved.Backoff.Schedules)
	}
	if !resolved.Enabled() {
		return nil
	}
	if resolved.IsWorker() {
		data.RunName = workQueueWorkerRunName
	}
	if !resolved.IsParticipant(opts.HasDispatchTargets) {
		return nil
	}
	return validateWorkQueueSafeOutputs(data)
}

func validateWorkQueueSafeOutputs(data *WorkflowData) error {
	// Delegated effects require explicit trusted per-Claim delivery adapters.
	if data.SafeOutputs != nil {
		if err := validateWorkQueueClaimAdapters(data); err != nil {
			return err
		}
		if data.SafeOutputs.UploadCodeCoverage != nil {
			target := data.SafeOutputs.UploadCodeCoverage.TargetRef
			if target == "" || !strings.HasPrefix(target, "refs/heads/") && !strings.HasPrefix(target, "refs/tags/") || strings.Contains(target, "${{") {
				return errors.New("work-queue: upload-code-coverage requires a trusted per-Claim delivery adapter with a literal refs/heads/ or refs/tags/ target-ref")
			}
		}
		if data.SafeOutputs.CreateCodeScanningAlerts != nil {
			target := data.SafeOutputs.CreateCodeScanningAlerts.TargetRef
			if target == "" || !strings.HasPrefix(target, "refs/heads/") && !strings.HasPrefix(target, "refs/tags/") || strings.Contains(target, "${{") {
				return errors.New("work-queue: create-code-scanning-alert requires a trusted per-Claim delivery adapter with a literal refs/heads/ or refs/tags/ target-ref")
			}
		}
		if data.SafeOutputs.CallWorkflow != nil || data.SafeOutputs.DispatchRepository != nil {
			return errors.New("work-queue: delegated workflow/repository dispatch requires a trusted per-Claim delivery adapter; use work_queue_dispatch_next")
		}
	}
	if data.EffectiveTools().Memory.Ledger != nil || data.EffectiveTools().Memory.Drive != nil || (data.EffectiveTools().Memory.Repo != nil && workQueueRuntimeRole(data) != "dispatcher") {
		return errors.New("work-queue: standalone persistent ledger/repository/drive writes require a trusted per-Claim delivery adapter")
	}
	return nil
}

func (c *operation) validateWorkQueueTargets(data *WorkflowData, markdownPath string) error {
	if !data.EffectiveTools().WorkQueue.HasPolicy() || !isWorkQueueParticipant(data) || data.SafeOutputs == nil || data.SafeOutputs.DispatchWorkflow == nil {
		return nil
	}
	for _, name := range data.SafeOutputs.DispatchWorkflow.Workflows {
		sourcePath, err := resolveWorkQueueWorkerSource(&c.workflowReads, name, markdownPath)
		if errors.Is(err, errNotCompilerManagedWorkQueueTarget) {
			return fmt.Errorf("work-queue: approved worker %q requires compiler-managed workflow source", name)
		}
		if err != nil {
			return fmt.Errorf("work-queue: approved worker %q: %w", name, err)
		}
		worker, err := mdHasWorkQueueWorker(sourcePath, c.getSharedImportCache())
		if err != nil {
			return err
		}
		if !worker {
			return fmt.Errorf("work-queue: approved target %q must declare tools.work-queue.worker: true; ordinary delegated workflows have no Claim-scoped delivery adapter", name)
		}
	}
	return nil
}

var errNotCompilerManagedWorkQueueTarget = errors.New("workflow source is not compiler-managed")

func resolveWorkQueueWorkerSource(reads *workflowReadRecorder, name, markdownPath string) (string, error) {
	target, err := findWorkflowFile(reads, name, markdownPath)
	if err != nil {
		return "", err
	}
	if !target.mdExists {
		return "", errNotCompilerManagedWorkQueueTarget
	}
	return target.mdPath, nil
}

func workQueuePolicyEnvironment(queue workqueueslice.Resolved, outputs *SafeOutputsConfig, policy string) []workQueueEnv {
	if !queue.HasPolicy() {
		return nil
	}
	hasDispatch := outputs != nil && outputs.DispatchWorkflow != nil && len(outputs.DispatchWorkflow.Workflows) > 0
	env := []workQueueEnv{
		{Key: "GH_AW_WORK_QUEUE_ENABLED", Value: "true"},
		{Key: "GH_AW_WORK_QUEUE_ROLE", Value: queue.RuntimeRole(hasDispatch)},
	}
	if queue.Config.DisableSubmit {
		env = append(env, workQueueEnv{Key: "GH_AW_WORK_QUEUE_ALLOW_SUBMIT", Value: "false"})
	}
	if policy != "" {
		env = append(env, workflowyaml.WorkQueuePolicyJSONEnvironment(policy)...)
	}
	if queue.IsParticipant(hasDispatch) && outputs != nil && outputs.DispatchWorkflow != nil {
		budget := "1"
		if outputs.DispatchWorkflow.Max != nil {
			budget = *outputs.DispatchWorkflow.Max
		}
		env = append(env, workQueueEnv{Key: "GH_AW_WORK_QUEUE_DISPATCH_BUDGET", Value: budget})
	}
	return env
}
