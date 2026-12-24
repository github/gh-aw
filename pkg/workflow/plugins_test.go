//go:build !integration

package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPluginSHA = "1f181b37d3fe5862ab590648f25a292e345b5de6"

func testPlugins(specs ...string) plugins.Config {
	var config plugins.Config
	for _, spec := range specs {
		config.References = append(config.References, plugins.Reference{Plugin: spec})
	}
	return config
}

func TestPluginEngineCapabilities(t *testing.T) {
	for _, engine := range []CodingAgentEngine{
		NewCopilotEngine(),
		NewClaudeEngine(),
		NewCodexEngine(),
	} {
		assert.True(t, engine.GetCapabilities().Plugins, "engine %s should support plugins", engine.GetID())
		_, implementsInstaller := any(engine).(PluginInstallationProvider)
		assert.True(t, implementsInstaller, "engine %s should implement PluginInstallationProvider", engine.GetID())
	}

	assert.False(t, NewGeminiEngine().GetCapabilities().Plugins)
}

func TestPluginsEmitExperimentalWarning(t *testing.T) {
	expectedMessage := "Using experimental feature: plugins"

	for _, test := range []struct {
		name          string
		plugins       []string
		expectWarning bool
	}{
		{name: "plugins declared", plugins: []string{"octo-org/agent-plugin@" + testPluginSHA}, expectWarning: true},
		{name: "no plugins declared", expectWarning: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler := NewCompiler(WithVersion("dev"))
			compiler.batchMode = true
			emitExperimentalFeatureWarnings(&compiler.report, compiler.batchMode, &WorkflowData{Plugins: testPlugins(test.plugins...)})

			if test.expectWarning {
				assert.Equal(t, 1, compiler.BatchReport().FeatureUsage[expectedMessage])
				assert.Positive(t, compiler.BatchReport().WarningCount)
				return
			}
			assert.Zero(t, compiler.BatchReport().FeatureUsage[expectedMessage])
		})
	}
}

func TestCompileWorkflowRejectsImportedPluginsOnUnsupportedEngine(t *testing.T) {
	tmpDir := testutil.TempDir(t, "unsupported-imported-plugin")
	sharedPath := filepath.Join(tmpDir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
plugins:
  - octo-org/agent-plugin@`+testPluginSHA+`
---

Shared plugin configuration.
`), 0o644))

	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: gemini
imports:
  - shared.md
---

Run the workflow.
`), 0o644))

	err := NewCompiler(WithVersion("dev")).CompileWorkflow(workflowPath)
	require.ErrorContains(t, err, `plugins are not supported by engine "gemini"`)
}

func TestCompileWorkflowInstallsImportedPlugins(t *testing.T) {
	tmpDir := testutil.TempDir(t, "imported-plugin")
	sharedPath := filepath.Join(tmpDir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
plugins:
  - octo-org/agent-plugin@`+testPluginSHA+`
---

Shared plugin configuration.
`), 0o644))

	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - shared.md
---

Run the workflow.
`), 0o644))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	assert.Contains(t, string(lockContent), "name: Install agent plugin octo-org/agent-plugin")
	assert.Contains(t, string(lockContent), "ref: "+testPluginSHA)
}

func TestCompileWorkflowInstallsAuthenticatedImportedPlugin(t *testing.T) {
	tmpDir := testutil.TempDir(t, "imported-private-plugin")
	sharedPath := filepath.Join(tmpDir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
plugins:
  - plugin: octo-org/private-plugin@`+testPluginSHA+`
    github-token: ${{ secrets.PRIVATE_PLUGIN_TOKEN }}
---

Shared plugin configuration.
`), 0o644))

	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - shared.md
---

Run the workflow.
`), 0o644))

	require.NoError(t, NewCompiler(WithVersion("dev")).CompileWorkflow(workflowPath))
	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	assert.Regexp(t, `(?s)name: Checkout agent plugin octo-org/private-plugin.*?token: \$\{\{ secrets\.PRIVATE_PLUGIN_TOKEN \}\}`, string(lockContent))
}

