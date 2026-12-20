//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	checkoutslice "github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workflowCallRepo is the expression injected into the repository: field of the
// activation-job checkout step when a workflow_call trigger is detected.
// The resolve-host-repo step uses job.workflow_repository to identify
// the platform repo, correctly handling all relay patterns including cross-repo
// and cross-org scenarios.
const workflowCallRepo = "${{ steps.resolve-host-repo.outputs.target_repo }}"

// workflowCallRef is the expression injected into the ref: field of the activation-job
// checkout step when a workflow_call trigger is detected without inlined imports.
// Uses target_checkout_ref (job.workflow_sha) for immutable pinning to the exact executing revision.
const workflowCallRef = "${{ steps.resolve-host-repo.outputs.target_checkout_ref }}"

// pullRequestActivationRef pins activation-time runtime imports and skills to base
// branch content for pull request events, while preserving existing checkout refs
// for non-PR events in mixed-trigger workflows.
const pullRequestActivationRef = "${{ (github.event_name == 'pull_request' || github.event_name == 'pull_request_review' || github.event_name == 'pull_request_review_comment') && github.event.pull_request != null && github.event.pull_request.base.sha || github.sha }}"

// sameRepoCondition is the if: condition injected into the .github checkout step when
// no custom activation token is configured. It restricts the checkout to same-repo
// workflow_call invocations to prevent failures when GITHUB_TOKEN cannot read a private
// callee repository in cross-repo scenarios.
const sameRepoCondition = "steps.resolve-host-repo.outputs.target_repo == github.repository"

func TestActivationArtifactUploadRunsAfterSuccessOrFailure(t *testing.T) {
	compiler := newJobBuilderCompiler()
	job, _, err := compiler.buildActivationJob(&WorkflowData{DisplayName: "Test Workflow"}, false, "", "test.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.Steps, "")
	uploadStep := extractWorkflowStepByName(t, steps, "Upload activation artifact")
	assert.Contains(t, uploadStep, "if: success() || failure()")
	assert.NotContains(t, uploadStep, "if: always()")
	for _, filename := range []string{"system.txt", "user.txt", "prompt.txt", "prompt-literal-values.json"} {
		assert.Contains(t, uploadStep, "/tmp/gh-aw/aw-prompts/"+filename)
	}
}

func TestDynamicWorkflowsSavedWhenPRCheckoutDisabled(t *testing.T) {
	enabled, disabled := true, false
	engine := NewClaudeEngine()
	engine.id = "dynamic-test"
	compiler := newJobBuilderCompiler()
	require.NoError(t, compiler.engineRegistry.Register(engine))
	data := &WorkflowData{
		DisplayName: "Dynamic workflows",
		Engine: &EngineConfig{
			ID:               "dynamic-test",
			DynamicWorkflows: &enabled,
		},
		Checkout: checkoutslice.Resolved{Entries: []*CheckoutConfig{{PullRequest: &disabled}}},
	}
	job, _, err := compiler.buildActivationJob(data, false, "", "dynamic.lock.yml")
	require.NoError(t, err)
	steps := strings.Join(job.Steps, "")
	save := extractWorkflowStepByName(t, steps, "Save agent config folders for base branch restoration")
	assert.Contains(t, save, `GH_AW_AGENT_FOLDERS: ".agents .claude .github"`)
	assert.Contains(t, extractWorkflowStepByName(t, steps, "Upload activation artifact"), "/tmp/gh-aw/base")
	assert.Less(t, strings.Index(steps, "Save agent config folders for base branch restoration"), strings.Index(steps, "Upload activation artifact"))
}

func TestClaudeWorkflowsNotSavedWhenDynamicWorkflowsDisabled(t *testing.T) {
	disabled := false
	data := &WorkflowData{
		DisplayName: "Claude workflows",
		Engine: &EngineConfig{
			ID:               "claude",
			DynamicWorkflows: &disabled,
		},
		Checkout: checkoutslice.Resolved{Entries: []*CheckoutConfig{{PullRequest: &disabled}}},
	}
	job, _, err := newJobBuilderCompiler().buildActivationJob(data, false, "", "claude.lock.yml")
	require.NoError(t, err)

	assert.NotContains(t, strings.Join(job.Steps, ""), "Save agent config folders for base branch restoration")
}

func TestActivationSnapshotCheckoutIncludesSymlinkTargets(t *testing.T) {
	disabled := false
	for _, tt := range []struct {
		name        string
		data        *WorkflowData
		wantFull    bool
		wantRepoRef bool
	}{
		{name: "default snapshot", data: &WorkflowData{DisplayName: "test", Engine: &EngineConfig{ID: "claude"}, Permissions: permissions.NewContentsRead()}, wantFull: true},
		{name: "no snapshot", data: &WorkflowData{
			DisplayName: "test",
			Checkout:    checkoutslice.Resolved{Entries: []*CheckoutConfig{{PullRequest: &disabled}}},
			Engine:      &EngineConfig{ID: "claude", DynamicWorkflows: &disabled},
		}},
		{name: "checkout disabled", data: &WorkflowData{
			DisplayName: "test",
			Engine:      &EngineConfig{ID: "claude"},
			Permissions: permissions.NewContentsRead(),
			Checkout:    checkoutslice.Resolved{Disabled: true},
		}},
		{name: "pull request target", data: &WorkflowData{DisplayName: "test", Engine: &EngineConfig{ID: "claude"}, Permissions: permissions.NewContentsRead(), Triggers: TriggerSummary{HasPullRequestTarget: true}}},
		{name: "no contents permission", data: &WorkflowData{DisplayName: "test", Engine: &EngineConfig{ID: "claude"}, Permissions: permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead})}},
		{name: "different root repository", data: &WorkflowData{
			DisplayName: "test",
			Engine:      &EngineConfig{ID: "claude"},
			Permissions: permissions.NewContentsRead(),
			Checkout:    checkoutslice.Resolved{Entries: []*CheckoutConfig{{Repository: "other/repo"}}},
		}},
		{name: "reusable workflow", data: &WorkflowData{DisplayName: "test", Engine: &EngineConfig{ID: "claude"}, Triggers: TriggerSummary{YAML: `"on":
  workflow_call:`}, Permissions: permissions.NewContentsRead()}, wantFull: true, wantRepoRef: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			job, _, err := newJobBuilderCompiler().buildActivationJob(tt.data, false, "", "test.lock.yml")
			require.NoError(t, err)
			steps := strings.Join(job.Steps, "")
			if tt.wantFull {
				checkout := extractWorkflowStepByName(t, steps, "Checkout base repository snapshot")
				assert.NotContains(t, checkout, "sparse-checkout:")
				assert.Contains(t, checkout, "persist-credentials: false")
				assert.Contains(t, checkout, "fetch-depth: 1")
				assert.Less(t, strings.Index(steps, checkout), strings.Index(steps, "Save agent config folders for base branch restoration"))
				if tt.wantRepoRef {
					assert.Contains(t, checkout, "repository: "+workflowCallRepo)
					assert.Contains(t, checkout, "ref: "+workflowCallRef)
					assert.Contains(t, checkout, sameRepoCondition)
				}
			} else {
				checkout := extractWorkflowStepByName(t, steps, "Checkout .github and .agents folders")
				assert.Contains(t, checkout, "sparse-checkout:")
				assert.NotContains(t, steps, "Save agent config folders for base branch restoration")
			}
		})
	}
}

