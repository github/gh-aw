//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildActivationJob_AddsFrontmatterSkillsInstallSteps(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "skills-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_dispatch:`},
		Engine: &EngineConfig{
			ID: "claude",
		},
		Skills: testSkills(
			"githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6",
			"githubnext/skills/review/security@1f181b37d3fe5862ab590648f25a292e345b5de6",
		),
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "Upgrade gh CLI for frontmatter skills", "expected gh upgrade step in activation job")
	assert.Contains(t, steps, "ensure_gh_cli_min_version.sh", "expected gh upgrade step to delegate to ensure_gh_cli_min_version.sh")
	assert.Contains(t, steps, "Install frontmatter skill: githubnext/skills", "expected first frontmatter skill install step in activation job")
	assert.Contains(t, steps, "Install frontmatter skill: githubnext/skills/review/security", "expected second frontmatter skill install step in activation job")
	assert.Contains(t, steps, "GH_AW_INFO_ENGINE_ID: \"claude\"", "expected engine id env var for gh skill agent mapping")
	assert.Contains(t, steps, "GH_AW_GH_SKILL_AGENT_NAME: \"claude-code\"", "expected gh skill agent env var for claude")
	assert.Contains(t, steps, "GH_AW_SKILL_DIR: \".claude/skills\"", "expected engine skill directory env var")
	assert.Contains(t, steps, "GH_AW_FRONTMATTER_SKILLS: \"githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6\"", "expected first skill env var")
	assert.Contains(t, steps, "GH_AW_FRONTMATTER_SKILLS: \"githubnext/skills/review/security@1f181b37d3fe5862ab590648f25a292e345b5de6\"", "expected second skill env var")
	assert.Contains(t, steps, "const { main } = require('${{ runner.temp }}/gh-aw/actions/install_frontmatter_skills.cjs');", "expected github-script runtime loader for skill install")
	assert.Contains(t, steps, "collect-skill-install-failures", "expected collect failures step in activation job")
	assert.Contains(t, steps, "collect_skill_install_failures.cjs", "expected collect failures script in activation job")
	assert.Contains(t, steps, "skill_inventory.cjs", "expected post-install inventory and conflict reporting")
	assert.Contains(t, steps, "/tmp/gh-aw/skill_inventory.json", "expected inventory in activation artifact")
	assert.Less(t, strings.Index(steps, "install_frontmatter_skills.cjs"), strings.Index(steps, "skill_inventory.cjs"))
	outputs := fmt.Sprintf("%v", job.Outputs)
	assert.Contains(t, outputs, "skill_install_failure_count", "expected skill install failure count output wiring")
	assert.Contains(t, outputs, "skill_install_errors", "expected skill install errors output wiring")
	assert.NotContains(t, steps, "GH_AW_SKILL_SPEC_0", "expected per-skill env vars to be removed")
}

func TestSkillInventoryIncludedInAgentArtifact(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	engine, err := compiler.engines.engineRegistry.GetEngine("copilot")
	require.NoError(t, err)
	for _, data := range []*WorkflowData{
		{Skills: testSkills("skills/review")},
		{WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"inline-agents": true}}},
	} {
		paths := compiler.collectPostAgentOutputs(data, engine, "/tmp/gh-aw/agent-stdio.log", nil).artifactPaths
		assert.Contains(t, paths, "/tmp/gh-aw/skill_inventory.json")
	}
}

func TestBuildActivationJob_IncludesInlineSkillInventory(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev
	data := &WorkflowData{
		DisplayName:    "inline-skills-workflow",
		Triggers:       TriggerSummary{YAML: "\"on\":\n  workflow_dispatch:"},
		Engine:         &EngineConfig{ID: "copilot"},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"inline-agents": true}},
	}
	job, _, err := compiler.buildActivationJob(data, false, "", "inline-skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)
	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "name: Inventory installed skills\n        if: (success() || failure()) && steps.setup.outcome == 'success'\n")
	assert.Contains(t, steps, "/tmp/gh-aw/skill_inventory.json")
}

