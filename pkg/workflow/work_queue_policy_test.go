package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/triggers"
)

func workQueueObserverSlice() workqueueslice.Resolved {
	return workqueueslice.FromConfig(workqueueslice.Config{Enabled: true}, workqueueslice.ParseFacts{})
}

func (c *compilation) testWorkQueuePolicyEnv(data *WorkflowData) map[string]string {
	env := map[string]string{}
	for _, entry := range workQueuePolicyEnvironment(data.EffectiveTools().WorkQueue, data.SafeOutputs, c.compileState.features.queue.PolicyJSON) {
		env[entry.Key] = entry.Value
	}
	return env
}

func decodeWorkQueue(frontmatter, tools map[string]any) (workqueueslice.Resolved, error) {
	resolved := captureWorkQueue(frontmatter, tools, triggers.Summarize(frontmatter))
	return resolved, resolved.DecodeError()
}

func workQueueWorkerSlice() workqueueslice.Resolved {
	return workqueueslice.FromConfig(workqueueslice.Config{Enabled: true, Worker: true}, workqueueslice.ParseFacts{})
}

func workQueuePolicySlice() workqueueslice.Resolved {
	return workqueueslice.Resolved{
		Config:         workqueueslice.Config{Enabled: true},
		PolicyResolved: true,
	}
}

func workQueueWorkerPolicySlice() workqueueslice.Resolved {
	return workqueueslice.Resolved{
		Config:         workqueueslice.Config{Enabled: true, Worker: true},
		PolicyResolved: true,
	}
}

func mustDecodeWorkQueueTest(t *testing.T, raw any) workqueueslice.Resolved {
	t.Helper()
	wq, err := decodeWorkQueue(nil, map[string]any{"work-queue": raw})
	require.NoError(t, err)
	return wq
}

func TestResolveWorkQueueWorkerSource(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	markdownPath := filepath.Join(dir, "dispatcher.md")
	for name, content := range map[string]string{
		"worker":   "---\ntools:\n  work-queue:\n    worker: true\n---\n",
		"ordinary": "---\ntools:\n  work-queue: true\n---\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "generated.lock.yml"), nil, 0o600))

	sourcePath, err := resolveWorkQueueWorkerSource(new(workflowReadRecorder), "worker", markdownPath)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "worker.md"), sourcePath)

	sourcePath, err = resolveWorkQueueWorkerSource(new(workflowReadRecorder), "ordinary", markdownPath)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "ordinary.md"), sourcePath)

	sourcePath, err = resolveWorkQueueWorkerSource(new(workflowReadRecorder), "generated", markdownPath)
	require.ErrorIs(t, err, errNotCompilerManagedWorkQueueTarget)
	require.Empty(t, sourcePath)

	sourcePath, err = resolveWorkQueueWorkerSource(new(workflowReadRecorder), "../outside", markdownPath)
	require.ErrorContains(t, err, "path traversal not allowed")
	require.Empty(t, sourcePath)
}

func TestWorkQueueDispatchTargetsMustBeCompilerManagedWorkers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	markdownPath := filepath.Join(dir, "dispatcher.md")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ordinary.md"), []byte("---\ntools:\n  work-queue: true\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "worker.md"), []byte("---\ntools:\n  work-queue:\n    worker: true\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "generated.lock.yml"), nil, 0o600))
	dispatcher := func(target string) *WorkflowData {
		return &WorkflowData{
			Tools:       &ToolsConfig{WorkQueue: workQueuePolicySlice()},
			SafeOutputs: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{target}}},
		}
	}
	compiler := NewCompiler()
	require.NoError(t, compiler.validateWorkQueueTargets(dispatcher("worker"), markdownPath))
	require.True(t, compiler.ReadOtherWorkflow())
	require.EqualError(t, compiler.validateWorkQueueTargets(dispatcher("ordinary"), markdownPath),
		"work-queue: approved target \"ordinary\" must declare tools.work-queue.worker: true; ordinary delegated workflows have no Claim-scoped delivery adapter")
	require.EqualError(t, compiler.validateWorkQueueTargets(dispatcher("../outside"), markdownPath),
		"work-queue: approved worker \"../outside\": invalid workflow name '../outside' (path traversal not allowed)")
	require.EqualError(t, compiler.validateWorkQueueTargets(dispatcher("generated"), markdownPath),
		"work-queue: approved worker \"generated\" requires compiler-managed workflow source")
}

