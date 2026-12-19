//go:build integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestWorkQueueDispatchTokenActualCompilation(t *testing.T) {
	for _, entry := range []struct {
		name       string
		global     string
		dispatch   string
		token      string
		queueToken string
	}{
		{"default", "", "", "", "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
		{"default-explicit", "", "    github-token: ${{ secrets.GITHUB_TOKEN }}\n", "${{ secrets.GITHUB_TOKEN }}", "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
		{"pat", "  github-token: ${{ secrets.PUBLISHER_PAT }}\n", "    github-token: ${{ secrets.WORKER_PAT }}\n", "${{ secrets.WORKER_PAT }}", "${{ secrets.PUBLISHER_PAT }}"},
	} {
		t.Run(entry.name, func(t *testing.T) {
			dir := testutil.TempDir(t, "work-queue-dispatch-token-")
			dir = filepath.Join(dir, ".github", "workflows")
			require.NoError(t, os.MkdirAll(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "worker.md"), []byte("---\non: workflow_dispatch\ntools:\n  work-queue:\n    worker: true\n---\nProcess queue work.\n"), 0o600))
			filename := filepath.Join(dir, "dispatcher.md")
			source := "---\non: workflow_dispatch\nengine: claude\ntools:\n  work-queue: true\nsafe-outputs:\n" +
				entry.global + "  dispatch-workflow:\n    workflows: [worker]\n" + entry.dispatch + "---\nProcess queue work.\n"
			require.NoError(t, os.WriteFile(filename, []byte(source), 0o600))
			compiler := NewCompiler(WithVersion("integration"))
			compiler.approve = true
			require.NoError(t, compiler.CompileWorkflow(filename))
			content, err := os.ReadFile(filepath.Join(dir, "dispatcher.lock.yml"))
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]struct {
					Steps []struct {
						ID   string            `yaml:"id"`
						With map[string]string `yaml:"with"`
						Env  map[string]string `yaml:"env"`
						Run  string            `yaml:"run"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &compiled))
			controls, handlers := -1, -1
			for index, step := range compiled.Jobs["safe_outputs"].Steps {
				switch step.ID {
				case "work_queue_controls":
					controls = index
					var config map[string]any
					require.NoError(t, json.Unmarshal([]byte(step.Env["GH_AW_WORK_QUEUE_CONTROL_CONFIG"]), &config))
					// The worker-launch credential reaches the CLI as its own variable.
					require.NotContains(t, config, "github-token")
					require.Equal(t, entry.token, step.Env["GH_AW_WORK_QUEUE_DISPATCH_TOKEN"])
					require.Equal(t, entry.queueToken, step.Env["GH_AW_WORK_QUEUE_TOKEN"])
					require.NotContains(t, config, "work_queue_dispatch_credential")
					require.Empty(t, step.With)
					var policy map[string]any
					require.NoError(t, json.Unmarshal([]byte(step.Env["GH_AW_WORK_QUEUE_POLICY"]), &policy))
					require.EqualValues(t, workqueue.PolicyEnvVersion, policy["version"])
					require.Equal(t, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step controls`+"\n", step.Run)
				case "process_safe_outputs":
					handlers = index
					var config map[string]any
					require.NoError(t, json.Unmarshal([]byte(step.Env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"]), &config))
					dispatch := config["dispatch_workflow"].(map[string]any)
					if entry.token == "" {
						require.NotContains(t, dispatch, "github-token")
					} else {
						require.Equal(t, entry.token, dispatch["github-token"])
					}
					require.NotContains(t, dispatch, "work_queue_dispatch_credential")
				}
			}
			require.GreaterOrEqual(t, controls, 0)
			require.Greater(t, handlers, controls)
			require.NotContains(t, string(content), "work-queue-dispatch-app-token")
		})
	}
}

func TestWorkQueueCompilationPhases(t *testing.T) {
	dir := testutil.TempDir(t, "work-queue-compilation-")
	workflowPath := filepath.Join(dir, "work-queue-worker.md")
	workflow := `---
on: workflow_dispatch
name: Work Queue Worker Integration
engine: claude
tools:
  work-queue:
    require-assignment: true
    worker: true
safe-outputs:
  create-issue:
    max: 1
steps:
  - name: User origin ordering marker
    run: echo prepared
---

Compile each work-queue workflow phase.
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflow), 0o600))

	compiler := NewCompiler(WithVersion("integration"))
	compiler.gitRoot = dir
	compiler.approve = true
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockPath := filepath.Join(dir, "work-queue-worker.lock.yml")
	lockContent, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	compiled := string(lockContent)
	require.Contains(t, compiled, "concurrency:\n  group: \"gh-aw-work-queue-worker-${{ github.run_id }}\"")
	require.NotContains(t, compiled, "GH_AW_WORK_QUEUE_STORAGE")
	require.NotContains(t, compiled, "WORK_QUEUE_HMAC_SECRET")
	require.NotContains(t, compiled, "GH_AW_WORK_QUEUE_ISSUES:")
	require.Contains(t, compiled, `GH_AW_WORK_QUEUE_ROLE: "worker"`)
	require.Contains(t, compiled, "GH_AW_WORK_QUEUE_POLICY:")
	require.Contains(t, compiled, "work_queue_assignment:")
	require.Contains(t, compiled, workQueueWorkerRunName)
	require.NotContains(t, compiled, "work_queue_claim:")
	require.Contains(t, compiled, "aw_context:")

	activation := extractJobSection(compiled, string(constants.ActivationJobName))
	require.Contains(t, activation, "Snapshot work queue state")
	require.Contains(t, activation, constants.WorkQueueSnapshotPath)

	agent := extractJobSection(compiled, string(constants.AgentJobName))
	require.NotContains(t, agent, "concurrency:")
	require.Contains(t, agent, `"work-queue"`)
	require.Contains(t, agent, constants.WorkQueueFinishIntentMount)
	require.Contains(t, agent, constants.WorkQueueFinishIntentPath)
	require.Contains(t, agent, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step collect-intents`)
	require.Contains(t, agent, "Collect work queue intents")
	require.Equal(t, 1, strings.Count(agent, "id: redact_secrets\n"))
	require.Less(t, strings.Index(agent, "Collect work queue intents"), strings.Index(agent, "Redact secrets in logs"))
	require.Contains(t, agent, "steps.redact_secrets.outcome == 'success'")

	safeOutputs := extractJobSection(compiled, string(constants.SafeOutputsJobName))
	require.Contains(t, safeOutputs, "contents: write")
	require.Contains(t, safeOutputs, "actions: write")
	require.Contains(t, safeOutputs, "work_queue_controls")
	require.Contains(t, safeOutputs, constants.WorkQueueFinishIntentPath)
	require.Contains(t, safeOutputs, constants.WorkQueueIntentPath)
	require.Contains(t, safeOutputs, "Download activation artifact for work queue")
	require.Contains(t, safeOutputs, "Finish work queue claim")
	require.Contains(t, safeOutputs, "work-queue step finish --require-assignment")
	require.Contains(t, safeOutputs, "GH_AW_WORK_QUEUE_ENABLED")
	require.Contains(t, safeOutputs, "GH_AW_WORK_QUEUE_EFFECTS: "+constants.WorkQueueEffectsPath)
	require.NotContains(t, safeOutputs, "GH_AW_CLAIM_FOOTER_LINKS")
	require.Contains(t, compiled, "work_queue_scoped")
	require.Contains(t, safeOutputs, "id: process_safe_outputs")
	require.Less(t,
		strings.Index(safeOutputs, "id: process_safe_outputs"),
		strings.Index(safeOutputs, "Finish work queue claim"),
		"the finish commit records the effects applied by ordinary safe-output handlers",
	)
	processSafeOutputs := safeOutputs[strings.Index(safeOutputs, "id: process_safe_outputs"):strings.Index(safeOutputs, "Finish work queue claim")]
	require.Contains(t, processSafeOutputs, "GH_AW_WORK_QUEUE_POLICY", "worker effect authorization resolves effect_scope from the compiled policy")
	require.Contains(t, processSafeOutputs, "GH_AW_WORK_QUEUE_FINISH_INTENT: "+constants.WorkQueueFinishIntentPath, "worker effect authorization reads the finish intent the finish step commits")
	require.Contains(t, safeOutputs, "needs.activation.outputs.work_queue_assignment_settled != 'true'")
	require.Contains(t, agent, "needs.activation.outputs.work_queue_assignment_settled != 'true'")
	require.Contains(t, activation, "work_queue_assignment_settled: ${{ steps.work_queue_snapshot.outputs.work_queue_assignment_settled }}")

	conclusion := extractJobSection(compiled, "conclusion")
	require.Contains(t, conclusion, "contents: write")
	require.Contains(t, conclusion, "id: worker_termination\n        if: always()")
	require.Contains(t, conclusion, "work-queue step terminate")
	require.Contains(t, conclusion, "Download activation artifact for work queue summary")
	require.Contains(t, conclusion, "Summarize work queue activity\n        if: always()")
	require.Contains(t, conclusion, "work-queue step summary")
	require.Contains(t, conclusion, `--snapshot "${RUNNER_TEMP}/gh-aw-activation/work-queue.snapshot.json"`)

	// Queue steps run the Go CLI; the only queue JavaScript left is the client module.
	require.NotRegexp(t, `(work_?queue[a-z_]*|finish_work_queue_claim|write_work_queue_snapshot|reconcile_work_queue_run|collect_work_queue_intents|check_work_queue_backoff)\.cjs`,
		strings.ReplaceAll(compiled, "work_queue_client.cjs", ""))
	// Each queue job installs the binary once, before its first queue step; the agent job
	// also installs it before user-authored steps and the MCP gateway.
	for name, job := range map[string]string{"activation": activation, "agent": agent, "safe_outputs": safeOutputs, "conclusion": conclusion} {
		installs := strings.Count(job, "- name: Build gh-aw CLI\n") + strings.Count(job, "- name: Copy gh-aw binary for MCP Server\n")
		require.Equal(t, 1, installs, "job %s installs the gh-aw binary once", name)
		install := max(strings.Index(job, "- name: Build gh-aw CLI\n"), strings.Index(job, "- name: Copy gh-aw binary for MCP Server\n"))
		require.Less(t, install, strings.Index(job, "work-queue step "), "job %s installs the binary before its queue steps", name)
	}
	agentInstall := max(strings.Index(agent, "- name: Build gh-aw CLI\n"), strings.Index(agent, "- name: Copy gh-aw binary for MCP Server\n"))
	require.Less(t, agentInstall, strings.Index(agent, "User origin ordering marker"))
	require.Less(t, agentInstall, strings.Index(agent, "Start MCP Gateway"))
	if compiler.GetActionMode().IsDev() {
		// Dev mode builds from the gh-aw sources of the actions-folder checkout, never
		// from the workflow repository's workspace checkout.
		actionsCheckout := agent[strings.Index(agent, "- name: Checkout actions folder\n"):]
		require.Contains(t, actionsCheckout[:strings.Index(actionsCheckout, "persist-credentials")], "repository: github/gh-aw\n          sparse-checkout: |\n            actions\n            cmd\n            pkg\n")
		if checkout := strings.Index(agent, "- name: Checkout repository\n"); checkout >= 0 {
			require.Less(t, agentInstall, checkout)
		}
	}
}

