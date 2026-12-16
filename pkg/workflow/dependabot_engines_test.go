//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDependabotCompiledEngineDependencies(t *testing.T) {
	engines := []struct {
		id, pkg string
		version constants.Version
	}{
		{"copilot", "@github/copilot", constants.DefaultCopilotVersion},
		{"claude", "@anthropic-ai/claude-code", constants.DefaultClaudeCodeVersion},
		{"codex", "@openai/codex", constants.DefaultCodexVersion},
		{"gemini", "@google/gemini-cli", constants.DefaultGeminiVersion},
		{"pi", "@earendil-works/pi-coding-agent", constants.DefaultPiVersion},
	}
	for _, engine := range engines {
		for _, override := range []string{"", "1.2.3"} {
			t.Run(engine.id+"/"+override, func(t *testing.T) {
				c := NewCompiler()
				source := "engine: " + engine.id + "\n"
				expected := string(engine.version)
				if override != "" {
					source = fmt.Sprintf("engine:\n  id: %s\n  version: %q\n", engine.id, override)
					expected = override
				}
				data, err := c.ParseWorkflowString("---\non: push\n"+source+"---\n# Test\n", "dependabot-engine.md")
				require.NoError(t, err)
				assert.Equal(t, []NpmDependency{{Name: engine.pkg, Version: expected}}, c.collectNpmDependencies([]*WorkflowData{data}))
				assert.Empty(t, extractNpxPackages(data), "engine dependencies must not enter general npm validation")
			})
		}
	}
	t.Run("omitted engine and compiler override", func(t *testing.T) {
		for _, override := range []string{"", "claude"} {
			c := NewCompiler(WithEngineOverride(override))
			data, err := c.ParseWorkflowString("---\non: push\n---\n# Test\n", "dependabot-default.md")
			require.NoError(t, err)
			expected := NpmDependency{Name: "@github/copilot", Version: string(constants.DefaultCopilotVersion)}
			if override == "claude" {
				expected = NpmDependency{Name: "@anthropic-ai/claude-code", Version: string(constants.DefaultClaudeCodeVersion)}
			}
			assert.Equal(t, []NpmDependency{expected}, c.collectNpmDependencies([]*WorkflowData{data}))
		}
	})
}

func TestDependabotEngineDependencyPrecedence(t *testing.T) {
	c := NewCompiler()
	data := []*WorkflowData{
		{Engine: &EngineConfig{ID: "codex", Version: "1.0.0"}, Steps: "npx zod@3.0.0"},
		{Engine: &EngineConfig{ID: "claude", Version: "2.0.0"}},
		{Engine: &EngineConfig{ID: "codex", Version: "3.0.0"}, Steps: "npx @openai/codex@4.0.0\nnpx zod@2.0.0"},
	}
	assert.Equal(t, []NpmDependency{
		{Name: "@anthropic-ai/claude-code", Version: "2.0.0"},
		{Name: "@openai/codex", Version: "4.0.0"},
		{Name: "zod", Version: "2.0.0"},
	}, c.collectNpmDependencies(data))
	for _, id := range []string{"copilot", "claude", "codex", "gemini", "pi", "unknown", "custom", "agy"} {
		assert.Empty(t, c.collectNpmDependencies([]*WorkflowData{{Engine: &EngineConfig{ID: id, Version: "${{ inputs.version }}"}}}))
		assert.Empty(t, c.collectNpmDependencies([]*WorkflowData{{Engine: &EngineConfig{ID: id, Command: "my-cli"}}}))
	}
	assert.Empty(t, c.collectNpmDependencies([]*WorkflowData{{Engine: &EngineConfig{ID: "unknown"}}, {Engine: &EngineConfig{ID: "custom"}}, {Engine: &EngineConfig{ID: "agy"}}}))
	assert.Equal(t, []NpmDependency{{Name: "@openai/codex", Version: string(constants.DefaultCodexVersion)}},
		c.collectNpmDependencies([]*WorkflowData{{Engine: &EngineConfig{ID: "codex-experimental"}}}))
}