func TestWorkQueueConfigurationIsMandatoryAndCannotBeDisabled(t *testing.T) {
	ordinary := &WorkflowData{}
	require.NoError(t, prepareWorkQueueConfiguration(ordinary))
	require.False(t, ordinary.EffectiveTools().WorkQueue.HasPolicy())
	worker := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}}
	require.NoError(t, prepareWorkQueueConfiguration(worker))
	require.True(t, workQueueRequiresAssignment(worker))
	require.True(t, worker.EffectiveTools().WorkQueue.HasPolicy())
	_, err := decodeWorkQueue(nil, map[string]any{"work-queue": false})
	require.Error(t, err)
	require.Error(t, prepareWorkQueueConfiguration(&WorkflowData{
		Tools: &ToolsConfig{
			WorkQueue: workqueueslice.FromConfig(workqueueslice.Config{
				Enabled:                        true,
				Worker:                         true,
				RequireAssignmentExplicitFalse: true,
			}, workqueueslice.ParseFacts{}),
		},
	}))
	missingDispatch, err := decodeWorkQueue(
		map[string]any{"on": map[string]any{"push": map[string]any{}}},
		map[string]any{"work-queue": map[string]any{"worker": true}},
	)
	require.NoError(t, err)
	require.ErrorContains(t, prepareWorkQueueConfiguration(&WorkflowData{
		Tools: &ToolsConfig{WorkQueue: missingDispatch},
	}), "workers require workflow_dispatch")
}

func TestWorkQueueObserverPreservesOrdinaryOutputsAndProtectedRuntimeRoles(t *testing.T) {
	observer := &WorkflowData{
		Tools:       &ToolsConfig{WorkQueue: workQueueObserverSlice()},
		SafeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}, Steps: []any{map[string]any{"run": "echo ordinary"}}},
	}
	require.NoError(t, prepareWorkQueueConfiguration(observer))
	compiler := newJobBuilderCompiler()
	require.NoError(t, compiler.settings.validateWorkQueueTargets(observer, "observer.md"))
	require.Equal(t, "observer", workQueueRuntimeRole(observer))
	require.Empty(t, compiler.buildWorkQueueFinishStep(compiler.engines, observer))
	controlSteps, err := compiler.buildWorkQueueControlProcessingStep(observer)
	require.NoError(t, err)
	require.Empty(t, controlSteps)
	permissions, _ := safeOutputsJobPermissions(observer)
	require.NotContains(t, permissions.RenderToYAML(), "contents: write")
	require.NotContains(t, permissions.RenderToYAML(), "actions: write")
	steps, err := compiler.buildSafeOutputsUserProvidedSteps(observer)
	require.NoError(t, err)
	require.Contains(t, strings.Join(testRenderedList(steps), ""), "echo ordinary")
	require.Equal(t, "observer", compiler.testWorkQueuePolicyEnv(observer)["GH_AW_WORK_QUEUE_ROLE"])
	require.NotContains(t, compiler.testWorkQueuePolicyEnv(observer), "GH_AW_WORK_QUEUE_POLICY")
	for _, env := range []map[string]string{buildMainJobEnv(compiler.engines, getCompiledProjectUTCOffset(compiler.settings.loadRepoConfig(compiler.settings.gitRoot, &compiler.settings.report)), observer), compiler.buildJobLevelSafeOutputEnvVars(observer, "observer")} {
		require.Equal(t, `"observer"`, env["GH_AW_WORK_QUEUE_ROLE"])
	}
	worker := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}}
	require.Equal(t, `"worker"`, buildMainJobEnv(compiler.engines, getCompiledProjectUTCOffset(compiler.settings.loadRepoConfig(compiler.settings.gitRoot, &compiler.settings.report)), worker)["GH_AW_WORK_QUEUE_ROLE"])
	require.Equal(t, `"worker"`, compiler.buildJobLevelSafeOutputEnvVars(worker, "worker")["GH_AW_WORK_QUEUE_ROLE"])
	require.NotContains(t, compiler.buildMainJobOutputs(compiler.engines, worker), "work_queue_origin")
	for _, role := range []*WorkflowData{observer, worker} {
		permissions, err := compiler.buildMainJobPermissions(role, false)
		require.NoError(t, err)
		if role == worker {
			require.Contains(t, permissions.RenderToYAML(), "actions: read")
		} else {
			require.NotContains(t, permissions.RenderToYAML(), "actions: read")
		}
	}
}

