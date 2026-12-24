package workflow

import "strings"

func isAzureOIDCWithAWF(workflowData *EngineRun) bool {
	if workflowData == nil || workflowData.EngineConfig() == nil || workflowData.EngineConfig().Auth == nil {
		return false
	}

	auth := workflowData.EngineConfig().Auth
	return auth.Type == "github-oidc" && auth.Provider == "azure" &&
		auth.AzureTenantID != "" && auth.AzureClientID != "" && runFirewallEnabled(workflowData)
}

// AWF binds cloud OIDC only to an explicitly configured Anthropic target.
func hasAnthropicTarget(input *EngineRun) bool {
	return strings.TrimSpace(extractAPITargetHost(input, "ANTHROPIC_BASE_URL")) != ""
}

func isAnthropicAzureOIDC(workflowData *EngineRun) bool {
	return isAzureOIDCWithAWF(workflowData) && hasAnthropicTarget(workflowData)
}

func anthropicUsesOIDC(workflowData *EngineRun) bool {
	return isAnthropicWIF(workflowData) || isDatabricksOIDC(workflowData) || isAnthropicAzureOIDC(workflowData)
}
