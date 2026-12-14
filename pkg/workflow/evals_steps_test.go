//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func evalsTestData() *WorkflowData {
	return &WorkflowData{Slices: FeatureSlices{Evals: evals.Config{Questions: []evals.Question{
		{ID: "builds", Question: "Does it build?"},
		{ID: "tests", Question: "Did tests pass?"},
	}}}}
}

func TestStandaloneInputsExcludeAgentCapabilities(t *testing.T) {
	compiler := NewCompiler()
	data := evalsTestData()
	graders, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
		"custom-count": map[string]any{"script": "return 1"},
	}})
	require.NoError(t, err)
	data.Slices.Graders = *graders
	wantGrader, err := compiler.newGraderJobInput(data)
	require.NoError(t, err)
	require.NotNil(t, wantGrader)
	wantDecisions := compiler.buildEvalsDecisionData(data)

	data.EngineConfig = &EngineConfig{
		ID: "claude", HarnessScript: "custom.cjs", HarnessMaxRetries: "7",
		Env: map[string]string{"AGENT_AUTH": "${{ secrets.AGENT_AUTH }}"},
	}
	data.ParsedTools = &Tools{GitHub: &GitHubToolConfig{GitHubToken: "${{ secrets.WORKFLOW_AUTH }}"}}
	data.Tools = map[string]any{"github": map[string]any{}}
	data.ResolvedMCPServers = map[string]any{"private-server": map[string]any{"command": "custom-mcp"}}
	data.Slices.Network.Allowed = []string{"agent.example.com"}
	data.Slices.Sandbox.Agent = &AgentSandboxConfig{Mounts: []string{"/agent:/agent:ro"}}
	data.Slices.Budgets.MaxTurns = "12"
	data.Slices.SkipIfDecision.Questions = []string{"Skip the agent?"}
	data.Slices.Observability.Endpoints = []observability.ResolvedEndpoint{{URL: "https://telemetry.example.com"}}
	data.Slices.Observability.WorkloadIdentity = &observability.WorkloadIdentity{Provider: "azure", Audience: "agent-only"}
	data.Environment = "production"
	data.Permissions = NewPermissionsIssuesWrite()

	run := NewMainEngineRun(data)
	assert.Contains(t, run.Tools, "github")
	assert.NotContains(t, run.Tools, "private-server")
	assert.Equal(t, "7", run.EngineConfig.HarnessMaxRetries)
	assert.Contains(t, run.Slices.Network.Allowed, "agent.example.com")
	assert.Contains(t, run.Slices.Sandbox.Agent.Mounts, "/agent:/agent:ro")
	assert.Equal(t, "12", run.Slices.Budgets.MaxTurns)
	assert.Contains(t, run.EngineConfig.Env, "AGENT_AUTH")
	assert.Equal(t, []string{"Skip the agent?"}, run.SkipQuestions)
	assert.Equal(t, wantDecisions, compiler.buildEvalsDecisionData(data))
	gotGrader, err := compiler.newGraderJobInput(data)
	require.NoError(t, err)
	assert.Equal(t, wantGrader, gotGrader)
}

func evalsDecisionSteps(c *Compiler, data *WorkflowData) []string {
	return buildEvalsDecisionSteps(c.getCachedActionPin("actions/github-script", data), c.buildEvalsDecisionData(data))
}

func TestEvalsDecisionsIndependentOfAgentEngine(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex", "pi", "custom"} {
		t.Run(engine, func(t *testing.T) {
			data := evalsTestData()
			ResolveEngineID(data) = engine
			data.Model = "unrelated-agent-model"
			data.EngineConfig = &EngineConfig{ID: engine, Command: "custom-command", HarnessScript: "custom.cjs", Agent: "custom-agent"}
			compiler := NewCompiler()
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
			assert.Equal(t, "custom-command", data.EngineConfig.Command)
		})
	}
}

func TestEvalsDecisionsQuestionsAreYAMLData(t *testing.T) {
	data := evalsTestData()
	data.Slices.Evals.Questions = []evals.Question{{ID: `id'"\\;$(touch /tmp/pwned)`, Question: "line one\nline two; `echo unsafe`"}}
	var steps []struct {
		Env map[string]string `yaml:"env"`
	}
	compiler := NewCompiler()
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(evalsDecisionSteps(compiler, data), "")), &steps))
	require.Len(t, steps, 1)
	var decoded []struct{ ID, Question string }
	require.NoError(t, json.Unmarshal([]byte(steps[0].Env["GH_AW_EVALS_QUESTIONS"]), &decoded))
	require.Len(t, decoded, 1)
	assert.Equal(t, data.Slices.Evals.Questions[0].ID, decoded[0].ID)
	assert.Equal(t, data.Slices.Evals.Questions[0].Question, decoded[0].Question)
}