func TestDependabotDetectionEngineDependencies(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "claude", Version: "2.0.0"},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
			EngineConfig: &EngineConfig{ID: "codex", Version: "3.0.0"},
		}},
	}
	assert.Equal(t, []NpmDependency{
		{Name: "@anthropic-ai/claude-code", Version: "2.0.0"},
		{Name: "@openai/codex", Version: "3.0.0"},
	}, c.collectNpmDependencies([]*WorkflowData{data}))
	data.SafeOutputs.ThreatDetection.EngineDisabled = true
	assert.Equal(t, []NpmDependency{{Name: "@anthropic-ai/claude-code", Version: "2.0.0"}},
		c.collectNpmDependencies([]*WorkflowData{data}))
	data.SafeOutputs.ThreatDetection = &ThreatDetectionConfig{}
	data.Engine = &EngineConfig{ID: "pi", Version: "4.0.0"}
	assert.Equal(t, []NpmDependency{
		{Name: "@earendil-works/pi-coding-agent", Version: "4.0.0"},
	}, c.collectNpmDependencies([]*WorkflowData{data}))
	data.Engine.Command = "custom-pi"
	assert.Equal(t, []NpmDependency{
		{Name: "@earendil-works/pi-coding-agent", Version: "4.0.0"},
	}, c.collectNpmDependencies([]*WorkflowData{data}), "the detector installs stock Pi")
}

func TestDependabotCompiledSDKDependencies(t *testing.T) {
	c := NewCompiler()
	data, err := c.ParseWorkflowString("---\non: push\nengine:\n  id: copilot\n  version: '1.2.3'\n  copilot-sdk: true\n---\n# Test\n", "dependabot-sdk.md")
	require.NoError(t, err)
	assert.Equal(t, []NpmDependency{
		{Name: "@github/copilot", Version: "1.2.3"},
	}, c.collectNpmDependencies([]*WorkflowData{data}))
}

func TestDependabotExternalDetectorInstallsCopilotDespiteCustomCommand(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{
		Engine:         &EngineConfig{ID: "copilot", Version: "1.2.3", Command: "custom-copilot"},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): true}},
		SafeOutputs:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	assert.Equal(t, []NpmDependency{{Name: "@github/copilot", Version: "1.2.3"}},
		c.collectNpmDependencies([]*WorkflowData{data}))
	data.WorkflowPolicy.Features[string(constants.GHAWDetectionFeatureFlag)] = false
	assert.Equal(t, []NpmDependency{{Name: "@github/copilot", Version: "1.2.3"}}, c.collectNpmDependencies([]*WorkflowData{data}))
	data.WorkflowPolicy.Features[string(constants.GHAWDetectionFeatureFlag)] = true
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "copilot", Version: "2.3.4", CopilotSDK: true}
	assert.Equal(t, []NpmDependency{
		{Name: "@github/copilot", Version: "2.3.4"},
	}, c.collectNpmDependencies([]*WorkflowData{data}))
	assert.Equal(t, []string{"/.github/gh-aw-dependencies/copilot-sdk/node"},
		requireFrozenSDKInventories(t, c, []*WorkflowData{data}, testutil.TempDir(t, "detector-sdk-inventory")))
}

