// Package workflow - BinEval evaluation job assembler.
package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var evalsJobLog = logger.New("workflow:evals_job")

const evalsStateDir = "/tmp/gh-aw/evals-state"

func evalsBranchName(workflowID string) string {
	return WorkflowStateBranchName(constants.EvalsBranchPrefix, workflowID)
}

func (c *compilation) hasEvalsJob(data *WorkflowData) bool {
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
	setup := c.prepareStateSetup(data, "evals")
	evidence := c.evalsEvidence(data, decisionsData)
	setup.slots = setup.preStepSlots()
	downloads := buildAgentOutputDownloadSteps(evidence.prefix, c.getActionPin)
	downloads = append(downloads, buildExperimentArtifactDownloadSteps(data, c.getActionPin)...)
	setup.slots = append(setup.slots, generatedAt(len(setup.steps), downloads...))
	// Determine runs-on: use evals override if set, otherwise ubuntu-latest.
	runsOn := "runs-on: ubuntu-latest"
	if rendered := renderRunsOnSnippet(data.Evals.RunsOn); rendered != "" {
		runsOn = normalizeRunsOnSnippet(rendered)
	}

	placement := stateJobPlacement{runsOn: c.indentYAMLLines(runsOn, "    "), environment: c.indentYAMLLines(data.Environment, "    ")}
	return buildEvalsJob(c.references().generated, setup, placement, decisionsData, evidence, IsDetectionJobEnabled(data.SafeOutputs)), nil
}

func buildEvalsJob(refs actionrefs.References, setup stateJobSetup, placement stateJobPlacement, decisionsData DecisionsInput, evidence evalsEvidence, detection bool) *Job {
	body, request := buildEvalsJobSteps(refs, evidence, decisionsData)
	initEvidence := executionEvidenceStep("evals", evalsExecutionEvidencePath)
	initEvidence.If = actions.Context("always()")
	setup.slots = append(setup.slots, generatedAt(len(setup.steps), initEvidence))
	if len(request.Steps) > 0 {
		request.Before += len(setup.steps)
		setup.slots = append(setup.slots, request)
	}
	steps := append(setup.steps, body...)
	slots := setup.finish(refs, steps)
	hasEvals := len(decisionsData.Questions()) > 0
	// Determine job dependencies.
	// Evals always depends on agent and activation, and additionally on detection when the detection job is enabled.
	// This allows evals to run in parallel with safe_outputs.
	needs := []string{string(constants.AgentJobName), string(constants.ActivationJobName)}
	if detection {
		needs = append(needs, string(constants.DetectionJobName))
	}
	evalsJobLog.Printf("Evals job dependencies resolved: needs=%v", needs)

	agentResult := evalsAgentSucceeded()
	if evidence.judge {
		agentFailed := conditions.ConditionNode(BuildEquals(BuildPropertyAccess("needs.agent.result"), BuildStringLiteral("failure")))
		if prCond := evidence.pr; prCond != nil {
			if hasEvals {
				agentResult = BuildOr(agentResult, BuildAnd(agentFailed, prCond))
			} else {
				agentResult = BuildAnd(BuildOr(agentResult, agentFailed), prCond)
			}
		} else {
			agentResult = BuildOr(agentResult, agentFailed)
		}
	}
	jobCondition := RenderCondition(BuildAnd(BuildFunctionCall("always"), agentResult))

	permissions := buildEvalsJobPermissions(decisionsData)
	if decisionsData.APIKey() == tokenBrokerCopilotRequestOutput {
		slots = append(slots, jobsteps.Slot{Before: len(steps), Steps: renderBrokerInvalidationStep(refs.Pin("actions/github-script"), false)})
	}

	job := &Job{
		Name:        string(constants.EvalsJobName),
		Needs:       needs,
		If:          jobCondition,
		RunsOn:      placement.runsOn,
		Environment: placement.environment,
		Permissions: permissions,
		Outputs: map[string]string{
			"aic": "${{ steps.parse_evals_token_usage.outputs.aic }}",
		},
		steps: jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: slots}),
		setup: setup.requirements,
	}
	if !hasEvals {
		// Two Decisions requests time out after two minutes each. Bound the new
		// judge-only job without changing existing workflow evals timeouts.
		job.TimeoutMinutes = 10
	}

	return job
}

func buildEvalsJobPermissions(input DecisionsInput) *Permissions {
	perms := tokenperms.NewContentsRead()
	if input.APIKey() == decisionsGitHubToken {
		perms.Set(PermissionCopilotRequests, PermissionWrite)
	}
	if input.APIKey() == tokenBrokerCopilotRequestOutput {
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

	setup := c.prepareStateCheckout(data, pushEvalsStateJobName)
	return buildPushEvalsStateJob(c.references().generated, setup, c.formatFrameworkJobRunsOn(data), artifactPrefixExprForDownstreamJob(data), evalsBranchName(data.WorkflowID), c.adaptiveRoutingActive(data)), nil
}

func buildPushEvalsStateJob(refs actionrefs.References, setup stateJobSetup, runsOn, prefix, branch string, adaptive bool) *Job {
	steps := setup.steps
	evalsArtifactName := prefix + constants.EvalsArtifactName.String()
	setup.slots = append(setup.slots, generatedAt(len(steps), mergedArtifactDownload("Download evals artifact", evalsArtifactName, evalsStateDir, refs.StrictPin("actions/download-artifact"))))
	steps = append(steps, buildPushEvalsStateScript(refs, branch)...)

	evalsFinished := BuildNotEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.EvalsJobName)),
		BuildStringLiteral("skipped"),
	)
	notCancelled := &conditions.NotNode{Child: BuildFunctionCall("cancelled")}
	jobCondition := BuildAnd(BuildAnd(BuildFunctionCall("always"), notCancelled), evalsFinished)
	needs := []string{string(constants.EvalsJobName), string(constants.ActivationJobName)}
	if adaptive {
		jobCondition = BuildAnd(jobCondition, evalsAgentSucceeded())
		needs = append(needs, string(constants.AgentJobName))
	}

	job := &Job{
		Name:        pushEvalsStateJobName,
		RunsOn:      runsOn,
		If:          RenderCondition(jobCondition),
		Permissions: tokenperms.NewContentsWrite(),
		Needs:       needs,
		steps:       jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: setup.finish(refs, steps)}),
		setup:       setup.requirements,
	}

	return job
}

// buildPushEvalsStateScript builds the step that pushes evals.jsonl to the evals state
// branch. push_evals_state.cjs skips not-evaluated input (evals_status.json) before the
// generic state writer runs, so the branch keeps answer history only.
func buildPushEvalsStateScript(refs actionrefs.References, branch string) []string {
	return []string{
		"      - name: Push evals results to git\n",
		"        id: push_evals_state\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", refs.Pin("actions/github-script")),
		"        env:\n",
		"          GH_TOKEN: ${{ github.token }}\n",
		"          GITHUB_RUN_ID: ${{ github.run_id }}\n",
		"          GITHUB_SERVER_URL: ${{ github.server_url }}\n",
		fmt.Sprintf("          GH_AW_STATE_DIR: %s\n", evalsStateDir),
		fmt.Sprintf("          GH_AW_STATE_BRANCH: %s\n", branch),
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
