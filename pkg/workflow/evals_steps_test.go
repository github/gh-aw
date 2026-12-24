//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func evalsTestData() *WorkflowData {
	return &WorkflowData{
		Evals: evals.Config{Questions: []evals.Question{
			{ID: "builds", Question: "Does it build?"},
			{ID: "tests", Question: "Did tests pass?"},
		}},
	}
}

func TestStandaloneInputsExcludeAgentCapabilities(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := evalsTestData()
	graders, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
		"custom-count": map[string]any{"script": "return 1"},
	}})
	require.NoError(t, err)
	data.Graders = *graders
	wantGrader, err := compiler.newGraderJobInput(data)
	require.NoError(t, err)
	require.NotNil(t, wantGrader)
	wantDecisions := compiler.buildEvalsDecisionData(data)

	data.Engine = &EngineConfig{
		ID: "claude", HarnessScript: "custom.cjs", HarnessMaxRetries: "7",
		Env: map[string]string{"AGENT_AUTH": "${{ secrets.AGENT_AUTH }}"},
	}
	data.Tools = &Tools{GitHub: &GitHubToolConfig{GitHubToken: "${{ secrets.WORKFLOW_AUTH }}"}}
	data.Tools.ResolvedMCPServers = map[string]*MCPServerConfig{"private-server": {Command: "custom-mcp"}}
	data.Network.Allowed = []string{"agent.example.com"}
	data.Sandbox.Agent = &AgentSandboxConfig{Mounts: []string{"/agent:/agent:ro"}}
	data.Budgets.MaxTurns = "12"
	data.SkipIfDecision.Questions = []string{"Skip the agent?"}
	data.Observability.Endpoints = []observability.ResolvedEndpoint{{URL: "https://telemetry.example.com"}}
	data.Observability.WorkloadIdentity = &observability.WorkloadIdentity{Provider: "azure", Audience: "agent-only"}
	data.Environment = "production"
	data.Permissions = tokenperms.NewIssuesWrite()

	run := NewMainEngineRun(data)
	visibleTools := run.EngineVisibleTools()
	assert.Contains(t, visibleTools, "github")
	assert.NotContains(t, visibleTools, "private-server")
	assert.Equal(t, "7", run.EngineConfig().HarnessMaxRetries)
	assert.Contains(t, run.Network().Allowed, "agent.example.com")
	assert.Contains(t, run.Sandbox().Agent.Mounts, "/agent:/agent:ro")
	assert.Equal(t, "12", run.Budgets().MaxTurns)
	assert.Contains(t, run.EngineConfig().Env, "AGENT_AUTH")
	assert.Equal(t, []string{"Skip the agent?"}, run.SkipQuestions())
	assert.Equal(t, wantDecisions, compiler.buildEvalsDecisionData(data))
	gotGrader, err := compiler.newGraderJobInput(data)
	require.NoError(t, err)
	assert.Equal(t, wantGrader, gotGrader)
}

func evalsDecisionSteps(c *jobBuilder, data *WorkflowData) []string {
	return buildEvalsDecisionSteps(c.getCachedActionPin("actions/github-script"), c.buildEvalsDecisionData(data), "")
}

func TestEvalsDecisionsIndependentOfAgentEngine(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex", "pi", "custom"} {
		t.Run(engine, func(t *testing.T) {
			data := evalsTestData()
			data.Model = "unrelated-agent-model"
			data.Engine = &EngineConfig{ID: engine, Command: "custom-command", HarnessScript: "custom.cjs", Agent: "custom-agent"}
			compiler := newJobBuilderCompiler()
			steps := strings.Join(compiler.buildEvalsJobSteps(data, compiler.buildEvalsDecisionData(data)), "")
			assert.Contains(t, steps, "name: Execute BinEval Decisions")
			assert.Contains(t, steps, "id: evals_decisions_execution")
			assert.Contains(t, steps, `GH_AW_EVALS_MODEL: "copilot/gpt-6-luna-decisions"`)
			assert.Contains(t, steps, "GH_AW_DECISIONS_BASE_URL: https://api.githubcopilot.com/v1\n")
			assert.Contains(t, steps, "GH_AW_DECISIONS_API_KEY: ${{ secrets.COPILOT_GITHUB_TOKEN }}")
			assert.Contains(t, steps, "await executeMain();")
			for _, excluded := range []string{"copilot_harness", "claude_harness", "codex_harness", "custom-command", "custom-agent", "custom.cjs", "unrelated-agent-model", "Install GitHub Copilot", "Install Claude", "Install Codex", "Install AWF", "Setup Node.js", "Download container images", "firewall", "api-proxy", "--env-all", "GH_AW_MAX_AI_CREDITS"} {
				assert.NotContains(t, steps, excluded)
			}
			assert.Equal(t, "custom-command", data.Engine.Command)
		})
	}
}

