//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func newActivationStepsTestCompiler(version string) *jobBuilder {
	if version == "" {
		version = "dev"
	}
	compiler := newJobBuilderCompiler(WithVersion(version))
	compiler.settings.actionMode = ActionModeDev
	return compiler
}

func newActivationStepsTestContext(data *WorkflowData) (*activationJobBuildContext, *WorkflowData) {
	if data == nil {
		data = &WorkflowData{}
	}
	return &activationJobBuildContext{
		inputs:       NewCompiler().standaloneSteps().builderInputs(),
		lockFilename: "test.lock.yml",
		outputs:      map[string]string{},
	}, data
}

func TestActivationStepsAddReactionStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds reaction step", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes}},
			},
		})
		ctx.hasReaction = true
		ctx.reactionIssues = true

		engine, err := compiler.engines.getAgenticEngine("copilot")
		require.NoError(t, err)
		ctx.engine = engine
		require.NoError(t, compiler.addActivationFeedbackAndValidationSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Add eyes reaction for immediate feedback")
		assert.Contains(t, steps, "id: react")
		assert.Contains(t, steps, "uses: actions/github-script")
		assert.Contains(t, steps, "GH_AW_REACTION: \"eyes\"")
		assert.Contains(t, steps, "github-token: ${{ secrets.GITHUB_TOKEN }}")
		assert.Contains(t, steps, "add_reaction.cjs")
	})

	t.Run("skips when reaction is disabled", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes}},
			},
		})

		engine, err := compiler.engines.getAgenticEngine("copilot")
		require.NoError(t, err)
		ctx.engine = engine
		require.NoError(t, compiler.addActivationFeedbackAndValidationSteps(data, ctx))

		assert.NotContains(t, activationTestSteps(ctx), "id: react")
	})
}

func TestActivationStepsAddSecretValidationStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")
	engine, err := compiler.engines.getAgenticEngine("copilot")
	require.NoError(t, err)

	ctx, data := newActivationStepsTestContext(&WorkflowData{Engine: &EngineConfig{ID: "copilot"}})
	ctx.engine = engine

	addActivationSecretValidationStep(data, ctx)

	steps := activationTestSteps(ctx)
	assert.Contains(t, steps, "id: validate-secret")
	assert.Contains(t, steps, "validate_multi_secret.sh")
	assert.Equal(t, "${{ steps.validate-secret.outputs.verification_result }}", ctx.outputs["secret_verification_result"])
}

type externalSecretValidator struct{ *CopilotEngine }

func (externalSecretValidator) GetSecretValidationStep(*WorkflowData) GitHubActionStep {
	return GitHubActionStep{"      - name: Validate external credential", "        id: validate-secret", "        run: true"}
}

func TestActivationUsesExternalSecretValidationOverride(t *testing.T) {
	ctx, data := newActivationStepsTestContext(&WorkflowData{Environment: "production"})
	ctx.engine = externalSecretValidator{NewCopilotEngine()}
	require.True(t, EngineHasValidateSecretStep(ctx.engine, data))
	addActivationSecretValidationStep(data, ctx)
	assert.Contains(t, strings.Join(ctx.steps, ""), "Validate external credential")
	assert.Empty(t, ctx.stepSlots)
}

func TestActivationStepsAddSafeOutputSecretValidationSteps(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")
	engine, err := compiler.engines.getAgenticEngine("copilot")
	require.NoError(t, err)

	ctx, data := newActivationStepsTestContext(&WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{},
		},
	})
	ctx.engine = engine

	addActivationSecretValidationStep(data, ctx)

	steps := activationTestSteps(ctx)
	assert.NotContains(t, steps, "JIRA_USER_EMAIL")
	assert.NotContains(t, steps, "JIRA_API_TOKEN")
	assert.NotContains(t, steps, "LINEAR_API_KEY")
	assert.NotContains(t, steps, "LINEAR_TEAM_ID")
	assert.NotContains(t, steps, "AZURE_DEVOPS_EXT_PAT")
	assert.NotContains(t, steps, "'Jira safe outputs'")
	assert.NotContains(t, steps, "'Linear safe outputs'")
	assert.NotContains(t, steps, "'Azure DevOps safe outputs'")
	assert.NotContains(t, ctx.outputs["secret_verification_result"], "steps.validate-safe-output-secret-")
}

