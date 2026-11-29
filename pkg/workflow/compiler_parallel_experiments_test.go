//go:build !integration

package workflow

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func parallelExperimentFixture(t *testing.T) (*Compiler, *WorkflowData, string) {
	t.Helper()
	source, err := os.ReadFile("testdata/parallel-experiments.md")
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "parallel-experiments.md")
	compiler := NewCompiler(WithVersion("v1.0.0"), WithNoEmit(true))
	compiler.gitRoot = filepath.Dir(file)
	data, err := compiler.ParseWorkflowString(string(source), file)
	require.NoError(t, err)
	return compiler, data, file
}

func TestParallelExperimentsCompiledFixture(t *testing.T) {
	compiler, data, file := parallelExperimentFixture(t)
	generated, err := compiler.CompileToYAML(data, file)
	require.NoError(t, err)
	var document yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(generated), &document))
	jobs := artifactMappingValue(document.Content[0], "jobs")
	agent := artifactMappingValue(jobs, "agent")
	parallel := artifactMappingValue(jobs, parallelExperimentsJobName)
	require.NotNil(t, parallel)
	assert.Equal(t, artifactMappingValue(agent, "if").Value, artifactMappingValue(parallel, "if").Value)
	var agentNeeds, parallelNeeds any
	require.NoError(t, artifactMappingValue(agent, "needs").Decode(&agentNeeds))
	require.NoError(t, artifactMappingValue(parallel, "needs").Decode(&parallelNeeds))
	assert.Equal(t, agentNeeds, parallelNeeds)
	assert.Equal(t, "true", artifactMappingValue(parallel, "continue-on-error").Value)
	assert.Equal(t, "10", artifactMappingValue(parallel, "timeout-minutes").Value)
	assert.Nil(t, artifactMappingValue(parallel, "outputs"))
	assert.Nil(t, artifactMappingValue(parallel, "concurrency"))
	strategy := artifactMappingValue(parallel, "strategy")
	assert.Equal(t, "false", artifactMappingValue(strategy, "fail-fast").Value)
	assert.Equal(t, "2", artifactMappingValue(strategy, "max-parallel").Value)
	matrix := artifactMappingValue(strategy, "matrix")
	require.Len(t, matrix.Content, 2, "include only, never Cartesian axes")
	include := artifactMappingValue(matrix, "include")
	require.Len(t, include.Content, 2)
	assert.Equal(t, "true", artifactMappingValue(include.Content[0], "admitted").Value)
	suffix := generated[strings.Index(generated, "  parallel_experiments:"):]
	assert.Contains(t, suffix, "maxAiCredits")
	assert.Contains(t, suffix, "GH_AW_PARALLEL_EXPERIMENT")
	assert.Contains(t, suffix, "GH_AW_PARALLEL_ADMISSION")
	assert.Contains(t, suffix, "admission-limit")
	assert.Contains(t, suffix, "parallel_experiment.cjs")
	assert.Contains(t, suffix, "entry_1_agentic_execution")
	assert.Contains(t, suffix, "entry_2_agentic_execution")
	assert.NotContains(t, suffix, "entry_3_agentic_execution")
	assert.NotContains(t, suffix, "steps.pick-experiment.")
	assert.Contains(t, suffix, "parallel-experiment-${{ github.run_attempt }}-${{ matrix.id }}-agent")
	assert.Contains(t, suffix, "redact_parallel_experiment.outcome")
	assert.Contains(t, suffix, "evidence/agent-stdio.log")
	assert.Contains(t, suffix, "staged-safe-outputs.json")
	assert.NotContains(t, suffix, "gh-aw/parallel-experiment/\n")
	assert.Contains(t, suffix, "Stage parallel experiment prompt")
	assert.Contains(t, suffix, "cp -R \"${RUNNER_TEMP}/gh-aw/aw-prompts/.\" /tmp/gh-aw/aw-prompts/")
	assert.Less(t, strings.Index(suffix, "Download experiment artifact"), strings.Index(suffix, "Parallel experiment prepare"))
	assert.Less(t, strings.Index(suffix, "Stage parallel experiment prompt"), strings.Index(suffix, "entry_1_agentic_execution"))
	assert.Contains(t, suffix, "GH_AW_AGENT_CONCLUSION: ${{ job.status }}")
	assert.Contains(t, suffix, "job-name: agent")
	assert.NotContains(t, suffix, "Write agent output placeholder if missing")
	for line := range strings.SplitSeq(suffix, "\n") {
		if strings.Contains(line, "secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN") {
			t.Errorf("unexpected custom credential: %s", line)
		}
	}
	assert.NotContains(t, suffix, "actions/cache/save@")
	assert.NotContains(t, suffix, "actions/cache@")
	assert.Contains(t, suffix, "cache-mode: read")
	assert.Contains(t, suffix, "additionalDirectories: [process.env.GH_AW_PARALLEL_EXPERIMENT_DIR]")
	assert.Contains(t, suffix, "redact_secrets.cjs")
	assert.NotContains(t, suffix, "/redact_parallel_experiment.cjs")
	assert.NotContains(t, suffix, "/validate_parallel_recovery_envelopes.cjs")
	assert.Contains(t, suffix, "parallel_experiment.cjs\" start")
	assert.Contains(t, suffix, "parallel_experiment.cjs\" end || true;")
	assert.Contains(t, suffix, "INPUT_JOB_NAME: agent")
	assert.NotContains(t, suffix, "INPUT_JOB_NAME: ${{ github.job }}")
	var matrixContract any
	require.NoError(t, strategy.Decode(&matrixContract))
	got, err := json.MarshalIndent(matrixContract, "", "  ")
	require.NoError(t, err)
	want, err := os.ReadFile("testdata/parallel-experiments-matrix.golden.json")
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(got))
}

