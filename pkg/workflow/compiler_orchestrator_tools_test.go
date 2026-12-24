//go:build !integration

package workflow

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileExcludedEnvWithFrontmatterShorthands(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter string
	}{
		{"object trigger", "on:\n  workflow_dispatch:"},
		{"integer max", "on:\n  workflow_dispatch:\nsafe-outputs: { noop: { max: 1 } }"},
		{"string trigger", "on: workflow_dispatch"},
		{"both shorthands", "on: workflow_dispatch\nsafe-outputs: { noop: { max: 1 } }"},
		{"disabled github tool", "on: workflow_dispatch\ntools: { github: false }"},
		{"restricted bash allow-list", "on: workflow_dispatch\ntools: { bash: [echo] }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "test.md")
			content := fmt.Sprintf("---\n%s\nengine: copilot\nexcluded-env:\n  - OTEL_EXPORTER_OTLP_HEADERS\n  - WORKFLOW_PRIVATE_HEADER\n---\nSay hello.\n", tt.frontmatter)
			require.NoError(t, os.WriteFile(path, []byte(content), 0600))

			compiler := NewCompiler()
			stderr := testutil.CaptureStderr(t, func() {
				require.NoError(t, compiler.CompileWorkflow(path))
			})
			assert.NotContains(t, stderr, "Failed to parse frontmatter config")
			lock, err := os.ReadFile(filepath.Join(dir, "test.lock.yml"))
			require.NoError(t, err)
			assert.Contains(t, string(lock), "--exclude-env OTEL_EXPORTER_OTLP_HEADERS")
			assert.Contains(t, string(lock), "--exclude-env WORKFLOW_PRIVATE_HEADER")
		})
	}
}

func TestToolCapabilitiesUseDecodedMainEngine(t *testing.T) {
	compiler := NewCompiler()
	dir := t.TempDir()
	source := &parser.FrontmatterResult{Frontmatter: map[string]any{}}
	setup := &engineSetupResult{
		agenticEngine: NewCodexEngine(),
		importsResult: &parser.ImportsResult{},
		engineConfig:  &EngineConfig{MaxContinuations: 2, Bare: true},
	}

	// Imported defaults are not requests from the main workflow.
	_, err := compiler.resolveToolsConfiguration(source, "", dir, setup)
	require.NoError(t, err)
	assert.Zero(t, compiler.BatchReport().WarningCount)

	setup.mainEngine.Config = &EngineConfig{Bare: true}
	stderr := testutil.CaptureStderr(t, func() {
		_, err = compiler.resolveToolsConfiguration(source, "", dir, setup)
	})
	require.NoError(t, err)
	assert.Contains(t, stderr, "does not support bare mode")

	setup.mainEngine.Config = &EngineConfig{MaxContinuations: 2}
	_, err = compiler.resolveToolsConfiguration(source, "", dir, setup)
	require.ErrorContains(t, err, "max-continuations")
}

// TestProcessToolsAndMarkdown_BasicTools tests basic tools processing
func TestProcessToolsAndMarkdown_BasicTools(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-basic")

	testContent := `---
on: push
engine: copilot
tools:
  bash:
    - echo
  github:
    mode: remote
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	var output strings.Builder
	compiler := NewCompiler(WithDiagnosticSink(&output))

	// Parse frontmatter
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	// Get agentic engine
	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	// Create empty imports result
	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	assert.NotEmpty(t, result.tools, "Tools should be extracted")
	assert.NotEmpty(t, result.markdownContent, "Markdown should be extracted")
	assert.Empty(t, output.String())
	assert.Zero(t, compiler.BatchReport().WarningCount)
}

// TestProcessToolsAndMarkdown_ToolsMerging tests tools merging from imports and includes
func TestProcessToolsAndMarkdown_ToolsMerging(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-merging")

	// Create an include file with tools
	includeContent := `---
tools:
  bash:
    - ls
---

# Included
`
	includeFile := filepath.Join(tmpDir, "include.md")
	require.NoError(t, os.WriteFile(includeFile, []byte(includeContent), 0644))

	testContent := `---
on: push
engine: copilot
tools:
  bash:
    - echo
---

@include(include.md)

# Main Workflow
`

	testFile := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	// Tools should be merged
	assert.NotEmpty(t, result.tools)
}

// TestProcessToolsAndMarkdown_MCPServers tests MCP server configuration
func TestProcessToolsAndMarkdown_MCPServers(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-mcp")

	testContent := `---
on: push
engine: copilot
mcp-servers:
  test-server:
    command: node
    args:
      - server.js
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	// MCP servers should be merged into tools
	assert.NotEmpty(t, result.tools)
}

