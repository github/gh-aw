// Package workflow - BinEval evaluation job assembler.
package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var evalsJobLog = logger.New("workflow:evals_job")

const evalsStateDir = "/tmp/gh-aw/evals-state"

func evalsBranchName(workflowID string) string {
	return WorkflowStateBranchName(constants.EvalsBranchPrefix, workflowID)
}

func (c *compilerInputs) hasEvalsJob(data *WorkflowData) bool {
	return data.Evals.HasEvals() || c.adaptiveRoutingActive(data)
}

func evalsAgentSucceeded() conditions.ConditionNode {
	return BuildEquals(BuildPropertyAccess("needs.agent.result"), BuildStringLiteral("success"))
}

// buildEvalsJob creates a separate evals job that runs after the agent job (and detection
// job when enabled), allowing it to run in parallel with safe_outputs.
// The job downloads the agent artifact to access output files, runs a BinEval
// multi-question evaluation via the Decisions API, and uploads evals.jsonl as an artifact.
// Returns nil when neither workflow questions nor the routing judge are enabled.
func (c *compilation) buildEvalsJob(data *WorkflowData) (*Job, error) {
	if !c.hasEvalsJob(data) {
		evalsJobLog.Print("No workflow or routing evals; skipping evals job")
		return nil, nil
	}
	evalsJobLog.Print("Building evals job")

	decisionsData := c.buildEvalsDecisionData(data)
	prepared := c.buildEvalsPreparationSteps(data)
	steps := prepared.steps

	// Add the standalone Decisions invocation and result publication steps.
	steps = append(steps, c.buildEvalsJobSteps(data, decisionsData)...)

	if c.GetActionMode().IsDev() {
		steps = append(steps, c.generateRestoreActionsSetupStep())
	}

	// Determine job dependencies.
	// Evals always depends on agent and activation, and additionally on detection when the detection job is enabled.
	// This allows evals to run in parallel with safe_outputs.
	needs := []string{string(constants.AgentJobName), string(constants.ActivationJobName)}
	if IsDetectionJobEnabled(data.SafeOutputs) {
		needs = append(needs, string(constants.DetectionJobName))
	}
	evalsJobLog.Printf("Evals job dependencies resolved: needs=%v", needs)

	agentResult := evalsAgentSucceeded()
	if c.adaptiveRoutingActive(data) {
		agentFailed := conditions.ConditionNode(BuildEquals(BuildPropertyAccess("needs.agent.result"), BuildStringLiteral("failure")))
		if prCond := adaptiveRoutingPullRequestDownstreamCondition(data); prCond != nil {
			if data.Evals.HasEvals() {
				agentResult = BuildOr(agentResult, BuildAnd(agentFailed, prCond))
			} else {
				agentResult = BuildAnd(BuildOr(agentResult, agentFailed), prCond)
			}
		} else {
			agentResult = BuildOr(agentResult, agentFailed)
		}
	}
	jobCondition := RenderCondition(BuildAnd(BuildFunctionCall("always"), agentResult))

	// Determine runs-on: use evals override if set, otherwise ubuntu-latest.
	runsOn := "runs-on: ubuntu-latest"
	if rendered := renderRunsOnSnippet(data.Evals.RunsOn); rendered != "" {
		runsOn = normalizeRunsOnSnippet(rendered)
	}

	permissions := c.buildEvalsJobPermissions(data, decisionsData)
	if decisionsData.APIKey() == tokenBrokerCopilotRequestOutput {
		steps = append(steps, renderBrokerInvalidationStep(c.getCachedActionPin("actions/github-script", data), false)...)
	}

	job := &Job{
		Name:        string(constants.EvalsJobName),
		Needs:       needs,
		If:          jobCondition,
		RunsOn:      c.indentYAMLLines(runsOn, "    "),
		Environment: c.indentYAMLLines(data.Environment, "    "),
		Permissions: permissions,
		Outputs: map[string]string{
			"aic": "${{ steps.parse_evals_token_usage.outputs.aic }}",
		},
		Steps:     steps,
		setup:     prepared.setup,
		stepSlots: prepared.stepSlots,
	}
	if !data.Evals.HasEvals() {
		// Two Decisions requests time out after two minutes each. Bound the new
		// judge-only job without changing existing workflow evals timeouts.
		job.TimeoutMinutes = 10
	}

	return job, nil
}

func (c *compilation) buildEvalsPreparationSteps(data *WorkflowData) preparedJobSteps {
	var setup setupResult
	var steps []string

	// Add setup action steps for the shared runtime scripts.
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.GetActionMode().IsScript() {
		checkout := c.generateCheckoutActionsFolder(data)
		// Reuse the activation job trace ID so all jobs share one OTLP trace.
		evalsTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		evalsParentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		setup = c.generateSetupStepForJob(checkout, "evals", data, setupActionRef, SetupActionDestination, false, evalsTraceID, evalsParentSpanID, "")
		steps = append(steps, setup.steps...)
	}

	// Download agent output for the shared evaluation evidence.
	// Use activation-derived prefix since this job always depends on activation.
	agentArtifactPrefix := artifactPrefixExprForDownstreamJob(data)
	steps = append(steps, buildAgentOutputDownloadSteps(agentArtifactPrefix, c.getActionPin)...)

	// Download the current experiment variant assignments.
	steps = append(steps, buildExperimentArtifactDownloadSteps(data, c.getActionPin)...)
	return preparedJobSteps{steps: steps, setup: setup.requirements, stepSlots: setup.preStepSlots()}
}

