//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const documentWorkflowSource = `---
name: Document workflow
on:
  workflow_dispatch:
permissions:
  contents: read
engine: copilot
tools:
  bash: [echo]
safe-outputs:
  create-issue:
    max: 1
steps:
  - name: Authored step
    run: echo authored
---

# Mission

Find something worth reporting.
`

func TestParseWorkflowDocumentEditsAndTypedConfig(t *testing.T) {
	document, err := aw.Parse(documentWorkflowSource)
	require.NoError(t, err)
	document.Frontmatter["name"] = "Edited document"
	document.Markdown = "\n# Edited mission\n\nUse the edited prompt.\n"
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	data, err := compiler.ParseWorkflowDocument(document, "edited.md")
	require.NoError(t, err)
	assert.Equal(t, "Edited document", data.DisplayName)
	assert.Contains(t, data.Document.RawMarkdown, "Use the edited prompt.")
	require.NotNil(t, data.Document.Source)
	assert.Equal(t, "Edited document", data.Name)
	assert.Equal(t, "copilot", data.Document.Source.Frontmatter()["engine"])
	require.NotNil(t, data.SafeOutputs)
	assert.Equal(t, document.Frontmatter, data.Document.Source.Frontmatter())
}

func TestParseWithoutInstallingWorkflow(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = `---
on: workflow_dispatch
engine: copilot
strict: false
steps:
  - run: echo authored
    network: {}
jobs:
  prepare:
    runs-on: ubuntu-latest
    steps:
      - run: echo prepare
        network: {}
---
Run the task.
`
	c := newHostContractCompiler(t, "file", "original.md")
	document, err := aw.Parse(source)
	require.NoError(t, err)
	before, err := aw.Emit(document)
	require.NoError(t, err)
	original, err := c.ParseWorkflowDocument(document, "original.md")
	require.NoError(t, err)
	require.True(t, original.Document.Source.IsVirtual())
	require.Equal(t, 1, original.SandboxedAgentStepCount)
	require.Empty(t, c.markdownPath)

	writeWorkflowFile(t, ".", "retry.md", "---\non: workflow_dispatch\nimports: [missing.md]\n---\nRun.\n")
	_, err = c.ParseWorkflowFile("retry.md")
	require.ErrorContains(t, err, "missing.md")
	require.Empty(t, c.markdownPath)
	checked := false
	c.configuredModelValidator = func(*WorkflowData) []string {
		checked = true
		require.Zero(t, c.workflowRun, "even during validation the host has no current workflow")
		require.Empty(t, c.markdownPath)
		return nil
	}
	writeWorkflowFile(t, ".", "retry.md", documentWorkflowSource)
	retry, err := c.ParseWorkflowFile("retry.md")
	require.NoError(t, err)
	require.True(t, checked)
	require.False(t, retry.Document.Source.IsVirtual())
	require.Zero(t, retry.SandboxedAgentStepCount)
	got, err := c.CompileToYAML(original, "original.md")
	require.NoError(t, err)
	require.Regexp(t, `GH_AW_AWF_STEP_INDEX: ["']?000001`, got)
	require.Regexp(t, `GH_AW_AWF_STEP_INDEX: ["']?000002`, got)
	after, err := aw.Emit(document)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestDocumentConfigurationMatchesFileCompiler(t *testing.T) {
	document, err := aw.Parse(documentWorkflowSource)
	require.NoError(t, err)
	for key, command := range map[string]string{
		"pre-steps": "echo pre", "pre-agent-steps": "echo before agent", "post-steps": "echo post",
	} {
		document.Frontmatter[key] = []any{map[string]any{"run": command}}
	}
	document.Frontmatter["services"] = map[string]any{"redis": map[string]any{"image": "redis:7"}}
	document.Frontmatter["jobs"] = map[string]any{
		"prepare": map[string]any{
			"runs-on": "ubuntu-latest", "steps": []any{map[string]any{"run": "echo prepare"}},
		},
	}
	content, err := aw.Emit(document)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "document.md")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	fileCompiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	expected, err := fileCompiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	documentCompiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	actual, err := documentCompiler.ParseWorkflowDocument(document, path)
	require.NoError(t, err)
	assert.NotEmpty(t, actual.PreSteps)
	assert.NotEmpty(t, actual.PreAgentSteps)
	assert.NotEmpty(t, actual.PostSteps)
	assert.NotEmpty(t, actual.Services)
	assert.Contains(t, actual.Jobs, "prepare")
	assert.Equal(t, expected.PreSteps, actual.PreSteps)
	assert.Equal(t, expected.PreAgentSteps, actual.PreAgentSteps)
	assert.Equal(t, expected.PostSteps, actual.PostSteps)
	assert.Equal(t, expected.Services, actual.Services)
	assert.Equal(t, expected.Jobs, actual.Jobs)
	assert.Equal(t, expected.SafeOutputs, actual.SafeOutputs)
}

