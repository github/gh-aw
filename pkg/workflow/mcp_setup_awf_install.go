package workflow

import "strings"

func generateAgenticWorkflowsInstallStep(c *compilation, yaml *strings.Builder, hasAgenticWorkflows bool, workflowData *WorkflowData) {
	if !hasAgenticWorkflows {
		return
	}

	config := c.ghAwCLISetupConfig(workflowData, resolveGitHubToken(""))
	config.actionMode = c.settings.GetActionMode()
	installStep, err := generateGhAwSetupStep(config)
	if err != nil {
		mcpSetupGeneratorLog.Printf("Failed to resolve pinned setup-cli action reference for %s@%s: %v", config.actionRepo, config.cliVersion, err)
	}
	for _, line := range installStep {
		yaml.WriteString(line + "\n")
	}
	writeCopyGhAwBinaryStep(yaml)
}

// writeCopyGhAwBinaryStep copies the installed gh-aw extension binary to GhAwBinaryPath.
func writeCopyGhAwBinaryStep(b *strings.Builder) {
	b.WriteString("      - name: Copy gh-aw binary for MCP Server\n")
	b.WriteString("        run: |\n")
	b.WriteString("          bash \"${RUNNER_TEMP}/gh-aw/actions/copy_gh_aw_binary_for_mcp.sh\"\n")
}

// ghAwCLISetupConfig is the setup-cli configuration that installs the gh-aw binary in a compiled job.
func (c *compilation) ghAwCLISetupConfig(data *WorkflowData, token string) ghAwSetupStepConfig {
	cliVersion := resolveAgenticWorkflowsCLIVersion(c, data)
	return ghAwSetupStepConfig{
		cliVersion:           cliVersion,
		actionRepo:           GitHubActionsOrgRepo + "/setup-cli",
		fallbackActionRefTag: cliVersion,
		workflowData:         data,
		withFields:           map[string]string{"github-token": token},
		actionPins:           c.pinServices(),
	}
}

func resolveAgenticWorkflowsCLIVersion(c *compilation, workflowData *WorkflowData) string {
	cliVersion := c.settings.actionTag
	if cliVersion == "" {
		cliVersion = getActionTagFromFeatures(workflowData)
	}
	if cliVersion == "" {
		cliVersion = c.settings.version
	}
	// "dev" and empty versions are not valid release pins; fall back to the
	// current compiler runtime version so setup-cli always receives a concrete
	// pinned release tag in non-dev modes.
	if cliVersion == "" || cliVersion == "dev" {
		cliVersion = getDefaultGhAWRuntimeVersion(c.settings.version)
	}
	return cliVersion
}

func getActionTagFromFeatures(workflowData *WorkflowData) string {
	if workflowData == nil || workflowData.WorkflowPolicy.Features == nil {
		return ""
	}
	actionTagVal, exists := workflowData.WorkflowPolicy.Features["action-tag"]
	if !exists {
		return ""
	}
	actionTagStr, ok := actionTagVal.(string)
	if !ok || actionTagStr == "" {
		return ""
	}
	return actionTagStr
}