func TestCompileWorkflowMergesImportedPluginVersionsToHighestCompatibleVersion(t *testing.T) {
	tmpDir := testutil.TempDir(t, "imported-plugin-merge")
	sharedPath := filepath.Join(tmpDir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
plugins:
  - org/plugin@v1.2.0
---

Shared plugin configuration.
`), 0o644))

	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
plugins:
  - org/plugin@v1.3.0
imports:
  - shared.md
---

Run the workflow.
`), 0o644))

	compiler := NewCompiler(WithVersion("dev"))
	cache := compiler.GetSharedActionCache()
	cache.Set("org/plugin", "v1.2.0", "1111111111111111111111111111111111111111")
	cache.Set("org/plugin", "v1.3.0", "2222222222222222222222222222222222222222")

	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	lockText := string(lockContent)
	assert.Contains(t, lockText, "name: Checkout agent plugin org/plugin")
	assert.Contains(t, lockText, `ref: "2222222222222222222222222222222222222222"`)
	assert.NotContains(t, lockText, "1111111111111111111111111111111111111111")
	assert.Equal(t, 1, strings.Count(lockText, "name: Checkout agent plugin org/plugin"))
	assert.Equal(t, 1, strings.Count(lockText, "name: Install agent plugin org/plugin"))
}

func TestResolveFrontmatterPluginRefs(t *testing.T) {
	t.Run("pins a ref from the action cache", func(t *testing.T) {
		cache := actioncache.NewActionCache(testutil.TempDir(t, "plugin-ref-cache"))
		cache.Set("octo-org/agent-plugins/plugins/example", "main", testPluginSHA)

		data := &WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugins/plugins/example@main"),
		}
		compiler := NewCompiler(WithVersion("dev"))
		compiler.actionCache = cache
		compiler.actionResolver = actioncache.NewActionResolver(cache)
		result, err := compiler.engineBinding.resolveFrontmatterPluginRefs(compiler.requestContext(compiler.ctx), compiler.actionResolver, data.Plugins, ResolveEngineID(data))

		require.NoError(t, err)
		assert.Equal(t, []string{"octo-org/agent-plugins/plugins/example@" + testPluginSHA}, result.Strings())
	})

	t.Run("keeps an exact SHA without a resolver", func(t *testing.T) {
		data := &WorkflowData{Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA)}
		compiler := NewCompiler(WithVersion("dev"))
		result, err := compiler.engineBinding.resolveFrontmatterPluginRefs(compiler.requestContext(compiler.ctx), compiler.actionResolver, data.Plugins, ResolveEngineID(data))

		require.NoError(t, err)
		assert.Equal(t, "octo-org/agent-plugin@"+testPluginSHA, result.References[0].Plugin)
	})

	t.Run("fails when a ref cannot be pinned", func(t *testing.T) {
		data := &WorkflowData{Plugins: testPlugins("octo-org/agent-plugin@main")}
		compiler := NewCompiler(WithVersion("dev"))
		result, err := compiler.engineBinding.resolveFrontmatterPluginRefs(compiler.requestContext(compiler.ctx), compiler.actionResolver, data.Plugins, ResolveEngineID(data))

		require.ErrorContains(t, err, "no GitHub reference resolver is available")
		assert.Equal(t, "octo-org/agent-plugin@main", result.References[0].Plugin)
	})

	t.Run("a later resolution failure does not publish partial pins", func(t *testing.T) {
		cache := actioncache.NewActionCache(testutil.TempDir(t, "plugin-ref-failure"))
		cache.Set("octo-org/first", "main", testPluginSHA)
		resolver := actioncache.NewActionResolver(cache)
		resolver.MarkFailedForTesting(formatActionCacheKey("octo-org/agent-plugin", "missing"), errors.New("failed to resolve plugin"))
		data := &WorkflowData{
			Plugins: testPlugins("octo-org/first@main", "octo-org/agent-plugin@missing"),
		}
		compiler := NewCompiler(WithVersion("dev"))
		compiler.actionCache = cache
		compiler.actionResolver = resolver

		result, err := compiler.engineBinding.resolveFrontmatterPluginRefs(compiler.requestContext(compiler.ctx), compiler.actionResolver, data.Plugins, ResolveEngineID(data))
		require.ErrorContains(t, err, "failed to resolve")
		assert.Equal(t, "octo-org/first@main", result.References[0].Plugin)
	})
}

