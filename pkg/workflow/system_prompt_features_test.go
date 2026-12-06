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
	assert.Equal(t, 1, strings.Count(lock, mode))
}

func TestSystemPromptModeRejectsInvalidLiteral(t *testing.T) {
	workflowPath := setupBareInlineSkillRepo(t, "invalid-mode", "---\non: workflow_dispatch\nfeatures:\n  system-prompt: compact\n---\n\nSay hello.\n")
	err := NewCompiler().CompileWorkflow(workflowPath)
	require.ErrorContains(t, err, "system-prompt")
	_, err = os.Stat(strings.TrimSuffix(workflowPath, ".md") + ".lock.yml")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestSystemPromptCheckoutBindings(t *testing.T) {
	data := &WorkflowData{CheckoutConfigs: []*CheckoutConfig{
		nil,
		{Repository: "${{ inputs.repo }}", Path: "repos/${{ inputs.dir }}", Fetch: []string{"main", "${{ inputs.ref }}", "refs/${{ inputs.other }}"}},
		{Repository: "owner/literal", Path: "literal", Fetch: []string{"stable"}},
	}}
	compiler := NewCompiler()
	features := compiler.systemPromptFeatures(data)
	checkouts := features["checkouts"].([]map[string]any)
	require.Len(t, checkouts, 2)
	assert.Equal(t, "GH_AW_SYSTEM_PROMPT_CHECKOUT_1_REPOSITORY", checkouts[0]["repository-env"])
	assert.Equal(t, "GH_AW_SYSTEM_PROMPT_CHECKOUT_1_PATH", checkouts[0]["path-env"])
	assert.Equal(t, []string{"", "GH_AW_SYSTEM_PROMPT_CHECKOUT_1_FETCH_1", "GH_AW_SYSTEM_PROMPT_CHECKOUT_1_FETCH_2"}, checkouts[0]["fetch-env"])
	assert.NotContains(t, checkouts[1], "repository-env")
	assert.NotContains(t, checkouts[1], "path-env")
	assert.NotContains(t, checkouts[1], "fetch-env")

	var output strings.Builder
	compiler.emitSystemPromptFeatures(&output, data, "eager", "encoded")
	var env map[string]string
	require.NoError(t, yaml.Unmarshal([]byte(output.String()), &env))
	assert.Equal(t, "${{ inputs.repo }}", env["GH_AW_SYSTEM_PROMPT_CHECKOUT_1_REPOSITORY"])
	assert.Equal(t, "repos/${{ inputs.dir }}", env["GH_AW_SYSTEM_PROMPT_CHECKOUT_1_PATH"])
	assert.Equal(t, "${{ inputs.ref }}", env["GH_AW_SYSTEM_PROMPT_CHECKOUT_1_FETCH_1"])
	assert.Equal(t, "refs/${{ inputs.other }}", env["GH_AW_SYSTEM_PROMPT_CHECKOUT_1_FETCH_2"])
	assert.NotContains(t, env, "GH_AW_SYSTEM_PROMPT_CHECKOUT_1_FETCH_0")
	assert.NotContains(t, env, "GH_AW_SYSTEM_PROMPT_CHECKOUT_2_REPOSITORY")
}

func TestSystemPromptSafeOutputsExcludeDownstreamHandler(t *testing.T) {
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{ReportIncomplete: &ReportIncompleteConfig{}}}
	require.NotNil(t, handlerRegistry["create_report_incomplete_issue"](data.SafeOutputs))
	features := systemPromptSafeOutputs(data)
	tools := features["tools"].(map[string]any)
	assert.Contains(t, tools, "report_incomplete")
	assert.NotContains(t, tools, "create_report_incomplete_issue")
}
