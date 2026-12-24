package workflow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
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
	e := evalsEvidence{prefix: artifactPrefixExprForDownstreamJob(data.Triggers.YAML), secrets: collectEvalsSecretReferences(data.Evals, input.Model()), judge: c.adaptiveRoutingActive(data)}
	if e.judge {
		e.pr = adaptiveRoutingPullRequestDownstreamCondition(data)
		e.workflowID, e.generation = data.WorkflowID, routingGenerationHash(data)
	}
	return e
}

func buildEvalsJobSteps(refs actionrefs.References, evidence evalsEvidence, input DecisionsInput) []actions.Step {
	var steps []actions.Step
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
		steps = append(steps, buildPrepareEvalsFilesStep(workflowGate))
	}
	if input.APIKey() == tokenBrokerCopilotRequestOutput {
		steps = append(steps, renderTokenBrokerRequestStep(scriptPin, "")...)
	}
	if hasWorkflowEvals {
		execute := evalsScript(scriptPin, "Execute BinEval Decisions", "run_evals.cjs", "executeMain", workflowGate)
		execute.ID = "evals_decisions_execution"
		questions := actions.Literal(marshalEvalsQuestions(input.Questions()))
		setDecisionEnv(&execute, input)
		execute.SetEnv("GH_AW_EVALS_QUESTIONS", questions)
		setEvalsModel(&execute, input.Model())
		parseGate := "always()"
		if workflowGate != "" {
			parseGate = workflowGate + " && (always())"
		}
		parse := evalsScript(scriptPin, "Parse BinEval results", "run_evals.cjs", "main", parseGate)
		parse.SetEnv("GH_AW_EVALS_QUESTIONS", questions)
		setEvalsModel(&parse, input.Model())
		parse.SetEnv("GH_AW_EVALS_PHASE", actions.Literal("parse"))
		parse.SetEnv("GH_AW_EVALS_EXECUTION_OUTCOME", actions.Literal("${{ steps.evals_decisions_execution.outcome }}"))
		parse.SetEnv("GITHUB_RUN_ID", actions.Literal("${{ github.run_id }}"))
		steps = append(steps, execute, parse)
	}
	if judge {
		step := evalsScript(scriptPin, "Ask the routing judge", "routing_judge.cjs", "main", judgeGate)
		step.ID = "routing_judge"
		setDecisionEnv(&step, input)
		setEvalsModel(&step, input.Model())
		step.SetEnv("GH_AW_ROUTING_WORKFLOW", actions.Literal(evidence.workflowID))
		step.SetEnv("GH_AW_ROUTING_GENERATION", actions.Literal(evidence.generation))
		step.SetEnv("GH_AW_AGENT_RESULT", actions.Literal("${{ needs.agent.result }}"))
		step.SetEnv("GH_AW_AWF_RUNTIME_INVOCATION_ID", actions.Literal("${{ needs.agent.outputs.awf_agent_runtime_invocation_id }}"))
		steps = append(steps, step)
	}
	summary := evalsScript(scriptPin, "Render evals results to step summary", "render_evals_summary.cjs", "main", evalsRedacted)
	steps = append(steps, buildRedactEvalsSecretsStep(refs, evidence.secrets), summary)
	return append(steps, buildUploadEvalsArtifactStep(refs, evidence.prefix)...)
}

const evalsRedacted = "always() && steps.redact_evals_results.outcome == 'success'"

func evalsScript(pin, name, file, entry, gate string) actions.ActionStep {
	step := runnerTempScriptStep(pin, workflowyaml.GitHubScriptSetupBody(false)+"const { "+entry+" } = require('"+SetupActionDestination+"/"+file+"');\nawait "+entry+"();\n")
	step.Name = name
	step.ContinueOnError = actions.Boolean(true)
	if gate != "" {
		step.If = actions.Context(gate)
	}
	return step
}

func buildPrepareEvalsFilesStep(gate string) actions.Step {
	step := actions.RunStep{Run: "mkdir -p " + evalsDir + "\nif [ -f /tmp/gh-aw/agent_output.json ]; then cp /tmp/gh-aw/agent_output.json " + evalsDir + "/agent_output.json; fi\n"}
	step.Name = "Prepare evals files"
	if gate != "" {
		step.If = actions.Context(gate)
	}
	return step
}

