//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetupEngineAndImports_GeminiDeprecation(t *testing.T) {
	tests := []struct {
		name         string
		engine       string
		imported     bool
		override     string
		batchMode    bool
		quiet        bool
		wantEngine   string
		wantNotices  int
		wantBatchUse int
		wantWarnings int
	}{
		{name: "string form", engine: "engine: gemini\n", wantEngine: "gemini", wantNotices: 1},
		{name: "object form with pin", engine: "engine:\n  id: gemini\n  version: \"0.39.1\"\n", wantEngine: "gemini", wantNotices: 1},
		{name: "imported engine", imported: true, wantEngine: "gemini", wantNotices: 1},
		{name: "override to Gemini", engine: "engine: copilot\n", override: "gemini", wantEngine: "gemini", wantNotices: 1, wantWarnings: 1},
		{name: "override away from Gemini", engine: "engine: gemini\n", override: "copilot", wantEngine: "copilot", wantWarnings: 1},
		{name: "batch mode aggregates notice", engine: "engine: gemini\n", batchMode: true, wantEngine: "gemini", wantBatchUse: 1},
		{name: "quiet mode suppresses notice", engine: "engine: gemini\n", quiet: true, wantEngine: "gemini"},
		{name: "default engine", wantEngine: "copilot"},
		{name: "experimental replacement", engine: "engine: agy\n", wantEngine: "agy"},
		{
			name: "Google WIF",
			engine: `engine:
  id: gemini
  auth:
    type: github-oidc
    provider: gcp
    workload-identity-provider: projects/123/locations/global/workloadIdentityPools/test/providers/test
    service-account: test@example.iam.gserviceaccount.com
    project: test-project
`,
			wantEngine: "gemini", wantNotices: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "gemini-deprecation")
			engine := tt.engine
			if tt.imported {
				require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "shared.md"), []byte("---\nengine: gemini\n---\n"), 0644))
				engine = "imports:\n  - shared.md\n"
			}
			content := "---\non: push\n" + engine + "---\n\n# Test Workflow\n"
			frontmatter, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			compiler := NewCompiler(WithEngineOverride(tt.override))
			compiler.SetStrictMode(true)
			compiler.SetBatchMode(tt.batchMode)
			compiler.SetQuiet(tt.quiet)
			output := testutil.CaptureStderr(t, func() {
				result, err := compiler.setupEngineAndImports(frontmatter, filepath.Join(tmpDir, "test.md"), []byte(content), tmpDir)
				require.NoError(t, err)
				require.NotNil(t, result)
				assert.Equal(t, tt.wantEngine, result.agenticEngine.GetID())
				assert.Equal(t, tt.wantEngine, result.engineConfig.ID)
				if tt.name == "object form with pin" {
					assert.Equal(t, "0.39.1", result.engineConfig.Version)
				}
				if tt.name == "Google WIF" {
					require.NotNil(t, result.engineConfig.Auth)
					assert.Equal(t, "github-oidc", result.engineConfig.Auth.Type)
					assert.Equal(t, "gcp", result.engineConfig.Auth.Provider)
				}
			})
			assert.Equal(t, tt.wantNotices, strings.Count(output, "The gemini engine is deprecated"))
			assert.Equal(t, tt.wantBatchUse, compiler.GetExperimentalFeatureUsage()["gemini deprecation"])
			assert.Equal(t, tt.wantWarnings, compiler.GetWarningCount())
			if tt.wantNotices > 0 {
				assert.Contains(t, output, "Use engine: agy where supported")
				assert.Contains(t, output, "retain engine: gemini for Google WIF")
			}
		})
	}
}

func TestFrontmatterDeclaresImports(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter map[string]any
		want        bool
	}{
		{name: "array", frontmatter: map[string]any{"imports": []any{"shared/engine.md"}}, want: true},
		{name: "string array", frontmatter: map[string]any{"imports": []string{"shared/engine.md"}}, want: true},
		{name: "object array", frontmatter: map[string]any{"imports": map[string]any{"aw": []any{"shared/engine.md"}}}, want: true},
		{name: "object string array", frontmatter: map[string]any{"imports": map[string]any{"aw": []string{"shared/engine.md"}}}, want: true},
		{name: "empty object array", frontmatter: map[string]any{"imports": map[string]any{"aw": []any{}}}, want: false},
		{name: "missing imports", frontmatter: map[string]any{}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, frontmatterDeclaresImports(tt.frontmatter))
		})
	}
}

