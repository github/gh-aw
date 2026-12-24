//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

func disabledDailyAICredits() dailyaicredits.Resolved {
	return dailyaicredits.Resolved{Disabled: true}
}

// TestBuildMainJobCondition tests the job condition helper across the key decision branches.
func TestBuildMainJobCondition(t *testing.T) {
	tests := []struct {
		name                 string
		dataIf               string
		activationJobCreated bool
		disableGuardrail     bool
		jobs                 map[string]any
		continueOnError      bool
		want                 string
	}{
		{
			name:                 "no activation, no if — empty condition",
			activationJobCreated: false,
			disableGuardrail:     true,
			want:                 "",
		},
		{
			name:                 "activation, no if, guardrail disabled — cleared to empty",
			activationJobCreated: true,
			disableGuardrail:     true,
			want:                 "",
		},
		{
			name:                 "activation, no if, guardrail enabled — AIC guard appended",
			activationJobCreated: true,
			want:                 "needs.activation.outputs.daily_ai_credits_exceeded != 'true' && needs.activation.outputs.daily_ai_credits_guardrail_status != 'quota_blocked'",
		},
		{
			name:                 "activation, guardrail warning mode — quota-blocked accounting stays fail-open",
			activationJobCreated: true,
			continueOnError:      true,
			want:                 "needs.activation.outputs.daily_ai_credits_exceeded != 'true'",
		},
		{
			name:                 "no activation, with if — condition is preserved",
			dataIf:               "github.event_name == 'push'",
			activationJobCreated: false,
			disableGuardrail:     true,
			want:                 "github.event_name == 'push'",
		},
		{
			name:                 "activation, with if (no custom job refs), guardrail disabled — condition cleared",
			dataIf:               "github.event_name == 'push'",
			activationJobCreated: true,
			disableGuardrail:     true,
			want:                 "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler()
			data := &WorkflowData{
				If:   tt.dataIf,
				Jobs: tt.jobs,
				DailyAICredits: dailyaicredits.Resolved{
					Disabled:        tt.disableGuardrail,
					ContinueOnError: tt.continueOnError,
				},
			}
			got := c.standaloneSteps().buildMainJobCondition(data, tt.activationJobCreated)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestBuildMainJobDependencies tests the dependency list built for the main agent job.
func TestBuildMainJobDependencies(t *testing.T) {
	t.Run("with activation includes activation in depends", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
		assert.Contains(t, depends, string(constants.ActivationJobName))
	})

	t.Run("without activation does not include activation in depends", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, false)
		assert.NotContains(t, depends, string(constants.ActivationJobName))
	})

	t.Run("custom job with no special needs is a direct dependency", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Jobs: map[string]any{
				"prepare": map[string]any{
					"runs-on": "ubuntu-latest",
				},
			},
		}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, false)
		assert.Contains(t, depends, "prepare")
	})

	t.Run("custom job depending on pre_activation is excluded from direct deps", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Jobs: map[string]any{
				"pre_act_job": map[string]any{
					"runs-on": "ubuntu-latest",
					"needs":   "pre_activation",
				},
			},
		}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, false)
		assert.NotContains(t, depends, "pre_act_job")
	})

	t.Run("post-agent jobs are excluded even when referenced", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Jobs: map[string]any{
				"prepare": map[string]any{"needs": "activation"},
				"middle":  map[string]any{"needs": "agent"},
				"release": map[string]any{"needs": []any{"middle", "prepare"}},
				"report":  map[string]any{"needs": []string{"release"}},
			},
			Prompt: PromptConfig{MarkdownContent: "${{ needs.release.outputs.id }}"},
			Steps:  testSteps(t, "run: echo ${{ needs.middle.result }}"),
			Engine: &EngineConfig{
				Env: map[string]string{"REPORT": "${{ needs.report.result }}"},
			},
		}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
		assert.Equal(t, []string{"activation", "prepare"}, depends)
	})

	t.Run("maintenance-dependent jobs are excluded even when referenced", func(t *testing.T) {
		for job, dependency := range constants.MaintenanceJobDependencies {
			if dependency != constants.AgentJobName {
				continue
			}
			t.Run(job, func(t *testing.T) {
				c := NewCompiler()
				data := &WorkflowData{
					Jobs: map[string]any{
						"publish": map[string]any{"needs": []any{job}},
					},
					Prompt: PromptConfig{MarkdownContent: "${{ needs.publish.outputs.id }}"},
					Steps:  testSteps(t, "run: echo ${{ needs.publish.result }}"),
					Engine: &EngineConfig{
						Env: map[string]string{"PUBLISH": "${{ needs.publish.result }}"},
					},
				}
				depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
				assert.Equal(t, []string{"activation"}, depends)
			})
		}
	})

	t.Run("authored maintenance names remain agent prerequisites", func(t *testing.T) {
		for job := range constants.MaintenanceJobDependencies {
			t.Run(job, func(t *testing.T) {
				c := NewCompiler()
				data := &WorkflowData{Jobs: map[string]any{
					job:       map[string]any{"runs-on": "ubuntu-latest"},
					"publish": map[string]any{"needs": []any{job}},
				}}
				depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
				assert.Contains(t, depends, job)
				assert.Contains(t, depends, "publish")
			})
		}
	})

	t.Run("experiment persistence does not imply an agent dependency", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{Jobs: map[string]any{
			"publish": map[string]any{"needs": []any{"push_experiments_state"}},
		}}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
		assert.Contains(t, depends, "publish")
	})

	t.Run("builtin job names are never added to depends", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Jobs: map[string]any{
				string(constants.ActivationJobName): map[string]any{
					"pre-steps": []any{},
				},
			},
		}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
		// activation should appear exactly once (from the activationJobCreated flag, not from the jobs map)
		count := 0
		for _, d := range depends {
			if d == string(constants.ActivationJobName) {
				count++
			}
		}
		assert.Equal(t, 1, count, "activation should appear exactly once in depends")
	})

	t.Run("job depending on both activation phases still runs before agent", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{Jobs: map[string]any{
			"prepare": map[string]any{"needs": []any{"pre_activation", "activation"}},
		}}
		depends, _ := c.standaloneSteps().buildMainJobDependencies(data, true)
		assert.Contains(t, depends, "prepare")
	})

	t.Run("engine env content is returned for builtin-reference warning use", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Engine: &EngineConfig{
				ID:  "copilot",
				Env: map[string]string{"FOO": "${{ needs.activation.outputs.model }}"},
			},
		}
		_, engineEnvContent := c.standaloneSteps().buildMainJobDependencies(data, false)
		assert.Contains(t, engineEnvContent, "needs.activation.outputs.model")
	})
}

