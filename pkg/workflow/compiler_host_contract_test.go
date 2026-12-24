//go:build !integration

package workflow

import (
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
	"github.com/stretchr/testify/require"
)

const hostContractEngine = `---
engine:
  id: harness-engine
  version: "1.45.0"
  display-name: Harness Engine
  behaviors:
    secret-strategy: universal-llm-consumer
    execution:
      command-name: harness-engine
      step-name: Execute Harness Engine
---
`

func TestCompilerPublicHostSurvivesCLIDefaultChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh requires a POSIX shell")
	}
	t.Chdir(t.TempDir())
	t.Setenv("GH_HOST", "")
	t.Setenv("GITHUB_SERVER_URL", "https://github.com")
	t.Setenv("GH_TOKEN", "public-token")
	t.Setenv(GitHubComTokenEnvVar, "")
	defer SetDefaultGHHost(ghcli.DefaultHost())
	SetDefaultGHHost("")
	c := NewCompiler(WithDefaultGHHost(""))
	resolver := c.GetSharedActionResolver()
	SetDefaultGHHost("later.example.com")

	require.Contains(t, ExecGH("auth", "status").Environ(), "GH_HOST=later.example.com")
	require.NotContains(t, ExecGHContext(c.requestContext(c.ctx), "auth", "status").Environ(), "GH_HOST=later.example.com")
	// A lookup that inherits the enterprise default would discard the public token.
	fakeGHBin(t, `test "$GH_HOST" = github.com && test "$GH_TOKEN" = public-token && printf 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\tcommit\n'`)
	sha, err := resolver.ResolveSHA(t.Context(), "octo/action", "v1")
	require.NoError(t, err)
	require.Equal(t, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", sha)
}

func TestCompilerHostServices(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GH_HOST", "")
	t.Setenv("GITHUB_SERVER_URL", "https://github.com")
	t.Setenv("GH_TOKEN", "test-token")
	t.Setenv(GitHubComTokenEnvVar, "")
	defer SetDefaultGHHost(ghcli.DefaultHost())
	SetDefaultGHHost("")
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	defer SetIsRelease(IsRelease())
	SetIsRelease(true)
	registry := NewEngineRegistry()
	engine := newConfigRenderingEngine(nil)
	require.NoError(t, registry.Register(engine))
	catalog := NewEngineCatalog(registry)
	catalog.Register(&EngineDefinition{ID: "host-engine", RuntimeID: "claude"})
	catalog.Register(&EngineDefinition{ID: "copilot", RuntimeID: "claude"})
	catalog.Register(&EngineDefinition{ID: engine.GetID(), RuntimeID: engine.GetID()})
	first := NewCompiler(WithVersion("v1.2.3"), WithDefaultGHHost("ghe.example.com"), WithEngineCatalog(catalog))
	publicHost := "github.com"
	second := NewFileCompiler(CompilerOptions{Version: "v4.5.6", DefaultGHHost: &publicHost, EngineCatalog: catalog})
	publicHost = "later.example.com"
	catalog.Register(&EngineDefinition{ID: engine.GetID(), RuntimeID: "claude"})
	require.NoError(t, registry.Register(newConfigRenderingEngine(nil)))
	SetIsRelease(false)

	type result struct {
		yaml string
		err  error
	}
	compile := func(c *Compiler) <-chan result {
		c.SetContext(t.Context())
		c.SetRepositorySlug("example/project")
		c.actionResolver = actioncache.NewOfflineActionResolver(c.GetSharedActionCache())
		out := make(chan result, 1)
		go func() {
			yaml, err := compileContractHost(c, "string", "test.md", "---\non: workflow_dispatch\nengine: host-engine\n---\nSummarize changes.\n")
			out <- result{yaml, err}
		}()
		return out
	}
	a, b := compile(first), compile(second)
	firstResult, secondResult := <-a, <-b
	for _, tc := range []struct {
		c             *Compiler
		result        result
		version, host string
	}{
		{first, firstResult, "v1.2.3", "ghe.example.com"},
		{second, secondResult, "v4.5.6", "github.com"},
	} {
		require.NoError(t, tc.result.err)
		require.Contains(t, tc.result.yaml, "GH_AW_VERSION: \""+tc.version+"\"")
		require.Equal(t, tc.host != "github.com", tc.c.pinServices().pinContext(&WorkflowData{}).SkipHardcodedFallback)
		cmd := ExecGHContext(tc.c.requestContext(tc.c.ctx), "auth", "status")
		require.Contains(t, cmd.Environ(), "GH_HOST="+tc.host)
		ghcli.ForceGitHubComGHEnvContext(tc.c.requestContext(tc.c.ctx), cmd)
		require.Equal(t, tc.host == "github.com", slices.Contains(cmd.Environ(), "GH_TOKEN=test-token"))
		alias, err := tc.c.ParseWorkflowString("---\non: workflow_dispatch\nengine: host-engine\n---\nRun.\n", "alias.md")
		require.NoError(t, err)
		folders, files := resolveAgentManifestPaths(tc.c.engineRegistry, alias)
		require.Contains(t, folders, ".claude")
		require.Contains(t, files, "CLAUDE.md")
		require.Equal(t, ".claude", tc.c.engineConfigBaseDir("host-engine"))
		require.Contains(t, tc.c.getEngineBaseEnvVarKeys("host-engine"), "ANTHROPIC_API_KEY")
		id := ResolveEngineID(alias)
		require.Contains(t, renderedSharedStep(generateRestoreInlineSubAgentsStep(tc.c.engineBinding, id, inlineRouting{})), ".claude/agents")
		require.Contains(t, renderedSharedStep(tc.c.generateRestoreInlineSkillsStep(id)), ".claude/skills")
		manifestFiles, _ := tc.c.getEngineAgentFileInfo(alias)
		require.Contains(t, manifestFiles, "CLAUDE.md")
		short, err := tc.c.ParseWorkflowString("---\non: workflow_dispatch\nengine: copilot\n---\nRun.\n", "short.md")
		require.NoError(t, err)
		require.Equal(t, "claude", workflowEngineSettings(short).ResolvedRuntime().GetID())
		parsed, err := tc.c.ParseWorkflowString("---\non: workflow_dispatch\nengine: config-renderer\n---\nRun.\n", "custom.md")
		require.NoError(t, err)
		require.Same(t, engine, tc.c.pinServices().settings(parsed).ResolvedRuntime())
	}
}

