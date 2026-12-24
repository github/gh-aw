//go:build !integration

package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCustomJobDetectionStatusOnlyPreAgentOutputs(t *testing.T) {
	source, err := os.ReadFile("testdata/status_only_pre_agent.md")
	require.NoError(t, err)
	document, err := aw.Parse(string(source))
	require.NoError(t, err)
	compiler := NewCompiler(WithNoEmit(true))
	data, err := compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
	require.NoError(t, err)
	content, err := compiler.CompileToYAML(data, "test.md")
	require.NoError(t, err)
	workflow, err := actions.Parse([]byte(content))
	require.NoError(t, err)
	emitted := lockJobs(t, content)
	agent, exists := emitted["agent"]
	require.True(t, exists)
	assert.Contains(t, parseNeedsField(agent["needs"]), "eligibility")
	reporter, exists := emitted["flag_failed_review"]
	require.True(t, exists)
	assert.Contains(t, parseNeedsField(reporter["needs"]), "detection")
	assert.Equal(t, "always()", reporter["if"])
	assert.Contains(t, content, "needs.eligibility.outputs.head_sha")
	assert.NotContains(t, content, "detection-gate:")

	runner, err := workflowlint.Default().Select("custom-job-detection")
	require.NoError(t, err)
	for _, input := range []workflowlint.Input{{Document: document}, {Workflow: workflow, Document: document}} {
		diagnostics, err := runner.Run(context.Background(), input)
		require.NoError(t, err)
		assert.Empty(t, diagnostics)
	}
}

func TestCustomJobDetectionStatusOnlyPreAgentOutputAccess(t *testing.T) {
	source, err := os.ReadFile("testdata/status_only_pre_agent.md")
	require.NoError(t, err)
	for _, tt := range []struct {
		name, source, want string
	}{
		{
			name:   "producer must be a direct dependency",
			source: strings.Replace(string(source), "needs: [eligibility, agent, detection, safe_outputs]", "needs: [agent, detection, safe_outputs]", 1),
			want:   "listed in needs",
		},
		{
			name: "pre-agent output cannot be interpolated into run",
			source: strings.Replace(string(source),
				`run: printf '%s %s %s\n' "$PR_NUMBER" "$HEAD_SHA" "$FAILED"`,
				`run: printf '%s %s %s\n' "$PR_NUMBER" "$HEAD_SHA" "$FAILED"; echo '${{ needs.eligibility.outputs.head_sha }}'`, 1),
			want: "through env",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			document, err := aw.Parse(tt.source)
			require.NoError(t, err)
			compiler := NewCompiler(WithNoEmit(true))
			data, err := compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
			require.NoError(t, err)
			_, err = compiler.CompileToYAML(data, "test.md")
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestCustomJobDetectionStatusOnlyPreAgentTaint(t *testing.T) {
	source, err := os.ReadFile("testdata/status_only_pre_agent.md")
	require.NoError(t, err)
	for _, tt := range []struct {
		name, jobs string
		allowed    bool
	}{
		{"transitive pre-agent", "  metadata:\n    runs-on: ubuntu-latest\n    steps: [{run: echo metadata}]\n  eligibility:\n    needs: metadata\n", true},
		{"before activation", "  eligibility:\n    needs: pre_activation\n", true},
		{"direct agent", "  eligibility:\n    needs: agent\n", false},
		{"direct detection", "  eligibility:\n    needs: detection\n", false},
		{"transitive agent", "  relay:\n    runs-on: ubuntu-latest\n    needs: agent\n    steps: [{run: echo relay}]\n  eligibility:\n    needs: relay\n", false},
		{"transitive detection", "  relay:\n    runs-on: ubuntu-latest\n    needs: detection\n    steps: [{run: echo relay}]\n  eligibility:\n    needs: relay\n", false},
		{"mixed pre-agent and downstream", "  metadata:\n    runs-on: ubuntu-latest\n    steps: [{run: echo metadata}]\n  relay:\n    runs-on: ubuntu-latest\n    needs: safe_outputs\n    steps: [{run: echo relay}]\n  eligibility:\n    needs: [metadata, relay]\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			text := strings.Replace(string(source), "  eligibility:\n", tt.jobs, 1)
			document, err := aw.Parse(text)
			require.NoError(t, err)
			compiler := NewCompiler(WithNoEmit(true))
			data, err := compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
			require.NoError(t, err)
			_, err = compiler.CompileToYAML(data, "test.md")
			if tt.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "needs.eligibility.outputs")
			}
			runner, err := workflowlint.Default().Select("custom-job-detection")
			require.NoError(t, err)
			diagnostics, err := runner.Run(context.Background(), workflowlint.Input{Document: document})
			require.NoError(t, err)
			if tt.allowed {
				assert.Empty(t, diagnostics)
			} else {
				assert.Contains(t, fmt.Sprint(diagnostics), "needs.eligibility.outputs")
			}
		})
	}
}

