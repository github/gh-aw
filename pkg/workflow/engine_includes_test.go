//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
)

func TestEngineInheritanceFromIncludes(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create include file with engine specification
	includeContent := `---
engine: codex
tools:
  github:
    allowed: ["list_issues"]
---

# Include with Engine
This include specifies the codex engine.
`
	includeFile := filepath.Join(workflowsDir, "include-with-engine.md")
	if err := os.WriteFile(includeFile, []byte(includeContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow without engine specification
	mainContent := `---
on: push
---

# Main Workflow Without Engine

@include include-with-engine.md

This should inherit the engine from the included file.
`
	mainFile := filepath.Join(workflowsDir, "main-inherit-engine.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err != nil {
		t.Fatalf("Expected successful compilation, got error: %v", err)
	}

	// Check that lock file was created
	lockFile := filepath.Join(workflowsDir, "main-inherit-engine.lock.yml")
	if _, err := os.Stat(lockFile); os.IsNotExist(err) {
		t.Fatal("Expected lock file to be created")
	}

	// Verify lock file contains codex engine configuration
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	lockStr := string(lockContent)

	// Should contain references to codex installation and execution
	if !strings.Contains(lockStr, "Install Codex CLI") {
		t.Error("Expected lock file to contain 'Install Codex CLI' step")
	}
	if !strings.Contains(lockStr, "codex") || !strings.Contains(lockStr, "exec") {
		t.Error("Expected lock file to contain 'codex exec' command")
	}
}

func TestEngineConflictDetection(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create include file with codex engine
	includeContent := `---
engine: codex
tools:
  github:
    allowed: ["list_issues"]
---

# Include with Codex Engine
`
	includeFile := filepath.Join(workflowsDir, "include-codex.md")
	if err := os.WriteFile(includeFile, []byte(includeContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow with claude engine (conflict)
	mainContent := `---
on: push
engine: claude
---

# Main Workflow with Claude Engine

@include include-codex.md

This should fail due to multiple engine specifications.
`
	mainFile := filepath.Join(workflowsDir, "main-conflict.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow - should fail
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err == nil {
		t.Fatal("Expected compilation to fail due to multiple engine specifications")
	}

	// Check error message contains expected content
	errMsg := err.Error()
	if !strings.Contains(errMsg, "multiple engine fields found") {
		t.Errorf("Expected error message to contain 'multiple engine fields found', got: %s", errMsg)
	}
}

func TestEngineObjectFormatInIncludes(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create include file with object-format engine specification
	includeContent := `---
engine:
  id: claude
  model: claude-3-5-sonnet-20241022
  max-turns: 5
tools:
  github:
    allowed: ["list_issues"]
---

# Include with Object Engine
`
	includeFile := filepath.Join(workflowsDir, "include-object-engine.md")
	if err := os.WriteFile(includeFile, []byte(includeContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow without engine specification
	mainContent := `---
on: push
---

# Main Workflow

@include include-object-engine.md

This should inherit the claude engine from the included file.
`
	mainFile := filepath.Join(workflowsDir, "main-object-engine.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err != nil {
		t.Fatalf("Expected successful compilation, got error: %v", err)
	}

	// Check that lock file was created
	lockFile := filepath.Join(workflowsDir, "main-object-engine.lock.yml")
	if _, err := os.Stat(lockFile); os.IsNotExist(err) {
		t.Fatal("Expected lock file to be created")
	}
}

func TestNoEngineSpecifiedAnywhere(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create include file without engine specification
	includeContent := `---
tools:
  github:
    allowed: ["list_issues"]
---

# Include without Engine
`
	includeFile := filepath.Join(workflowsDir, "include-no-engine.md")
	if err := os.WriteFile(includeFile, []byte(includeContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow without engine specification
	mainContent := `---
on: push
---

# Main Workflow without Engine

@include include-no-engine.md

This should use the default engine.
`
	mainFile := filepath.Join(workflowsDir, "main-default.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err != nil {
		t.Fatalf("Expected successful compilation, got error: %v", err)
	}

	// Check that lock file was created
	lockFile := filepath.Join(workflowsDir, "main-default.lock.yml")
	if _, err := os.Stat(lockFile); os.IsNotExist(err) {
		t.Fatal("Expected lock file to be created")
	}

	// Verify lock file contains default copilot engine configuration
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	lockStr := string(lockContent)

	// Should contain references to copilot CLI (default engine) using install script wrapper
	if !strings.Contains(lockStr, "${RUNNER_TEMP}/gh-aw/actions/install_copilot_cli.sh") {
		t.Error("Expected lock file to contain copilot CLI installation using install script wrapper")
	}

	// Should NOT use deprecated formats
	if strings.Contains(lockStr, "gh.io/copilot-install | sudo bash") {
		t.Error("Lock file should not pipe installer directly to bash")
	}
}

func TestMainEngineWithoutIncludes(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create main workflow with claude engine (no includes, so no conflict)
	mainContent := `---
on: push
engine: claude
---

# Main Workflow with Claude Engine

This workflow specifies claude engine directly without any includes.
`
	mainFile := filepath.Join(workflowsDir, "main-claude.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow (no includes, so no conflict)
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err != nil {
		t.Fatalf("Expected successful compilation, got error: %v", err)
	}

	// Check that lock file contains claude engine
	lockFile := filepath.Join(workflowsDir, "main-claude.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	lockStr := string(lockContent)

	// Should contain references to claude command and npm install
	if !strings.Contains(lockStr, "claude --print") {
		t.Error("Expected lock file to contain claude command reference")
	}
	if !strings.Contains(lockStr, "npm install -g @anthropic-ai/claude-code") {
		t.Error("Expected lock file to contain npm install command (without --ignore-scripts)")
	}
}

func TestMultipleIncludesWithEnginesFailure(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create first include file with codex engine
	includeContent1 := `---
engine: codex
tools:
  github:
    allowed: ["list_issues"]
---

# Include with Codex Engine
`
	includeFile1 := filepath.Join(workflowsDir, "include-codex.md")
	if err := os.WriteFile(includeFile1, []byte(includeContent1), 0644); err != nil {
		t.Fatal(err)
	}

	// Create second include file with claude engine
	includeContent2 := `---
engine: claude
tools:
  github:
    allowed: ["create_issue"]
---

# Include with Claude Engine
`
	includeFile2 := filepath.Join(workflowsDir, "include-claude.md")
	if err := os.WriteFile(includeFile2, []byte(includeContent2), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow without engine specification but with multiple includes
	mainContent := `---
on: push
---

# Main Workflow

@include include-codex.md
@include include-claude.md

This should fail due to multiple engine specifications in includes.
`
	mainFile := filepath.Join(workflowsDir, "main-multiple-engines.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow - should fail
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err == nil {
		t.Fatal("Expected compilation to fail due to multiple engine specifications")
	}

	// Check error message contains expected content
	errMsg := err.Error()
	if !strings.Contains(errMsg, "multiple engine fields found") {
		t.Errorf("Expected error message to contain 'multiple engine fields found', got: %s", errMsg)
	}
}

// TestImportedEngineWithCustomSteps tests importing a codex engine configuration with top-level steps
func TestImportedEngineWithCustomSteps(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create shared file with codex engine and top-level steps
	sharedContent := `---
engine:
  id: codex
steps:
  - name: Run AI Inference
    uses: actions/ai-inference@v1
    with:
      prompt-file: ${{ env.GH_AW_PROMPT }}
      model: gpt-4o-mini
---

<!--
This shared configuration sets up a codex agentic engine using GitHub's AI inference action.
-->
`
	sharedFile := filepath.Join(sharedDir, "actions-ai-inference.md")
	if err := os.WriteFile(sharedFile, []byte(sharedContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow that imports the shared engine config
	mainContent := `---
name: Test Imported Codex Engine
on:
  issues:
    types: [opened]
permissions:
  contents: read
  models: read
  issues: read
  pull-requests: read
imports:
  - shared/actions-ai-inference.md
---

# Test Workflow

This workflow imports a codex engine with steps.
`
	mainFile := filepath.Join(workflowsDir, "test-imported-engine.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err != nil {
		t.Fatalf("Expected successful compilation, got error: %v", err)
	}

	// Check that lock file was created
	lockFile := filepath.Join(workflowsDir, "test-imported-engine.lock.yml")
	if _, err := os.Stat(lockFile); os.IsNotExist(err) {
		t.Fatal("Expected lock file to be created")
	}

	// Verify lock file contains the codex step
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	lockStr := string(lockContent)

	// Should contain the AI Inference step
	if !strings.Contains(lockStr, "name: Run AI Inference") {
		t.Error("Expected lock file to contain 'name: Run AI Inference' step")
	}
	// Since ai-inference is not in hardcoded pins, it will either be dynamically resolved
	// (if gh CLI is available) or remain as @v1 (if resolution fails)
	if !strings.Contains(lockStr, "uses: actions/ai-inference@") {
		t.Error("Expected lock file to contain 'uses: actions/ai-inference@' (either @v1 or @<sha>)")
	}
	if !strings.Contains(lockStr, "prompt-file:") {
		t.Error("Expected lock file to contain 'prompt-file:' parameter")
	}
	if !strings.Contains(lockStr, "model: gpt-4o-mini") {
		t.Error("Expected lock file to contain 'model: gpt-4o-mini'")
	}
}

// TestImportedEngineWithEnvVars tests importing a codex engine configuration with environment variables
func TestImportedEngineWithEnvVars(t *testing.T) {
	// Create temporary directory for test files
	tmpDir := testutil.TempDir(t, "test-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create shared file with codex engine and env vars
	sharedContent := `---
engine:
  id: codex
  env:
    CUSTOM_VAR: "test-value"
    ANOTHER_VAR: "another-value"
---

# Shared Config
`
	sharedFile := filepath.Join(sharedDir, "codex-with-env.md")
	if err := os.WriteFile(sharedFile, []byte(sharedContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Create main workflow that imports the shared engine config
	mainContent := `---
name: Test Imported Engine With Env
on: push
imports:
  - shared/codex-with-env.md
---

# Test Workflow

This workflow imports a codex engine with env vars.
`
	mainFile := filepath.Join(workflowsDir, "test-env.md")
	if err := os.WriteFile(mainFile, []byte(mainContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Compile the workflow
	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	if err != nil {
		t.Fatalf("Expected successful compilation, got error: %v", err)
	}

	// Check that lock file was created
	lockFile := filepath.Join(workflowsDir, "test-env.lock.yml")
	if _, err := os.Stat(lockFile); os.IsNotExist(err) {
		t.Fatal("Expected lock file to be created")
	}

	// Verify lock file contains the environment variables
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	lockStr := string(lockContent)

	// Should contain the custom environment variables
	if !strings.Contains(lockStr, `CUSTOM_VAR: "test-value"`) {
		t.Error("Expected lock file to contain 'CUSTOM_VAR: test-value'")
	}
	if !strings.Contains(lockStr, `ANOTHER_VAR: "another-value"`) {
		t.Error("Expected lock file to contain 'ANOTHER_VAR: another-value'")
	}
}

// TestExtractEngineConfigFromJSON tests the extractEngineConfigFromJSON function
func TestExtractEngineConfigFromJSON(t *testing.T) {
	compiler := NewCompiler()

	tests := []struct {
		name        string
		engineJSON  string
		expectedID  string
		expectedEnv map[string]string
		expectError bool
	}{
		{
			name:        "simple string engine",
			engineJSON:  `"claude"`,
			expectedID:  "claude",
			expectError: false,
		},
		{
			name:        "object with id only",
			engineJSON:  `{"id": "codex"}`,
			expectedID:  "codex",
			expectError: false,
		},
		{
			name:        "codex engine with env vars",
			engineJSON:  `{"id": "codex", "env": {"VAR1": "value1", "VAR2": "value2"}}`,
			expectedID:  "codex",
			expectedEnv: map[string]string{"VAR1": "value1", "VAR2": "value2"},
			expectError: false,
		},
		{
			name:        "codex engine with non-string scalar env vars",
			engineJSON:  `{"id": "codex", "env": {"STRING_VAR": "value1", "INT_VAR": 1, "FLOAT_VAR": 1000, "LARGE_FLOAT_VAR": 1000000, "BOOL_VAR": true}}`,
			expectedID:  "codex",
			expectedEnv: map[string]string{"STRING_VAR": "value1", "INT_VAR": "1", "FLOAT_VAR": "1000", "LARGE_FLOAT_VAR": "1000000", "BOOL_VAR": "true"},
			expectError: false,
		},
		{
			name:        "invalid JSON",
			engineJSON:  `{invalid}`,
			expectError: true,
		},
		{
			name:        "empty string",
			engineJSON:  ``,
			expectedID:  "",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, _, err := compiler.extractEngineConfigFromJSON(tt.engineJSON)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
				return
			}

			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if tt.engineJSON == "" {
				if config != nil {
					t.Error("Expected nil config for empty JSON")
				}
				return
			}

			if config == nil {
				t.Fatal("Expected non-nil config")
			}

			if config.ID != tt.expectedID {
				t.Errorf("Expected ID %q, got %q", tt.expectedID, config.ID)
			}

			if tt.expectedEnv != nil {
				if config.Env == nil {
					t.Error("Expected env vars but got nil")
				} else {
					for key, expectedValue := range tt.expectedEnv {
						if actualValue, exists := config.Env[key]; !exists {
							t.Errorf("Expected env var %q to exist", key)
						} else if actualValue != expectedValue {
							t.Errorf("Expected env var %q to be %q, got %q", key, expectedValue, actualValue)
						}
					}
				}
			}
		})
	}
}

// TestImportedInlineEngineDefinition tests that an inline engine definition
// (engine.runtime sub-object) in a shared/imported workflow is correctly
// validated and registered when the importing workflow compiles.
func TestImportedInlineEngineDefinition(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-inline-engine-import-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))

	// Shared file defines a custom engine via engine.runtime (inline definition)
	sharedContent := `---
engine:
  runtime:
    id: codex
  provider:
    id: openai
    auth:
      secret: CODEX_API_KEY
---

# Shared custom engine config
`
	sharedFile := filepath.Join(sharedDir, "custom-engine.md")
	require.NoError(t, os.WriteFile(sharedFile, []byte(sharedContent), 0644))

	// Main workflow imports the shared file; it has no engine key of its own
	mainContent := `---
name: Test Imported Inline Engine
on:
  issues:
    types: [opened]
permissions:
  contents: read
  issues: read
imports:
  - shared/custom-engine.md
---

# Test Workflow

Imports a custom inline engine definition from a shared workflow.
`
	mainFile := filepath.Join(workflowsDir, "test-imported-inline-engine.md")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0644))

	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	require.NoError(t, err, "compilation should succeed when inline engine is imported from shared workflow")

	lockFile := filepath.Join(workflowsDir, "test-imported-inline-engine.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	require.NoError(t, err, "lock file should be created")

	// Lock file should reference codex execution (inline definition resolved to codex runtime)
	lockStr := string(lockContent)
	assert.Contains(t, lockStr, "Install Codex CLI",
		"lock file should contain Codex installation step")
	assert.Contains(t, lockStr, `GH_AW_INFO_ENGINE_ID: "codex"`,
		"lock file should set engine ID to codex")
	assert.Contains(t, lockStr, "codex exec${",
		"lock file should contain codex exec invocation")
}

func TestImportedBehaviorDefinedEngineDefinition(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-behavior-engine-import-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))

	sharedContent := `---
engine:
  id: auggie
  display-name: Auggie
  description: Auggie CLI with explicit auth binding and declarative execution behavior
  experimental: true
  auth:
    - role: session
      secret: AUGMENT_SESSION_AUTH
  behaviors:
    supported-env-var-keys:
      - AUGMENT_SESSION_AUTH
    capabilities:
      max-turns: true
    installation:
      package-manager: npm
      package-name: "@augmentcode/auggie"
      version: "1.0.0"
      step-name: Install Auggie
      binary-name: auggie
      include-node-setup: true
      cooldown: true
      docs-url: https://docs.augmentcode.com
    config-file:
      path: .auggie.json
      step-name: Write Auggie Config
      content: '{"sandbox":"workspace-write"}'
      merge-strategy: json-merge
    execution:
      command-name: auggie
      args:
        - run
      step-name: Execute Auggie CLI
      model-env-var: AUGGIE_MODEL
      mcp-config-env-var: AUGGIE_MCP_CONFIG
      write-timestamp: true
    mcp:
      config-path: .auggie.json
---

# Shared Auggie engine definition
`
	sharedFile := filepath.Join(sharedDir, "auggie.md")
	require.NoError(t, os.WriteFile(sharedFile, []byte(sharedContent), 0644))

	mainContent := `---
name: Test Imported Behavior Engine
on:
  issues:
    types: [opened]
permissions:
  contents: read
  issues: read
imports:
  - shared/auggie.md
---

# Test Workflow
`
	mainFile := filepath.Join(workflowsDir, "test-imported-behavior-engine.md")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0644))

	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	require.NoError(t, err, "compilation should succeed when a behavior-defined engine is imported from a shared workflow")

	lockFile := filepath.Join(workflowsDir, "test-imported-behavior-engine.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	require.NoError(t, err, "lock file should be created")

	lockStr := string(lockContent)
	assert.Contains(t, lockStr, "Install Auggie", "lock file should contain behavior-defined install step")
	assert.Contains(t, lockStr, "Write Auggie Config", "lock file should contain behavior-defined config step")
	assert.Contains(t, lockStr, "Execute Auggie CLI", "lock file should contain behavior-defined execution step")
	assert.Contains(t, lockStr, `GH_AW_INFO_ENGINE_ID: "auggie"`, "lock file should set engine ID to the imported definition")
	assert.Contains(t, lockStr, "AUGMENT_SESSION_AUTH: ${{ secrets.AUGMENT_SESSION_AUTH }}", "lock file should bind custom auth secrets from engine.auth")
}

// TestImportedEngineWithAnthropicWIFAuth is a regression test for the v0.82.10 regression
// where an imported engine definition with a mapping-style auth (Anthropic/Azure WIF) caused
// "mapping was used where sequence is expected" because EngineDefinition.Auth is []AuthBinding.
// The WIF auth mapping must be stripped before EngineDefinition unmarshaling and handled via
// the EngineConfig path (applyEngineAuthField), matching the behaviour of inline engine blocks.
func TestImportedEngineWithAnthropicWIFAuth(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-wif-auth-import-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))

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

# Shared Anthropic WIF engine config
`
	sharedFile := filepath.Join(sharedDir, "wif-engine.md")
	require.NoError(t, os.WriteFile(sharedFile, []byte(sharedContent), 0644))

	mainContent := `---
name: Test Imported WIF Engine
on:
  workflow_dispatch:
permissions:
  contents: read
  id-token: write
imports:
  - shared/wif-engine.md
---

# Test Workflow
`
	mainFile := filepath.Join(workflowsDir, "test-wif.md")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0644))

	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	require.NoError(t, err, "compilation must succeed for imported engine definition with Anthropic WIF auth mapping")

	lockFile := filepath.Join(workflowsDir, "test-wif.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	require.NoError(t, err, "lock file should be created")

	lockStr := string(lockContent)
	assert.Contains(t, lockStr, `AWF_AUTH_TYPE: "github-oidc"`, "lock file must contain WIF auth type")
	assert.Contains(t, lockStr, `AWF_AUTH_PROVIDER: "anthropic"`, "lock file must contain WIF auth provider")
	assert.Contains(t, lockStr, `AWF_AUTH_ANTHROPIC_FEDERATION_RULE_ID: "fr_01ABC"`, "lock file must contain federation rule ID")
	assert.Contains(t, lockStr, `AWF_AUTH_ANTHROPIC_ORGANIZATION_ID: "org_01XYZ"`, "lock file must contain organization ID")
	assert.Contains(t, lockStr, `AWF_AUTH_ANTHROPIC_SERVICE_ACCOUNT_ID: "sa_01DEF"`, "lock file must contain service account ID")
	assert.Contains(t, lockStr, `AWF_AUTH_ANTHROPIC_WORKSPACE_ID: "ws_01GHI"`, "lock file must contain workspace ID")
}

func TestImportedEngineWithAzureWIFAuth(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-azure-wif-auth-import-*")
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0755))

	sharedContent := `---
engine:
  id: copilot
  auth:
    type: github-oidc
    provider: azure
    audience: https://cognitiveservices.azure.com
    azure-tenant-id: tenant-id
    azure-client-id: client-id
    azure-scope: https://cognitiveservices.azure.com/.default
    azure-cloud: public
---

# Shared Azure WIF engine config
`
	sharedFile := filepath.Join(sharedDir, "azure-wif-engine.md")
	require.NoError(t, os.WriteFile(sharedFile, []byte(sharedContent), 0644))

	mainContent := `---
name: Test Imported Azure WIF Engine
on:
  workflow_dispatch:
permissions:
  contents: read
  id-token: write
imports:
  - shared/azure-wif-engine.md
---

# Test Workflow
`
	mainFile := filepath.Join(workflowsDir, "test-azure-wif.md")
	require.NoError(t, os.WriteFile(mainFile, []byte(mainContent), 0644))

	compiler := NewCompiler()
	err := compiler.CompileWorkflow(mainFile)
	require.NoError(t, err, "compilation must succeed for imported engine definition with Azure WIF auth mapping")

	lockFile := filepath.Join(workflowsDir, "test-azure-wif.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	require.NoError(t, err, "lock file should be created")

	lockStr := string(lockContent)
	assert.Contains(t, lockStr, `AWF_AUTH_TYPE: "github-oidc"`, "lock file must contain WIF auth type")
	assert.Contains(t, lockStr, `AWF_AUTH_PROVIDER: "azure"`, "lock file must contain WIF auth provider")
	assert.Contains(t, lockStr, `AWF_AUTH_OIDC_AUDIENCE: "https://cognitiveservices.azure.com"`, "lock file must contain OIDC audience")
	assert.Contains(t, lockStr, `AWF_AUTH_AZURE_TENANT_ID: "tenant-id"`, "lock file must contain Azure tenant ID")
	assert.Contains(t, lockStr, `AWF_AUTH_AZURE_CLIENT_ID: "client-id"`, "lock file must contain Azure client ID")
	assert.Contains(t, lockStr, `AWF_AUTH_AZURE_SCOPE: "https://cognitiveservices.azure.com/.default"`, "lock file must contain Azure scope")
	assert.Contains(t, lockStr, `AWF_AUTH_AZURE_CLOUD: "public"`, "lock file must contain Azure cloud")
}