func TestCompilerHostEngineDefinitionsAreIsolated(t *testing.T) {
	t.Chdir(t.TempDir())
	catalog := NewEngineCatalog(NewEngineRegistry())
	catalog.Register(&EngineDefinition{
		ID: "host-engine", RuntimeID: "claude", MCP: new(true),
		Behaviors: &EngineBehaviorDefinition{
			Plugins:     &EnginePluginsDefinition{InstallArgs: []string{"install"}},
			OutputFiles: []string{"result.txt"},
		},
	})
	c := NewCompiler(WithEngineCatalog(catalog))
	c.actionResolver = actioncache.NewOfflineActionResolver(c.GetSharedActionCache())
	const source = "---\non: workflow_dispatch\nengine: host-engine\n---\nReview the repository.\n"
	first, err := c.ParseWorkflowString(source, "first.md")
	require.NoError(t, err)
	second, err := c.ParseWorkflowString(source, "second.md")
	require.NoError(t, err)

	edited := first.SelectedEngine()
	require.NotNil(t, edited)
	*edited.MCP = false
	edited.Behaviors.Plugins.InstallArgs[0] = "changed"
	edited.Behaviors.OutputFiles[0] = "changed.txt"
	for _, def := range []*EngineDefinition{second.SelectedEngine(), catalog.Get("host-engine")} {
		require.NotNil(t, def)
		require.Equal(t, "install", def.Behaviors.Plugins.InstallArgs[0])
		require.Equal(t, "result.txt", def.Behaviors.OutputFiles[0])
		require.True(t, *def.MCP)
	}
}

func TestCompilerUsesRenderingHostsAdapter(t *testing.T) {
	t.Chdir(t.TempDir())
	newHost := func(step string) *Compiler {
		registry := NewEngineRegistry()
		engine := newConfigRenderingEngine([]map[string]any{{"name": step, "run": "echo config"}})
		require.NoError(t, registry.Register(engine))
		catalog := NewEngineCatalog(registry)
		catalog.Register(&EngineDefinition{ID: engine.GetID(), RuntimeID: engine.GetID()})
		c := NewCompiler(WithEngineCatalog(catalog))
		c.actionResolver = actioncache.NewOfflineActionResolver(c.GetSharedActionCache())
		return c
	}
	const source = "---\non: workflow_dispatch\nengine:\n  runtime:\n    id: config-renderer\n  provider:\n    id: example\nstrict: false\n---\nReview the repository.\n"
	parser := newHost("Parser config")
	renderer := newHost("Renderer config")
	data, err := parser.ParseWorkflowString(source, "workflow.md")
	require.NoError(t, err)
	require.Equal(t, "example", data.SelectedEngine().Provider.Name)
	require.Empty(t, parser.engineCatalog.Get("config-renderer").Provider.Name)
	before := snapshotWorkflowData(data)
	output, err := renderer.CompileToYAML(data, "workflow.md")
	require.Equal(t, before, snapshotWorkflowData(data))
	require.NoError(t, err)
	require.Contains(t, output, "Renderer config")
	require.NotContains(t, output, "Parser config")
}