func TestCopilotPluginInstallationSteps(t *testing.T) {
	engine := NewCopilotEngine()

	t.Run("installs a pinned root plugin", func(t *testing.T) {
		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 3)
		checkout := strings.Join(steps[0], "\n")
		assert.Contains(t, checkout, "name: Checkout agent plugin octo-org/agent-plugin")
		assert.Contains(t, checkout, "uses: actions/checkout@")
		assert.NotContains(t, checkout, "uses: actions/checkout@v")
		assert.Contains(t, checkout, "repository: octo-org/agent-plugin")
		assert.Contains(t, checkout, "ref: "+testPluginSHA)
		assert.Contains(t, checkout, "path: .gh-aw-plugins/plugin-0")
		assert.Contains(t, checkout, "persist-credentials: false")

		install := strings.Join(steps[1], "\n")
		assert.Contains(t, install, "name: Install agent plugin octo-org/agent-plugin")
		assert.Contains(t, install, "copilot plugin install ./.gh-aw-plugins/plugin-0")
		assert.Contains(t, install, pluginInstallationsPath)
		assert.Less(t, strings.Index(install, "copilot plugin install"), strings.Index(install, "jq -cn"))

		diagnostics := strings.Join(steps[2], "\n")
		assert.Contains(t, diagnostics, "name: Diagnose agent plugin octo-org/agent-plugin")
		assert.Contains(t, diagnostics, "find \"./.gh-aw-plugins/plugin-0\" -maxdepth 6 -type f")
		assert.Contains(t, diagnostics, "plugin-diagnostics.log")
	})

	t.Run("installs a plugin from a repository subpath", func(t *testing.T) {
		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugins/plugins/example@" + testPluginSHA),
		})

		require.Len(t, steps, 3)
		assert.Contains(t, strings.Join(steps[0], "\n"), "repository: octo-org/agent-plugins")
		assert.Contains(t, strings.Join(steps[1], "\n"), "copilot plugin install ./.gh-aw-plugins/plugin-0/plugins/example")
		assert.Contains(t, strings.Join(steps[2], "\n"), "name: Diagnose agent plugin octo-org/agent-plugins/plugins/example")
	})

	t.Run("uses a custom engine command", func(t *testing.T) {
		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Engine:  &EngineConfig{Command: "/opt/copilot"},
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 3)
		assert.Contains(t, strings.Join(steps[1], "\n"), "/opt/copilot plugin install")
	})

	t.Run("returns no steps without plugins", func(t *testing.T) {
		assert.Empty(t, engine.GetPluginInstallationSteps(&WorkflowData{}))
	})
}

func TestPluginInstallationFollowsEngineInstallation(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))
	data := &WorkflowData{
		DisplayName: "plugins-order",
		Engine:      &EngineConfig{ID: "copilot"},
		Plugins:     testPlugins("octo-org/agent-plugin@" + testPluginSHA),
	}
	var generated strings.Builder

	built := new(agentResult)
	_, err := compiler.generateEngineInstallAndPreAgentSteps(built, new(appTokenOrigins), compiler.builderInputs(), &generated, data, data.Steps, data.PreAgentSteps, false, nil)
	require.NoError(t, err)

	output := renderAgentSteps(t, built, generated.String())
	engineInstallIndex := strings.Index(output, "name: Install GitHub Copilot CLI")
	pluginCheckoutIndex := strings.Index(output, "name: Checkout agent plugin")
	pluginInstallIndex := strings.Index(output, "name: Install agent plugin")
	require.NotEqual(t, -1, engineInstallIndex)
	require.NotEqual(t, -1, pluginCheckoutIndex)
	require.NotEqual(t, -1, pluginInstallIndex)
	assert.Less(t, engineInstallIndex, pluginCheckoutIndex)
	assert.Less(t, pluginCheckoutIndex, pluginInstallIndex)
}

func TestClaudePluginInstallation(t *testing.T) {
	engine := NewClaudeEngine()

	t.Run("checks plugins out without a CLI install command", func(t *testing.T) {
		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugins/plugins/example@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		checkout := strings.Join(steps[0], "\n")
		assert.Contains(t, checkout, "name: Checkout agent plugin octo-org/agent-plugins/plugins/example")
		assert.Contains(t, checkout, "repository: octo-org/agent-plugins")
		assert.Contains(t, checkout, "path: .gh-aw-plugins/plugin-0")
		record := strings.Join(steps[1], "\n")
		assert.Contains(t, record, "Record agent plugin installation")
		assert.Contains(t, record, `test -d ./.gh-aw-plugins/plugin-0/plugins/example`)
		assert.Contains(t, record, pluginInstallationsPath)
		assert.Contains(t, record, "octo-org/agent-plugins/plugins/example@"+testPluginSHA)
	})

	t.Run("loads plugin directories through --plugin-dir", func(t *testing.T) {
		args, _, _ := engine.buildClaudeCliArgs(NewMainEngineRun(&WorkflowData{
			Plugins: testPlugins(
				"octo-org/agent-plugin@"+testPluginSHA,
				"octo-org/agent-plugins/plugins/example@"+testPluginSHA,
			),
		}), "log.txt")

		joined := strings.Join(args, " ")
		assert.Contains(t, joined, "--plugin-dir ./.gh-aw-plugins/plugin-0")
		assert.Contains(t, joined, "--plugin-dir ./.gh-aw-plugins/plugin-1/plugins/example")
	})

	t.Run("adds no plugin flags without plugins", func(t *testing.T) {
		args, _, _ := engine.buildClaudeCliArgs(NewMainEngineRun(&WorkflowData{}), "log.txt")
		assert.NotContains(t, strings.Join(args, " "), "--plugin-dir")
	})
}