func TestSetupEngineAndImports_UnknownEngineObjectHasSourceLocation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "unknown-imported-engine")
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	sharedContent := `---
engine:
  id: harness-engine
  display-name: Harness Engine
  behaviors:
    secret-strategy: universal-llm-consumer
    execution:
      command-name: harness-engine
      step-name: Execute Harness Engine
---

# Shared Engine Definition
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "engine.md"), []byte(sharedContent), 0644))

	content := `---
on: push
engine: # select the runtime
  id: codexx
strict: false
imports:
  - shared/engine.md
---

# Test Workflow
`
	frontmatter, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)

	compiler := NewCompiler()
	_, err = compiler.setupEngineAndImports(frontmatter, filepath.Join(tmpDir, "test.md"), []byte(content), tmpDir)
	require.Error(t, err)
	require.ErrorContains(t, err, filepath.Join(tmpDir, "test.md")+":4:3: error:")
	require.ErrorContains(t, err, `unknown engine "codexx"; did you mean "codex"?`)
}

// TestSetupEngineAndImports_ValidSetup tests successful engine setup with imports
func TestSetupEngineAndImports_ValidSetup(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-setup-valid")

	testContent := `---
on: push
engine: copilot
strict: false
network:
  allowed:
    - python
---

# Test Workflow

Test content
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	// Parse frontmatter first
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	// Call setupEngineAndImports
	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err, "Valid setup should succeed")
	require.NotNil(t, result)

	// Verify result structure
	assert.Equal(t, "copilot", result.engineSetting)
	assert.NotNil(t, result.engineConfig)
	assert.NotNil(t, result.agenticEngine)
	assert.NotEmpty(t, result.networkSlice.Allowed)
	assert.NotNil(t, result.importsResult)
}

// TestSetupEngineAndImports_DefaultEngine tests engine defaulting when not specified
func TestSetupEngineAndImports_DefaultEngine(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-default")

	testContent := `---
on: push
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Should default to copilot
	assert.Equal(t, "copilot", result.engineSetting)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, result.engineSetting, result.engineConfig.ID)
}

func TestSetupEngineAndImports_DefaultMaxTurnsFromEnv(t *testing.T) {
	t.Setenv(compilerenv.DefaultMaxTurns, "9")

	tmpDir := testutil.TempDir(t, "engine-default-max-turns")
	testContent := `---
on: push
engine: claude
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "9", result.budgetsSlice.MaxTurns)
}

func TestSetupEngineAndImports_ExplicitMaxTurnsOverridesEnvDefault(t *testing.T) {
	t.Setenv(compilerenv.DefaultMaxTurns, "9")

	tmpDir := testutil.TempDir(t, "engine-explicit-max-turns")
	testContent := `---
on: push
engine:
  id: claude
  max-turns: 4
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "4", result.budgetsSlice.MaxTurns)
}

func TestSetupEngineAndImports_TopLevelMaxTurnsOverridesEnvDefault(t *testing.T) {
	t.Setenv(compilerenv.DefaultMaxTurns, "9")

	tmpDir := testutil.TempDir(t, "engine-top-level-max-turns")
	testContent := "---\n" +
		"on: push\n" +
		"engine: codex\n" +
		`max-turns: "${{ inputs.max-turns }}"` + "\n" +
		"---\n\n" +
		"# Test Workflow\n"
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "${{ inputs.max-turns }}", result.budgetsSlice.MaxTurns)
}

func TestSetupEngineAndImports_ImportedTopLevelMaxTurns(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-imported-max-turns")

	sharedContent := `---
engine:
  id: claude
max-turns: 4
---

# Shared Workflow
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "common.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
imports:
  - shared/common.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "claude", result.engineSetting)
	assert.Equal(t, "4", result.budgetsSlice.MaxTurns)
}

func TestSetupEngineAndImports_ImportedTopLevelMaxToolDenials(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-imported-max-tool-denials")

	sharedContent := `---
engine:
  id: copilot
  copilot-sdk: true
max-tool-denials: 9
---

# Shared Workflow
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "common.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
imports:
  - shared/common.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "copilot", result.engineSetting)
	assert.Equal(t, "9", result.budgetsSlice.MaxToolDenials)
}

func TestSetupEngineAndImports_ImportedTopLevelMaxTurnCacheMisses(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-imported-max-turn-cache-misses")

	sharedContent := `---
engine: copilot
max-turn-cache-misses: 7
---

# Shared Workflow
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "common.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
imports:
  - shared/common.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "copilot", result.engineSetting)
	assert.Equal(t, 7, result.budgetsSlice.MaxTurnCacheMisses)
}

