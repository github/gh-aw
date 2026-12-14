//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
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
imports:
  - shared/reporting.md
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
				ID   string
				Name string
				Env  map[string]string
				Run  string
			}
			Outputs map[string]string
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
	activation := compiled.Jobs["activation"]
	assert.Equal(t, "${{ steps.create-system-prompt.outputs.mode }}", activation.Outputs["system_prompt_mode"])
	assert.Equal(t, "${{ steps.create-system-prompt.outputs.system_prompt_manifest_sha256 }}", activation.Outputs["system_prompt_manifest_sha256"])
	var creationEnv map[string]string
	for _, step := range activation.Steps {
		switch step.ID {
		case "create-system-prompt":
			creationEnv = step.Env
		}
		if step.Name == "Interpolate variables and render templates" {
			assert.Equal(t, "true", step.Env["GH_AW_SYSTEM_PROMPT_OPT_IN"])
		}
	}
	require.NotEmpty(t, creationEnv)
	assert.Equal(t, mode, creationEnv["GH_AW_SYSTEM_PROMPT_MODE"])
	assert.Equal(t, "pi-bare-awf-docker", creationEnv["GH_AW_SYSTEM_PROMPT_ISOLATION"])
	var features map[string]any
	require.NoError(t, json.Unmarshal([]byte(creationEnv["GH_AW_SYSTEM_PROMPT_FEATURES"]), &features))
	assert.Equal(t, true, features["xpia"])
	assert.NotContains(t, creationEnv["GH_AW_PROMPT_CONFIG"], "xpia.md")
	assert.Contains(t, lock, "/tmp/gh-aw/system-prompt-handoff")
	assert.Contains(t, lock, systemPromptAgentMode)
	install, execute := -1, -1
	for i, step := range compiled.Jobs["agent"].Steps {
		switch step.ID {
		case "install-system-prompt-skills":
			install = i
			assert.Equal(t, "true", step.Env["GH_AW_SYSTEM_PROMPT_OPT_IN"])
			assert.Equal(t, "pi-bare-awf-docker", step.Env["GH_AW_SYSTEM_PROMPT_ISOLATION"])
			assert.Contains(t, step.Run, `system_prompt_skills.cjs" install`)
		case "agentic_execution":
			execute = i
			assert.Equal(t, "true", step.Env["GH_AW_SYSTEM_PROMPT_OPT_IN"])
			assert.Equal(t, "pi-bare-awf-docker", step.Env["GH_AW_SYSTEM_PROMPT_ISOLATION"])
			assert.Equal(t, systemPromptManifestDigest, step.Env["GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256"])
			assert.Contains(t, step.Run, `--mount "${RUNNER_TEMP}/gh-aw:${RUNNER_TEMP}/gh-aw:ro"`)
			assert.Contains(t, step.Run, `lazy) GH_AW_PI_WORKFLOW_SKILL_ARGS=$(`)
		}
	}
	require.GreaterOrEqual(t, install, 0)
	require.Greater(t, execute, install)
	assert.Contains(t, lock, `system_prompt_skills.cjs" verify-clean`)
	assert.Equal(t, 1, strings.Count(lock, mode))
}

func TestCompilePiSystemPromptCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, mode, bare, extra, wantError string
	}{
		{name: "lazy bare", mode: "lazy", bare: "  bare: true\n"},
		{name: "lazy default native skills", mode: "lazy"},
		{name: "lazy explicit non-bare", mode: "lazy", bare: "  bare: false\n"},
		{name: "lazy native skills with custom steps", mode: "lazy", extra: "pre-agent-steps:\n  - run: echo setup\n", wantError: "pre-agent-steps"},
		{name: "lazy custom steps", mode: "lazy", bare: "  bare: true\n", extra: "pre-agent-steps:\n  - run: echo setup\n", wantError: "pre-agent-steps"},
		{name: "lazy custom sandbox", mode: "lazy", bare: "  bare: true\n", extra: "sandbox:\n  agent:\n    mounts: [/var/cache:/var/cache:ro]\n", wantError: "standard AWF Docker sandbox"},
		{name: "explicit eager with setup", mode: "eager", extra: "pre-agent-steps:\n  - run: echo setup\n"},
		{name: "dynamic non-bare", mode: "${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}"},
		{name: "dynamic non-bare with custom setup", mode: "${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}", extra: "pre-agent-steps:\n  - run: echo setup\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workflowPath := setupBareInlineSkillRepo(t, "pi-system-prompt", `---
on: workflow_dispatch
permissions:
  contents: read
engine:
  id: pi
`+tc.bare+tc.extra+`features:
  system-prompt: `+tc.mode+`
---

Say hello.
`)
			if tc.wantError != "" {
				err := NewCompiler().CompileWorkflow(workflowPath)
				require.ErrorContains(t, err, "features.system-prompt: lazy is not supported for Pi")
				require.ErrorContains(t, err, tc.wantError)
				_, err = os.Stat(strings.TrimSuffix(workflowPath, ".md") + ".lock.yml")
				require.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			lock, _ := compileBareInlineSkillWorkflow(t, workflowPath)
			assert.Contains(t, lock, "GH_AW_SYSTEM_PROMPT_MODE: "+tc.mode)
			if (tc.mode == "lazy" || isExpression(tc.mode) && tc.extra == "") && tc.bare != "  bare: true\n" {
				assert.Contains(t, lock, "GH_AW_SYSTEM_PROMPT_ISOLATION: pi-native-skills-awf-docker")
				assert.Contains(t, lock, `system_prompt_skills.cjs" install`)
				assert.Contains(t, lock, `/gh-aw-runtime/trusted-system-prompt/system-prompt.md`)
				assert.Contains(t, lock, `:/gh-aw-runtime:ro`)
				assert.Contains(t, lock, `--no-context-files --no-prompt-templates --no-extensions --no-themes --system-prompt`)
				assert.Contains(t, lock, `"--no-context-files","--no-prompt-templates","--no-extensions","--no-themes","--system-prompt",""`)
				assert.NotContains(t, lock, "--no-skills")
				if isExpression(tc.mode) {
					assert.Contains(t, lock, "GH_AW_PI_LAZY_SUBAGENT_ARGS:")
				}
			} else if tc.mode == "lazy" {
				assert.Contains(t, lock, "GH_AW_SYSTEM_PROMPT_ISOLATION: pi-bare-awf-docker")
				assert.Contains(t, lock, `system_prompt_skills.cjs" install`)
				assert.Contains(t, lock, `/gh-aw/trusted-system-prompt/system-prompt.md`)
			} else {
				assert.NotContains(t, lock, "GH_AW_SYSTEM_PROMPT_ISOLATION:")
				assert.NotContains(t, lock, "install-system-prompt-skills")
			}
		})
	}
}

func TestCompileLazyBareClaudeInlineSkillTargets(t *testing.T) {
	workflowPath := setupBareInlineSkillRepo(t, "claude-inline-skill", `---
on: workflow_dispatch
permissions:
  contents: read
engine:
  id: claude
  bare: true
features:
  system-prompt: lazy
jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    outputs:
      release_id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
---

Use the reporting skill.
Release: ${{ needs.release.outputs.release_id }}

## skill: `+"`reporting`"+`
Report: ${{ needs.release.outputs.release_id }}
`)
	lock, _ := compileBareInlineSkillWorkflow(t, workflowPath)
	assert.Contains(t, lock, "GH_AW_SKILL_DIR: .claude/skills\n          GH_AW_SKILL_EXT: /SKILL.md")
	assert.Contains(t, lock, `{"directory":".claude/skills","extension":"/SKILL.md"}`)
	assert.Contains(t, lock, "/tmp/gh-aw/.claude/skills\n")
	assert.Contains(t, lock, "GH_AW_SKILL_DIR: \".claude/skills\"\n        run: bash \"${RUNNER_TEMP}/gh-aw/actions/restore_inline_skills.sh\"")
}