func TestCompileValidationUsesLocalEngines(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "main.md"
	writeWorkflowFile(t, ".", "shared.md", hostContractEngine)
	parser := newHostContractCompiler(t, "string", path, WithVersion("v1.2.3"))
	for _, tc := range []struct {
		name, fields, runtime string
	}{
		{"import", "imports: [shared.md]\nengine: {id: harness-engine, model: copilot/gpt-5}", "harness-engine"},
		{"inline", "engine:\n  runtime: {id: codex}\n  provider: {model: gpt-5}", "codex"},
		{"direct", "engine: copilot", "claude"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := parser.ParseWorkflowString("---\non: workflow_dispatch\n"+tc.fields+"\n---\nReview the repository.\n", path)
			require.NoError(t, err)
			if tc.name == "direct" {
				data.Engine = &EngineConfig{ID: "local-alias"}
				data.EngineDefinitions = EngineDefinitions{ByID: map[string]*EngineDefinition{
					"local-alias": {ID: "local-alias", RuntimeID: "claude"},
				}}
			}
			before := snapshotWorkflowData(data)
			for _, host := range []string{"string", "verification"} {
				c := newHostContractCompiler(t, host, path, WithVersion("v4.5.6"))
				working := new(*data)
				build := c.testBuild(t, working, c.inputsFor(c.split, path))
				engines := build.engines
				require.Equal(t, host == "verification", engines.engineCatalog.offline)
				require.Equal(t, c.version, engines.engineCatalog.version)
				require.NoError(t, build.validateWorkflowData(engines, working, path))
				engine, err := engines.getAgenticEngine(data.Engine.ID)
				require.NoError(t, err)
				require.Equal(t, tc.runtime, engine.GetID())
				require.Same(t, data.SelectedEngine(), engines.engineCatalog.Get(data.Engine.ID))
				require.NotSame(t, data.SelectedEngine(), c.engineCatalog.Get(data.Engine.ID))
				require.False(t, c.engineRegistry.IsValidEngine("harness-engine"))
				require.Equal(t, before, snapshotWorkflowData(data))
			}
		})
	}
}

func TestResolveEffectiveEngineInspection(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWorkflowFile(t, ".", "shared.md", hostContractEngine)
	catalog := NewEngineCatalog(NewEngineRegistry())
	catalog.Register(&EngineDefinition{ID: "host-engine", RuntimeID: "claude"})
	c := NewCompiler(WithEngineCatalog(catalog))
	for _, tc := range []struct {
		name, fields, id, version string
	}{
		{"local", "engine: host-engine", "host-engine", ""},
		{"import", "imports: [shared.md]", "harness-engine", "1.45.0"},
		{"workflow override", "imports: [shared.md]\nengine: {id: harness-engine, version: '2.0.0'}", "harness-engine", "2.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "---\n" + tc.fields + "\n---\nRun.\n"
			id, err := c.ResolveEffectiveEngineID(source, "main.md")
			require.NoError(t, err)
			require.Equal(t, tc.id, id)
			config, err := c.ResolveEffectiveEngineConfig(source, "main.md")
			require.NoError(t, err)
			require.Equal(t, id, config.ID)
			require.Equal(t, tc.version, config.Version)
			require.Nil(t, c.engineCatalog.Get("harness-engine"))
			require.False(t, c.engineRegistry.IsValidEngine("harness-engine"))
		})
	}
	const missing = "---\nimports: [missing.md]\n---\nRun.\n"
	_, err := c.ResolveEffectiveEngineID(missing, "main.md")
	require.ErrorContains(t, err, "missing.md")
	_, configErr := c.ResolveEffectiveEngineConfig(missing, "main.md")
	require.EqualError(t, configErr, err.Error())
}

func TestResolveEffectiveEngineBatchNotice(t *testing.T) {
	c := NewFileCompiler(CompilerOptions{BatchMode: true})
	before := c.BatchReport()
	id, err := c.ResolveEffectiveEngineID("---\nengine: gemini\n---\n", filepath.Join(t.TempDir(), "main.md"))
	require.NoError(t, err)
	require.Equal(t, "gemini", id)
	require.Equal(t, before, c.BatchReport())
}

func TestEngineOverrideKeepsImportedDeclarationLocal(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWorkflowFile(t, ".", "shared.md", hostContractEngine)
	const source = "---\non: workflow_dispatch\nengine: claude\nimports: [shared.md]\n---\nRun.\n"
	c := newHostContractCompiler(t, "string", "main.md", WithEngineOverride("copilot"))
	id, err := c.ResolveEffectiveEngineID(source, "main.md")
	require.NoError(t, err)
	require.Equal(t, "copilot", id)
	data, err := c.ParseWorkflowString(source, "main.md")
	require.NoError(t, err)
	require.Equal(t, id, data.Engine.ID)
	require.Contains(t, data.EngineDefinitions.ByID, "harness-engine")
	require.False(t, c.engineRegistry.IsValidEngine("harness-engine"))
}