// TestSetupEngineAndImports_ImportedEngineVersionDefault verifies that a shared/imported
// engine definition's top-level `version` field is applied as the default
// EngineConfig.Version when the workflow's own `engine:` frontmatter selects the same
// engine ID but omits `version`. This mirrors how shared/goose.md pins a default
// version for the Goose engine, so workflows that only set `engine: { id: goose }`
// still get a non-empty GH_AW_ENGINE_VERSION rather than crashing at runtime.
func TestSetupEngineAndImports_ImportedEngineVersionDefault(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-imported-version-default")

	sharedContent := `---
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

# Shared Engine Definition
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "engine.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
engine:
  id: harness-engine
imports:
  - shared/engine.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "harness-engine", result.engineSetting)
	assert.Equal(t, "1.45.0", result.engineConfig.Version)

	t.Run("override selects Codex instead of the imported definition", func(t *testing.T) {
		source := strings.Replace(testContent, "engine:\n  id: harness-engine\n", "strict: false\n", 1)
		require.NoError(t, os.WriteFile(testFile, []byte(source), 0644))
		c := NewCompiler(WithEngineOverride("codex"), WithSkipValidation(true))
		require.NoError(t, c.CompileWorkflow(testFile))
		lock, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
		require.NoError(t, err)
		assert.Contains(t, string(lock), "Install Codex CLI")
		assert.Contains(t, string(lock), "Execute Codex CLI")
		assert.NotContains(t, string(lock), "Execute Harness Engine")
	})
}

func TestSetupEngineAndImports_ExplicitVersionNotOverriddenByDefault(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-explicit-version-wins")

	sharedContent := `---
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

# Shared Engine Definition
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "engine.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
engine:
  id: harness-engine
  version: "2.0.0"
imports:
  - shared/engine.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "harness-engine", result.engineSetting)
	assert.Equal(t, "2.0.0", result.engineConfig.Version)
}

func TestSetupEngineAndImports_ImportedEngineVersionDefaultDoesNotLeakAcrossWorkflows(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-imported-version-no-leak")

	sharedContent := `---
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

# Shared Engine Definition
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "engine.md"), []byte(sharedContent), 0644))

	importingContent := `---
on: push
engine:
  id: harness-engine
imports:
  - shared/engine.md
---

# Importing Workflow
`
	importingFile := filepath.Join(tmpDir, "importing.md")
	require.NoError(t, os.WriteFile(importingFile, []byte(importingContent), 0644))

	compiler := NewCompiler()
	importingFrontmatter, err := parser.ExtractFrontmatterFromContent(importingContent)
	require.NoError(t, err)
	importingResult, err := compiler.setupEngineAndImports(importingFrontmatter, importingFile, []byte(importingContent), tmpDir)
	require.NoError(t, err)
	require.NotNil(t, importingResult)
	require.NotNil(t, importingResult.engineConfig)
	require.Equal(t, "1.45.0", importingResult.engineConfig.Version)

	plainContent := `---
on: push
engine:
  id: harness-engine
---

# Plain Workflow
`
	plainFile := filepath.Join(tmpDir, "plain.md")
	require.NoError(t, os.WriteFile(plainFile, []byte(plainContent), 0644))
	plainFrontmatter, err := parser.ExtractFrontmatterFromContent(plainContent)
	require.NoError(t, err)

	plainResult, err := compiler.setupEngineAndImports(plainFrontmatter, plainFile, []byte(plainContent), tmpDir)
	require.NoError(t, err)
	require.NotNil(t, plainResult)
	require.NotNil(t, plainResult.engineConfig)
	assert.Equal(t, "harness-engine", plainResult.engineSetting)
	assert.Empty(t, plainResult.engineConfig.Version)
}

// TestSetupEngineAndImports_MainMaxTurnCacheMissesTakesPrecedenceOverImport verifies that
// a main workflow's max-turn-cache-misses frontmatter wins over the same field in an import.
func TestSetupEngineAndImports_MainMaxTurnCacheMissesTakesPrecedenceOverImport(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-main-cache-misses-wins")

	sharedContent := `---
engine: copilot
max-turn-cache-misses: 7
---

# Shared Workflow
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "common.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
max-turn-cache-misses: 3
imports:
  - shared/common.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, 3, result.budgetsSlice.MaxTurnCacheMisses, "main workflow max-turn-cache-misses must win over import")
}