func TestCustomJobDetectionStatusOnlyGeneratedPreAgentOutput(t *testing.T) {
	compiler := newJobBuilderCompiler()

	for _, job := range []*Job{
		{Name: "generated_metadata"},
		{Name: "agent", Needs: []string{"generated_metadata"}},
		{Name: "detection", Needs: []string{"agent"}},
		{Name: "status", Needs: []string{"generated_metadata", "agent", "detection"}, If: "always()"},
	} {
		require.NoError(t, compiler.jobManager.AddJob(job))
	}
	data := &WorkflowData{Jobs: map[string]any{
		"status": map[string]any{
			"detection-gate": "status-only",
			"env":            map[string]any{"METADATA": "${{ needs.generated_metadata.outputs.value }}"},
		},
	}}
	require.ErrorContains(t, compiler.jobManager.guardCustomJobDetection(data.Jobs), "needs.generated_metadata.outputs")
}

func TestCustomJobDetectionCompilation(t *testing.T) {
	for _, tt := range []struct {
		name, fields, condition string
		disabled                bool
		statusOnly              bool
	}{
		{"direct", "needs: agent", "", false, false},
		{"detection only", "needs: detection", "", false, false},
		{"always", "needs: agent\n    if: always()", "always()", false, false},
		{"or bypass", "needs: [agent, detection]\n    if: always() || needs.agent.result == 'failure'", "always() || needs.agent.result == 'failure'", false, false},
		{"false condition", "needs: agent\n    if: 'false'", "false", false, false},
		{"disabled detection", "needs: agent\n    if: always()", "always()", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			detection := ""
			if tt.disabled {
				detection = "  threat-detection: false\n"
			}
			document, err := aw.Parse("---\non: workflow_dispatch\nengine: copilot\npermissions: {contents: read}\nsafe-outputs:\n  create-issue:\n" + detection +
				"jobs:\n  report:\n    uses: ./.github/workflows/report.yml\n    " + tt.fields + "\n---\nPublic prompt.\n")
			require.NoError(t, err)
			compiler := NewCompiler(WithNoEmit(true))
			data, err := compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
			require.NoError(t, err)
			content, err := compiler.CompileToYAML(data, "test.md")
			require.NoError(t, err)
			workflow, err := actions.Parse([]byte(content))
			require.NoError(t, err)
			emitted := lockJobs(t, content)
			job, exists := emitted["report"]
			require.True(t, exists)
			if tt.disabled {
				assert.NotContains(t, parseNeedsField(job["needs"]), "detection")
				assert.NotContains(t, job["if"], "needs.detection")
			} else if tt.statusOnly {
				assert.Contains(t, parseNeedsField(job["needs"]), "detection")
				assert.Equal(t, "always()", job["if"])
			} else {
				assert.Contains(t, parseNeedsField(job["needs"]), "detection")
				assert.Contains(t, job["if"], "needs.detection.result == 'success'")
				assert.Contains(t, job["if"], "needs.detection.outputs.detection_success == 'true'")
				if tt.condition != "" {
					assert.Contains(t, job["if"], "("+tt.condition+")")
				}
				agent, _ := emitted["agent"]
				assert.NotContains(t, parseNeedsField(agent["needs"]), "report")
			}
			runner, err := workflowlint.Default().Select("custom-job-detection")
			require.NoError(t, err)
			diagnostics, err := runner.Run(context.Background(), workflowlint.Input{Workflow: workflow, Document: document})
			require.NoError(t, err)
			assert.Empty(t, diagnostics)
		})
	}
}

