package workflow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

const (
	evalsDir              = "/tmp/gh-aw/evals"
	evalsResultsPath      = "/tmp/gh-aw/" + string(constants.EvalsResultFilename)
	evalsStatusPath       = "/tmp/gh-aw/" + string(constants.EvalsStatusFilename)
	defaultDecisionsModel = "copilot/gpt-6-luna-decisions"
)

// Evals use a standalone Decisions client, not an agent engine or MCP tools.
type evalsEvidence struct {
	prefix                 string
	secrets                []string
	judge                  bool
	pr                     conditions.ConditionNode
	workflowID, generation string
}

func (c *compilation) evalsEvidence(data *WorkflowData, input DecisionsInput) evalsEvidence {
	e := evalsEvidence{prefix: artifactPrefixExprForDownstreamJob(data), secrets: collectEvalsSecretReferences(data, input.Model()), judge: c.adaptiveRoutingActive(data)}
	if e.judge {
		e.pr = adaptiveRoutingPullRequestDownstreamCondition(data)
		e.workflowID, e.generation = data.WorkflowID, routingGenerationHash(data)
	}
	return e
}

func buildEvalsJobSteps(refs actionrefs.References, evidence evalsEvidence, input DecisionsInput) ([]string, jobsteps.Slot) {
	var slot jobsteps.Slot
	steps := generateComponentExecutionEvidenceStep("evals", "not_started", evalsExecutionEvidencePath, "always()")
	judge := evidence.judge
	hasWorkflowEvals := len(input.Questions()) > 0
	var workflowGate, judgeGate string
	if judge && hasWorkflowEvals {
		workflowGate = RenderCondition(evalsAgentSucceeded())
		if pr := evidence.pr; pr != nil {
			judgeGate = RenderCondition(pr)
		}
	}
	scriptPin := refs.Pin("actions/github-script")
	if hasWorkflowEvals {
		steps = append(steps, buildPrepareEvalsFilesStep(workflowGate)...)
	}
	if input.APIKey() == tokenBrokerCopilotRequestOutput {
		slot = jobsteps.Slot{Before: len(steps), Steps: renderTokenBrokerRequestStep(scriptPin, "")}
	}
	if hasWorkflowEvals {
		steps = append(steps, buildEvalsDecisionSteps(scriptPin, input, workflowGate)...)
		steps = append(steps, buildParseEvalsResultsStep(scriptPin, input, workflowGate)...)
	}
	if judge {
		steps = append(steps, buildRoutingJudgeStep(scriptPin, input, evidence, judgeGate)...)
	}
	steps = append(steps, buildRedactEvalsSecretsStep(refs, evidence.secrets)...)
	steps = append(steps, buildRenderEvalsSummaryStep(refs)...)
	return append(steps, buildUploadEvalsArtifactStep(refs, evidence.prefix)...), slot
}

func evalsStepHeader(name, gate string) string {
	header := "      - name: " + name + "\n"
	if gate != "" {
		header += "        if: " + gate + "\n"
	}
	return header
}

func buildPrepareEvalsFilesStep(gate string) []string {
	return []string{
		evalsStepHeader("Prepare evals files", gate),
		"        run: |\n",
		"          mkdir -p " + evalsDir + "\n",
		"          if [ -f /tmp/gh-aw/agent_output.json ]; then cp /tmp/gh-aw/agent_output.json " + evalsDir + "/agent_output.json; fi\n",
	}
}

type DecisionsInput = agentrun.DecisionsInput

const decisionsGitHubToken = "${{ github.token }}"

func (c *compilation) buildEvalsDecisionData(data *WorkflowData) DecisionsInput {
	key := "${{ secrets.COPILOT_GITHUB_TOKEN }}"
	if tokenBrokerRequestEnabled(data) {
		key = tokenBrokerCopilotRequestOutput
	} else if data.Permissions.HasCopilotRequestsWrite() {
		key = decisionsGitHubToken
	}
	return agentrun.NewDecisions(c.resolveEvalsExecutionModel(data), data.Evals.Questions, key)
}

func buildEvalsDecisionSteps(scriptPin string, input DecisionsInput, gate string) []string {
	steps := []string{
		evalsStepHeader("Execute BinEval Decisions", gate),
		"        id: evals_decisions_execution\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", scriptPin),
		"        env:\n",
	}
	steps = appendEvalsDecisionEnvLines(steps, input, questionsEnv(input))
	return append(steps,
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('"+SetupActionDestination+"/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { executeMain } = require('"+SetupActionDestination+"/run_evals.cjs');\n",
		"            await executeMain();\n",
	)
}

func questionsEnv(input DecisionsInput) string {
	return fmt.Sprintf("          GH_AW_EVALS_QUESTIONS: '%s'\n", escapeYAMLSingleQuoted(marshalEvalsQuestions(input.Questions())))
}

func appendEvalsDecisionEnvLines(steps []string, input DecisionsInput, extra ...string) []string {
	steps = append(steps,
		"          GH_AW_DECISIONS_BASE_URL: "+input.BaseURL()+"\n",
		"          GH_AW_DECISIONS_API_KEY: "+input.APIKey()+"\n",
		"          GH_AW_DECISIONS_PROVIDER: "+input.Provider()+"\n",
	)
	return appendEvalsModelEnvLines(append(steps, extra...), input.Model())
}