func TestWorkQueueWorkerAllowSubmit(t *testing.T) {
	config := map[string]any{"allow-submit": false}
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: mustDecodeWorkQueueTest(t, config)}}
	require.ErrorContains(t, prepareWorkQueueConfiguration(data), "worker: true")
	config["worker"] = true
	data.Tools.WorkQueue = mustDecodeWorkQueueTest(t, config)
	require.NoError(t, prepareWorkQueueConfiguration(data))
	require.Equal(t, []string{"work_queue_read", "work_queue_claim_finish"}, workQueueMCPToolNames(data))
	steps, err := newJobBuilderCompiler().buildWorkQueueControlProcessingStep(data)
	require.NoError(t, err)
	require.Contains(t, renderedSharedStep(steps), `GH_AW_WORK_QUEUE_ALLOW_SUBMIT: "false"`)
	for _, format := range []string{"json", "toml"} {
		var output strings.Builder
		renderer := NewMCPConfigRenderer(MCPRendererOptions{Format: format, IncludeCopilotFields: true})
		renderer.RenderWorkQueueMCP(&output, data)
		require.Contains(t, output.String(), "GH_AW_WORK_QUEUE_ALLOW_SUBMIT")
		require.NotContains(t, output.String(), "work_queue_submit")
	}
	config["allow-submit"] = true
	data.Tools.WorkQueue = mustDecodeWorkQueueTest(t, config)
	require.NoError(t, prepareWorkQueueConfiguration(data))
	require.Contains(t, workQueueMCPToolNames(data), "work_queue_submit")
	require.NotContains(t, newJobBuilderCompiler().testWorkQueuePolicyEnv(data), "GH_AW_WORK_QUEUE_ALLOW_SUBMIT")
}

func TestWorkQueueWorkerRunNameUsesDispatchCorrelation(t *testing.T) {
	wq, err := decodeWorkQueue(
		map[string]any{"on": map[string]any{"workflow_dispatch": map[string]any{}, "push": map[string]any{}}},
		map[string]any{"work-queue": map[string]any{"worker": true}},
	)
	require.NoError(t, err)
	data := &WorkflowData{
		Tools:   &ToolsConfig{WorkQueue: wq},
		RunName: `run-name: "Existing generated default"`,
	}
	require.NoError(t, prepareWorkQueueConfiguration(data))
	require.Equal(t, workQueueWorkerRunName, data.RunName)
	require.Contains(t, data.RunName, "github.event_name == 'workflow_dispatch' && inputs.work_queue_assignment != ''")
	require.Contains(t, data.RunName, "format('gh-aw work-queue {0}', fromJSON(inputs.work_queue_assignment).dispatch_id)")
	data.Tools.WorkQueue.ParseFacts.HasRunName = true
	require.ErrorContains(t, prepareWorkQueueConfiguration(data), "worker run-name is reserved")
	ordinary := &WorkflowData{RunName: `run-name: "Ordinary"`}
	require.NoError(t, prepareWorkQueueConfiguration(ordinary))
	require.Equal(t, `run-name: "Ordinary"`, ordinary.RunName)
	dispatcher := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueObserverSlice()}, RunName: `run-name: "Dispatcher"`}
	require.NoError(t, prepareWorkQueueConfiguration(dispatcher))
	require.Equal(t, `run-name: "Dispatcher"`, dispatcher.RunName)
}