func TestWorkQueueGlobalPreviewCompilation(t *testing.T) {
	dir := testutil.TempDir(t, "work-queue-global-preview-")
	path := filepath.Join(dir, "worker.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: claude
tools:
  work-queue:
    worker: true
safe-outputs:
  staged: false
  noop:
---
Preview the original Claim assignment without publishing facts or effects.
`), 0o600))
	compiler := NewCompiler(WithVersion("integration"))
	compiler.approve = true
	compiler.trialMode = true
	require.NoError(t, compiler.CompileWorkflow(path))
	content, err := os.ReadFile(filepath.Join(dir, "worker.lock.yml"))
	require.NoError(t, err)
	var compiled struct {
		Jobs map[string]struct {
			Steps []struct {
				ID  string            `yaml:"id"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(content, &compiled))
	want := map[string]bool{
		"work_queue_finish":    false,
		"work_queue_controls":  false,
		"process_safe_outputs": false,
	}
	for _, step := range compiled.Jobs[string(constants.SafeOutputsJobName)].Steps {
		if _, required := want[step.ID]; required {
			require.Equal(t, "true", step.Env["GH_AW_SAFE_OUTPUTS_STAGED"], step.ID)
			want[step.ID] = true
		}
	}
	for id, found := range want {
		require.True(t, found, "compiled preview is missing %s", id)
	}
}