func TestCopilotDynamicWorkflowsSnapshotWithPRCheckoutDisabled(t *testing.T) {
	enabled, disabled := true, false
	for _, tt := range []struct {
		name    string
		setting *bool
		want    bool
	}{
		{name: "default"},
		{name: "enabled", setting: &enabled, want: true},
		{name: "disabled", setting: &disabled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				DisplayName: "Copilot workflows",
				Engine: &EngineConfig{
					ID:               "copilot",
					DynamicWorkflows: tt.setting,
				},
				Checkout: checkoutslice.Resolved{Entries: []*CheckoutConfig{{PullRequest: &disabled}}},
			}
			job, _, err := newJobBuilderCompiler().buildActivationJob(data, false, "", "copilot.lock.yml")
			require.NoError(t, err)
			steps := strings.Join(job.Steps, "")
			if tt.want {
				save := extractWorkflowStepByName(t, steps, "Save agent config folders for base branch restoration")
				assert.Contains(t, save, `GH_AW_AGENT_FOLDERS: ".agents .github"`)
				assert.Contains(t, extractWorkflowStepByName(t, steps, "Upload activation artifact"), "/tmp/gh-aw/base")
			} else {
				assert.NotContains(t, steps, "Save agent config folders for base branch restoration")
			}
		})
	}
}

func TestWorkQueueSnapshotIsPreparedAndUploaded(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "Work Queue",
		Tools:       &ToolsConfig{WorkQueue: workQueueObserverSlice()},
	}
	job, _, err := compiler.buildActivationJob(data, false, "", "queue.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.Steps, "")
	snapshotStep := extractWorkflowStepByName(t, steps, "Snapshot work queue state")
	assert.Contains(t, snapshotStep, `"${RUNNER_TEMP}/gh-aw/gh-aw" work-queue step snapshot`)
	uploadStep := extractWorkflowStepByName(t, steps, "Upload activation artifact")
	assert.Contains(t, uploadStep, "/tmp/gh-aw/work-queue.snapshot.json")
	assert.Contains(t, job.Permissions.RenderToYAML(), "contents: read")
	assert.Contains(t, job.Permissions.RenderToYAML(), "actions: read")
	assert.NotContains(t, job.Outputs, "work_queue_origin")
	assert.NotContains(t, job.Outputs, workQueueAssignmentSettledOutput)
}

func TestWorkQueueWorkerActivationCanPublishOnlyTrustedBindingBeforeEffects(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{ActivationChecks: activationchecks.Config{StaleCheck: activationchecks.StaleCheckDisabled}},
		Tools:    &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
	}
	require.NoError(t, validateWorkQueueConfiguration(data))
	job, _, err := newJobBuilderCompiler().buildActivationJob(data, false, "", "worker.lock.yml")
	require.NoError(t, err)
	assert.Contains(t, job.Permissions.RenderToYAML(), "contents: write")
	assert.Contains(t, job.Permissions.RenderToYAML(), "actions: read")
	assert.Contains(t, strings.Join(job.Steps, ""), `GH_AW_WORK_QUEUE_ROLE: "worker"`)
	assert.Equal(t, "${{ steps.work_queue_snapshot.outputs.work_queue_assignment_settled }}", job.Outputs[workQueueAssignmentSettledOutput])
}

func TestWorkQueueActivationDevCheckoutKeepsCLIBuildAction(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{ActivationChecks: activationchecks.Config{StaleCheck: activationchecks.StaleCheckDisabled}},
		Tools:    &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
	}
	compiler := newJobBuilderCompiler()
	compiler.actionMode = ActionModeDev
	job, _, err := compiler.buildActivationJob(data, false, "", "worker.lock.yml")
	require.NoError(t, err)
	steps := strings.Join(job.Steps, "")
	assert.Contains(t, steps, "uses: ./actions/setup-cli/dev")
	assert.Contains(t, extractWorkflowStepByName(t, steps, "Checkout .github and .agents folders"), "            actions/setup\n            actions/setup-cli/dev\n")
}

func TestActivationInfoArtifactUpload(t *testing.T) {
	t.Run("uploads archived info artifact", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		job, _, err := compiler.buildActivationJob(&WorkflowData{DisplayName: "Test Workflow"}, false, "", "test.lock.yml")
		require.NoError(t, err)
		require.NotNil(t, job)

		uploadStep := extractWorkflowStepByName(t, strings.Join(job.Steps, ""), "Upload info artifact")
		assert.Contains(t, uploadStep, "if: success() || failure()")
		assert.Contains(t, uploadStep, "name: info")
		assert.Contains(t, uploadStep, "path: /tmp/gh-aw/aw_info.json")
		assert.Contains(t, uploadStep, "if-no-files-found: ignore")
		assert.NotContains(t, uploadStep, "skip-archive")
		assert.NotContains(t, uploadStep, "unarchived-artifact")
		assert.NotContains(t, uploadStep, "retention-days")
	})

	t.Run("uses GHES-compatible upload action", func(t *testing.T) {
		compiler := withTestJobs(NewFileCompiler(CompilerOptions{GHESCompat: true}))
		compiler.configureGHESCompatibility()
		job, _, err := compiler.buildActivationJob(&WorkflowData{DisplayName: "Test Workflow"}, false, "", "test.lock.yml")
		require.NoError(t, err)
		require.NotNil(t, job)

		uploadStep := extractWorkflowStepByName(t, strings.Join(job.Steps, ""), "Upload info artifact")
		assert.Contains(t, uploadStep, "actions/upload-artifact@c6a366c94c3e0affe28c06c8df20a878f24da3cf # v3.2.2")
		assert.NotContains(t, uploadStep, "unarchived-artifact")
	})
}

