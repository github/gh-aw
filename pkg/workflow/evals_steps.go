package workflow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
)

const (
	evalsDir              = "/tmp/gh-aw/evals"
	evalsResultsPath      = "/tmp/gh-aw/" + string(constants.EvalsResultFilename)
	evalsStatusPath       = "/tmp/gh-aw/" + string(constants.EvalsStatusFilename)
	defaultDecisionsModel = "copilot/gpt-6-luna-decisions"
)

// Evals use a standalone Decisions client, not an agent engine or MCP tools.
func (c *Compiler) buildEvalsJobSteps(data *WorkflowData, input DecisionsInput) []string {
	steps := generateComponentExecutionEvidenceStep("evals", "not_started", evalsExecutionEvidencePath, "always()")
	judge := adaptiveRoutingActive(data)
	var workflowEvalsCondition ConditionNode
	if judge {
		workflowEvalsCondition = evalsAgentSucceeded()
	}
	hasWorkflowEvals := len(input.questions) > 0
	scriptPin := c.getCachedActionPin("actions/github-script", data)
	if hasWorkflowEvals {
		steps = append(steps, injectStepCondition([]string{strings.Join(buildPrepareEvalsFilesStep(), "")}, workflowEvalsCondition)...)
	}
	if input.apiKey == tokenBrokerCopilotRequestOutput {
		steps = append(steps, renderTokenBrokerRequestStep(scriptPin, "")...)
	}
	if hasWorkflowEvals {
		steps = append(steps, injectStepCondition([]string{
			strings.Join(buildEvalsDecisionSteps(scriptPin, input), ""),
			strings.Join(buildParseEvalsResultsStep(scriptPin, input), ""),
		}, workflowEvalsCondition)...)
	}
	if judge {
		judgeSteps := buildRoutingJudgeStep(scriptPin, input, data.WorkflowID, routingGenerationHash(data))
		if hasWorkflowEvals {
			if prCond := adaptiveRoutingPullRequestDownstreamCondition(data); prCond != nil {
				judgeSteps = injectStepCondition([]string{strings.Join(judgeSteps, "")}, prCond)
			}
		}
		steps = append(steps, judgeSteps...)
	}
	steps = append(steps, c.buildRedactEvalsSecretsStep(data, input.model)...)
	steps = append(steps, c.buildRenderEvalsSummaryStep(data)...)
	return append(steps, c.buildUploadEvalsArtifactStep(data)...)
}

func buildPrepareEvalsFilesStep() []string {
	return []string{
		"      - name: Prepare evals files\n",
		"        run: |\n",
		"          mkdir -p " + evalsDir + "\n",
		"          if [ -f /tmp/gh-aw/agent_output.json ]; then cp /tmp/gh-aw/agent_output.json " + evalsDir + "/agent_output.json; fi\n",
	}
}

// DecisionsInput is shared by standalone evals and the routing judge, not skip-if-decision.
type DecisionsInput struct {
	model     string
	questions []evals.Question
	provider  string
	baseURL   string
	apiKey    string
}

const decisionsGitHubToken = "${{ github.token }}"

func (c *Compiler) buildEvalsDecisionData(data *WorkflowData) DecisionsInput {
	input := DecisionsInput{
		model:     c.resolveEvalsExecutionModel(data),
		questions: data.Slices.Evals.Questions,
		provider:  "github-copilot",
		baseURL:   "https://api.githubcopilot.com/v1",
		apiKey:    "${{ secrets.COPILOT_GITHUB_TOKEN }}",
	}
	switch {
	case strings.HasPrefix(input.model, "openai/"), strings.HasPrefix(input.model, "codex/"):
		input.provider = "openai"
		input.baseURL = "https://api.openai.com/v1"
		input.apiKey = "${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}"
	case tokenBrokerRequestEnabled(data):
		input.apiKey = tokenBrokerCopilotRequestOutput
	case c.cachedPermissions(data).HasCopilotRequestsWrite():
		input.apiKey = decisionsGitHubToken
	}
	return input
}

func buildEvalsDecisionSteps(scriptPin string, input DecisionsInput) []string {
	steps := []string{
		"      - name: Execute BinEval Decisions\n",
		"        id: evals_decisions_execution\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", scriptPin),
		"        env:\n",
	}
	steps = appendEvalsDecisionEnvLines(steps, input, input.questionsEnv())
	return append(steps,
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('"+SetupActionDestination+"/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { executeMain } = require('"+SetupActionDestination+"/run_evals.cjs');\n",
		"            await executeMain();\n",
	)
}

