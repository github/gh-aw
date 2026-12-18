package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/stretchr/testify/require"
)

func TestBuildRAIAssessmentReportsConfigurationSignalsAndReviewGaps(t *testing.T) {
	data := &workflow.WorkflowData{
		Intent:  "Review repository changes",
		Network: network.Config{ExplicitlyDefined: true},
		Sandbox: sandbox.Config{Type: sandbox.TypeAWF},
		Triggers: workflow.TriggerSummary{
			RunGating: rungating.Resolved{ManualApproval: "approvals"},
		},
	}

	report := buildRAIAssessment("review.md", "compiled-sha256", data)
	require.Equal(t, "Microsoft Responsible AI Standard v2", report.Standard)
	require.Equal(t, "compiled-sha256", report.CompiledWorkflowSHA256)
	require.Contains(t, report.Disclaimer, "not a Microsoft Standard assessment")
	require.Len(t, report.Findings, 9)

	findings := make(map[string]RAIAssessmentFinding, len(report.Findings))
	for _, finding := range report.Findings {
		findings[finding.ID] = finding
	}
	require.Equal(t, "present", findings["accountability-human-oversight"].Status)
	require.Equal(t, "needs_review", findings["quality-of-service"].Status)
	require.Equal(t, "needs_review", findings["accessibility"].Status)
	require.Contains(t, findings["privacy-protection"].Evidence, "A network policy is declared.")
	require.Contains(t, findings["privacy-protection"].Evidence, "A sandbox configuration is declared.")
	require.Contains(t, findings["accountability-impact-assessment"].Evidence, "A workflow intent is declared.")
}

func TestCompileJSONOutputIncludesOptInRAIAssessment(t *testing.T) {
	for _, noEmit := range []bool{false, true} {
		t.Run(map[bool]string{false: "emits_lock", true: "no_emit"}[noEmit], func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "rai-assessment-*")
			source := filepath.Join(tmpDir, "review.md")
			lockFile := filepath.Join(tmpDir, "review.lock.yml")
			require.NoError(t, os.WriteFile(source, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
---
# Review
Review repository changes.
`), 0644))

			oldStdout := os.Stdout
			readPipe, writePipe, err := os.Pipe()
			require.NoError(t, err)
			defer readPipe.Close()
			defer writePipe.Close()
			os.Stdout = writePipe
			defer func() {
				os.Stdout = oldStdout
			}()
			_, compileErr := CompileWorkflows(context.Background(), CompileConfig{
				MarkdownFiles: []string{source},
				JSONOutput:    true,
				NoEmit:        noEmit,
				RAIAssessment: true,
			})
			require.NoError(t, compileErr)
			require.NoError(t, writePipe.Close())
			os.Stdout = oldStdout
			output, err := io.ReadAll(readPipe)
			require.NoError(t, err)
			require.NoError(t, readPipe.Close())

			var results []ValidationResult
			require.NoError(t, json.Unmarshal(output, &results))
			require.Len(t, results, 1)
			require.NotNil(t, results[0].RAIAssessment)
			require.Regexp(t, `^[0-9a-f]{64}$`, results[0].RAIAssessment.CompiledWorkflowSHA256)
			require.Equal(t, "review.md", results[0].RAIAssessment.Workflow)
			if noEmit {
				require.NoFileExists(t, lockFile)
			} else {
				compiledYAML, err := os.ReadFile(lockFile)
				require.NoError(t, err)
				digest := sha256.Sum256(compiledYAML)
				require.Equal(t, hex.EncodeToString(digest[:]), results[0].RAIAssessment.CompiledWorkflowSHA256)
			}
		})
	}
}

func TestCompileJSONOutputOmitsRAIAssessmentByDefault(t *testing.T) {
	result := ValidationResult{Workflow: "review.md", Valid: true}
	output, err := formatValidationOutput([]ValidationResult{result})
	require.NoError(t, err)
	require.NotContains(t, output, "rai_assessment")
}