func TestParallelExperimentsAppendPreservesProductionBytes(t *testing.T) {
	compiler, data, file := parallelExperimentFixture(t)
	experiments := data.RawFrontmatter["experiments"].(map[string]any)
	experiments["parallel"] = false
	production, _, _, err := compiler.generateYAML(data, file)
	require.NoError(t, err)
	disabled, err := compiler.appendParallelExperiments(production, data, nil)
	require.NoError(t, err)
	require.Equal(t, production, disabled)
	delete(experiments, "parallel")
	absent, err := compiler.appendParallelExperiments(production, data, nil)
	require.NoError(t, err)
	require.Equal(t, production, absent)
	experiments["parallel"] = true
	var before, after strings.Builder
	compiler.jobManager.WriteJobsYAML(&before)
	enabled, err := compiler.appendParallelExperiments(production, data, nil)
	require.NoError(t, err)
	index := strings.Index(enabled, "  parallel_experiments:")
	require.Positive(t, index)
	require.Equal(t, production, enabled[:index])
	compiler.jobManager.WriteJobsYAML(&after)
	require.Equal(t, before.String(), after.String())
}

func TestParallelExperimentsSuffixAppliesArtifactPolicies(t *testing.T) {
	compiler, data, file := parallelExperimentFixture(t)
	experiments := data.RawFrontmatter["experiments"].(map[string]any)
	experiments["parallel"] = false
	data.ActionPinPrefixes = map[string]string{"actions/": "mirror/actions-"}
	production, _, _, err := compiler.generateYAML(data, file)
	require.NoError(t, err)

	experiments["parallel"] = true
	retention := TemplatableInt32("7")
	generated, err := compiler.appendParallelExperiments(production, data, &RepoConfig{ArtifactRetentionDays: &retention})
	require.NoError(t, err)
	suffixStart := strings.Index(generated, "  parallel_experiments:")
	require.Positive(t, suffixStart)
	require.Equal(t, production, generated[:suffixStart])
	suffix := generated[suffixStart:]
	assert.Contains(t, suffix, "retention-days: 7")
	assert.Contains(t, suffix, "uses: mirror/actions-upload-artifact@")
}