func TestSourceDocumentRetainedBeforePreprocessing(t *testing.T) {
	source := "---\nname: Source fidelity\non: daily\nengine: copilot\n---\n\n# Mission  \n\nDo work.  \n"
	path := filepath.Join(t.TempDir(), "workflow.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	for _, mode := range []string{"file", "string"} {
		t.Run(mode, func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
			var data *WorkflowData
			var err error
			if mode == "file" {
				data, err = compiler.ParseWorkflowFile(path)
			} else {
				data, err = compiler.ParseWorkflowString(source, path)
			}
			require.NoError(t, err)
			require.NotNil(t, data.Document.Source)
			assert.Equal(t, "daily", data.Document.Source.Frontmatter()["on"])
			emitted, err := aw.Emit(data.Document.Source.Snapshot())
			require.NoError(t, err)
			assert.Equal(t, source, emitted)
		})
	}
}

func TestDocumentRelativeImports(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"),
		[]byte("---\ntools:\n  bash: [echo]\n---\n\nImported guidance.\n"), 0o600))
	document, err := aw.Parse("---\non: workflow_dispatch\nengine: copilot\nimports: [shared.md]\n---\n\n# Main mission\n")
	require.NoError(t, err)
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	data, err := compiler.ParseWorkflowDocument(document, filepath.Join(dir, "workflow.md"))
	require.NoError(t, err)
	assert.NotEmpty(t, data.Document.ImportedFiles)
	content, err := compiler.CompileToYAML(data, filepath.Join(dir, "workflow.md"))
	require.NoError(t, err)
	assert.Contains(t, content, "{{#runtime-import")
	assert.Contains(t, content, "shared.md")
}

func parseSourceForCompile(t *testing.T, mode, source, path string) (*Compiler, *WorkflowData) {
	t.Helper()
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	compiler.dryRun = mode == "dry-run"
	var data *WorkflowData
	var err error
	if mode == "file" || mode == "disk fallback" {
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		data, err = compiler.ParseWorkflowFile(path)
	} else {
		data, err = compiler.ParseWorkflowString(source, path)
	}
	require.NoError(t, err)
	return compiler, data
}

func TestSourceDocumentHashes(t *testing.T) {
	source := adaptiveRoutingSource(" workflow_dispatch", "inlined-imports: true\nmodel-routing:\n  adaptive: true\n")
	want := compileAdaptiveRouting(t, source, "", nil)
	require.NoError(t, want.err)
	require.NotNil(t, want.hashes)
	require.NotEmpty(t, want.hashes.routingFrontmatter)

	for _, mode := range []string{"file", "string", "dry-run", "parsed text", "disk fallback"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "triage.md")
			compiler, data := parseSourceForCompile(t, mode, source, path)
			switch mode {
			case "disk fallback":
				data.Document.Source = nil
				data.Document.RawMarkdown = ""
			case "parsed text":
				data.Document.Source = nil
			default:
				data.Document.FrontmatterYAML = "on: workflow_dispatch"
			}
			defer compiler.finishRun(compiler.engineCatalog)
			_, err := compiler.compileToYAML(data, path)
			require.NoError(t, err)
			hashes := compiler.compileState.hashes
			require.NotNil(t, hashes)
			assert.Equal(t, want.hashes.frontmatter, hashes.frontmatter)
			assert.Equal(t, want.hashes.body, hashes.body)
			if mode == "dry-run" {
				assert.Empty(t, hashes.routingFrontmatter)
			} else {
				assert.Equal(t, want.hashes.routingFrontmatter, hashes.routingFrontmatter)
			}
		})
	}
}

func TestSourceDocumentDiagnostics(t *testing.T) {
	for _, tc := range []struct{ field, diagnostic string }{
		{"env:\n  ALL_SECRETS: '${{ format(''{0}'', toJSON(secrets)) }}'\n", "strict mode: secrets serialization"},
		{"steps:\n  - run: eval \"${{ env.VALUE }}\"\n", "CTR-006"},
	} {
		t.Run(tc.diagnostic, func(t *testing.T) {
			source := "---\non: workflow_dispatch\nengine: copilot\n" + tc.field + "---\nTest.\n"
			path := filepath.Join(t.TempDir(), "workflow.md")
			var want string
			for _, mode := range []string{"file", "string", "dry-run", "resolved YAML preferred", "authored YAML only"} {
				compiler, data := parseSourceForCompile(t, mode, source, path)
				switch mode {
				case "resolved YAML preferred":
					data.Document.Source = nil
					data.Document.ResolvedFrontmatterYAML = data.Document.FrontmatterYAML
					data.Document.FrontmatterYAML = "on: workflow_dispatch"
				case "authored YAML only":
					data.Document.Source = nil
					data.Document.ResolvedFrontmatterYAML = ""
				}
				// Isolate the authored scan from the resolved step scan.
				data.Steps = ""
				_, err := compiler.CompileToYAML(data, path)
				require.ErrorContains(t, err, tc.diagnostic, mode)
				if mode == "file" {
					want = err.Error()
				} else {
					assert.Equal(t, want, err.Error(), mode)
				}
			}
		})
	}
}