// TestSetupEngineAndImports_ImportedModelPreservedWithTopLevelMaxAICredits is a regression
// test for the bug where an engine.model pin from an imported file was silently dropped
// when the main workflow also set max-ai-credits.
//
// Root cause: top-level max-ai-credits used to cause ExtractEngineConfig to return a non-nil
// engineConfig, which caused the model-extraction branch in resolveEngineFromIncludesAndImports
// to be skipped (it was guarded by engineConfig == nil).
func TestSetupEngineAndImports_ImportedModelPreservedWithTopLevelMaxAICredits(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-imported-model-max-ai-credits")

	sharedContent := `---
engine:
  id: copilot
  model: gpt-5.6-sol
---

# Shared Workflow
`
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "model.md"), []byte(sharedContent), 0644))

	testContent := `---
on: push
max-ai-credits: 1500
imports:
  - shared/model.md
---

# Test Workflow
`
	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)
	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.engineConfig)
	assert.Equal(t, "copilot", result.engineSetting)
	assert.Equal(t, "gpt-5.6-sol", result.model, "imported engine.model must not be dropped when main workflow sets max-ai-credits")
	assert.Equal(t, int64(1500), result.budgetsSlice.MaxAICredits.Numeric, "max-ai-credits from main workflow must be preserved")
}

func TestSetupEngineAndImports_ImportedAuthPreservedWithTopLevelEnginePreferences(t *testing.T) {
	tests := []struct {
		name        string
		rootSetting string
		verify      func(t *testing.T, result *engineSetupResult)
	}{
		{
			name:        "model",
			rootSetting: "model: claude-sonnet-4-5",
			verify: func(t *testing.T, result *engineSetupResult) {
				assert.Equal(t, "claude-sonnet-4-5", result.model)
			},
		},
		{
			name:        "max turns",
			rootSetting: "max-turns: 40",
			verify: func(t *testing.T, result *engineSetupResult) {
				assert.Equal(t, "40", result.budgetsSlice.MaxTurns)
			},
		},
		{
			name:        "max AI credits",
			rootSetting: "max-ai-credits: 500",
			verify: func(t *testing.T, result *engineSetupResult) {
				assert.Equal(t, int64(500), result.budgetsSlice.MaxAICredits.Numeric)
			},
		},
	}

	sharedContent := `---
engine:
  id: claude
  auth:
    type: github-oidc
    provider: anthropic
    federation-rule-id: fr_01ABC
    organization-id: org_01XYZ
    service-account-id: sa_01DEF
    workspace-id: ws_01GHI
---

# Shared Workflow
`

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "engine-imported-auth-preferences")
			sharedDir := filepath.Join(tmpDir, "shared")
			require.NoError(t, os.MkdirAll(sharedDir, 0755))
			require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "engine.md"), []byte(sharedContent), 0644))

			testContent := `---
on: push
` + tt.rootSetting + `
imports:
  - shared/engine.md
---

# Test Workflow
`
			testFile := filepath.Join(tmpDir, "test.md")
			require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

			compiler := NewCompiler()
			frontmatterResult, err := parser.ExtractFrontmatterFromContent(testContent)
			require.NoError(t, err)

			result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, []byte(testContent), tmpDir)
			require.NoError(t, err)
			require.NotNil(t, result.engineConfig.Auth)
			assert.Equal(t, "github-oidc", result.engineConfig.Auth.Type)
			assert.Equal(t, "anthropic", result.engineConfig.Auth.Provider)
			assert.Equal(t, "fr_01ABC", result.engineConfig.Auth.AnthropicFederationRuleID)
			assert.Equal(t, "org_01XYZ", result.engineConfig.Auth.AnthropicOrganizationID)
			assert.Equal(t, "sa_01DEF", result.engineConfig.Auth.ServiceAccountID)
			assert.Equal(t, "ws_01GHI", result.engineConfig.Auth.AnthropicWorkspaceID)
			tt.verify(t, result)
		})
	}
}

