package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

func TestBuildEvalsJobNeedsWithoutDetection(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "copilot"},
		Slices: FeatureSlices{
			Evals: evals.Config{
				Questions: []evals.Question{
					{ID: "q1", Question: "Does it build?"},
				},
			},
		},
		SafeOutputs: &SafeOutputsConfig{},
	}

	job, err := compiler.buildEvalsJob(data)
	require.NoError(t, err)
	require.NotNil(t, job)

	assert.ElementsMatch(t, []string{
		string(constants.AgentJobName),
		string(constants.ActivationJobName),
	}, job.Needs)
	assert.NotContains(t, job.Needs, string(constants.SafeOutputsJobName))
	assert.NotContains(t, job.Needs, string(constants.DetectionJobName))
	assert.Contains(t, job.If, "needs.agent.result == 'success'")
	assert.NotContains(t, job.If, "needs.safe_outputs.result")
	assert.Equal(t, "${{ steps.parse_evals_token_usage.outputs.aic }}", job.Outputs["aic"])
	assert.Contains(t, strings.Join(job.Steps, ""), "id: parse_evals_token_usage\n")
}

func TestBuildEvalsJobForRoutingJudgeOnly(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		WorkflowID: "example",
		Slices:     FeatureSlices{ModelPolicy: modelpolicy.Resolved{AdaptiveSetting: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true}}},
	}
	job, err := compiler.buildEvalsJob(data)
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.Equal(t, "always() && (needs.agent.result == 'success' || needs.agent.result == 'failure')", job.If)
	steps := strings.Join(job.Steps, "")
	assert.Contains(t, steps, "name: Initialize evals execution evidence")
	assert.NotContains(t, steps, "name: Prepare evals files")
	assert.Contains(t, steps, "name: Ask the routing judge")
	assert.NotContains(t, steps, "Execute BinEval Decisions")
	assert.NotContains(t, steps, "Parse BinEval results")
	assert.NotContains(t, steps, "GH_AW_EVALS_QUESTIONS")
	assert.Greater(t, strings.Index(steps, "name: Redact secrets"), strings.Index(steps, "name: Ask the routing judge"))
}

func TestBuildEvalsJobNeedsWithDetection(t *testing.T) {
	compiler := NewCompiler()

	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "copilot"},
		Slices: FeatureSlices{
			Evals: evals.Config{
				Questions: []evals.Question{
					{ID: "q1", Question: "Does it build?"},
				},
			},
		},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
		},
	}

	job, err := compiler.buildEvalsJob(data)
	require.NoError(t, err)
	require.NotNil(t, job)

	assert.ElementsMatch(t, []string{
		string(constants.AgentJobName),
		string(constants.ActivationJobName),
		string(constants.DetectionJobName),
	}, job.Needs)
	assert.NotContains(t, job.Needs, string(constants.SafeOutputsJobName))
	assert.Contains(t, job.If, "needs.agent.result == 'success'")
	assert.NotContains(t, job.If, "needs.safe_outputs.result")
	assert.Equal(t, "${{ steps.parse_evals_token_usage.outputs.aic }}", job.Outputs["aic"])
	assert.Contains(t, strings.Join(job.Steps, ""), "id: parse_evals_token_usage\n")
}

func TestBuildEvalsJobWrapperAddsJob(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "copilot"},
		Slices: FeatureSlices{
			Evals: evals.Config{
				Questions: []evals.Question{
					{ID: "q1", Question: "Does it build?"},
				},
			},
		},
		SafeOutputs: &SafeOutputsConfig{},
	}

	err := compiler.buildEvalsJobWrapper(data)
	require.NoError(t, err)

	job, exists := compiler.jobManager.GetJob(string(constants.EvalsJobName))
	require.True(t, exists)
	assert.Equal(t, string(constants.EvalsJobName), job.Name)
	assert.Contains(t, job.Needs, string(constants.AgentJobName))
}

func TestBuildEvalsJobRestoresSetupActionInDevMode(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		EngineConfig: &EngineConfig{ID: "copilot"},
		Slices: FeatureSlices{
			Evals: evals.Config{
				Questions: []evals.Question{
					{ID: "q1", Question: "Does it build?"},
				},
			},
		},
		SafeOutputs: &SafeOutputsConfig{},
	}

	job, err := compiler.buildEvalsJob(data)
	require.NoError(t, err)

	steps := strings.Join(job.Steps, "")
	restoreIndex := strings.Index(steps, "- name: Restore actions folder")
	uploadIndex := strings.Index(steps, "- name: Upload evals results")
	assert.NotEqual(t, -1, restoreIndex)
	assert.Greater(t, restoreIndex, uploadIndex)
	assert.Contains(t, steps, "if: always()")
	assert.Contains(t, steps, "sparse-checkout: |\n            actions/setup")
}

func TestEvalsSliceEndToEndParityAndRunsOn(t *testing.T) {
	compileEvalsJob := func(t *testing.T, evalsYAML string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), "evals-parity.md")
		source := "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\n" + evalsYAML + "---\nReview the repository.\n"
		require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
		require.NoError(t, NewCompiler().CompileWorkflow(file))
		content, err := os.ReadFile(strings.TrimSuffix(file, ".md") + ".lock.yml")
		require.NoError(t, err)
		return extractJobSection(string(content), "evals")
	}

	shorthand := compileEvalsJob(t, "evals:\n  - id: fix\n    question: Did the agent fix the bug?\n")
	extended := compileEvalsJob(t, "evals:\n  questions:\n    - id: fix\n      question: Did the agent fix the bug?\n")
	assert.Equal(t, shorthand, extended, "shorthand list and extended object forms should compile to identical evals jobs")
	assert.Contains(t, shorthand, "    runs-on: ubuntu-latest\n")

	customRunsOn := compileEvalsJob(t, "evals:\n  questions:\n    - id: fix\n      question: Did the agent fix the bug?\n  runs-on: ubuntu-24.04\n")
	assert.Contains(t, customRunsOn, "    runs-on: ubuntu-24.04\n")
	assert.Equal(t, strings.Replace(shorthand, "runs-on: ubuntu-latest", "runs-on: ubuntu-24.04", 1), customRunsOn)

	arrayRunsOn := compileEvalsJob(t, "evals:\n  questions:\n    - id: fix\n      question: Did the agent fix the bug?\n  runs-on:\n    - self-hosted\n    - linux\n")
	assert.Contains(t, arrayRunsOn, "    runs-on:\n      - self-hosted\n      - linux\n")

	objectRunsOn := compileEvalsJob(t, "evals:\n  questions:\n    - id: fix\n      question: Did the agent fix the bug?\n  runs-on:\n    group: eval-runners\n    labels:\n      - linux\n")
	assert.Contains(t, objectRunsOn, "    runs-on:\n      group: eval-runners\n      labels:\n        - linux\n")
}
