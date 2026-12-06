//go:build !integration

package workflow

import (
	"encoding/base64"
	"encoding/json"
	"os"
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
