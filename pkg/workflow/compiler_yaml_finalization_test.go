//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/actionpins"
)

func TestYAMLFinalizationUsesPreparedInputs(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "trial.md"
	writeWorkflowFile(t, ".", path, `---
on:
  issues:
    types: [opened]
engine: copilot
description: "Inspect github.event.issue.number"
env:
  ISSUE: ${{ github.event.issue.number }}
---
Inspect the issue.
`)
	compiler := newHostContractCompiler(t, "file", path)
	compiler.trialMode = true
	compiler.dryRun = true
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))
	doc, err := run.prepareWorkflowYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path})
	require.NoError(t, err)
	require.Equal(t, 1, run.compileState.jobBodyRenderCount)

	compiler.skipHeader = true
	compiler.trialMode = false
	compiler.dryRun = false

	content, _, _, err := doc.finalize(path)
	require.NoError(t, err)
	require.Contains(t, content, "# Inspect inputs.issue_number")
	require.NotContains(t, content, "github.event.issue.number")
	require.Contains(t, content, "cache-mode: read")
	metadata, _, err := ExtractMetadataFromLockFile(content)
	require.NoError(t, err)
	require.NotNil(t, metadata)
	require.True(t, metadata.DryRun)
}

func TestYAMLFinalizationInventories(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.settings.repositoryPins.prefixes = map[string]string{"actions/": "mirror/actions-"}
	checkout := getActionPin("actions/checkout")
	mapped := strings.Replace(checkout, "actions/", "mirror/actions-", 1)
	doc := yamlFinalization{
		pins:           compiler.finalPinContext(),
		stripTelemetry: true,
		data: &WorkflowData{
			DisplayName: "Reusable",
			Triggers:    TriggerSummary{YAML: "on:\n  workflow_call:"},
			Redirect:    "https://example.org/secrets.HEADER_ONLY",
		},
		content: `env:
  KEEP: ${{ secrets.ENV_ONLY }}
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: ` + checkout + `
        env:
          OTEL_ENDPOINT: ${{ secrets.TRACE_ONLY }}
          KEEP: ${{ secrets.JOB_ONLY }}



`,
	}
	content, secrets, refs, err := doc.finalize("reusable.md")
	require.NoError(t, err)
	require.Equal(t, normalizeBlankLines(content), content)
	require.NotContains(t, content, "TRACE_ONLY")
	require.Equal(t, []string{"ENV_ONLY", "JOB_ONLY"}, secrets)
	for _, secret := range secrets {
		require.Contains(t, content, secret+":\n        required: false")
	}
	require.Equal(t, []string{mapped}, refs)
	require.Contains(t, content, "#   - "+mapped)
	require.Contains(t, content, "uses: "+mapped)
	manifest, err := lockmanifest.Extract(content)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	require.Contains(t, manifest.Redirect, "secrets.HEADER_ONLY")
	require.Equal(t, lockmanifest.ParseActionRefs(refs), manifest.Actions)
}

func TestHeaderInventorySurvivesBuildCleanup(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{}
	data.Document.UnresolvedActions = []actionpins.ResolutionFailure{
		{Repo: "example/source", Ref: "v1", ErrorType: actionpins.ResolutionErrorTypePinNotFound},
	}
	run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, "workflow.md"))
	const selector = "${{ secrets[inputs.name] }}"
	run.compileState.dynamicSecretReferences = []string{selector, "${{ secrets[inputs.other] }}"}
	run.compileState.features.admission = true
	pins := run.compileState.pins
	image := lockmanifest.Container{Image: "example/tool:v1", Digest: "sha256:" + strings.Repeat("a", 64)}
	image.PinnedImage = image.Image + "@" + image.Digest
	pins.recordDockerImages([]string{image.Image}, []lockmanifest.Container{image})
	failure := actionpins.ResolutionFailure{Repo: "example/build", Ref: "v2", ErrorType: actionpins.ResolutionErrorTypePinNotFound}
	pins.recordActionResolutionFailure(pinFailure{ResolutionFailure: failure, generated: true})
	pins.recordActionResolutionFailure(pinFailure{ResolutionFailure: failure})
	doc := yamlFinalization{
		header:    run.settings.headerInputs(run.engines, run.settings.workflowStrict(data.WorkflowPolicy), run.settings.effectiveUseSamples(data)),
		data:      data,
		inventory: run.compileState.headerInventory(data.Document.UnresolvedActions, lockmanifest.MarkdownMetadata{}),
		content:   "env:\n  FIRST: " + selector + "\n  SECOND: ${{ secrets[vars.name] }}\n",
	}

	require.NoError(t, doc.collectSecretsAndAssembleTriggers())
	require.NoError(t, doc.prependHeader())
	require.Contains(t, doc.content, "# Container images used:\n#   - "+image.Image)
	manifest, err := lockmanifest.Extract(doc.content)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	require.True(t, manifest.Admission)
	require.Equal(t, []lockmanifest.Container{image}, manifest.Containers)
	require.Equal(t, []lockmanifest.ResolutionFailure{
		{Repo: "example/build", Ref: "v2", ErrorType: "pin_not_found"},
		{Repo: "example/source", Ref: "v1", ErrorType: "pin_not_found"},
	}, manifest.ResolutionFailures)
	expected := []string{selector, "${{ secrets[inputs.other] }}", "${{ secrets[vars.name] }}"}
	require.Equal(t, expected, doc.inventory.dynamicSecretReferences)
	require.Equal(t, lockmanifest.NormalizeDynamicSecretReferences(expected), manifest.DynamicSecretReferences)
}