func buildRoutingJudgeStep(scriptPin string, input DecisionsInput, evidence evalsEvidence, gate string) []string {
	steps := []string{
		evalsStepHeader("Ask the routing judge", gate),
		"        id: routing_judge\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", scriptPin),
		"        env:\n",
	}
	steps = appendEvalsDecisionEnvLines(steps, input)
	return append(steps,
		fmt.Sprintf("          GH_AW_ROUTING_WORKFLOW: %q\n", evidence.workflowID),
		fmt.Sprintf("          GH_AW_ROUTING_GENERATION: %q\n", evidence.generation),
		"          GH_AW_AGENT_RESULT: ${{ needs.agent.result }}\n",
		"          GH_AW_AWF_RUNTIME_INVOCATION_ID: ${{ needs.agent.outputs.awf_agent_runtime_invocation_id }}\n",
		"        with:\n",
		"          script: |\n",
		generateGitHubScriptWithRequire("routing_judge.cjs"),
	)
}

func buildParseEvalsResultsStep(scriptPin string, input DecisionsInput, gate string) []string {
	parseGate := "always()"
	if gate != "" {
		parseGate = gate + " && (always())"
	}
	steps := []string{
		evalsStepHeader("Parse BinEval results", parseGate),
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", scriptPin),
		"        env:\n",
		questionsEnv(input),
	}
	steps = appendEvalsModelEnvLines(steps, input.Model())
	steps = append(steps,
		"          GH_AW_EVALS_PHASE: parse\n",
		"          GH_AW_EVALS_EXECUTION_OUTCOME: ${{ steps.evals_decisions_execution.outcome }}\n",
		"          GITHUB_RUN_ID: ${{ github.run_id }}\n",
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('"+SetupActionDestination+"/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('"+SetupActionDestination+"/run_evals.cjs');\n",
		"            await main();\n",
	)
	return steps
}

func buildRedactEvalsSecretsStep(pins actionrefs.References, refs []string) []string {
	steps := []string{
		"      - name: Redact secrets in evals results\n",
		"        id: redact_evals_results\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", pins.Pin("actions/github-script")),
	}

	if len(refs) > 0 {
		steps = append(steps, "        env:\n")
		escaped := make([]string, 0, len(refs))
		for _, ref := range refs {
			escaped = append(escaped, escapeSingleQuoteBackslash(ref))
		}
		steps = append(steps, fmt.Sprintf("          GH_AW_SECRET_NAMES: '%s'\n", strings.Join(escaped, ",")))
		for _, ref := range refs {
			ref = escapeSingleQuoteBackslash(ref)
			steps = append(steps, fmt.Sprintf("          SECRET_%s: ${{ secrets.%s }}\n", ref, ref))
		}
	}
	return append(steps,
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('"+SetupActionDestination+"/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('"+SetupActionDestination+"/redact_evals_results.cjs');\n",
		"            await main();\n",
	)
}

func buildRenderEvalsSummaryStep(refs actionrefs.References) []string {
	return []string{
		"      - name: Render evals results to step summary\n",
		"        if: always() && steps.redact_evals_results.outcome == 'success'\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", refs.Pin("actions/github-script")),
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('" + SetupActionDestination + "/render_evals_summary.cjs');\n",
		"            await main();\n",
	}
}

func buildUploadEvalsArtifactStep(refs actionrefs.References, prefix string) []string {
	name := prefix + constants.EvalsArtifactName.String()
	steps := []string{
		"      - name: Parse evals token usage for step summary\n",
		"        id: parse_evals_token_usage\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", refs.Pin("actions/github-script")),
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { summarizeUsageMain } = require('" + SetupActionDestination + "/run_evals.cjs');\n",
		"            await summarizeUsageMain();\n",
	}
	return append(steps,
		"      - name: Upload evals results\n",
		"        if: always() && steps.redact_evals_results.outcome == 'success'\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/upload-artifact")),
		"        with:\n",
		"          name: "+name+"\n",
		"          path: |\n",
		"            "+evalsResultsPath+"\n",
		"            "+evalsStatusPath+"\n",
		"            /tmp/gh-aw/evals_token_usage.jsonl\n",
		"            "+evalsExecutionEvidencePath+"\n",
		"          if-no-files-found: ignore\n",
		"      - name: Upload evals accounting after failure\n",
		"        if: always() && steps.redact_evals_results.outcome != 'success'\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/upload-artifact")),
		"        with:\n",
		"          name: "+name+"\n",
		"          path: |\n",
		"            /tmp/gh-aw/evals_token_usage.jsonl\n",
		"            "+evalsExecutionEvidencePath+"\n",
		"          if-no-files-found: ignore\n",
	)
}

func (c *compilation) resolveEvalsExecutionModel(data *WorkflowData) string {
	if data.Evals.Model != "" {
		return data.Evals.Model
	}
	return compilerenv.ResolveDefaultEvalsModel(defaultDecisionsModel)
}

func appendEvalsModelEnvLines(steps []string, model string) []string {
	value := fmt.Sprintf("%q", model)
	if conditions.ContainsExpression(model) {
		value = model
	}
	steps = append(steps, fmt.Sprintf("          GH_AW_EVALS_MODEL: %s\n", value))
	if conditions.ContainsExpression(model) {
		steps = append(steps, fmt.Sprintf("          %s: %s\n", constants.EnvVarModelFallback, buildEvalsModelFallbackExpression()))
	}
	return steps
}

func buildEvalsModelFallbackExpression() string {
	return fmt.Sprintf("${{ vars.%s || '%s' }}", compilerenv.DefaultEvalsModel, defaultDecisionsModel)
}

func collectEvalsSecretReferences(data *WorkflowData, model string) []string {
	if !data.Evals.HasEvals() && data.Evals.Model == "" {
		return nil
	}
	return CollectSecretReferences(marshalEvalsQuestions(data.Evals.Questions) + "\n" + model)
}

func marshalEvalsQuestions(questions []evals.Question) string {
	if len(questions) == 0 {
		return "[]"
	}
	encoded, _ := json.Marshal(questions) //nolint:jsonmarshalignoredeerror // marshaling strings cannot fail
	return string(encoded)
}
