package workflow

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

type agentStepSlots struct {
	beforeMCPSetup actions.RunStep
	afterAgent     []actions.RunStep
}

type executionStepPair struct {
	before actions.Step
	after  actions.Step
}

// Installation can select a version that earlier steps must not see.
type preparedAgent struct {
	installedVersion string

	engine           CodingAgentEngine
	durablePlan      *preparedDurablePlan
	inlineRouting    *inlineRouting
	safeOutputInputs map[string]string
	afterAgent       []actions.RunStep
}

type agentResult struct {
	installedVersion string
	steps            jobsteps.List
	storage          storageRequirements

	checkouts []detectionCheckout
}

func generatedSteps(steps []actions.Step) jobsteps.List {
	var list jobsteps.List
	for _, step := range steps {
		list.Append(jobsteps.Generated(step, nil))
	}
	return list
}

func (result *agentResult) addGenerated(steps []actions.Step) { result.add(steps...) }
func (result *agentResult) add(steps ...actions.Step) {
	for _, step := range steps {
		result.steps.Append(jobsteps.Generated(step, nil))
	}
}

func (c *compilation) generateMainJobSteps(appTokens *appTokenOrigins, in jobInputs, order *StepOrderTracker, data *WorkflowData, agentJobNeeds []string, bindings []*ExpressionMapping) (*agentResult, error) {
	compilerYamlLog.Printf("Generating main job steps for workflow: %s", data.DisplayName)
	stepSections := prepareDetectionCheckoutStepSections(data)

	// Phase 1: Initial setup, checkout, and repository imports
	result := &agentResult{}
	checkoutMgr, needsCheckout, err := c.generateInitialAndCheckoutSteps(result, appTokens, data, stepSections.preSteps)
	if err != nil {
		return nil, err
	}
	result.addGenerated(c.buildCommentMemoryAppTokenMintStep(appTokens, data, string(constants.AgentJobName), commentMemoryAgentAppTokenStepID))
	ledger := data.EffectiveTools().Memory.Ledger
	var credentials scriptEnv
	if ledger.HasCommentStorage() {
		result.addGenerated(commentMemoryEarlyConfigSteps(data.EffectiveTools().Memory.Comment, data.SafeOutputs, c.getCachedActionPin))
		credentials = ledgerCredentials(commentMemoryGitHubToken(data, commentMemoryAgentAppTokenStepID), commentMemoryGitHubTokenSource(data, commentMemoryAgentAppTokenStepID))
	}
	projection, err := ledgerProjectionSteps(ledger, c.getActionPin, credentials)
	if err != nil {
		return nil, err
	}
	result.addGenerated(projection)
	compilerYamlLog.Printf("Initial and checkout steps generated (needsCheckout=%v)", needsCheckout)

	result.add(executionEvidenceStep("agent", agentExecutionEvidencePath))

	// Phase 2: Runtime detection, custom steps, and workspace setup
	checkouts := checkoutMgr.agentCheckouts(c.settings.trialMode, c.settings.trialLogicalRepoSlug)

	effectiveCustomSteps, customStepsContainCheckout, driveAccess, err := c.generateRuntimeAndWorkspaceSetupSteps(result, appTokens, in, data, stepSections.customSteps, checkouts, bindings)
	if err != nil {
		return nil, err
	}
	needsGitConfig := needsCheckout || customStepsContainCheckout

	// Phase 3: Engine installation, MCP setup, and pre-agent preparation
	agent, err := c.generateEngineInstallAndPreAgentSteps(result, appTokens, in, data, effectiveCustomSteps, stepSections.preAgentSteps, needsGitConfig, agentJobNeeds)
	if err != nil {
		return nil, err
	}
	result.installedVersion = agent.installedVersion
	c.engines.installedVersion = agent.installedVersion

	// Pre-warm the allowed domains cache so that engine execution steps (GetExecutionSteps)
	// can reuse the pre-computed value instead of re-running the expensive map+sort
	// operation inside each engine's domain helper.  The result is stored in per-compile state
	// and is also used later by generateOutputCollectionStep.
	if _, err := c.computeAllowedDomainsForFirewall(data); err != nil {
		return nil, err
	}

	// Phase 4: Agent execution and immediate post-agent steps

	result.storage.drive = driveAccess
	if needsDetectionCheckoutState(data.SafeOutputs) {
		result.checkouts, err = checkouts.workspaceCheckouts(stepSections)
		if err != nil {
			return nil, err
		}
		result.add(captureCheckoutStateStep(c.getActionPin, result.checkouts))
	}
	artifactPaths, logFileFull, err := c.generateAgentRunSteps(data, in.engineBinding, order, agent, needsGitConfig, result)
	if err != nil {
		return nil, err
	}

	// Phase 5: Artifact collection, log parsing, upload, and cleanup
	compilerYamlLog.Printf("Main job steps generation complete for workflow: %s", data.DisplayName)
	commitsDrive, err := c.generatePostAgentCollectionAndUpload(data, order, result, agent.engine, artifactPaths, logFileFull, checkoutMgr)
	if err != nil {
		return nil, err
	}
	if commitsDrive {
		result.storage.drive = PermissionWrite
	}
	return result, nil
}
