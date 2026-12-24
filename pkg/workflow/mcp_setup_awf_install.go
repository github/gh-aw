package workflow

import (
	"cmp"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

func agenticWorkflowsInstallSteps(config ghAwSetupStepConfig) []actions.Step {
	installStep, err := generateGhAwSetupStep(config)
	if err != nil {
		mcpSetupGeneratorLog.Printf("Failed to resolve pinned setup-cli action reference for %s@%s: %v", config.actionRepo, config.cliVersion, err)
	}
	return []actions.Step{installStep, actions.RunStep{
		StepOptions: actions.StepOptions{Name: "Copy gh-aw binary for MCP Server"},
		Run: `bash "${RUNNER_TEMP}/gh-aw/actions/copy_gh_aw_binary_for_mcp.sh"
`,
	}}
}

func resolveAgenticWorkflowsCLIVersion(actionTag, featureTag, version string) string {
	cliVersion := cmp.Or(actionTag, featureTag, version)
	// "dev" and empty versions are not valid release pins; fall back to the
	// current compiler runtime version so setup-cli always receives a concrete
	// pinned release tag in non-dev modes.
	if cliVersion == "" || cliVersion == "dev" {
		cliVersion = getDefaultGhAWRuntimeVersion(version)
	}
	return cliVersion
}

func getActionTagFromFeatures(workflowData *WorkflowData) string {
	if workflowData == nil {
		return ""
	}
	tag, _ := workflowData.WorkflowPolicy.Features["action-tag"].(string)
	return tag
}
