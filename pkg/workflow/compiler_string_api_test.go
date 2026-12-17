//go:build !integration

package workflow

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseWorkflowString_BasicParsing(t *testing.T) {
	markdown := `---
name: hello-world
description: A simple hello world workflow
on:
  workflow_dispatch:
engine: copilot
---

# Mission

Say hello to the world!
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)
	assert.NotNil(t, wd)
	assert.Equal(t, "hello-world", wd.DisplayName)
}

func TestParseWorkflowString_MissingFrontmatter(t *testing.T) {
	markdown := `# Just a heading

No frontmatter here.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.Error(t, err)
	require.ErrorContains(t, err, "frontmatter")
}

func TestParseWorkflowString_InvalidFrontmatterYAML(t *testing.T) {
	markdown := `---
name: [invalid yaml
on: {{{
---

# Broken
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.Error(t, err)
}

func TestParseWorkflowString_SharedWorkflowDetection(t *testing.T) {
	// Shared workflows have no 'on' trigger field
	markdown := `---
name: shared-tools
description: shared component
tools:
  bash: ["echo"]
---

# Shared tools component
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "shared/tools.md")
	require.Error(t, err)

	var sharedErr *SharedWorkflowError
	assert.ErrorAs(t, err, &sharedErr, "expected SharedWorkflowError")
}

func TestParseWorkflowString_CommentOnlyFrontmatter_IsSharedWorkflow(t *testing.T) {
	markdown := `---
# Shared workflow guidance
# comment-only frontmatter
---

# Shared tools component
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "shared/comment-only.md")
	require.Error(t, err)

	var sharedErr *SharedWorkflowError
	assert.ErrorAs(t, err, &sharedErr, "expected SharedWorkflowError")
}

func TestParseWorkflowString_WhitespaceOnlyFrontmatter_IsMissing(t *testing.T) {
	markdown := `---
   
	
---

# Shared tools component
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "shared/whitespace-only.md")
	require.Error(t, err)
	require.ErrorContains(t, err, "no frontmatter found")
}

func TestParseWorkflowString_RedirectOnlyDetection(t *testing.T) {
	// Redirect-only workflows have a redirect field but no 'on' trigger field.
	// ParseWorkflowString should return RedirectOnlyWorkflowError, not SharedWorkflowError.
	markdown := `---
redirect: "githubnext/agentics/workflows/repo-status.md@main"
source: githubnext/agentics/workflows/daily-repo-status.md@c7d030cd6d4607b90d9ac3ffc8b24aff4f251632
---
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "daily-repo-status.md")
	require.Error(t, err)

	var redirectErr *RedirectOnlyWorkflowError
	require.ErrorAs(t, err, &redirectErr, "expected RedirectOnlyWorkflowError, not SharedWorkflowError")
	assert.Equal(t, "githubnext/agentics/workflows/repo-status.md@main", redirectErr.Target)

	// The error message should NOT contain a duplicate info icon
	assert.NotContains(t, err.Error(), "ℹ", "error string should not contain icon prefix (caller adds it)")
}

func TestParseWorkflowString_RedirectOnlyWithLeftoverInvalidField(t *testing.T) {
	markdown := `---
redirect: "  githubnext/agentics/workflows/repo-status.md@main  "
tracker-id: retired
---
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "daily-repo-status.md")
	require.Error(t, err)

	var redirectErr *RedirectOnlyWorkflowError
	require.ErrorAs(t, err, &redirectErr, "expected RedirectOnlyWorkflowError despite leftover invalid tracker-id")
	assert.Equal(t, "githubnext/agentics/workflows/repo-status.md@main", redirectErr.Target)
}

func TestParseWorkflowString_VirtualPathBehavior(t *testing.T) {
	markdown := `---
name: path-test
on: push
engine: copilot
---

# Path test
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	// The virtual path should be cleaned and used for workflow ID derivation
	wd, err := compiler.ParseWorkflowString(markdown, "some/nested/../workflow.md")
	require.NoError(t, err)
	assert.NotNil(t, wd)
}

func TestParseWorkflowString_InvalidEngineReportedBeforeSchemaErrors(t *testing.T) {
	markdown := `---
on: push
engine: copiilot
bogus-field: true
---

# Test
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "virtual/workflow.md")
	require.Error(t, err)

	errorStr := err.Error()
	assert.Contains(t, errorStr, "invalid engine: copiilot")
	assert.Contains(t, errorStr, "Did you mean: copilot?")
	assert.NotContains(t, errorStr, "Unknown property: bogus-field")
	assert.Contains(t, errorStr, "virtual/workflow.md:3:1: error:")
}

func TestParseWorkflowString_WhitespaceOnlyEngineReportedBeforeSchemaErrors(t *testing.T) {
	markdown := `---
on: push
engine: "   "
bogus-field: true
---

# Test
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "virtual/workflow.md")
	require.Error(t, err)

	errorStr := err.Error()
	assert.Contains(t, errorStr, "invalid engine:")
	assert.NotContains(t, errorStr, "Unknown property: bogus-field")
	assert.Contains(t, errorStr, "virtual/workflow.md:3:1: error:")
}

func TestParseWorkflowString_JobsInputsValidationReportedBeforeSchemaErrors(t *testing.T) {
	markdown := `---
name: jobs-inputs-test
on: push
engine: copilot
jobs:
  my-job:
    runs-on: ubuntu-latest
    inputs:
      greeting:
        description: Greeting
    steps:
      - run: echo hi
---

# Test
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString(markdown, "virtual/workflow.md")
	require.Error(t, err)

	errorStr := err.Error()
	assert.Contains(t, errorStr, "jobs.my-job.inputs: inputs are not supported on jobs")
	assert.NotContains(t, errorStr, "Unknown property: inputs")
}

