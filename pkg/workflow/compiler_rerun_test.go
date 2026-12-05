//go:build !integration

package workflow

import (
	"strings"
	"testing"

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
		{"unconditional", "", "github.run_attempt == 1"},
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
			job := &Job{Name: "consumer", If: tt.condition, Needs: []string{"agent"}, RunsOn: "runs-on: ubuntu-latest"}
			require.NoError(t, c.jobManager.AddJob(job))
			c.guardWorkflowReruns()

			var rendered strings.Builder
			c.jobManager.WriteJobsYAML(&rendered)
			var compiled struct {
				Jobs map[string]struct {
					If string `yaml:"if"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(rendered.String()), &compiled))
			condition := compiled.Jobs["consumer"].If
			assert.Equal(t, "${{ "+tt.expected+" }}", condition)
			_, err := ParseExpression(stripExpressionWrapper(condition))
			require.NoError(t, err)
			assert.Equal(t, []string{"agent"}, job.Needs)
		})
	}
}

func TestCompiledWorkflowSkipsReruns(t *testing.T) {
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
	for name, job := range jobs {
		condition, ok := job["if"].(string)
		require.True(t, ok, "job %s must have a rerun guard", name)
		assert.True(t, strings.HasPrefix(condition, "${{ github.run_attempt == 1"), "job %s: %s", name, condition)
		_, err := ParseExpression(stripExpressionWrapper(condition))
		require.NoError(t, err, "job %s", name)
	}
	assert.Contains(t, jobs["conclusion"]["if"], "always()")
	assert.Contains(t, jobs["validate_agent_output"]["if"], "always()")
	assert.Contains(t, jobs["reusable"]["if"], "always()")
}
