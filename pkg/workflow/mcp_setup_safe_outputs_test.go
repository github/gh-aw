//go:build !integration

package workflow

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSafeOutputsMCPGatewayOptionalTargetRepo(t *testing.T) {
	tools := map[string]any{"safe-outputs": map[string]any{}}
	workflowData := &WorkflowData{
		Tools:       NewTools(tools),
		SafeOutputs: &SafeOutputsConfig{AddComments: &AddCommentsConfig{}},
	}
	var yaml strings.Builder
	compiler := withTestJobs(&Compiler{})
	mixed := new(agentResult)
	inputs, err := compiler.generateMCPSetup(mixed, compiler.builderInputs(), &yaml, NewCopilotEngine(), workflowData, nil)
	require.NoError(t, err)
	require.Nil(t, inputs)
	output := renderAgentSteps(t, mixed, yaml.String())
	const export = `export GH_AW_TARGET_REPO_SLUG="${GH_AW_TARGET_REPO_SLUG:-}"`
	require.Contains(t, output, export)
	assert.Contains(t, output, `"GH_AW_TARGET_REPO_SLUG": "\${GH_AW_TARGET_REPO_SLUG}"`)
	assert.Contains(t, output, "-e GH_AW_TARGET_REPO_SLUG")
	assert.Less(t, strings.Index(output, export), strings.Index(output, "docker run"))
	assert.NotContains(t, collectMCPEnvironmentVariables(tools, []string{"safe-outputs"}, workflowData, false), "GH_AW_TARGET_REPO_SLUG")

	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{name: "unset"},
		{name: "empty", env: []string{"GH_AW_TARGET_REPO_SLUG="}},
		{name: "configured", env: []string{"GH_AW_TARGET_REPO_SLUG=owner/target-repo"}, want: "owner/target-repo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("bash", "-eu", "-c", export+`; printf '%s' "${GH_AW_TARGET_REPO_SLUG?}"`)
			cmd.Env = append([]string{}, tc.env...)
			value, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", value)
			assert.Equal(t, tc.want, string(value))
		})
	}
}

func TestPreparedAgentSafeOutputInputs(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			Needs: []string{"handler"},
			CreatePullRequests: &CreatePullRequestsConfig{
				TargetRepoSlug: "${{ inputs.owner }}/${{ inputs.repo }}",
				AllowedRepos:   []string{"${{ inputs.repo }}"},
			},
			ApproveWorkflowRun: &ApproveWorkflowRunConfig{
				AllowedPullRequests: []string{"${{ inputs.hidden }}", "${{ needs.handler.outputs.ids }}"},
			},
		},
	}
	var setup strings.Builder
	built := new(agentResult)
	agent, err := c.generateEngineInstallAndPreAgentSteps(built, new(appTokenOrigins), c.builderInputs(), &setup, data, nil, nil, false, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"GH_AW_INPUT_OWNER": "${{ inputs.owner }}",
		"GH_AW_INPUT_REPO":  "${{ inputs.repo }}",
	}, agent.safeOutputInputs)
	rendered := renderAgentSteps(t, built, setup.String())
	require.NotContains(t, rendered, "GH_AW_INPUT_HIDDEN")
	require.Contains(t, rendered, "-e GH_AW_INPUT_OWNER -e GH_AW_INPUT_REPO")
	require.Contains(t, rendered, `"GH_AW_INPUT_REPO": "\${GH_AW_INPUT_REPO}"`)
	var toml strings.Builder
	renderer := buildMCPRendererFactory(data, "toml", false, false, mcpRenderInputs{safeOutputInputs: agent.safeOutputInputs})(true)
	renderer.RenderSafeOutputsMCP(&toml, data)
	require.Contains(t, toml.String(), `"GH_AW_INPUT_OWNER", "GH_AW_INPUT_REPO"]`)
	require.Empty(t, c.engines.newDetectionEngineRun(data, agent.engine, c.pinServices()).execution.SafeOutputEnv())

	// A second setup must neither inherit the first selection nor replace it.
	durable := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot", Durable: &DurableConfig{RetentionDays: 7}},
		SafeOutputs: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{TargetRepoSlug: "org/${{ inputs.other }}"}},
	}
	other, err := c.generateEngineInstallAndPreAgentSteps(new(agentResult), new(appTokenOrigins), c.builderInputs(), &strings.Builder{}, durable, nil, nil, false, nil)
	require.NoError(t, err)
	require.NotNil(t, other.durablePlan)
	require.NotContains(t, stepsToString(other.durablePlan.setup.actions()), "GH_AW_INPUT_")
	for _, samples := range []bool{false, true} {
		c.settings.useSamples = samples
		var execution strings.Builder
		c.generateEngineExecutionSteps(data, c.engines, &execution, agent, "test.log")
		step := execution.String()
		require.Equal(t, samples, strings.Contains(step, "Replay safe-outputs samples (deterministic)"))
		require.Contains(t, step, "GH_AW_INPUT_OWNER: ${{ inputs.owner }}")
		require.Equal(t, 1, strings.Count(step, "GH_AW_INPUT_REPO: ${{ inputs.repo }}"))
		require.NotContains(t, step, "GH_AW_INPUT_OTHER")
	}
}