func TestCodexPluginInstallation(t *testing.T) {
	engine := NewCodexEngine()
	installationSteps := func(data *WorkflowData) []GitHubActionStep {
		return append(engine.GetPluginInstallationSteps(data), engine.GetPostConfigPluginInstallationSteps(data)...)
	}

	t.Run("registers a pinned root plugin as a local marketplace", func(t *testing.T) {
		steps := installationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		checkout := strings.Join(steps[0], "\n")
		assert.Contains(t, checkout, "name: Checkout agent plugin octo-org/agent-plugin")
		assert.Contains(t, checkout, "repository: octo-org/agent-plugin")
		assert.Contains(t, checkout, "path: .gh-aw-plugins/plugin-0")

		install := strings.Join(steps[1], "\n")
		assert.Contains(t, install, "name: Install agent plugin octo-org/agent-plugin")
		assert.Contains(t, install, "jq -r '.name // empty' \".gh-aw-plugins/plugin-0/plugin.json\"")
		assert.Contains(t, install, `--arg path "."`)
		assert.Contains(t, install, "codex plugin marketplace add \"./.gh-aw-plugins/plugin-0\"")
		assert.Contains(t, install, `codex plugin add "$PLUGIN_NAME@gh-aw-plugin-0"`)
		assert.Contains(t, install, pluginInstallationsPath)
		assert.Less(t, strings.Index(install, `codex plugin add`), strings.Index(install, "jq -cn"))
		assert.Contains(t, install, `CODEX_HOME: "/tmp/gh-aw/mcp-config"`)
		assert.NotContains(t, checkout, pluginInstallationsPath)
	})

	t.Run("registers a plugin from a repository subpath", func(t *testing.T) {
		steps := installationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugins/plugins/example@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		install := strings.Join(steps[1], "\n")
		assert.Contains(t, install, "jq -r '.name // empty' \".gh-aw-plugins/plugin-0/plugins/example/plugin.json\"")
		assert.Contains(t, install, `--arg path "./plugins/example"`)
	})

	t.Run("uses a custom engine command", func(t *testing.T) {
		steps := installationSteps(&WorkflowData{
			Engine:  &EngineConfig{Command: "/opt/codex"},
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		install := strings.Join(steps[1], "\n")
		assert.Contains(t, install, "/opt/codex plugin marketplace add")
		assert.Contains(t, install, "/opt/codex plugin add")
	})

	t.Run("returns no steps without plugins", func(t *testing.T) {
		assert.Empty(t, engine.GetPluginInstallationSteps(&WorkflowData{}))
	})
}

func TestBehaviorDefinedEnginePluginInstallation(t *testing.T) {
	newEngine := func(t *testing.T, plugins *EnginePluginsDefinition) *BehaviorDefinedEngine {
		t.Helper()
		engine, err := NewBehaviorDefinedEngine(&EngineDefinition{
			ID:          "custom",
			DisplayName: "Custom",
			Behaviors: &EngineBehaviorDefinition{
				Plugins:   plugins,
				Execution: &EngineExecutionDefinition{CommandName: "custom-cli"},
			},
		})
		require.NoError(t, err)
		return engine
	}

	t.Run("stages plugins in the engine plugin directory", func(t *testing.T) {
		engine := newEngine(t, &EnginePluginsDefinition{Directory: ".kiro/powers"})
		assert.True(t, engine.GetCapabilities().Plugins)

		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugins/plugins/example@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		stage := strings.Join(steps[1], "\n")
		assert.Contains(t, stage, "name: Stage agent plugin octo-org/agent-plugins/plugins/example")
		assert.Contains(t, stage, `mkdir -p ".kiro/powers"`)
		assert.Contains(t, stage, `rm -rf ".kiro/powers/plugin-0-plugins__example"`)
		assert.Contains(t, stage, `cp -R "./.gh-aw-plugins/plugin-0/plugins/example" ".kiro/powers/plugin-0-plugins__example"`)
		assert.Contains(t, stage, pluginInstallationsPath)
		assert.Less(t, strings.Index(stage, "cp -R"), strings.Index(stage, "jq -cn"))
	})

	t.Run("stages plugins with the same basename to distinct destinations", func(t *testing.T) {
		engine := newEngine(t, &EnginePluginsDefinition{Directory: ".kiro/powers"})

		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins(
				"octo-org/a/plugins/example@"+testPluginSHA,
				"octo-org/b/plugins/example@"+testPluginSHA,
			),
		})

		require.Len(t, steps, 4)
		firstStage := strings.Join(steps[1], "\n")
		secondStage := strings.Join(steps[3], "\n")
		assert.Contains(t, firstStage, `".kiro/powers/plugin-0-plugins__example"`)
		assert.Contains(t, secondStage, `".kiro/powers/plugin-1-plugins__example"`)
		assert.NotEqual(t, firstStage, secondStage, "plugins with the same basename must stage to distinct destinations")
	})

	t.Run("expands home-relative plugin directories", func(t *testing.T) {
		engine := newEngine(t, &EnginePluginsDefinition{Directory: "~/.cursor/plugins/local"})

		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		assert.Contains(t, strings.Join(steps[1], "\n"), `cp -R "./.gh-aw-plugins/plugin-0" "$HOME/.cursor/plugins/local/plugin-0-octo-org__agent-plugin"`)
	})

	t.Run("installs plugins through the engine CLI", func(t *testing.T) {
		engine := newEngine(t, &EnginePluginsDefinition{InstallArgs: []string{"plugin", "install"}})

		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 2)
		assert.Contains(t, strings.Join(steps[1], "\n"), "custom-cli plugin install ./.gh-aw-plugins/plugin-0")
	})

	t.Run("stages plugins and installs them through the engine CLI when both are configured", func(t *testing.T) {
		engine := newEngine(t, &EnginePluginsDefinition{
			Directory:   ".kiro/powers",
			InstallArgs: []string{"plugin", "install"},
		})

		steps := engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		})

		require.Len(t, steps, 3)
		assert.Contains(t, strings.Join(steps[0], "\n"), "name: Checkout agent plugin octo-org/agent-plugin")
		assert.Contains(t, strings.Join(steps[1], "\n"), "name: Stage agent plugin octo-org/agent-plugin")
		assert.Contains(t, strings.Join(steps[2], "\n"), "name: Install agent plugin octo-org/agent-plugin")
		assert.NotContains(t, strings.Join(steps[1], "\n"), pluginInstallationsPath)
		assert.Contains(t, strings.Join(steps[2], "\n"), pluginInstallationsPath)
	})

	t.Run("disables plugins without a plugins behavior", func(t *testing.T) {
		engine := newEngine(t, nil)
		assert.False(t, engine.GetCapabilities().Plugins)
		assert.Empty(t, engine.GetPluginInstallationSteps(&WorkflowData{
			Plugins: testPlugins("octo-org/agent-plugin@" + testPluginSHA),
		}))
	})

	t.Run("rejects incomplete or unsafe plugin behaviors", func(t *testing.T) {
		_, err := NewBehaviorDefinedEngine(&EngineDefinition{
			ID:        "custom",
			Behaviors: &EngineBehaviorDefinition{Plugins: &EnginePluginsDefinition{}},
		})
		require.ErrorContains(t, err, "without 'directory' or 'install-args'")

		_, err = NewBehaviorDefinedEngine(&EngineDefinition{
			ID:        "custom",
			Behaviors: &EngineBehaviorDefinition{Plugins: &EnginePluginsDefinition{Directory: "../escape"}},
		})
		require.ErrorContains(t, err, "unsupported behaviors.plugins.directory")
	})
}