func TestDependabotCopilotSDKDependencies(t *testing.T) {
	for _, test := range []struct {
		name, command, driver, inline, ecosystem, pkg, version string
	}{
		{"node", "", "", "", "npm", "node", ""},
		{"typescript", "ts-node driver.ts", "", "", "npm", "typescript", ""},
		{"python driver", "", "driver.py", "", "pip", "github-copilot-sdk", "==" + string(constants.DefaultCopilotSDKVersion)},
		{"python command", "python3 driver.py", "", "", "pip", "github-copilot-sdk", "==" + string(constants.DefaultCopilotSDKVersion)},
		{"go command", "go run driver.go", "", "", "go", "github.com/github/copilot-sdk/go", "v" + string(constants.DefaultCopilotSDKVersion)},
		{"inline node", "", "", "javascript", "npm", "node", ""},
		{"inline python", "", "", "python", "pip", "github-copilot-sdk", "==" + string(constants.DefaultCopilotSDKVersion)},
		{"inline go", "", "", "go", "go", "github.com/github/copilot-sdk/go", "v" + string(constants.DefaultCopilotSDKVersion)},
		{"rust is not npm", "cargo run", "", "", "npm", "", ""},
		{"dotnet is not npm", "dotnet run", "", "", "npm", "", ""},
		{"java is not npm", "java driver.java", "", "", "npm", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := NewCompiler()
			config := &EngineConfig{ID: "copilot", Version: "1.2.3", CopilotSDK: true, Command: test.command, Driver: test.driver}
			if test.inline != "" {
				config.InlineDriver = &InlineEngineDriver{Runtime: test.inline, Source: "inline"}
			}
			data := []*WorkflowData{{Engine: config}}
			switch test.ecosystem {
			case "npm":
				dirs := requireFrozenSDKInventories(t, c, data, testutil.TempDir(t, "sdk-inventory"))
				if test.pkg != "" {
					assert.Equal(t, []string{"/.github/gh-aw-dependencies/copilot-sdk/" + test.pkg}, dirs)
				} else {
					assert.Empty(t, dirs)
				}
				if test.command == "" {
					assert.Equal(t, []NpmDependency{{Name: "@github/copilot", Version: "1.2.3"}}, c.collectNpmDependencies(data))
				} else {
					assert.Empty(t, c.collectNpmDependencies(data))
				}
			case "pip":
				assert.Equal(t, []PipDependency{{Name: test.pkg, Version: test.version}}, c.collectPipDependencies(data))
				assert.NotContains(t, c.collectNpmDependencies(data), NpmDependency{Name: "@microsoft/copilot-sdk", Version: string(constants.DefaultCopilotSDKNPMVersion)})
			case "go":
				assert.Equal(t, []GoDependency{{Path: test.pkg, Version: test.version}}, c.collectGoDependencies(data))
			}
		})
	}
}

func requireFrozenSDKInventories(t *testing.T, c *Compiler, data []*WorkflowData, configDir string) []string {
	t.Helper()
	dirs, err := c.generateCopilotSDKNpmInventories(data, configDir)
	require.NoError(t, err)
	return dirs
}

