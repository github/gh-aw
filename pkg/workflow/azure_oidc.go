package workflow

import "strings"

func isAzureOIDCWithAWF(input engineInput) bool {
	workflowData := engineSettings(input)
	if workflowData == nil || workflowData.EngineConfig() == nil || workflowData.EngineConfig().Auth == nil {
		return false
	}

	auth := workflowData.EngineConfig().Auth
	return auth.Type == "github-oidc" && auth.Provider == "azure" &&
		auth.AzureTenantID != "" && auth.AzureClientID != "" && runFirewallEnabled(workflowData)
}

// AWF binds cloud OIDC only to an explicitly configured Anthropic target.
func hasAnthropicTarget(input engineInput) bool {
	return strings.TrimSpace(extractAPITargetHost(input, "ANTHROPIC_BASE_URL")) != ""
}

func isAnthropicAzureOIDC(input engineInput) bool {
	workflowData := engineSettings(input)
	return isAzureOIDCWithAWF(workflowData) && hasAnthropicTarget(workflowData)
}

func anthropicUsesOIDC(input engineInput) bool {
	workflowData := engineSettings(input)
	if workflowData == nil || workflowData.EngineConfig() == nil ||
		workflowData.EngineConfig().ID != "claude" {
		return false
	}
	return isAnthropicWIF(workflowData) || isDatabricksOIDC(workflowData) || isAnthropicAzureOIDC(workflowData)
}