func TestActivationStepsAddOAuthTokenCheckStep(t *testing.T) {

	t.Run("uses default copilot token secret", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		ctx.addGenerated(activationOAuthTokenCheckStep(data.Permissions.HasCopilotRequestsWrite(), getEngineEnvOverrides(workflowEngineSettings(data))))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Check for OAuth tokens")
		assert.Contains(t, steps, "id: check-oauth-tokens")
		assert.Contains(t, steps, "check_oauth_tokens.sh")
		assert.Contains(t, steps, constants.CopilotGitHubToken+": ${{ secrets."+constants.CopilotGitHubToken+" }}")
		assert.Contains(t, steps, constants.EnvVarGitHubToken+": ${{ secrets."+constants.EnvVarGitHubToken+" }}")
		assert.Contains(t, steps, constants.EnvVarGitHubMCPServerToken+": ${{ secrets."+constants.EnvVarGitHubMCPServerToken+" }}")
	})

	t.Run("uses engine env override for copilot token", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Engine: &EngineConfig{
				Env: map[string]string{
					constants.CopilotGitHubToken: "${{ secrets.CUSTOM_COPILOT_TOKEN }}",
				},
			},
		})

		ctx.addGenerated(activationOAuthTokenCheckStep(data.Permissions.HasCopilotRequestsWrite(), getEngineEnvOverrides(workflowEngineSettings(data))))

		assert.Contains(t, activationTestSteps(ctx), constants.CopilotGitHubToken+": ${{ secrets.CUSTOM_COPILOT_TOKEN }}")
	})

	t.Run("omits COPILOT_GITHUB_TOKEN when copilot-requests write permission is set", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Permissions: permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionCopilotRequests: PermissionWrite}),
		})

		ctx.addGenerated(activationOAuthTokenCheckStep(data.Permissions.HasCopilotRequestsWrite(), getEngineEnvOverrides(workflowEngineSettings(data))))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Check for OAuth tokens")
		assert.NotContains(t, steps, constants.CopilotGitHubToken)
		assert.Contains(t, steps, constants.EnvVarGitHubToken+": ${{ secrets."+constants.EnvVarGitHubToken+" }}")
		assert.Contains(t, steps, constants.EnvVarGitHubMCPServerToken+": ${{ secrets."+constants.EnvVarGitHubMCPServerToken+" }}")
	})
}

func TestActivationStepsAddCrossRepoGuidanceStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds workflow_call guidance", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{YAML: "\"on\":\n  workflow_call:\n"},
		})

		engine, err := compiler.engines.getAgenticEngine("copilot")
		require.NoError(t, err)
		ctx.engine = engine
		require.NoError(t, compiler.addActivationFeedbackAndValidationSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Print cross-repo setup guidance")
		assert.Contains(t, steps, "resolve-host-repo.outputs.target_repo != github.repository")
		assert.Contains(t, steps, "cross-repo workflow_call")
	})

	t.Run("skips for inlined imports", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{YAML: "\"on\":\n  workflow_call:\n"},
			Prompt:   PromptConfig{InlinedImports: true},
		})

		engine, err := compiler.engines.getAgenticEngine("copilot")
		require.NoError(t, err)
		ctx.engine = engine
		require.NoError(t, compiler.addActivationFeedbackAndValidationSteps(data, ctx))

		assert.NotContains(t, activationTestSteps(ctx), "Print cross-repo setup guidance")
	})
}

