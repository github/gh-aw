//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestDevelopmentPushJobs(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		compiler := withTestJobs(NewFileCompiler(CompilerOptions{DryRun: enabled}))

		for _, name := range []string{"push_repo_memory", "push_ledger_changes", "push_experiments_state", "push_evals_state", "push_custom", "update_cache_memory", "update_drive_memory", "agent", "conclusion"} {
			job := &Job{Name: name, If: "${{ always() }}", Needs: []string{"agent"}}
			require.NoError(t, compiler.jobManager.AddJob(job))
		}
		disableDryRunPushJobs(compiler.settings.dryRunEffects().DisablePushJobs, compiler.jobManager)
		for name, job := range compiler.jobManager.GetAllJobs() {
			if enabled && (strings.HasPrefix(name, "push_") || name == "update_cache_memory" || name == "update_drive_memory") {
				assert.Equal(t, "${{ !always() }}", job.If, name)
			} else {
				assert.Equal(t, "${{ always() }}", job.If, name)
			}
			assert.Equal(t, []string{"agent"}, job.Needs)
		}
	}
}

func TestDryRunWorkflowMutationControls(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{
			ActivationFeedback: activationfeedback.Config{
				Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
				StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
				LockForAgent:  true,
			},
			Commands: commands.Config{
				Label: commands.LabelConfig{
					Names:       []string{"triage"},
					RemoveLabel: true,
				},
			},
		},
		Tools: &Tools{
			GitHub:    &GitHubToolConfig{},
			WorkQueue: workQueueObserverSlice(),
			Memory: memory.Config{
				Cache: &memory.CacheConfig{Caches: []memory.CacheEntry{{ID: "default"}}},
				Drive: &memory.DriveConfig{Drives: []memory.DriveEntry{{ID: "default"}}},
			},
		},
		ModelPolicy: modelpolicy.Resolved{
			AdaptiveSetting: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true},
		},
		SafeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}},
		Cache:       "cache:\n  key: example\n  path: example\n",
		RunName:     workQueueWorkerRunName,
	}
	compiler := NewFileCompiler(CompilerOptions{DryRun: true})
	result := compiler.standaloneSteps().dryRunWorkflowData(data)
	assert.Equal(t, activationfeedback.ReactionNone, result.Triggers.ActivationFeedback.Reaction.Type)
	assert.False(t, result.Triggers.ActivationFeedback.StatusComment.Enabled())
	assert.False(t, result.Triggers.ActivationFeedback.LockForAgent)
	assert.False(t, result.Triggers.Commands.Label.RemoveLabel)
	assert.False(t, result.Triggers.ActivationChecks.ReportBlockedVersionEnabled())
	assert.True(t, result.Triggers.ActivationChecks.UpdateCheckEnabled())
	assert.False(t, result.ModelPolicy.AdaptiveSetting.Enabled)
	assert.False(t, result.EffectiveTools().WorkQueue.Enabled())
	assert.Empty(t, result.RunName)
	assert.Equal(t, workQueueWorkerRunName, data.RunName)
	assert.True(t, data.ModelPolicy.AdaptiveSetting.Enabled)
	assert.True(t, result.Tools.GitHub.ReadOnly)
	assert.True(t, safeoutputs.TemplatableBoolIsTrue(result.SafeOutputs.Staged))
	assert.True(t, result.EffectiveTools().Memory.Cache.Caches[0].RestoreOnly)
	assert.True(t, result.EffectiveTools().Memory.Drive.Drives[0].RestoreOnly)
	var steps strings.Builder
	newJobBuilderCompiler().generateCacheMemorySteps(&steps, result)
	steps.WriteString(renderedSharedSteps(cacheSteps(diagnosticSink{}, result.Cache, getActionPin, false, compiler.dryRunEffects().ReadOnlyCacheMode, IsDetectionJobEnabled(result.SafeOutputs))))
	assert.Contains(t, steps.String(), "actions/cache/restore@")
	assert.NotContains(t, steps.String(), "actions/cache@")
	steps.Reset()
	generateCacheMemoryGitCommitSteps(&steps, result)
	steps.WriteString(renderedSharedSteps(driveGitCommits(driveEntries(result.EffectiveTools().Memory.Drive))))
	testDrivePersistence(&steps, result, compiler.getActionPin)
	assert.Empty(t, steps.String())
	assert.Equal(t, activationfeedback.ReactionEyes, data.Triggers.ActivationFeedback.Reaction.Type)
	assert.True(t, data.Triggers.ActivationFeedback.StatusComment.Started())
	assert.True(t, data.Triggers.ActivationFeedback.LockForAgent)
	assert.True(t, data.Triggers.Commands.Label.RemoveLabel)
	assert.True(t, data.EffectiveTools().WorkQueue.Enabled())
	assert.False(t, data.EffectiveTools().Memory.Cache.Caches[0].RestoreOnly)
	assert.False(t, data.EffectiveTools().Memory.Drive.Drives[0].RestoreOnly)
	assert.Nil(t, data.SafeOutputs.Staged)
	compiler.dryRun = false
	assert.Same(t, data, compiler.standaloneSteps().dryRunWorkflowData(data))
}

