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
			job := &Job{Name: "consumer", If: tt.condition, Needs: []string{"agent"}, RunsOn: "runs-on: ubuntu-latest"}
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
			condition := compiled.Jobs["consumer"].If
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
			require.NoError(t, c.jobManager.AddJob(&Job{Name: "consumer", If: condition}))
			require.ErrorContains(t, c.guardWorkflowReruns(), "jobs.consumer.if must be one GitHub Actions expression")
		})
	}
}

func TestCompiledWorkflowRejectsInvalidRerunConditions(t *testing.T) {
	for _, job := range []struct {
		name, frontmatter string
	}{
		{"prepare", "on:\n  workflow_dispatch:\n  needs: [prepare]\n"},
		{"publish", "on: workflow_dispatch\nsafe-outputs:\n  threat-detection: false\n"},
	} {
		t.Run(job.name, func(t *testing.T) {
			source := "---\nstrict: false\nengine: copilot\n" + job.frontmatter + `
jobs:
  ` + job.name + `:
    runs-on: ubuntu-latest
    if: "true) || always() || (true"
    steps:
      - run: echo test
---
Test workflow.
`
			compiler := NewCompiler()
			data, err := compiler.ParseWorkflowString(source, "invalid.md")
			require.NoError(t, err)
			_, err = compiler.CompileToYAML(data, "invalid.md")
			require.ErrorContains(t, err, "jobs."+job.name+".if must be one GitHub Actions expression")
		})
	}
}

func TestGuardWorkflowRerunsPreservesImplicitSuccess(t *testing.T) {
	c := NewCompiler()
	job := &Job{Name: "consumer", Needs: []string{"agent"}}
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
	for _, name := range []string{"validate_agent_output", "reusable"} {
		condition := strings.ReplaceAll(jobs[name]["if"].(string), "always()", "'true' == 'true'")
		contexts := map[string]string{
			"needs.detection.result":                    "success",
			"needs.detection.outputs.detection_success": "true",
			"github.run_attempt":                        "1",
		}
		assert.True(t, evaluateTestCondition(t, condition, contexts), "%s: %s", name, condition)
		contexts["github.run_attempt"] = "2"
		assert.False(t, evaluateTestCondition(t, condition, contexts), name)
	}
}