// TestSetupEngineAndImports_EngineOverride tests command-line engine override
func TestSetupEngineAndImports_EngineOverride(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-override")

	testContent := `---
on: push
engine: copilot
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	// Create compiler with engine override
	compiler := NewCompiler(WithEngineOverride("claude"))
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Engine should be overridden
	assert.Equal(t, "claude", result.engineSetting)
}

// TestSetupEngineAndImports_InvalidEngine tests error handling for invalid engine
func TestSetupEngineAndImports_InvalidEngine(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-invalid")

	testContent := `---
on: push
engine: invalid-engine-name
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.Error(t, err, "Invalid engine should cause error")
	assert.Nil(t, result)
	require.ErrorContains(t, err, "invalid-engine-name")
}

// TestSetupEngineAndImports_StrictModeHandling tests strict mode state management
func TestSetupEngineAndImports_StrictModeHandling(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-strict")

	tests := []struct {
		name          string
		frontmatter   string
		cliStrict     bool
		expectStrict  bool
		shouldSucceed bool
	}{
		{
			name: "default strict mode",
			frontmatter: `---
on: push
engine: copilot
---`,
			cliStrict:     false,
			expectStrict:  true,
			shouldSucceed: true,
		},
		{
			name: "explicit strict false",
			frontmatter: `---
on: push
engine: copilot
strict: false
---`,
			cliStrict:     false,
			expectStrict:  false,
			shouldSucceed: true,
		},
		{
			name: "cli overrides frontmatter",
			frontmatter: `---
on: push
engine: copilot
strict: false
---`,
			cliStrict:     true,
			expectStrict:  true,
			shouldSucceed: false, // Will fail validation
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testContent := tt.frontmatter + "\n\n# Test Workflow\n"
			testFile := filepath.Join(tmpDir, "strict-"+tt.name+".md")
			require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

			compiler := NewCompiler()
			if tt.cliStrict {
				compiler.SetStrictMode(true)
			}

			content := []byte(testContent)
			frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
			require.NoError(t, err)

			result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)

			if tt.shouldSucceed {
				require.NoError(t, err, "Should succeed for test: %s", tt.name)
				require.NotNil(t, result)
			} else {
				// CLI strict mode with strict: false in frontmatter may fail validation
				if err != nil {
					require.Error(t, err)
				}
			}

			// Verify compiler's strict mode was restored after processing
			// (strict mode should not leak between workflows)
			assert.Equal(t, tt.cliStrict, compiler.strictMode,
				"Compiler strict mode should be restored to CLI setting")
		})
	}
}

func TestShouldScanImportedMarkdown(t *testing.T) {
	tests := []struct {
		name           string
		importFilePath string
		want           bool
	}{
		{
			name:           "scans regular markdown imports",
			importFilePath: "shared/workflow.md",
			want:           true,
		},
		{
			name:           "scans pinned remote markdown imports",
			importFilePath: "owner/repo/.github/workflows/connectors/tracker.md@1111111111111111111111111111111111111111",
			want:           true,
		},
		{
			name:           "does not infer markdown from the remote ref",
			importFilePath: "owner/repo/workflow.yml@release.md",
			want:           false,
		},
		{
			name:           "preserves local at signs",
			importFilePath: "shared/workflow@release.md",
			want:           true,
		},
		{
			name:           "skips builtin markdown imports",
			importFilePath: parser.BuiltinPathPrefix + "engines/claude.md",
			want:           false,
		},
		{
			name:           "skips non-markdown imports",
			importFilePath: "shared/workflow.lock.yml",
			want:           false,
		},
		{
			name:           "skips uppercase markdown extension",
			importFilePath: "shared/workflow.MD",
			want:           false,
		},
		{
			name:           "skips builtin non-markdown imports",
			importFilePath: parser.BuiltinPathPrefix + "engines/claude.yml",
			want:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldScanImportedMarkdown(tt.importFilePath)
			assert.Equal(t, tt.want, got, "shouldScanImportedMarkdown(%q)", tt.importFilePath)
		})
	}
}

// TestSetupEngineAndImports_NetworkMerging tests network permissions merging from imports
func TestSetupEngineAndImports_NetworkMerging(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-network")

	// Create an import file with network permissions
	importContent := `---
network:
  allowed:
    - python
---

# Imported Workflow
`
	importFile := filepath.Join(tmpDir, "imported.md")
	require.NoError(t, os.WriteFile(importFile, []byte(importContent), 0644))

	// Main workflow imports the file
	testContent := `---
on: push
engine: copilot
strict: false
imports:
  - imported.md
network:
  allowed:
    - node
---

# Main Workflow
`

	testFile := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Network permissions should be merged
	assert.NotEmpty(t, result.networkSlice.Allowed)
}