func TestBuildToolsMetaRuntimeDataExtractsExpressions(t *testing.T) {
	input := `{"dynamic_tools":[{"inputSchema":{"properties":{"repo":{"default":"${{ inputs.target_repo }}"}}}}]}`

	sanitized, envKeys, envValues := buildToolsMetaRuntimeData(input)

	require.Len(t, envKeys, 1)
	assert.Equal(t, "${{ inputs.target_repo }}", envValues[envKeys[0]])
	assert.Contains(t, sanitized, `"default":"${`+envKeys[0]+`}"`)
	assert.NotContains(t, sanitized, "${{ inputs.target_repo }}")
}

func TestBuildToolsMetaRuntimeDataWithoutExpressions(t *testing.T) {
	input := `{"dynamic_tools":[]}`

	sanitized, envKeys, envValues := buildToolsMetaRuntimeData(input)

	assert.Equal(t, input, sanitized)
	assert.Nil(t, envKeys)
	assert.Nil(t, envValues)
}

func TestBuildToolsMetaRuntimeDataWithMultipleDistinctExpressions(t *testing.T) {
	input := `{"description_suffixes":{"create_issue":"${{ inputs.target_repo }}"},"repo_params":{"owner":"${{ github.repository_owner }}"},"dynamic_tools":[]}`

	sanitized, envKeys, envValues := buildToolsMetaRuntimeData(input)

	require.Len(t, envKeys, 2)
	assert.NotContains(t, sanitized, "${{ inputs.target_repo }}")
	assert.NotContains(t, sanitized, "${{ github.repository_owner }}")
	seen := map[string]bool{}
	for _, key := range envKeys {
		seen[envValues[key]] = true
		assert.Contains(t, sanitized, "${"+key+"}")
	}
	assert.True(t, seen["${{ inputs.target_repo }}"])
	assert.True(t, seen["${{ github.repository_owner }}"])
}

func TestBuildToolsMetaRuntimeDataDedupesRepeatedExpression(t *testing.T) {
	input := `{"description_suffixes":{"a":"${{ inputs.target_repo }}","b":"${{ inputs.target_repo }}"},"dynamic_tools":[]}`

	sanitized, envKeys, envValues := buildToolsMetaRuntimeData(input)

	require.Len(t, envKeys, 1)
	assert.Equal(t, "${{ inputs.target_repo }}", envValues[envKeys[0]])
	assert.NotContains(t, sanitized, "${{ inputs.target_repo }}")
	assert.Equal(t, 2, strings.Count(sanitized, "${"+envKeys[0]+"}"))
}

func TestBuildToolsMetaRuntimeDataDecodesHTMLEscapedExpression(t *testing.T) {
	rawJSON, err := json.Marshal(map[string]any{
		"description_suffixes": map[string]string{
			"create_issue": "${{ inputs.enabled && 'yes' || 'no' }}",
		},
		"dynamic_tools": []any{},
	})
	require.NoError(t, err)
	input := string(rawJSON)
	// Confirm encoding/json HTML-escaped the expression as expected by this test.
	require.Contains(t, input, `\u0026\u0026`)

	sanitized, envKeys, envValues := buildToolsMetaRuntimeData(input)

	require.Len(t, envKeys, 1)
	assert.Equal(t, "${{ inputs.enabled && 'yes' || 'no' }}", envValues[envKeys[0]])
	assert.NotContains(t, envValues[envKeys[0]], `\u0026`)
	assert.Contains(t, sanitized, "${"+envKeys[0]+"}")
}