func TestCompileToYAML_BasicCompilation(t *testing.T) {
	markdown := `---
name: compile-test
on:
  workflow_dispatch:
engine: copilot
---

# Mission

Greet the user warmly.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	yaml, err := compiler.CompileToYAML(wd, "workflow.md")
	require.NoError(t, err)
	assert.NotEmpty(t, yaml)

	// The generated YAML should contain standard GitHub Actions structure
	assert.Contains(t, yaml, "name:")
	assert.Contains(t, yaml, "on:")
	assert.Contains(t, yaml, "jobs:")
}

func TestCompileToYAML_WeeklyMorningSchedule(t *testing.T) {
	const weekdays = "weekly on tuesday and wednesday"
	for _, tt := range []struct {
		name     string
		trigger  string
		timezone string
		hours    string
	}{
		{name: "shorthand", trigger: "on: " + weekdays + " morning", hours: "[6-9]|1[01]"},
		{name: "schedule string", trigger: "on:\n  schedule: " + weekdays + " early morning", hours: "[6-8]"},
		{
			name:     "Pacific time",
			trigger:  "on:\n  schedule:\n    - cron: " + weekdays + " late morning\n      timezone: America/Los_Angeles",
			timezone: "America/Los_Angeles",
			hours:    "9|1[01]",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			markdown := "---\nname: weekly-morning\n" + tt.trigger + "\nengine: copilot\n---\nDescribe the changes.\n"
			compiler := NewCompiler(WithNoEmit(true))
			compiler.SetWorkflowIdentifier("workflow.md")
			wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
			require.NoError(t, err)

			yaml, err := compiler.CompileToYAML(wd, "workflow.md")
			require.NoError(t, err)
			assert.Regexp(t, `(?m)^\s+- cron: "[0-5]?[0-9] (`+tt.hours+`) \* \* 2,3"`, yaml)
			assert.Contains(t, yaml, "workflow_dispatch:")
			if tt.timezone != "" {
				assert.Contains(t, yaml, "timezone: "+tt.timezone)
			}
		})
	}
}

func TestCompileToYAML_RequiresSelfHostedRunners(t *testing.T) {
	t.Setenv(compilerenv.RequireSelfHostedRunners, "true")
	markdown := `---
name: compile-runner-policy-test
on:
  workflow_dispatch:
engine: copilot
runs-on: self-hosted
---

# Mission

Greet the user warmly.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	workflowData, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	_, err = compiler.CompileToYAML(workflowData, "workflow.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ubuntu-slim")
	assert.Contains(t, err.Error(), "self-hosted runner")

	markdown = strings.Replace(markdown, "runs-on: self-hosted\n", "runs-on: self-hosted\nruns-on-slim: self-hosted\n", 1)
	compiler = NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	workflowData, err = compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	compiledYAML, err := compiler.CompileToYAML(workflowData, "workflow.md")
	require.NoError(t, err)
	assert.Contains(t, compiledYAML, "runs-on: self-hosted")
}

func TestCompileToYAML_RequiresSelfHostedRunnersFromRepoConfig(t *testing.T) {
	t.Setenv(compilerenv.RequireSelfHostedRunners, "")
	gitRoot := t.TempDir()
	writeAWJSON(t, gitRoot, `{"require_self_hosted_runners": true}`)

	markdown := `---
name: compile-runner-repo-config-test
on:
  workflow_dispatch:
engine: copilot
runs-on: self-hosted
---

# Mission

Greet the user warmly.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	compiler.gitRoot = gitRoot
	workflowData, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	_, err = compiler.CompileToYAML(workflowData, "workflow.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ubuntu-slim")
	assert.Contains(t, err.Error(), "self-hosted runner enforcement")
}

func TestCompileToYAML_AllowsMissingRepoConfig(t *testing.T) {
	t.Setenv(compilerenv.RequireSelfHostedRunners, "")
	gitRoot := t.TempDir()

	markdown := `---
name: compile-runner-missing-repo-config-test
on:
  workflow_dispatch:
engine: copilot
runs-on: self-hosted
---

# Mission

Greet the user warmly.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	compiler.gitRoot = gitRoot
	workflowData, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	compiledYAML, err := compiler.CompileToYAML(workflowData, "workflow.md")
	require.NoError(t, err)
	assert.Contains(t, compiledYAML, "compile-runner-missing-repo-config-test")
}

func TestCompileToYAML_RequiresValidRepoConfig(t *testing.T) {
	t.Setenv(compilerenv.RequireSelfHostedRunners, "")
	gitRoot := t.TempDir()
	writeAWJSON(t, gitRoot, `{"require_self_hosted_runners":}`)

	markdown := `---
name: compile-runner-invalid-repo-config-test
on:
  workflow_dispatch:
engine: copilot
runs-on: self-hosted
---

# Mission

Greet the user warmly.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	compiler.gitRoot = gitRoot
	workflowData, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	_, err = compiler.CompileToYAML(workflowData, "workflow.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to load aw.json")
}

func TestCompileToYAML_GHESCompatPinsStringAPI(t *testing.T) {
	markdown := `---
name: ghes-string-api
on:
  workflow_dispatch:
permissions:
  contents: read
engine: copilot
strict: false
steps:
  - name: Upload test artifact
    uses: actions/upload-artifact@v7
    with:
      name: test
      path: test.txt
---

# GHES string API pins
`

	compiler := NewFileCompiler(CompilerOptions{GHESCompat: true})
	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	yaml, err := compiler.CompileToYAML(wd, "workflow.md")
	require.NoError(t, err)
	assert.Contains(t, yaml, "actions/upload-artifact@c6a366c94c3e0affe28c06c8df20a878f24da3cf # v3.2.2")
	assert.Contains(t, yaml, "actions/download-artifact@a9bc5e6ef2cb54c177f32aa5726adaa15e7e2d59 # v3.1.0")
	assert.NotContains(t, yaml, "actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a # v7")
	assert.NotContains(t, yaml, "actions/download-artifact@3e5f45b2cfb9172054b4087a40e8e0b5a5461e7c # v8")
}

func TestCompileToYAML_OutputContainsWorkflowName(t *testing.T) {
	markdown := `---
name: my-unique-workflow
on: push
engine: copilot
---

# Do something
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	yaml, err := compiler.CompileToYAML(wd, "workflow.md")
	require.NoError(t, err)
	assert.Contains(t, yaml, "my-unique-workflow")
}

func TestParseWorkflowString_EmptyContent(t *testing.T) {
	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	_, err := compiler.ParseWorkflowString("", "workflow.md")
	require.Error(t, err)
}

