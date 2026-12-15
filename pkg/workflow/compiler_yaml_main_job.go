package workflow

import (
	"strings"
)

// generateMainJobSteps generates the complete sequence of steps for the main agent execution job
// This is the heart of the workflow, orchestrating all steps from checkout through AI execution to artifact upload
func (c *Compiler) generateMainJobSteps(yaml *strings.Builder, data *WorkflowData, origins *[]stepFragmentPosition) error {
	compilerYamlLog.Printf("Generating main job steps for workflow: %s", data.Name)
	stepSections, err := prepareDetectionCheckoutStepSections(data)
	if err != nil {
		return err
	}

	// Phase 1: Initial setup, checkout, and repository imports
	checkoutMgr, needsCheckout, err := c.generateInitialAndCheckoutSteps(yaml, data, stepSections.preSteps, origins)
	if err != nil {
		return err
	}
	if err := c.generateLedgerProjectionStep(yaml, data); err != nil {
		return err
	}
	compilerYamlLog.Printf("Initial and checkout steps generated (needsCheckout=%v)", needsCheckout)

	for _, line := range generateComponentExecutionEvidenceStep("agent", "not_started", agentExecutionEvidencePath, "") {
		yaml.WriteString(line)
	}

	// Phase 2: Runtime detection, custom steps, and workspace setup
	effectiveCustomSteps, customStepsContainCheckout, err := c.generateRuntimeAndWorkspaceSetupSteps(yaml, data, stepSections.customSteps, needsCheckout)
	if err != nil {
		return err
	}
	needsGitConfig := needsCheckout || customStepsContainCheckout

	// Phase 3: Engine installation, MCP setup, and pre-agent preparation
	engine, err := c.generateEngineInstallAndPreAgentSteps(yaml, data, effectiveCustomSteps, stepSections.preAgentSteps, needsGitConfig)
	if err != nil {
		return err
	}
	data = c.withInstalledEngineVersion(data)

	// Pre-warm the allowed domains cache so that engine execution steps (GetExecutionSteps)
	// can reuse the pre-computed value instead of re-running the expensive map+sort
	// operation inside each engine's domain helper.  The result is stored in per-compile state
	// and is also used later by generateOutputCollectionStep.
	if _, err := c.computeAllowedDomainsForFirewall(data); err != nil {
		return err
	}

	// Phase 4: Agent execution and immediate post-agent steps
	yaml.WriteString(c.buildCaptureDetectionCheckoutStateStep(data))
	artifactPaths, logFileFull, err := c.generateAgentRunSteps(yaml, data, engine, needsGitConfig)
	if err != nil {
		return err
	}

	// Phase 5: Artifact collection, log parsing, upload, and cleanup
	compilerYamlLog.Printf("Main job steps generation complete for workflow: %s", data.Name)
	return c.generatePostAgentCollectionAndUpload(yaml, data, engine, artifactPaths, logFileFull, checkoutMgr)
}