func TestCompilerInterleavedEngineCatalog(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWorkflowFile(t, ".", "first.md", hostContractEngine)
	writeWorkflowFile(t, ".", "second.md", strings.ReplaceAll(hostContractEngine, "Execute Harness Engine", "Execute Other Engine"))
	const source = `---
on: workflow_dispatch
engine:
  id: harness-engine
  model: copilot/gpt-5
imports: [first.md]
---
Run the task.
`
	c := newHostContractCompiler(t, "string", "a.md")
	host := c.engineCatalog
	c.configuredModelValidator = func(data *WorkflowData) []string {
		require.NotNil(t, data.SelectedEngine())
		require.Same(t, host, c.engineCatalog)
		require.Nil(t, c.engineCatalog.Get("harness-engine"))
		require.False(t, c.engineRegistry.IsValidEngine("harness-engine"))
		return nil
	}
	writeWorkflowFile(t, ".", "a.md", source)
	a, err := c.ParseWorkflowFile("a.md")
	require.NoError(t, err)
	writeWorkflowFile(t, ".", "duplicate.md", "---\nengine: claude\n---\n")
	_, err = c.ParseWorkflowString(strings.Replace(source, "[first.md]", "[first.md, duplicate.md]", 1), "bad.md")
	require.ErrorContains(t, err, "multiple engine fields found (2 engine specifications detected)")
	require.Same(t, host, c.engineCatalog)
	_, err = c.ParseWorkflowString(strings.ReplaceAll(source, "first.md", "second.md"), "b.md")
	require.NoError(t, err)
	config, err := c.ResolveEffectiveEngineConfig("---\nimports: [second.md]\n---\n", "inspect.md")
	require.NoError(t, err)
	require.Equal(t, "harness-engine", config.ID)
	require.Same(t, host, c.engineCatalog)
	require.Nil(t, host.Get("harness-engine"))
	renderer := newHostContractCompiler(t, "string", "a.md")
	got, err := renderer.CompileToYAML(a, "a.md")
	require.NoError(t, err)
	want, err := c.CompileToYAML(a, "a.md")
	require.NoError(t, err)
	require.Contains(t, got, "Execute Harness Engine")
	require.NotContains(t, got, "Execute Other Engine")
	require.Equal(t, want, got)
}

func TestInitialJobsUseSuppliedBuild(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "task.md"
	c := newHostContractCompiler(t, "string", path)
	data, err := c.ParseWorkflowString("---\non: workflow_dispatch\nstrict: false\nengine: copilot\n---\nReview the repository.\n", path)
	require.NoError(t, err)
	data.Engine = &EngineConfig{ID: "local-alias"}
	data.EngineDefinitions = EngineDefinitions{ByID: map[string]*EngineDefinition{
		"local-alias": {ID: "local-alias", RuntimeID: "claude"},
	}}
	build := c.testBuild(t, data, c.inputsFor(c.split, path))
	in := jobInputs{engineBinding: build.engines, markdownPath: path}
	require.Nil(t, c.engineCatalog.Get("local-alias"))

	// Fail after generating the agent, retaining the first graph and its steps.
	first, firstOrder := NewJobManager(), NewStepOrderTracker()
	existing := &Job{Name: "agent", RunsOn: "ubuntu-latest", steps: jobsteps.LegacyText([]string{"      - run: echo existing\n"}, nil)}
	require.NoError(t, first.AddJob(existing))
	_, _, err = build.buildInitialJobs(in, data, first, firstOrder)
	require.ErrorContains(t, err, "job 'agent' already exists")
	activation, ok := first.GetJob("activation")
	require.True(t, ok)
	require.True(t, firstOrder.secretRedactionAdded)
	require.Greater(t, len(firstOrder.steps), firstOrder.secretRedactionOrder+1)

	// A checkpoint uploaded too early cannot rely on the failed build's redaction.
	early := NewStepOrderTracker()
	early.MarkAgentExecutionComplete()
	early.RecordArtifactUpload("Upload durable checkpoint artifact", []string{durableStateDirectory + "/bundle/"})
	_, _, err = build.buildInitialJobs(in, data, NewJobManager(), early)
	require.ErrorContains(t, err, "must happen before artifact uploads")
	require.ErrorContains(t, err, "Upload durable checkpoint artifact")

	next, order := NewJobManager(), NewStepOrderTracker()
	installed, result, err := build.buildInitialJobs(in, data, next, order)
	require.NoError(t, err)
	require.True(t, result.hasActivation)
	require.Equal(t, "local-alias", installed.data.Engine.ID)
	require.Equal(t, firstOrder.steps, order.steps)
	require.NoError(t, order.ValidateStepOrdering())
	require.Same(t, existing, first.GetAllJobs()["agent"])
	require.Same(t, activation, first.GetAllJobs()["activation"])
	require.NotSame(t, activation, next.GetAllJobs()["activation"])
	require.Contains(t, next.GetAllJobs()["agent"].Needs, "activation")

	require.Nil(t, c.engineCatalog.Get("local-alias"))
}

func TestDurableRetryIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = "---\non: workflow_dispatch\nstrict: false\nengine:\n  id: copilot\n  cooldown: 0\n  durable: {}\n---\nContinue the task.\n"
	c := newHostContractCompiler(t, "string", "task.md")
	for _, tc := range []struct {
		name, source string
	}{
		{"failed", source + strings.Repeat("x", MaxExpressionSize+1)},
		{"retry", source},
		{"ordinary", strings.Replace(source, "  durable: {}\n", "", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh := newHostContractCompiler(t, "string", "task.md")
			want, wantErr := compileContractHost(fresh, "string", "task.md", tc.source)
			start := len(c.BatchReport().Diagnostics)
			got, err := compileContractHost(c, "string", "task.md", tc.source)
			if tc.name == "failed" {
				require.ErrorContains(t, wantErr, "expression size validation failed")
				require.EqualError(t, err, wantErr.Error())
			} else {
				require.NoError(t, wantErr)
				require.NoError(t, err)
				require.Equal(t, tc.name == "retry", strings.Contains(got, DurableRestoreStepName))
			}
			require.Equal(t, want, got)
			require.Equal(t, fresh.BatchReport().Diagnostics, c.BatchReport().Diagnostics[start:])
		})
	}
}

func TestSafeOutputInputSetupRetry(t *testing.T) {
	t.Chdir(t.TempDir())
	// Use different releases so the batch's once-per-release warnings match fresh compilers.
	const source = `---
on:
  workflow_dispatch:
    inputs:
      repo:
        type: string
engine: claude
strict: false
safe-outputs:
  create-pull-request:
    target-repo: example/${{ inputs.repo }}
sandbox:
  mcp:
    version: "v0.4.34"
mcp-servers:
  example:
    type: http
    url: https://example.com/mcp
    ca-cert-file: ca.pem
---
Run the task.
`
	c := newHostContractCompiler(t, "string", "valid.md")
	_, err := compileContractHost(c, "string", "bad.md", source)
	require.ErrorContains(t, err, "requires MCP Gateway v0.4.35")
	failed := newHostContractCompiler(t, "string", "bad.md")
	_, wantErr := compileContractHost(failed, "string", "bad.md", source)
	require.EqualError(t, wantErr, err.Error())
	require.Equal(t, failed.BatchReport().Diagnostics, c.BatchReport().Diagnostics)
	const valid = "---\non: workflow_dispatch\nengine: copilot\nsafe-outputs:\n  create-issue:\n    max: 1\n---\nRun the task.\n"
	start := len(c.BatchReport().Diagnostics)
	got, err := compileContractHost(c, "string", "valid.md", valid)
	require.NoError(t, err)
	fresh := newHostContractCompiler(t, "string", "valid.md")
	want, err := compileContractHost(fresh, "string", "valid.md", valid)
	require.NoError(t, err)
	require.NotContains(t, got, "GH_AW_INPUT_REPO")
	require.Equal(t, want, got)
	require.Equal(t, fresh.BatchReport().Diagnostics, c.BatchReport().Diagnostics[start:])
}

func TestBuildCacheRetryAfterFailedValidation(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "retry.md"
	const source = `---
on: workflow_dispatch
engine: copilot
strict: false
network:
  allowed: [retry.example.org]
steps:
  - run: python3 --version
---
Run the task.
`
	c := newHostContractCompiler(t, "file", path)
	writeWorkflowFile(t, ".", path, source)
	data, err := c.ParseWorkflowFile(path)
	require.NoError(t, err)
	bad := strings.NewReplacer("retry.example.org", "failed.example.org", "python3", "node").Replace(source)
	_, err = compileContractHost(c, "string", path, bad+strings.Repeat("x", MaxExpressionSize+1))
	require.ErrorContains(t, err, "expression size validation failed")
	require.NoFileExists(t, "retry.lock.yml")

	compile := func(compiler *Compiler) (string, []RuntimeRequirement) {
		t.Helper()
		result, err := compiler.CompileWorkflowDataWithResult(data, path)
		require.NoError(t, err)
		lock, err := os.ReadFile("retry.lock.yml")
		require.NoError(t, err)
		return string(lock), result.RuntimeRequirements
	}
	got, runtimes := compile(c)
	want, freshRuntimes := compile(newHostContractCompiler(t, "file", path))
	require.Equal(t, want, got)
	require.Contains(t, got, "retry.example.org")
	require.NotContains(t, got, "failed.example.org")
	require.Equal(t, freshRuntimes, runtimes)
	require.Len(t, runtimes, 1)
	require.Equal(t, "python", runtimes[0].Runtime.ID)
}