func TestCompileCustomJobAfterRepoMemory(t *testing.T) {
	for _, needs := range []string{"push_repo_memory", "agent, push_repo_memory"} {
		t.Run(needs, func(t *testing.T) {
			workflow := fmt.Sprintf(`---
on:
  workflow_dispatch:
engine: copilot
permissions:
  contents: read
tools:
  repo-memory:
    branch-name: memory/demo
jobs:
  publish:
    needs: [%s]
    runs-on: ubuntu-latest
    steps:
      - run: echo "publish what the agent saved"
---
Write a note to repo memory.
`, needs)
			dir := t.TempDir()
			path := filepath.Join(dir, "demo.md")
			require.NoError(t, os.WriteFile(path, []byte(workflow), 0644))
			require.NoError(t, NewCompiler().CompileWorkflow(path))

			content, err := os.ReadFile(filepath.Join(dir, "demo.lock.yml"))
			require.NoError(t, err)
			var lock struct {
				Jobs map[string]struct {
					Needs any `yaml:"needs"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &lock))
			require.Contains(t, lock.Jobs, "agent")
			require.Contains(t, lock.Jobs, "publish")
			require.Contains(t, lock.Jobs, "push_repo_memory")
			assert.NotContains(t, lock.Jobs["agent"].Needs, "publish")
			assert.Contains(t, lock.Jobs["push_repo_memory"].Needs, "agent")
			expected := []any{"push_repo_memory"}
			if needs != "push_repo_memory" {
				expected = []any{"agent", "push_repo_memory"}
			}
			publishNeeds := lock.Jobs["publish"].Needs
			if single, ok := publishNeeds.(string); ok {
				publishNeeds = []any{single}
			}
			assert.Equal(t, expected, publishNeeds)
		})
	}
}

func TestGetJobsDependingOnAgent(t *testing.T) {
	jobs := map[string]any{
		"middle":   map[string]any{"needs": "agent"},
		"release":  map[string]any{"needs": []any{"middle", "prepare", "report"}},
		"report":   map[string]any{"needs": []string{"release"}},
		"prepare":  map[string]any{"needs": "activation"},
		"cycle_a":  map[string]any{"needs": "cycle_b"},
		"cycle_b":  map[string]any{"needs": "cycle_a"},
		"missing":  map[string]any{"needs": "unknown"},
		"no_needs": map[string]any{},
		"invalid":  "not a job",
	}
	assert.Equal(t, map[string]struct{}{
		"agent": {}, "middle": {}, "release": {}, "report": {},
	}, getJobsDependingOnAgent(jobs))
	assert.Equal(t, map[string]struct{}{"agent": {}}, getJobsDependingOnAgent(nil))
}

// TestBuildMainJobOutputs tests that the output map contains expected keys under various config.
func TestBuildMainJobOutputs(t *testing.T) {
	t.Run("PR checkout invalidation is distinct from ordinary checkout failure", func(t *testing.T) {
		data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, Permissions: permissions.NewContentsRead()}
		c := NewCompiler()
		outputs := c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data)
		assert.Equal(t, "${{ steps.checkout-pr.outputs.checkout_pr_invalidated || 'false' }}", outputs["checkout_pr_invalidated"])
		data.Checkout.Disabled = true
		assert.NotContains(t, c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data), "checkout_pr_invalidated")
	})
	t.Run("core outputs are always present", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}}
		outputs := c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data)
		require.NotNil(t, outputs)
		assert.Contains(t, outputs, "model")
		assert.Contains(t, outputs, "aic")
		assert.NotContains(t, outputs, "effective_tokens")
		assert.Contains(t, outputs, "setup-trace-id")
		assert.Contains(t, outputs, "invocation_cap_exceeded")
	})

	t.Run("firewall-disabled non-Copilot workflows use MCP gateway outputs", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Engine:  &EngineConfig{ID: "claude"},
			Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}},
		}
		outputs := c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data)
		assert.Equal(t, "${{ steps.parse-mcp-gateway.outputs.aic }}", outputs["aic"])
		assert.Equal(t, "${{ steps.parse-mcp-gateway.outputs.ambient_context }}", outputs["ambient_context"])
	})

	t.Run("safe-outputs fields added when SafeOutputs set", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{},
		}
		outputs := c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data)
		assert.Contains(t, outputs, "output")
		assert.Contains(t, outputs, "output_types")
		assert.Contains(t, outputs, "has_patch")
	})

	t.Run("safe-outputs fields absent when SafeOutputs is nil", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}}
		outputs := c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data)
		assert.NotContains(t, outputs, "output")
	})

	t.Run("cache memory restore outputs added per cache entry", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			Tools: &ToolsConfig{
				Memory: memory.Config{Cache: &CacheMemoryConfig{
					Caches: []CacheMemoryEntry{{Key: "k1"}, {Key: "k2"}},
				}},
			},
		}
		outputs := c.standaloneSteps().buildMainJobOutputs(c.engineBinding, data)
		assert.Contains(t, outputs, "cache_memory_restore_0_matched_key")
		assert.Contains(t, outputs, "cache_memory_restore_1_matched_key")
		assert.Contains(t, outputs, "cache_memory_restore_0_cache_hit")
	})
}

// TestBuildMainJobEnv tests job-level env var construction.
func TestBuildMainJobEnv(t *testing.T) {
	t.Run("nil env when no safe outputs, workflow ID, or UTC offset", func(t *testing.T) {
		c := NewCompiler()
		// Stub repo config to have no UTC offset so the test is hermetic.
		c.repoConfigLoaded = true
		c.repoConfig = &RepoConfig{}
		data := &WorkflowData{}
		env := c.standaloneSteps().buildMainJobEnv(data)
		assert.Nil(t, env)
	})

	t.Run("safe outputs triggers env initialisation with MCP_LOG_DIR", func(t *testing.T) {
		c := NewCompiler()
		c.repoConfigLoaded = true
		c.repoConfig = &RepoConfig{}
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{},
		}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		assert.Contains(t, env, "GH_AW_MCP_LOG_DIR")
		assert.Contains(t, env, "DEFAULT_BRANCH")
		assert.Equal(t, `""`, env["GH_AW_TARGET_REPO_SLUG"],
			"the gateway target repository placeholder must resolve outside trial mode")
	})

	t.Run("upload-assets sets asset env vars", func(t *testing.T) {
		c := NewCompiler()
		c.repoConfigLoaded = true
		c.repoConfig = &RepoConfig{}
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{
				UploadAssets: &UploadAssetsConfig{
					BranchName:  `assets/"quoted"`,
					MaxSizeKB:   500,
					AllowedExts: []string{".png", ".jpg"},
				},
			},
		}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		stepEnv := make(map[string]string)
		applySafeOutputEnvToMap(stepEnv, data, nil, trialPolicy{})
		for _, key := range []string{"GH_AW_ASSETS_BRANCH", "GH_AW_ASSETS_ALLOWED_EXTS"} {
			var decoded map[string]string
			require.NoError(t, yaml.Unmarshal([]byte("value: "+env[key]), &decoded))
			assert.Equal(t, stepEnv[key], decoded["value"])
		}
		assert.Equal(t, "500", env["GH_AW_ASSETS_MAX_SIZE_KB"])
	})

	t.Run("workflow ID sets GH_AW_WORKFLOW_ID_SANITIZED", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{WorkflowID: "my-workflow"}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		assert.NotEmpty(t, env["GH_AW_WORKFLOW_ID_SANITIZED"])
	})

	t.Run("engine version is available to all agent job steps", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Engine: &EngineConfig{Version: "${{ inputs.engine-version }}"},
		}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		assert.Equal(t, `"${{ inputs.engine-version }}"`, env["GH_AW_ENGINE_VERSION"])
	})

	t.Run("UTC offset from repo config sets GH_AW_PROJECT_UTC", func(t *testing.T) {
		c := NewCompiler()
		c.repoConfigLoaded = true
		c.repoConfig = &RepoConfig{UTC: "+05:30"}
		data := &WorkflowData{}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		assert.Contains(t, env["GH_AW_PROJECT_UTC"], "+05:30")
	})

	t.Run("playwright CLI mode sets PLAYWRIGHT_MCP_SANDBOX=false", func(t *testing.T) {
		c := NewCompiler()
		c.repoConfigLoaded = true
		c.repoConfig = &RepoConfig{}
		data := &WorkflowData{
			Tools: NewTools(map[string]any{
				"playwright": map[string]any{
					"mode": "cli",
				},
			}),
		}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		assert.Equal(t, "false", env["PLAYWRIGHT_MCP_SANDBOX"])
	})

	t.Run("safe-outputs with playwright CLI preserves PLAYWRIGHT_MCP_SANDBOX", func(t *testing.T) {
		c := NewCompiler()
		c.repoConfigLoaded = true
		c.repoConfig = &RepoConfig{}
		data := &WorkflowData{
			Tools: NewTools(map[string]any{
				"playwright": map[string]any{
					"mode": "cli",
				},
			}),
			SafeOutputs: &SafeOutputsConfig{},
		}
		env := c.standaloneSteps().buildMainJobEnv(data)
		require.NotNil(t, env)
		assert.Equal(t, "false", env["PLAYWRIGHT_MCP_SANDBOX"])
		assert.Equal(t, "${{ github.event.repository.default_branch }}", env["DEFAULT_BRANCH"])
	})
}

// TestBuildMainJobPermissions tests that permissions are built correctly.
func TestBuildMainJobPermissions(t *testing.T) {
	t.Run("inferred grants are local to the job", func(t *testing.T) {
		data := &WorkflowData{
			Permissions: permissions.NewContentsRead(),
			PreSteps:    testSteps(t, "pre-steps:\n- run: gh issue list"),
		}
		perms, err := NewCompiler().standaloneSteps().buildMainJobPermissions(data, false)
		require.NoError(t, err)
		level, ok := perms.Get(PermissionIssues)
		require.True(t, ok)
		assert.Equal(t, PermissionRead, level)
		_, ok = data.Permissions.Get(PermissionIssues)
		assert.False(t, ok)
	})

	t.Run("no scripts returns initial filtered permissions unchanged", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Permissions: permissions.NewContentsRead(),
		}
		perms, err := c.standaloneSteps().buildMainJobPermissions(data, false)
		require.NoError(t, err)
		assert.Contains(t, perms.RenderToYAML(), "contents")
	})

	t.Run("write gh command returns error", func(t *testing.T) {
		c := NewCompiler()
		// Use a pre-step containing a gh write command to trigger the guard.
		data := &WorkflowData{
			Permissions: permissions.NewContentsRead(),
			PreSteps:    testSteps(t, "pre-steps:\n- name: bad step\n  run: gh issue create --title oops"),
		}
		_, err := c.standaloneSteps().buildMainJobPermissions(data, false)
		require.Error(t, err)
		require.ErrorContains(t, err, "write operations are not permitted")
		require.ErrorContains(t, err, "gh issue create")
	})

	t.Run("explicit empty permissions block skips inference", func(t *testing.T) {
		c := NewCompiler()
		data := &WorkflowData{
			Permissions: permissions.NewEmpty(),
			PreSteps:    testSteps(t, "pre-steps:\n- name: read step\n  run: gh issue list"),
		}
		perms, err := c.standaloneSteps().buildMainJobPermissions(data, false)
		require.NoError(t, err)
		_, ok := perms.Get(PermissionIssues)
		assert.False(t, ok)
		assert.True(t, data.Permissions.IsExplicitEmpty())
	})

	t.Run("graders preserve declared permissions", func(t *testing.T) {
		c := NewCompiler()
		graders, err := ParseGradersFromFrontmatter(map[string]any{})
		require.NoError(t, err)
		data := &WorkflowData{Graders: *graders}
		data.Permissions = permissions.NewContentsRead()
		perms, err := c.standaloneSteps().buildMainJobPermissions(data, false)
		require.NoError(t, err)
		assert.NotContains(t, perms.RenderToYAML(), "actions: read")
		assert.Contains(t, perms.RenderToYAML(), "contents: read")
	})

	t.Run("graders allow explicit empty permissions", func(t *testing.T) {
		c := NewCompiler()
		graders, err := ParseGradersFromFrontmatter(map[string]any{})
		require.NoError(t, err)
		data := &WorkflowData{Graders: *graders}
		data.Permissions = permissions.NewEmpty()
		_, err = c.standaloneSteps().buildMainJobPermissions(data, false)
		require.NoError(t, err)
	})

	t.Run("disabled grader does not add actions read", func(t *testing.T) {
		c := NewCompiler()
		disabled := false
		graders, err := ParseGradersFromFrontmatter(map[string]any{})
		require.NoError(t, err)
		data := &WorkflowData{Graders: *graders}
		data.Permissions = permissions.NewContentsRead()
		data.Graders.Graders["loops"].Enabled = &disabled
		perms, err := c.standaloneSteps().buildMainJobPermissions(data, false)
		require.NoError(t, err)
		assert.NotContains(t, perms.RenderToYAML(), "actions: read")
	})
}

// TestWarnBuiltinJobEnvReferences tests warning emission for built-in job references in engine.env.
func TestWarnBuiltinJobEnvReferences(t *testing.T) {
	t.Run("warns when engine.env references a built-in job not in depends", func(t *testing.T) {
		c := NewCompiler()
		initial := c.BatchReport().WarningCount
		c.standaloneSteps().warnBuiltinJobEnvReferences([]string{}, "${{ needs.safe_outputs.outputs.foo }}")
		assert.Equal(t, initial+1, c.BatchReport().WarningCount)
	})

	t.Run("no warning when built-in is already a direct dependency", func(t *testing.T) {
		c := NewCompiler()
		initial := c.BatchReport().WarningCount
		c.standaloneSteps().warnBuiltinJobEnvReferences([]string{string(constants.ActivationJobName)}, "${{ needs.activation.outputs.model }}")
		assert.Equal(t, initial, c.BatchReport().WarningCount)
	})

	t.Run("no warning when engine env content is empty", func(t *testing.T) {
		c := NewCompiler()
		initial := c.BatchReport().WarningCount
		c.standaloneSteps().warnBuiltinJobEnvReferences([]string{}, "")
		assert.Equal(t, initial, c.BatchReport().WarningCount)
	})
}