func TestGenerateCheckoutGitHubFolderForActivation_WorkflowCall(t *testing.T) {
	tests := []struct {
		name                  string
		onSection             string
		features              map[string]any
		inlinedImports        bool   // whether InlinedImports is enabled in WorkflowData
		activationCurrent     bool   // whether on.activation-context: current is set
		wantRepository        string // expected repository: value ("" means field absent)
		wantRef               string // expected ref: value ("" means field absent)
		wantNil               bool   // whether nil is expected (action-tag skip)
		wantGitHubSparse      bool   // whether .github / .agents should be in sparse-checkout
		wantPersistFalse      bool   // whether persist-credentials: false should be present
		wantFetchDepth1       bool   // whether fetch-depth: 1 should be present
		wantSameRepoCondition bool   // whether if: same-repo condition should be present
	}{
		{
			name: "workflow_call trigger - cross-repo checkout with conditional repository and ref",
			onSection: `"on":
  workflow_call:`,
			wantRepository:        workflowCallRepo,
			wantRef:               workflowCallRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: true, // no custom token → restrict to same-repo only
		},
		{
			name: "workflow_call with inputs and mixed triggers",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:
    inputs:
      issue_number:
        required: true
        type: number`,
			wantRepository:        workflowCallRepo,
			wantRef:               workflowCallRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: true, // no custom token → restrict to same-repo only
		},
		{
			name: "workflow_call mixed with pull_request pins pull_request activation checkout to base sha",
			onSection: `"on":
  pull_request:
    types: [opened]
  workflow_call:`,
			wantRepository:        workflowCallRepo,
			wantRef:               "${{ (github.event_name == 'pull_request' || github.event_name == 'pull_request_review' || github.event_name == 'pull_request_review_comment') && github.event.pull_request != null && github.event.pull_request.base.sha || steps.resolve-host-repo.outputs.target_checkout_ref }}",
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: true,
		},
		{
			name: "workflow_call with inlined-imports - standard checkout without cross-repo expression",
			onSection: `"on":
  workflow_call:`,
			inlinedImports:        true,
			wantRepository:        "",
			wantRef:               "",
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false, // inlined-imports → no cross-repo checkout path
		},
		{
			name: "no workflow_call - standard checkout without repository field",
			onSection: `"on":
  issues:
    types: [opened]`,
			wantRepository:        "",
			wantRef:               "",
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false, // non-workflow_call trigger → no same-repo condition
		},
		{
			name: "pull_request trigger pins activation checkout to base sha",
			onSection: `"on":
  pull_request:
    types: [opened, ready_for_review, labeled]`,
			wantRepository:        "",
			wantRef:               pullRequestActivationRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false,
		},
		{
			name: "pull_request mixed with issue trigger pins only pull_request events to base sha",
			onSection: `"on":
  issues:
    types: [opened]
  pull_request:
    types: [opened]`,
			wantRepository:        "",
			wantRef:               pullRequestActivationRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false,
		},
		{
			name: "pull_request_review trigger pins activation checkout to base sha",
			onSection: `"on":
  pull_request_review:
    types: [submitted]`,
			wantRepository:        "",
			wantRef:               pullRequestActivationRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false,
		},
		{
			name: "pull_request_review_comment trigger pins activation checkout to base sha",
			onSection: `"on":
  pull_request_review_comment:
    types: [created]`,
			wantRepository:        "",
			wantRef:               pullRequestActivationRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false,
		},
		{
			name: "pull_request_target does not match pull_request base checkout pin",
			onSection: `"on":
  pull_request_target:
    types: [opened]`,
			wantRepository:        "",
			wantRef:               "",
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false,
		},
		{
			name: "activation-context current keeps pull_request activation checkout on the run commit",
			onSection: `"on":
  pull_request:
    types: [opened]`,
			activationCurrent:     true,
			wantRepository:        "",
			wantRef:               "",
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false,
		},
		{
			name: "activation-context current with workflow_call uses resolved callee ref",
			onSection: `"on":
  pull_request:
    types: [opened]
  workflow_call:`,
			activationCurrent:     true,
			wantRepository:        workflowCallRepo,
			wantRef:               workflowCallRef,
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: true,
		},
		{
			name: "issue_comment only - no repository field",
			onSection: `"on":
  issue_comment:
    types: [created]`,
			wantRepository:        "",
			wantRef:               "",
			wantGitHubSparse:      true,
			wantPersistFalse:      true,
			wantFetchDepth1:       true,
			wantSameRepoCondition: false, // non-workflow_call trigger → no same-repo condition
		},
		{
			name: "action-tag specified with workflow_call - no checkout emitted",
			onSection: `"on":
  workflow_call:`,
			features: map[string]any{"action-tag": "v1.0.0"},
			wantNil:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler(WithVersion("dev"))
			c.actionMode = ActionModeDev

			var activationContext activationchecks.ActivationContext
			if tt.activationCurrent {
				activationContext = activationchecks.ActivationContextCurrent
			}
			data := &WorkflowData{
				Triggers: TriggerSummary{
					YAML: tt.onSection,
					ActivationChecks: activationchecks.Config{
						ActivationContext: activationContext,
					},
				},
				Prompt:         PromptConfig{InlinedImports: tt.inlinedImports},
				WorkflowPolicy: workflowpolicy.Resolved{Features: tt.features},
			}

			result := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)

			if tt.wantNil {
				assert.Nil(t, result, "expected nil checkout steps for action-tag case")
				return
			}

			require.NotNil(t, result, "expected non-nil checkout steps")
			require.NotEmpty(t, result, "expected at least one checkout step line")

			combined := strings.Join(result, "")

			// Verify step structure
			assert.Contains(t, combined, "Checkout .github and .agents folders",
				"checkout step should have correct name")
			assert.Contains(t, combined, "actions/checkout",
				"checkout step should use actions/checkout")

			// Verify sparse-checkout includes required folders
			if tt.wantGitHubSparse {
				assert.Contains(t, combined, ".github", "sparse-checkout should include .github")
				assert.Contains(t, combined, ".agents", "sparse-checkout should include .agents")
				assert.Contains(t, combined, "actions/setup", "sparse-checkout should include actions/setup to preserve post step")
			}

			// Verify security defaults
			if tt.wantPersistFalse {
				assert.Contains(t, combined, "persist-credentials: false",
					"checkout should disable credential persistence")
			}
			if tt.wantFetchDepth1 {
				assert.Contains(t, combined, "fetch-depth: 1",
					"checkout should use shallow clone")
			}

			// Verify repository field
			if tt.wantRepository != "" {
				assert.Contains(t, combined, "repository: "+tt.wantRepository,
					"cross-repo checkout should include conditional repository expression")
			} else {
				assert.NotContains(t, combined, "repository:",
					"standard checkout should not include repository field")
			}

			// Verify ref field
			if tt.wantRef != "" {
				assert.Contains(t, combined, "ref: "+tt.wantRef,
					"cross-repo checkout should include ref expression to preserve callee branch")
			} else {
				assert.NotContains(t, combined, "ref:",
					"standard checkout should not include ref field")
			}

			// Verify same-repo if: condition
			if tt.wantSameRepoCondition {
				assert.Contains(t, combined, "if: "+sameRepoCondition,
					"workflow_call checkout without custom token should include same-repo guard to prevent cross-repo GITHUB_TOKEN failures")
			} else {
				assert.NotContains(t, combined, "if: "+sameRepoCondition,
					"checkout should not have same-repo guard when using custom token or non-workflow_call trigger")
			}
		})
	}
}

func TestGenerateGitHubFolderCheckoutStep(t *testing.T) {
	tests := []struct {
		name           string
		repository     string
		wantRepository bool
		wantRepoValue  string
	}{
		{
			name:           "empty repository - no repository field",
			repository:     "",
			wantRepository: false,
		},
		{
			name:           "literal repository value",
			repository:     "org/platform-repo",
			wantRepository: true,
			wantRepoValue:  "org/platform-repo",
		},
		{
			name:           "step output expression for cross-repo",
			repository:     workflowCallRepo,
			wantRepository: true,
			wantRepoValue:  workflowCallRepo,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := NewCheckoutManager(nil).GenerateGitHubFolderCheckoutStep(tt.repository, "", "", getActionPin)

			require.NotEmpty(t, result, "should return at least one YAML line")

			combined := strings.Join(result, "")

			assert.Contains(t, combined, "Checkout .github and .agents folders",
				"should have correct step name")
			assert.Contains(t, combined, ".github", "should include .github in sparse-checkout")
			assert.Contains(t, combined, ".agents", "should include .agents in sparse-checkout")
			assert.NotContains(t, combined, "actions/setup", "base method should not include actions/setup without extraPaths")
			assert.Contains(t, combined, "sparse-checkout-cone-mode: true",
				"should enable cone mode for sparse checkout")
			assert.Contains(t, combined, "fetch-depth: 1", "should use shallow clone")
			assert.Contains(t, combined, "persist-credentials: false",
				"should disable credential persistence")

			if tt.wantRepository {
				assert.Contains(t, combined, "repository: "+tt.wantRepoValue,
					"should include repository field with correct value")
			} else {
				assert.NotContains(t, combined, "repository:",
					"should not include repository field when empty")
			}
		})
	}
}

// TestGenerateResolveHostRepoStep verifies that the resolve-host-repo step uses
// job.workflow_* context fields to resolve the platform repository.
func TestGenerateResolveHostRepoStep(t *testing.T) {
	c := newJobBuilderCompiler(WithVersion("dev"))
	c.actionMode = ActionModeDev

	result := c.generateResolveHostRepoStep(nil)

	assert.Contains(t, result, "resolve-host-repo",
		"step should have the correct id")
	assert.Contains(t, result, "Resolve host repo for activation checkout",
		"step should have the correct name")
	assert.Contains(t, result, "actions/github-script",
		"step should use actions/github-script")
	assert.Contains(t, result, "resolve_host_repo.cjs",
		"step should require resolve_host_repo.cjs")

	// Values must be passed via env vars, not interpolated into script source
	assert.Contains(t, result, "JOB_WORKFLOW_REPOSITORY: ${{ job.workflow_repository }}",
		"step should pass job.workflow_repository via env var")
	assert.Contains(t, result, "JOB_WORKFLOW_SHA: ${{ job.workflow_sha }}",
		"step should pass job.workflow_sha via env var")
}

// TestCheckoutDoesNotUseEventNameExpression verifies that the checkout step for
// workflow_call triggers uses the resolve-host-repo step output instead of the
// broken event_name == 'workflow_call' expression.
func TestCheckoutDoesNotUseEventNameExpression(t *testing.T) {
	c := NewCompiler(WithVersion("dev"))
	c.actionMode = ActionModeDev

	data := &WorkflowData{
		Triggers: TriggerSummary{YAML: `"on":
  workflow_call:`},
	}

	result := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)
	combined := strings.Join(result, "")

	// Must use the step output, not the broken expression
	assert.Contains(t, combined, "steps.resolve-host-repo.outputs.target_repo",
		"checkout must reference the resolve-host-repo step output")

	// Must NOT use the old broken event_name expression
	assert.NotContains(t, combined, "github.event_name == 'workflow_call'",
		"checkout must not use the broken event_name-based expression")
	assert.NotContains(t, combined, "github.action_repository",
		"checkout must not use github.action_repository")
}

// TestActivationCrossRepoGuidanceStepRequiresResolveHostRepo verifies that the
// cross-repo setup guidance step is only emitted when resolve-host-repo exists.
func TestActivationCrossRepoGuidanceStepRequiresResolveHostRepo(t *testing.T) {
	tests := []struct {
		name                string
		inlinedImports      bool
		expectGuidanceStep  bool
		expectResolveHostID bool
	}{
		{
			name:                "workflow_call without inlined imports includes guidance and resolve step",
			inlinedImports:      false,
			expectGuidanceStep:  true,
			expectResolveHostID: true,
		},
		{
			name:                "workflow_call with inlined imports excludes guidance and resolve step",
			inlinedImports:      true,
			expectGuidanceStep:  false,
			expectResolveHostID: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler(WithVersion("dev"))
			compiler.actionMode = ActionModeDev

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				Prompt:      PromptConfig{InlinedImports: tt.inlinedImports, MarkdownContent: "# Test\n\nContent"},
				Triggers: TriggerSummary{
					YAML: `"on":
  workflow_call:`,
					Commands: commands.Config{Slash: commands.SlashConfig{Names: []string{"echo", "test"}}},
				},
			}

			job, _, err := compiler.buildActivationJob(workflowData, false, "", "test.lock.yml")
			require.NoError(t, err, "buildActivationJob should succeed")
			require.NotNil(t, job, "activation job should be created")

			stepsStr := strings.Join(job.Steps, "\n")

			if tt.expectGuidanceStep {
				assert.Contains(t, stepsStr, "Print cross-repo setup guidance",
					"guidance step should be emitted when resolve-host-repo is available")
				assert.Contains(t, stepsStr, "steps.resolve-host-repo.outputs.target_repo != github.repository",
					"guidance step should reference resolve-host-repo output when emitted")
			} else {
				assert.NotContains(t, stepsStr, "Print cross-repo setup guidance",
					"guidance step must not be emitted when resolve-host-repo is not generated")
				assert.NotContains(t, stepsStr, "steps.resolve-host-repo.outputs.target_repo != github.repository",
					"activation steps must not reference resolve-host-repo outputs when step is absent")
			}

			if tt.expectResolveHostID {
				assert.Contains(t, stepsStr, "id: resolve-host-repo",
					"resolve-host-repo step should be present")
			} else {
				assert.NotContains(t, stepsStr, "id: resolve-host-repo",
					"resolve-host-repo step should be absent for inlined imports")
			}
		})
	}
}

// TestActivationJobTargetRepoOutput verifies that the activation job exposes target_repo as an
// output when a workflow_call trigger is present (without inlined imports), so that agent and
// safe_outputs jobs can reference needs.activation.outputs.target_repo.
func TestActivationJobTargetRepoOutput(t *testing.T) {
	tests := []struct {
		name             string
		onSection        string
		inlinedImports   bool
		expectTargetRepo bool
	}{
		{
			name: "workflow_call trigger - target_repo output added",
			onSection: `"on":
  workflow_call:`,
			expectTargetRepo: true,
		},
		{
			name: "mixed triggers with workflow_call - target_repo output added",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:`,
			expectTargetRepo: true,
		},
		{
			name: "workflow_call with inlined-imports - no target_repo output",
			onSection: `"on":
  workflow_call:`,
			inlinedImports:   true,
			expectTargetRepo: false,
		},
		{
			name: "no workflow_call - no target_repo output",
			onSection: `"on":
  issues:
    types: [opened]`,
			expectTargetRepo: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler(WithVersion("dev"))
			compiler.actionMode = ActionModeDev

			data := &WorkflowData{
				DisplayName: "test-workflow",
				Triggers:    TriggerSummary{YAML: tt.onSection},
				Prompt:      PromptConfig{InlinedImports: tt.inlinedImports},
				Engine:      &EngineConfig{ID: "copilot"},
			}

			job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
			require.NoError(t, err, "buildActivationJob should succeed")
			require.NotNil(t, job, "activation job should not be nil")

			if tt.expectTargetRepo {
				assert.Contains(t, job.Outputs, "target_repo",
					"activation job should expose target_repo output for downstream jobs")
				assert.Equal(t,
					"${{ steps.resolve-host-repo.outputs.target_repo }}",
					job.Outputs["target_repo"],
					"target_repo output should reference resolve-host-repo step")
			} else {
				assert.NotContains(t, job.Outputs, "target_repo",
					"activation job should not expose target_repo when workflow_call is absent or inlined-imports enabled")
			}
		})
	}
}