func TestParallelExperimentStateJobIsBestEffortAndIndependent(t *testing.T) {
	compiler, data, file := parallelExperimentFixture(t)
	data.ExperimentsStorage = ExperimentsStorageRepo
	experiments := data.RawFrontmatter["experiments"].(map[string]any)
	experiments["parallel"] = false
	production, _, _, err := compiler.generateYAML(data, file)
	require.NoError(t, err)

	experiments["parallel"] = true
	generated, err := compiler.appendParallelExperiments(production, data, nil)
	require.NoError(t, err)
	var document yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(generated), &document))
	jobs := artifactMappingValue(document.Content[0], "jobs")
	stateJob := artifactMappingValue(jobs, parallelExperimentStateJobName)
	require.NotNil(t, stateJob)
	assert.Equal(t, "true", artifactMappingValue(stateJob, "continue-on-error").Value)
	assert.Equal(t, "5", artifactMappingValue(stateJob, "timeout-minutes").Value)
	assert.Equal(t, "always() && needs.activation.result == 'success'", artifactMappingValue(stateJob, "if").Value)
	assert.Contains(t, generated, "pattern: parallel-experiment-${{ github.run_attempt }}-*-agent")
	assert.Contains(t, generated, "GH_AW_STATE_FILES: parallel.json")
	assert.Contains(t, generated, "parallel_experiment_state.cjs")
	assert.Contains(t, generated, "push_experiment_state.cjs")

	conclusion := artifactMappingValue(jobs, "conclusion")
	if conclusion != nil {
		needs := artifactMappingValue(conclusion, "needs")
		require.NotNil(t, needs)
		var dependencies any
		require.NoError(t, needs.Decode(&dependencies))
		assert.NotContains(t, dependencies, parallelExperimentStateJobName)
	}
}

func TestParallelExperimentsAdmissionAndValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		error  string
	}{
		{"unknown", map[string]any{"unknown-control": 2}, "unknown field"},
		{"unbounded", map[string]any{"max-ai-credits": -1}, "integer from 1"},
		{"fractional", map[string]any{"timeout-minutes": 0.5}, "cannot unmarshal"},
		{"include not supported", map[string]any{"include": []any{}}, "unknown field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, data, _ := parallelExperimentFixture(t)
			data.RawFrontmatter["experiments"].(map[string]any)["parallel-options"] = tc.config
			_, err := parseParallelExperiments(data)
			require.ErrorContains(t, err, tc.error)
		})
	}
	_, data, _ := parallelExperimentFixture(t)
	config := map[string]any{}
	data.RawFrontmatter["experiments"].(map[string]any)["parallel-options"] = config
	config["max-total-ai-credits"] = 150
	parsed, err := parseParallelExperiments(data)
	require.NoError(t, err)
	assert.True(t, parsed.Include[0].Admitted)
	assert.False(t, parsed.Include[1].Admitted)
	assert.Equal(t, "admission-limit", parsed.Include[1].SkipReason)
	assert.Equal(t, []string{"model", "model", "prompt", "prompt"}, []string{
		parsed.Include[0].Experiment, parsed.Include[1].Experiment,
		parsed.Include[2].Experiment, parsed.Include[3].Experiment,
	})
	data.Experiments = nil
	_, err = parseParallelExperiments(data)
	require.ErrorContains(t, err, "between 1 and 16")
	data.Experiments = map[string][]string{"many": make([]string, 17)}
	_, err = parseParallelExperiments(data)
	require.ErrorContains(t, err, "between 1 and 16")

	_, data, _ = parallelExperimentFixture(t)
	data.Experiments["model"] = []string{"", "other"}
	_, err = parseParallelExperiments(data)
	require.ErrorContains(t, err, "experiments.model")

	_, data, _ = parallelExperimentFixture(t)
	data.ExperimentConfigs["model"].StartDate = "2026-01-01"
	_, err = parseParallelExperiments(data)
	require.ErrorContains(t, err, "experiments.model")
}

