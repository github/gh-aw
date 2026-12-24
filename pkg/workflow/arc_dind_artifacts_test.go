package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRewriteTmpGhAwPathsForArcDind(t *testing.T) {
	t.Run("rewrites conditional metrics path and preserves runtime opt-out", func(t *testing.T) {
		assert.Equal(t, "${{ env.GH_AW_OTEL_METRICS == 'true' && '/tmp/gh-aw/otel-metrics.jsonl' || '' }}", conditionalOTLPMetricsArtifactPath)
		result := rewriteTmpGhAwPathsForArcDind([]string{conditionalOTLPMetricsArtifactPath})
		assert.Equal(t, []string{"${{ env.GH_AW_OTEL_METRICS == 'true' && format('{0}/gh-aw/otel-metrics.jsonl', runner.temp) || '' }}"}, result)
		assert.Empty(t, recoveryArtifactScanRoots(result))
	})

	t.Run("rewrites /tmp/gh-aw/ prefixed paths to runner.temp expression", func(t *testing.T) {
		input := []string{
			"/tmp/gh-aw/agent_output.json",
			"/tmp/gh-aw/safe_outputs.ndjson",
			"/tmp/gh-aw/aw-prompts/prompt.txt",
			"/tmp/gh-aw/mcp-logs/",
			"/tmp/gh-aw/aw-*.patch",
		}
		result := rewriteTmpGhAwPathsForArcDind(input)
		assert.Equal(t, "${{ runner.temp }}/gh-aw/agent_output.json", result[0])
		assert.Equal(t, "${{ runner.temp }}/gh-aw/safe_outputs.ndjson", result[1])
		assert.Equal(t, "${{ runner.temp }}/gh-aw/aw-prompts/prompt.txt", result[2])
		assert.Equal(t, "${{ runner.temp }}/gh-aw/mcp-logs/", result[3])
		assert.Equal(t, "${{ runner.temp }}/gh-aw/aw-*.patch", result[4])
	})

	t.Run("preserves paths already using runner.temp expression", func(t *testing.T) {
		input := []string{
			"${{ runner.temp }}/gh-aw/sandbox/firewall/logs/",
			"${{ runner.temp }}/gh-aw/awf-config.json",
		}
		result := rewriteTmpGhAwPathsForArcDind(input)
		assert.Equal(t, input, result)
	})

	t.Run("preserves unrelated paths", func(t *testing.T) {
		input := []string{
			"/some/other/path",
			"relative/path",
		}
		result := rewriteTmpGhAwPathsForArcDind(input)
		assert.Equal(t, input, result)
	})
}

func TestArcDindPostAgentStepsUseRunnerTempPaths(t *testing.T) {
	data := &WorkflowData{Runner: runner.Config{Topology: runner.TopologyArcDind}}
	compiler := withTestJobs(&Compiler{})

	var output strings.Builder
	output.WriteString(renderedSharedStep(tokenUsageSummary(compiler.getCachedActionPin("actions/github-script"), data)))
	assert.Contains(t, output.String(), "GH_AW_TMP_DIR: ${{ runner.temp }}/gh-aw")

	output.Reset()
	output.WriteString(renderedSharedStep(appendAgentSummary(secretMaskingSuccessCondition(data), isArcDindTopology(data))))
	assert.Contains(t, output.String(), "GH_AW_TMP_DIR: ${{ runner.temp }}/gh-aw")

	output.Reset()
	output.WriteString(renderedSharedStep(agentOutputPlaceholder()))
	assert.Contains(t, output.String(), "/tmp/gh-aw/agent_output.json")
	assert.NotContains(t, output.String(), "${RUNNER_TEMP}/gh-aw/agent_output.json")
	assert.Contains(t, output.String(), "docker_lease.cjs\" assert")
	assert.Contains(t, output.String(), "Skipping shared agent output finalization without a validated Docker lease.")
}

func TestArcDindFailureHandlerUsesDownloadedArtifactPaths(t *testing.T) {
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{},
		Runner:      runner.Config{Topology: runner.TopologyArcDind},
	}
	compiler := newJobBuilderCompiler()
	steps, err := compiler.buildAgentFailureStep(compiler.outputInputs(""), data, "agent", conclusionFailureInputs{})
	require.NoError(t, err)
	assert.NotContains(t, renderedSharedStep(steps), "GH_AW_TMP_DIR:")
}

func TestArcDindDetectionHarnessRetryTelemetryCollection(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{
		Runner:  runner.Config{Topology: runner.TopologyArcDind},
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf", Disabled: true}},
	}
	detectionData := newDetectionBase(data, "", actionPinServices{})
	assert.False(t, workflowFirewallEnabled(data))
	assert.True(t, runFirewallEnabled(detectionData))
	detection := strings.Join(compiler.standaloneSteps().buildCopyDetectionFirewallLogsStep(detectionData), "")
	assert.Contains(t, detection, `"${RUNNER_TEMP}/gh-aw/sandbox/agent/detection_harness_retry.json" /tmp/gh-aw/threat-detection/detection_harness_retry.json`)
}