// TestActivationJobTargetRefOutput verifies that the activation job exposes target_ref as an
// output when a workflow_call trigger is present (without inlined imports), alongside target_repo.
// This enables callee-branch-pinned relays to check out the correct branch.
func TestActivationJobTargetRefOutput(t *testing.T) {
	tests := []struct {
		name            string
		onSection       string
		inlinedImports  bool
		expectTargetRef bool
	}{
		{
			name: "workflow_call trigger - target_ref output added",
			onSection: `"on":
  workflow_call:`,
			expectTargetRef: true,
		},
		{
			name: "mixed triggers with workflow_call - target_ref output added",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:`,
			expectTargetRef: true,
		},
		{
			name: "workflow_call with inlined-imports - no target_ref output",
			onSection: `"on":
  workflow_call:`,
			inlinedImports:  true,
			expectTargetRef: false,
		},
		{
			name: "no workflow_call - no target_ref output",
			onSection: `"on":
  issues:
    types: [opened]`,
			expectTargetRef: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler(WithVersion("dev"))
			compiler.actionMode = ActionModeDev

			data := &WorkflowData{
				DisplayName: "test-workflow",
				Triggers:    TriggerSummary{YAML: tt.onSection},
				Prompt:      PromptConfig{InlinedImports: tt.inlinedImports},
				Engine:      &EngineConfig{ID: "copilot"},
			}

			job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
			require.NoError(t, err, "buildActivationJob should succeed")
			require.NotNil(t, job, "activation job should not be nil")

			if tt.expectTargetRef {
				assert.Contains(t, job.Outputs, "target_ref",
					"activation job should expose target_ref output for downstream jobs")
				assert.Equal(t,
					"${{ steps.resolve-host-repo.outputs.target_ref }}",
					job.Outputs["target_ref"],
					"target_ref output should reference resolve-host-repo step")
			} else {
				assert.NotContains(t, job.Outputs, "target_ref",
					"activation job should not expose target_ref when workflow_call is absent or inlined-imports enabled")
			}
		})
	}
}

// TestActivationJobTargetCheckoutRefOutput verifies that the activation job exposes
// target_checkout_ref (the immutable commit SHA) as an output when a workflow_call trigger
// is present (without inlined imports). This output is used by the activation checkout step
// for exact-revision pinning, distinct from target_ref which carries the dispatch-compatible
// branch/tag ref.
func TestActivationJobTargetCheckoutRefOutput(t *testing.T) {
	tests := []struct {
		name                    string
		onSection               string
		inlinedImports          bool
		expectTargetCheckoutRef bool
	}{
		{
			name: "workflow_call trigger - target_checkout_ref output added",
			onSection: `"on":
  workflow_call:`,
			expectTargetCheckoutRef: true,
		},
		{
			name: "mixed triggers with workflow_call - target_checkout_ref output added",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:`,
			expectTargetCheckoutRef: true,
		},
		{
			name: "workflow_call with inlined-imports - no target_checkout_ref output",
			onSection: `"on":
  workflow_call:`,
			inlinedImports:          true,
			expectTargetCheckoutRef: false,
		},
		{
			name: "no workflow_call - no target_checkout_ref output",
			onSection: `"on":
  issues:
    types: [opened]`,
			expectTargetCheckoutRef: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler(WithVersion("dev"))
			compiler.actionMode = ActionModeDev

			data := &WorkflowData{
				DisplayName: "test-workflow",
				Triggers:    TriggerSummary{YAML: tt.onSection},
				Prompt:      PromptConfig{InlinedImports: tt.inlinedImports},
				Engine:      &EngineConfig{ID: "copilot"},
			}

			job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
			require.NoError(t, err, "buildActivationJob should succeed")
			require.NotNil(t, job, "activation job should not be nil")

			if tt.expectTargetCheckoutRef {
				assert.Contains(t, job.Outputs, "target_checkout_ref",
					"activation job should expose target_checkout_ref output for checkout pinning")
				assert.Equal(t,
					"${{ steps.resolve-host-repo.outputs.target_checkout_ref }}",
					job.Outputs["target_checkout_ref"],
					"target_checkout_ref output should reference resolve-host-repo step")
			} else {
				assert.NotContains(t, job.Outputs, "target_checkout_ref",
					"activation job should not expose target_checkout_ref when workflow_call is absent or inlined-imports enabled")
			}
		})
	}
}