func TestCompileSystemPromptFeaturesPreservesLiteralJSONValues(t *testing.T) {
	const description = `Keep "café's" \u0024 and ${{ github.event.issue.title }} as data`
	workflowPath := setupBareInlineSkillRepo(t, "system-prompt-json", `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
features:
  system-prompt: eager
tools:
  bash: true
  cache-memory:
    description: >-
      `+description+`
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
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
	for _, step := range compiled.Jobs["activation"].Steps {
		if step.ID != "create-system-prompt" {
			continue
		}
		projection := step.Env["GH_AW_SYSTEM_PROMPT_FEATURES"]
		assert.NotContains(t, projection, "${{")
		assert.Contains(t, projection, `\u0024{{ github.event.issue.title }}`)
		var features struct {
			CacheMemory []struct {
				Description string `json:"description"`
			} `json:"cache-memory"`
		}
		require.NoError(t, json.Unmarshal([]byte(projection), &features))
		require.Len(t, features.CacheMemory, 1)
		assert.Equal(t, description, features.CacheMemory[0].Description)
		return
	}
	t.Fatal("activation prompt creation step is missing")
}

func TestCompileFileBasedLazySystemPrompt(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {
			workflowPath := setupBareInlineSkillRepo(t, "lazy-"+engine, `---
on: workflow_dispatch
permissions:
  contents: read
engine:
  id: `+engine+`
features:
  system-prompt: lazy
tools:
  bash: true
  cli-proxy: false
---

Say hello.
`)
			lock, _ := compileBareInlineSkillWorkflow(t, workflowPath)
			assert.Contains(t, lock, "awf-docker-files")
			assert.Contains(t, lock, `system_prompt_skills.cjs" verify-execution || exit $?`)
			assert.Contains(t, lock, ":/gh-aw-runtime:ro")
			assert.Contains(t, lock, `system_prompt_skills.cjs" install`)
			assert.Contains(t, lock, `system_prompt_skills.cjs" verify-clean`)
			assert.Contains(t, lock, systemPromptManifestDigest)
		})
	}
}