// TestProcessToolsAndMarkdown_RuntimesMerging tests runtimes merging
func TestProcessToolsAndMarkdown_RuntimesMerging(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-runtimes")

	testContent := `---
on: push
engine: copilot
runtimes:
  node:
    version: "24"
  python:
    version: "3.11"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	assert.NotEmpty(t, result.runtimes, "Runtimes should be extracted")
}

// TestProcessToolsAndMarkdown_ToolsTimeout tests tools timeout extraction
func TestProcessToolsAndMarkdown_ToolsTimeout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-timeout")

	testContent := `---
on: push
engine: copilot
tools:
  timeout: 600
  bash:
    - echo
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "600", result.toolsTimeout, "Tools timeout should be extracted")
}

// TestProcessToolsAndMarkdown_StartupTimeout tests startup timeout extraction
func TestProcessToolsAndMarkdown_StartupTimeout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-startup-timeout")

	testContent := `---
on: push
engine: copilot
tools:
  startup-timeout: 120
  bash:
    - echo
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "120", result.toolsStartupTimeout, "Startup timeout should be extracted")
}

// TestProcessToolsAndMarkdown_InvalidTimeout tests invalid timeout values
func TestProcessToolsAndMarkdown_InvalidTimeout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-invalid-timeout")

	testContent := `---
on: push
engine: copilot
tools:
  timeout: "not-a-number"
  lsp:
    languages: [typescript]
    agent: true
  bash:
    - echo
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	var output strings.Builder
	compiler := NewCompiler(WithDiagnosticSink(&output))

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	const first = "import 'shared.md': invalid sub-agent frontmatter"
	const second = "import 'other.md': missing sub-agent description"
	importsResult := &parser.ImportsResult{Warnings: []string{first, second, first}}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	assert.Nil(t, result)
	require.ErrorContains(t, err, "invalid tools timeout configuration")
	const deprecated = "'tools.lsp.agent: true' is deprecated. Omit 'agent' to keep native LSP enabled by default."
	want := console.FormatWarningMessage(first) + "\n" + console.FormatWarningMessage(second) + "\n" +
		console.FormatWarningMessage(first) + "\n" + console.FormatWarningMessage(deprecated) + "\n"
	assert.Equal(t, want, output.String())
	assert.Equal(t, 4, compiler.BatchReport().WarningCount)
}

// TestProcessToolsAndMarkdown_MCPValidation tests MCP config validation
func TestProcessToolsAndMarkdown_MCPValidation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-mcp-validation")

	testContent := `---
on: push
engine: copilot
tools:
  github:
    mode: remote
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)
}

// TestProcessToolsAndMarkdown_WorkflowNameExtraction tests workflow name extraction
func TestProcessToolsAndMarkdown_WorkflowNameExtraction(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-name")

	tests := []struct {
		name         string
		frontmatter  string
		expectedName string
	}{
		{
			name: "explicit name in frontmatter",
			frontmatter: `---
on: push
engine: copilot
name: Custom Workflow Name
---`,
			expectedName: "Custom Workflow Name",
		},
		{
			name: "no name uses filename",
			frontmatter: `---
