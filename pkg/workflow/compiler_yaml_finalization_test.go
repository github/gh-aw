//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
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
	jobs := NewJobManager()
	require.NoError(t, jobs.AddJob(&Job{Name: "build", RunsOn: "ubuntu-latest", steps: authoredStep(map[string]any{
		"uses": checkout, "env": map[string]any{"OTEL_ENDPOINT": "${{ secrets.TRACE_ONLY }}", "KEEP": "${{ secrets.JOB_ONLY }}"},
	})}))
	var body strings.Builder
	body.WriteString("env:\n  KEEP: ${{ secrets.ENV_ONLY }}\n")
	_, err := jobs.writeChangedJobs(&body, &jobChanges{steps: workflowyaml.StepChanges{Pins: compiler.finalPinContext()}, stripTelemetry: true}, "")
	require.NoError(t, err)
	doc := yamlFinalization{
		data: &WorkflowData{
			DisplayName: "Reusable",
			Triggers:    TriggerSummary{YAML: "on:\n  workflow_call:"},
			Redirect:    "https://example.org/secrets.HEADER_ONLY",
		},
		content: body.String() + "\n\n\n",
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

func TestLateChangesPreserveReusableWorkflowAndVersionNotes(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.settings.repositoryPins.prefixes = map[string]string{"actions/": "mirror/actions-"}
	changes := jobChanges{steps: workflowyaml.StepChanges{Pins: compiler.finalPinContext()}}
	jobs := NewJobManager()
	const sha = "0123456789012345678901234567890123456789"
	const reusable = "actions/shared/.github/workflows/check.yml@" + sha
	require.NoError(t, jobs.AddJob(&Job{Name: "call", Uses: reusable}))
	fields := map[string]any{"uses": "actions/checkout@" + sha + " # v4"}
	require.NoError(t, jobs.AddJob(&Job{Name: "build", RunsOn: "ubuntu-latest", steps: authoredStep(fields)}))
	var body strings.Builder
	_, err := jobs.writeChangedJobs(&body, &changes, "")
	require.NoError(t, err)
	require.Contains(t, body.String(), "uses: "+reusable)
	require.Contains(t, body.String(), "uses: mirror/actions-checkout@"+sha+" # v4")
	require.Contains(t, CollectActionReferences(body.String()), reusable)
	require.Equal(t, "actions/checkout@"+sha+" # v4", fields["uses"])
}

func TestLateChangesParallelChildren(t *testing.T) {
	const ref = "actions/checkout@0123456789012345678901234567890123456789 # v4"
	child := map[string]any{"uses": ref + " " + exactPinMappingMarker}
	fields := map[string]any{"parallel": []any{child, map[string]any{
		"run": "node ${{ runner.temp }}/gh-aw/actions/test.cjs",
		"env": map[string]any{"TRACEPARENT": "${{ secrets.TRACE }}"},
	}}}
	changes := jobChanges{stripTelemetry: true, steps: workflowyaml.StepChanges{Pins: &actionpins.PinContext{PrefixMappings: map[string]string{"actions/": "mirror/"}}}}
	require.NoError(t, changes.applyStep(fields, false))
	children := fields["parallel"].([]any)
	require.Equal(t, ref, children[0].(map[string]any)["uses"])
	require.Equal(t, ref+" "+exactPinMappingMarker, child["uses"])
	require.Equal(t, map[string]any{"run": `node "${RUNNER_TEMP}/gh-aw/actions/test.cjs"`}, children[1])
}

func TestLateChangesFlowAction(t *testing.T) {
	job := &Job{steps: testStepList([]string{"      - {uses: actions/upload-artifact@v4, with: {path: report.txt}}\n"})}
	require.NoError(t, (jobChanges{}).apply(job))
	var body strings.Builder
	require.NoError(t, job.steps.WriteYAML(&body))
	var steps []map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(body.String()), &steps))
	require.Contains(t, steps[0]["with"], "retention-days")
	require.Contains(t, body.String(), "report.txt")
}

func TestLateChangesMaterializeUnchangedAlias(t *testing.T) {
	job := &Job{steps: testStepList([]string{`      - uses: actions/upload-artifact@v4
        with: &shared
          path: file.txt
      - uses: example/read@v1
        with: *shared
`})}
	require.NoError(t, (jobChanges{}).apply(job))
	var body strings.Builder
	require.NoError(t, job.steps.WriteYAML(&body))
	var steps []map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(body.String()), &steps))
	require.Contains(t, steps[0]["with"], "retention-days")
	require.Equal(t, map[string]any{"path": "file.txt"}, steps[1]["with"])
}

func TestLateChangesEmptyEnvAndLegacyNotes(t *testing.T) {
	for _, note := range []string{"#v4", "#\tv4", "# v4"} {
		const ref = "actions/checkout@0123456789012345678901234567890123456789"
		job := &Job{Container: map[string]any{"env": nil}, steps: testStepList([]string{"      - uses: " + ref + " " + note + "\n        env:\n"})}
		changes := jobChanges{stripTelemetry: true, steps: workflowyaml.StepChanges{Pins: &actionpins.PinContext{PrefixMappings: map[string]string{"actions/": "mirror/"}}}}
		require.NoError(t, changes.apply(job))
		var body strings.Builder
		require.NoError(t, job.steps.WriteYAML(&body))
		var steps []map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(body.String()), &steps))
		require.Equal(t, strings.Replace(ref, "actions/", "mirror/", 1), steps[0]["uses"])
		require.Contains(t, body.String(), " # v4")
	}
}

func TestLateChangesLegacyAliasesAndSpacing(t *testing.T) {
	job := &Job{steps: testStepList([]string{`      - name: Report
        # zizmor: ignore[unverified-creator]
        uses: actions/upload-artifact@v4 # v4
        env: &shared
          KEEP: 1e3
          OTEL_SERVICE_NAME: removed
        # Keep this input comment exactly once.
        with:
          path: file.txt

      - run: echo hello
        env: *shared
`})}
	require.NoError(t, (jobChanges{stripTelemetry: true}).apply(job))
	var body strings.Builder
	require.NoError(t, job.steps.WriteYAML(&body))
	require.Contains(t, body.String(), "\n\n      - ")
	require.Contains(t, body.String(), "actions/upload-artifact@v4 # v4")
	require.Contains(t, body.String(), "# zizmor: ignore[unverified-creator]\n        uses:")
	require.Equal(t, 1, strings.Count(body.String(), "# Keep this input comment exactly once."))
	var steps []map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(body.String()), &steps))
	require.Len(t, steps, 2)
	require.Equal(t, map[string]any{"KEEP": "1e3"}, steps[0]["env"])
	require.Equal(t, steps[0]["env"], steps[1]["env"])
	require.Contains(t, steps[0]["with"], "retention-days")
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