func TestActivationStepsAddRepositoryAndOutputSteps(t *testing.T) {
	t.Run("adds repository and output steps", func(t *testing.T) {
		originalIsRelease := isReleaseBuild
		isReleaseBuild = true
		t.Cleanup(func() { isReleaseBuild = originalIsRelease })

		compiler := newActivationStepsTestCompiler("v1.2.3")
		data := &WorkflowData{Permissions: permissions.NewContentsRead()}
		ctx := newActivationBuildContext(data.Triggers, false, "", "test.lock.yml")
		ctx.inputs = compiler.builderInputs()

		err := compiler.addActivationRepositoryAndOutputSteps(data, ctx)

		require.NoError(t, err)
		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Checkout base repository snapshot")
		assert.Contains(t, steps, "Check workflow lock file")
		assert.Contains(t, steps, "Check compile-agentic version")
		assert.Equal(t, `""`, ctx.outputs["comment_id"])
		assert.Equal(t, `""`, ctx.outputs["comment_repo"])
	})

	t.Run("returns text output errors", func(t *testing.T) {
		compiler := newActivationStepsTestCompiler("")
		data := &WorkflowData{
			NeedsTextOutput: true,
			Model:           "/bad-provider",
			Engine: &EngineConfig{
				ID: "pi",
			},
		}
		ctx := newActivationBuildContext(data.Triggers, false, "", "test.lock.yml")
		ctx.inputs = compiler.builderInputs()

		err := compiler.addActivationRepositoryAndOutputSteps(data, ctx)

		require.Error(t, err)
	})
}

func TestActivationStepsAddCheckoutAndBaseRestoreStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds checkout and save-base steps", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{Permissions: permissions.NewContentsRead()})

		compiler.addActivationCheckoutAndBaseRestoreStep(data, ctx)

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Checkout base repository snapshot")
		assert.Contains(t, steps, "Save agent config folders for base branch restoration")
		assert.Contains(t, steps, "save_base_github_folders.sh")
		assert.NotContains(t, steps, "GH_AW_STAGE_COPILOT_SDK_AGENTS")
	})

	t.Run("stages SDK agents even when the PR checkout is disabled", func(t *testing.T) {
		prCheckout := false
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{YAML: "on:\n  pull_request:\n  workflow_call:\n"},
			Engine:   &EngineConfig{ID: "copilot", CopilotSDK: true},
			Prompt:   PromptConfig{InlinedImports: true},
			Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{PullRequest: &prCheckout}}},
		})

		compiler.addActivationCheckoutAndBaseRestoreStep(data, ctx)

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "repository: ${{ steps.resolve-host-repo.outputs.target_repo }}")
		assert.Contains(t, steps, "steps.resolve-host-repo.outputs.target_repo == github.repository && "+pullRequestBaseSHAExpression)
		assert.Contains(t, steps, `GH_AW_STAGE_COPILOT_SDK_AGENTS: "true"`)
	})

	t.Run("SDK staging uses the callee ref when activation-context is current", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				YAML: "on:\n  pull_request:\n  workflow_call:\n",
				ActivationChecks: activationchecks.Config{
					ActivationContext: activationchecks.ActivationContextCurrent,
				},
			},
			Engine: &EngineConfig{ID: "copilot", CopilotSDK: true},
			Prompt: PromptConfig{InlinedImports: true},
		})

		compiler.addActivationCheckoutAndBaseRestoreStep(data, ctx)

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "ref: ${{ steps.resolve-host-repo.outputs.target_checkout_ref }}")
		assert.NotContains(t, steps, pullRequestBaseSHAExpression)
	})

	t.Run("skips when checkout is disabled by action tag", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{
				"action-tag": "v1.2.3",
			}},
		})

		compiler.addActivationCheckoutAndBaseRestoreStep(data, ctx)

		assert.NotContains(t, activationTestSteps(ctx), "Checkout base repository snapshot")
	})
}

func TestActivationStepsAddLockFileStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds stale lock step", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationChecks: activationchecks.Config{
					StaleCheck: activationchecks.StaleCheckFull,
				},
				ActivationCredentials: activationcredentials.Config{GitHubToken: "${{ secrets.CUSTOM_TOKEN }}"},
			},
		})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Check workflow lock file")
		assert.Contains(t, steps, "id: check-lock-file")
		assert.Contains(t, steps, "GH_AW_WORKFLOW_FILE: \"test.lock.yml\"")
		assert.Contains(t, steps, "GH_AW_STALE_CHECK_FULL: \"true\"")
		assert.Contains(t, steps, "github-token: ${{ secrets.CUSTOM_TOKEN }}")
		assert.Contains(t, steps, "check_workflow_timestamp_api.cjs")
	})

	t.Run("skips when stale check is disabled", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationChecks: activationchecks.Config{
					StaleCheck: activationchecks.StaleCheckDisabled,
				},
			},
		})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		assert.NotContains(t, activationTestSteps(ctx), "id: check-lock-file")
	})
}

func TestActivationStepsAddVersionCheckStep(t *testing.T) {
	t.Run("adds version check for release builds", func(t *testing.T) {
		originalIsRelease := isReleaseBuild
		isReleaseBuild = true
		t.Cleanup(func() { isReleaseBuild = originalIsRelease })

		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Check compile-agentic version")
		assert.Contains(t, steps, "GH_AW_COMPILED_VERSION: \"v1.2.3\"")
		assert.Contains(t, steps, "GH_AW_HAS_SAFE_OUTPUTS: \"false\"")
		assert.Contains(t, steps, "GH_AW_BLOCKED_VERSION_REPORT_AS_ISSUE: \"true\"")
		assert.Contains(t, steps, "GH_AW_WORKFLOW_NAME: \"\"")
		assert.Contains(t, steps, "check_version_updates.cjs")
	})

	t.Run("disables blocked version issue reporting when failure issues are disabled", func(t *testing.T) {
		originalIsRelease := isReleaseBuild
		isReleaseBuild = true
		t.Cleanup(func() { isReleaseBuild = originalIsRelease })

		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			SafeOutputs: &SafeOutputsConfig{ReportFailureAsIssue: templatableBoolPtr("false")},
		})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "GH_AW_BLOCKED_VERSION_REPORT_AS_ISSUE: \"false\"")
		assert.Contains(t, steps, "GH_AW_HAS_SAFE_OUTPUTS: \"true\"")
	})

	t.Run("disables blocked version issue reporting when on.report-blocked-version is false", func(t *testing.T) {
		originalIsRelease := isReleaseBuild
		isReleaseBuild = true
		t.Cleanup(func() { isReleaseBuild = originalIsRelease })

		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationChecks: activationchecks.Config{
					ReportBlockedVersionDisabled: true,
				},
			},
		})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "GH_AW_BLOCKED_VERSION_REPORT_AS_ISSUE: \"false\"")
	})

	t.Run("report-blocked-version: false overrides a templated report-failure-as-issue value", func(t *testing.T) {
		originalIsRelease := isReleaseBuild
		isReleaseBuild = true
		t.Cleanup(func() { isReleaseBuild = originalIsRelease })

		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationChecks: activationchecks.Config{
					ReportBlockedVersionDisabled: true,
				},
			},
			SafeOutputs: &SafeOutputsConfig{ReportFailureAsIssue: templatableBoolPtr("${{ inputs.report-failure-as-issue }}")},
		})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "GH_AW_BLOCKED_VERSION_REPORT_AS_ISSUE: \"false\"")
	})

	t.Run("skips version check for dev builds", func(t *testing.T) {
		compiler := newActivationStepsTestCompiler("dev")
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		assert.NotContains(t, activationTestSteps(ctx), "Check compile-agentic version")
	})
}

func TestActivationBlockedVersionIssuePermissions(t *testing.T) {
	originalIsRelease := isReleaseBuild
	isReleaseBuild = true
	t.Cleanup(func() { isReleaseBuild = originalIsRelease })

	t.Run("adds issues write for released compiler version checks", func(t *testing.T) {
		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		permissions, err := compiler.buildActivationPermissions(data, ctx)

		require.NoError(t, err)
		assert.Contains(t, permissions.RenderToYAML(), "issues: write")
	})

	t.Run("omits issues write when failure issue reporting is disabled", func(t *testing.T) {
		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			SafeOutputs: &SafeOutputsConfig{ReportFailureAsIssue: templatableBoolPtr("false")},
		})

		permissions, err := compiler.buildActivationPermissions(data, ctx)

		require.NoError(t, err)
		assert.NotContains(t, permissions.RenderToYAML(), "issues: write")
	})

	t.Run("omits issues write when on.report-blocked-version is false", func(t *testing.T) {
		compiler := newActivationStepsTestCompiler("v1.2.3")
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationChecks: activationchecks.Config{
					ReportBlockedVersionDisabled: true,
				},
			},
		})

		permissions, err := compiler.buildActivationPermissions(data, ctx)

		require.NoError(t, err)
		assert.NotContains(t, permissions.RenderToYAML(), "issues: write")
	})
}