func TestWorkQueueControlsAndFinishStepPlacement(t *testing.T) {
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: &SafeOutputsConfig{}}
	require.NoError(t, prepareWorkQueueConfiguration(data))
	compiler := newJobBuilderCompiler()
	controlSteps, err := compiler.buildWorkQueueControlProcessingStep(data)
	require.NoError(t, err)
	step := renderedSharedStep(controlSteps)
	require.Contains(t, step, "GH_AW_WORK_QUEUE_CONTROL_CONFIG")
	require.Contains(t, step, `await main("controls", { requireAssignment: true });`)
	require.Contains(t, step, "GH_AW_WORK_QUEUE_TOKEN: ")
	require.NotContains(t, step, "work_queue_dispatch_credential")
	require.NotContains(t, step, "GH_AW_WORK_QUEUE_DISPATCH_TOKEN")
	require.Contains(t, step, "uses: actions/github-script@")

	setup := &Job{}
	require.NoError(t, compiler.buildSafeOutputsSetupAndDownloadSteps(compiler.engines, setup, data, ""))
	require.NotContains(t, strings.Join(setup.stepFragments(), ""), "work_queue_finish")
	handler, err := compiler.buildSafeOutputsHandlerOutputsAndActionSteps(new(appTokenOrigins), compiler.outputInputs("worker.md"), data, "")
	require.NoError(t, err)
	job := &Job{steps: generatedSteps(handler.steps)}
	all := strings.Join(job.stepFragments(), "")
	require.Less(t, strings.Index(all, "id: process_safe_outputs"), strings.Index(all, "- name: Finish work queue claim"))
	require.Contains(t, all, "id: work_queue_finish")
	require.Contains(t, all, `await main("finish", { requireAssignment: true });`)
	require.Equal(t, 2, strings.Count(all, "GH_AW_WORK_QUEUE_FINISH_INTENT:"))
	manager := all[strings.Index(all, "id: process_safe_outputs"):strings.Index(all, "- name: Finish work queue claim")]
	require.Contains(t, manager, `GH_AW_WORK_QUEUE_FINISH_INTENT: "/tmp/gh-aw/work-queue.finish.jsonl"`, "Process Safe Outputs authorizes a Claim against the finish intent the finish step commits")
	require.Equal(t, 2, strings.Count(all, `GH_AW_WORK_QUEUE_EFFECTS: "/tmp/gh-aw/work-queue.effects.jsonl"`))
	require.Equal(t, "${{ steps.work_queue_finish.outputs.work_queue_outcome }}", handler.outputs["work_queue_outcome"])

	dispatcher := &WorkflowData{
		Tools: &ToolsConfig{WorkQueue: workQueueObserverSlice()},
		SafeOutputs: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{
			BaseSafeOutputConfig: BaseSafeOutputConfig{GitHubToken: "${{ secrets.LAUNCH_TOKEN }}"}, Workflows: []string{"worker"},
		}},
	}
	require.NoError(t, prepareWorkQueueConfiguration(dispatcher))
	controlSteps, err = compiler.buildWorkQueueControlProcessingStep(dispatcher)
	require.NoError(t, err)
	step = renderedSharedStep(controlSteps)
	require.Contains(t, step, `await main("controls");`)
	// The worker-launch credential is its own variable, never part of the control config.
	require.Contains(t, step, "GH_AW_WORK_QUEUE_DISPATCH_TOKEN: ${{ secrets.LAUNCH_TOKEN }}\n")
	require.Equal(t, 1, strings.Count(step, "secrets.LAUNCH_TOKEN"))
	require.Empty(t, compiler.buildWorkQueueFinishStep(compiler.engines, dispatcher))
}

func TestWorkQueueRejectsUnscopedDelegation(t *testing.T) {
	for _, safe := range []*SafeOutputsConfig{
		{Steps: []any{map[string]any{"run": "echo unsafe"}}},
		{Jobs: map[string]*SafeJobConfig{"custom": {}}},
		{Actions: map[string]*SafeOutputActionConfig{"custom": {}}},
		{Scripts: map[string]*SafeScriptConfig{"custom": {}}},
		{CallWorkflow: &CallWorkflowConfig{}},
		{DispatchRepository: &DispatchRepositoryConfig{}},
		{UploadCodeCoverage: &UploadCodeCoverageConfig{}},
		{CreateCodeScanningAlerts: &CreateCodeScanningAlertsConfig{}},
	} {
		data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: safe}
		require.ErrorContains(t, prepareWorkQueueConfiguration(data), "trusted per-Claim delivery adapter")
	}
}

func TestWorkQueueDispatcherAllowsOnlyRepoMemory(t *testing.T) {
	data := awQueueDispatcherFixture()
	data.Tools.Memory.Repo = &RepoMemoryConfig{}
	require.NoError(t, prepareWorkQueueConfiguration(data))

	data.Tools.Memory.Ledger = &LedgerToolConfig{}
	require.ErrorContains(t, prepareWorkQueueConfiguration(data), "trusted per-Claim delivery adapter")
	data.Tools.Memory.Ledger = nil
	data.Tools.Memory.Drive = &DriveMemoryConfig{}
	require.ErrorContains(t, prepareWorkQueueConfiguration(data), "trusted per-Claim delivery adapter")
}

func TestWorkQueueRejectsPersistentStandaloneWrites(t *testing.T) {
	for _, data := range []*WorkflowData{
		{Tools: &ToolsConfig{Memory: memory.Config{Ledger: &LedgerToolConfig{}}}},
		{Tools: &ToolsConfig{Memory: memory.Config{Repo: &RepoMemoryConfig{}}}},
		{Tools: &ToolsConfig{Memory: memory.Config{Drive: &DriveMemoryConfig{}}}},
	} {
		data.Tools.WorkQueue = workQueueWorkerSlice()
		require.ErrorContains(t, prepareWorkQueueConfiguration(data), "trusted per-Claim delivery adapter")
	}
}

