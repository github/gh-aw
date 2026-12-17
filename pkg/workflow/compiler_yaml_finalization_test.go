//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/stretchr/testify/require"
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
	require.NoError(t, compiler.resetForCompile(data, compiler.inputsFor(path)))
	doc, err := compiler.prepareWorkflowYAML(data, jobInputs{compiler.engineBinding, path})
	require.NoError(t, err)
	require.Equal(t, 1, compiler.compileState.jobBodyRenderCount)
	compiler.finishRun(compiler.engineCatalog)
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
	compiler := NewCompiler()
	compiler.repositoryPins.prefixes = map[string]string{"actions/": "mirror/actions-"}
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
	manifest, err := ExtractGHAWManifestFromLockFile(content)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	require.Contains(t, manifest.Redirect, "secrets.HEADER_ONLY")
	require.Equal(t, parseActionRefs(refs), manifest.Actions)
}

func TestHeaderInventorySurvivesBuildCleanup(t *testing.T) {
	compiler := NewCompiler()
	data := &WorkflowData{}
	data.Document.UnresolvedActions = []actionpins.ResolutionFailure{
		{Repo: "example/source", Ref: "v1", ErrorType: actionpins.ResolutionErrorTypePinNotFound},
	}
	require.NoError(t, compiler.resetForCompile(data, compiler.inputsFor("workflow.md")))
	const selector = "${{ secrets[inputs.name] }}"
	compiler.compileState.dynamicSecretReferences = []string{selector, "${{ secrets[inputs.other] }}"}
	compiler.compileState.features.admission = true
	pins := compiler.compileState.pins
	image := GHAWManifestContainer{Image: "example/tool:v1", Digest: "sha256:" + strings.Repeat("a", 64)}
	image.PinnedImage = image.Image + "@" + image.Digest
	pins.recordDockerImages([]string{image.Image}, []GHAWManifestContainer{image})
	failure := GHAWManifestResolutionFailure{Repo: "example/build", Ref: "v2", ErrorType: "pin_not_found"}
	pins.recordActionResolutionFailure(failure)
	pins.recordActionResolutionFailure(failure)
	doc := yamlFinalization{
		header:    compiler.headerInputs(data),
		data:      data,
		inventory: compiler.compileState.headerInventory(data, GHAWMarkdownMetadata{}),
		content:   "env:\n  FIRST: " + selector + "\n  SECOND: ${{ secrets[vars.name] }}\n",
	}
	compiler.finishRun(compiler.engineCatalog)
	require.NoError(t, doc.collectSecretsAndAssembleTriggers())
	require.NoError(t, doc.prependHeader())
	require.Contains(t, doc.content, "# Container images used:\n#   - "+image.Image)
	manifest, err := ExtractGHAWManifestFromLockFile(doc.content)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	require.True(t, manifest.Admission)
	require.Equal(t, []GHAWManifestContainer{image}, manifest.Containers)
	require.Equal(t, []GHAWManifestResolutionFailure{
		failure, {Repo: "example/source", Ref: "v1", ErrorType: "pin_not_found"},
	}, manifest.ResolutionFailures)
	expected := []string{selector, "${{ secrets[inputs.other] }}", "${{ secrets[vars.name] }}"}
	require.Equal(t, expected, doc.inventory.dynamicSecretReferences)
	require.Equal(t, normalizeDynamicSecretReferences(expected), manifest.DynamicSecretReferences)
}