func TestParseWorkflowString_FrontmatterOnly(t *testing.T) {
	markdown := `---
name: no-body
on: push
engine: copilot
---
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	// Should parse successfully even without markdown body
	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)
	assert.NotNil(t, wd)
}

func TestCompileToYAML_EndToEnd(t *testing.T) {
	// Full round trip: markdown string -> parse -> compile -> YAML string
	markdown := `---
name: e2e-test
description: End-to-end string API test
on:
  issues:
    types: [opened]
engine: copilot
---

# Mission

When a new issue is opened, add a welcome comment.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	yaml, err := compiler.CompileToYAML(wd, "workflow.md")
	require.NoError(t, err)

	// Verify the YAML is valid-looking
	// CompileToYAML skips the ASCII art header (wasm/editor mode), so YAML starts with the name
	assert.NotContains(t, yaml, "Agentic", "compiled YAML should not contain ASCII art header")
	assert.Contains(t, yaml, "e2e-test")
	assert.Contains(t, yaml, "issues")
}

func TestCompileToYAML_PromptContentInlined(t *testing.T) {
	// Verify that the markdown prompt content is inlined in the compiled YAML
	// when using ParseWorkflowString (the Wasm/browser path).
	// This is the key regression test for the wasm live editor prompt issue.
	markdown := `---
name: hello-world
on:
  workflow_dispatch:
engine: copilot
---

# Mission

Say hello to the world!
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	yamlOutput, err := compiler.CompileToYAML(wd, "workflow.md")
	require.NoError(t, err)

	// The prompt content should be inlined in the YAML, not behind a runtime-import macro
	assert.Contains(t, yamlOutput, "# Mission", "compiled YAML should contain the markdown heading")
	assert.Contains(t, yamlOutput, "Say hello to the world!", "compiled YAML should contain the markdown body")
	assert.NotContains(t, yamlOutput, "{{#runtime-import", "compiled YAML from string API should not contain runtime-import macros")
}

func TestCompileToYAML_PromptContentInlinedWithExpressions(t *testing.T) {
	// Verify that GitHub expressions in the markdown prompt are properly handled
	// when inlined (expressions should be extracted and replaced with env vars)
	markdown := `---
name: expr-test
on:
  issues:
    types: [opened]
engine: copilot
---

# Mission

Handle issue ${{ github.event.issue.number }} in repo ${{ github.repository }}.
`

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)

	wd, err := compiler.ParseWorkflowString(markdown, "workflow.md")
	require.NoError(t, err)

	yamlOutput, err := compiler.CompileToYAML(wd, "workflow.md")
	require.NoError(t, err)

	// The prompt content should be present (with expressions replaced by env var references)
	assert.Contains(t, yamlOutput, "# Mission", "compiled YAML should contain the markdown heading")
	assert.Contains(t, yamlOutput, "Handle issue", "compiled YAML should contain the prompt text")
	assert.NotContains(t, yamlOutput, "{{#runtime-import", "compiled YAML from string API should not contain runtime-import macros")
}

func TestCompilerReuse_StringAndFileModesDoNotLeak(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))

	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	releaseLookups := 0
	compiler := NewCompiler(
		WithSkipValidation(true),
		WithWorkflowIdentifier("batch-workflow-id"),
	)
	compiler.quiet = true
	compiler.gitRoot = tmpDir
	compiler.engineReleaseNow = func() time.Time { return now }
	compiler.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(*http.Request) (*http.Response, error) {
		releaseLookups++
		return engineReleaseResponse(`{"tag_name":"v1.2.3","published_at":"2026-01-01T00:00:00Z"}`, http.StatusOK), nil
	})}

	// 1. Successful string parse followed by repeated CompileToYAML calls:
	// inlines the prompt, skips the header, and skips online release lookups
	// without leaving string-only modes enabled on the shared compiler.
	stringWorkflow := `---
on:
  workflow_dispatch:
engine:
  id: copilot
  version: "1.2.3"
  cooldown: 3
---

# String Mission

String-only prompt body.
`
	stringData, err := compiler.ParseWorkflowString(stringWorkflow, "editor.md")
	require.NoError(t, err)
	assert.False(t, compiler.inlinePrompt, "ParseWorkflowString must not leave inlinePrompt enabled")
	assert.Equal(t, "String Mission", stringData.DisplayName)

	for attempt := range 2 {
		yamlOut, compileErr := compiler.CompileToYAML(stringData, "editor.md")
		require.NoError(t, compileErr, "CompileToYAML attempt %d", attempt+1)
		assert.Contains(t, yamlOut, "String-only prompt body.", "string compile must inline prompt")
		assert.NotContains(t, yamlOut, "{{#runtime-import", "string compile must not use runtime-import")
		assert.NotContains(t, yamlOut, "gh-aw-metadata:", "CompileToYAML must skip header")
		assert.False(t, compiler.skipHeader, "CompileToYAML must not leave skipHeader enabled")
		assert.False(t, compiler.inlinePrompt, "CompileToYAML must not leave inlinePrompt enabled")
		assert.Zero(t, releaseLookups, "string compile must skip online release metadata lookups")
		assert.Nil(t, compiler.engineReleaseCache, "offline string compile must not initialize release cache")
	}

	// 2. Failed string parse followed by a file compile on the same compiler:
	// the file compile keeps its own name, normal runtime-import prompt handling,
	// lock file header, and online release check.
	failedString := `---
on:
  workflow_dispatch:
engine: unknown-failing-engine
---

# Stale String Name

Stale body that must never leak.
`
	_, err = compiler.ParseWorkflowString(failedString, "failed.md")
	require.Error(t, err)
	assert.False(t, compiler.inlinePrompt, "failed ParseWorkflowString must not leave inlinePrompt enabled")

	filePath := filepath.Join(workflowsDir, "real-file.md")
	fileWorkflow := `---
on:
  workflow_dispatch:
engine:
  id: copilot
  version: "1.2.3"
  cooldown: 3
---

# Real File Heading

File prompt body.
`
	require.NoError(t, os.WriteFile(filePath, []byte(fileWorkflow), 0o600))
	require.NoError(t, compiler.CompileWorkflow(filePath))

	lockBytes, err := os.ReadFile(filepath.Join(workflowsDir, "real-file.lock.yml"))
	require.NoError(t, err)
	lockYAML := string(lockBytes)

	assert.Contains(t, lockYAML, `name: "Real File Heading"`, "file compile must keep its own heading name")
	assert.NotContains(t, lockYAML, "Stale String Name", "failed string parse content must not leak into file name")
	assert.Contains(t, lockYAML, "gh-aw-metadata:", "file compile must keep its lock file header")
	assert.Contains(t, lockYAML, ".github/workflows/real-file.md", "file compile must keep runtime-import prompt reference")
	assert.NotContains(t, lockYAML, "File prompt body.", "file compile must not inline prompt after string compile")
	assert.Equal(t, 1, releaseLookups, "file compile must perform the online release check")
	assert.Equal(t, "batch-workflow-id", compiler.workflowIdentifier, "caller-supplied workflowIdentifier must persist across resets")
}

func TestCompilerReuse_PerWorkflowStateResetsWhileSharedCachesPersist(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	sharedDir := filepath.Join(workflowsDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	customEngineImport := `---
engine:
  id: reuse-custom
  display-name: Reuse Custom
  description: Custom engine for reset lifecycle test
  auth:
    - role: session
      secret: REUSE_CUSTOM_TOKEN
  behaviors:
    supported-env-var-keys:
      - REUSE_CUSTOM_TOKEN
    installation:
      package-manager: npm
      package-name: "@example/reuse-custom"
      version: "1.0.0"
      step-name: Install Reuse Custom
      binary-name: reuse-custom
      include-node-setup: true
    execution:
      command-name: reuse-custom
      args:
        - run
      step-name: Execute Reuse Custom
---
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "reuse-custom.md"), []byte(customEngineImport), 0o600))

	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
		WithWorkflowIdentifier("shared-batch-id"),
	)
	compiler.quiet = true
	compiler.gitRoot = tmpDir

	// Initialize shared caches and batch warnings before running mixed parses/compiles.
	actionCache := compiler.GetSharedActionCache()
	actionResolver := compiler.GetSharedActionResolver()
	importCache := compiler.getSharedImportCache()
	compiler.AddSafeUpdateWarning("existing-batch-warning")

	// 1. Custom engine registered during file parse stays intact for its compile.
	withImportFile := filepath.Join(workflowsDir, "uses-custom.md")
	withImportContent := `---
name: uses-custom
on:
  workflow_dispatch:
imports:
  - shared/reuse-custom.md
---

# Custom engine workflow
`
	require.NoError(t, os.WriteFile(withImportFile, []byte(withImportContent), 0o600))
	fileData, err := compiler.ParseWorkflowFile(withImportFile)
	require.NoError(t, err)
	inspectedPath := filepath.Join(workflowsDir, "inspected.md")
	inspectedEngine, err := compiler.ResolveEffectiveEngineID("---\nengine: copilot\n---\n", inspectedPath)
	require.NoError(t, err)
	assert.Equal(t, "copilot", inspectedEngine)
	assert.Empty(t, compiler.markdownPath, "parsing and inspection must not install a source on the host")
	require.NotNil(t, fileData.EngineDefinitions.ByID["reuse-custom"], "engine inspection must preserve the parsed workflow's custom engine")
	require.Nil(t, compiler.engineCatalog.Get("reuse-custom"), "imports must not modify the host's catalog")
	require.NoError(t, compiler.CompileWorkflowData(fileData, withImportFile))

	// 2. Next string parse resets custom engine registrations so reuse-custom cannot leak.
	withoutImportContent := `---
name: leaks-custom
on:
  workflow_dispatch:
engine: reuse-custom
---

# Should fail without import
`
	_, err = compiler.ParseWorkflowString(withoutImportContent, filepath.Join(workflowsDir, "no-import.md"))
	require.Error(t, err, "ParseWorkflowString must reset custom engine registrations from earlier parse")

	// 3. String parse with the import registers the custom engine and keeps it intact for CompileToYAML.
	stringWithImportData, err := compiler.ParseWorkflowString(withImportContent, filepath.Join(workflowsDir, "string-custom.md"))
	require.NoError(t, err)
	yamlOut, err := compiler.CompileToYAML(stringWithImportData, filepath.Join(workflowsDir, "string-custom.md"))
	require.NoError(t, err)
	assert.Contains(t, yamlOut, "Execute Reuse Custom")

	// 4. Subsequent file parse also resets custom engine registrations.
	withoutImportFile := filepath.Join(workflowsDir, "no-import-file.md")
	require.NoError(t, os.WriteFile(withoutImportFile, []byte(withoutImportContent), 0o600))
	_, err = compiler.ParseWorkflowFile(withoutImportFile)
	require.Error(t, err, "ParseWorkflowFile must reset custom engine registrations from earlier string parse")

	// 5. CompileToYAML resets wildcardAppTokenSteps just like CompileWorkflowData.
	plainWorkflow := `---
name: plain-workflow
on:
  workflow_dispatch:
engine: copilot
---

# Plain workflow
`
	plainData, err := compiler.ParseWorkflowString(plainWorkflow, "plain.md")
	require.NoError(t, err)
	compiler.compileState.wildcardAppTokenSteps = appTokenOrigins{
		{jobName: "previous", id: "stale", clientID: "id", privateKey: "key"}: true,
	}
	_, err = compiler.CompileToYAML(plainData, "plain.md")
	require.NoError(t, err)
	assert.Empty(t, compiler.compileState.wildcardAppTokenSteps, "CompileToYAML must reset wildcardAppTokenSteps")

	// 6. Back-to-back parses without compiling keep schedule comments separate.
	friendlyScheduleWorkflow := `---
name: friendly-schedule
on:
  schedule: daily around 09:00
engine: copilot
---

# Friendly schedule
`
	rawCronWorkflow := `---
name: raw-cron
on:
  schedule:
    - cron: "0 9 * * 1"
engine: copilot
---

# Raw cron
`
	_, err = compiler.ParseWorkflowString(friendlyScheduleWorkflow, "friendly.md")
	require.NoError(t, err)
	rawCronData, err := compiler.ParseWorkflowString(rawCronWorkflow, "raw-cron.md")
	require.NoError(t, err)
	assert.NotContains(t, rawCronData.Triggers.YAML, "Friendly format:", "second parse must not inherit previous schedule comments")

	// 7. Long-lived caches, batch warnings, and workflowIdentifier stay intact.
	assert.Same(t, actionCache, compiler.GetSharedActionCache(), "shared actionCache must persist across resets")
	assert.Same(t, actionResolver, compiler.GetSharedActionResolver(), "shared actionResolver must persist across resets")
	assert.Same(t, importCache, compiler.getSharedImportCache(), "shared importCache must persist across resets")
	assert.Equal(t, "shared-batch-id", compiler.workflowIdentifier, "workflowIdentifier must persist across resets")
	assert.Contains(t, compiler.BatchReport().SafeUpdateWarnings, "existing-batch-warning", "batch warning lists must persist across resets")
}

