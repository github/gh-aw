//go:build !integration

package workflow

import (
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/require"
)

func TestOptionalJobsUseSuppliedGraphAfterConflict(t *testing.T) {
	c := NewCompiler()
	newInputs := func() outputJobInputs {
		in := outputJobInputs{jobs: NewJobManager(), engines: c.newEngineBinding(), markdownPath: "example.md"}
		for _, name := range []string{"activation", "agent", "safe_outputs", "conclusion"} {
			require.NoError(t, in.jobs.AddJob(&Job{Name: name}))
		}
		return in
	}
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Evals:  evals.Config{Questions: []evals.Question{{ID: "q1", Question: "Does it build?"}}},
		Tools: &ToolsConfig{Memory: memory.Config{Repo: &RepoMemoryConfig{
			Memories: []RepoMemoryEntry{{ID: "test-memory", BranchName: "memory-branch"}},
		}}},
	}
	custom := map[string]any{"needs": "agent", "runs-on": "ubuntu-latest", "steps": []any{map[string]any{"run": "echo done"}}}
	conflict := *data
	conflict.Jobs = map[string]any{"push_repo_memory": custom, "push_evals_state": custom}
	failed := newInputs()
	require.ErrorContains(t, c.assembleOptionalJobs(failed, &conflict, true), "job 'push_repo_memory' already exists")
	require.Contains(t, failed.jobs.GetAllJobs(), "evals")

	data.Jobs = map[string]any{"report": custom}
	in := newInputs()
	require.NoError(t, c.assembleOptionalJobs(in, data, true))
	jobs := in.jobs.GetAllJobs()
	require.Equal(t, []string{"agent"}, jobs["report"].Needs)
	require.Contains(t, jobs["push_repo_memory"].Needs, "safe_outputs")
	require.Contains(t, jobs["push_repo_memory"].Needs, "evals")
	require.Equal(t, []string{"push_repo_memory", "push_evals_state"}, jobs["conclusion"].Needs)
	require.Empty(t, failed.jobs.GetAllJobs()["conclusion"].Needs)

	disabled := newInputs()
	require.NoError(t, c.assembleOptionalJobs(disabled, &WorkflowData{}, true))
	require.Len(t, disabled.jobs.GetAllJobs(), 4)
	require.Nil(t, c.jobManager)
}

// ========================================
// Repo Memory and Cache Memory Job Tests
// ========================================

// TestJobsWithRepoMemoryDependencies tests push_repo_memory job positioning
// This tests the job creation logic when repo-memory config is present
func TestJobsWithRepoMemoryDependencies(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()

	// Create workflow data with repo-memory config
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Permissions: NewPermissionsContentsRead(),
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[bot] ",
			},
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{
				Memories: []RepoMemoryEntry{
					{
						ID:         "test-memory",
						BranchName: "memory-branch",
						FileGlob:   []string{"data/**"},
					},
				},
			}},
		},
	}

	// Build activation and agent jobs first
	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	// Build safe outputs jobs (creates detection job when threat detection is enabled)
	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	// Build push_repo_memory job
	threatDetectionEnabledForSafeJobs := data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil
	pushRepoMemoryJob, err := compiler.buildPushRepoMemoryJob(data, threatDetectionEnabledForSafeJobs)
	if err != nil {
		t.Fatalf("buildPushRepoMemoryJob() error: %v", err)
	}

	// Verify job was created
	if pushRepoMemoryJob == nil {
		t.Fatal("Expected push_repo_memory job to be created")
	}

	// Detection is a separate job — push_repo_memory should depend on it when enabled
	if threatDetectionEnabledForSafeJobs {
		hasDetectionDep := slices.Contains(pushRepoMemoryJob.Needs, string(constants.DetectionJobName))
		if !hasDetectionDep {
			t.Error("push_repo_memory should depend on detection job (detection is now a separate job)")
		}
	}
	if !slices.Contains(pushRepoMemoryJob.Needs, string(constants.SafeOutputsJobName)) {
		t.Error("push_repo_memory should depend on safe_outputs so temporary ID mappings are finalized first")
	}
	pushSteps := strings.Join(pushRepoMemoryJob.Steps, "\n")
	if !strings.Contains(pushSteps, "Download safe-output temporary ID map") {
		t.Error("push_repo_memory should download the temporary ID map artifact from safe_outputs")
	}
	if !strings.Contains(pushSteps, "GH_AW_TEMPORARY_ID_MAP_FILE: /tmp/gh-aw/safe-outputs-items/temporary-id-map.json") {
		t.Error("push_repo_memory should receive the temporary ID map artifact path")
	}

	// Verify job name
	if pushRepoMemoryJob.Name != "push_repo_memory" {
		t.Errorf("Expected job name 'push_repo_memory', got %q", pushRepoMemoryJob.Name)
	}
}