func TestPluginInstallationRecordsOnlySuccessfulInstalls(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is required to exercise generated installation commands")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is required to exercise generated installation commands")
	}
	root := testutil.TempDir(t, "plugin-installation-record")
	recordPath := filepath.Join(root, "plugin-installations.jsonl")
	parsed := parseSkillRefSpec("org/plugins/agents/example@" + testPluginSHA)
	installPath := pluginCheckoutSubpath(parsed, 0)
	command := strings.ReplaceAll(pluginInstallationRecordCommand(parsed, "org/plugins", installPath), pluginInstallationsPath, shellEscapeArg(recordPath))
	command = strings.ReplaceAll(command, fmt.Sprintf("mkdir -p %q", filepath.Dir(pluginInstallationsPath)), "mkdir -p "+shellEscapeArg(root))
	run := func(script string) ([]byte, error) {
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = root
		return cmd.CombinedOutput()
	}
	output, err := run(command)
	require.Error(t, err, "%s", output)
	_, err = os.Stat(recordPath)
	require.True(t, os.IsNotExist(err))

	require.NoError(t, os.MkdirAll(filepath.Join(root, installPath), 0o700))
	output, err = run("false\n" + command)
	require.Error(t, err, "%s", output)
	_, err = os.Stat(recordPath)
	require.True(t, os.IsNotExist(err))

	output, err = run("true\n" + command + "\n" + command)
	require.NoError(t, err, "%s", output)
	content, err := os.ReadFile(recordPath)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	require.Len(t, lines, 2)
	for _, line := range lines {
		var record map[string]string
		require.NoError(t, json.Unmarshal([]byte(line), &record))
		assert.Equal(t, map[string]string{
			"timestamp":  record["timestamp"],
			"plugin":     "org/plugins/agents/example@" + testPluginSHA,
			"repository": "org/plugins",
			"ref":        testPluginSHA,
			"path":       ".gh-aw-plugins/plugin-0/agents/example",
			"status":     "installed",
		}, record)
		assert.Regexp(t, `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`, record["timestamp"])
	}
}