func TestActivationStepsAddSkillInstallSteps(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds skill install steps", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Engine: &EngineConfig{ID: "claude"},
			Skills: testSkills("githubnext/skills@deadbeef"),
		})

		generated, err := compiler.jobRefs().activationSkillInstallSteps(data, ctx)
		require.NoError(t, err)
		ctx.addGenerated(generated...)

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Upgrade gh CLI for frontmatter skills")
		assert.Contains(t, steps, "Install frontmatter skill: githubnext/skills")
		assert.Contains(t, steps, "GH_AW_INFO_ENGINE_ID: \"claude\"")
		assert.Contains(t, steps, "GH_AW_GH_SKILL_AGENT_NAME: \"claude-code\"")
		assert.Contains(t, steps, "GH_AW_FRONTMATTER_SKILLS: \"githubnext/skills@deadbeef\"")
		assert.Contains(t, steps, "collect_skill_install_failures.cjs")
		assert.Equal(t, "${{ steps.collect-skill-install-failures.outputs.failure_count || '0' }}", ctx.outputs["skill_install_failure_count"])
		assert.Equal(t, "${{ steps.collect-skill-install-failures.outputs.errors || '' }}", ctx.outputs["skill_install_errors"])
	})

	t.Run("skips when no skills are configured", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		generated, err := compiler.jobRefs().activationSkillInstallSteps(data, ctx)
		require.NoError(t, err)
		ctx.addGenerated(generated...)

		assert.NotContains(t, activationTestSteps(ctx), "Install frontmatter skill")
		assert.Empty(t, ctx.outputs)
	})

	t.Run("gates the upgrade unless a declaration is unconditional", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			refs []skills.Reference
			want string
		}{
			{"all gated", []skills.Reference{{Skill: "skills/a", Enabled: &skills.Condition{Op: "false"}}, {Skill: "skills/b", Enabled: &skills.Condition{Op: "true"}}}, "        if: steps.resolve-skills.outputs.skill_1 == 'true' || steps.resolve-skills.outputs.skill_2 == 'true'\n"},
			{"one unconditional", []skills.Reference{{Skill: "skills/a", Enabled: &skills.Condition{Op: "false"}}, {Skill: "skills/b"}}, "        run:"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				ctx, data := newActivationStepsTestContext(&WorkflowData{Skills: skills.Config{References: tt.refs}})
				generated, err := compiler.jobRefs().activationSkillInstallSteps(data, ctx)
				require.NoError(t, err)
				ctx.addGenerated(generated...)
				assert.Contains(t, activationTestSteps(ctx), "- name: Upgrade gh CLI for frontmatter skills\n"+tt.want)
			})
		}
	})
}

func TestActivationStepsAddTextOutputStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds text output step", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			NeedsTextOutput: true,
			Triggers:        TriggerSummary{TriggerAccess: triggeraccess.Config{Bots: []string{"dependabot[bot]"}}},
			Engine:          &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				AllowedDomains: []string{"docs.example.com"},
			},
		})

		err := compiler.addActivationTextOutputStep(data, ctx)

		require.NoError(t, err)
		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Compute current body text")
		assert.Contains(t, steps, "id: sanitized")
		assert.Contains(t, steps, "GH_AW_ALLOWED_BOTS: \"dependabot[bot]\"")
		assert.Contains(t, steps, "GH_AW_ALLOWED_DOMAINS:")
		assert.Contains(t, steps, "docs.example.com")
		assert.Contains(t, steps, "github.com")
		assert.Contains(t, steps, "localhost")
		assert.Contains(t, steps, "compute_text.cjs")
		assert.Equal(t, "${{ steps.sanitized.outputs.text }}", ctx.outputs["text"])
		assert.Equal(t, "${{ steps.sanitized.outputs.title }}", ctx.outputs["title"])
		assert.Equal(t, "${{ steps.sanitized.outputs.body }}", ctx.outputs["body"])
	})

	t.Run("skips when text output is not needed", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		err := compiler.addActivationTextOutputStep(data, ctx)

		require.NoError(t, err)
		assert.NotContains(t, activationTestSteps(ctx), "id: sanitized")
	})

	t.Run("returns sanitization errors", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			NeedsTextOutput: true,
			Model:           "/bad-provider",
			Engine: &EngineConfig{
				ID: "pi",
			},
		})

		err := compiler.addActivationTextOutputStep(data, ctx)

		require.Error(t, err)
	})
}

func TestActivationStepsComputeActivationSanitizationDomains(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("uses expanded allowed domains when configured", func(t *testing.T) {
		domains, err := compiler.computeActivationSanitizationDomains(&WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			SafeOutputs: &SafeOutputsConfig{
				AllowedDomains: []string{"docs.example.com"},
			},
		})

		require.NoError(t, err)
		assert.Contains(t, domains, "docs.example.com")
		assert.Contains(t, domains, "github.com")
		assert.Contains(t, domains, "localhost")
	})

	t.Run("uses base allowed domains when safe outputs are absent", func(t *testing.T) {
		domains, err := compiler.computeActivationSanitizationDomains(&WorkflowData{
			Engine:  &EngineConfig{ID: "copilot"},
			Network: NetworkPermissions{Allowed: []string{"copilot"}},
		})

		require.NoError(t, err)
		assert.Contains(t, domains, "api.github.com")
	})

	t.Run("returns errors for malformed models", func(t *testing.T) {
		_, err := compiler.computeActivationSanitizationDomains(&WorkflowData{
			Model: "/bad-provider",
			Engine: &EngineConfig{
				ID: "pi",
			},
		})

		require.Error(t, err)
	})
}

func TestActivationStepsAddStatusCommentStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds status comment step", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			DisplayName: "test-workflow",
			Emoji:       "🤖",
			TrackerID:   "tracker-1234",
			Triggers: TriggerSummary{
				ActivationFeedback: activationfeedback.Config{
					StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
					LockForAgent:  true,
				},
			},
			SafeOutputs: &SafeOutputsConfig{
				Messages: &SafeOutputMessagesConfig{
					RunStarted: "started",
				},
			},
		})
		ctx.hasStatusComment = true

		err := compiler.addActivationRepositoryAndOutputSteps(data, ctx)

		require.NoError(t, err)
		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Add comment with workflow run link")
		assert.Contains(t, steps, "id: add-comment")
		assert.Contains(t, steps, "GH_AW_WORKFLOW_NAME: \"test-workflow\"")
		assert.Contains(t, steps, "GH_AW_WORKFLOW_EMOJI: \"🤖\"")
		assert.Contains(t, steps, "GH_AW_TRACKER_ID: \"tracker-1234\"")
		assert.Contains(t, steps, "GH_AW_LOCK_FOR_AGENT: \"true\"")
		assert.Contains(t, steps, "GH_AW_SAFE_OUTPUT_MESSAGES:")
		assert.Contains(t, steps, "started")
		assert.Contains(t, steps, "add_workflow_run_comment.cjs")
		assert.NotContains(t, steps, "github-token:")
		assert.Equal(t, "${{ steps.add-comment.outputs.comment-id }}", ctx.outputs["comment_id"])
		assert.Equal(t, "${{ steps.add-comment.outputs.comment-url }}", ctx.outputs["comment_url"])
		assert.Equal(t, "${{ steps.add-comment.outputs.comment-repo }}", ctx.outputs["comment_repo"])
	})

	t.Run("skips when status comments are disabled", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationFeedback: activationfeedback.Config{
					StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentDisabled},
				},
			},
		})

		err := compiler.addActivationRepositoryAndOutputSteps(data, ctx)

		require.NoError(t, err)
		assert.NotContains(t, activationTestSteps(ctx), "id: add-comment")
	})
}