func TestJobsWithRepoMemoryWithoutConsolidatedSafeOutputs(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			UploadAssets: &UploadAssetsConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Repo: &RepoMemoryConfig{
				Memories: []RepoMemoryEntry{{ID: "test-memory", BranchName: "memory-branch"}},
			}},
		},
	}

	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)
	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)
	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	pushRepoMemoryJob, err := compiler.buildPushRepoMemoryJob(data, false)
	if err != nil {
		t.Fatalf("buildPushRepoMemoryJob() error: %v", err)
	}
	if slices.Contains(pushRepoMemoryJob.Needs, string(constants.SafeOutputsJobName)) {
		t.Error("push_repo_memory should not depend on a consolidated safe_outputs job that was not created")
	}
	if strings.Contains(strings.Join(pushRepoMemoryJob.Steps, "\n"), "GH_AW_TEMPORARY_ID_MAP") {
		t.Error("push_repo_memory should not reference a temporary ID map from a consolidated safe_outputs job that was not created")
	}
}

// TestJobsWithCacheMemoryDependencies tests update_cache_memory job positioning
// This tests the job creation logic when cache-memory config is present
func TestJobsWithCacheMemoryDependencies(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()

	// Create workflow data with cache-memory config
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Permissions: NewPermissionsContentsRead(),
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[bot] ",
			},
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{
						ID:  "test-cache",
						Key: "test-key",
					},
				},
			}},
		},
	}

	// Build activation and agent jobs first
	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	// Build safe outputs jobs (creates detection job when threat detection is enabled)
	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	// Build update_cache_memory job (only created with threat detection)
	threatDetectionEnabledForSafeJobs := data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil
	if threatDetectionEnabledForSafeJobs {
		updateCacheMemoryJob, err := compiler.buildUpdateCacheMemoryJob(data, threatDetectionEnabledForSafeJobs)
		if err != nil {
			t.Fatalf("buildUpdateCacheMemoryJob() error: %v", err)
		}

		// Verify job was created
		if updateCacheMemoryJob == nil {
			t.Fatal("Expected update_cache_memory job to be created when threat detection is enabled")
		}

		// Verify dependencies — detection is a separate job, so should depend on it
		hasDetectionDep := slices.Contains(updateCacheMemoryJob.Needs, string(constants.DetectionJobName))
		if !hasDetectionDep {
			t.Error("update_cache_memory should depend on detection job (detection is now a separate job)")
		}
		// Should depend on agent job
		hasAgentDep := slices.Contains(updateCacheMemoryJob.Needs, string(constants.AgentJobName))
		if !hasAgentDep {
			t.Error("Expected update_cache_memory to depend on agent job")
		}

		// Verify job name
		if updateCacheMemoryJob.Name != "update_cache_memory" {
			t.Errorf("Expected job name 'update_cache_memory', got %q", updateCacheMemoryJob.Name)
		}
	}
}

// TestUpdateCacheMemoryJobHasWorkflowIDEnv verifies that the update_cache_memory job
// includes GH_AW_WORKFLOW_ID_SANITIZED in its env block so cache keys match the agent job.
func TestUpdateCacheMemoryJobHasWorkflowIDEnv(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		WorkflowID:  "daily-repo-status",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{ID: "default"},
				},
			}},
		},
	}

	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	updateCacheMemoryJob, err := compiler.buildUpdateCacheMemoryJob(data, true)
	if err != nil {
		t.Fatalf("buildUpdateCacheMemoryJob() error: %v", err)
	}
	if updateCacheMemoryJob == nil {
		t.Fatal("Expected update_cache_memory job to be created")
	}

	// GH_AW_WORKFLOW_ID_SANITIZED must be present so the save key matches the restore key
	sanitizedID, ok := updateCacheMemoryJob.Env["GH_AW_WORKFLOW_ID_SANITIZED"]
	if !ok {
		t.Error("update_cache_memory job is missing GH_AW_WORKFLOW_ID_SANITIZED env var; cache keys will not match")
	}
	// "daily-repo-status" -> lowercase + hyphens removed -> "dailyrepostatus"
	if sanitizedID != "dailyrepostatus" {
		t.Errorf("GH_AW_WORKFLOW_ID_SANITIZED = %q, want %q", sanitizedID, "dailyrepostatus")
	}
}