func TestJobCompletionRetry(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "completion.md"
	const source = `---
on: workflow_dispatch
engine:
  id: copilot
  cooldown: 0
permissions:
  contents: read
jobs:
  prepare:
    runs-on: ubuntu-latest
    timeout-minutes: 16
    steps:
      - run: echo prepare
  agent:
    needs: prepare
---
Run the task.
`
	c := newHostContractCompiler(t, "string", path, WithLint(true))
	data, err := c.ParseWorkflowString(source, path)
	require.NoError(t, err)
	prepare := data.Jobs["prepare"].(map[string]any)
	prepare["needs"] = "missing"
	prepare["runs-on"] = "ubuntu-slim"
	_, err = c.CompileToYAML(data, path)
	require.ErrorContains(t, err, "missing")

	delete(prepare, "needs")
	_, err = c.CompileToYAML(data, path)
	require.ErrorContains(t, err, "jobs.prepare.runs-on")

	prepare["runs-on"] = "ubuntu-latest"
	before := len(c.BatchReport().Diagnostics)
	got, err := c.CompileToYAML(data, path)
	require.NoError(t, err)
	jobs := lockJobs(t, got)
	require.Contains(t, parseNeedsField(jobs["agent"]["needs"]), "prepare")
	require.Contains(t, parseNeedsField(jobs["conclusion"]["needs"]), "prepare")
	require.Equal(t, "ubuntu-latest", jobs["prepare"]["runs-on"])

	fresh := newHostContractCompiler(t, "string", path, WithLint(true))
	parsed, err := fresh.ParseWorkflowString(source, path)
	require.NoError(t, err)
	start := len(fresh.BatchReport().Diagnostics)
	want, err := fresh.CompileToYAML(parsed, path)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, fresh.BatchReport().Diagnostics[start:], c.BatchReport().Diagnostics[before:])
}

func TestCompilerFailedRunIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = `---
on: workflow_dispatch
engine: copilot
strict: false
sandbox:
  mcp:
    version: "v0.5.19"
steps:
  - run: echo agent
    network: {}
pre-steps:
  - run: echo pre
    network: {}
pre-agent-steps:
  - run: echo before
    network: {}
post-steps:
  - run: echo post
    network: {}
jobs:
  prepare:
    runs-on: ubuntu-latest
    steps:
      - run: echo prepare
        network: {}
  check:
    runs-on: ubuntu-latest
    steps:
      - run: echo check
        network: {}
---
Run the task.
`
	c := newHostContractCompiler(t, "string", "valid.md")
	data, err := c.ParseWorkflowString(source, "valid.md")
	require.NoError(t, err)
	require.Equal(t, 4, data.SandboxedAgentStepCount)
	require.Equal(t, "pre-steps", data.SandboxedInstallSection)
	for i, section := range []stepList{data.Steps, data.PreSteps, data.PreAgentSteps, data.PostSteps} {
		require.Equal(t, fmt.Sprintf("%06d", i+1), section[0]["env"].(map[string]any)[sandboxedRunStepIndexEnv])
	}

	invalid := strings.Replace(source, "echo post", "gh issue create --title bug", 1)
	_, err = c.ParseWorkflowString(invalid, "retry.md")
	require.ErrorContains(t, err, "safe-outputs.create-issue")
	retry, err := c.ParseWorkflowString(`---
on: workflow_dispatch
engine: copilot
post-steps:
  - run: echo post
    network: {}
---
Run the task.
`, "retry.md")
	require.NoError(t, err)
	require.Equal(t, 1, retry.SandboxedAgentStepCount)
	require.Equal(t, "post-steps", retry.SandboxedInstallSection)
	require.Equal(t, "000001", retry.PostSteps[0]["env"].(map[string]any)[sandboxedRunStepIndexEnv])

	// Fail after building jobs, then compile an already parsed workflow.
	// Use a different release so the batch's once-per-release warning still fires for valid.md.
	bad := strings.Replace(source, "engine: copilot", "engine: claude", 1)
	_, err = compileContractHost(c, "string", "bad.md", bad+strings.Repeat("x", MaxExpressionSize+1))
	require.ErrorContains(t, err, "expression size validation failed")

	require.Empty(t, c.markdownPath)
	before := len(c.BatchReport().Diagnostics)
	got, err := c.CompileToYAML(data, "valid.md")
	require.NoError(t, err)
	require.Regexp(t, `GH_AW_AWF_STEP_INDEX: ["']?000005`, got)
	require.Regexp(t, `GH_AW_AWF_STEP_INDEX: ["']?000006`, got)
	fresh := newHostContractCompiler(t, "string", "valid.md")
	parsed, err := fresh.ParseWorkflowString(source, "valid.md")
	require.NoError(t, err)
	start := len(fresh.BatchReport().Diagnostics)
	want, err := fresh.CompileToYAML(parsed, "valid.md")
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, fresh.BatchReport().Diagnostics[start:], c.BatchReport().Diagnostics[before:])
	again, err := c.CompileToYAML(data, "valid.md")
	require.NoError(t, err)
	require.Equal(t, want, again, "custom job step numbering must restart after the parsed agent steps")
}