func TestActivationStepsAddSafeOutputMessagesEnv(t *testing.T) {
	t.Run("keeps author text in one environment value", func(t *testing.T) {
		const name = "Report: \"ready\" #2\n  run: not a step"
		ctx, data := newActivationStepsTestContext(&WorkflowData{DisplayName: name})
		step, err := ctx.statusCommentStep(data, "actions/github-script@v9")
		require.NoError(t, err)
		steps := testSteps(t, renderedSharedStep(step))
		require.Len(t, steps, 1)
		assert.Equal(t, map[string]any{"GH_AW_WORKFLOW_NAME": name}, steps[0]["env"])
	})

	t.Run("adds serialized messages env with message value", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			SafeOutputs: &SafeOutputsConfig{
				Messages: &SafeOutputMessagesConfig{
					RunFailure: "failed",
				},
			},
		})

		action := actions.ActionStep{Uses: "owner/action@v1"}
		require.NoError(t, setActivationMessages(&action, data.SafeOutputs))
		ctx.addGenerated(action)

		combined := activationTestSteps(ctx)
		assert.Contains(t, combined, "GH_AW_SAFE_OUTPUT_MESSAGES:")
		assert.Contains(t, combined, "failed")
	})

	t.Run("skips when messages are absent", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		action := actions.ActionStep{Uses: "owner/action@v1"}
		require.NoError(t, setActivationMessages(&action, data.SafeOutputs))
		ctx.addGenerated(action)

		assert.NotContains(t, activationTestSteps(ctx), "GH_AW_SAFE_OUTPUT_MESSAGES")
	})
}

func TestActivationStepsAddIssueLockStep(t *testing.T) {
	compiler := newActivationStepsTestCompiler("")

	t.Run("adds issue lock step", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{
			Triggers: TriggerSummary{
				ActivationFeedback: activationfeedback.Config{
					Reaction:     activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
					LockForAgent: true,
				},
			},
		})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		steps := activationTestSteps(ctx)
		assert.Contains(t, steps, "Lock issue for agentic workflow")
		assert.Contains(t, steps, "id: lock-issue")
		assert.Contains(t, steps, "lock-issue.cjs")
		assert.Equal(t, "${{ steps.lock-issue.outputs.locked }}", ctx.outputs["issue_locked"])
	})

	t.Run("skips when lock-for-agent is disabled", func(t *testing.T) {
		ctx, data := newActivationStepsTestContext(&WorkflowData{})

		require.NoError(t, compiler.addActivationRepositoryAndOutputSteps(data, ctx))

		assert.NotContains(t, activationTestSteps(ctx), "id: lock-issue")
	})
}

func TestActivationStepsEnsureActivationCommentOutputs(t *testing.T) {
	t.Run("adds missing outputs", func(t *testing.T) {
		ctx, _ := newActivationStepsTestContext(&WorkflowData{})

		ensureActivationCommentOutputs(ctx)

		assert.Equal(t, `""`, ctx.outputs["comment_id"])
		assert.Equal(t, `""`, ctx.outputs["comment_repo"])
	})

	t.Run("preserves existing outputs", func(t *testing.T) {
		ctx, _ := newActivationStepsTestContext(&WorkflowData{})
		ctx.outputs["comment_id"] = "existing-id"
		ctx.outputs["comment_repo"] = "existing-repo"

		ensureActivationCommentOutputs(ctx)

		assert.Equal(t, "existing-id", ctx.outputs["comment_id"])
		assert.Equal(t, "existing-repo", ctx.outputs["comment_repo"])
	})
}

func activationTestSteps(ctx *activationJobBuildContext) string {
	return strings.Join(testPrepared(preparedJobSteps{steps: ctx.steps, stepSlots: ctx.stepSlots}), "")
}