// TestSetupEngineAndImports_DefaultNetworkPermissions tests default network configuration
func TestSetupEngineAndImports_DefaultNetworkPermissions(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-default-network")

	testContent := `---
on: push
engine: copilot
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Should default to "defaults" ecosystem
	assert.Equal(t, []string{"defaults"}, result.networkSlice.Allowed)
}

// TestSetupEngineAndImports_SandboxConfiguration tests sandbox config extraction
func TestSetupEngineAndImports_SandboxConfiguration(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-sandbox")

	testContent := `---
on: push
engine: copilot
sandbox:
  agent:
    id: awf
    mounts:
      - /tmp:/tmp:ro
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Sandbox slice should decode the configured agent and mounts
	require.True(t, result.sandboxSlice.Configured())
	require.NotNil(t, result.sandboxSlice.Agent)
	assert.Equal(t, "awf", result.sandboxSlice.Agent.ID)
	assert.Equal(t, []string{"/tmp:/tmp:ro"}, result.sandboxSlice.Agent.Mounts)
}

// TestSetupEngineAndImports_MultipleEngineConflict tests error when multiple engines specified
func TestSetupEngineAndImports_MultipleEngineConflict(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-conflict")

	// Create an import with different engine
	importContent := `---
engine: claude
---

# Imported
`
	importFile := filepath.Join(tmpDir, "imported.md")
	require.NoError(t, os.WriteFile(importFile, []byte(importContent), 0644))

	// Main workflow with different engine
	testContent := `---
on: push
engine: copilot
imports:
  - imported.md
---

# Main
`

	testFile := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)

	// Should error due to conflicting engines
	require.Error(t, err, "Conflicting engines should cause error")
	assert.Nil(t, result)
	require.ErrorContains(t, err, "engine")
}

// TestSetupEngineAndImports_FirewallEnablement tests automatic firewall enablement
func TestSetupEngineAndImports_FirewallEnablement(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-firewall")

	testContent := `---
on: push
engine: copilot
strict: false
network:
  allowed:
    - python
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Firewall should be enabled by default for copilot with network restrictions
	require.NotNil(t, result.networkSlice.Firewall)
	assert.True(t, result.networkSlice.Firewall.Enabled)
}

// TestSetupEngineAndImports_ImportProcessingError tests error handling during import processing
func TestSetupEngineAndImports_ImportProcessingError(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-import-error")

	// Reference a non-existent import file
	testContent := `---
on: push
engine: copilot
imports:
  - nonexistent.md
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)

	// Should error due to missing import
	require.Error(t, err, "Missing import should cause error")
	assert.Nil(t, result)
}

// TestSetupEngineAndImports_PermissionsValidation tests imported permissions validation
func TestSetupEngineAndImports_PermissionsValidation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-perms")

	testContent := `---
on: push
engine: copilot
permissions:
  contents: read
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler()
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)
}

// TestSetupEngineAndImports_ExperimentalEngine tests codex engine setup
func TestSetupEngineAndImports_ExperimentalEngine(t *testing.T) {
	tmpDir := testutil.TempDir(t, "engine-experimental")

	testContent := `---
on: push
engine: codex
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(testFile, []byte(testContent), 0644))

	compiler := NewCompiler(WithVerbose(true))
	content := []byte(testContent)

	frontmatterResult, err := parser.ExtractFrontmatterFromContent(string(content))
	require.NoError(t, err)

	result, err := compiler.setupEngineAndImports(frontmatterResult, testFile, content, tmpDir)
	require.NoError(t, err)
	require.NotNil(t, result)

	// Codex engine should be set up successfully
	assert.NotNil(t, result.agenticEngine)
	assert.Equal(t, "codex", result.engineSetting)
}

func TestSetupEngineAndImports_CombinedBFSImportFoldAndMCPTimeouts(t *testing.T) {
	t.Run("preference-only engine.model in earlier import beats top-level model in later import", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "engine-bfs-pref-first")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "first.md"), []byte(`---
engine:
  model: gpt-5-mini
  mcp:
    tool-timeout: 2m
---
`), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "second.md"), []byte(`---
model: claude-sonnet-4
engine:
  mcp:
    tool-timeout: 5m
    session-timeout: 2h
---
`), 0600))

		mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - first.md
  - second.md