// Review intentional compiler changes before refreshing with:
// go test ./pkg/workflow -run '^TestCompilerHostContract$' -update
func TestCompilerHostContract(t *testing.T) {
	// Debug loggers read the environment at package init, before t.Setenv can
	// prevent timed debug messages from interleaving with compiler diagnostics.
	if os.Getenv("GH_AW_TEST_HOST_CONTRACT") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-update="+flag.Lookup("update").Value.String())
		cmd.Env = []string{
			"GH_AW_TEST_HOST_CONTRACT=1", "GH_HOST=github.com", "GH_AW_DEFAULT_UTC=+00:00",
			"NO_COLOR=1", "PATH=", "HOME=.", "TZ=UTC", "TMPDIR=" + t.TempDir(),
		}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		return
	}

	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	http.DefaultTransport = engineReleaseRoundTripper(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected network request to %s", req.URL.Host)
		return nil, errors.New("offline compilation")
	})

	packageDir, err := os.Getwd()
	require.NoError(t, err)
	var baseline strings.Builder
	for _, fixture := range []struct {
		name, frontmatter string
	}{
		{"imported", `on: workflow_dispatch
engine:
  id: harness-engine
  model: copilot/gpt-5
imports:
  - shared/engine.md`},
		{"reusable", `on:
  workflow_call:
    secrets:
      REPORT_KEY:
        required: true
engine: copilot`},
		{"staged", `on: workflow_dispatch
engine: copilot
safe-outputs:
  staged: true
  create-issue:
    max: 1`},
		{"gemini-steering", `on: workflow_dispatch
engine:
  id: gemini-experimental
  cooldown: 0
safe-outputs:
  steer: true`},
		{"durable-input", `on:
  workflow_dispatch:
    inputs:
      repo:
        type: string
engine:
  id: copilot
  durable:
    retention-days: 7
safe-outputs:
  create-pull-request:
    target-repo: example/${{ inputs.repo }}`},
		{"invalid", `on: workflow_dispatch
engine: copilot
safe-outputs:
  dispatch-workflow:
    workflows: [invalid, missing]`},
	} {
		permissions := "\npermissions:\n  contents: read\n  copilot-requests: none\n"
		if fixture.name == "gemini-steering" {
			permissions += "  issues: read\n"
		}
		source := "---\n" + fixture.frontmatter + permissions + "---\n# Host contract\nSummarize changes.\n"
		for _, host := range []string{"file", "string", "verification"} {
			t.Logf("%s/%s", fixture.name, host)
			fmt.Fprintf(&baseline, "[%s/%s]\n", fixture.name, host)
			checkContractHost(t, &baseline, host, fixture.name, source)
		}
	}
	t.Chdir(packageDir)
	golden.RequireEqual(t, baseline.String())
}