func TestFileBasedLazySystemPromptRejectsUnmanagedExecution(t *testing.T) {
	base := func() *WorkflowData {
		return &WorkflowData{
			EngineConfig: &EngineConfig{ID: "copilot"},
			Slices:       FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}}},
		}
	}
	require.True(t, lazySystemPromptSupported(base()))
	for name, mutate := range map[string]func(*WorkflowData){
		"custom command": func(d *WorkflowData) { d.EngineConfig.Command = "custom" },
		"custom harness": func(d *WorkflowData) { d.EngineConfig.HarnessScript = "custom.cjs" },
		"custom driver":  func(d *WorkflowData) { d.EngineConfig.Driver = "custom.cjs" },
		"no file tools":  func(d *WorkflowData) { d.Tools = &ToolsConfig{bashDisabled: true} },
		"other engine":   func(d *WorkflowData) { d.EngineConfig.ID = "gemini" },
		"custom mount": func(d *WorkflowData) {
			d.Slices.Sandbox = SandboxConfig{Agent: &AgentSandboxConfig{Mounts: []string{"/runner:/runner:rw"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := base()
			mutate(data)
			assert.False(t, lazySystemPromptSupported(data))
		})
	}
}

func TestSystemPromptSafeOutputsExcludeDownstreamHandler(t *testing.T) {
	config := &SafeOutputsConfig{ReportIncomplete: &ReportIncompleteConfig{}}
	projection := systemPromptSafeOutputs(&WorkflowData{SafeOutputs: config})
	tools, ok := projection["tools"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, tools, "report_incomplete")
	assert.NotContains(t, tools, "create_report_incomplete_issue")
}

func TestSystemPromptModeRejectsInvalidLiteral(t *testing.T) {
	workflowPath := setupBareInlineSkillRepo(t, "invalid-mode", "---\non: workflow_dispatch\nfeatures:\n  system-prompt: compact\n---\n\nSay hello.\n")
	err := NewCompiler().CompileWorkflow(workflowPath)
	require.ErrorContains(t, err, "system-prompt")
	_, err = os.Stat(strings.TrimSuffix(workflowPath, ".md") + ".lock.yml")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestCompileSystemPromptCheckoutBindings(t *testing.T) {
	for _, strategy := range []string{"runtime", "legacy"} {
		t.Run(strategy, func(t *testing.T) {
			featuresSection := ""
			if strategy == "runtime" {
				featuresSection = "features:\n  system-prompt: eager\n"
			}
			workflowPath := setupBareInlineSkillRepo(t, "system-prompt-checkout", `---
on:
  workflow_dispatch:
    inputs:
      repo:
        type: string
      refs:
        type: string
permissions:
  contents: read
engine:
  id: pi
  bare: true
`+featuresSection+`checkout:
  - repository: ${{ inputs.repo }}
    path: docs/${{ vars.CHECKOUT_DIR }}
    fetch: ["main", "${{ inputs.refs }}"]
    current: true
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
						ID   string
						Name string
						Env  map[string]string
					}
				}
			}
			require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
			for _, step := range compiled.Jobs["activation"].Steps {
				if step.Name != "Create prompt with built-in context" {
					continue
				}
				if strategy == "legacy" {
					assert.Empty(t, step.ID)
					assert.NotContains(t, lock, "GH_AW_SYSTEM_PROMPT_CHECKOUT_")
					return
				}
				assert.Equal(t, "create-system-prompt", step.ID)
				assert.Equal(t, "${{ inputs.repo }}", step.Env["GH_AW_SYSTEM_PROMPT_CHECKOUT_0_REPOSITORY"])
				assert.Equal(t, "docs/${{ vars.CHECKOUT_DIR }}", step.Env["GH_AW_SYSTEM_PROMPT_CHECKOUT_0_PATH"])
				assert.Equal(t, "${{ inputs.refs }}", step.Env["GH_AW_SYSTEM_PROMPT_CHECKOUT_0_FETCH_1"])
				assert.NotContains(t, step.Env, "GH_AW_SYSTEM_PROMPT_CHECKOUT_0_FETCH_0")
				projection := step.Env["GH_AW_SYSTEM_PROMPT_FEATURES"]
				assert.NotContains(t, projection, "${{")
				var features struct{ Checkouts []map[string]any }
				require.NoError(t, json.Unmarshal([]byte(projection), &features))
				require.Len(t, features.Checkouts, 1)
				assert.Contains(t, features.Checkouts[0], "repository")
				assert.Nil(t, features.Checkouts[0]["repository"])
				assert.Contains(t, features.Checkouts[0], "path")
				assert.Nil(t, features.Checkouts[0]["path"])
				assert.Equal(t, []any{"main", nil}, features.Checkouts[0]["fetch"])
				assert.Contains(t, step.Env["GH_AW_PROMPT_ENV"], "GH_AW_SYSTEM_PROMPT_CHECKOUT_0_REPOSITORY")
				return
			}
			t.Fatal("activation prompt creation step is missing")
		})
	}
}

func TestSystemPromptCheckoutBindingAvailability(t *testing.T) {
	data := &WorkflowData{
		Env: "env:\n  CHECKOUT_PATH: ${{ secrets.PRIVATE_VALUE }}\n",
		Slices: FeatureSlices{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
			{Repository: "${{ steps.agent-only.outputs.repo }}", Path: "${{ env.CHECKOUT_PATH }}", Fetch: []string{"${{ needs.ready.outputs.ref }}", "${{ needs.later.outputs.ref }}"}},
			{Repository: "${{ inputs.repositories }}", Path: "related", Multi: true},
		}}},
	}
	checkouts, bindings := systemPromptCheckouts(data, []string{"ready"})
	require.Len(t, checkouts, 2)
	assert.Equal(t, false, checkouts[0]["repository"])
	assert.Equal(t, false, checkouts[0]["path"])
	assert.Equal(t, []any{nil, false}, checkouts[0]["fetch"])
	assert.Equal(t, map[string]string{"GH_AW_SYSTEM_PROMPT_CHECKOUT_0_FETCH_0": "${{ needs.ready.outputs.ref }}"}, bindings)
}
