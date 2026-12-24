package workflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	featurememory "github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestConclusionReportsOnlyWorkflowEvalsFailures(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{Evals: evals.Config{Questions: []evals.Question{{ID: "builds", Question: "Does it build?"}}}}
	render := func() string {
		steps, err := compiler.buildConclusionReportFailedJobsStep(compiler.settings.markdownPath, data, "agent", false)
		require.NoError(t, err)
		return renderedSharedStep(steps)
	}
	require.NotContains(t, render(), "GH_AW_REPORT_EVALS_FAILURE")
	data.ModelPolicy.AdaptiveSetting.Enabled = true
	require.Contains(t, render(), "GH_AW_REPORT_EVALS_FAILURE: ${{ needs.agent.result == 'success' }}")
	data.Evals = evals.Config{}
	require.Contains(t, render(), `GH_AW_REPORT_EVALS_FAILURE: "false"`)
}

func TestConclusionMemorySaveEnvironment(t *testing.T) {
	compiler := newJobBuilderCompiler()
	for _, memories := range [][]RepoMemoryEntry{nil, {{ID: "default"}, {ID: "notes"}}} {
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{},
			Tools:       &ToolsConfig{Memory: featurememory.Config{Repo: &RepoMemoryConfig{Memories: memories}}},
		}
		job, err := compiler.buildConclusionJob(data, "agent", nil)
		require.NoError(t, err)
		env := buildRenderedJobEnv(job)
		if len(memories) == 0 {
			require.NotContains(t, env, "GH_AW_MEMORY_SAVE_RESULTS")
			continue
		}
		var metadata string
		require.NoError(t, json.Unmarshal([]byte(env["GH_AW_MEMORY_SAVE_RESULTS"]), &metadata))
		for _, memory := range memories {
			for _, field := range []string{"branch", "commit"} {
				expression := fmt.Sprintf("${{ toJSON(needs.push_repo_memory.outputs.save_%s_%s) }}", field, memory.ID)
				require.Contains(t, metadata, `"`+field+`":`+expression)
				metadata = strings.ReplaceAll(metadata, expression, strconv.Quote(expression))
			}
		}
		var results map[string]map[string]string
		require.NoError(t, json.Unmarshal([]byte(metadata), &results))
		require.Len(t, results, len(memories))
		for _, memory := range memories {
			require.Equal(t, map[string]string{
				"jobResult": "${{ needs.push_repo_memory.result }}",
				"outcome":   fmt.Sprintf("${{ needs.push_repo_memory.outputs.save_outcome_%s }}", memory.ID),
				"status":    fmt.Sprintf("${{ needs.push_repo_memory.outputs.save_status_%s }}", memory.ID),
				"branch":    fmt.Sprintf("${{ toJSON(needs.push_repo_memory.outputs.save_branch_%s) }}", memory.ID),
				"commit":    fmt.Sprintf("${{ toJSON(needs.push_repo_memory.outputs.save_commit_%s) }}", memory.ID),
			}, results[memory.ID])
		}
		require.NotContains(t, metadata, "validation_error")
	}
}