func (input DecisionsInput) questionsEnv() string {
	return fmt.Sprintf("          GH_AW_EVALS_QUESTIONS: '%s'\n", escapeYAMLSingleQuoted(marshalEvalsQuestions(input.questions)))
}

func appendEvalsDecisionEnvLines(steps []string, input DecisionsInput, extra ...string) []string {
	steps = append(steps,
		"          GH_AW_DECISIONS_BASE_URL: "+input.baseURL+"\n",
		"          GH_AW_DECISIONS_API_KEY: "+input.apiKey+"\n",
		"          GH_AW_DECISIONS_PROVIDER: "+input.provider+"\n",
	)
	return appendEvalsModelEnvLines(append(steps, extra...), input.model)
}

func buildRoutingJudgeStep(scriptPin string, input DecisionsInput, workflowID, generation string) []string {
	steps := []string{
		"      - name: Ask the routing judge\n",
		"        id: routing_judge\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", scriptPin),
		"        env:\n",
	}
	steps = appendEvalsDecisionEnvLines(steps, input)
	return append(steps,
		fmt.Sprintf("          GH_AW_ROUTING_WORKFLOW: %q\n", workflowID),
		fmt.Sprintf("          GH_AW_ROUTING_GENERATION: %q\n", generation),
		"          GH_AW_AGENT_RESULT: ${{ needs.agent.result }}\n",
		"          GH_AW_AWF_RUNTIME_INVOCATION_ID: ${{ needs.agent.outputs.awf_agent_runtime_invocation_id }}\n",
		"        with:\n",
		"          script: |\n",
		generateGitHubScriptWithRequire("routing_judge.cjs"),
	)
}

func buildParseEvalsResultsStep(scriptPin string, input DecisionsInput) []string {
	steps := []string{
		"      - name: Parse BinEval results\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", scriptPin),
		"        env:\n",
		input.questionsEnv(),
	}
	steps = appendEvalsModelEnvLines(steps, input.model)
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

func (c *Compiler) buildRedactEvalsSecretsStep(data *WorkflowData, model string) []string {
	steps := []string{
		"      - name: Redact secrets in evals results\n",
		"        id: redact_evals_results\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
	}
	refs := collectEvalsSecretReferences(data, model)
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

func (c *Compiler) buildRenderEvalsSummaryStep(data *WorkflowData) []string {
	return []string{
		"      - name: Render evals results to step summary\n",
		"        if: always() && steps.redact_evals_results.outcome == 'success'\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            const { main } = require('" + SetupActionDestination + "/render_evals_summary.cjs');\n",
		"            await main();\n",
	}
}

func (c *Compiler) buildUploadEvalsArtifactStep(data *WorkflowData) []string {
	name := artifactPrefixExprForDownstreamJob(data) + constants.EvalsArtifactName.String()
	steps := []string{
		"      - name: Parse evals token usage for step summary\n",
		"        id: parse_evals_token_usage\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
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
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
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
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
		"        with:\n",
		"          name: "+name+"\n",
		"          path: |\n",
		"            /tmp/gh-aw/evals_token_usage.jsonl\n",
		"            "+evalsExecutionEvidencePath+"\n",
		"          if-no-files-found: ignore\n",
	)
}

func (c *Compiler) resolveEvalsExecutionModel(data *WorkflowData) string {
	if data.Slices.Evals.Model != "" {
		return data.Slices.Evals.Model
	}
	return compilerenv.ResolveDefaultEvalsModel(defaultDecisionsModel)
}

func appendEvalsModelEnvLines(steps []string, model string) []string {
	value := fmt.Sprintf("%q", model)
	if containsExpression(model) {
		value = model
	}
	steps = append(steps, fmt.Sprintf("          GH_AW_EVALS_MODEL: %s\n", value))
	if containsExpression(model) {
		steps = append(steps, fmt.Sprintf("          %s: %s\n", constants.EnvVarModelFallback, buildEvalsModelFallbackExpression()))
	}
	return steps
}

func buildEvalsModelFallbackExpression() string {
	return fmt.Sprintf("${{ vars.%s || '%s' }}", compilerenv.DefaultEvalsModel, defaultDecisionsModel)
}

func collectEvalsSecretReferences(data *WorkflowData, model string) []string {
	if !data.Slices.Evals.HasEvals() && data.Slices.Evals.Model == "" {
		return nil
	}
	return CollectSecretReferences(marshalEvalsQuestions(data.Slices.Evals.Questions) + "\n" + model)
}

func marshalEvalsQuestions(questions []evals.Question) string {
	if len(questions) == 0 {
		return "[]"
	}
	encoded, _ := json.Marshal(questions) //nolint:jsonmarshalignoredeerror // marshaling strings cannot fail
	return string(encoded)
}
