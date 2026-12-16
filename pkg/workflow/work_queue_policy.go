package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

const workQueueWorkerRunName = workqueueslice.WorkerRunName

func buildWorkQueueAgentSteps(queue workqueueslice.Resolved, getActionPin func(string) string) agentStepSlots {
	if !queue.Enabled() {
		return agentStepSlots{}
	}
	return agentStepSlots{beforeRedaction: agentSteps{{
		"      - name: Collect work queue intents",
		"        if: always()",
		"        uses: " + getActionPin("actions/github-script"),
		"        with:",
		"          script: |",
		"            const { main } = require('${{ runner.temp }}/gh-aw/actions/collect_work_queue_intents.cjs');",
		"            main({ core });",
	}}}
}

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

func (c *Compiler) validateWorkQueueTargets(data *WorkflowData, markdownPath string) error {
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

// workQueuePolicyEnvironment renders the env block shared by every queue step:
// the runtime role and, for participants, the compiled v5 policy.
func (c *Compiler) workQueuePolicyEnvironment(data *WorkflowData) []string {
	if data == nil || !data.EffectiveTools().WorkQueue.HasPolicy() {
		return nil
	}
	lines := []string{
		"        env:\n",
		"          GH_AW_WORK_QUEUE_ENABLED: \"true\"\n",
		"          GH_AW_WORK_QUEUE_ROLE: " + fmt.Sprintf("%q", workQueueRuntimeRole(data)) + "\n",
	}
	if workQueueSubmitDisabled(data) {
		lines = append(lines, "          GH_AW_WORK_QUEUE_ALLOW_SUBMIT: \"false\"\n")
	}
	if c.compileState.features.queue.PolicyJSON != "" {
		lines = append(lines, workQueuePolicyJSONEnvironment(c.compileState.features.queue.PolicyJSON)...)
	}
	if isWorkQueueParticipant(data) && data.SafeOutputs != nil && data.SafeOutputs.DispatchWorkflow != nil {
		budget := "1"
		if data.SafeOutputs.DispatchWorkflow.Max != nil {
			budget = *data.SafeOutputs.DispatchWorkflow.Max
		}
		lines = append(lines, "          GH_AW_WORK_QUEUE_DISPATCH_BUDGET: "+fmt.Sprintf("%q", budget)+"\n")
	}
	return lines
}
