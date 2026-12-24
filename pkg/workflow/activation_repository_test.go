//go:build !integration

package workflow

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActivationRepositoryFallbackResolution(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required for repository expression resolution tests")
	}
	jsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd, err := nodejs.Command(ctx, nodejstest.Fixture(t, "activation_repository_activation_repository_fallback_resolution.cjs"), activationTargetRepoExpr, activationTargetRepoNameExpr)
	require.NoError(t, err)
	cmd.Dir = jsDir
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func TestMainCheckoutUsesExportedHostRepository(t *testing.T) {
	for _, inlined := range []bool{false, true} {
		t.Run(map[bool]string{false: "host imports", true: "inlined imports"}[inlined], func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			data := &WorkflowData{
				DisplayName: "repository-checkout",
				Triggers:    TriggerSummary{YAML: "on:\n  workflow_call:\n"},
				Prompt:      PromptConfig{InlinedImports: inlined},
				Engine:      &EngineConfig{ID: "copilot"},
			}
			activation, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
			require.NoError(t, err)

			var steps strings.Builder
			manager, _, err := compiler.generateInitialAndCheckoutSteps(new(agentResult), new(appTokenOrigins), &steps, data, data.PreSteps, nil)
			require.NoError(t, err)
			if inlined {
				assert.NotContains(t, activation.Outputs, "target_repo")
				assert.Empty(t, manager.GetCrossRepoTargetRepo())
				return
			}

			require.Equal(t, "${{ steps.resolve-host-repo.outputs.target_repo }}", activation.Outputs["target_repo"])
			assert.Contains(t, strings.Join(activation.stepFragments(), ""), "JOB_WORKFLOW_REPOSITORY: ${{ job.workflow_repository }}")
			checkout := strings.Join(manager.GenerateGitHubFolderCheckoutStep(manager.GetCrossRepoTargetRepo(), "", "", compiler.getActionPin), "")
			assert.Contains(t, checkout, "repository: ${{ needs.activation.outputs.target_repo }}")
			assert.NotContains(t, checkout, "|| github.repository")
			assert.Contains(t, checkout, "persist-credentials: false")
		})
	}
}

func TestInlinedWorkflowCallRepositoryFallbacks(t *testing.T) {
	compiler := newJobBuilderCompiler()

	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
	data := &WorkflowData{
		DisplayName: "inlined-repository-fallbacks",
		Triggers:    TriggerSummary{YAML: "on:\n  workflow_call:\n"},
		Prompt:      PromptConfig{InlinedImports: true},
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp:        app,
			AddComments:      &AddCommentsConfig{},
			CreateIssues:     &CreateIssuesConfig{},
			DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}},
			Mentions:         &MentionsConfig{GitHubApp: app},
		},
	}
	activation, _, err := compiler.buildActivationJob(data, false, "", "test.lock.yml")
	require.NoError(t, err)
	require.NotContains(t, activation.Outputs, "target_repo")
	require.NotContains(t, activation.Outputs, "target_repo_name")

	safeOutputs, _, err := compiler.buildConsolidatedSafeOutputsJob(data, string(constants.AgentJobName), "test.md")
	require.NoError(t, err)
	conclusion, err := compiler.buildConclusionJob(data, string(constants.AgentJobName), nil)
	require.NoError(t, err)
	data.SafeOutputs.UploadAssets = &UploadAssetsConfig{}
	output, err := compiler.assembleUploadAssetsJob(compiler.outputInputs(compiler.settings.markdownPath), data, string(constants.AgentJobName), false)
	data.SafeOutputs.UploadAssets = nil
	require.NoError(t, err)

	for name, steps := range map[string][]string{
		"safe outputs": safeOutputs.stepFragments(),
		"conclusion":   conclusion.stepFragments(),
		"output job":   output.stepFragments(),
		"mentions":     standaloneCheckoutMints(compiler.addAppTokenMintingSteps(new(appTokenOrigins), data)),
	} {
		t.Run(name, func(t *testing.T) {
			generated := strings.Join(steps, "")
			assert.Contains(t, generated, "GH_AW_TARGET_REPOSITORY: "+activationTargetRepoExpr)
			assert.Contains(t, generated, "repositories: "+activationTargetRepoNameExpr)
		})
	}

	var configSteps []string
	compiler.addHandlerManagerConfigEnvVar(&configSteps, data)
	config := extractHandlerConfig(t, strings.Join(configSteps, ""))
	assert.Equal(t, activationTargetRepoExpr, config["dispatch_workflow"]["target-repo"])
}