func TestDryRunCompiledCacheMode(t *testing.T) {
	const source = `---
on: workflow_dispatch
strict: false
engine: copilot
permissions:
  contents: read
tools:
  github: false
cache:
  key: dependencies
  path: node_modules
jobs:
  custom:
    runs-on: ubuntu-latest
    steps:
      - run: echo custom
---
Test dry-run cache isolation.
`
	for _, host := range []string{"github.com", "ghes-cli", "ghes-config"} {
		t.Run(host, func(t *testing.T) {
			dir := t.TempDir()
			if host == "ghes-config" {
				writeAWJSON(t, dir, `{"ghes": true}`)
			}
			path := filepath.Join(dir, "cache.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			compiler := NewCompiler()
			compiler.gitRoot = dir
			compiler.skipValidation = true
			compiler.ghesCompatFromCLI = host == "ghes-cli"
			for _, dryRun := range []bool{false, true, false} {
				compiler.dryRun = dryRun
				require.NoError(t, compiler.CompileWorkflow(path))
				content, err := os.ReadFile(filepath.Join(dir, "cache.lock.yml"))
				require.NoError(t, err)
				var compiled map[string]any
				require.NoError(t, yaml.Unmarshal(content, &compiled))
				require.NoError(t, validateGitHubActionsSchemaFromParsed(compiled))
				if dryRun && host == "github.com" {
					assert.Equal(t, "read", compiled["cache-mode"])
				} else {
					assert.NotContains(t, compiled, "cache-mode")
				}
				if dryRun {
					assert.Contains(t, string(content), "actions/cache/restore@")
					assert.NotContains(t, string(content), "actions/cache@")
					jobs, ok := compiled["jobs"].(map[string]any)
					require.True(t, ok)
					custom, ok := jobs["custom"].(map[string]any)
					require.True(t, ok)
					assert.Equal(t, "${{ !always() }}", custom["if"])
				} else {
					assert.Contains(t, string(content), "actions/cache@")
				}
				assert.Contains(t, compiled["jobs"], "custom")
			}
		})
	}
}

func TestDevelopmentConclusion(t *testing.T) {
	for _, policy := range []string{"true", "${{ vars.REPORT_FAILURE }}"} {
		t.Run(policy, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			enabled := true
			report := TemplatableBool(policy)
			data := &WorkflowData{
				DisplayName: "Development test",
				WorkflowID:  "development-test",
				Triggers: TriggerSummary{
					ActivationFeedback: activationfeedback.Config{
						StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
					},
				},
				SafeOutputs: &SafeOutputsConfig{
					Steer: true, ReportFailureAsIssue: &report, ReportFailedJobs: &report,
					NoOp:             &NoOpConfig{ReportAsIssue: &policy},
					MissingTool:      &IssueReportingConfig{CreateIssue: &policy},
					ReportIncomplete: &IssueReportingConfig{CreateIssue: &policy},
					ThreatDetection:  &ThreatDetectionConfig{ReportAsIssue: &enabled},
					AddComments:      &AddCommentsConfig{},
				},
			}
			normal, err := compiler.buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			require.Contains(t, strings.Join(normal.stepFragments(), ""), "Update reaction comment with completion status")
			require.Contains(t, strings.Join(normal.stepFragments(), ""), "Log detection run")
			require.Contains(t, strings.Join(normal.stepFragments(), ""), "Report failed jobs")
			compiler.settings.dryRun = true
			job, err := compiler.buildConclusionJob(compiler.dryRunWorkflowData(data), "agent", nil)
			require.NoError(t, err)
			steps := strings.Join(job.stepFragments(), "")
			for _, flag := range []string{"GH_AW_FAILURE_REPORT_AS_ISSUE", "GH_AW_NOOP_REPORT_AS_ISSUE", "GH_AW_MISSING_TOOL_CREATE_ISSUE", "GH_AW_REPORT_INCOMPLETE_CREATE_ISSUE"} {
				assert.Contains(t, steps, flag+`: "false"`)
			}
			for _, retained := range []string{"Handle agent failure", "Record missing tool", "Record incomplete", "Process no-op messages", "usage"} {
				assert.Contains(t, steps, retained)
			}
			for _, removed := range []string{"Log detection run", "Report failed jobs", "Update reaction comment with completion status", "complete_steering_issue.cjs"} {
				assert.NotContains(t, steps, removed)
			}
			assert.NotContains(t, job.Permissions.RenderToYAML(), "issues: write")
			assert.NotContains(t, job.Permissions.RenderToYAML(), "pull-requests: write")
			assert.Contains(t, job.If, "always()")
			assert.True(t, data.Triggers.ActivationFeedback.StatusComment.Started())
			assert.Equal(t, policy, data.SafeOutputs.ReportFailureAsIssue.String())
			assert.Equal(t, policy, *data.SafeOutputs.NoOp.ReportAsIssue)
			assert.Equal(t, policy, *data.SafeOutputs.MissingTool.CreateIssue)
			assert.Equal(t, policy, *data.SafeOutputs.ReportIncomplete.CreateIssue)
			assert.True(t, *data.SafeOutputs.ThreatDetection.ReportAsIssue)
			assert.Nil(t, data.SafeOutputs.Staged)
			compiler.settings.dryRun = false
			restored, err := compiler.buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			assert.Equal(t, normal, restored)
		})
	}
}