func TestWorkQueueObserverCompilation(t *testing.T) {
	dir := testutil.TempDir(t, "work-queue-observer-")
	workflowPath := filepath.Join(dir, "observer.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
tools:
  work-queue: true
safe-outputs:
  create-issue:
    max: 1
  noop:
---
Read the queue and publish an ordinary report.
`), 0o600))
	compiler := NewCompiler(WithVersion("integration"))
	compiler.approve = true
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	content, err := os.ReadFile(filepath.Join(dir, "observer.lock.yml"))
	require.NoError(t, err)
	compiled := string(content)
	require.Contains(t, compiled, `GH_AW_WORK_QUEUE_ROLE: "observer"`)
	require.NotContains(t, compiled, "work_queue_origin")
	require.NotContains(t, compiled, "GH_AW_WORK_QUEUE_POLICY:")
	require.NotContains(t, compiled, "work_queue_finish")
	require.NotContains(t, compiled, "work_queue_controls")
	require.Contains(t, compiled, `"tools": ["work_queue_read"]`)
	require.NotContains(t, compiled, constants.WorkQueueFinishIntentMount)
	require.Contains(t, extractJobSection(compiled, "safe_outputs"), "Process Safe Outputs")
	require.Contains(t, extractJobSection(compiled, "safe_outputs"), "issues: write")
}

func TestWorkQueueRepositoryObserverCompilation(t *testing.T) {
	for _, name := range []string{"smoke-work-queue", "daily-work-queues-report"} {
		t.Run(name, func(t *testing.T) {
			source := filepath.Join("..", "..", ".github", "workflows", name+".md")
			lockPath := strings.TrimSuffix(source, ".md") + ".lock.yml"
			before, err := os.ReadFile(lockPath)
			require.NoError(t, err)
			compiler := NewCompiler(WithVersion("integration"), WithNoEmit(true), WithWorkflowIdentifier(name))
			compiler.approve = true
			data, err := compiler.ParseWorkflowFile(source)
			require.NoError(t, err)
			require.Equal(t, "observer", workQueueRuntimeRole(data))
			require.NoError(t, compiler.CompileWorkflowData(data, source))
			require.False(t, isWorkQueueParticipant(data))
			require.False(t, workQueueRequiresAssignment(data))
			require.NotNil(t, data.SafeOutputs.CreateIssues)
			build := compiler.standaloneSteps()
			require.NotContains(t, strings.Join(build.workQueuePolicyEnvironment(data), ""), "GH_AW_WORK_QUEUE_POLICY:")
			require.Empty(t, build.buildWorkQueueFinishStep(build.engineBinding, data))
			controls, err := build.buildWorkQueueControlProcessingStep(data)
			require.NoError(t, err)
			require.Empty(t, controls)
			after, err := os.ReadFile(lockPath)
			require.NoError(t, err)
			require.Equal(t, before, after, "no-emit must preserve the parent-owned repository lock")
		})
	}
}

func TestDailyWorkQueuesReportRequiresItemLevelCrossChecks(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "daily-work-queues-report.md"))
	require.NoError(t, err)
	for _, requirement := range []string{"next_offset", "worker_profile", "item-level records", "cross-check its eligibility", "dynamic campaign exclusions", "mark the count unverified"} {
		require.Contains(t, string(source), requirement)
	}
}

func TestWorkQueueStorageFieldRejected(t *testing.T) {
	for _, storage := range []string{"git", "issues", "null"} {
		t.Run(storage, func(t *testing.T) {
			dir := testutil.TempDir(t, "work-queue-storage-")
			workflowPath := filepath.Join(dir, "worker.md")
			workflow := `---
on: workflow_dispatch
engine: claude
tools:
  work-queue:
    storage: ` + storage + `
    worker: true
---

Read and finish assigned work.
`
			require.NoError(t, os.WriteFile(workflowPath, []byte(workflow), 0o600))
			compiler := NewCompiler(WithVersion("integration"))
			compiler.approve = true
			err := compiler.CompileWorkflow(workflowPath)
			require.ErrorContains(t, err, "storage")
			_, err = os.Stat(filepath.Join(dir, "worker.lock.yml"))
			require.True(t, os.IsNotExist(err), "removed storage field must not produce a lock file")
		})
	}
}

func TestWorkQueueCustomAndStandaloneAdapterCompilation(t *testing.T) {
	dir := testutil.TempDir(t, "claim-adapter-compilation-")
	workflowPath := filepath.Join(dir, "claim-worker.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: claude
tools:
  work-queue:
    worker: true
safe-outputs:
  upload-asset:
    branch: assets/trusted
  upload-code-coverage:
    target-ref: refs/heads/approved
  create-code-scanning-alert:
    target-ref: refs/heads/approved
  claim-adapters:
    code:
      mode: prepared
      effect-type: git_tree
      target-repo: owner/repo
      field-map:
        files: prepared_files
        title: title
      git-tree:
        base-revision: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
        branch-prefix: automation/code
        pull-request: true
        base-branch: main
    checks:
      mode: prepared
      effect-type: github_rest
      target-repo: owner/repo
      field-map:
        name: check_name
        head_sha: revision
      expected:
        status: completed
        conclusion: success
      request:
        method: POST
        route: /repos/{owner}/{repo}/check-runs
        permission: checks
      verifier:
        route: /repos/{owner}/{repo}/check-runs/{receipt_id}
        resource-kind: check_run
        fields:
          name: name
          head_sha: head_sha
          status: status
          conclusion: conclusion
    discussion:
      mode: prepared
      effect-type: github_graphql
      target-repo: owner/repo
      field-map:
        title: title
        body: body
        categoryId: category
      graphql:
        mutation: createDiscussion
        input-type: CreateDiscussionInput
        response-field: discussion
        resource-type: Discussion
        resource-kind: discussion
        repository-input: repositoryId
        repository-field: repository.nameWithOwner
        number-field: number
        permission: discussions
        fields:
          title: title
          body: body
          categoryId: category.id
    prepared:
      mode: prepared
      effect-type: update_issue
      target-repo: owner/repo
      field-map:
        body: content
        item_number: number
    scripted:
      mode: script
      effect-type: add_comment
      target-repo: owner/repo
      field-map:
        body: content
        item_number: number
    raw_steps:
      mode: prepared
      effect-type: update_issue
      target-repo: owner/repo
      field-map:
        body: content
        item_number: number
  jobs:
    discussion:
      steps:
        - run: node prepare-discussion.cjs "$GH_AW_CLAIM_INPUT" "$GH_AW_CLAIM_OUTPUT"
    code:
      steps:
        - run: node prepare-code.cjs "$GH_AW_CLAIM_INPUT" "$GH_AW_CLAIM_OUTPUT"
    checks:
      steps:
        - run: node prepare-check.cjs "$GH_AW_CLAIM_INPUT" "$GH_AW_CLAIM_OUTPUT"
    prepared:
      env:
        PREPARER_MODE: data-only
      steps:
        - run: node prepare.cjs "$GH_AW_CLAIM_INPUT" "$GH_AW_CLAIM_OUTPUT"
  scripts:
    scripted:
      script: |
        return { content: item.content, number: item.number };
  steps:
    - run: node raw.cjs "$GH_AW_CLAIM_INPUT" "$GH_AW_CLAIM_OUTPUT"
---
Process original immutable Claims.
`), 0o600))
	compiler := NewCompiler(WithVersion("integration"))
	compiler.approve = true
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	content, err := os.ReadFile(filepath.Join(dir, "claim-worker.lock.yml"))
	require.NoError(t, err)
	compiled := string(content)
	require.NotContains(t, compiled, "\n  upload_assets:")
	require.NotContains(t, compiled, "\n  upload_code_coverage:")
	require.NotContains(t, compiled, "\n  upload_code_scanning_sarif:")
	require.NotContains(t, compiled, "\n  prepared:")
	for _, name := range []string{"code", "checks", "discussion", "prepared", "scripted", "raw_steps"} {
		job := extractJobSection(compiled, "work_queue_prepare_"+name+"_0")
		require.NotContains(t, job, "matrix:")
		require.Contains(t, job, "contents: read")
		require.NotContains(t, job, "contents: write")
		require.NotContains(t, job, "issues: write")
		require.Contains(t, job, "path: /tmp/gh-aw/claims/")
		require.Contains(t, job, "steps.redact_secrets.outcome == 'success'")
		install := max(strings.Index(job, "- name: Build gh-aw CLI\n"), strings.Index(job, "- name: Copy gh-aw binary for MCP Server\n"))
		require.Positive(t, install, "job %s installs the gh-aw binary", name)
		require.Less(t, install, strings.Index(job, "work-queue step prepare-claim-adapter"))
	}
	require.Contains(t, extractJobSection(compiled, "work_queue_prepare_prepared_0"), "PREPARER_MODE")
	require.Contains(t, extractJobSection(compiled, "work_queue_prepare_scripted_0"), "claim_script_runner.cjs")
	trusted := extractJobSection(compiled, "safe_outputs")
	require.Contains(t, trusted, "checks: write")
	require.Contains(t, trusted, "contents: write")
	require.Contains(t, trusted, "pull-requests: write")
	require.Contains(t, trusted, "git_tree")
	require.Contains(t, trusted, "artifact-ids: ${{ needs.work_queue_prepare_code_0.outputs.artifact_id }}")
	require.NotContains(t, trusted, "work_queue_prepare_code_1")
	require.NotContains(t, trusted, "node prepare-code.cjs")
	require.Contains(t, trusted, "github_rest")
	require.Contains(t, trusted, "github_graphql")
	require.Contains(t, trusted, "discussions: write")
	require.Contains(t, trusted, "artifact-ids: ${{ needs.work_queue_prepare_discussion_0.outputs.artifact_id }}")
	require.NotContains(t, trusted, "node prepare-discussion.cjs")
	require.Contains(t, trusted, "work-queue step controls")
	require.Less(t, strings.Index(trusted, "work-queue step controls"), strings.Index(trusted, "work-queue step finish"))
	require.Contains(t, trusted, "receipt_id")
	require.Contains(t, trusted, "artifact-ids: ${{ needs.work_queue_prepare_checks_0.outputs.artifact_id }}")
	require.NotContains(t, trusted, "node raw.cjs")
	require.NotContains(t, trusted, "node prepare.cjs")
	require.Contains(t, trusted, "Download Claim-scoped staged assets")
	require.Contains(t, trusted, "Download Claim-scoped coverage reports")
	require.Contains(t, trusted, "code-quality: write")
	require.NotContains(t, trusted, "Configure Safe Output Scripts")
	require.Contains(t, trusted, "artifact-ids: ${{ needs.work_queue_prepare_prepared_0.outputs.artifact_id }}")
	require.Contains(t, trusted, "claim_adapters")
	require.Contains(t, trusted, "always()")
}