// TestActivationJobTargetRefIsDispatchCompatible verifies that target_ref points to the
// dispatch-compatible step output (not target_checkout_ref/SHA), and that the activation
// checkout uses target_checkout_ref for exact-revision pinning.
func TestActivationJobTargetRefIsDispatchCompatible(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "test-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_call:`},
		Engine: &EngineConfig{ID: "copilot"},
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	require.NoError(t, err, "buildActivationJob should succeed")
	require.NotNil(t, job, "activation job should not be nil")

	// target_ref should point to the dispatch-compatible step output
	assert.Equal(t,
		"${{ steps.resolve-host-repo.outputs.target_ref }}",
		job.Outputs["target_ref"],
		"target_ref should be the dispatch-compatible branch/tag ref, not the SHA")

	// target_checkout_ref should point to the SHA output
	assert.Equal(t,
		"${{ steps.resolve-host-repo.outputs.target_checkout_ref }}",
		job.Outputs["target_checkout_ref"],
		"target_checkout_ref should be the immutable SHA for checkout pinning")

	// The checkout step itself must use target_checkout_ref (SHA), not target_ref
	checkoutSteps := compiler.generateCheckoutGitHubFolderForActivation(compiler.engineRegistry, data, false)
	combined := strings.Join(checkoutSteps, "")
	assert.Contains(t, combined, "ref: ${{ steps.resolve-host-repo.outputs.target_checkout_ref }}",
		"activation checkout must use target_checkout_ref (SHA) for exact-revision pinning")
	assert.NotContains(t, combined, "ref: ${{ steps.resolve-host-repo.outputs.target_ref }}",
		"activation checkout must NOT use target_ref (branch/tag) to avoid ambiguity with dispatch ref")
}