func TestEvalsDecisionsQuestionsAreYAMLData(t *testing.T) {
	data := evalsTestData()
	data.Evals.Questions = []evals.Question{{ID: `id'"\\;$(touch /tmp/pwned)`, Question: "line one\nline two; `echo unsafe`"}}
	var steps []struct {
		Env map[string]string `yaml:"env"`
	}
	compiler := newJobBuilderCompiler()
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(evalsDecisionSteps(compiler, data), "")), &steps))
	require.Len(t, steps, 1)
	var decoded []struct{ ID, Question string }
	require.NoError(t, json.Unmarshal([]byte(steps[0].Env["GH_AW_EVALS_QUESTIONS"]), &decoded))
	require.Len(t, decoded, 1)
	assert.Equal(t, data.Evals.Questions[0].ID, decoded[0].ID)
	assert.Equal(t, data.Evals.Questions[0].Question, decoded[0].Question)
}

func TestEvalsDecisionsModelAndProvider(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := evalsTestData()
	data.Model = "claude-sonnet-4.6"
	assert.Equal(t, "copilot/gpt-6-luna-decisions", compiler.resolveEvalsExecutionModel(data))
	t.Setenv(compilerenv.DefaultEvalsModel, "copilot/decision-model")
	assert.Equal(t, "copilot/decision-model", compiler.resolveEvalsExecutionModel(data))
	data.Evals.Model = "openai/gpt-6-luna"
	steps := strings.Join(evalsDecisionSteps(compiler, data), "")
	assert.Contains(t, steps, "GH_AW_DECISIONS_BASE_URL: https://api.openai.com/v1")
	assert.Contains(t, steps, "GH_AW_DECISIONS_PROVIDER: openai")
	assert.Contains(t, steps, `GH_AW_EVALS_MODEL: "openai/gpt-6-luna"`)
	assert.Contains(t, steps, "GH_AW_DECISIONS_API_KEY: ${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}")
	assert.NotContains(t, steps, "COPILOT_GITHUB_TOKEN")
}

func TestEvalsDecisionsIndependentOfSandboxTopology(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := evalsTestData()
	expected := strings.Join(evalsDecisionSteps(compiler, data), "")
	data.Runner = runner.Config{Topology: runner.TopologyArcDind}
	data.Runtimes.Merged = map[string]runtimes.Entry{"node": {Version: "24.21.0"}}
	assert.Equal(t, expected, strings.Join(evalsDecisionSteps(compiler, data), ""))
}