func TestWorkQueueDispatchCompilerConfiguration(t *testing.T) {
	dir := testutil.TempDir(t, "work-queue-dispatch-")
	workflowsDir := filepath.Join(dir, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o700))
	workerPath := filepath.Join(workflowsDir, "worker.md")
	require.NoError(t, os.WriteFile(workerPath, []byte(`---
on:
  workflow_dispatch:
tools:
  work-queue:
    worker: true
---
Process the assigned work.
`), 0o600))
	dispatcherPath := filepath.Join(workflowsDir, "dispatcher.md")
	require.NoError(t, os.WriteFile(dispatcherPath, []byte(`---
on: workflow_dispatch
tools:
  work-queue: true
  repo-memory: true
safe-outputs:
  dispatch-workflow:
    workflows: [worker]
---
Read the queue and dispatch an available Work identity.
`), 0o600))
	compiler := NewCompiler(WithVersion("integration"))
	compiler.approve = true
	require.NoError(t, compiler.CompileWorkflow(dispatcherPath))
	compiled, err := os.ReadFile(filepath.Join(workflowsDir, "dispatcher.lock.yml"))
	require.NoError(t, err)
	require.Contains(t, string(compiled), `work_queue_enabled`)
	require.Contains(t, string(compiled), `work_queue_workflows`)
	require.Contains(t, string(compiled), "push_repo_memory.cjs")
	require.NotContains(t, string(compiled), "WORK_QUEUE_HMAC_SECRET")
	require.NotContains(t, string(compiled), "capture_work_queue_intent_origin.cjs")
	require.NotContains(t, string(compiled), "GH_AW_WORK_QUEUE_INTENT_ORIGIN")
	require.Contains(t, string(compiled), "GH_AW_WORK_QUEUE_POLICY:")
	require.Contains(t, string(compiled), `\"version\":6`)
	inputs, err := extractWorkflowDispatchInputs(filepath.Join(workflowsDir, "dispatcher.lock.yml"))
	require.NoError(t, err)
	require.NotContains(t, inputs, WorkQueueClaimInputName)
}