type DecisionsInput = agentrun.DecisionsInput

const decisionsGitHubToken = "${{ github.token }}"

func (c *compilation) buildEvalsDecisionData(data *WorkflowData) DecisionsInput {
	key := "${{ secrets.COPILOT_GITHUB_TOKEN }}"
	if tokenBrokerRequestEnabled(workflowEngineSettings(data)) {
		key = tokenBrokerCopilotRequestOutput
	} else if data.Permissions.HasCopilotRequestsWrite() {
		key = decisionsGitHubToken
	}
	return agentrun.NewDecisions(resolveEvalsExecutionModel(data.Evals.Model), data.Evals.Questions, key)
}

func setDecisionEnv(step *actions.ActionStep, input DecisionsInput) {
	step.SetEnv("GH_AW_DECISIONS_BASE_URL", actions.Literal(input.BaseURL()))
	step.SetEnv("GH_AW_DECISIONS_API_KEY", actions.Literal(input.APIKey()))
	step.SetEnv("GH_AW_DECISIONS_PROVIDER", actions.Literal(input.Provider()))
}

func setEvalsModel(step *actions.ActionStep, model string) {
	step.SetEnv("GH_AW_EVALS_MODEL", actions.Literal(model))
	if conditions.ContainsExpression(model) {
		step.SetEnv(string(constants.EnvVarModelFallback), actions.Literal(buildEvalsModelFallbackExpression()))
	}
}

func buildRedactEvalsSecretsStep(pins actionrefs.References, refs []string) actions.Step {
	step := activationScript(pins.Pin("actions/github-script"), "Redact secrets in evals results", "redact_evals_results", "redact_evals_results.cjs", "")
	step.If = actions.Context("always()")
	if len(refs) > 0 {
		step.SetEnv("GH_AW_SECRET_NAMES", actions.Literal(strings.Join(refs, ",")))
	}
	for _, ref := range refs {
		step.SetEnv("SECRET_"+ref, actions.Literal("${{ secrets."+ref+" }}"))
	}
	return step
}

func buildUploadEvalsArtifactStep(refs actionrefs.References, prefix string) []actions.Step {
	usage := evalsScript(refs.Pin("actions/github-script"), "Parse evals token usage for step summary", "run_evals.cjs", "summarizeUsageMain", "always()")
	usage.ID = "parse_evals_token_usage"
	accounting := "/tmp/gh-aw/evals_token_usage.jsonl\n" + evalsExecutionEvidencePath + "\n"
	upload := func(name, gate, paths string) actions.Step {
		step := actions.ActionStep{Uses: refs.StrictPin("actions/upload-artifact")}
		step.Name, step.If = name, actions.Context(gate)
		step.SetWith("name", actions.Literal(prefix+constants.EvalsArtifactName.String()))
		step.SetWith("path", actions.Literal(paths))
		step.SetWith("if-no-files-found", actions.Literal("ignore"))
		return step
	}
	return []actions.Step{usage, upload("Upload evals results", evalsRedacted, evalsResultsPath+"\n"+evalsStatusPath+"\n"+accounting),
		upload("Upload evals accounting after failure", "always() && steps.redact_evals_results.outcome != 'success'", accounting)}
}

func resolveEvalsExecutionModel(model string) string {
	if model != "" {
		return model
	}
	return compilerenv.ResolveDefaultEvalsModel(defaultDecisionsModel)
}

func buildEvalsModelFallbackExpression() string {
	return fmt.Sprintf("${{ vars.%s || '%s' }}", compilerenv.DefaultEvalsModel, defaultDecisionsModel)
}

func collectEvalsSecretReferences(cfg evals.Config, model string) []string {
	if !cfg.HasEvals() && cfg.Model == "" {
		return nil
	}
	return CollectSecretReferences(marshalEvalsQuestions(cfg.Questions) + "\n" + model)
}

func marshalEvalsQuestions(questions []evals.Question) string {
	if len(questions) == 0 {
		return "[]"
	}
	encoded, _ := json.Marshal(questions) //nolint:jsonmarshalignoredeerror // marshaling strings cannot fail
	return string(encoded)
}