func TestCompileScratchState_IsolatedAcrossCompiles(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))

	richPath := filepath.Join(workflowsDir, "rich.md")
	richWorkflow := `---
on: workflow_dispatch
strict: false
engine:
  id: copilot
  durable: {}
sandbox:
  mcp:
    version: "v0.5.19"
safe-outputs:
  create-issue:
jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    outputs:
      release_id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
---

# Rich Workflow

Release ID: ${{ needs.release.outputs.release_id }}

## agent: helper
---
model: small
tools: [Read]
---
Assist with release checks.
## end agent: helper
`
	require.NoError(t, os.WriteFile(richPath, []byte(richWorkflow), 0o600))

	compiler := NewCompiler(WithSkipValidation(true))
	compiler.quiet = true
	compiler.gitRoot = tmpDir

	// Compiling the exact same parsed WorkflowData twice produces byte-identical output.
	richData, err := compiler.ParseWorkflowFile(richPath)
	require.NoError(t, err)

	lockPath := filepath.Join(workflowsDir, "rich.lock.yml")
	require.NoError(t, compiler.CompileWorkflowData(richData, richPath))
	firstLock, err := os.ReadFile(lockPath)
	require.NoError(t, err)

	assert.Contains(t, string(firstLock), DurableRestoreStepName)
	assert.Contains(t, string(firstLock), "Resolve deferred prompt expressions")
	assert.Contains(t, string(firstLock), "GH_AW_INFO_MARKDOWN_METADATA")
	assert.Contains(t, string(firstLock), ".github/workflows/rich.md")
	assert.Equal(t, compileState{}, compiler.compileState, "per-compile scratch state must be cleared once compilation finishes")

	require.NoError(t, os.Remove(lockPath))
	require.NoError(t, compiler.CompileWorkflowData(richData, richPath))
	secondLock, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	assert.Equal(t, string(firstLock), string(secondLock), "compiling the same parsed workflow twice must produce identical output")

	// Direct rendering helpers invoked on the same compiler for a different,
	// non-durable workflow must not inherit scratch state from richWorkflow.
	simpleWorkflow := `---
name: simple-workflow
on: workflow_dispatch
strict: false
engine: copilot
---

# Simple Workflow

Do a basic task.
`
	simpleData, err := compiler.ParseWorkflowString(simpleWorkflow, "simple.md")
	require.NoError(t, err)

	engine, err := compiler.getAgenticEngine("copilot")
	require.NoError(t, err)
	var directExecSteps, freshExecSteps strings.Builder
	agent := &preparedAgent{data: simpleData, engine: engine}
	compiler.generateEngineExecutionSteps(compiler.engineBinding, &directExecSteps, agent, "/tmp/agent.log")
	freshCompiler := NewCompiler(WithSkipValidation(true))
	freshCompiler.quiet = true
	freshCompiler.gitRoot = tmpDir
	freshCompiler.generateEngineExecutionSteps(freshCompiler.engineBinding, &freshExecSteps, agent, "/tmp/agent.log")
	assert.Equal(t, freshExecSteps.String(), directExecSteps.String(), "direct generateEngineExecutionSteps must not reuse prior durable plan")

	var directHeader, freshHeader strings.Builder
	require.NoError(t, compiler.generateManifestHeader(&directHeader, simpleData, headerInventory{}))
	require.NoError(t, freshCompiler.generateManifestHeader(&freshHeader, simpleData, headerInventory{}))
	assert.Equal(t, freshHeader.String(), directHeader.String(), "direct generateManifestHeader must not reuse prior markdown metadata")
	assert.NotContains(t, directHeader.String(), "Assist with release checks.")

	var substitution strings.Builder
	compiler.generateDeferredPromptSubstitutionStep(compiler.engineBinding, &substitution, simpleData, nil)
	assert.Empty(t, substitution.String(), "no deferred bindings means no substitution step")

	// Reusing the same compiler for a simpler full compile matches a fresh compiler byte-for-byte.
	reusedOutput, err := compiler.CompileToYAML(simpleData, "simple.md")
	require.NoError(t, err)
	assert.Equal(t, compileState{}, compiler.compileState)

	freshData, err := freshCompiler.ParseWorkflowString(simpleWorkflow, "simple.md")
	require.NoError(t, err)
	freshOutput, err := freshCompiler.CompileToYAML(freshData, "simple.md")
	require.NoError(t, err)

	assert.Equal(t, freshOutput, reusedOutput, "reused compiler must match fresh compiler output without scratch leaks")
}