func TestPluginTokenExpression(t *testing.T) {
	t.Run("returns empty string without a token or app", func(t *testing.T) {
		assert.Empty(t, pluginTokenExpression(plugins.Reference{Plugin: "octo-org/agent-plugin@main"}, 0))
	})

	t.Run("returns the configured github-token expression", func(t *testing.T) {
		ref := plugins.Reference{Plugin: "octo-org/private-plugin@main", GitHubToken: "${{ secrets.PRIVATE_PLUGIN_TOKEN }}"}
		assert.Equal(t, "${{ secrets.PRIVATE_PLUGIN_TOKEN }}", pluginTokenExpression(ref, 0))
	})

	t.Run("returns a minted app token expression", func(t *testing.T) {
		ref := plugins.Reference{
			Plugin: "octo-org/private-plugin@main",
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.PLUGIN_APP_CLIENT_ID }}",
				PrivateKey: "${{ secrets.PLUGIN_APP_PRIVATE_KEY }}",
			},
		}
		assert.Equal(t, "${{ steps.plugin-app-token-1.outputs.token }}", pluginTokenExpression(ref, 1))
	})
}

func TestGeneratePluginAuthTokenSteps(t *testing.T) {
	compiler := newJobBuilderCompiler(WithVersion("dev"))

	t.Run("no steps without any github-app plugin", func(t *testing.T) {
		data := &WorkflowData{Plugins: testPlugins("octo-org/agent-plugin@main")}
		data.Plugins.References[0].GitHubToken = "${{ secrets.MY_TOKEN }}"
		assert.Empty(t, compiler.jobRefs().generatePluginAuthTokenSteps(new(appTokenOrigins), data.Plugins))
	})

	t.Run("mints a token for each github-app plugin", func(t *testing.T) {
		data := &WorkflowData{Plugins: testPlugins("octo-org/private-plugin@main")}
		data.Plugins.References[0].GitHubApp = &GitHubAppConfig{
			AppID:      "${{ vars.PLUGIN_APP_CLIENT_ID }}",
			PrivateKey: "${{ secrets.PLUGIN_APP_PRIVATE_KEY }}",
		}
		steps := compiler.jobRefs().generatePluginAuthTokenSteps(new(appTokenOrigins), data.Plugins)
		require.NotEmpty(t, steps)
		joined := workflowyaml.SharedSteps(steps[len(steps)-1])
		assert.Contains(t, joined, "id: plugin-app-token-0")
		assert.Contains(t, joined, "actions/create-github-app-token")
		assert.Contains(t, joined, "owner: octo-org")
		assert.Contains(t, joined, "repositories: private-plugin")
	})
}

