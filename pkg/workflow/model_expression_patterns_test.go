//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/require"
)

func TestExperimentalSubagentModelPatterns(t *testing.T) {
	data := &WorkflowData{
		Experiments: testExperiment("model", "small", "large", "small"),
		ModelPolicy: modelpolicy.Resolved{
			Aliases: map[string][]string{
				"small":  {"copilot/*mini*", "nested"},
				"nested": {"copilot/*haiku*"},
				"large":  {"copilot/gpt-5.4"},
			},
		},
	}
	patterns := []string{"github-copilot/*mini*", "github-copilot/*haiku*", "github-copilot/gpt-5.4"}
	for _, request := range []string{
		"${{ experiments.model }}",
		"${{ needs.activation.outputs.model }}",
		"${{ steps.pick-experiment.outputs.model }}",
		"${{ experiments.model }}?effort=high",
	} {
		t.Run(request, func(t *testing.T) {
			require.Equal(t, patterns, expandSubagentModelPatterns(request, workflowEngineSettings(data), "github-copilot"))
		})
	}
	require.Nil(t, expandSubagentModelPatterns("${{ experiments.unknown }}", workflowEngineSettings(data), "github-copilot"))
	require.Nil(t, expandSubagentModelPatterns("${{ inputs.model }}", workflowEngineSettings(data), "github-copilot"))
	require.Equal(t, []string{"openai/gpt-5.4"}, expandSubagentModelPatterns("gpt-5.4", workflowEngineSettings(data), "openai"))
}

func TestValidateExperimentalSubagentModels(t *testing.T) {
	for _, model := range []string{
		"small",
		"${{ experiments.model }}",
		"${{ experiments.model }}?effort=high",
		"${{ format('experiments.model-{0}', inputs.suffix) }}",
	} {
		t.Run(model, func(t *testing.T) {
			require.NoError(t, validateExperimentalSubagentModels(&WorkflowData{
				Experiments:    testExperiment("model", "small", "large"),
				SubAgentModels: []parser.SubAgentModel{{Name: "reader", Model: model}},
			}))
		})
	}
}

func TestExperimentalSubagentRoutingPolicy(t *testing.T) {
	data := &WorkflowData{
		Experiments: testExperiment("model", "small", "large"),
		ModelPolicy: modelpolicy.Resolved{
			Aliases: map[string][]string{
				"small": {"copilot/*mini*"},
				"large": {"copilot/gpt-5.4"},
			},
		},
		SubAgentModels: []parser.SubAgentModel{{Name: "reader", Model: "${{ experiments.model }}"}},
	}
	models := routingModels{workflowEngineSettings(data), data.SubAgentModels}
	routing := bindInlineRouting(models.run, "", nil)
	require.Empty(t, routing.subAgentModelPolicyWarnings(models, nil, []string{"gpt-5.4"}))
	require.Empty(t, routing.subAgentModelPolicyWarnings(models, []string{"gpt-6-sol", "gpt-5-mini"}, nil))
	require.Len(t, routing.subAgentModelPolicyWarnings(models, []string{"gpt-6-sol"}, nil), 1, "excluded experiment alternatives must warn that AWF will reject them")
}