func TestCustomJobDetectionGuard(t *testing.T) {
	for _, condition := range []string{"", "always()"} {
		job := &Job{Name: "report", Needs: []string{"agent"}, If: condition}
		require.NoError(t, addCustomJobDetectionGuard(job, false))
		node, err := conditions.ParseExpression(conditions.StripExpressionWrapper(job.If))
		require.NoError(t, err)
		for _, result := range []string{"success", "failure", "cancelled", "skipped", ""} {
			for _, detected := range []string{"true", "false", ""} {
				values := map[string]string{
					"needs.detection.result":                    result,
					"needs.detection.outputs.detection_success": detected,
				}
				assert.Equal(t, result == "success" && detected == "true", evaluateDetectionRedactionGate(t, node, values),
					"result=%s detection_success=%s", result, detected)
			}
		}
	}
	for _, condition := range []string{"${{ always() }} trailing", "always() &&", "${{ false }}${{ true }}"} {
		job := &Job{Name: "report", Needs: []string{"agent"}, If: condition}
		require.ErrorContains(t, addCustomJobDetectionGuard(job, false), "jobs.report.if")
	}
	job := &Job{Name: "status", Needs: []string{"agent"}, If: "always()"}
	require.NoError(t, addCustomJobDetectionGuard(job, true))
	assert.Equal(t, []string{"agent", "detection"}, job.Needs)
	assert.Equal(t, "always()", job.If)
}

func TestCustomJobDetectionStatusOnlyContract(t *testing.T) {
	for _, tt := range []struct {
		name, fields, wantErr string
	}{
		{
			name:    "agent output",
			fields:  "needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: echo '${{ needs.agent.outputs.result }}'",
			wantErr: "needs.agent.outputs",
		},
		{
			name:    "detection output",
			fields:  "needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: echo '${{ needs.detection.outputs.detection_success }}'",
			wantErr: "needs.detection.outputs",
		},
		{
			name:    "custom output",
			fields:  "needs: [agent, detection, producer]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: echo '${{ needs.producer.outputs.result }}'",
			wantErr: "needs.producer.outputs",
		},
		{
			name:    "non-detection-gated compiler output",
			fields:  "needs: [agent, detection, activation]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: echo '${{ needs.activation.outputs.result }}'",
			wantErr: "needs.activation.outputs",
		},
		{
			name:    "artifact download",
			fields:  "needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - uses: actions/download-artifact@v4",
			wantErr: "actions/download-artifact",
		},
		{
			name:    "agent output environment",
			fields:  "needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    env:\n      GH_AW_AGENT_OUTPUT: /tmp/gh-aw/agent_output.json\n    steps:\n      - run: echo status",
			wantErr: "GH_AW_AGENT_OUTPUT",
		},
		{
			name:    "safe output file",
			fields:  "needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: cat /tmp/gh-aw/safeoutputs/outputs.jsonl",
			wantErr: "safe-output files",
		},
		{
			name:    "agent output file",
			fields:  "needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: cat '${{ runner.temp }}/gh-aw/safe-jobs/agent_output.json'",
			wantErr: "agent/safe-output files",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			document, err := aw.Parse("---\non: workflow_dispatch\nengine: copilot\npermissions: {contents: read}\nsafe-outputs:\n  create-issue:\njobs:\n  producer:\n    needs: agent\n    runs-on: ubuntu-latest\n    steps: [{run: echo producer}]\n  status:\n    runs-on: ubuntu-latest\n    " + tt.fields + "\n---\nPublic prompt.\n")
			require.NoError(t, err)
			compiler := NewCompiler(WithNoEmit(true))
			data, err := compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
			require.NoError(t, err)
			_, err = compiler.CompileToYAML(data, "test.md")
			require.ErrorContains(t, err, "jobs.status")
			require.ErrorContains(t, err, tt.wantErr)
		})
	}

	document, err := aw.Parse("---\non: workflow_dispatch\nengine: copilot\npermissions: {contents: read}\nsafe-outputs:\n  create-issue:\njobs:\n  status:\n    runs-on: ubuntu-latest\n    needs: [agent, safe_outputs]\n    detection-gate: status-only\n    if: always()\n    steps:\n      - run: echo '${{ needs.agent.result }} ${{ needs.detection.result }} ${{ needs.safe_outputs.outputs.created_issue_number }}'\n---\nPublic prompt.\n")
	require.NoError(t, err)
	compiler := NewCompiler(WithNoEmit(true))
	data, err := compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
	require.NoError(t, err)
	content, err := compiler.CompileToYAML(data, "test.md")
	require.NoError(t, err)
	require.Contains(t, content, "if: always()")
	require.NotContains(t, content, "if: needs.detection.result == 'success'")
	require.NotContains(t, content, "detection-gate:")

	document, err = aw.Parse("---\non: workflow_dispatch\nengine: copilot\npermissions: {contents: read}\nsafe-outputs:\n  create-issue:\njobs:\n  status:\n    needs: [agent, detection]\n    detection-gate: status-only\n    if: always()\n    uses: ./.github/workflows/status.yml\n---\nPublic prompt.\n")
	require.NoError(t, err)
	compiler = NewCompiler(WithNoEmit(true))
	data, err = compiler.ParseWorkflowDocument(document, filepath.Join(t.TempDir(), "test.md"))
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(data, "test.md")
	require.ErrorContains(t, err, "jobs.status.uses")
	require.ErrorContains(t, err, "opaque reusable workflow")
}

