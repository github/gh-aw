//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGuardWorkflowReruns(t *testing.T) {
	for _, tt := range []struct {
		name      string
		condition string
		expected  string
	}{
		{"unconditional", "", "github.run_attempt == 1 && success()"},
		{"always", "always()", "github.run_attempt == 1 && (always())"},
		{"failure", "${{ failure() }}", "github.run_attempt == 1 && (failure())"},
		{"cancelled", "!cancelled()", "github.run_attempt == 1 && (!cancelled())"},
		{"disjunction", "success() || failure()", "github.run_attempt == 1 && (success() || failure())"},
		{"disabled", "${{ false }}", "github.run_attempt == 1 && (false)"},
		{"multiline", "${{ always() &&\ntrue }}", "github.run_attempt == 1 && (always() &&\ntrue)"},
		{"literal newline", "contains('a\nb', 'b')", "github.run_attempt == 1 && (contains('a\nb', 'b'))"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler()
			job := &Job{Name: string(constants.SafeOutputsJobName), If: tt.condition, Needs: []string{"agent"}, RunsOn: "runs-on: ubuntu-latest"}
			require.NoError(t, c.jobManager.AddJob(job))
			require.NoError(t, c.guardWorkflowReruns())

			var rendered strings.Builder
			c.jobManager.WriteJobsYAML(&rendered)
			var compiled struct {
				Jobs map[string]struct {
					If string `yaml:"if"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(rendered.String()), &compiled))
			condition := compiled.Jobs[string(constants.SafeOutputsJobName)].If
			assert.Equal(t, "${{ "+tt.expected+" }}", condition)
			_, err := ParseExpression(stripExpressionWrapper(condition))
			require.NoError(t, err)
			assert.Equal(t, []string{"agent"}, job.Needs)
		})
	}
}

func TestGuardWorkflowRerunsRejectsInvalidConditions(t *testing.T) {
	for _, condition := range []string{
		"true) || always() || (true",
		"${{ true }} || ${{ always() }}",
		"${{ true }} trailing",
		"${{ }}",
	} {
		t.Run(condition, func(t *testing.T) {
			c := NewCompiler()
			require.NoError(t, c.jobManager.AddJob(&Job{Name: string(constants.SafeOutputsJobName), If: condition}))
			require.ErrorContains(t, c.guardWorkflowReruns(), "jobs.safe_outputs.if must be one GitHub Actions expression")
		})
	}
}

func TestGuardWorkflowRerunsLeavesOtherJobsUntouched(t *testing.T) {
	c := NewCompiler()
	for _, name := range []string{"activation", "detection", "reusable"} {
		require.NoError(t, c.jobManager.AddJob(&Job{Name: name, If: "always()"}))
	}
	malformedCondition := "true) || always() || (true"
	require.NoError(t, c.jobManager.AddJob(&Job{Name: "prepare", If: malformedCondition}))
	require.NoError(t, c.guardWorkflowReruns())
	for _, name := range []string{"activation", "detection", "reusable"} {
		job, ok := c.jobManager.GetJob(name)
		require.True(t, ok)
		assert.Equal(t, "always()", job.If)
	}
	prepare, ok := c.jobManager.GetJob("prepare")
	require.True(t, ok)
	assert.Equal(t, malformedCondition, prepare.If)
}

func TestGuardWorkflowRerunsPreservesImplicitSuccess(t *testing.T) {
	c := NewCompiler()
	job := &Job{Name: string(constants.SafeOutputsJobName), Needs: []string{"agent"}}
	require.NoError(t, c.jobManager.AddJob(job))
	require.NoError(t, c.guardWorkflowReruns())
	for _, tt := range []struct {
		attempt, result string
		want            bool
	}{
		{"1", "success", true},
		{"1", "failure", false},
		{"1", "cancelled", false},
		{"2", "success", false},
	} {
		condition := strings.ReplaceAll(job.If, "success()", "needs.agent.result == 'success'")
		assert.Equal(t, tt.want, evaluateTestCondition(t, condition, map[string]string{
			"github.run_attempt": tt.attempt,
			"needs.agent.result": tt.result,
		}))
	}
}

func TestCompiledWorkflowGuardsRerunSensitiveJobs(t *testing.T) {
	jobs := compileContinueOnErrorTestWorkflow(t, `safe-outputs:
  create-issue:
jobs:
  validate_agent_output:
    needs: agent
    runs-on: ubuntu-latest
    if: always()
    steps:
      - run: echo validate
  reusable:
    needs: agent
    if: always()
    uses: ./.github/workflows/reusable.yml
`)
	for _, name := range []string{"activation", "agent", "safe_outputs", "conclusion", "validate_agent_output", "reusable"} {
		require.Contains(t, jobs, name)
	}
	for _, name := range []string{"agent", "safe_outputs", "conclusion"} {
		job := jobs[name]
		condition, ok := job["if"].(string)
		require.True(t, ok, "job %s must have a rerun guard", name)
		assert.True(t, strings.HasPrefix(condition, "${{ github.run_attempt == 1"), "job %s: %s", name, condition)
		_, err := ParseExpression(stripExpressionWrapper(condition))
		require.NoError(t, err, "job %s", name)
	}
	for _, name := range []string{"activation", "validate_agent_output", "reusable"} {
		condition, ok := jobs[name]["if"].(string)
		require.True(t, ok, "job %s must retain its authored condition", name)
		assert.NotContains(t, condition, "github.run_attempt", "job %s: %s", name, condition)
		_, err := ParseExpression(stripExpressionWrapper(condition))
		require.NoError(t, err, "job %s", name)
	}
	assert.Contains(t, jobs["conclusion"]["if"], "always()")
	assert.Contains(t, jobs["validate_agent_output"]["if"], "always()")
	assert.Contains(t, jobs["reusable"]["if"], "always()")
	for _, name := range []string{"validate_agent_output", "reusable"} {
		condition := strings.ReplaceAll(jobs[name]["if"].(string), "always()", "'true' == 'true'")
		contexts := map[string]string{
			"needs.detection.result":                    "success",
			"needs.detection.outputs.detection_success": "true",
			"github.run_attempt":                        "1",
		}
		assert.True(t, evaluateTestCondition(t, condition, contexts), "%s: %s", name, condition)
		contexts["github.run_attempt"] = "2"
		assert.True(t, evaluateTestCondition(t, condition, contexts), name)
	}
}
