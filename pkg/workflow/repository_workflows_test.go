//go:build !integration

package workflow

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIssueTriageScheduledSafeOutputTargets(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	compiler := NewCompiler(WithVersion("integration"), WithWorkflowIdentifier("issue-triage-agent"), WithNoEmit(true))
	compiler.quiet = true
	data, err := compiler.ParseWorkflowFile(filepath.Join(".github", "workflows", "issue-triage-agent.md"))
	require.NoError(t, err)
	require.NotNil(t, data.SafeOutputs)
	require.NotNil(t, data.SafeOutputs.AddLabels)
	require.NotNil(t, data.SafeOutputs.AddComments)
	require.NotNil(t, data.SafeOutputs.AddLabels.PullRequests)
	require.False(t, *data.SafeOutputs.AddLabels.PullRequests)
	require.NotNil(t, data.SafeOutputs.AddComments.PullRequests)
	require.False(t, *data.SafeOutputs.AddComments.PullRequests)

	configJSON, err := generateSafeOutputsConfig(data, nil)
	require.NoError(t, err)
	var config map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	for _, handler := range []string{"add_labels", "add_comment"} {
		var handlerConfig map[string]any
		require.NoError(t, json.Unmarshal(config[handler], &handlerConfig))
		require.Equal(t, "*", handlerConfig["target"], "%s must support explicit issue targets without a triggering issue", handler)
		require.EqualValues(t, 5, handlerConfig["max"], "%s must support the same bounded triage batch", handler)
		require.NotContains(t, handlerConfig, "target-repo")
		require.NotContains(t, handlerConfig, "allowed_repos")
	}
	require.ElementsMatch(t,
		[]string{"bug", "feature", "enhancement", "documentation", "question", "help-wanted", "good-first-issue"},
		data.SafeOutputs.AddLabels.Allowed)
}

func TestRepositoryWorkflowsCompileWithoutEmitting(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	sources, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.md"))
	require.NoError(t, err)
	require.NotEmpty(t, sources, "should discover repository agentic workflows")

	for _, source := range sources {
		name := strings.TrimSuffix(filepath.Base(source), ".md")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compiler := NewCompiler(
				WithVersion("integration"),
				WithWorkflowIdentifier(name),
				WithNoEmit(true),
			)
			compiler.quiet = true

			require.NoError(t, compiler.CompileWorkflow(source), "repository workflow should compile without emitting lock files")
		})
	}
}

func TestWindowsGrowerProbePermissions(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	locks := make(map[string]string)
	for _, name := range []string{"windows", "windows-grower"} {
		compiler := NewCompiler(
			WithVersion("integration"),
			WithWorkflowIdentifier(name),
			WithNoEmit(true),
		)
		compiler.quiet = true
		path := filepath.Join(".github", "workflows", name+".md")
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		locks[name], err = compiler.CompileToYAML(data, path)
		require.NoError(t, err)
	}

	required := NewPermissions()
	for _, job := range lockJobs(t, locks["windows"]) {
		if permissions, ok := job["permissions"]; ok {
			required.Merge(NewPermissionsParserFromValue(permissions).ToPermissions())
		}
	}
	require.NotEmpty(t, required.RenderToYAML(), "the Windows callee must declare job permissions")

	grower := lockJobs(t, locks["windows-grower"])
	probe, exists := grower["windows_probe"]
	require.True(t, exists)
	require.Equal(t, "./.github/workflows/windows.lock.yml", probe["uses"])
	require.Equal(t, []string{"activation"}, parseNeedsField(probe["needs"]))
	require.Equal(t, "inherit", probe["secrets"])
	require.Equal(t, required.RenderToYAML(), NewPermissionsParserFromValue(probe["permissions"]).ToPermissions().RenderToYAML(),
		"the reusable caller must grant exactly the union of the callee's job permissions")

	require.Contains(t, extractJobSection(locks["windows-grower"], "windows_probe"), "    "+required.RenderToYAML(),
		"reusable calls must retain their job-scoped permissions in the emitted workflow")

	agent, exists := grower["agent"]
	require.True(t, exists)
	agentPermissions := NewPermissionsParserFromValue(agent["permissions"]).ToPermissions()
	require.Equal(t, map[PermissionScope]PermissionLevel{
		PermissionActions:         PermissionRead,
		PermissionContents:        PermissionRead,
		PermissionCopilotRequests: PermissionWrite,
		PermissionIssues:          PermissionRead,
	}, agentPermissions.Permissions,
		"probe permissions must not broaden the OpenAI-backed grower agent's token")
}
