//go:build !integration

package maintenance

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSafeOutputsReplayPublishingJobIdentity(t *testing.T) {
	opts := buildMaintenanceWorkflowYAMLOptions{runsOnValue: "ubuntu-latest"}
	labelJob, err := buildMaintenanceLabelApplySafeOutputsJob(opts, "./actions/setup")
	require.NoError(t, err)
	for _, tc := range []struct {
		name       string
		jobKey     string
		stepName   string
		workflowID string
		content    string
	}{
		{
			name:       "maintenance dispatch",
			jobKey:     "apply_safe_outputs",
			stepName:   "Apply Safe Outputs",
			workflowID: "agentics-maintenance",
			content:    buildMaintenanceApplySafeOutputsJob(opts, "./actions/setup"),
		},
		{
			name:       "maintenance label",
			jobKey:     "label_apply_safe_outputs",
			stepName:   "Apply safe outputs from referenced run",
			workflowID: "agentics-maintenance",
			content:    labelJob,
		},
		{
			name:       "side repository",
			jobKey:     "apply_safe_outputs",
			stepName:   "Apply Safe Outputs",
			workflowID: "agentics-maintenance-owner-target",
			content: "  apply_safe_outputs:\n    steps:\n" + buildApplySafeOutputsStep(sideRepoMaintenanceRenderContext{
				repoSlug: "owner/target",
				token:    "${{ secrets.GITHUB_TOKEN }}",
			}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var parsed struct {
				Jobs map[string]publishingIdentityJob `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte("jobs:\n"+tc.content), &parsed))
			job, ok := parsed.Jobs[tc.jobKey]
			require.True(t, ok)
			assertPublishingStepIdentity(t, job, tc.stepName)
			for _, step := range job.Steps {
				if step.Name == tc.stepName {
					assert.Equal(t, tc.workflowID, step.Env["GH_AW_WORKFLOW_ID"])
				}
			}
			assert.Equal(t, 1, strings.Count(tc.content, "GH_AW_JOB_CHECK_RUN_ID:"))
		})
	}
}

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