func TestConclusionJobResultsEnvironmentExcludesOutputs(t *testing.T) {
	compiler := newJobBuilderCompiler()
	job, err := compiler.buildConclusionJob(&WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{},
	}, "agent", []string{"safe_outputs", "send_report"})
	require.NoError(t, err)
	require.NoError(t, compiler.jobManager.AddJob(job))

	// These dependencies are added only after conclusion's steps have been built.
	results := map[string]string{
		"activation":       "success",
		"agent":            "failure",
		"safe_outputs":     "skipped",
		"send_report":      "cancelled",
		"custom-job":       "failure",
		"custom_job":       "success",
		"detection":        "skipped",
		"evals":            "cancelled",
		"push_repo_memory": "success",
	}
	for id := range results {
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: id}))
	}
	require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "pre_activation"}))
	require.NoError(t, compiler.jobManager.ensureConclusionIsLastJob(false))

	var rendered strings.Builder
	job.steps = job.loweredTestSteps()
	require.NoError(t, compiler.jobManager.WriteJobsYAML(&rendered))
	var workflow struct {
		Jobs map[string]struct {
			Env map[string]string `yaml:"env"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(rendered.String()), &workflow))
	env := workflow.Jobs["conclusion"].Env
	metadata := env["GH_AW_JOB_RESULTS"]
	require.NotEmpty(t, metadata)
	require.Equal(t, 1, strings.Count(rendered.String(), "GH_AW_JOB_RESULTS:"), "both consumers must inherit the same result-only boundary")
	require.Contains(t, rendered.String(), "GH_AW_JOB_DURATIONS: ${{ steps.report_failed_jobs.outputs.job_durations }}")
	require.Len(t, job.Needs, len(results))
	for id := range results {
		require.Contains(t, job.Needs, id)
	}
	require.NotContains(t, metadata, ".outputs")
	require.NotContains(t, metadata, `"outputs":`)
	require.NotContains(t, metadata, "toJSON(needs)")

	for _, privateSize := range []int{1, 1024 * 1024} {
		t.Run(fmt.Sprintf("private_output_bytes_%d", privateSize), func(t *testing.T) {
			needs := make(map[string]map[string]any)
			expected := make(map[string]map[string]string)
			for id, result := range results {
				needs[id] = map[string]any{
					"result":  result,
					"outputs": map[string]string{"private": "PRIVATE_VALUE" + strings.Repeat("x", privateSize)},
				}
				expected[id] = map[string]string{"result": result}
			}
			// Evaluate only the scalar result expressions accepted by this boundary.
			evaluated := metadata
			for id, dependency := range needs {
				evaluated = strings.ReplaceAll(evaluated, fmt.Sprintf("${{ needs.%s.result }}", id), dependency["result"].(string))
			}
			require.NotContains(t, evaluated, "${{", "metadata must not access any other dependency fields")
			require.NotContains(t, evaluated, "PRIVATE_VALUE")
			var actual map[string]map[string]string
			require.NoError(t, json.Unmarshal([]byte(evaluated), &actual))
			require.Equal(t, expected, actual)
			expectedJSON, err := json.Marshal(expected)
			require.NoError(t, err)
			require.Len(t, evaluated, len(expectedJSON), "output size must not affect the process environment")
		})
	}
}

func TestConclusionCustomPrerequisiteFailureReportingPath(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "Snapshot research",
		SafeOutputs: &SafeOutputsConfig{
			ReportFailureAsIssue: templatableBoolPtr("false"),
		},
		Jobs: map[string]any{
			"agent": map[string]any{"needs": "snapshot"},
			"snapshot": map[string]any{
				"name":    "Publish snapshot",
				"runs-on": "ubuntu-latest",
				"steps":   []any{map[string]any{"run": "exit 1"}},
			},
			"follow_up": map[string]any{
				"needs":   "agent",
				"runs-on": "ubuntu-latest",
				"steps":   []any{map[string]any{"run": "echo complete"}},
			},
		},
	}
	needs, _ := compiler.buildMainJobDependencies(data, true)
	agent := &Job{Name: "agent", Needs: needs, If: compiler.buildMainJobCondition(data, true)}
	require.NoError(t, compiler.jobManager.AddJob(agent))
	require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "activation"}))
	conclusion, err := compiler.buildConclusionJob(data, "agent", nil)
	require.NoError(t, err)
	require.NoError(t, compiler.jobManager.AddJob(conclusion))
	require.NoError(t, compiler.buildCustomJobs(data, true))
	require.NoError(t, compiler.finalizeBuiltJobs(compiler.jobManager, data, compiler.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)))

	require.Contains(t, agent.Needs, "snapshot")
	require.NotContains(t, agent.Needs, "follow_up")
	require.False(t, ifExpressionContainsStatusFunc(agent.If), "failed snapshot must still block agent startup through Actions' implicit success gate")
	require.Contains(t, conclusion.If, "needs.snapshot.result == 'failure'")
	require.NotContains(t, conclusion.If, "needs.follow_up.result")
	require.Contains(t, conclusion.Needs, "snapshot")
	require.Contains(t, conclusion.Permissions.RenderToYAML(), "actions: read")
	require.Contains(t, conclusion.Permissions.RenderToYAML(), "issues: write")

	env := buildRenderedJobEnv(conclusion)
	var resultsJSON string
	require.NoError(t, json.Unmarshal([]byte(env["GH_AW_JOB_RESULTS"]), &resultsJSON))
	require.Contains(t, resultsJSON, `"snapshot":{"result":"${{ needs.snapshot.result }}"}`)
	var namesJSON string
	require.NoError(t, json.Unmarshal([]byte(env["GH_AW_JOB_DISPLAY_NAMES"]), &namesJSON))
	var names map[string]string
	require.NoError(t, json.Unmarshal([]byte(namesJSON), &names))
	require.Equal(t, "Publish snapshot", names["snapshot"])

	var steps struct {
		Steps []struct {
			ID   string            `yaml:"id"`
			If   string            `yaml:"if"`
			Env  map[string]string `yaml:"env"`
			With map[string]string `yaml:"with"`
		} `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+strings.Join(conclusion.stepFragments(), "")), &steps))
	found := false
	for _, step := range steps.Steps {
		if step.ID != "report_failed_jobs" {
			continue
		}
		found = true
		require.Equal(t, "always()", step.If, "missing agent artifacts or earlier conclusion step failures must not suppress custom failure reporting")
		require.Equal(t, "true", step.Env["GH_AW_REPORT_FAILED_JOBS"])
		require.Contains(t, step.With["script"], "report_failed_jobs.cjs")
		require.Contains(t, step.With["github-token"], "secrets.GITHUB_TOKEN")
	}
	require.True(t, found, "custom failures must use report-failed-jobs independently of agent failure reporting")
}

func TestFailedJobsDisplayNames(t *testing.T) {
	names := buildFailedJobsDisplayNames(map[string]*Job{
		"agent":            {DisplayName: "Renamed agent"},
		"build":            {DisplayName: "Build project"},
		"dynamic":          {DisplayName: "Build ${{ inputs.name }}"},
		"unnamed":          {},
		"send_report":      {DisplayName: "Send report"},
		"push_repo_memory": {},
	})
	require.Equal(t, "Renamed agent", names["agent"])
	require.Equal(t, "Build project", names["build"])
	require.Equal(t, "Send report", names["send_report"])
	require.Equal(t, "push_repo_memory", names["push_repo_memory"])
	require.Equal(t, "unnamed", names["unnamed"])
	require.NotContains(t, names, "dynamic", "runtime expressions must not be interpolated into serialized JSON")
}
