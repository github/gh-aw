package workflow

import (
	"strconv"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/assert"
)

// Keep this topology contract paired with the unset-bootstrap URL check in
// actions/setup/js/claude_harness.test.cjs.
func TestLLMProviderGatewayBaseURLFollowsNetworkTopology(t *testing.T) {
	tests := []struct {
		name         string
		workflowData engineInput
		provider     LLMProvider
		expectedURL  string
	}{
		{
			name: "default isolated Docker runtime",
			workflowData: &WorkflowData{
				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}}},
			},
			provider:    LLMProviderGitHub,
			expectedURL: "http://" + constants.AWFAPIProxyHostname + ":" + strconv.Itoa(constants.CopilotLLMGatewayPort),
		},
		{
			name: "host-access runtime",
			workflowData: &WorkflowData{
				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf", Runtime: AgentRuntimeDockerSudoIptables}}},
			},
			provider:    LLMProviderAnthropic,
			expectedURL: "http://host.docker.internal:" + strconv.Itoa(constants.ClaudeLLMGatewayPort),
		},
		{
			name: "non-isolated runtime",
			workflowData: &WorkflowData{
				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}}},
			},
			provider:    LLMProviderOpenAI,
			expectedURL: "http://host.docker.internal:" + strconv.Itoa(constants.CodexLLMGatewayPort),
		},
		{
			name: "detection run on default isolated Docker runtime",
			workflowData: testRun(runPhaseDetection, &WorkflowData{

				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}}},
			}),
			provider:    LLMProviderGitHub,
			expectedURL: "http://" + constants.AWFAPIProxyHostname + ":" + strconv.Itoa(constants.CopilotLLMGatewayPort),
		},
		{
			name: "detection run on host-access runtime",
			workflowData: testRun(runPhaseDetection, &WorkflowData{

				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF, Runtime: AgentRuntimeDockerSudoIptables}}},
			}),
			provider:    LLMProviderGitHub,
			expectedURL: "http://host.docker.internal:" + strconv.Itoa(constants.CopilotLLMGatewayPort),
		},
		{
			name: "evals run on default isolated Docker runtime",
			workflowData: testRun(runPhaseEvals, &WorkflowData{

				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}}},
			}),
			provider:    LLMProviderGitHub,
			expectedURL: "http://" + constants.AWFAPIProxyHostname + ":" + strconv.Itoa(constants.CopilotLLMGatewayPort),
		},
		{
			name: "evals run on host-access runtime",
			workflowData: testRun(runPhaseEvals, &WorkflowData{

				Slices: FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF, Runtime: AgentRuntimeDockerSudoIptables}}},
			}),
			provider:    LLMProviderGitHub,
			expectedURL: "http://host.docker.internal:" + strconv.Itoa(constants.CopilotLLMGatewayPort),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expectedURL, llmProviderGatewayBaseURL(tt.provider, engineSettings(tt.workflowData)))
		})
	}
}
