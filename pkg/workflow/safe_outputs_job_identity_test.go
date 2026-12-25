//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type publishingIdentityJob struct {
	Env   map[string]string `yaml:"env"`
	Steps []struct {
		Name string            `yaml:"name"`
		Env  map[string]string `yaml:"env"`
	} `yaml:"steps"`
}

func assertPublishingStepIdentity(t *testing.T, job publishingIdentityJob, stepName string) {
	t.Helper()
	assert.NotContains(t, job.Env, "GH_AW_JOB_CHECK_RUN_ID", "job context is unavailable in job-level env")
	for _, step := range job.Steps {
		if step.Name == stepName {
			assert.Equal(t, "${{ job.check_run_id }}", step.Env["GH_AW_JOB_CHECK_RUN_ID"],
				"publishing identity must resolve the runtime job instance, not the YAML job key")
			return
		}
		assert.NotContains(t, step.Env, "GH_AW_JOB_CHECK_RUN_ID")
	}
	t.Fatalf("publishing step %q not found", stepName)
}

func TestSafeOutputsPublishingJobIdentity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		on       string
		strategy map[string]any
	}{
		{name: "ordinary", on: "on: workflow_dispatch"},
		{name: "reusable", on: "on:\n  workflow_call:"},
		{
			name:     "matrix",
			on:       "on: workflow_dispatch",
			strategy: map[string]any{"matrix": map[string]any{"target": []any{"first", "second"}}},
		},
		{
			name:     "reusable matrix",
			on:       "on:\n  workflow_call:",
			strategy: map[string]any{"matrix": map[string]any{"target": []any{"first", "second"}}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			data := &WorkflowData{
				DisplayName: "Reusable Publisher",
				Triggers:    TriggerSummary{YAML: tc.on},
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{},
				},
			}
			job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, "agent", "reusable-publisher.md")
			require.NoError(t, err)
			require.NotNil(t, job)
			job.Strategy = tc.strategy
			job.steps = job.loweredTestSteps()
			require.NoError(t, compiler.jobManager.AddJob(job))
			var rendered strings.Builder
			compiler.jobManager.WriteJobsYAML(&rendered)
			var parsed struct {
				Jobs map[string]publishingIdentityJob `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(rendered.String()), &parsed))
			publisher, ok := parsed.Jobs["safe_outputs"]
			require.True(t, ok)
			assertPublishingStepIdentity(t, publisher, "Process Safe Outputs")
			assert.Equal(t, 1, strings.Count(rendered.String(), "GH_AW_JOB_CHECK_RUN_ID:"),
				"only the trusted publishing step should receive the check-run identity")
		})
	}
}

func TestCustomSafeOutputsPublishingJobIdentity(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "Reusable Custom Publisher",
		Triggers:    TriggerSummary{YAML: "on:\n  workflow_call:"},
		SafeOutputs: &SafeOutputsConfig{
			Jobs: map[string]*SafeJobConfig{
				"custom-publisher": {
					Permissions: map[string]string{"issues": "write"},
					Env:         map[string]string{"GH_AW_JOB_CHECK_RUN_ID": "not-a-runtime-identity"},
					Steps: []any{
						map[string]any{
							"name": "Create issue with stable API",
							"uses": "actions/github-script@v8",
							"env":  map[string]any{"GH_AW_JOB_CHECK_RUN_ID": "${{ github.job }}"},
							"with": map[string]any{
								"script": "const { setupGlobals, createIssue } = require(process.env.RUNNER_TEMP + '/gh-aw/actions/index.cjs');\nsetupGlobals(core, github, context, exec, io, getOctokit);\nawait createIssue({ title: 'Custom output', body: 'Trusted publisher' });",
							},
						},
					},
				},
			},
		},
	}
	names, err := compiler.buildSafeJobs(compiler.outputInputs(compiler.settings.markdownPath), data, false)
	require.NoError(t, err)
	require.Len(t, names, 1)
	job, ok := compiler.jobManager.GetJob(names[0])
	require.True(t, ok)
	assert.NotContains(t, job.Env, "GH_AW_JOB_CHECK_RUN_ID")
	var parsed publishingIdentityJob
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+strings.Join(job.stepFragments(), "")), &parsed))
	assertPublishingStepIdentity(t, parsed, "Create issue with stable API")
}