func (c *compilerInputs) buildEvalsJobPermissions(data *WorkflowData, input DecisionsInput) *Permissions {
	perms := tokenperms.NewContentsRead()
	if input.APIKey() == decisionsGitHubToken {
		perms.Set(PermissionCopilotRequests, PermissionWrite)
	}
	if input.APIKey() == tokenBrokerCopilotRequestOutput || hasOTLPGitHubOIDCAuth(data) {
		perms.Set(PermissionIdToken, PermissionWrite)
	}
	return perms
}

// buildPushEvalsStateJob creates a job that downloads the evals artifact and commits it to a
// git branch ("evals/{sanitizedID}") so eval results can be read even when artifacts are absent.
func (c *compilation) buildPushEvalsStateJob(data *WorkflowData) (*Job, error) {
	if !data.Evals.HasEvals() {
		return nil, nil
	}

	evalsJobLog.Printf("Building push_evals_state job (branch=%s)", evalsBranchName(data.WorkflowID))

	var setup setupResult
	var steps []string

	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.GetActionMode().IsScript() {
		checkout := c.generateCheckoutActionsFolder(data)
		traceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		parentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		setup = c.generateSetupStepForJob(checkout, "push_evals_state", data, setupActionRef, SetupActionDestination, false, traceID, parentSpanID, "")
		steps = append(steps, setup.steps...)
	}

	steps = append(steps,
		"      - name: Checkout repository\n",
		fmt.Sprintf("        uses: %s\n", getActionPin("actions/checkout")),
		"        with:\n",
		"          persist-credentials: false\n",
		"          sparse-checkout: .\n",
	)

	steps = append(steps, c.generateGitConfigurationStepsWithToken("${{ github.token }}", "${{ github.repository }}")...)

	evalsArtifactName := artifactPrefixExprForDownstreamJob(data) + constants.EvalsArtifactName.String()
	downloadAction := c.getActionPin("actions/download-artifact")
	steps = append(steps,
		"      - name: Download evals artifact\n",
		fmt.Sprintf("        uses: %s\n", downloadAction),
		"        continue-on-error: true\n",
		"        with:\n",
	)
	steps = append(steps, downloadArtifactInputLines(evalsArtifactName, downloadAction)...)
	steps = append(steps, fmt.Sprintf("          path: %s\n", evalsStateDir))

	steps = append(steps, c.buildPushEvalsStateScript(data)...)

	if c.GetActionMode().IsDev() {
		steps = append(steps, c.generateRestoreActionsSetupStep())
	}

	evalsFinished := BuildNotEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.EvalsJobName)),
		BuildStringLiteral("skipped"),
	)
	notCancelled := &conditions.NotNode{Child: BuildFunctionCall("cancelled")}
	jobCondition := BuildAnd(BuildAnd(BuildFunctionCall("always"), notCancelled), evalsFinished)
	needs := []string{string(constants.EvalsJobName), string(constants.ActivationJobName)}
	if c.adaptiveRoutingActive(data) {
		jobCondition = BuildAnd(jobCondition, evalsAgentSucceeded())
		needs = append(needs, string(constants.AgentJobName))
	}

	job := &Job{
		Name:        pushEvalsStateJobName,
		RunsOn:      c.formatFrameworkJobRunsOn(data),
		If:          RenderCondition(jobCondition),
		Permissions: tokenperms.NewContentsWrite(),
		Needs:       needs,
		Steps:       steps,
		setup:       setup.requirements,
		stepSlots:   setup.preStepSlots(),
	}

	return job, nil
}

// buildPushEvalsStateScript builds the step that pushes evals.jsonl to the evals state
// branch. push_evals_state.cjs skips not-evaluated input (evals_status.json) before the
// generic state writer runs, so the branch keeps answer history only.
func (c *compilation) buildPushEvalsStateScript(data *WorkflowData) []string {
	return []string{
		"      - name: Push evals results to git\n",
		"        id: push_evals_state\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        env:\n",
		"          GH_TOKEN: ${{ github.token }}\n",
		"          GITHUB_RUN_ID: ${{ github.run_id }}\n",
		"          GITHUB_SERVER_URL: ${{ github.server_url }}\n",
		fmt.Sprintf("          GH_AW_STATE_DIR: %s\n", evalsStateDir),
		fmt.Sprintf("          GH_AW_STATE_BRANCH: %s\n", evalsBranchName(data.WorkflowID)),
		fmt.Sprintf("          GH_AW_STATE_FILES: %s\n", constants.EvalsResultFilename),
		"          GH_AW_STATE_LABEL: evals results\n",
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('" + SetupActionDestination + "/push_evals_state.cjs');\n",
		"            await main();\n",
	}
}