func TestWorkQueueRejectsStatusCommentModes(t *testing.T) {
	for _, mode := range []activationfeedback.StatusCommentMode{
		activationfeedback.StatusCommentEnabled,
		activationfeedback.StatusCommentFailureOnly,
	} {
		data := &WorkflowData{
			Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
			Triggers: TriggerSummary{
				ActivationFeedback: activationfeedback.Config{
					StatusComment: activationfeedback.StatusCommentConfig{Mode: mode},
				},
			},
		}
		require.ErrorContains(t, prepareWorkQueueConfiguration(data), "work-queue: status-comment writes are unscoped")
	}

	disabled := &WorkflowData{
		Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentDisabled},
			},
		},
	}
	require.NoError(t, prepareWorkQueueConfiguration(disabled))
}

func TestWorkQueueParseBoundaryFactsIndependentOfSourceDocument(t *testing.T) {
	tests := []struct {
		name      string
		source    string
		wantError string
	}{
		{
			name:      "custom run-name on worker rejected without reading raw frontmatter",
			source:    "---\nrun-name: Custom worker\non:\n  workflow_dispatch:\nengine: copilot\ntools:\n  work-queue:\n    worker: true\n---\nRun.\n",
			wantError: "worker run-name is reserved",
		},
		{
			name:      "scheduled worker github.event_name condition rejected without reading raw frontmatter",
			source:    "---\non:\n  schedule: daily\n  workflow_dispatch:\nif: github.event_name == 'schedule'\nengine: copilot\ntools:\n  work-queue:\n    worker: true\n---\nRun.\n",
			wantError: "scheduled work-queue workers run their queued Work as workflow_dispatch",
		},
		{
			name:      "worker with on present without workflow_dispatch rejected without reading raw frontmatter",
			source:    "---\non: push\nengine: copilot\ntools:\n  work-queue:\n    worker: true\n---\nRun.\n",
			wantError: "workers require workflow_dispatch",
		},
		{
			name:   "valid worker with workflow_dispatch succeeds without reading raw frontmatter",
			source: "---\non:\n  workflow_dispatch:\nengine: copilot\ntools:\n  work-queue:\n    worker: true\n---\nRun.\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "worker.md")
			require.NoError(t, os.WriteFile(path, []byte(tc.source), 0o600))

			compiler := NewCompiler()
			compiler.SetWorkflowIdentifier("worker.md")
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)

			data.Document.Source = nil

			err = prepareWorkQueueConfiguration(data)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, workQueueWorkerRunName, data.RunName)
		})
	}

	// Absent on: vs present-without-workflow_dispatch is distinguished at the parse boundary.
	absentOn, err := decodeWorkQueue(map[string]any{}, map[string]any{"work-queue": map[string]any{"worker": true}})
	require.NoError(t, err)
	require.False(t, absentOn.ParseFacts.HasOnWithoutDispatch)
	require.NoError(t, prepareWorkQueueConfiguration(&WorkflowData{Tools: &ToolsConfig{WorkQueue: absentOn}}))

	presentWithoutDispatch, err := decodeWorkQueue(map[string]any{"on": "push"}, map[string]any{"work-queue": map[string]any{"worker": true}})
	require.NoError(t, err)
	require.True(t, presentWithoutDispatch.ParseFacts.HasOnWithoutDispatch)
	require.ErrorContains(t, prepareWorkQueueConfiguration(&WorkflowData{Tools: &ToolsConfig{WorkQueue: presentWithoutDispatch}}), "workers require workflow_dispatch")
}

func TestWorkQueueFalseRejectedBySliceDecoder(t *testing.T) {
	_, err := decodeWorkQueue(map[string]any{"on": "workflow_dispatch"}, map[string]any{"work-queue": false})
	require.ErrorContains(t, err, "tools.work-queue: scheduling cannot be disabled")
}