func TestWorkQueueRepositoryObserversUseOrdinaryOutputs(t *testing.T) {
	for _, name := range []string{"daily-work-queues-report", "smoke-work-queue"} {
		t.Run(name, func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithVersion("integration"), WithWorkflowIdentifier(name))
			data, err := compiler.ParseWorkflowFile(filepath.Join("../../.github/workflows", name+".md"))
			require.NoError(t, err)
			require.Equal(t, "observer", workQueueRuntimeRole(data))
			require.False(t, workQueueRequiresAssignment(data))
			require.NotNil(t, data.SafeOutputs)
			require.NotNil(t, data.SafeOutputs.CreateIssues)
			build := compiler.standaloneSteps()
			require.Empty(t, build.buildWorkQueueFinishStep(build.engineBinding, data))
			controlSteps, err := build.buildWorkQueueControlProcessingStep(data)
			require.NoError(t, err)
			require.Empty(t, controlSteps)
			permissions, _ := safeOutputsJobPermissions(data)
			require.Contains(t, permissions.RenderToYAML(), "issues: write")
			require.NotContains(t, permissions.RenderToYAML(), "contents: write")
			require.NotContains(t, permissions.RenderToYAML(), "actions: write")
			require.Equal(t, []string{"work_queue_read"}, workQueueMCPToolNames(data))
			require.NoError(t, compiler.CompileWorkflow(filepath.Join("../../.github/workflows", name+".md")))
		})
	}
}