func TestParallelExperimentsIsolationRejectsUnsupported(t *testing.T) {
	for _, field := range []string{"pre-steps", "post-steps", "steps", "env", "sandbox", "mcp-servers", "imports", "jobs", "plugins", "checkout", "runs-on"} {
		t.Run(field, func(t *testing.T) {
			compiler, data, _ := parallelExperimentFixture(t)
			data.RawFrontmatter[field] = "unsupported"
			require.ErrorContains(t, compiler.validateParallelExperimentIsolation(data), field)
		})
	}
}

func TestParallelExperimentsReferenceBoundaries(t *testing.T) {
	experiments := map[string][]string{"foo": {"a", "b"}, "foobar": {"x", "y"}}
	entry := parallelExperimentEntry{Experiment: "foo", Variant: "b"}
	assert.Equal(t, "${{ 'b' }} ${{ needs.activation.outputs.foobar }}",
		parallelExperimentReferences("${{ steps.pick-experiment.outputs.foo }} ${{ needs.activation.outputs.foobar }}", entry, experiments))
	assert.Equal(t, "${{ 'b' == 'experiments.foo' }}",
		parallelExperimentReferences("${{ experiments.foo == 'experiments.foo' }}", entry, experiments))
}

func TestParallelExperimentsTelemetryAndBudgetIsolation(t *testing.T) {
	source, err := os.ReadFile("testdata/parallel-experiments.md")
	require.NoError(t, err)
	text := strings.Replace(string(source), "strict: false", `strict: false
observability:
  otlp:
    endpoint: https://otel.example/v1/traces`, 1)
	file := filepath.Join(t.TempDir(), "telemetry.md")
	compiler := NewCompiler(WithVersion("v1.0.0"), WithNoEmit(true))
	compiler.gitRoot = filepath.Dir(file)
	data, err := compiler.ParseWorkflowString(text, file)
	require.NoError(t, err)
	data.AdmissionEnabled = true
	parsedTimeout := TemplatableInt32("45")
	data.ParsedFrontmatter.TimeoutMinutes = &parsedTimeout
	data.TimeoutMinutes = "timeout-minutes: 45"
	data.CachedPermissions = NewPermissionsParser("permissions:\n  contents: write\n  copilot-requests: write\n").ToPermissions()
	require.NotEmpty(t, data.Env, "generated telemetry env must not be mistaken for authored host code")
	config, err := parseParallelExperiments(data)
	require.NoError(t, err)
	job, err := compiler.buildParallelExperimentJob(data, config.Include[0])
	require.NoError(t, err)
	assert.Contains(t, job.Permissions, "contents: read")
	assert.NotContains(t, job.Permissions, "contents: write")
	assert.Contains(t, job.Permissions, "copilot-requests: write")
	steps := strings.Join(job.Steps, "")
	assert.Contains(t, steps, "timeout-minutes: 10")
	assert.NotContains(t, steps, "needs.activation.outputs.admission-max-ai-credits")
	assert.Contains(t, steps, `GH_AW_MAX_AI_CREDITS="100"`)
	assert.Contains(t, steps, "Emit OTLP job conclusion before artifacts")
	assert.True(t, data.AdmissionEnabled)
}

func TestParallelExperimentsIsolationCredentialDetection(t *testing.T) {
	compiler, data, _ := parallelExperimentFixture(t)
	data.RawFrontmatter["description"] = "Audits leaked secrets."
	data.RawFrontmatter["experiments"].(map[string]any)["token"] = []any{"one", "two"}
	data.Experiments["token"] = []string{"one", "two"}
	data.RawFrontmatter["observability"] = map[string]any{"endpoint": "https://otel.example/v1/traces"}
	require.NoError(t, compiler.validateParallelExperimentIsolation(data))

	data.RawFrontmatter["observability"] = map[string]any{"endpoint": "${{ secrets.OTLP_ENDPOINT }}"}
	require.ErrorContains(t, compiler.validateParallelExperimentIsolation(data), "custom credentials")
}