func TestCompileWorkflowInstallsPrivatePluginWithGitHubToken(t *testing.T) {
	tmpDir := testutil.TempDir(t, "private-plugin-token")
	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
plugins:
  - plugin: octo-org/private-plugin@`+testPluginSHA+`
    github-token: ${{ secrets.PRIVATE_PLUGIN_TOKEN }}
---

Run the workflow.
`), 0o644))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	lockText := string(lockContent)
	assert.Contains(t, lockText, "name: Checkout agent plugin octo-org/private-plugin")
	assert.Contains(t, lockText, "token: ${{ secrets.PRIVATE_PLUGIN_TOKEN }}")
}

func TestCompileWorkflowUsesPreStepEnvironmentForPluginCheckout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "plugin-runtime-env-token")
	workflowPath := filepath.Join(tmpDir, "runtime-plugin-auth.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
pre-steps:
  - name: Load centrally managed credential
    run: echo "GH_TOKEN=runtime-value" >> "$GITHUB_ENV"
plugins:
  - plugin: octo-org/private-plugin@`+testPluginSHA+`
    github-token: ${{ env.GH_TOKEN }}
---

Use the configured plugin.
`), 0o600))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)

	generated := string(lockContent)
	preStepIndex := strings.Index(generated, "name: Load centrally managed credential")
	checkoutIndex := strings.Index(generated, "name: Checkout agent plugin octo-org/private-plugin")
	require.NotEqual(t, -1, preStepIndex)
	require.NotEqual(t, -1, checkoutIndex)
	assert.Less(t, preStepIndex, checkoutIndex)
	assert.Contains(t, generated, "token: ${{ env.GH_TOKEN }}")
	assert.Contains(t, generated, "persist-credentials: false")
}

func TestCompileWorkflowUsesPreStepOutputForPluginCheckout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "plugin-runtime-output-token")
	workflowPath := filepath.Join(tmpDir, "runtime-plugin-auth.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
pre-steps:
  - name: Load centrally managed credential
    id: plugin_credentials
    run: echo "github_token=runtime-value" >> "$GITHUB_OUTPUT"
plugins:
  - plugin: octo-org/private-plugin@`+testPluginSHA+`
    github-token: ${{ steps.plugin_credentials.outputs.github_token }}
---

Use the configured plugin.
`), 0o600))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)

	generated := string(lockContent)
	preStepIndex := strings.Index(generated, "name: Load centrally managed credential")
	checkoutIndex := strings.Index(generated, "name: Checkout agent plugin octo-org/private-plugin")
	require.NotEqual(t, -1, preStepIndex)
	require.NotEqual(t, -1, checkoutIndex)
	assert.Less(t, preStepIndex, checkoutIndex)
	assert.Contains(t, generated, "token: ${{ steps.plugin_credentials.outputs.github_token }}")
	assert.Contains(t, generated, "persist-credentials: false")
}

func TestCompileWorkflowInstallsPrivatePluginWithGitHubApp(t *testing.T) {
	tmpDir := testutil.TempDir(t, "private-plugin-app")
	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
plugins:
  - plugin: octo-org/private-plugin@`+testPluginSHA+`
    github-app:
      client-id: ${{ vars.PLUGIN_APP_CLIENT_ID }}
      private-key: ${{ secrets.PLUGIN_APP_PRIVATE_KEY }}
---

Run the workflow.
`), 0o644))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	lockText := string(lockContent)
	assert.Contains(t, lockText, "id: plugin-app-token-0")
	assert.Contains(t, lockText, "name: Checkout agent plugin octo-org/private-plugin")
	assert.Contains(t, lockText, "token: ${{ steps.plugin-app-token-0.outputs.token }}")
}