func TestWorkQueueDryRunSuppressesClaudeAllowedToolsWithoutMutatingSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude-observer.md")
	source := "---\non: workflow_dispatch\nengine: claude\ntools:\n  work-queue: true\n---\nInspect queue.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	compiler := NewFileCompiler(CompilerOptions{Approve: true})
	compiler.gitRoot = dir

	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.True(t, data.EffectiveTools().WorkQueue.Enabled())
	require.NotContains(t, data.Tools.ToMap(), "work-queue")

	compiler.dryRun = true
	dryData := compiler.standaloneSteps().dryRunWorkflowData(data)
	require.False(t, dryData.EffectiveTools().WorkQueue.Enabled())
	require.True(t, data.EffectiveTools().WorkQueue.Enabled(), "dry-run must not mutate the source queue")
	require.NotContains(t, gatewaySetupServers(workflowEngineSettings(dryData)).names, "work-queue")

	_, _, allowedTools := NewClaudeEngine().buildClaudeCliArgs(NewMainEngineRun(dryData), "/tmp/claude.log")
	require.NotContains(t, allowedTools, "mcp__work-queue")
}

func TestWorkQueueWorkerDiscoveryWithSplitImportedBackoff(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shared"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "backoff.md"), []byte("---\ntools:\n  work-queue:\n    backoff-size: 2\n---\n"), 0o600))
	workerSource := "---\nimports:\n  - shared/backoff.md\non:\n  schedule: daily\n  workflow_dispatch:\ntools:\n  work-queue:\n    worker: true\n    backoff-step: 1\n---\nRun.\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "worker.md"), []byte(workerSource), 0o600))

	dispatcherPath := filepath.Join(dir, "dispatcher.md")
	workers, err := discoverWorkQueueWorkers(new(workflowReadRecorder), dispatcherPath, false)
	require.NoError(t, err)
	require.Equal(t, []string{"worker"}, workers)

	compiler := NewCompiler()
	dispatcher := &WorkflowData{
		Tools:       &ToolsConfig{WorkQueue: workQueuePolicySlice()},
		SafeOutputs: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}}},
	}
	require.NoError(t, compiler.validateWorkQueueTargets(dispatcher, dispatcherPath))
}

func TestWorkQueueDecodeErrorSurvivesInterleavedParse(t *testing.T) {
	compiler := NewCompiler(WithNoEmit(true))
	path := filepath.Join(t.TempDir(), "worker.md")
	source := "---\non: workflow_dispatch\ntools:\n  work-queue:\n    issues:\n      label: " + strings.Repeat("é", 17) + "\n---\nRun.\n"
	data, err := compiler.ParseWorkflowString(source, path)
	require.NoError(t, err)
	require.True(t, data.EffectiveTools().WorkQueue.RequiresMaintenance())
	_, err = compiler.ParseWorkflowString("---\non: workflow_dispatch\n---\nOther.\n", "other.md")
	require.NoError(t, err)

	_, err = compiler.PrepareWorkQueuePolicy(data, path)
	require.ErrorContains(t, err, "tools.work-queue.issues: work_queue.issues.label")
	_, err = compiler.CompileToYAML(data, path)
	require.ErrorContains(t, err, "tools.work-queue.issues: work_queue.issues.label")
}

func TestWorkQueueCrossFieldBackoffErrorDeferredToPreparePolicy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worker.md")
	source := "---\non:\n  schedule: daily\n  workflow_dispatch:\nengine: copilot\ntools:\n  work-queue:\n    worker: true\n    backoff-step: 1\nsafe-outputs:\n  create-issue:\n    expires: 24h\n---\nRun.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	compiler := NewCompiler()
	compiler.SetWorkflowIdentifier("worker.md")
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err, "cross-field backoff validation must not block ParseWorkflowFile so init retains maintenance metadata")
	require.NotNil(t, data.SafeOutputs)
	require.NotNil(t, data.SafeOutputs.CreateIssues)
	_, err = compiler.PrepareWorkQueuePolicy(data, path)
	require.EqualError(t, err, "tools.work-queue.backoff-step: requires backoff-size")
}

func TestDurableValidationAllowsUnresolvedWorkQueueObserver(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot", Durable: &DurableConfig{RetentionDays: 7}},
		Tools:  &ToolsConfig{WorkQueue: workQueueObserverSlice()},
	}
	// Should not fail with the work-queue worker rejection while policy is unresolved.
	resolution := compiler.newEngineResolution()
	err := validateEngineDurable(NewCopilotEngine(), resolution.pins.settings(data), resolution.pins, "", false)
	if err != nil {
		require.NotContains(t, err.Error(), "does not support workflow_call or work-queue workers")
	}

	data.Tools.WorkQueue.PolicyResolved = true
	require.EqualError(t, validateEngineDurable(NewCopilotEngine(), resolution.pins.settings(data), resolution.pins, "", false), "engine.durable does not support workflow_call or work-queue workers; use a single workflow invocation")
}