// TestActivationJobTargetRepoNameOutput verifies that the activation job exposes target_repo_name
// as an output when a workflow_call trigger is present (without inlined imports). This repo-name-only
// output is required for actions/create-github-app-token which expects repo names without the
// owner prefix when `owner` is also set.
func TestActivationJobTargetRepoNameOutput(t *testing.T) {
	tests := []struct {
		name                 string
		onSection            string
		inlinedImports       bool
		expectTargetRepoName bool
	}{
		{
			name: "workflow_call trigger - target_repo_name output added",
			onSection: `"on":
  workflow_call:`,
			expectTargetRepoName: true,
		},
		{
			name: "mixed triggers with workflow_call - target_repo_name output added",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:`,
			expectTargetRepoName: true,
		},
		{
			name: "workflow_call with inlined-imports - no target_repo_name output",
			onSection: `"on":
  workflow_call:`,
			inlinedImports:       true,
			expectTargetRepoName: false,
		},
		{
			name: "no workflow_call - no target_repo_name output",
			onSection: `"on":
  issues:
    types: [opened]`,
			expectTargetRepoName: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler(WithVersion("dev"))
			compiler.actionMode = ActionModeDev

			data := &WorkflowData{
				DisplayName: "test-workflow",
				Triggers:    TriggerSummary{YAML: tt.onSection},
				Prompt:      PromptConfig{InlinedImports: tt.inlinedImports},
				Engine:      &EngineConfig{ID: "copilot"},
			}

			job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
			require.NoError(t, err, "buildActivationJob should succeed")
			require.NotNil(t, job, "activation job should not be nil")

			if tt.expectTargetRepoName {
				assert.Contains(t, job.Outputs, "target_repo_name",
					"activation job should expose target_repo_name output for GitHub App token minting")
				assert.Equal(t,
					"${{ steps.resolve-host-repo.outputs.target_repo_name }}",
					job.Outputs["target_repo_name"],
					"target_repo_name output should reference resolve-host-repo step")
			} else {
				assert.NotContains(t, job.Outputs, "target_repo_name",
					"activation job should not expose target_repo_name when workflow_call is absent or inlined-imports enabled")
			}
		})
	}
}

// TestCheckoutGitHubFolderIncludesRef verifies that the activation checkout emits a ref: field
// when a workflow_call trigger is present. This ensures caller-hosted relays pinned to a
// feature branch check out the correct platform branch during activation.
func TestCheckoutGitHubFolderIncludesRef(t *testing.T) {
	tests := []struct {
		name           string
		onSection      string
		inlinedImports bool
		wantRef        bool
	}{
		{
			name: "workflow_call trigger - ref field emitted",
			onSection: `"on":
  workflow_call:`,
			wantRef: true,
		},
		{
			name: "mixed triggers with workflow_call - ref field emitted",
			onSection: `"on":
  issue_comment:
    types: [created]
  workflow_call:`,
			wantRef: true,
		},
		{
			name: "workflow_call with inlined-imports - no ref field",
			onSection: `"on":
  workflow_call:`,
			inlinedImports: true,
			wantRef:        false,
		},
		{
			name: "no workflow_call - no ref field",
			onSection: `"on":
  issues:
    types: [opened]`,
			wantRef: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler(WithVersion("dev"))
			c.actionMode = ActionModeDev

			data := &WorkflowData{
				Triggers: TriggerSummary{YAML: tt.onSection},
				Prompt:   PromptConfig{InlinedImports: tt.inlinedImports},
			}

			result := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)
			combined := strings.Join(result, "")

			if tt.wantRef {
				assert.Contains(t, combined, "ref: "+workflowCallRef,
					"cross-repo checkout should include ref: expression")
			} else {
				assert.NotContains(t, combined, "ref:",
					"non-cross-repo checkout should not include ref: field")
			}
		})
	}
}

// TestGenerateCheckoutGitHubFolderForActivation_ActionsModeSetupPath verifies that
// actions/setup is included in the sparse-checkout only when in dev mode, because
// dev mode references the action via a local workspace path (./actions/setup) while
// release/script/action modes reference it remotely (runner cache, not workspace).
func TestGenerateCheckoutGitHubFolderForActivation_ActionsModeSetupPath(t *testing.T) {
	tests := []struct {
		name              string
		mode              ActionMode
		wantSetupInSparse bool
	}{
		{
			name:              "dev mode - actions/setup must be in sparse-checkout",
			mode:              ActionModeDev,
			wantSetupInSparse: true,
		},
		{
			name:              "release mode - actions/setup must NOT be in sparse-checkout",
			mode:              ActionModeRelease,
			wantSetupInSparse: false,
		},
		{
			name:              "script mode - actions/setup must NOT be in sparse-checkout",
			mode:              ActionModeScript,
			wantSetupInSparse: false,
		},
		{
			name:              "action mode - actions/setup must NOT be in sparse-checkout",
			mode:              ActionModeAction,
			wantSetupInSparse: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler(WithVersion("dev"))
			c.actionMode = tt.mode

			data := &WorkflowData{
				Triggers: TriggerSummary{YAML: `"on":
  issues:
    types: [opened]`},
			}

			result := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)
			require.NotNil(t, result, "should return checkout steps")
			combined := strings.Join(result, "")

			if tt.wantSetupInSparse {
				assert.Contains(t, combined, "actions/setup",
					"dev mode should include actions/setup to preserve local action during post step")
			} else {
				assert.NotContains(t, combined, "actions/setup",
					"non-dev mode should not include actions/setup (action is in runner cache, not workspace)")
			}
		})
	}
}

func TestGenerateCheckoutGitHubFolderForActivation_LocalSkillSparseCheckout(t *testing.T) {
	c := NewCompiler(WithVersion("dev"))
	c.actionMode = ActionModeRelease
	data := &WorkflowData{
		Triggers: TriggerSummary{YAML: `"on":
  issues:
    types: [opened]`},
		Skills: testSkills(
			"skills/rig", "./skills/another", ".github/skills/infra",
			"githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6",
		),
	}

	steps := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)
	combined := strings.Join(steps, "")

	assert.Contains(t, combined, "\n            skills\n", "local skill dirs outside .github/.agents should be included in sparse checkout")
	assert.Equal(t, 1, strings.Count(combined, "\n            skills\n"), "top-level local skill dir should not be duplicated")
	assert.Contains(t, combined, "\n            .github\n", ".github remains in sparse checkout by default")
}

func TestLocalSkillSparseCheckoutTopLevelDirs(t *testing.T) {
	data := &WorkflowData{
		Skills: testSkills(
			"skills/rig", "./skills/another", ".github/skills/infra",
			"team-skills", "skills/../bad", "../outside",
			"githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6",
		),
	}

	assert.Equal(t, []string{"skills", ".github", "team-skills"}, localSkillSparseCheckoutTopLevelDirs(data))
}

// TestGenerateGitHubFolderCheckoutStep_ExtraPaths verifies that extraPaths are
// correctly appended to the sparse-checkout list.
func TestGenerateGitHubFolderCheckoutStep_ExtraPaths(t *testing.T) {
	result := NewCheckoutManager(nil).GenerateGitHubFolderCheckoutStep("", "", "", getActionPin, "actions/setup", "actions/setup/js", "custom/path")
	combined := strings.Join(result, "")

	assert.Contains(t, combined, ".github", "should include .github")
	assert.Contains(t, combined, ".agents", "should include .agents")
	assert.Contains(t, combined, "actions/setup", "should include extra path actions/setup")
	assert.NotContains(t, combined, "\n            actions/setup/js\n", "a nested path is covered by its parent in cone mode")
	assert.Contains(t, combined, "custom/path", "should include extra path custom/path")
}

// TestGenerateGitHubFolderCheckoutStep_Token verifies that the token: field is emitted
// only for non-default tokens, supporting cross-org workflow_call scenarios.
func TestGenerateGitHubFolderCheckoutStep_Token(t *testing.T) {
	tests := []struct {
		name      string
		token     string
		wantToken bool
		wantValue string
	}{
		{
			name:      "empty token - no token field",
			token:     "",
			wantToken: false,
		},
		{
			name:      "default GITHUB_TOKEN - no token field emitted",
			token:     "${{ secrets.GITHUB_TOKEN }}",
			wantToken: false,
		},
		{
			name:      "custom PAT secret - token field emitted",
			token:     "${{ secrets.CROSS_ORG_TOKEN }}",
			wantToken: true,
			wantValue: "${{ secrets.CROSS_ORG_TOKEN }}",
		},
		{
			name:      "GitHub App minted token - token field emitted",
			token:     "${{ steps.activation-app-token.outputs.token }}",
			wantToken: true,
			wantValue: "${{ steps.activation-app-token.outputs.token }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := NewCheckoutManager(nil).GenerateGitHubFolderCheckoutStep("org/repo", "", tt.token, getActionPin)
			combined := strings.Join(result, "")

			if tt.wantToken {
				assert.Contains(t, combined, "token: "+tt.wantValue,
					"should include token field with correct value")
			} else {
				assert.NotContains(t, combined, "token:",
					"should not include token field for default or empty token")
			}
		})
	}
}

// TestCheckoutTokenPropagatedToActivation verifies that the on.github-token frontmatter field
// is propagated to the activation job's .github checkout step for cross-org workflow_call support.
func TestCheckoutTokenPropagatedToActivation(t *testing.T) {
	tests := []struct {
		name            string
		activationToken string
		onSection       string
		wantTokenInStep bool
		wantTokenValue  string
	}{
		{
			name:            "custom token with workflow_call - token emitted in checkout",
			activationToken: "${{ secrets.CROSS_ORG_TOKEN }}",
			onSection: `"on":
  workflow_call:`,
			wantTokenInStep: true,
			wantTokenValue:  "${{ secrets.CROSS_ORG_TOKEN }}",
		},
		{
			name:            "default GITHUB_TOKEN - no token field in checkout",
			activationToken: "",
			onSection: `"on":
  workflow_call:`,
			wantTokenInStep: false,
		},
		{
			name:            "custom token without workflow_call - token emitted in checkout",
			activationToken: "${{ secrets.CROSS_ORG_TOKEN }}",
			onSection: `"on":
  issues:
    types: [opened]`,
			wantTokenInStep: true,
			wantTokenValue:  "${{ secrets.CROSS_ORG_TOKEN }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler(WithVersion("dev"))
			c.actionMode = ActionModeDev

			data := &WorkflowData{
				Triggers: TriggerSummary{
					YAML:                  tt.onSection,
					ActivationCredentials: activationcredentials.Config{GitHubToken: tt.activationToken},
				},
			}

			result := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)
			combined := strings.Join(result, "")

			if tt.wantTokenInStep {
				assert.Contains(t, combined, "token: "+tt.wantTokenValue,
					"checkout step should include token field for cross-org support")
			} else {
				assert.NotContains(t, combined, "token:",
					"checkout step should not include token field when using default GITHUB_TOKEN")
			}
		})
	}
}

// TestCheckoutSameRepoGuardWithCustomToken verifies that the same-repo if: condition
// is NOT added to the checkout step when a custom activation token is configured.
// Cross-repo callers with a custom token can access private callee repositories, so
// the guard is not needed.
func TestCheckoutSameRepoGuardWithCustomToken(t *testing.T) {
	tests := []struct {
		name                  string
		activationToken       string
		activationApp         *GitHubAppConfig
		onSection             string
		wantSameRepoCondition bool
	}{
		{
			name:            "custom PAT with workflow_call - no same-repo guard",
			activationToken: "${{ secrets.CROSS_ORG_TOKEN }}",
			onSection: `"on":
  workflow_call:`,
			wantSameRepoCondition: false,
		},
		{
			name:            "default GITHUB_TOKEN with workflow_call - same-repo guard present",
			activationToken: "",
			onSection: `"on":
  workflow_call:`,
			wantSameRepoCondition: true,
		},
		{
			name:            "explicit GITHUB_TOKEN with workflow_call - same-repo guard present",
			activationToken: "${{ secrets.GITHUB_TOKEN }}",
			onSection: `"on":
  workflow_call:`,
			wantSameRepoCondition: true,
		},
		{
			name: "GitHub App with ignore-if-missing and workflow_call - same-repo guard present",
			activationApp: &GitHubAppConfig{
				AppID:           "${{ vars.APP_ID }}",
				PrivateKey:      "${{ secrets.APP_KEY }}",
				IgnoreIfMissing: true,
			},
			onSection: `"on":
  workflow_call:`,
			wantSameRepoCondition: true,
		},
		{
			name: "required GitHub App with workflow_call - no same-repo guard",
			activationApp: &GitHubAppConfig{
				AppID:      "${{ vars.APP_ID }}",
				PrivateKey: "${{ secrets.APP_KEY }}",
			},
			onSection: `"on":
  workflow_call:`,
			wantSameRepoCondition: false,
		},
		{
			name:            "default GITHUB_TOKEN without workflow_call - no same-repo guard",
			activationToken: "",
			onSection: `"on":
  issues:
    types: [opened]`,
			wantSameRepoCondition: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler(WithVersion("dev"))
			c.actionMode = ActionModeDev

			data := &WorkflowData{
				Triggers: TriggerSummary{
					YAML: tt.onSection,
					ActivationCredentials: activationcredentials.Config{
						GitHubToken: tt.activationToken,
						GitHubApp:   tt.activationApp,
					},
				},
			}

			result := c.generateCheckoutGitHubFolderForActivation(c.engineRegistry, data, false)
			combined := strings.Join(result, "")

			if tt.wantSameRepoCondition {
				assert.Contains(t, combined, "if: "+sameRepoCondition,
					"workflow_call checkout with default GITHUB_TOKEN should include same-repo guard to prevent cross-repo failures")
			} else {
				assert.NotContains(t, combined, "if: "+sameRepoCondition,
					"checkout should not have same-repo guard when custom token is configured or non-workflow_call trigger")
			}
		})
	}
}

// TestHashCheckTokenPropagation verifies that the on.github-token frontmatter field
// is propagated to the "Check workflow lock file" step for cross-org workflow_call support.
func TestHashCheckTokenPropagation(t *testing.T) {
	tests := []struct {
		name            string
		activationToken string
		wantTokenInStep bool
		wantTokenValue  string
	}{
		{
			name:            "custom token - github-token emitted in hash check step",
			activationToken: "${{ secrets.CROSS_ORG_TOKEN }}",
			wantTokenInStep: true,
			wantTokenValue:  "${{ secrets.CROSS_ORG_TOKEN }}",
		},
		{
			name:            "default GITHUB_TOKEN - no github-token field in hash check step",
			activationToken: "",
			wantTokenInStep: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler(WithVersion("dev"))
			compiler.actionMode = ActionModeDev

			data := &WorkflowData{
				DisplayName: "test-workflow",
				Triggers: TriggerSummary{
					YAML: `"on":
  workflow_call:`,
					ActivationCredentials: activationcredentials.Config{GitHubToken: tt.activationToken},
				},
				Engine: &EngineConfig{ID: "copilot"},
			}

			job, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
			require.NoError(t, err, "buildActivationJob should succeed")
			require.NotNil(t, job, "activation job should not be nil")

			// Find the check-lock-file step in the job steps
			combined := strings.Join(job.Steps, "")
			// Extract the check-lock-file step region
			lockFileIdx := strings.Index(combined, "id: check-lock-file")
			require.NotEqual(t, -1, lockFileIdx, "check-lock-file step should be present")

			// Get a window around the lock file step to check for github-token
			lockFileSection := combined[lockFileIdx:]
			nextStepIdx := strings.Index(lockFileSection[10:], "      - name:")
			if nextStepIdx != -1 {
				lockFileSection = lockFileSection[:nextStepIdx+10]
			}

			if tt.wantTokenInStep {
				assert.Contains(t, lockFileSection, "github-token: "+tt.wantTokenValue,
					"hash check step should include github-token field for cross-org support")
			} else {
				assert.NotContains(t, lockFileSection, "github-token:",
					"hash check step should not include github-token field when using default GITHUB_TOKEN")
			}
		})
	}
}

// TestInjectIfConditionAfterName verifies the robust line-oriented implementation of
// injectIfConditionAfterName: it finds "- name:", derives indentation from context,
// is idempotent, and logs a warning when no name line is found.
// TestBuildActivationJobWrapsRepositoryStepErrors verifies that errors from
// addActivationRepositoryAndOutputSteps are wrapped with the expected context prefix,
// making it easier to attribute compilation failures to that specific sub-step.
func TestBuildActivationJobWrapsRepositoryStepErrors(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.actionMode = ActionModeDev

	// Using the Pi engine with a malformed model (leading slash → empty provider prefix)
	// causes computeActivationSanitizationDomains to return an error. NeedsTextOutput must
	// be true so that addActivationTextOutputStep is reached and the error is triggered.
	data := &WorkflowData{
		DisplayName:     "test-workflow",
		NeedsTextOutput: true,
		Model:           "/bad-provider",
		Engine: &EngineConfig{
			ID: "pi",
		},
	}

	_, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")

	require.Error(t, err, "buildActivationJob should return an error for a malformed model")
	require.ErrorContains(t, err, "failed to add activation repository and output steps:",
		"error should be wrapped with the repository-steps context prefix")
}

// TestBuildActivationJobWrapsPermissionsErrors verifies that errors from
// buildActivationPermissions are wrapped with the expected context prefix,
// making it easier to attribute compilation failures to the permissions sub-step.
func TestBuildActivationJobWrapsPermissionsErrors(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.actionMode = ActionModeDev

	// Activation pre-steps that call a write gh command cause addActivationScriptPermissions
	// to reject the workflow, producing an error from buildActivationPermissions.
	data := &WorkflowData{
		DisplayName: "test-workflow",
		Jobs: map[string]any{
			"activation": map[string]any{
				"pre-steps": []any{
					map[string]any{
						"name": "Write step",
						"run":  `gh pr comment "$PR_URL" --body "Starting..."`,
					},
				},
			},
		},
	}

	_, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")

	require.Error(t, err, "buildActivationJob should return an error for write gh commands in activation pre-steps")
	require.ErrorContains(t, err, "failed to build activation permissions:",
		"error should be wrapped with the permissions context prefix")
}

func TestInjectIfConditionAfterName(t *testing.T) {
	const cond = "some.condition == true"

	t.Run("injects after - name: line with inferred indent", func(t *testing.T) {
		step := "      - name: My step\n        uses: actions/checkout@abc\n"
		got := injectIfConditionAfterName(step, cond)
		assert.Contains(t, got, "        if: "+cond+"\n",
			"if: field should appear with the same 8-space indent as other fields")
		assert.Less(t, strings.Index(got, "if: "+cond), strings.Index(got, "uses:"),
			"if: field should appear before uses:")
	})

	t.Run("idempotent — does not double-inject", func(t *testing.T) {
		step := "      - name: My step\n        if: " + cond + "\n        uses: actions/checkout@abc\n"
		got := injectIfConditionAfterName(step, cond)
		assert.Equal(t, step, got, "step should be unchanged when if: is already present")
		assert.Equal(t, 1, strings.Count(got, "if: "+cond),
			"if: condition should appear exactly once")
	})

	t.Run("returns step unchanged when no - name: line found", func(t *testing.T) {
		step := "        uses: actions/checkout@abc\n        with:\n          fetch-depth: 1\n"
		got := injectIfConditionAfterName(step, cond)
		assert.Equal(t, step, got, "step without - name: should be returned unchanged")
	})
}

// TestResolveSymlinkExtraPaths verifies that symlinks under .github/ are resolved and
// their targets appended to the extraPaths list, while non-symlinks and escape paths are ignored.
func TestResolveSymlinkExtraPaths(t *testing.T) {
	t.Run("ignored local dependencies do not affect sparse checkout", func(t *testing.T) {
		dir := t.TempDir()
		cmd := exec.Command("git", "init", "-q", dir)
		require.NoError(t, cmd.Run())
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules/\n"), 0o644))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".agents", "skills"), 0o755))
		require.NoError(t, os.Symlink("../../skills/example", filepath.Join(dir, ".agents", "skills", "example")))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "actions", "setup", "node_modules", ".bin"), 0o755))
		require.NoError(t, os.Symlink("../tool/bin", filepath.Join(dir, "actions", "setup", "node_modules", ".bin", "tool")))
		result := resolveSymlinkExtraPaths(dir, []string{"actions/setup"})
		assert.Contains(t, result, "skills/example")
		assert.NotContains(t, result, "actions/setup/node_modules/tool/bin")
	})

	t.Run("nested symlinks in sparse folders", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".agents", "skills"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "skills", "example"), 0o755))
		require.NoError(t, os.Symlink("../../skills/example", filepath.Join(dir, ".agents", "skills", "example")))
		assert.Contains(t, resolveSymlinkExtraPaths(dir, nil), "skills/example")
	})

	t.Run("dangling target is included but newline paths are rejected", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".agents", "skills"), 0o755))
		require.NoError(t, os.Symlink("../../skills/missing", filepath.Join(dir, ".agents", "skills", "missing")))
		require.NoError(t, os.Symlink("../../skills/line\nbreak", filepath.Join(dir, ".agents", "skills", "unsafe")))
		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Contains(t, result, "skills/missing")
		assert.NotContains(t, result, "skills/line\nbreak")
	})

	t.Run("nested symlink chains stay inside the repository", func(t *testing.T) {
		dir := t.TempDir()
		external := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".agents", "skills"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "skills", "example"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "skills", "example", "SKILL.md"), []byte("skill"), 0o644))
		require.NoError(t, os.Symlink("../../skills/example", filepath.Join(dir, ".agents", "skills", "example")))
		require.NoError(t, os.Symlink("example/SKILL.md", filepath.Join(dir, "skills", "linked.md")))
		require.NoError(t, os.Symlink(external, filepath.Join(dir, "skills", "outside")))
		require.NoError(t, os.Symlink("../../skills/outside", filepath.Join(dir, ".agents", "skills", "outside")))
		result := resolveSymlinkExtraPaths(dir, []string{"skills"})
		assert.Contains(t, result, "skills/example")
		assert.NotContains(t, result, filepath.ToSlash(external))
		assert.NotContains(t, result, "skills/outside")
	})

	t.Run("symlink .github/agents resolved to inner path", func(t *testing.T) {
		dir := t.TempDir()
		// Create the symlink target directory so Lstat sees the symlink, not a dangling one.
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".ai", "agents"), 0o755))
		// Create .github/agents as a symlink -> ../.ai/agents
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github"), 0o755))
		if err := os.Symlink(filepath.Join("..", ".ai", "agents"), filepath.Join(dir, ".github", "agents")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Contains(t, result, ".ai/agents", "symlink target should be appended")
	})

	t.Run("symlink .github/skills resolved to inner path", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".ai", "skills"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github"), 0o755))
		if err := os.Symlink(filepath.Join("..", ".ai", "skills"), filepath.Join(dir, ".github", "skills")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Contains(t, result, ".ai/skills", "symlink target should be appended")
	})

	t.Run("symlink .github/prompts resolved to inner path", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".ai", "prompts"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github"), 0o755))
		if err := os.Symlink(filepath.Join("..", ".ai", "prompts"), filepath.Join(dir, ".github", "prompts")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Contains(t, result, ".ai/prompts", "symlink target should be appended")
	})

	t.Run("non-symlink .github/agents produces no extra entry", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "agents"), 0o755))

		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Empty(t, result, "regular directory should not produce extra paths")
	})

	t.Run("missing .github/agents produces no extra entry", func(t *testing.T) {
		dir := t.TempDir()
		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Empty(t, result, "absent path should produce no extra paths")
	})

	t.Run("empty repoRoot is a no-op", func(t *testing.T) {
		result := resolveSymlinkExtraPaths("", []string{"existing"})
		assert.Equal(t, []string{"existing"}, result, "empty repoRoot should return extraPaths unchanged")
		result = resolveSymlinkExtraPaths("", nil)
		assert.Nil(t, result, "empty repoRoot with nil extraPaths should return nil")
	})

	t.Run("symlink target escaping repo root is ignored", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github"), 0o755))
		// Symlink points outside the repo root
		if err := os.Symlink(filepath.Join("..", "..", "etc", "passwd"), filepath.Join(dir, ".github", "agents")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		result := resolveSymlinkExtraPaths(dir, nil)
		assert.Empty(t, result, "symlink escaping repo root should be silently ignored")
	})

	t.Run("already-present path is not duplicated", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".ai", "agents"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github"), 0o755))
		if err := os.Symlink(filepath.Join("..", ".ai", "agents"), filepath.Join(dir, ".github", "agents")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		result := resolveSymlinkExtraPaths(dir, []string{".ai/agents"})
		count := 0
		for _, p := range result {
			if p == ".ai/agents" {
				count++
			}
		}
		assert.Equal(t, 1, count, "already-present path should not be duplicated")
	})

	t.Run("records missing generated lock symlink targets as workflow reads", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "prompts"), 0o755))
		if err := os.Symlink(filepath.Join("..", "..", "ci", "a.lock.yml"), filepath.Join(dir, ".github", "prompts", "ref")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		var reads workflowReadRecorder
		result := resolveSymlinkExtraPathsWithReads(&reads, dir, nil)
		assert.Contains(t, result, "ci/a.lock.yml")
		assert.Contains(t, reads.paths, filepath.Join(dir, "ci", "a.lock.yml"), "record the lock even before it exists")
	})
}

func TestActivationEventSet(t *testing.T) {
	t.Run("string on value", func(t *testing.T) {
		events, ok := activationEventSet("on: issues")
		require.True(t, ok)
		assert.Equal(t, map[string]struct{}{"issues": {}}, events)
	})

	t.Run("list on value", func(t *testing.T) {
		events, ok := activationEventSet("on: [issues, pull_request]")
		require.True(t, ok)
		assert.Equal(t, map[string]struct{}{"issues": {}, "pull_request": {}}, events)
	})

	t.Run("map on value excludes metadata trigger fields", func(t *testing.T) {
		onSection := "on:\n  issues:\n    types: [opened]\n  reaction: eyes\n  stop-after: +48h\n"
		events, ok := activationEventSet(onSection)
		require.True(t, ok)
		assert.Equal(t, map[string]struct{}{"issues": {}}, events, "metadata fields like reaction/stop-after should be excluded")
	})

	t.Run("invalid yaml returns not ok", func(t *testing.T) {
		events, ok := activationEventSet("on: [unterminated")
		assert.False(t, ok)
		assert.Empty(t, events)
	})

	t.Run("missing on key returns not ok", func(t *testing.T) {
		events, ok := activationEventSet("permissions:\n  contents: read\n")
		assert.False(t, ok)
		assert.Empty(t, events)
	})

	t.Run("unsupported on value type returns not ok", func(t *testing.T) {
		events, ok := activationEventSet("on: 5\n")
		assert.False(t, ok)
		assert.Empty(t, events)
	})
}

func TestBuildCentralizedCommandOnSection(t *testing.T) {
	t.Run("single event produces synthetic on section", func(t *testing.T) {
		result := buildCentralizedCommandOnSection([]string{"issues"})
		assert.Equal(t, "on:\n  issues:\n    types: [created]\n", result)
	})

	t.Run("pull_request_comment and issue_comment dedupe to issue_comment", func(t *testing.T) {
		result := buildCentralizedCommandOnSection([]string{"pull_request_comment", "issue_comment"})
		assert.Equal(t, "on:\n  issue_comment:\n    types: [created]\n", result)
	})

	t.Run("unknown identifiers produce empty on section", func(t *testing.T) {
		result := buildCentralizedCommandOnSection([]string{"not-a-real-event"})
		assert.Empty(t, result)
	})

	t.Run("empty input defaults to all comment events", func(t *testing.T) {
		expected := "on:\n" +
			"  issues:\n    types: [created]\n" +
			"  issue_comment:\n    types: [created]\n" +
			"  pull_request:\n    types: [created]\n" +
			"  pull_request_review_comment:\n    types: [created]\n" +
			"  discussion:\n    types: [created]\n" +
			"  discussion_comment:\n    types: [created]\n"
		assert.Equal(t, expected, buildCentralizedCommandOnSection(nil))
	})
}