func TestParallelExperimentsRejectsWorkflowCall(t *testing.T) {
	compiler, data, _ := parallelExperimentFixture(t)
	data.On = "workflow_call:"
	require.ErrorContains(t, compiler.validateParallelExperimentIsolation(data), "experiments.parallel")
}

func TestParallelExperimentsDocumentedExample(t *testing.T) {
	source := `---
on: workflow_dispatch
engine:
  id: copilot
model-routing: false
network:
  allowed: []
permissions:
  contents: read
  issues: read
  pull-requests: read
experiments:
  parallel: true
  style: [concise, detailed]
---
{{#if experiments.style == 'concise'}}
Summarize this repository concisely.
{{else}}
Summarize this repository in detail.
{{/if}}
`
	file := filepath.Join(t.TempDir(), "example.md")
	compiler := NewCompiler(WithVersion("v1.0.0"), WithNoEmit(true))
	compiler.gitRoot = filepath.Dir(file)
	data, err := compiler.ParseWorkflowString(source, file)
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(data, file)
	require.NoError(t, err)
}

func TestParallelExperimentsExperimentalWarning(t *testing.T) {
	compiler, data, _ := parallelExperimentFixture(t)
	var output bytes.Buffer
	compiler.emitExperimentalFeatureWarningsTo(data, &output)
	assert.Contains(t, output.String(), "Using experimental feature: parallel experiments")
	data.RawFrontmatter["experiments"].(map[string]any)["parallel"] = false
	output.Reset()
	compiler.emitExperimentalFeatureWarningsTo(data, &output)
	assert.NotContains(t, output.String(), "Using experimental feature: parallel experiments")
}

func TestParallelExperimentNamedParallel(t *testing.T) {
	source := `---
on: workflow_dispatch
experiments:
  parallel: [first, second]
---
Hello.
`
	file := filepath.Join(t.TempDir(), "named-parallel.md")
	compiler := NewCompiler(WithVersion("v1.0.0"), WithNoEmit(true))
	data, err := compiler.ParseWorkflowString(source, file)
	require.NoError(t, err)
	assert.Equal(t, []string{"first", "second"}, data.Experiments["parallel"])
	config, err := parseParallelExperiments(data)
	require.NoError(t, err)
	assert.Nil(t, config)
}

func TestParallelExperimentsSchema(t *testing.T) {
	for _, parallel := range []any{true, false, []any{"first", "second"}, map[string]any{"variants": []any{"first", "second"}}} {
		frontmatter := map[string]any{
			"on":          "workflow_dispatch",
			"experiments": map[string]any{"parallel": parallel, "style": []any{"a", "b"}, "parallel-options": map[string]any{"max-jobs": 2}},
		}
		require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "workflow.md"))
	}
	for _, options := range []any{map[string]any{"include": []any{}}, map[string]any{"max-jobs": 0}, true} {
		frontmatter := map[string]any{
			"on":          "workflow_dispatch",
			"experiments": map[string]any{"parallel": true, "style": []any{"a", "b"}, "parallel-options": options},
		}
		require.Error(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "workflow.md"))
	}
	require.Error(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
		"on": "workflow_dispatch", "parallel-experiments": false,
	}, "workflow.md"))
}

func TestParallelExperimentsRejectsNetworkInput(t *testing.T) {
	compiler, data, _ := parallelExperimentFixture(t)
	data.NetworkPermissions.AllowedInput = true
	require.ErrorContains(t, compiler.validateParallelExperimentIsolation(data), "network.allowed")
}