// TestCompileWorkflowIssuesDistinctTokensPerPlugin is a regression test ensuring that
// when several plugins are declared together, each plugin's checkout step receives its
// own credential (or none) rather than a token belonging to a different plugin.
func TestCompileWorkflowIssuesDistinctTokensPerPlugin(t *testing.T) {
	tmpDir := testutil.TempDir(t, "multi-plugin-tokens")
	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
plugins:
  - octo-org/public-plugin@`+testPluginSHA+`
  - plugin: octo-org/private-plugin-token@`+testPluginSHA+`
    github-token: ${{ secrets.TOKEN_FOR_PLUGIN_1 }}
  - plugin: octo-org/private-plugin-app@`+testPluginSHA+`
    github-app:
      client-id: ${{ vars.APP_CLIENT_ID }}
      private-key: ${{ secrets.APP_PRIVATE_KEY }}
---

Run the workflow.
`), 0o644))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	lockText := string(lockContent)

	// The public plugin's checkout step must not receive any token override.
	publicIdx := strings.Index(lockText, "name: Checkout agent plugin octo-org/public-plugin")
	require.GreaterOrEqual(t, publicIdx, 0)
	tokenIdx := strings.Index(lockText, "name: Checkout agent plugin octo-org/private-plugin-token")
	require.Greater(t, tokenIdx, publicIdx)
	publicBlock := lockText[publicIdx:tokenIdx]
	assert.NotContains(t, publicBlock, "token:")

	// The github-token plugin's checkout step must carry exactly its own token.
	appIdx := strings.Index(lockText, "name: Checkout agent plugin octo-org/private-plugin-app")
	require.Greater(t, appIdx, tokenIdx)
	tokenBlock := lockText[tokenIdx:appIdx]
	assert.Contains(t, tokenBlock, "token: ${{ secrets.TOKEN_FOR_PLUGIN_1 }}")

	// The github-app plugin's checkout step must reference its own minted token step.
	appBlock := lockText[appIdx:]
	assert.Contains(t, lockText, "id: plugin-app-token-2")
	assert.Contains(t, appBlock, "token: ${{ steps.plugin-app-token-2.outputs.token }}")
}

// TestCompileWorkflowIssuesDistinctAppTokensForMultipleGitHubAppPlugins is a regression
// test ensuring that when several plugins each declare their own github-app credential,
// the compiler mints a separate token step per plugin and wires each checkout step to
// its own minted step rather than reusing another plugin's app credentials or token.
func TestCompileWorkflowIssuesDistinctAppTokensForMultipleGitHubAppPlugins(t *testing.T) {
	tmpDir := testutil.TempDir(t, "multi-plugin-app-tokens")
	workflowPath := filepath.Join(tmpDir, "workflow.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
plugins:
  - plugin: octo-org/private-plugin-app-a@`+testPluginSHA+`
    github-app:
      client-id: ${{ vars.APP_A_CLIENT_ID }}
      private-key: ${{ secrets.APP_A_PRIVATE_KEY }}
  - plugin: octo-org/private-plugin-app-b@`+testPluginSHA+`
    github-app:
      client-id: ${{ vars.APP_B_CLIENT_ID }}
      private-key: ${{ secrets.APP_B_PRIVATE_KEY }}
---

Run the workflow.
`), 0o644))

	compiler := NewCompiler(WithVersion("dev"))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))

	lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
	require.NoError(t, err)
	lockText := string(lockContent)

	mintAIdx := strings.Index(lockText, "id: plugin-app-token-0")
	mintBIdx := strings.Index(lockText, "id: plugin-app-token-1")
	require.GreaterOrEqual(t, mintAIdx, 0)
	require.Greater(t, mintBIdx, mintAIdx)

	mintABlock := lockText[mintAIdx:mintBIdx]
	assert.Contains(t, mintABlock, "client-id: ${{ vars.APP_A_CLIENT_ID }}")
	assert.Contains(t, mintABlock, "private-key: ${{ secrets.APP_A_PRIVATE_KEY }}")
	assert.NotContains(t, mintABlock, "APP_B")

	checkoutAIdx := strings.Index(lockText, "name: Checkout agent plugin octo-org/private-plugin-app-a")
	checkoutBIdx := strings.Index(lockText, "name: Checkout agent plugin octo-org/private-plugin-app-b")
	require.Greater(t, checkoutAIdx, mintBIdx)
	require.Greater(t, checkoutBIdx, checkoutAIdx)

	checkoutABlock := lockText[checkoutAIdx:checkoutBIdx]
	assert.Contains(t, checkoutABlock, "token: ${{ steps.plugin-app-token-0.outputs.token }}")
	assert.NotContains(t, checkoutABlock, "plugin-app-token-1")

	checkoutBBlock := lockText[checkoutBIdx:]
	assert.Contains(t, checkoutBBlock, "token: ${{ steps.plugin-app-token-1.outputs.token }}")
	assert.NotContains(t, checkoutBBlock, "name: Checkout agent plugin octo-org/private-plugin-app-a")
}