func TestWorkQueueRepositoryObserversEmitProtectedOrdinaryOutputs(t *testing.T) {
	for _, name := range []string{"daily-work-queues-report", "smoke-work-queue"} {
		t.Run(name, func(t *testing.T) {
			directory := filepath.Join(testutil.TempDir(t, "repository-observer-emission-"), ".github", "workflows")
			require.NoError(t, os.MkdirAll(filepath.Join(directory, "shared"), 0o700))
			for _, relative := range []string{name + ".md", filepath.Join("shared", "reporting.md")} {
				source, err := os.ReadFile(filepath.Join("../../.github/workflows", relative))
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(directory, relative), source, 0o600))
			}
			filename := filepath.Join(directory, name+".md")
			compiler := NewCompiler(WithVersion("integration"), WithWorkflowIdentifier(name))
			compiler.approve = true
			data, err := compiler.ParseWorkflowFile(filename)
			require.NoError(t, err)
			require.Equal(t, "observer", workQueueRuntimeRole(data))
			require.NoError(t, compiler.CompileWorkflowData(data, filename), "compile the actual repository source with emission enabled")
			content, err := os.ReadFile(filepath.Join(directory, name+".lock.yml"))
			require.NoError(t, err)
			compiled := string(content)
			require.Contains(t, compiled, `GH_AW_WORK_QUEUE_ROLE: "observer"`)
			require.NotContains(t, compiled, "GH_AW_WORK_QUEUE_POLICY:")
			require.NotContains(t, compiled, "GH_AW_WORK_QUEUE_INTENT_ORIGIN:")
			require.NotContains(t, compiled, "work_queue_finish")
			require.NotContains(t, compiled, "work_queue_controls")
			require.NotContains(t, compiled, constants.WorkQueueFinishIntentMount)
			require.Contains(t, compiled, `"tools": ["work_queue_read"]`)
			safeOutputs := extractJobSection(compiled, string(constants.SafeOutputsJobName))
			require.Contains(t, safeOutputs, "issues: write")
			require.NotContains(t, safeOutputs, "contents: write")
			require.NotContains(t, safeOutputs, "actions: write")
			require.Contains(t, safeOutputs, "Process Safe Outputs")
			var document struct {
				Jobs map[string]struct {
					Steps []struct {
						ID  string            `yaml:"id"`
						Env map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &document))
			var registry map[string]json.RawMessage
			for _, step := range document.Jobs[string(constants.SafeOutputsJobName)].Steps {
				if step.ID == "process_safe_outputs" {
					require.NoError(t, json.Unmarshal([]byte(step.Env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"]), &registry))
				}
			}
			require.Contains(t, registry, "create_issue")
			if name == "smoke-work-queue" {
				require.Contains(t, registry, "noop")
			}
		})
	}
}

func TestWorkQueueSmokeVerification(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/smoke-work-queue.md")
	require.NoError(t, err)
	dir := testutil.TempDir(t, "work-queue-smoke-")
	workflowPath := filepath.Join(dir, "smoke-work-queue.md")
	require.NoError(t, os.WriteFile(workflowPath, source, 0o600))
	require.NoError(t, NewCompiler(WithVersion("integration"), WithWorkflowIdentifier("smoke-work-queue")).CompileWorkflow(workflowPath))

	lock, err := os.ReadFile(filepath.Join(dir, "smoke-work-queue.lock.yml"))
	require.NoError(t, err)
	var compiled struct {
		Jobs map[string]struct {
			Needs any
			Steps []struct {
				Name string
				Run  string
			}
		}
	}
	require.NoError(t, yaml.Unmarshal(lock, &compiled))
	job, ok := compiled.Jobs["verify_smoke_result"]
	require.True(t, ok)
	require.Contains(t, job.Needs, "safe_outputs", "failure issues must be processed before failing the smoke run")
	var script string
	for _, step := range job.Steps {
		if step.Name == "Verify smoke result" {
			script = step.Run
		}
	}
	require.NotEmpty(t, script)

	for _, tc := range []struct {
		name    string
		outputs string
		intent  string
		success bool
	}{
		{"observer success", "{\"type\":\"noop\"}\n", "", true},
		{"reported failure", "{\"type\":\"create_issue\"}\n", "", false},
		{"failure with noop", "{\"type\":\"noop\"}\n{\"type\":\"create_issue\"}\n", "", false},
		{"unexpected worker completion", "{\"type\":\"noop\"}\n", "{\"outcome\":\"completed\"}\n", false},
		{"cancelled", "{\"type\":\"noop\"}\n", "{\"outcome\":\"cancelled\"}\n", false},
		{"missing noop", "", "{\"outcome\":\"completed\"}\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(evidence, "safeoutputs.jsonl"), []byte(tc.outputs), 0o600))
			if tc.intent != "" {
				require.NoError(t, os.WriteFile(filepath.Join(evidence, "work-queue.finish.jsonl"), []byte(tc.intent), 0o600))
			}
			output, err := exec.Command("bash", "-e", "-c", strings.ReplaceAll(script, "/tmp/gh-aw/", evidence+"/")).CombinedOutput()
			if tc.success {
				require.NoError(t, err, "%s", output)
			} else {
				require.Error(t, err, "%s", output)
			}
		})
	}
}

func TestCopilotWorkQueueWorkerToolTransports(t *testing.T) {
	memory, err := json.Marshal(workQueueMemoryFixture())
	require.NoError(t, err)
	allowTool := regexp.MustCompile(`--allow-tool (?:'([^']*)'|(\S+))`)
	for _, entry := range []struct {
		cliProxy    bool
		allowSubmit bool
	}{{false, false}, {false, true}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("cli-proxy=%t/allow-submit=%t", entry.cliProxy, entry.allowSubmit), func(t *testing.T) {
			lock := compileWorkflowAndReadLock(t, fmt.Sprintf(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
  copilot-requests: write
tools:
  cli-proxy: %t
  bash: [echo]
  work-queue:
    worker: true
    require-assignment: true
    allow-submit: %t
    memory: %s
---`, entry.cliProxy, entry.allowSubmit, memory))
			var compiled struct {
				Jobs map[string]struct {
					Steps []struct {
						ID  string `yaml:"id"`
						Run string `yaml:"run"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
			var execution, gateway string
			for _, step := range compiled.Jobs["agent"].Steps {
				switch step.ID {
				case "agentic_execution":
					execution = step.Run
				case "start-mcp-gateway":
					gateway = step.Run
				}
			}
			require.NotEmpty(t, execution)
			require.NotEmpty(t, gateway)
			require.NotContains(t, execution, "--allow-all-tools")

			counts := map[string]int{}
			for _, match := range allowTool.FindAllStringSubmatch(strings.ReplaceAll(execution, `'\''`, "'"), -1) {
				counts[match[1]+match[2]]++
			}
			require.Equal(t, 1, counts["shell(echo)"])
			require.Equal(t, 1, counts["shell(work-queue:*)"])
			expectedTools := []string{"work_queue_read", "work_queue_claim_finish"}
			if entry.allowSubmit {
				expectedTools = append(expectedTools, "work_queue_submit", "work_queue_dispatch_next")
			}
			for value := range counts {
				require.NotContains(t, []string{"shell", "work-queue", "work-queue(*)"}, value)
				if strings.HasPrefix(value, "work-queue(") {
					require.Contains(t, expectedTools, strings.TrimSuffix(strings.TrimPrefix(value, "work-queue("), ")"))
				}
			}
			excluded := false
			if _, list, found := strings.Cut(gateway, "export GH_AW_MCP_CLI_SERVERS='"); found {
				list, _, _ = strings.Cut(list, "'")
				var servers []string
				require.NoError(t, json.Unmarshal([]byte(list), &servers))
				excluded = slices.Contains(servers, "work-queue")
			}
			if !entry.cliProxy {
				for _, tool := range expectedTools {
					require.Equal(t, 1, counts["work-queue("+tool+")"])
				}
				require.False(t, excluded)
			} else {
				for _, tool := range expectedTools {
					require.Zero(t, counts["work-queue("+tool+")"])
				}
				require.True(t, excluded)
			}
		})
	}
}

func TestWorkQueueScheduledWorkerCompilation(t *testing.T) {
	dir := testutil.TempDir(t, "work-queue-scheduled-worker-")
	workflowPath := filepath.Join(dir, "work-queue-scheduled-worker.md")
	const schedule = "  schedule:\n    - cron: \"17 9 * * *\"\n"
	workflow := `---
on:
` + schedule + `  workflow_dispatch:
  skip-if-match: "is:issue is:open in:title sentinel"
engine: claude
tools:
  work-queue:
    worker: true
    require-assignment: true
safe-outputs:
  create-issue:
    max: 1
---

Run the scheduled mission.
`
	const schedulePool = "    schedule-pool: daily\n"
	workflow = strings.Replace(workflow, "    require-assignment: true\n", "    require-assignment: true\n"+schedulePool, 1)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, RepoConfigFileName), []byte(`{"work_queue":{"pools":{"daily":{"concurrency":6}}}}`), 0o600))
	compileErr := func(source string) error {
		t.Helper()
		require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o600))
		compiler := NewCompiler(WithVersion("integration"))
		compiler.gitRoot = dir
		compiler.approve = true
		return compiler.CompileWorkflow(workflowPath)
	}
	compile := func(source string) (string, map[string]any) {
		t.Helper()
		require.NoError(t, compileErr(source))
		content, err := os.ReadFile(filepath.Join(dir, "work-queue-scheduled-worker.lock.yml"))
		require.NoError(t, err)
		var parsed map[string]any
		require.NoError(t, yaml.Unmarshal(content, &parsed))
		return string(content), parsed
	}

	compiled, parsed := compile(workflow)
	require.Equal(t, "gh-aw-work-queue-scheduled-worker-${{ github.run_id }}", parsed["concurrency"].(map[string]any)["group"])

	on := parsed["on"].(map[string]any)
	require.Equal(t, "17 9 * * *", on["schedule"].([]any)[0].(map[string]any)["cron"])
	require.Contains(t, on["workflow_dispatch"].(map[string]any)["inputs"].(map[string]any), "work_queue_assignment")

	jobs := parsed["jobs"].(map[string]any)
	require.NotContains(t, jobs[string(constants.AgentJobName)].(map[string]any), "concurrency")
	scheduleJob := jobs[workQueueScheduleJobName].(map[string]any)
	require.Equal(t, string(constants.PreActivationJobName), scheduleJob["needs"])
	scheduleIf := scheduleJob["if"].(string)
	require.Contains(t, scheduleIf, "github.event_name == 'schedule'")
	require.Contains(t, scheduleIf, "needs.pre_activation.outputs.activated == 'true'")
	require.Equal(t, map[string]any{"actions": "read", "contents": "write"}, scheduleJob["permissions"])
	require.NotContains(t, scheduleJob, "environment")
	scheduleSection := extractJobSection(compiled, workQueueScheduleJobName)
	require.Contains(t, scheduleSection, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step schedule`)
	scheduleInstall := max(strings.Index(scheduleSection, "- name: Build gh-aw CLI\n"), strings.Index(scheduleSection, "- name: Copy gh-aw binary for MCP Server\n"))
	require.Positive(t, scheduleInstall)
	require.Less(t, scheduleInstall, strings.Index(scheduleSection, "work-queue step schedule"))
	require.Contains(t, scheduleSection, `GH_AW_WORKFLOW_ID: "work-queue-scheduled-worker"`)
	require.Contains(t, scheduleSection, `GH_AW_WORK_QUEUE_SCHEDULE_POOL: "daily"`)
	require.Contains(t, scheduleSection, "GH_AW_WORK_QUEUE_POLICY")
	require.NotContains(t, scheduleSection, "GH_AW_WORK_QUEUE_ROLE")

	for name, value := range jobs {
		condition, _ := value.(map[string]any)["if"].(string)
		switch name {
		case workQueueScheduleJobName:
		case string(constants.PreActivationJobName):
			require.NotContains(t, condition, "!= 'schedule'")
		default:
			require.True(t, strings.HasPrefix(condition, "${{ github.event_name != 'schedule'"), "jobs.%s.if = %q", name, condition)
		}
	}

	guarded := strings.Replace(workflow, "  workflow_dispatch:\n", "  workflow_dispatch:\n  manual-approval: approvals\n  needs: [authorize]\n", 1)
	guarded = strings.Replace(guarded, "safe-outputs:\n", `jobs:
  activation:
    needs: [authorize]
    if: needs.authorize.result == 'success'
  authorize:
    runs-on: ubuntu-latest
    steps:
      - run: echo authorized
safe-outputs:
`, 1)
	_, guardedParsed := compile(guarded)
	guardedJobs := guardedParsed["jobs"].(map[string]any)
	guardedSchedule := guardedJobs[workQueueScheduleJobName].(map[string]any)
	require.Contains(t, guardedSchedule["needs"], "authorize")
	require.Contains(t, guardedSchedule["if"], "needs.authorize.result == 'success'")
	require.Equal(t, "approvals", guardedSchedule["environment"])
	authorizationIf, _ := guardedJobs["authorize"].(map[string]any)["if"].(string)
	require.NotContains(t, authorizationIf, "!= 'schedule'")

	compiled, _ = compile(strings.Replace(workflow, schedulePool, "", 1))
	require.Contains(t, extractJobSection(compiled, workQueueScheduleJobName), `GH_AW_WORK_QUEUE_SCHEDULE_POOL: "default"`)

	_, parsed = compile(strings.Replace(workflow, "  workflow_dispatch:\n", "  workflow_dispatch:\n  manual-approval: approvers\n", 1))
	approval := parsed["jobs"].(map[string]any)[workQueueScheduleJobName].(map[string]any)
	require.Equal(t, parsed["jobs"].(map[string]any)["activation"].(map[string]any)["environment"], approval["environment"])
	require.NotEmpty(t, approval["environment"])

	err := compileErr(strings.Replace(workflow, "safe-outputs:\n", "jobs:\n  work_queue_schedule:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo injected\nsafe-outputs:\n", 1))
	require.ErrorContains(t, err, "jobs.work_queue_schedule is compiler-owned and cannot be customized")

	err = compileErr(strings.Replace(workflow, "engine: claude\n", "engine: claude\nif: github.event_name == 'schedule'\n", 1))
	require.ErrorContains(t, err, "a condition on github.event_name or github.event.schedule cannot hold")
	err = compileErr(strings.Replace(workflow, "schedule-pool: daily", "schedule-pool: weekly", 1))
	require.ErrorContains(t, err, `tools.work-queue.schedule-pool: pool "weekly" is not configured in .github/workflows/aw.json work_queue.pools`)

	err = compileErr(strings.Replace(workflow, schedule, "", 1))
	require.ErrorContains(t, err, "tools.work-queue.schedule-pool: requires worker: true and on.schedule")

	compiled, parsed = compile(strings.Replace(strings.Replace(workflow, schedule, "", 1), schedulePool, "", 1))
	require.NotContains(t, parsed["jobs"].(map[string]any), workQueueScheduleJobName)
	require.NotContains(t, compiled, "github.event_name != 'schedule'")
}

func TestWorkQueueBackoffCompilation(t *testing.T) {
	dir := testutil.TempDir(t, "work-queue-backoff-")
	workflowsDir := filepath.Join(dir, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
	compile := func(name, source string) (string, map[string]any) {
		t.Helper()
		path := filepath.Join(workflowsDir, name+".md")
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		compiler := NewCompiler(WithVersion("integration"))
		compiler.gitRoot = dir
		compiler.approve = true
		compiler.SetWorkflowIdentifier(name + ".md")
		require.NoError(t, compiler.CompileWorkflow(path))
		content, err := os.ReadFile(filepath.Join(workflowsDir, name+".lock.yml"))
		require.NoError(t, err)
		var parsed map[string]any
		require.NoError(t, yaml.Unmarshal(content, &parsed))
		return string(content), parsed
	}

	t.Run("scheduled worker gates its schedule job", func(t *testing.T) {
		compiled, _ := compile("scheduled-worker", `---
on:
  schedule: daily
  workflow_dispatch:
engine: claude
tools:
  work-queue:
    worker: true
    backoff-size: 2
    backoff-step: 1
---
Run the scheduled mission.
`)
		scheduleSection := extractJobSection(compiled, workQueueScheduleJobName)
		require.Contains(t, scheduleSection, "GH_AW_WORK_QUEUE_BACKOFF")
		require.Contains(t, scheduleSection, `\"size\":2,\"step\":1`)
		require.NotContains(t, compiled, string(constants.CheckWorkQueueBackoffStepID))
	})

	t.Run("scheduled dispatcher gates pre_activation", func(t *testing.T) {
		require.NoError(t, os.WriteFile(filepath.Join(workflowsDir, "worker.md"), []byte("---\non: workflow_dispatch\ntools:\n  work-queue:\n    worker: true\n---\nProcess queue work.\n"), 0o600))
		compiled, parsed := compile("dispatcher", `---
on:
  schedule: daily around 12:00
engine: claude
tools:
  work-queue:
    backoff-size: 3
safe-outputs:
  dispatch-workflow:
    workflows: [worker]
---
Dispatch queued work.
`)
		preActivation := parsed["jobs"].(map[string]any)[string(constants.PreActivationJobName)].(map[string]any)
		var stepIDs []string
		for _, step := range preActivation["steps"].([]any) {
			if id, ok := step.(map[string]any)["id"].(string); ok {
				stepIDs = append(stepIDs, id)
			}
		}
		require.Contains(t, stepIDs, string(constants.CheckWorkQueueBackoffStepID))
		permissions := preActivation["permissions"].(map[string]any)
		require.Equal(t, "read", permissions["actions"])
		require.Equal(t, "read", permissions["contents"])
		require.Contains(t, preActivation["outputs"].(map[string]any)["activated"], "steps.check_work_queue_backoff.outputs.work_queue_backoff_ok == 'true'")
		preActivationSection := extractJobSection(compiled, string(constants.PreActivationJobName))
		install := max(strings.Index(preActivationSection, "- name: Build gh-aw CLI\n"), strings.Index(preActivationSection, "- name: Copy gh-aw binary for MCP Server\n"))
		require.Positive(t, install, "pre_activation installs the gh-aw binary the backoff check runs")
		require.Less(t, install, strings.Index(preActivationSection, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step backoff`))
		require.Contains(t, preActivationSection, "GH_AW_WORK_QUEUE_TOKEN: ${{ secrets.GITHUB_TOKEN }}")
	})
}
