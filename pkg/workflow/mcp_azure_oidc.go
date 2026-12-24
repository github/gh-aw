package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
)

func validateHTTPMCPAzureOIDCGateway(data *WorkflowData) error {
	if data == nil {
		return nil
	}
	tools := data.Tools.MCPConnectionTools()
	for _, name := range sliceutil.SortedKeys(tools) {
		tool, ok := tools[name].(map[string]any)
		if !ok {
			continue
		}
		if hasMCP, mcpType := hasMCPConfig(tool); !hasMCP || mcpType != "http" {
			continue
		}
		config, err := mcpconfig.DecodeConnection(tool, name)
		if err != nil {
			return err
		}
		if config.Type != "http" || config.Auth == nil || config.Auth.Provider != "azure" {
			continue
		}
		if gateway := data.Sandbox.MCP; gateway != nil {
			if gateway.Container != "" && gateway.Container != constants.DefaultMCPGatewayContainer {
				if !isFullSemanticVersion(gateway.Version) {
					return fmt.Errorf("mcp-servers.%s.auth.provider: azure requires an explicit sandbox.mcp.version with a full semantic version for a custom gateway build supporting Azure federation", name)
				}
				continue
			}
		}
		version := effectiveMCPGatewayVersion(data.Sandbox.MCP, data.Enclaves.DynamicPolicyEnabled())
		minVersion := string(constants.MCPGAzureOIDCMinVersion)
		if !isFullSemanticVersion(version) || semverutil.Compare(version, minVersion) < 0 {
			return fmt.Errorf("mcp-servers.%s.auth.provider: azure requires MCP gateway %s or newer; effective version is %s", name, minVersion, version)
		}
	}
	return nil
}