func TestDryRunExperimentCacheKeepsArtifacts(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		WorkflowID: "dry-run-experiment",
		Experiments: experiments.Config{
			Storage:     experiments.StorageCache,
			Experiments: map[string]*ExperimentConfig{"variant": {Variants: []string{"a", "b"}}},
		},
	}
	normal := renderedSharedSteps(compiler.generateExperimentSteps(data))
	assert.Contains(t, normal, "actions/cache/save@")
	compiler.settings.dryRun = true
	steps := renderedSharedSteps(compiler.generateExperimentSteps(compiler.dryRunWorkflowData(data)))
	assert.Contains(t, steps, "actions/cache/restore@")
	assert.Contains(t, steps, "pick_experiment.cjs")
	assert.Contains(t, steps, "actions/upload-artifact@")
	assert.NotContains(t, steps, "actions/cache/save@")
}

func TestDryRunMemoryStepsWithAndWithoutDetection(t *testing.T) {
	for _, detection := range []bool{false, true} {
		data := &WorkflowData{
			Tools: &ToolsConfig{
				Memory: memory.Config{
					Cache: &CacheMemoryConfig{Caches: []CacheMemoryEntry{{ID: "default"}}},
					Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{ID: "default", DriveName: "memory"}}},
				},
			},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: !detection}},
		}
		var normal strings.Builder
		newJobBuilderCompiler().generateCacheMemorySteps(&normal, data)
		if detection {
			assert.Contains(t, normal.String(), "actions/cache/restore@")
		} else {
			assert.Contains(t, normal.String(), "actions/cache@")
		}
		dryData := NewFileCompiler(CompilerOptions{DryRun: true}).standaloneSteps().dryRunWorkflowData(data)
		var steps strings.Builder
		newJobBuilderCompiler().generateCacheMemorySteps(&steps, dryData)
		steps.WriteString(renderedSharedSteps(driveMemorySteps(driveEntries(dryData.EffectiveTools().Memory.Drive), driveSetup{pin: getActionPin, integrity: cacheIntegrityLevel(dryData.EffectiveTools().GitHub), detection: IsDetectionJobEnabled(dryData.SafeOutputs)})))
		assert.Contains(t, steps.String(), "actions/cache/restore@")
		assert.NotContains(t, steps.String(), "actions/cache@")
		assert.Contains(t, steps.String(), "write: false")
		assert.NotContains(t, steps.String(), "write: true")
		steps.Reset()
		generateCacheMemoryGitCommitSteps(&steps, dryData)
		steps.WriteString(renderedSharedSteps(driveGitCommits(driveEntries(dryData.EffectiveTools().Memory.Drive))))
		testDrivePersistence(&steps, dryData, getActionPin)
		assert.Empty(t, steps.String())
	}
}

