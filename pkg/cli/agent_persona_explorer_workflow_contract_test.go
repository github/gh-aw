//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentPersonaExplorerWorkflowSubAgentContract(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "agent-persona-explorer.md"))
	require.NoError(t, err)

	workflow, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)
	engine, ok := workflow.Frontmatter["engine"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "pi", engine["id"])
	assert.Equal(t, true, engine["bare"])

	main, agents, err := parser.ExtractInlineSubAgents(string(content))
	require.NoError(t, err)
	require.Len(t, agents, 1)
	require.Equal(t, "persona-evaluator", agents[0].Name)
	assert.Contains(t, main, "## Success Criteria", "Extraction must preserve the parent's publishing instructions")
	assert.Contains(t, main, "Before reading guidance or scoring")
	assert.Contains(t, main, "discard its recommendation")
	assert.Contains(t, main, "For older history without `attempted`, initialize it from `explored`.")
	assert.Contains(t, main, "not** in the attempted list")
	assert.Contains(t, main, "even if it failed or was contaminated")
	assert.Contains(t, main, "only if at least one of its scenarios was successfully evaluated with a clean canary")
	assert.Contains(t, main, "If any invocation failed, leave the marker absent")
	assert.Contains(t, main, "Designer (DS-2)")
	assert.Contains(t, main, "`color.*` or `spacing.*`")
	assert.Contains(t, main, "WCAG 2.5.8 AA's 24 × 24 CSS px minimum")
	assert.Contains(t, main, "the `design-system` and `accessibility` labels")
	assert.Contains(t, main, "`pi-subagent-tool`")
	assert.Contains(t, main, "with the `subagent` tool once")

	agent, err := parser.ExtractFrontmatterFromContent(agents[0].Content)
	require.NoError(t, err)
	assert.Equal(t, agents[0].Name, agent.Frontmatter["name"])
	assert.NotEmpty(t, agent.Frontmatter["description"])
	assert.NotContains(t, agent.Frontmatter, "model", "The evaluator should use the parent model")
	assert.Contains(t, agent.Markdown, ".github/skills/agentic-workflows/SKILL.md")
	assert.NotContains(t, agent.Markdown, ".github/agents/agentic-workflows.md")
	assert.Contains(t, agent.Markdown, ".github/aw/create-agentic-workflow.md")
	assert.Contains(t, agent.Markdown, "root_agents_md_context")
	assert.Contains(t, agent.Markdown, "skill_inventory_context")
	assert.Contains(t, agent.Markdown, "git_status_snapshot")
	assert.Contains(t, agent.Markdown, "Do not claim absence")
	assert.NotContains(t, agent.Markdown, "## Success Criteria", "Parent instructions must stay outside the evaluator")
	assert.Contains(t, string(content), "skill_sub_agent_strategy_prefix_v1")
	assert.Contains(t, string(content), "key: skill-persona-explorer-v1")
	assert.Contains(t, string(content), "title-prefix: \"Skill Persona Exploration - \"")
	assert.NotContains(t, string(content), "experiments.sub_agent_strategy_prefix_v1")
	assert.NotContains(t, string(content), "/cache-memory/agent-persona-explorer/")
}

func TestRetiredDispatcherWorkflowConsumers(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	generator, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "workflow-generator.md"))
	require.NoError(t, err)
	generatorWorkflow, err := parser.ExtractFrontmatterFromContent(string(generator))
	require.NoError(t, err)
	engine, ok := generatorWorkflow.Frontmatter["engine"].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, engine, "agent")
	assert.Contains(t, generatorWorkflow.Markdown, ".github/skills/agentic-workflows/SKILL.md")

	smoke, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "smoke-agent-public-approved.md"))
	require.NoError(t, err)
	smokeWorkflow, err := parser.ExtractFrontmatterFromContent(string(smoke))
	require.NoError(t, err)
	outputs, ok := smokeWorkflow.Frontmatter["safe-outputs"].(map[string]any)
	require.True(t, ok)
	assignment, ok := outputs["assign-to-agent"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "technical-doc-writer", assignment["custom-agent"])

	profile, err := os.ReadFile(filepath.Join(repoRoot, ".github", "agents", "technical-doc-writer.agent.md"))
	require.NoError(t, err)
	customAgent, err := parser.ExtractFrontmatterFromContent(string(profile))
	require.NoError(t, err)
	assert.Equal(t, assignment["custom-agent"], customAgent.Frontmatter["name"])
}