func TestEvalsDecisionsRoutingJudgeSharesConfiguration(t *testing.T) {
	for _, model := range []string{"copilot/gpt-6-luna-decisions", "openai/gpt-6-luna", "${{ inputs.model }}"} {
		t.Run(model, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			data := evalsTestData()
			data.Evals.Model = model
			before := strings.Join(compiler.buildEvalsJobSteps(data, compiler.buildEvalsDecisionData(data)), "")
			assert.NotContains(t, before, "Ask the routing judge")
			assert.NotContains(t, before, "needs.agent.result")
			assert.Contains(t, before, "name: Parse BinEval results\n        if: always()\n")

			data.ModelPolicy.AdaptiveSetting.Enabled = true
			data.Document.FrontmatterHash, data.Document.RoutingFrontmatterHash, data.Document.BodyHash = strings.Repeat("a", 64), strings.Repeat("c", 64), strings.Repeat("b", 64)
			var steps []struct {
				Name string            `yaml:"name"`
				If   string            `yaml:"if"`
				Env  map[string]string `yaml:"env"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(strings.Join(compiler.buildEvalsJobSteps(data, compiler.buildEvalsDecisionData(data)), "")), &steps))
			got := make(map[string]int)
			for index, step := range steps {
				got[step.Name] = index
			}
			execute := steps[got["Execute BinEval Decisions"]]
			parse := steps[got["Parse BinEval results"]]
			judge := steps[got["Ask the routing judge"]]
			assert.Equal(t, "needs.agent.result == 'success'", execute.If)
			assert.Equal(t, "needs.agent.result == 'success' && (always())", parse.If)
			assert.Empty(t, judge.If)
			assert.Equal(t, "always()", steps[got["Initialize evals execution evidence"]].If)
			assert.Equal(t, execute.If, steps[got["Prepare evals files"]].If)
			assert.Greater(t, got["Ask the routing judge"], got["Parse BinEval results"])
			assert.Greater(t, got["Redact secrets in evals results"], got["Ask the routing judge"])
			for _, name := range []string{"GH_AW_EVALS_MODEL", "GH_AW_MODEL_FALLBACK", "GH_AW_DECISIONS_PROVIDER", "GH_AW_DECISIONS_BASE_URL", "GH_AW_DECISIONS_API_KEY"} {
				assert.Equal(t, execute.Env[name], judge.Env[name], name)
			}
			assert.NotContains(t, judge.Env, "GH_AW_EVALS_QUESTIONS")
			assert.Equal(t, data.Document.RoutingFrontmatterHash+":"+data.Document.BodyHash, judge.Env["GH_AW_ROUTING_GENERATION"])
		})
	}
}

func TestEvalsDecisionsFailureAndPublicationContract(t *testing.T) {
	data := evalsTestData()
	data.Evals.Model = "${{ inputs.model }}"
	compiler := newJobBuilderCompiler()
	steps := strings.Join(compiler.buildEvalsJobSteps(data, compiler.buildEvalsDecisionData(data)), "")
	assert.Contains(t, steps, "GH_AW_EVALS_MODEL: ${{ inputs.model }}")
	assert.Contains(t, steps, "GH_AW_MODEL_FALLBACK: ${{ vars.GH_AW_DEFAULT_EVALS_MODEL || 'copilot/gpt-6-luna-decisions' }}")
	assert.Contains(t, steps, "GH_AW_EVALS_EXECUTION_OUTCOME: ${{ steps.evals_decisions_execution.outcome }}")
	assert.NotContains(t, steps, "steps.evals_decisions_execution.conclusion")
	require.Greater(t, strings.Index(steps, "id: evals_decisions_execution"), strings.Index(steps, "name: Initialize evals execution evidence"))
	redact := strings.Index(steps, "name: Redact secrets")
	render := strings.Index(steps, "name: Render evals results")
	upload := strings.Index(steps, "name: Upload evals results")
	require.Greater(t, render, redact)
	require.Greater(t, upload, render)
	assert.Equal(t, 2, strings.Count(steps, "if: always() && steps.redact_evals_results.outcome == 'success'"))
	for _, expected := range []string{evalsExecutionEvidencePath, evalsResultsPath, evalsStatusPath, "/tmp/gh-aw/evals_token_usage.jsonl", "name: Upload evals accounting after failure"} {
		assert.Contains(t, steps, expected)
	}
}

func TestEvalsDecisionsSecretRedaction(t *testing.T) {
	data := evalsTestData()
	data.Evals.Model = "${{ secrets.EVAL_MODEL }}"
	data.Evals.Questions[0].Question = "Does it use ${{ secrets.EVAL_PROMPT }}?"
	redaction := strings.Join(buildRedactEvalsSecretsStep(newJobBuilderCompiler().references().generated, collectEvalsSecretReferences(data, data.Evals.Model)), "")
	assert.Contains(t, redaction, "SECRET_EVAL_MODEL: ${{ secrets.EVAL_MODEL }}")
	assert.Contains(t, redaction, "SECRET_EVAL_PROMPT: ${{ secrets.EVAL_PROMPT }}")
}

func TestEvalsDecisionsPermissions(t *testing.T) {
	data := evalsTestData()
	data.Permissions = tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionCopilotRequests: PermissionWrite})
	compiler := newJobBuilderCompiler()
	decisionsData := compiler.buildEvalsDecisionData(data)
	permissions := buildEvalsJobPermissions(decisionsData)
	assert.Contains(t, permissions.RenderToYAML(), "copilot-requests: write")
	assert.Contains(t, strings.Join(evalsDecisionSteps(compiler, data), ""), "GH_AW_DECISIONS_API_KEY: ${{ github.token }}")
	data.Evals.Model = "openai/gpt-6-luna"
	permissions = buildEvalsJobPermissions(compiler.buildEvalsDecisionData(data))
	assert.NotContains(t, permissions.RenderToYAML(), "copilot-requests")
	assert.Contains(t, permissions.RenderToYAML(), "contents: read")
	assert.NotContains(t, permissions.RenderToYAML(), "id-token")
}

func compileClaudeEvalsWorkflow(t *testing.T, engineYAML string) (string, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "claude-evals.md")
	source := "---\non: workflow_dispatch\npermissions:\n  contents: read\n" + engineYAML +
		"safe-outputs:\n  add-comment:\nevals:\n  - id: docs\n    question: Were the docs reviewed?\n---\nReview documentation.\n"
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	require.NoError(t, NewCompiler().CompileWorkflow(file))
	content, err := os.ReadFile(strings.TrimSuffix(file, ".md") + ".lock.yml")
	require.NoError(t, err)
	return extractJobSection(string(content), "agent"), extractJobSection(string(content), "evals")
}

func TestEvalsDecisionsCompiledJob(t *testing.T) {
	agent, evals := compileClaudeEvalsWorkflow(t, "engine:\n  id: claude\n")
	assert.Contains(t, agent, "claude_harness.cjs")
	assert.Contains(t, evals, "Execute BinEval Decisions")
	assert.Contains(t, evals, "run_evals.cjs")
	assert.Contains(t, evals, `GH_AW_EVALS_MODEL: "copilot/gpt-6-luna-decisions"`)
	for _, excluded := range []string{"claude_harness.cjs", "copilot_harness.cjs", "Install AWF", "Parse MCP Gateway logs", "firewall", "api-proxy"} {
		assert.NotContains(t, evals, excluded)
	}
	assert.Contains(t, evals, "id: parse_evals_token_usage")
	assert.Contains(t, evals, "${{ steps.parse_evals_token_usage.outputs.aic }}")
	assert.Contains(t, evals, "summarizeUsageMain")
}

func TestDailyAICEvalsAccountingTransport(t *testing.T) {
	steps := strings.Join(buildUploadEvalsArtifactStep(newJobBuilderCompiler().references().generated, ""), "")
	for _, expected := range []string{
		"name: Parse evals token usage", "if: always()", "/tmp/gh-aw/evals_token_usage.jsonl",
		evalsExecutionEvidencePath, evalsResultsPath, evalsStatusPath,
		"if: always() && steps.redact_evals_results.outcome == 'success'",
		"name: Upload evals accounting after failure", "if: always() && steps.redact_evals_results.outcome != 'success'",
	} {
		assert.Contains(t, steps, expected)
	}
	usage := strings.Join(buildUsageArtifactUploadSteps("", true, "", false, func(action string) string { return action }), "")
	for _, expected := range []string{"/tmp/gh-aw/usage/evals/token_usage.jsonl", "/tmp/gh-aw/usage/evals/execution.json", "/tmp/gh-aw/usage/evals/evals_status.json"} {
		assert.Contains(t, usage, expected)
	}
	script, err := os.ReadFile("../../actions/setup/sh/collect_usage_artifact_files.sh")
	require.NoError(t, err)
	assert.Contains(t, string(script), "safe_copy /tmp/gh-aw/evals/evals_token_usage.jsonl /tmp/gh-aw/usage/evals/token_usage.jsonl")
	assert.Contains(t, string(script), "safe_copy /tmp/gh-aw/evals/execution.json /tmp/gh-aw/usage/evals/execution.json")
	assert.Contains(t, string(script), "safe_copy /tmp/gh-aw/evals/evals_status.json /tmp/gh-aw/usage/evals/evals_status.json")
}

func (c *compilation) buildEvalsJobSteps(data *WorkflowData, input DecisionsInput) []string {
	lines, slot := buildEvalsJobSteps(c.references().generated, c.evalsEvidence(data, input), input)
	initEvidence := executionEvidenceStep("evals", evalsExecutionEvidencePath)
	initEvidence.If = actions.Context("always()")
	lines = append([]string{renderedSharedStep(initEvidence)}, lines...)
	slot.Before++
	return append(lines[:slot.Before:slot.Before], append(standaloneCheckoutMints(slot.Steps), lines[slot.Before:]...)...)
}
