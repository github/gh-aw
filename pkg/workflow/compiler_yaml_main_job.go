package workflow

import (
	"strings"
)

// Unlike late-bound jobStepSlot entries, these slots must be written into the
// agent fragment in order: redaction scans the preceding YAML before upload.
type agentStepSlots struct {
	afterEngineInstall agentSteps
	afterPlugins       agentSteps
	beforeMCPSetup     agentSteps
	afterAgent         agentSteps
	afterGatewayStop   agentSteps
	beforeRedaction    agentSteps
}

type executionStepPair struct {
	before string
	after  string
}

type agentSteps []GitHubActionStep

func (steps agentSteps) writeTo(yaml *strings.Builder) {
	for _, step := range steps {
		for _, line := range step {
			yaml.WriteString(line)
			yaml.WriteByte('\n')
		}
	}
}

// preparedAgent belongs to one main job. Its optional durable plan is validated
// after engine installation and before MCP setup, then used through checkpoint
// upload. Neither detection nor the next workflow inherits it.
type preparedAgent struct {
	engine           CodingAgentEngine
	durablePlan      *DurableExecutionPlan
	safeOutputInputs map[string]string
	afterAgent       agentSteps
	afterGatewayStop agentSteps
}

// generateMainJobSteps generates the complete sequence of steps for the main agent execution job
// This is the heart of the workflow, orchestrating all steps from checkout through AI execution to artifact upload
func (c *Compiler) generateMainJobSteps(yaml *strings.Builder, data *WorkflowData, agentJobNeeds []string, bindings []*ExpressionMapping, origins *[]stepFragmentPosition) error {
	compilerYamlLog.Printf("Generating main job steps for workflow: %s", data.DisplayName)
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
	effectiveCustomSteps, customStepsContainCheckout, err := c.generateRuntimeAndWorkspaceSetupSteps(yaml, data, stepSections.customSteps, needsCheckout, bindings)
	if err != nil {
		return err
	}
	needsGitConfig := needsCheckout || customStepsContainCheckout

	// Phase 3: Engine installation, MCP setup, and pre-agent preparation
	agent, err := c.generateEngineInstallAndPreAgentSteps(yaml, data, effectiveCustomSteps, stepSections.preAgentSteps, needsGitConfig, agentJobNeeds)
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
	artifactPaths, logFileFull, err := c.generateAgentRunSteps(yaml, data, agent, needsGitConfig)
	if err != nil {
		return err
	}

	// Phase 5: Artifact collection, log parsing, upload, and cleanup
	compilerYamlLog.Printf("Main job steps generation complete for workflow: %s", data.DisplayName)
	return c.generatePostAgentCollectionAndUpload(yaml, data, agent.engine, artifactPaths, logFileFull, checkoutMgr)
}