// TestUpdateCacheMemoryJobConditionRequiresAgentSuccess verifies that the update_cache_memory
// job condition requires the agent job to have succeeded (not just not be skipped).
// This ensures cache is not updated when the agent job fails.
func TestUpdateCacheMemoryJobConditionRequiresAgentSuccess(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{ID: "default"},
				},
			}},
		},
	}

	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	updateCacheMemoryJob, err := compiler.buildUpdateCacheMemoryJob(data, true)
	if err != nil {
		t.Fatalf("buildUpdateCacheMemoryJob() error: %v", err)
	}
	if updateCacheMemoryJob == nil {
		t.Fatal("Expected update_cache_memory job to be created")
	}

	// The job condition must require the agent to have succeeded.
	// It must NOT use != 'skipped' (which allows the job to run when agent fails).
	if !strings.Contains(updateCacheMemoryJob.If, "needs.agent.result == 'success'") {
		t.Errorf("update_cache_memory job condition should require agent == 'success' to prevent running when agent fails, got: %q", updateCacheMemoryJob.If)
	}
}

// TestUpdateCacheMemoryJobHasActionsWritePermission verifies that the update_cache_memory job
// has actions: write permission so GitHub's cache-reservation backend allows cache saves.
// Without this permission, cache saves fail with "token has no writable scopes".
func TestUpdateCacheMemoryJobHasActionsWritePermission(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{ID: "default"},
				},
			}},
		},
	}

	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	updateCacheMemoryJob, err := compiler.buildUpdateCacheMemoryJob(data, true)
	if err != nil {
		t.Fatalf("buildUpdateCacheMemoryJob() error: %v", err)
	}
	if updateCacheMemoryJob == nil {
		t.Fatal("Expected update_cache_memory job to be created")
	}

	// Must have actions: write so cache saves are not rejected with "token has no writable scopes".
	if !strings.Contains(updateCacheMemoryJob.Permissions.RenderToYAML(), "actions: write") {
		t.Errorf("update_cache_memory job must have 'actions: write' permission for cache saves, got: %q", updateCacheMemoryJob.Permissions.RenderToYAML())
	}
}

func TestUpdateCacheMemoryJobHasActionsWritePermissionInDevMode(t *testing.T) {
	compiler := NewCompiler(WithVersion("dev"))
	compiler.actionMode = ActionModeDev
	compiler.jobManager = NewJobManager()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{ID: "default"},
				},
			}},
		},
	}

	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	updateCacheMemoryJob, err := compiler.buildUpdateCacheMemoryJob(data, true)
	if err != nil {
		t.Fatalf("buildUpdateCacheMemoryJob() error: %v", err)
	}
	if updateCacheMemoryJob == nil {
		t.Fatal("Expected update_cache_memory job to be created")
	}

	if !strings.Contains(updateCacheMemoryJob.Permissions.RenderToYAML(), "actions: write") {
		t.Errorf("dev-mode update_cache_memory job must preserve 'actions: write', got: %q", updateCacheMemoryJob.Permissions.RenderToYAML())
	}
	if !strings.Contains(updateCacheMemoryJob.Permissions.RenderToYAML(), "contents: read") {
		t.Errorf("dev-mode update_cache_memory job must include 'contents: read', got: %q", updateCacheMemoryJob.Permissions.RenderToYAML())
	}
}

func TestUpdateCacheMemoryJobSkippedForRestoreOnlyCaches(t *testing.T) {
	compiler := NewCompiler()
	compiler.jobManager = NewJobManager()

	data := &WorkflowData{
		DisplayName: "Test Workflow",
		Engine:      &EngineConfig{ID: "copilot"},
		RunsOn:      "runs-on: ubuntu-latest",
		Document:    WorkflowDocument{FrontmatterHash: strings.Repeat("a", 64), BodyHash: strings.Repeat("b", 64)},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
		Tools: &ToolsConfig{
			Memory: memory.Config{Cache: &CacheMemoryConfig{
				Caches: []CacheMemoryEntry{
					{ID: "default", RestoreOnly: true},
				},
			}},
		},
	}

	compiler.stepOrderTracker = NewStepOrderTracker()
	activationJob, _, _ := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	compiler.jobManager.AddJob(activationJob)

	agentJob, _, _ := compiler.buildMainJob(data, activationResult{hasActivation: true})
	compiler.jobManager.AddJob(agentJob)

	if err := compiler.buildSafeOutputsJobs(compiler.outputInputs("test.md"), data, string(constants.AgentJobName), activationResult{hasActivation: true}); err != nil {
		t.Fatalf("buildSafeOutputsJobs() error: %v", err)
	}

	updateCacheMemoryJob, err := compiler.buildUpdateCacheMemoryJob(data, true)
	if err != nil {
		t.Fatalf("buildUpdateCacheMemoryJob() error: %v", err)
	}
	if updateCacheMemoryJob != nil {
		t.Fatalf("Expected update_cache_memory job to be omitted for restore-only caches, got permissions: %q", updateCacheMemoryJob.Permissions.RenderToYAML())
	}
}
