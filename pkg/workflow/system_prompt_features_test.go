//go:build !integration

package workflow

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileSystemPromptMode(t *testing.T) {
	const mode = "${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}"
	workflowPath := setupBareInlineSkillRepo(t, "system-prompt", `---
on: workflow_dispatch
permissions:
  contents: read
engine:
  id: pi
  bare: true
features:
  system-prompt: `+mode+`
tools:
  bash: false
  cli-proxy: false
---

Say hello.
`)
	lock, _ := compileBareInlineSkillWorkflow(t, workflowPath)
	var compiled struct {
		Jobs map[string]struct {
			Steps []struct {
				ID  string
				Env map[string]string
			}
			Outputs map[string]string
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
	activation := compiled.Jobs["activation"]
	assert.Equal(t, "${{ steps.create-system-prompt.outputs.mode }}", activation.Outputs["system_prompt_mode"])
	var creationEnv map[string]string
	for _, step := range activation.Steps {
		if step.ID == "create-system-prompt" {
			creationEnv = step.Env
		}
	}
	require.NotEmpty(t, creationEnv)
	assert.Equal(t, mode, creationEnv["GH_AW_SYSTEM_PROMPT_MODE"])
	assert.Equal(t, "pi-bare-awf-docker", creationEnv["GH_AW_SYSTEM_PROMPT_ISOLATION"])
	projection, err := base64.StdEncoding.DecodeString(creationEnv["GH_AW_SYSTEM_PROMPT_FEATURES"])
	require.NoError(t, err)
	var features map[string]any
	require.NoError(t, json.Unmarshal(projection, &features))
	assert.Equal(t, true, features["xpia"])
	assert.NotContains(t, creationEnv["GH_AW_PROMPT_CONFIG"], "xpia.md")
	assert.Contains(t, lock, "/tmp/gh-aw/system-prompt-handoff")
	assert.Contains(t, lock, systemPromptAgentMode)
	assert.Contains(t, lock, `system_prompt_skills.cjs" install`)
	assert.Contains(t, lock, `system_prompt_skills.cjs" verify-clean`)
	assert.Contains(t, lock, `pi_runtime.cjs" ) && if [ "$GH_AW_SYSTEM_PROMPT_MODE" = lazy ]; then export GH_AW_PI_SYSTEM_PROMPT="${RUNNER_TEMP}/gh-aw/trusted-system-prompt/system-prompt.md"; fi && cat`, "Pi must not start after a failed runtime integrity check")
	assert.Equal(t, 1, strings.Count(lock, mode))
}

func TestSystemPromptModeRejectsInvalidLiteral(t *testing.T) {
	workflowPath := setupBareInlineSkillRepo(t, "invalid-mode", "---\non: workflow_dispatch\nfeatures:\n  system-prompt: compact\n---\n\nSay hello.\n")
	err := NewCompiler().CompileWorkflow(workflowPath)
	require.ErrorContains(t, err, "system-prompt")
	_, err = os.Stat(strings.TrimSuffix(workflowPath, ".md") + ".lock.yml")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestCompileSystemPromptWithPinnedSkillsAndPrefetch(t *testing.T) {
	workflowPath := setupBareInlineSkillRepo(t, "pinned-system-prompt", `---
on: pull_request
permissions:
  contents: read
  pull-requests: read
engine:
  id: pi
  bare: true
features:
  system-prompt: lazy
imports:
  - shared/pr-diff-data-fetch.md
skills:
  - owner/skills/tdd@`+strings.Repeat("a", 40)+`
---

Review the pull request.
`)
	prefetch, err := os.ReadFile("../../.github/workflows/shared/pr-diff-data-fetch.md")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(workflowPath), "shared/pr-diff-data-fetch.md"), prefetch, 0o644))
	lock, data := compileBareInlineSkillWorkflow(t, workflowPath)
	require.Contains(t, lock, "GH_AW_SYSTEM_PROMPT_ISOLATION: pi-bare-awf-docker")
	assert.Contains(t, lock, `GH_AW_REQUIRE_SKILL_INSTALL: "true"`)
	assert.Contains(t, lock, `GH_AW_PI_PINNED_SKILL_NAMES: "[\"tdd\"]"`)
	assert.Contains(t, lock, `GH_AW_PI_PROTECTED_WORKFLOW_SKILLS: "true"`)
	prefetchIndex := strings.Index(lock, "name: Pre-fetch PR diff and review comments")
	installIndex := strings.Index(lock, `system_prompt_skills.cjs" install`)
	engineIndex := strings.Index(lock, "id: agentic_execution")
	assert.True(t, prefetchIndex >= 0 && prefetchIndex < installIndex && installIndex < engineIndex, "prefetch and verified skill setup must run before Pi")

	require.NotEmpty(t, data.PreAgentSteps)
	for _, change := range []struct{ old, replacement string }{
		{"mkdir -p", "mkdir -v -p"},
		{"github.token", "secrets.ALTERNATE_TOKEN"},
		{"2000", "3000"},
	} {
		mutated := strings.Replace(data.PreAgentSteps, change.old, change.replacement, 1)
		require.NotEqual(t, data.PreAgentSteps, mutated)
		assert.False(t, lazyPreAgentStepsSupported(mutated))
	}
}

func TestLazyPinnedSkillNamesRejectsAmbiguousPackages(t *testing.T) {
	sha := "@" + strings.Repeat("a", 40)
	for _, refs := range [][]string{
		{"./skills/tdd"},
		{"owner/repo/tdd@main"},
		{"owner/repo" + sha},
		{"owner/repo/aw-xpia" + sha},
		{"owner/repo/tdd" + sha, "another/repo/tdd" + sha},
	} {
		_, ok := lazyPinnedSkillNames(&WorkflowData{Skills: refs})
		assert.False(t, ok, "%v", refs)
	}
}