func TestBuildActivationJob_AddsPerSkillAuthSteps(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "skills-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_dispatch:`},
		Engine: &EngineConfig{ID: "copilot"},
		Skills: skills.Config{References: []skills.Reference{
			{
				Skill:       "githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6",
				GitHubToken: "${{ secrets.SKILL_PAT }}",
			},
			{
				Skill: "githubnext/skills/review/security@1f181b37d3fe5862ab590648f25a292e345b5de6",
				GitHubApp: &GitHubAppConfig{
					AppID:      "${{ vars.APP_ID }}",
					PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
				},
			},
		}},
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "GH_TOKEN: ${{ secrets.SKILL_PAT }}", "expected first skill install step to use per-skill github-token")
	assert.Contains(t, steps, "GH_AW_INFO_ENGINE_ID: \"copilot\"", "expected AI fallback engine id env var for gh skill agent mapping")
	assert.Contains(t, steps, "GH_AW_GH_SKILL_AGENT_NAME: \"github-copilot\"", "expected gh skill agent env var for copilot fallback")
	assert.Contains(t, steps, "Generate GitHub App token for frontmatter skill 2", "expected app token mint step for second skill")
	assert.Contains(t, steps, "id: frontmatter-skill-app-token-2", "expected deterministic app token step id")
	assert.Contains(t, steps, "GH_TOKEN: ${{ steps.frontmatter-skill-app-token-2.outputs.token }}", "expected second skill install step to use minted app token")
}

func TestBuildActivationJob_DefaultsSkillInstallEngineToCopilot(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "skills-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_dispatch:`},
		Skills: testSkills("githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6"),
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "GH_AW_INFO_ENGINE_ID: \"copilot\"", "expected default engine id env var for frontmatter skill installs")
	assert.Contains(t, steps, "GH_AW_GH_SKILL_AGENT_NAME: \"github-copilot\"", "expected default gh skill agent env var for frontmatter skill installs")
	assert.Contains(t, steps, "GH_AW_SKILL_DIR: \".github/skills\"", "expected default engine skill directory env var")
}

func TestBuildActivationJob_UsesLegacyAIEngineForSkillArtifactPath(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "skills-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_dispatch:`},
		Engine: &EngineConfig{ID: "claude"},
		Skills: testSkills("githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6"),
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(t, steps, "/tmp/gh-aw/.claude/skills", "expected activation artifact upload to include the legacy ai engine skill directory")
	assert.NotContains(t, steps, "/tmp/gh-aw/.github/skills", "expected legacy ai workflows to avoid the default copilot skill directory")
}

func TestBuildActivationJob_AppIgnoreIfMissingFallsBackToActivationToken(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "skills-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_dispatch:`},
		Engine: &EngineConfig{ID: "copilot"},
		Skills: skills.Config{References: []skills.Reference{
			{
				Skill: "githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6",
				GitHubApp: &GitHubAppConfig{
					AppID:           "${{ vars.APP_ID }}",
					PrivateKey:      "${{ secrets.APP_PRIVATE_KEY }}",
					IgnoreIfMissing: true,
				},
			},
		}},
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.Contains(
		t,
		steps,
		"GH_TOKEN: ${{ steps.frontmatter-skill-app-token-1.outputs.token || secrets.GITHUB_TOKEN }}",
		"expected ignore-if-missing fallback to use activation token expression",
	)
}

func TestBuildActivationJob_NoSkillsStepsWhenSkillsAbsent(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	compiler.settings.actionMode = ActionModeDev

	data := &WorkflowData{
		DisplayName: "no-skills-workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_dispatch:`},
		Engine: &EngineConfig{ID: "copilot"},
	}

	job, _, err := compiler.buildActivationJob(data, false, "", "no-skills.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, job)

	steps := strings.Join(job.stepFragments(), "")
	assert.NotContains(t, steps, "Upgrade gh CLI for frontmatter skills", "expected no gh upgrade step without frontmatter skills")
	assert.NotContains(t, steps, "Install frontmatter skill", "expected no skill install step without frontmatter skills")
}
