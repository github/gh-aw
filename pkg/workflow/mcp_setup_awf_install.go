package workflow

import "strings"

func generateAgenticWorkflowsInstallStep(c *Compiler, yaml *strings.Builder, hasAgenticWorkflows bool, workflowData *WorkflowData) {
	if !hasAgenticWorkflows {
		return
	}

	config := c.ghAwCLISetupConfig(workflowData, resolveGitHubToken(""))
	config.actionMode = c.GetActionMode()
	installStep, err := generateGhAwSetupStep(config)
	if err != nil {
		mcpSetupGeneratorLog.Printf("Failed to resolve pinned setup-cli action reference for %s@%s: %v", config.actionRepo, config.cliVersion, err)
	}
	for _, line := range installStep {
		yaml.WriteString(line + "\n")
	}
	writeCopyGhAwBinaryStep(yaml)
}

func resolveAgenticWorkflowsCLIVersion(c *Compiler, workflowData *WorkflowData) string {
	cliVersion := c.actionTag
	if cliVersion == "" {
		cliVersion = getActionTagFromFeatures(workflowData)
	}
	if cliVersion == "" {
		cliVersion = c.version
	}
	// "dev" and empty versions are not valid release pins; fall back to the
	// current compiler runtime version so setup-cli always receives a concrete
	// pinned release tag in non-dev modes.
	if cliVersion == "" || cliVersion == "dev" {
		cliVersion = getDefaultGhAWRuntimeVersion(c.version)
	}
	return cliVersion
}

func getActionTagFromFeatures(workflowData *WorkflowData) string {
	if workflowData == nil || workflowData.Slices.WorkflowPolicy.Features == nil {
		return ""
	}
	actionTagVal, exists := workflowData.Slices.WorkflowPolicy.Features["action-tag"]
	if !exists {
		return ""
	}
	actionTagStr, ok := actionTagVal.(string)
	if !ok || actionTagStr == "" {
		return ""
	}
	return actionTagStr
}