on: push
engine: copilot
---`,
			expectedName: "", // Will use filename
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testContent := tt.frontmatter + "\n\n# Workflow Content\n"
			testFile := filepath.Join(tmpDir, "workflow-"+tt.name+".md")
			require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

			compiler := NewCompiler()

			frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
			require.NoError(t, err)

			agenticEngine, err := compiler.getAgenticEngine("copilot")
			require.NoError(t, err)

			importsResult := &parser.ImportsResult{}

			result, err := compiler.processToolsAndMarkdown(
				frontmatterResult,
				testFile,
				tmpDir,
				&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
				false,
			)

			require.NoError(t, err)
			require.NotNil(t, result)

			if tt.expectedName != "" {
				assert.Equal(t, tt.expectedName, result.parsedFrontmatter.Name)
			}
		})
	}
}

// TestProcessToolsAndMarkdown_TextOutputDetection tests text output usage detection
func TestProcessToolsAndMarkdown_TextOutputDetection(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-text-output")

	tests := []struct {
		name        string
		markdown    string
		expectUsage bool
	}{
		{
			name:        "no text output",
			markdown:    "# Workflow\n\nSimple content",
			expectUsage: false,
		},
		{
			name:        "with text output",
			markdown:    "# Workflow\n\nUse ${{ steps.sanitized.outputs.text }} here",
			expectUsage: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testContent := "---\non: push\nengine: copilot\n---\n\n" + tt.markdown
			testFile := filepath.Join(tmpDir, "output-"+tt.name+".md")
			require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

			compiler := NewCompiler()

			frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
			require.NoError(t, err)

			agenticEngine, err := compiler.getAgenticEngine("copilot")
			require.NoError(t, err)

			importsResult := &parser.ImportsResult{}

			result, err := compiler.processToolsAndMarkdown(
				frontmatterResult,
				testFile,
				tmpDir,
				&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
				false,
			)

			require.NoError(t, err)
			require.NotNil(t, result)

			assert.Equal(t, tt.expectUsage, result.needsTextOutput,
				"Text output detection should match expected for: %s", tt.name)
		})
	}
}

// TestProcessToolsAndMarkdown_SafeOutputsConfig tests safe outputs configuration extraction
func TestProcessToolsAndMarkdown_SafeOutputsConfig(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-safe-outputs")

	testContent := `---
on: push
engine: copilot
safe-outputs:
  types:
    - issue
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	assert.NotNil(t, result.safeOutputs, "Safe outputs config should be extracted")
}

// TestProcessToolsAndMarkdown_TrackerID tests tracker ID extraction
func TestProcessToolsAndMarkdown_TrackerID(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-tracker")

	testContent := `---
on: push
engine: copilot
tracker-id: TEST-123
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "TEST-123", result.parsedFrontmatter.TrackerID, "Tracker ID should be extracted")
}

// TestProcessToolsAndMarkdown_CustomEngineNoTools tests that codex engine rejects restricted bash allowlists
func TestProcessToolsAndMarkdown_CustomEngineNoTools(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-codex-engine")

	testContent := `---
on: push
engine: codex
tools:
  bash:
    - echo
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("codex")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	_, err = compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	// Codex engine does not support restricted bash allowlists - should produce a compile error
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not support bash command allow-listing")
}

// TestProcessToolsAndMarkdown_CodexWildcardBashSucceeds tests that codex engine with bash: ["*"] compiles cleanly
func TestProcessToolsAndMarkdown_CodexWildcardBashSucceeds(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-codex-wildcard")

	testContent := `---
on: push
engine: codex
tools:
  bash:
    - "*"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("codex")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	// Codex engine with wildcard bash should compile without error
	require.NoError(t, err)
	assert.NotNil(t, result)
}

// TestProcessToolsAndMarkdown_IncludeExpansionError tests include expansion errors
func TestProcessToolsAndMarkdown_IncludeExpansionError(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-include-error")

	testContent := `---
on: push
engine: copilot
---

@include(nonexistent.md)

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)

	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	importsResult := &parser.ImportsResult{}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)

	// Include expansion happens via parser.ExpandIncludesWithManifest
	// Missing includes may be handled gracefully in some cases
	// This test verifies the function completes
	if err != nil {
		assert.ErrorContains(t, err, "nonexistent", "Error should mention missing file")
	} else {
		assert.NotNil(t, result)
	}
}