func TestCompileResult_ExplicitHandoffAndSafeUpdateDynamicSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))

	workflowPath := filepath.Join(workflowsDir, "dynamic-secret.md")
	workflowContent := `---
on:
  workflow_dispatch:
    inputs:
      secret_name:
        type: string
        required: true
engine: copilot
strict: true
steps:
  - name: Check python
    run: python3 --version
jobs:
  helper:
    runs-on: ubuntu-latest
    steps:
      - name: Use dynamic secret
        env:
          DYNAMIC_TOKEN: ${{ secrets[inputs.secret_name] }}
        run: echo "ok"
---

# Dynamic Secret Workflow

Check runtime setup.
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflowContent), 0o600))

	lockPath := filepath.Join(workflowsDir, "dynamic-secret.lock.yml")
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	compiler.quiet = true
	compiler.gitRoot = tmpDir
	compiler.priorManifests = map[string]*GHAWManifest{
		filepath.Clean(lockPath): {Version: currentGHAWManifestVersion},
	}

	data, err := compiler.ParseWorkflowFile(workflowPath)
	require.NoError(t, err)

	first, err := compiler.CompileWorkflowDataWithResult(data, workflowPath)
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Contains(t, first.DynamicSecretReferences, "${{ secrets[inputs.secret_name] }}")
	assert.Equal(t, GetCompiledVersionForEmission(compiler.version), first.CompiledVersion)
	var hasPython bool
	for _, req := range first.RuntimeRequirements {
		if req.Runtime != nil && req.Runtime.ID == "python" {
			hasPython = true
		}
	}
	assert.True(t, hasPython, "CompileResult.RuntimeRequirements should include detected python runtime")
	assert.Equal(t, compileState{}, compiler.compileState, "compileState must be cleared after compilation")

	// Safe update must detect the newly introduced computed secret selector via CompileResult.
	expectedSelectorHash := normalizeDynamicSecretReferences([]string{"${{ secrets[inputs.secret_name] }}"})[0]
	warnings := compiler.BatchReport().SafeUpdateWarnings
	require.NotEmpty(t, warnings, "safe update should warn on newly introduced computed secret selector")
	assert.Contains(t, strings.Join(warnings, "\n"), expectedSelectorHash)

	// Recompiling the same WorkflowData returns the same results without leaking state.
	second, err := compiler.CompileWorkflowDataWithResult(data, workflowPath)
	require.NoError(t, err)
	assert.Equal(t, first, second)

	// Dry-run compilation also returns computed secret selectors directly without copy-back.
	dryRunCompiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	dryRunCompiler.quiet = true
	dryRunCompiler.dryRun = true
	dryRunCompiler.gitRoot = tmpDir
	dryRunCompiler.priorManifests = map[string]*GHAWManifest{
		filepath.Clean(lockPath): {Version: currentGHAWManifestVersion},
	}

	dryRunResult, err := dryRunCompiler.CompileWorkflowDataWithResult(data, workflowPath)
	require.NoError(t, err)
	require.NotNil(t, dryRunResult)
	assert.Contains(t, dryRunResult.DynamicSecretReferences, "${{ secrets[inputs.secret_name] }}")
	assert.Equal(t, GetCompiledVersionForEmission(dryRunCompiler.version), dryRunResult.CompiledVersion)
	dryRunWarnings := dryRunCompiler.BatchReport().SafeUpdateWarnings
	require.NotEmpty(t, dryRunWarnings, "dry-run safe update should still warn on newly introduced computed secret selector")
	assert.Contains(t, strings.Join(dryRunWarnings, "\n"), expectedSelectorHash)
	assert.Empty(t, dryRunResult.RuntimeRequirements, "dry-run removes authored steps so python runtime is not rendered")

	// Toggling schema/package validation must not alter dry-run CompileResult.RuntimeRequirements.
	dryRunValidatedCompiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false))
	dryRunValidatedCompiler.quiet = true
	dryRunValidatedCompiler.dryRun = true
	dryRunValidatedCompiler.gitRoot = tmpDir
	dryRunValidatedCompiler.priorManifests = map[string]*GHAWManifest{
		filepath.Clean(lockPath): {Version: currentGHAWManifestVersion},
	}
	dryRunValidatedResult, err := dryRunValidatedCompiler.CompileWorkflowDataWithResult(data, workflowPath)
	require.NoError(t, err)
	assert.Equal(t, dryRunResult.RuntimeRequirements, dryRunValidatedResult.RuntimeRequirements, "dry-run runtime inventory must not change when validation is enabled")
}

func TestCompileResult_ParseActionFailuresStayScopedToParsedWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
	workflowsDir := filepath.Join(tmpDir, constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))

	unpinnedPath := filepath.Join(workflowsDir, "unpinned.md")
	cleanPath := filepath.Join(workflowsDir, "clean.md")
	require.NoError(t, os.WriteFile(unpinnedPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
steps:
  - name: Unpinned step
    uses: unknown-org/unpinned-action@v1
---

# Unpinned
`), 0o600))
	require.NoError(t, os.WriteFile(cleanPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
---

# Clean
`), 0o600))

	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	compiler.quiet = true
	compiler.gitRoot = tmpDir
	compiler.actionCache = NewActionCache(tmpDir)
	compiler.actionResolver = NewActionResolver(compiler.actionCache)
	compiler.actionResolver.offline = true

	// Parse both workflows before compiling either.
	unpinnedData, err := compiler.ParseWorkflowFile(unpinnedPath)
	require.NoError(t, err)
	cleanData, err := compiler.ParseWorkflowFile(cleanPath)
	require.NoError(t, err)

	// Compile unpinned first, then clean.
	unpinnedRes, err := compiler.CompileWorkflowDataWithResult(unpinnedData, unpinnedPath)
	require.NoError(t, err)
	require.NotEmpty(t, unpinnedRes.ActionResolutionFailures, "unpinned workflow must retain its parse-time pin failure after another parse")
	assert.Equal(t, "unknown-org/unpinned-action", unpinnedRes.ActionResolutionFailures[0].Repo)

	cleanRes, err := compiler.CompileWorkflowDataWithResult(cleanData, cleanPath)
	require.NoError(t, err)
	assert.Empty(t, cleanRes.ActionResolutionFailures, "clean workflow must not inherit failures from another workflow")

	// Parse in the reverse order (clean first, unpinned second) and compile clean first.
	cleanData2, err := compiler.ParseWorkflowFile(cleanPath)
	require.NoError(t, err)
	unpinnedData2, err := compiler.ParseWorkflowFile(unpinnedPath)
	require.NoError(t, err)

	cleanRes2, err := compiler.CompileWorkflowDataWithResult(cleanData2, cleanPath)
	require.NoError(t, err)
	assert.Empty(t, cleanRes2.ActionResolutionFailures, "clean workflow compiled after parsing an unpinned workflow must have no failures")

	unpinnedRes2, err := compiler.CompileWorkflowDataWithResult(unpinnedData2, unpinnedPath)
	require.NoError(t, err)
	require.NotEmpty(t, unpinnedRes2.ActionResolutionFailures)
	assert.Equal(t, "unknown-org/unpinned-action", unpinnedRes2.ActionResolutionFailures[0].Repo)
}

func TestCompileResult_SafeOutputActionFailuresSurviveRecompile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "safe-action.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
steps:
  - uses: unknown-org/source-action@v2
safe-outputs:
  actions:
    custom-output:
      uses: unknown-org/unpinned-action@v1
    another-output:
      uses: unknown-org/another-action@v1
---

# Safe Output Action
`), 0o600))

	compiler := NewCompiler(WithSkipValidation(true))
	compiler.quiet = true
	compiler.gitRoot = dir
	compiler.actionCache = NewActionCache(dir)
	compiler.actionResolver = NewActionResolver(compiler.actionCache)
	compiler.actionResolver.offline = true
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.Len(t, data.Document.UnresolvedActions, 1)
	sourceFailure := data.Document.UnresolvedActions[0]
	require.Equal(t, "unknown-org/source-action", sourceFailure.Repo)
	require.Len(t, data.SafeOutputs.Actions, 2)
	for _, action := range data.SafeOutputs.Actions {
		action.Inputs = map[string]*ActionYAMLInput{}
	}

	for range 2 {
		result, err := compiler.CompileWorkflowDataWithResult(data, path)
		require.NoError(t, err)
		lock, err := os.ReadFile(filepath.Join(dir, "safe-action.lock.yml"))
		require.NoError(t, err)
		manifest, err := ExtractGHAWManifestFromLockFile(string(lock))
		require.NoError(t, err)
		require.NotNil(t, manifest)
		var failures []GHAWManifestResolutionFailure
		for _, failure := range result.ActionResolutionFailures {
			if strings.HasPrefix(failure.Repo, "unknown-org/") {
				failures = append(failures, failure)
			}
		}
		assert.Equal(t, []GHAWManifestResolutionFailure{
			{Repo: "unknown-org/another-action", Ref: "v1", ErrorType: "dynamic_resolution_failed"},
			{Repo: "unknown-org/source-action", Ref: "v2", ErrorType: "dynamic_resolution_failed"},
			{Repo: "unknown-org/unpinned-action", Ref: "v1", ErrorType: "dynamic_resolution_failed"},
		}, failures)
		for _, failure := range failures {
			assert.Contains(t, manifest.ResolutionFailures, failure)
		}
		require.Len(t, data.Document.UnresolvedActions, 1)
		assert.Equal(t, sourceFailure, data.Document.UnresolvedActions[0])
		for _, action := range data.SafeOutputs.Actions {
			assert.Empty(t, action.ResolvedRef, "compilation must not store fallback refs on parsed actions")
		}
	}

	cleanPath := filepath.Join(dir, "clean.md")
	require.NoError(t, os.WriteFile(cleanPath, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n---\n# Clean\n"), 0o600))
	clean, err := compiler.ParseWorkflowFile(cleanPath)
	require.NoError(t, err)
	result, err := compiler.CompileWorkflowDataWithResult(clean, cleanPath)
	require.NoError(t, err)
	assert.Empty(t, result.ActionResolutionFailures)
}

func TestCompileResult_RuntimeSetupPreservesParsedSteps(t *testing.T) {
	compiler := NewCompiler(WithSkipValidation(true))
	compiler.quiet = true
	const filename = "runtime-setup.md"
	data, err := compiler.ParseWorkflowString(`---
on: workflow_dispatch
engine: copilot
strict: false
steps:
  - uses: actions/setup-node@v4
    with:
      cache: npm
  - run: node --version
---
# Runtime setup
`, filename)
	require.NoError(t, err)
	steps := data.Steps

	first, err := compiler.CompileToYAML(data, filename)
	require.NoError(t, err)
	const npmCacheLine = `(?m)^[ \t]+cache: ['"]?npm['"]?[ \t]*$`
	assert.Regexp(t, npmCacheLine, first)
	require.Equal(t, steps, data.Steps)

	second, err := compiler.CompileToYAML(data, filename)
	require.NoError(t, err)
	assert.Regexp(t, npmCacheLine, second)
	assert.Equal(t, steps, data.Steps)
}

func TestCompileCaches_IsolatedAcrossCompiles(t *testing.T) {
	compiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	compiler.quiet = true

	// 1. Valid workflow with concurrency, explicit GitHub toolsets, and custom allowed domains:
	// compiling the exact same parsed WorkflowData twice produces byte-identical output and
	// leaves compileState empty after each compile.
	issuesWorkflow := `---
name: issues-workflow
on: workflow_dispatch
strict: false
engine: copilot
sandbox:
  mcp:
    version: "v0.5.19"
concurrency:
  group: "issues-${{ github.ref }}"
permissions:
  contents: read
  issues: read
network:
  allowed:
    - example.com
tools:
  github:
    toolsets: [issues]
    allowed: [list_issues]
---

# Issues Workflow
`
	issuesData, err := compiler.ParseWorkflowString(issuesWorkflow, "issues.md")
	require.NoError(t, err)

	firstOutput, err := compiler.CompileToYAML(issuesData, "issues.md")
	require.NoError(t, err)
	assert.Contains(t, firstOutput, "example.com")
	assert.Equal(t, compileState{}, compiler.compileState, "per-compile caches must clear after compile")

	secondOutput, err := compiler.CompileToYAML(issuesData, "issues.md")
	require.NoError(t, err)
	assert.Equal(t, firstOutput, secondOutput, "compiling the same parsed workflow twice must produce identical output")
	assert.Equal(t, compileState{}, compiler.compileState)

	// 2. Different network and toolset configurations compiled on the same reused compiler
	// must not inherit allowed domains or parsed toolsets from the first workflow, and must
	// match a fresh compiler byte-for-byte.
	otherWorkflow := `---
name: other-workflow
on: workflow_dispatch
strict: false
engine: copilot
concurrency:
  group: "other-${{ github.run_id }}"
permissions:
  contents: read
  pull-requests: read
network:
  allowed:
    - other.example.org
tools:
  github:
    toolsets: [pull_requests]
    allowed: [pull_request_read]
---

# Other Workflow
`
	otherData, err := compiler.ParseWorkflowString(otherWorkflow, "other.md")
	require.NoError(t, err)

	reusedOtherOutput, err := compiler.CompileToYAML(otherData, "other.md")
	require.NoError(t, err)
	assert.Contains(t, reusedOtherOutput, "other.example.org")
	assert.NotContains(t, reusedOtherOutput, "example.com", "allowed domains must not leak across workflows")
	assert.Equal(t, compileState{}, compiler.compileState)

	freshCompiler := NewCompiler(
		WithNoEmit(true),
		WithSkipValidation(true),
	)
	freshCompiler.quiet = true
	freshOtherData, err := freshCompiler.ParseWorkflowString(otherWorkflow, "other.md")
	require.NoError(t, err)
	freshOtherOutput, err := freshCompiler.CompileToYAML(freshOtherData, "other.md")
	require.NoError(t, err)
	assert.Equal(t, freshOtherOutput, reusedOtherOutput, "reused compiler must match fresh compiler output")

	// 3. Empty network allow-list on the reused compiler must stay empty (not reuse prior domains).
	emptyNetworkWorkflow := `---
name: empty-network-workflow
on: workflow_dispatch
strict: false
engine: copilot
network: {}
---

# Empty Network Workflow
`
	emptyData, err := compiler.ParseWorkflowString(emptyNetworkWorkflow, "empty-network.md")
	require.NoError(t, err)
	reusedEmptyOutput, err := compiler.CompileToYAML(emptyData, "empty-network.md")
	require.NoError(t, err)
	assert.NotContains(t, reusedEmptyOutput, "other.example.org")
	assert.NotContains(t, reusedEmptyOutput, "example.com")

	freshEmptyCompiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	freshEmptyCompiler.quiet = true
	freshEmptyData, err := freshEmptyCompiler.ParseWorkflowString(emptyNetworkWorkflow, "empty-network.md")
	require.NoError(t, err)
	freshEmptyOutput, err := freshEmptyCompiler.CompileToYAML(freshEmptyData, "empty-network.md")
	require.NoError(t, err)
	assert.Equal(t, freshEmptyOutput, reusedEmptyOutput)

	// 4. Cached parsed toolsets must not leak from issuesWorkflow to a workflow whose
	// toolsets do not include "issues".
	mismatchedToolsetWorkflow := `---
name: mismatched-toolset
on: workflow_dispatch
strict: false
engine: copilot
permissions:
  contents: read
  pull-requests: read
tools:
  github:
    toolsets: [pull_requests]
    allowed: [list_issues]
---

# Mismatched Toolset Workflow
`
	mismatchedData, err := compiler.ParseWorkflowString(mismatchedToolsetWorkflow, "mismatched.md")
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(mismatchedData, "mismatched.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "issues")
	assert.Equal(t, compileState{}, compiler.compileState)

	// 5. Concurrency group expression validation errors must persist across repeated compiles
	// of the same parsed workflow and must not leak to subsequent valid workflows.
	invalidConcurrencyWorkflow := `---
name: invalid-concurrency
on: workflow_dispatch
strict: false
engine: copilot
concurrency:
  group: "${{ github.ref || }}"
---

# Invalid Concurrency Workflow
`
	invalidConcurrencyData, err := compiler.ParseWorkflowString(invalidConcurrencyWorkflow, "invalid-concurrency.md")
	require.NoError(t, err)
	for attempt := range 2 {
		_, err = compiler.CompileToYAML(invalidConcurrencyData, "invalid-concurrency.md")
		require.Error(t, err, "invalid concurrency attempt %d must fail", attempt+1)
		assert.Contains(t, err.Error(), "workflow-level concurrency validation failed")
		assert.Equal(t, compileState{}, compiler.compileState)
	}

	// Compiling a valid workflow afterward on the same compiler must still succeed.
	recompiledIssuesOutput, err := compiler.CompileToYAML(issuesData, "issues.md")
	require.NoError(t, err)
	assert.Equal(t, firstOutput, recompiledIssuesOutput)
	assert.Equal(t, compileState{}, compiler.compileState)

	// 6. Pi's default-model shallow copy must still reuse the per-compile allowed-domains
	// cache so configured hosts (e.g. GITHUB_COPILOT_BASE_URL) stay in the AWF allow-list.
	piWorkflow := `---
name: pi-custom-target
on: workflow_dispatch
strict: false
engine:
  id: pi
  model-catalog: false
  env:
    GITHUB_COPILOT_BASE_URL: https://copilot-proxy.example.internal/v1
network:
  allowed:
    - defaults
---

# Pi Custom Target Workflow
`
	piData, err := compiler.ParseWorkflowString(piWorkflow, "pi-custom-target.md")
	require.NoError(t, err)
	piOutput, err := compiler.CompileToYAML(piData, "pi-custom-target.md")
	require.NoError(t, err)
	agentConfig := agentAWFConfigFromLock(t, []byte(piOutput))
	network, ok := agentConfig["network"].(map[string]any)
	require.True(t, ok, "agent AWF config must include network policy")
	assert.Contains(t, network["allowDomains"], "copilot-proxy.example.internal")
	assert.Equal(t, compileState{}, compiler.compileState)
}

func TestResolvedPermissions_RepeatedCompilation(t *testing.T) {
	compiler := NewCompiler(WithSkipValidation(true))
	compiler.quiet = true

	validWorkflow := `---
name: permissions-parity
on: pull_request
strict: false
engine: copilot
sandbox:
  mcp:
    version: "v0.5.19"
permissions:
  contents: read
  issues: read
  pull-requests: read
---

# Permissions Parity

Review the pull request.
`
	data, err := compiler.ParseWorkflowString(validWorkflow, "permissions-parity.md")
	require.NoError(t, err)
	assert.Equal(t, compileState{}, compiler.compileState, "parsing must not leave compile state populated")

	firstOutput, err := compiler.CompileToYAML(data, "permissions-parity.md")
	require.NoError(t, err)
	assert.Equal(t, compileState{}, compiler.compileState, "compile state must be cleared once compilation finishes")

	secondOutput, err := compiler.CompileToYAML(data, "permissions-parity.md")
	require.NoError(t, err)
	assert.Equal(t, firstOutput, secondOutput, "compiling the same parsed workflow twice must produce identical output")
	assert.Equal(t, compileState{}, compiler.compileState)

	// Invalid permission scope name errors must be preserved across repeated compiles
	// of the same parsed WorkflowData and must not leak state after failure.
	invalidScopeData := *data
	invalidScopeData.Permissions = extractPermissions(map[string]any{"permissions": map[string]any{"contnts": "read"}})

	_, err = compiler.CompileToYAML(&invalidScopeData, "permissions-parity.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "contnts")
	assert.Equal(t, compileState{}, compiler.compileState, "compile state must be cleared when compilation fails")

	_, err = compiler.CompileToYAML(&invalidScopeData, "permissions-parity.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "contnts")
	assert.Equal(t, compileState{}, compiler.compileState)

}