func TestGenerateDependabotManifests_FrozenSDKGraphs(t *testing.T) {
	c := NewFileCompiler(CompilerOptions{StrictMode: true})
	configDir := filepath.Join(testutil.TempDir(t, "frozen-sdk"), ".github")
	workflowDir := filepath.Join(configDir, "workflows")
	require.NoError(t, os.MkdirAll(workflowDir, 0o755))
	setupFakeFailingNpm(t) // A frozen-only inventory does not invoke npm at all.
	configPath := filepath.Join(configDir, "dependabot.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(`version: 2
registries:
  private-npm:
    type: npm-registry
    url: https://registry.example.com
updates:
  - package-ecosystem: npm
    directory: /.github/workflows
    registries: [private-npm]
    schedule:
      interval: weekly
      day: monday
`), 0o644))

	data := []*WorkflowData{
		{Engine: &EngineConfig{ID: "copilot", CopilotSDK: true, Command: "node driver.js"}},
		{Engine: &EngineConfig{ID: "copilot", CopilotSDK: true, Command: "ts-node driver.ts"}},
	}
	require.NoError(t, c.GenerateDependabotManifests(context.Background(), data, workflowDir, false))
	require.NoError(t, c.GenerateDependabotManifests(context.Background(), data, workflowDir, false)) // no duplicate entries
	assert.NoFileExists(t, filepath.Join(workflowDir, "package.json"))
	assert.NoFileExists(t, filepath.Join(workflowDir, "package-lock.json"))

	configYAML, err := os.ReadFile(configPath)
	require.NoError(t, err)
	var config DependabotConfig
	require.NoError(t, yaml.Unmarshal(configYAML, &config))
	assert.Contains(t, config.Extra, "registries")
	require.Len(t, config.Updates, 3)
	assert.Equal(t, "/.github/workflows", config.Updates[0].Directory)
	assert.Contains(t, config.Updates[0].Extra, "registries")
	assert.Equal(t, "monday", config.Updates[0].Schedule.Extra["day"])
	for i, graph := range []struct {
		variant, manifest, lock string
		direct                  []string
	}{
		{"node", setup.CopilotSDKNodeManifest, setup.CopilotSDKNodeLock, []string{"@microsoft/copilot-sdk", "undici"}},
		{"typescript", setup.CopilotSDKTypeScriptManifest, setup.CopilotSDKTypeScriptLock, []string{"@microsoft/copilot-sdk", "undici", "ts-node", "typescript"}},
	} {
		update := config.Updates[i+1]
		assert.Equal(t, "npm", update.PackageEcosystem)
		assert.Equal(t, "/.github/gh-aw-dependencies/copilot-sdk/"+graph.variant, update.Directory)
		assert.NotContains(t, update.Extra, "registries")
		if assert.NotNil(t, update.PullRequestLimit) {
			assert.Zero(t, *update.PullRequestLimit)
		}

		dir := filepath.Join(configDir, "gh-aw-dependencies", "copilot-sdk", graph.variant)
		require.NoFileExists(t, filepath.Join(dir, ".npmrc"))
		manifest, err := os.ReadFile(filepath.Join(dir, "package.json"))
		require.NoError(t, err)
		lock, err := os.ReadFile(filepath.Join(dir, "package-lock.json"))
		require.NoError(t, err)
		assert.Equal(t, graph.manifest, string(manifest))
		assert.Equal(t, graph.lock, string(lock))
		var pkg PackageJSON
		require.NoError(t, json.Unmarshal(manifest, &pkg))
		for _, dep := range graph.direct {
			assert.Contains(t, pkg.Dependencies, dep)
		}
	}
}

func TestDependabotDeclarativeEngineDependencies(t *testing.T) {
	c := NewCompiler()
	dir := testutil.TempDir(t, "dependabot-engines")
	var workflows []*WorkflowData
	for i, manager := range []string{"npm", "pip", "go"} {
		pkg := []string{"@example/agent", "example-agent", "example.com/agent"}[i]
		version := []string{"1.2.3", "2.3.4", "v3.4.5"}[i]
		definition := fmt.Sprintf(`---
engine:
  id: example-agent
  behaviors:
    installation:
      package-manager: %s
      package-name: %q
      version: %q
    execution:
      command-name: example-agent
---
`, manager, pkg, version)
		shared := filepath.Join(dir, manager+".md")
		require.NoError(t, os.WriteFile(shared, []byte(definition), 0644))
		main := filepath.Join(dir, "workflow-"+manager+".md")
		require.NoError(t, os.WriteFile(main, []byte("---\non: push\nimports:\n  - "+manager+".md\n---\n# Test\n"), 0644))
		data, err := c.ParseWorkflowFile(main)
		require.NoError(t, err)
		workflows = append(workflows, data)
	}

	// All three metadata snapshots must survive registry resets and reused IDs.
	assert.Equal(t, []NpmDependency{{Name: "@example/agent", Version: "1.2.3"}}, c.collectNpmDependencies(workflows))
	assert.Equal(t, []PipDependency{{Name: "example-agent", Version: "==2.3.4"}}, c.collectPipDependencies(workflows))
	assert.Equal(t, []GoDependency{{Path: "example.com/agent", Version: "v3.4.5"}}, c.collectGoDependencies(workflows))
	workflows[0].Engine.Version = "4.5.6"
	assert.Equal(t, []NpmDependency{{Name: "@example/agent", Version: "4.5.6"}}, c.collectNpmDependencies(workflows))
	workflows[0].Engine.Version = "${{ inputs.version }}"
	assert.Empty(t, c.collectNpmDependencies(workflows))
}

func TestDependabotDeclarativeVersionAndDetectionMetadata(t *testing.T) {
	c := NewCompiler()
	dir := testutil.TempDir(t, "dependabot-definition")
	shared := filepath.Join(dir, "engine.md")
	require.NoError(t, os.WriteFile(shared, []byte(`---
engine:
  id: example-agent
  version: "1.9.0"
  detection-engine: codex
  behaviors:
    installation:
      package-manager: npm
      package-name: "@example/agent"
      version: "1.2.3"
    execution:
      command-name: example-agent
---
`), 0644))
	main := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(main, []byte("---\non: push\nimports:\n  - engine.md\n---\n# Test\n"), 0644))
	data, err := c.ParseWorkflowFile(main)
	require.NoError(t, err)
	assert.Equal(t, "1.9.0", data.Engine.Version)
	assert.Equal(t, []NpmDependency{{Name: "@example/agent", Version: "1.9.0"}},
		c.collectNpmDependencies([]*WorkflowData{data}))
	// Simulate a later workflow replacing the custom catalog entry.
	c.engineCatalog.Register(&EngineDefinition{ID: "example-agent", DetectionEngine: "claude"})
	data.SafeOutputs = &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}
	// Bundled detection ignores the definition fallback and reuses this package.
	assert.Equal(t, []NpmDependency{{Name: "@example/agent", Version: "1.9.0"}}, c.collectNpmDependencies([]*WorkflowData{data}))
	// The deprecated flag also ignores the definition fallback.
	data.WorkflowPolicy.Features = map[string]any{"gh-aw-detection": false}
	assert.Equal(t, []NpmDependency{
		{Name: "@example/agent", Version: "1.9.0"},
	}, c.collectNpmDependencies([]*WorkflowData{data}))
}

func TestDependabotInterleavedImportedDetector(t *testing.T) {
	t.Chdir(t.TempDir())
	const definition = `---
engine:
  id: example-detector
  version: %q
  behaviors:
    secret-strategy: universal-llm-consumer
    harness-script: 'process.exit(0)'
    installation:
      package-manager: npm
      package-name: "@example/detector"
      version: "1.2.3"
    execution:
      command-name: example-detector
---
`
	const source = `---
on: workflow_dispatch
engine: copilot
imports: [first.md]
safe-outputs:
  noop:
  threat-detection:
    engine: example-detector
    model: copilot/gpt-5
---
Inspect.
`
	writeWorkflowFile(t, ".", "first.md", fmt.Sprintf(definition, "1.9.0"))
	writeWorkflowFile(t, ".", "second.md", fmt.Sprintf(definition, "2.0.0"))
	c := newHostContractCompiler(t, "string", "a.md", WithEngineOverride("copilot"))
	overridden := strings.Replace(source, "engine: copilot", "engine: claude", 1)
	a, err := c.ParseWorkflowString(overridden, "a.md")
	require.NoError(t, err)
	require.Equal(t, "copilot", a.Engine.ID)
	b, err := c.ParseWorkflowString(strings.Replace(source, "first.md", "second.md", 1), "b.md")
	require.NoError(t, err)
	renderer := newHostContractCompiler(t, "string", "a.md")
	got, err := renderer.CompileToYAML(a, "a.md")
	require.NoError(t, err)
	want, err := compileContractHost(newHostContractCompiler(t, "string", "a.md"), "string", "a.md", source)
	require.NoError(t, err)
	detection := extractJobSection(got, "detection")
	require.Contains(t, detection, "@example/detector@1.9.0")
	require.Equal(t, extractJobSection(want, "detection"), detection)
	require.Contains(t, c.collectNpmDependencies([]*WorkflowData{a}), NpmDependency{Name: "@example/detector", Version: "1.9.0"})
	require.Contains(t, c.collectNpmDependencies([]*WorkflowData{b}), NpmDependency{Name: "@example/detector", Version: "2.0.0"})
	require.Nil(t, renderer.engineCatalog.Get("example-detector"))
}