---
# Main
`
		mainFile := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0600))

		fm, err := parser.ExtractFrontmatterFromContent(mainContent)
		require.NoError(t, err)
		result, err := NewCompiler().setupEngineAndImports(fm, mainFile, []byte(mainContent), tmpDir)
		require.NoError(t, err)
		assert.Equal(t, "gpt-5-mini", result.model)
		assert.True(t, result.modelChoiceDeclared)
		require.NotNil(t, result.engineConfig)
		assert.Equal(t, "2m", result.engineConfig.MCPToolTimeout)
		assert.Equal(t, "2h", result.engineConfig.MCPSessionTimeout)
	})

	t.Run("top-level model beats preference-only engine.model in same import and main MCP timeout overrides", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "engine-bfs-top-first")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "shared.md"), []byte(`---
model: claude-sonnet-4
engine:
  model: gpt-5-mini
  mcp:
    tool-timeout: 2m
    session-timeout: 2h
---
`), 0600))

		mainContent := `---
on: workflow_dispatch
engine:
  id: copilot
  mcp:
    tool-timeout: 45s
imports:
  - shared.md
---
# Main
`
		mainFile := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0600))

		fm, err := parser.ExtractFrontmatterFromContent(mainContent)
		require.NoError(t, err)
		result, err := NewCompiler().setupEngineAndImports(fm, mainFile, []byte(mainContent), tmpDir)
		require.NoError(t, err)
		assert.Equal(t, "claude-sonnet-4", result.model)
		assert.True(t, result.modelChoiceDeclared)
		require.NotNil(t, result.engineConfig)
		assert.Equal(t, "45s", result.engineConfig.MCPToolTimeout)
		assert.Equal(t, "2h", result.engineConfig.MCPSessionTimeout)
	})

	t.Run("opt-out-only model-routing false import declares choice without selecting an engine", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "engine-bfs-opt-out")
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "opt-out.md"), []byte(`---
model-routing: false
---
`), 0600))

		mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - opt-out.md
---
# Main
`
		mainFile := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0600))

		fm, err := parser.ExtractFrontmatterFromContent(mainContent)
		require.NoError(t, err)
		result, err := NewCompiler().resolveWorkflowEngine(fm, mainFile, []byte(mainContent), tmpDir, nil)
		require.NoError(t, err)
		assert.Empty(t, result.model)
		assert.True(t, result.modelChoiceDeclared)
		require.NotNil(t, result.engineConfig)
		assert.True(t, result.engineConfig.ModelRoutingDisabled)
		assert.Nil(t, result.engineConfig.ModelRouting)
	})

	t.Run("engine.models reflects main authored models without adopting builtin definition models", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "engine-authored-models")
		mainContent := `---
on: workflow_dispatch
engine:
  id: copilot
  models:
    default: large
    supported:
      - gpt-5.4
---
# Main
`
		mainFile := filepath.Join(tmpDir, "main.md")
		require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0600))

		fm, err := parser.ExtractFrontmatterFromContent(mainContent)
		require.NoError(t, err)
		result, err := NewCompiler().setupEngineAndImports(fm, mainFile, []byte(mainContent), tmpDir)
		require.NoError(t, err)
		require.NotNil(t, result.engineConfig)
		assert.Equal(t, ModelSelection{Default: "large", Supported: []string{"gpt-5.4"}}, result.engineConfig.Models)

		agyContent := `---
on: workflow_dispatch
engine: agy
---
# Agy
`
		agyFile := filepath.Join(tmpDir, "agy.md")
		require.NoError(t, os.WriteFile(agyFile, []byte(agyContent), 0600))
		agyFM, err := parser.ExtractFrontmatterFromContent(agyContent)
		require.NoError(t, err)
		agyResult, err := NewCompiler().setupEngineAndImports(agyFM, agyFile, []byte(agyContent), tmpDir)
		require.NoError(t, err)
		require.NotNil(t, agyResult.engineConfig)
		assert.Empty(t, agyResult.engineConfig.Models.Default)
		assert.Empty(t, agyResult.engineConfig.Models.Supported)
	})
}