func TestEvalsDecisionsModelAndProvider(t *testing.T) {
	compiler := NewCompiler()
	data := evalsTestData()
	data.Model = "claude-sonnet-4.6"
	assert.Equal(t, "copilot/gpt-6-luna-decisions", compiler.resolveEvalsExecutionModel(data))
	t.Setenv(compilerenv.DefaultEvalsModel, "copilot/decision-model")
	assert.Equal(t, "copilot/decision-model", compiler.resolveEvalsExecutionModel(data))
	data.Slices.Evals.Model = "openai/gpt-6-luna"
	steps := strings.Join(evalsDecisionSteps(compiler, data), "")
	assert.Contains(t, steps, "GH_AW_DECISIONS_BASE_URL: https://api.openai.com/v1")
	assert.Contains(t, steps, "GH_AW_DECISIONS_PROVIDER: openai")
	assert.Contains(t, steps, `GH_AW_EVALS_MODEL: "openai/gpt-6-luna"`)
	assert.Contains(t, steps, "GH_AW_DECISIONS_API_KEY: ${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}")
	assert.NotContains(t, steps, "COPILOT_GITHUB_TOKEN")
}

func TestEvalsDecisionsIndependentOfSandboxTopology(t *testing.T) {
	compiler := NewCompiler()
	data := evalsTestData()
	expected := strings.Join(evalsDecisionSteps(compiler, data), "")
	data.Slices.Runner = runner.Config{Topology: runner.TopologyArcDind}
	data.Slices.Runtimes.Merged = map[string]runtimes.Entry{"node": {Version: "24.21.0"}}
	assert.Equal(t, expected, strings.Join(evalsDecisionSteps(compiler, data), ""))
}

func TestEvalsDecisionsRoutingJudgeSharesConfiguration(t *testing.T) {
	for _, model := range []string{"copilot/gpt-6-luna-decisions", "openai/gpt-6-luna", "${{ inputs.model }}"} {
		t.Run(model, func(t *testing.T) {
			compiler := NewCompiler()
			data := evalsTestData()
			data.Slices.Evals.Model = model
			before := strings.Join(compiler.buildEvalsJobSteps(data, compiler.buildEvalsDecisionData(data)), "")
			assert.NotContains(t, before, "Ask the routing judge")
			assert.NotContains(t, before, "needs.agent.result")

			data.Slices.ModelPolicy.AdaptiveRouting = true
			data.FrontmatterHash, data.RoutingFrontmatterHash, data.BodyHash = strings.Repeat("a", 64), strings.Repeat("c", 64), strings.Repeat("b", 64)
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
			assert.Contains(t, parse.If, "needs.agent.result == 'success'")
			assert.Contains(t, parse.If, "always()")
			assert.Empty(t, judge.If)
			assert.Equal(t, "always()", steps[got["Initialize evals execution evidence"]].If)
			assert.Equal(t, execute.If, steps[got["Prepare evals files"]].If)
			assert.Greater(t, got["Ask the routing judge"], got["Parse BinEval results"])
			assert.Greater(t, got["Redact secrets in evals results"], got["Ask the routing judge"])
			for _, name := range []string{"GH_AW_EVALS_MODEL", "GH_AW_MODEL_FALLBACK", "GH_AW_DECISIONS_PROVIDER", "GH_AW_DECISIONS_BASE_URL", "GH_AW_DECISIONS_API_KEY"} {
				assert.Equal(t, execute.Env[name], judge.Env[name], name)
			}
			assert.NotContains(t, judge.Env, "GH_AW_EVALS_QUESTIONS")
			assert.Equal(t, data.RoutingFrontmatterHash+":"+data.BodyHash, judge.Env["GH_AW_ROUTING_GENERATION"])
		})
	}
}

func TestEvalsDecisionsFailureAndPublicationContract(t *testing.T) {
	data := evalsTestData()
	data.Slices.Evals.Model = "${{ inputs.model }}"
	compiler := NewCompiler()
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
	data.Slices.Evals.Model = "${{ secrets.EVAL_MODEL }}"
	data.Slices.Evals.Questions[0].Question = "Does it use ${{ secrets.EVAL_PROMPT }}?"
	redaction := strings.Join(NewCompiler().buildRedactEvalsSecretsStep(data, data.Slices.Evals.Model), "")
	assert.Contains(t, redaction, "SECRET_EVAL_MODEL: ${{ secrets.EVAL_MODEL }}")
	assert.Contains(t, redaction, "SECRET_EVAL_PROMPT: ${{ secrets.EVAL_PROMPT }}")
}

func TestEvalsDecisionsPermissions(t *testing.T) {
	data := evalsTestData()
	data.Permissions = NewPermissionsFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionRead, PermissionCopilotRequests: PermissionWrite})
	compiler := NewCompiler()
	decisionsData := compiler.buildEvalsDecisionData(data)
	permissions := compiler.buildEvalsJobPermissions(data, decisionsData)
	assert.Contains(t, permissions.RenderToYAML(), "copilot-requests: write")
	assert.Contains(t, strings.Join(evalsDecisionSteps(compiler, data), ""), "GH_AW_DECISIONS_API_KEY: ${{ github.token }}")
	data.Slices.Evals.Model = "openai/gpt-6-luna"
	permissions = compiler.buildEvalsJobPermissions(data, compiler.buildEvalsDecisionData(data))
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
	steps := strings.Join(NewCompiler().buildUploadEvalsArtifactStep(&WorkflowData{}), "")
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