func TestCompilerHostDiagnosticSink(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
  copilot-requests: none
---
@include? missing.md
Summarize changes.
`
	compile := func(c *Compiler) string {
		return testutil.CaptureStderr(t, func() {
			_, err := compileContractHost(c, "string", "example.md", source)
			require.NoError(t, err)
		})
	}
	cli := newHostContractCompiler(t, "string", "example.md")
	want := compile(cli)
	require.Contains(t, want, "Deprecated syntax")
	require.Contains(t, want, "Could not validate engine.cooldown")

	var sink strings.Builder
	host := newHostContractCompiler(t, "string", "example.md", WithDiagnosticSink(&sink))
	require.Empty(t, compile(host))
	require.Equal(t, want, sink.String())
	wantReport, gotReport := cli.BatchReport(), host.BatchReport()
	require.Equal(t, wantReport.WarningCount, gotReport.WarningCount)
	require.Equal(t, wantReport.Diagnostics, gotReport.Diagnostics)
}

func TestCompilerHostInvalidOutput(t *testing.T) {
	body := strings.Repeat("x", MaxExpressionSize+1)
	source := "---\non: workflow_dispatch\nengine: copilot\nstrict: false\ninlined-imports: true\n---\n# Oversized\n\n" + body + "\n"
	for _, tt := range []struct {
		name        string
		host        string
		existingYML bool
	}{
		{name: "string", host: "string"},
		{name: "verification", host: "verification"},
		{name: "file", host: "file"},
		{name: "no-emit", host: "no-emit"},
		{name: "no-emit preserves existing diagnostic", host: "no-emit", existingYML: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const path = "oversized.md"
			const diagnosticPath = "oversized.invalid.yml"
			if tt.host != "string" {
				require.NoError(t, os.WriteFile(path, []byte(source), constants.FilePermSensitive))
			}
			if tt.existingYML {
				require.NoError(t, os.WriteFile(diagnosticPath, []byte("original diagnostic"), constants.FilePermSensitive))
			}
			want := hostContractTree(t)
			c := newHostContractCompiler(t, tt.host, path)
			output, err := compileContractHost(c, tt.host, path, source)
			require.ErrorContains(t, err, "expression size validation failed")
			require.Empty(t, output)
			if tt.host == "file" {
				raw, err := os.ReadFile(diagnosticPath)
				require.NoError(t, err)
				require.Contains(t, string(raw), body)
				want[diagnosticPath] = string(raw)
			}
			got := hostContractTree(t)
			require.Len(t, got, len(want))
			require.Equal(t, want, got)
		})
	}
}

func checkContractHost(t *testing.T, baseline *strings.Builder, host, name, source string) {
	t.Chdir(t.TempDir())
	path := filepath.Join(constants.WorkflowsDir, name+".md")
	shared := filepath.Join(constants.WorkflowsDir, "shared", "engine.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(shared), constants.DirPermOwnerOnly))
	require.NoError(t, os.WriteFile(shared, []byte(hostContractEngine), constants.FilePermSensitive))
	require.NoError(t, os.WriteFile(path, []byte(source), constants.FilePermSensitive))
	want := hostContractTree(t)

	var output string
	var err error
	c := newHostContractCompiler(t, host, path)
	stderr := testutil.CaptureStderr(t, func() {
		output, err = compileContractHost(c, host, path, source)
	})
	fmt.Fprintf(baseline, "stderr: %q\n", filepath.ToSlash(stderr))
	for _, d := range c.BatchReport().Diagnostics {
		fmt.Fprintf(baseline, "diagnostic: %s %s %q\n", filepath.ToSlash(d.Path), d.Level, d.Message)
	}
	if name == "invalid" {
		require.Error(t, err)
		require.Empty(t, output)
		require.ErrorContains(t, err, "Found 2 dispatch-workflow errors:")
		fmt.Fprintf(baseline, "error: %q\n", filepath.ToSlash(err.Error()))
	} else {
		require.NoError(t, err, "%s", stderr)
		if host == "file" {
			lock := stringutil.MarkdownToLockFile(path)
			raw, readErr := os.ReadFile(lock)
			require.NoError(t, readErr)
			output = string(raw)
			want[filepath.ToSlash(lock)] = output
		}
		require.NotEmpty(t, output)
		if name == "staged" {
			require.True(t, testAWFConfigPayloadRE.MatchString(output), "missing AWF config")
			require.True(t, testContainerPinRE.MatchString(output), "missing container digest")
		}
		// Fingerprint every byte, including headers, inline prompts and runtime pins.
		fmt.Fprintf(baseline, "yaml sha256: %x\n", sha256.Sum256([]byte(output)))
	}
	require.Equal(t, want, hostContractTree(t))
}

func newHostContractCompiler(t *testing.T, host, path string, options ...CompilerOption) *Compiler {
	var c *Compiler
	if host == "verification" {
		c = NewAuthorizationVerificationCompiler(".")
	} else {
		c = NewCompiler(append(options, WithWorkflowIdentifier(filepath.ToSlash(path)))...)
		c.noEmit = host == "no-emit"
		c.gitRoot = "."
		c.actionResolver = actioncache.NewOfflineActionResolver(c.GetSharedActionCache())
		c.getSharedImportCache().SetLocalOnlyRoot(".")
		c.priorManifests = map[string]*lockmanifest.Manifest{
			stringutil.MarkdownToLockFile(path): {Version: lockmanifest.Version},
		}
	}
	c.engineReleaseNow = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	c.engineReleaseCache = &engineReleaseCache{entries: map[string]engineReleaseMetadata{}}
	// Bypass TestMain's fallback so the file host checks a pinned release response.
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(req *http.Request) (*http.Response, error) {
		tag, ok := strings.CutPrefix(req.URL.Path, "/repos/github/copilot-cli/releases/tags/")
		if (host != "file" && host != "no-emit") || req.URL.Host != "api.github.com" || !ok || tag == "" {
			t.Errorf("unexpected release metadata request for %s: %s", host, req.URL)
			return nil, errors.New("unexpected release metadata request")
		}
		body := fmt.Sprintf(`{"tag_name":%q,"published_at":"2020-01-01T00:00:00Z"}`, tag)
		return engineReleaseResponse(body, http.StatusOK), nil
	})}
	c.SetRepositorySlug("example/project")
	return c
}

func compileContractHost(c *Compiler, host, path, source string) (string, error) {
	switch host {
	case "file", "no-emit":
		return "", c.CompileWorkflow(path)
	case "string":
		data, err := c.ParseWorkflowString(source, path)
		if err != nil {
			return "", err
		}
		return c.CompileToYAML(data, path)
	default:
		_, output, _, err := c.CompileAuthorizationSnapshot(path)
		return output, err
	}
}

func hostContractTree(t *testing.T) map[string]string {
	t.Helper()
	files := make(map[string]string)
	require.NoError(t, fs.WalkDir(os.DirFS("."), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	}))
	return files
}