func TestCustomJobDetectionStatusOnlyMustBeLeaf(t *testing.T) {
	compiler := newJobBuilderCompiler()

	for _, job := range []*Job{
		{Name: "agent"},
		{Name: "detection", Needs: []string{"agent"}},
		{Name: "status", Needs: []string{"agent", "detection"}, If: "always()"},
		{Name: "notify", Needs: []string{"status", "detection"}, If: "always()"},
	} {
		require.NoError(t, compiler.jobManager.AddJob(job))
	}
	data := &WorkflowData{Jobs: map[string]any{
		"status": map[string]any{"detection-gate": "status-only", "needs": []any{"agent", "detection"}},
		"notify": map[string]any{"needs": []any{"status", "detection"}},
	}}
	require.ErrorContains(t, compiler.jobManager.guardCustomJobDetection(data.Jobs), "jobs.status.detection-gate")
}

func TestCustomJobDetectionTransitiveAndPreDetection(t *testing.T) {
	for _, intermediate := range []bool{false, true} {
		compiler := newJobBuilderCompiler()

		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "agent"}))
		detectionNeeds := []string{"agent"}
		if intermediate {
			detectionNeeds = append(detectionNeeds, "scan")
		}
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "detection", Needs: detectionNeeds}))
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "scan", Needs: []string{"agent"}, If: "always()"}))
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "report", Needs: []string{"scan"}, If: "always()"}))
		data := &WorkflowData{Jobs: map[string]any{"scan": map[string]any{"needs": "agent"}, "report": map[string]any{"needs": "scan"}}}
		err := compiler.jobManager.guardCustomJobDetection(data.Jobs)
		if intermediate {
			require.ErrorContains(t, err, "not between them")
			continue
		}
		require.NoError(t, err)
		for _, id := range []string{"scan", "report"} {
			job, _ := compiler.jobManager.GetJob(id)
			assert.Contains(t, job.Needs, "detection")
			assert.Contains(t, job.If, "needs.detection.outputs.detection_success == 'true'")
		}
		dependencies, _ := buildMainJobDependencies(data, true)
		assert.NotContains(t, dependencies, "scan")
		assert.NotContains(t, dependencies, "report")
	}
}

func TestCustomJobDetectionOrdering(t *testing.T) {
	for _, beforeAgent := range []bool{false, true} {
		compiler := newJobBuilderCompiler()

		agent := &Job{Name: "agent"}
		if beforeAgent {
			agent.Needs = []string{"prepare"}
		}
		require.NoError(t, compiler.jobManager.AddJob(agent))
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "detection", Needs: []string{"agent"}}))
		prepare := &Job{Name: "prepare", If: "always()"}
		require.NoError(t, compiler.jobManager.AddJob(prepare))
		err := compiler.jobManager.guardCustomJobDetection(&WorkflowData{Jobs: map[string]any{"prepare": map[string]any{}}})
		if beforeAgent {
			require.NoError(t, err)
			assert.Empty(t, prepare.Needs)
			assert.Equal(t, "always()", prepare.If)
		} else {
			require.ErrorContains(t, err, "custom jobs must run before agent or after detection")
		}
	}
}
