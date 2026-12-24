package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// Before redaction, write legacy fragments in order and register typed steps
// with agentResult so its secret scan sees both representations.
type agentStepSlots struct {
	beforeMCPSetup actions.RunStep
	afterAgent     []actions.RunStep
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

// Installation can select a version that earlier steps must not see.
type preparedAgent struct {
	installedVersion string
	data             *WorkflowData
	engine           CodingAgentEngine
	durablePlan      *preparedDurablePlan
	inlineRouting    *inlineRouting
	safeOutputInputs map[string]string
	afterAgent       []actions.RunStep
}

type agentResult struct {
	installedVersion         string
	insertions               []agentInsertion
	storage                  storageRequirements
	data                     *WorkflowData
	checkouts                []detectionCheckout
	routingStart, routingEnd int
}

type agentInsertion struct {
	name      string
	offset    int
	steps     jobsteps.List
	generated []actions.Step
}

func generatedSteps(steps []actions.Step) jobsteps.List {
	var list jobsteps.List
	for _, step := range steps {
		list.Append(jobsteps.Generated(step, nil))
	}
	return list
}

func (result *agentResult) addGenerated(yaml *strings.Builder, steps []actions.Step) {
	if len(steps) == 0 {
		return
	}
	result.insertions = append(result.insertions, agentInsertion{name: fmt.Sprintf("shared-%d", len(result.insertions)), offset: yaml.Len(), generated: steps})
}

func (result *agentResult) generatedSlots(start int) []jobsteps.Slot {
	var slots []jobsteps.Slot
	for _, ins := range result.insertions {
		slots = append(slots, jobsteps.Slot{Before: start, Offset: ins.offset, Steps: ins.generated})
	}
	return slots
}

func (result *agentResult) insertList(yaml *strings.Builder, name string, steps jobsteps.List) {
	result.insertions = append(result.insertions, agentInsertion{name: name, offset: yaml.Len(), steps: steps})
}

func (result *agentResult) insert(yaml *strings.Builder, name string, step actions.Step) {
	result.insertList(yaml, name, jobsteps.Generated(step, nil))
}

func (result *agentResult) position(start, offset int) jobsteps.TokenPosition {
	if result.routingEnd > result.routingStart && offset >= result.routingStart {
		return jobsteps.TokenPosition{Fragment: start + 1, Offset: offset - result.routingStart}
	}
	return jobsteps.TokenPosition{Fragment: start, Offset: offset}
}

func (result *agentResult) stepSlots(start int) []jobsteps.Slot {
	var slots []jobsteps.Slot
	for _, insertion := range result.insertions {
		at := result.position(start, insertion.offset)
		slots = append(slots, jobsteps.Slot{Name: insertion.name, Before: at.Fragment, Offset: at.Offset, Steps: insertion.generated, StartsFragment: insertion.name == "agent-evidence"})
	}
	return slots
}

func (result *agentResult) fillSteps(list *jobsteps.List) error {
	for _, insertion := range result.insertions {
		if len(insertion.generated) > 0 {
			continue
		}
		if err := list.Fill("agent", insertion.name, insertion.steps); err != nil {
			return err
		}
	}
	return nil
}

func (result *agentResult) secrets(text string) jobsteps.References {
	if result == nil || len(result.insertions) == 0 {
		return jobsteps.ScanSecrets(text)
	}
	var structured jobsteps.List
	for _, insertion := range result.insertions {
		structured.Append(insertion.steps)
		structured.Append(generatedSteps(insertion.generated))
	}
	return structured.Secrets(text)
}

func (c *compilation) generateMainJobSteps(appTokens *appTokenOrigins, in jobInputs, order *StepOrderTracker, yaml *strings.Builder, data *WorkflowData, agentJobNeeds []string, bindings []*ExpressionMapping) (*agentResult, error) {
	compilerYamlLog.Printf("Generating main job steps for workflow: %s", data.DisplayName)
	stepSections := prepareDetectionCheckoutStepSections(data)

	// Phase 1: Initial setup, checkout, and repository imports
	result := &agentResult{}
	checkoutMgr, needsCheckout, err := c.generateInitialAndCheckoutSteps(result, appTokens, yaml, data, stepSections.preSteps)
	if err != nil {
		return nil, err
	}
	result.addGenerated(yaml, c.buildCommentMemoryAppTokenMintStep(appTokens, data, string(constants.AgentJobName), commentMemoryAgentAppTokenStepID))
	ledger := data.EffectiveTools().Memory.Ledger
	var credentials scriptEnv
	if ledger.HasCommentStorage() {
		result.addGenerated(yaml, commentMemoryEarlyConfigSteps(data.EffectiveTools().Memory.Comment, data.SafeOutputs, c.getCachedActionPin))
		credentials = ledgerCredentials(commentMemoryGitHubToken(data, commentMemoryAgentAppTokenStepID), commentMemoryGitHubTokenSource(data, commentMemoryAgentAppTokenStepID))
	}
	projection, err := ledgerProjectionSteps(ledger, c.getActionPin, credentials)
	if err != nil {
		return nil, err
	}
	result.addGenerated(yaml, projection)
	compilerYamlLog.Printf("Initial and checkout steps generated (needsCheckout=%v)", needsCheckout)

	result.insert(yaml, "agent-evidence", executionEvidenceStep("agent", agentExecutionEvidencePath))

	// Phase 2: Runtime detection, custom steps, and workspace setup
	checkouts := checkoutMgr.agentCheckouts(c.settings.trialMode, c.settings.trialLogicalRepoSlug)

	effectiveCustomSteps, customStepsContainCheckout, driveAccess, err := c.generateRuntimeAndWorkspaceSetupSteps(result, appTokens, in, yaml, data, stepSections.customSteps, checkouts, bindings)
	if err != nil {
		return nil, err
	}
	needsGitConfig := needsCheckout || customStepsContainCheckout

	// Phase 3: Engine installation, MCP setup, and pre-agent preparation
	agent, err := c.generateEngineInstallAndPreAgentSteps(result, appTokens, in, yaml, data, effectiveCustomSteps, stepSections.preAgentSteps, needsGitConfig, agentJobNeeds)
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
	result.data = data
	result.storage.drive = driveAccess
	if needsDetectionCheckoutState(data.SafeOutputs) {
		result.checkouts, err = checkouts.workspaceCheckouts(stepSections)
		if err != nil {
			return nil, err
		}
		yaml.WriteString(captureCheckoutStateStep(c.getActionPin, result.checkouts))
	}
	artifactPaths, logFileFull, err := c.generateAgentRunSteps(in.engineBinding, order, yaml, agent, needsGitConfig, result)
	if err != nil {
		return nil, err
	}

	// Phase 5: Artifact collection, log parsing, upload, and cleanup
	compilerYamlLog.Printf("Main job steps generation complete for workflow: %s", data.DisplayName)
	commitsDrive, err := c.generatePostAgentCollectionAndUpload(order, yaml, result, agent.engine, artifactPaths, logFileFull, checkoutMgr)
	if err != nil {
		return nil, err
	}
	if commitsDrive {
		result.storage.drive = PermissionWrite
	}
	return result, nil
}