func TestDryRunWorkQueueAndCallWorkflow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0755))
	createWorker(t, dir, "worker", "")
	path := filepath.Join(dir, "gateway.md")
	queueSource := `---
on:
  workflow_dispatch:
  admission: true
engine: copilot
tools:
  work-queue:
    require-assignment: true
    worker: true
---
Debug generated queue worker jobs.
`
	delegatedSource := `---
on: workflow_dispatch
engine: copilot
safe-outputs:
  call-workflow: [worker]
---
Debug generated delegated workflow jobs.
`
	for _, source := range []string{queueSource, delegatedSource} {
		require.NoError(t, os.WriteFile(path, []byte(source), 0600))
		compiler := NewFileCompiler(CompilerOptions{Approve: true})
		compiler.gitRoot = dir
		for _, enabled := range []bool{true, false} {
			compiler.dryRun = enabled
			require.NoError(t, compiler.CompileWorkflow(path))
			content, err := os.ReadFile(filepath.Join(dir, "gateway.lock.yml"))
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]map[string]any `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &compiled))
			if source == delegatedSource {
				require.Contains(t, compiled.Jobs, "call-worker")
				if enabled {
					assert.Equal(t, "${{ !always() }}", compiled.Jobs["call-worker"]["if"])
				} else {
					assert.NotEqual(t, "${{ !always() }}", compiled.Jobs["call-worker"]["if"])
				}
			} else {
				assert.Empty(t, compiled.Jobs["conclusion"]["outputs"])
				if !enabled {
					assert.Contains(t, string(content), "Snapshot work queue state")
					assert.Contains(t, string(content), "Finish work queue claim")
				}
			}
			if enabled {
				assert.NotContains(t, string(content), "Snapshot work queue state")
				assert.NotContains(t, string(content), "Finish work queue claim")
				assert.NotContains(t, compiled.Jobs, "work_queue_claim")
				assert.NotContains(t, string(content), "inputs.work_queue_assignment")
			} else if source == queueSource {
				assert.Contains(t, string(content), "inputs.work_queue_assignment")
			}
		}
	}

	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(queueSource, "---\nDebug", "safe-outputs:\n  call-workflow: [worker]\n---\nDebug", 1)), 0600))
	for _, enabled := range []bool{true, false} {
		compiler := NewFileCompiler(CompilerOptions{Approve: true, DryRun: enabled})
		require.ErrorContains(t, compiler.CompileWorkflow(path), "delegated workflow/repository dispatch requires a trusted per-Claim delivery adapter")
	}
}

func TestDevelopmentCompiledJobsAndCompilerReuse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "development.md")
	const source = `---
on:
  workflow_dispatch:
  issues:
    types: [labeled]
    lock-for-agent: true
  label_command: debug
  reaction: eyes
  status-comment: true
strict: false
engine: copilot
permissions:
  issues: read
tools:
  repo-memory: true
safe-outputs:
  add-comment:
  report-failure-as-issue: true
  report-failed-jobs: true
  steer: true
  noop:
    report-as-issue: true
  missing-tool:
    create-issue: true
  report-incomplete:
    create-issue: true
jobs:
  push_custom:
    runs-on: ubuntu-latest
    if: always()
    steps:
      - run: echo custom
  custom:
    runs-on: ubuntu-latest
    if: always()
    steps:
      - run: echo custom
---
Test development job controls.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := NewCompiler()
	for _, enabled := range []bool{true, false} {
		compiler.dryRun = enabled
		require.NoError(t, compiler.CompileWorkflow(path))
		content, err := os.ReadFile(filepath.Join(dir, "development.lock.yml"))
		require.NoError(t, err)
		var compiled struct {
			Jobs map[string]map[string]any `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal(content, &compiled))
		for _, name := range []string{"push_repo_memory", "push_custom"} {
			require.Contains(t, compiled.Jobs, name)
			if enabled {
				assert.Equal(t, "${{ !always() }}", compiled.Jobs[name]["if"], name)
			} else {
				assert.NotEqual(t, false, compiled.Jobs[name]["if"], name)
			}
		}
		activation := extractJobSection(string(content), "activation")
		for _, script := range []string{"add_reaction.cjs", "add_workflow_run_comment.cjs", "lock-issue.cjs", "remove_trigger_label.cjs"} {
			if enabled {
				assert.NotContains(t, activation, script)
			} else {
				assert.Contains(t, activation, script)
			}
		}
		if enabled {
			assert.Contains(t, activation, "get_trigger_label.cjs")
			assert.Contains(t, string(content), `GH_AW_INFO_DRY_RUN: "true"`)
			assert.NotContains(t, compiled.Jobs, "unlock")
			assert.Contains(t, extractJobSection(string(content), "safe_outputs"), `GH_AW_SAFE_OUTPUTS_STAGED: "true"`)
		} else {
			assert.NotContains(t, activation, "get_trigger_label.cjs")
			assert.NotContains(t, string(content), "GH_AW_INFO_DRY_RUN:")
			assert.Contains(t, compiled.Jobs, "unlock")
		}
		assert.NotEqual(t, false, compiled.Jobs["custom"]["if"])
		conclusion := extractJobSection(string(content), "conclusion")
		if enabled {
			assert.Contains(t, conclusion, `GH_AW_FAILURE_REPORT_AS_ISSUE: "false"`)
			assert.NotContains(t, conclusion, "Report failed jobs")
			assert.NotContains(t, conclusion, "Log detection run")
			assert.NotContains(t, conclusion, "Update reaction comment with completion status")
			assert.NotContains(t, conclusion, "complete_steering_issue.cjs")
			assert.NotContains(t, conclusion, "issues: write")
			for _, flag := range []string{"GH_AW_NOOP_REPORT_AS_ISSUE", "GH_AW_MISSING_TOOL_CREATE_ISSUE", "GH_AW_REPORT_INCOMPLETE_CREATE_ISSUE"} {
				assert.Contains(t, conclusion, flag+`: "false"`)
			}
		} else {
			assert.Contains(t, conclusion, `GH_AW_FAILURE_REPORT_AS_ISSUE: "true"`)
			assert.Contains(t, conclusion, "Report failed jobs")
			assert.Contains(t, conclusion, "Log detection run")
			assert.Contains(t, conclusion, "Update reaction comment with completion status")
			assert.Contains(t, conclusion, "complete_steering_issue.cjs")
		}
	}
}
