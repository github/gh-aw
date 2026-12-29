package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

func (e *AgyEngine) RenderMCPConfig(out *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData) error {
	return e.renderMCPConfig(out, tools, mcpTools, workflowData, mcpRenderInputs{})
}

func (e *AgyEngine) renderMCPConfig(out *strings.Builder, tools map[string]any, mcpTools []string, workflowData *WorkflowData, inputs mcpRenderInputs) error {
	return renderDefaultJSONMCPConfig(out, tools, mcpTools, workflowData, constants.ShellMcpServersJsonPath, inputs)
}

func (e *AgyEngine) GetMCPConfigAdapterFilename() string {
	return "convert_gateway_config_agy.cjs"
}

func (e *AgyEngine) GetMCPConfigAdapterWriteStep() GitHubActionStep {
	return nil
}