func TestProcessToolsAndMarkdown_OrderedImportedFrontmatters(t *testing.T) {
	tmpDir := testutil.TempDir(t, "tools-ordered-imports")

	testContent := `---
on: workflow_dispatch
engine: copilot
tools:
  bash:
    - echo
  github: false
mcp-servers:
  shared:
    url: https://main.example.com
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0600))

	compiler := NewCompiler()
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
	require.NoError(t, err)
	agenticEngine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)

	import1Tools := map[string]any{
		"bash":    []any{"ls"},
		"github":  map[string]any{"toolsets": []any{"issues"}},
		"timeout": 90,
	}
	import1Servers := map[string]any{
		"shared":     map[string]any{"url": "https://first.example.com"},
		"only-first": map[string]any{"url": "https://only-first.example.com"},
	}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared/first.md",
				Frontmatter: map[string]any{
					"tools":       import1Tools,
					"mcp-servers": import1Servers,
				},
			},
			{
				Path: "shared/second.md",
				Frontmatter: map[string]any{
					"tools": map[string]any{
						"bash": []any{"git status"},
					},
					"mcp-servers": map[string]any{
						"shared": map[string]any{"url": "https://second.example.com"},
					},
				},
			},
		},
	}

	result, err := compiler.processToolsAndMarkdown(
		frontmatterResult,
		testFile,
		tmpDir,
		&engineSetupResult{agenticEngine: agenticEngine, importsResult: importsResult},
		false,
	)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, []any{"echo", "ls", "git status"}, result.tools["bash"])
	assert.Equal(t, false, result.tools["github"], "explicit main tools.github: false must win over imported tools.github")
	assert.Contains(t, result.explicitlyDisabledTools, "github")
	assert.Equal(t, "90", result.toolsTimeout)

	sharedServer, ok := result.resolvedMCPServers["shared"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://second.example.com", sharedServer["url"], "later import should override earlier and main mcp-servers")
	onlyFirst, ok := result.resolvedMCPServers["only-first"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://only-first.example.com", onlyFirst["url"])

	// Imported frontmatters must remain unmutated after compiler timeout stripping and merging.
	assert.Equal(t, 90, import1Tools["timeout"])
}

func TestProcessToolsAndMarkdown_ImportedMCPAllowlistAndSameFileShadowing(t *testing.T) {
	t.Run("duplicate HTTP MCP server across imports preserves earlier allowlist", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "tools-mcp-dup-allowlist")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "first.md"), []byte(`---
mcp-servers:
  docs:
    url: https://docs.example.com/mcp
    allowed:
      - search
---
`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "second.md"), []byte(`---
mcp-servers:
  docs:
    url: https://docs.example.com/mcp
---
`), 0o600))
		mainPath := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - first.md
  - second.md
---
Prompt.
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		docsTool, ok := data.Tools.ToMap()["docs"].(map[string]any)
		require.True(t, ok, "expected merged docs MCP server in data.Tools")
		assert.Equal(t, []any{"search"}, docsTool["allowed"], "earlier import allowlist must survive when a later import omits allowed")

		resolvedDocs, ok := data.Tools.MCPServerDeclarations()["docs"].(map[string]any)
		require.True(t, ok)
		assert.Nil(t, resolvedDocs["allowed"], "ResolvedMCPServers should remain last-wins")
	})

	t.Run("duplicate HTTP MCP servers from relaxed imports stay last-wins", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "tools-relaxed-mcp")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "first.md"), []byte("---\ntitle: First\nmcp-servers:\n  docs:\n    url: https://docs.example.com/mcp\n    allowed: [search]\n    headers:\n      Authorization: Bearer old\n---\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "second.md"), []byte("---\ntitle: Second\nmcp-servers:\n  docs:\n    url: https://docs.example.com/mcp\n    allowed: [read]\n---\n"), 0o600))
		mainPath := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte("---\non: workflow_dispatch\nengine: copilot\nimports: [first.md, second.md]\n---\nPrompt.\n"), 0o600))

		data, err := NewCompiler().ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		server, ok := data.Tools.ToMap()["docs"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, []any{"read"}, server["allowed"])
		assert.NotContains(t, server, "headers")
	})

	t.Run("same-file mcp-servers shadows tools key within import", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "tools-same-file-shadow")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "shared.md"), []byte(`---
tools:
  github:
    mode: gh-proxy
mcp-servers:
  github:
    url: https://github-mcp.example.com/mcp
---
`), 0o600))
		mainPath := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
tools:
  bash: false
  cli-proxy: false
imports:
  - shared.md
---
Prompt.
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err, "shadowed tools.github.mode: gh-proxy must not trigger bash: false compatibility error")
		githubTool, ok := data.Tools.ToMap()["github"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "https://github-mcp.example.com/mcp", githubTool["url"])
		assert.NotContains(t, githubTool, "mode")
	})

	t.Run("imported MCP server sharing a memory tool name still reaches the gateway", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "tools-memory-mcp-shadow")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "shared.md"), []byte(`---
mcp-servers:
  drive-memory:
    type: http
    url: https://docs.example.com/mcp
    allowed: [search]
---
`), 0o600))
		mainPath := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
imports: [shared.md]
---
Prompt.
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		setup := gatewaySetupServers(workflowEngineSettings(data))
		require.Contains(t, setup.names, "drive-memory")
		require.Equal(t, "https://docs.example.com/mcp", setup.tools["drive-memory"].(map[string]any)["url"])
	})

	t.Run("imported integer tool versions are preserved from YAML", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "tools-playwright-int-version")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "pw.md"), []byte(`---
tools:
  playwright:
    version: 1
mcp-servers:
  custom:
    type: stdio
    container: example/mcp
    version: 2
---
`), 0o600))
		mainPath := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainPath, []byte(`---
on: workflow_dispatch
engine: copilot
imports:
  - pw.md
---
Prompt.
`), 0o600))

		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(mainPath)
		require.NoError(t, err)
		require.NotNil(t, data.Tools)
		require.NotNil(t, data.Tools.Playwright)
		assert.Equal(t, "1", data.Tools.Playwright.Version)
		require.Contains(t, data.Tools.Custom, "custom")
		assert.Equal(t, "2", data.Tools.Custom["custom"].Version)

		require.NoError(t, compiler.CompileWorkflow(mainPath))
		lock, err := os.ReadFile(strings.TrimSuffix(mainPath, ".md") + ".lock.yml")
		require.NoError(t, err)
		assert.Contains(t, string(lock), "@playwright/cli@1")
	})
}

// captureStderr redirects os.Stderr to a pipe and returns the captured output
// after calling fn.  The original os.Stderr is always restored.
func captureStderr(fn func()) string {
	oldStderr := os.Stderr
	r, w, _ := os.Pipe()
	os.Stderr = w
	fn()
	w.Close()
	os.Stderr = oldStderr
	var buf bytes.Buffer
	buf.ReadFrom(r)
	return buf.String()
}

// TestWarnDeprecatedFrontmatterFields_ToolsGrep verifies that using tools.grep
// emits the schema-driven deprecation warning.
func TestWarnDeprecatedFrontmatterFields_ToolsGrep(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{
		"tools": map[string]any{
			"grep": true,
		},
	}
	stderr := captureStderr(func() {
		warnDeprecatedFrontmatterFields(&compiler.report, frontmatter)
	})

	assert.Contains(t, stderr, "grep", "warning should mention grep")
	assert.Equal(t, 1, compiler.BatchReport().WarningCount, "warning count should be incremented")
}

// TestWarnDeprecatedFrontmatterFields_NoDeprecatedFields verifies that no
// warning is emitted when no deprecated fields are present.
func TestWarnDeprecatedFrontmatterFields_NoDeprecatedFields(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{
		"engine": "copilot",
		"tools":  map[string]any{"bash": true},
	}
	stderr := captureStderr(func() {
		warnDeprecatedFrontmatterFields(&compiler.report, frontmatter)
	})

	assert.Empty(t, strings.TrimSpace(stderr), "no warning should be emitted for non-deprecated fields")
	assert.Equal(t, 0, compiler.BatchReport().WarningCount)
}

// TestWarnDeprecatedFrontmatterFields_MessagePriority verifies that
// x-deprecation-message is preferred over description when both are present,
// and that description is used as a fallback when x-deprecation-message is empty.
func TestWarnDeprecatedFrontmatterFields_MessagePriority(t *testing.T) {
	compiler := NewCompiler()

	// tools.grep has both description and x-deprecation-message in the schema.
	// The x-deprecation-message should be the one emitted.
	frontmatter := map[string]any{
		"tools": map[string]any{"grep": true},
	}
	stderr := captureStderr(func() {
		warnDeprecatedFrontmatterFields(&compiler.report, frontmatter)
	})

	// x-deprecation-message for tools.grep starts with "grep is always available"
	assert.Contains(t, stderr, "grep is always available", "x-deprecation-message should be preferred")
}

// TestWarnDeprecatedFrontmatterFields_ToolsGitHubRepos verifies that using the
// deprecated tools.github.repos field emits a schema-driven warning.
func TestWarnDeprecatedFrontmatterFields_ToolsGitHubRepos(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{
		"tools": map[string]any{
			"github": map[string]any{
				"repos": []any{"owner/repo"},
			},
		},
	}
	stderr := captureStderr(func() {
		warnDeprecatedFrontmatterFields(&compiler.report, frontmatter)
	})

	assert.Contains(t, stderr, "allowed-repos", "warning should mention the replacement field")
	assert.Equal(t, 1, compiler.BatchReport().WarningCount)
}

// TestWarnDeprecatedFrontmatterFields_MultipleFields verifies that multiple
// deprecated fields each emit a warning and increment the count correctly.
func TestWarnDeprecatedFrontmatterFields_MultipleFields(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{
		"tools": map[string]any{
			"grep":   true,
			"serena": true,
		},
	}
	stderr := captureStderr(func() {
		warnDeprecatedFrontmatterFields(&compiler.report, frontmatter)
	})

	assert.Contains(t, stderr, "grep", "warning should mention grep")
	assert.Contains(t, stderr, "serena", "warning should mention serena")
	assert.Equal(t, 2, compiler.BatchReport().WarningCount, "one warning per deprecated field")
}

// TestWarnDeprecatedFrontmatterFields_SafeOutputsDeprecatedAliases verifies that
// deprecated safe-outputs aliases (e.g. title-prefix) emit schema-driven warnings.
func TestWarnDeprecatedFrontmatterFields_SafeOutputsDeprecatedAliases(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"close-issue": map[string]any{
				"title-prefix": "[old] ",
			},
		},
	}
	stderr := captureStderr(func() {
		warnDeprecatedFrontmatterFields(&compiler.report, frontmatter)
	})

	assert.Contains(t, stderr, "required-title-prefix", "warning should mention required-title-prefix replacement")
	assert.Equal(t, 1, compiler.BatchReport().WarningCount, "one warning for the deprecated alias")
}

func TestEnforceMCPProxyTools(t *testing.T) {
	engine := &BaseEngine{
		id:           "custom-engine",
		capabilities: EngineCapabilities{MCP: false},
	}

	t.Run("enables required proxies", func(t *testing.T) {
		tools, err := enforceMCPProxyTools(engine, map[string]any{})
		require.NoError(t, err)
		assert.Equal(t, true, tools["cli-proxy"])
		assert.Equal(t, map[string]any{"mode": "gh-proxy"}, tools["github"])
	})

	t.Run("preserves github configuration", func(t *testing.T) {
		tools, err := enforceMCPProxyTools(engine, map[string]any{
			"github": map[string]any{"toolsets": []any{"repos"}},
		})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{
			"mode":     "gh-proxy",
			"toolsets": []any{"repos"},
		}, tools["github"])
		assert.Equal(t, true, tools["cli-proxy"])
	})

	t.Run("normalizes default-enabled github forms", func(t *testing.T) {
		for name, github := range map[string]any{
			"nil":    nil,
			"string": "enabled",
		} {
			t.Run(name, func(t *testing.T) {
				tools, err := enforceMCPProxyTools(engine, map[string]any{"github": github})
				require.NoError(t, err)
				assert.Equal(t, map[string]any{"mode": "gh-proxy"}, tools["github"])
				assert.Equal(t, true, tools["cli-proxy"])
			})
		}
	})

	t.Run("rejects disabled github proxy", func(t *testing.T) {
		_, err := enforceMCPProxyTools(engine, map[string]any{"github": false})
		require.ErrorContains(t, err, "tools.github cannot be disabled")
	})

	t.Run("rejects non proxy github mode", func(t *testing.T) {
		_, err := enforceMCPProxyTools(engine, map[string]any{
			"github": map[string]any{"mode": "remote"},
		})
		require.ErrorContains(t, err, "tools.github.mode must be gh-proxy")
	})

	t.Run("rejects disabled cli proxy", func(t *testing.T) {
		_, err := enforceMCPProxyTools(engine, map[string]any{"cli-proxy": false})
		require.ErrorContains(t, err, "tools.cli-proxy cannot be disabled")
	})

	t.Run("leaves MCP engines unchanged", func(t *testing.T) {
		tools := map[string]any{"github": false, "cli-proxy": false}
		actual, err := enforceMCPProxyTools(&BaseEngine{
			id:           "mcp-engine",
			capabilities: EngineCapabilities{MCP: true},
		}, tools)
		require.NoError(t, err)
		assert.Equal(t, tools, actual)
	})
}
