package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

// Labels are authored independently of the classifier and the recovered output.
type dependencyEvaluationCase struct {
	name, log, headline string
	recovered           bool
	tool                workflow.RuntimeDiagnosticTool
	operation           workflow.RuntimeDiagnosticOperation
	category            workflow.RuntimeDiagnosticCategory
	code                workflow.RuntimeDiagnosticNativeCode
}

func dependencyEvaluationCases() []dependencyEvaluationCase {
	return []dependencyEvaluationCase{
		{"npm resolution", "Run npm ci\nnpm error code ERESOLVE\nprivate-log-marker\n", "Install failed", true, "npm", "ci", "dependency-resolution", "ERESOLVE"},
		{"npm timeout", "Run npm ci\nnpm error code ETIMEDOUT\nprivate-log-marker\n", "Install failed", true, "npm", "ci", "timeout", "ETIMEDOUT"},
		{"npm DNS", "Run npm install\nnpm ERR! code EAI_AGAIN\nprivate-log-marker\n", "Install failed", true, "npm", "install", "network", "EAI_AGAIN"},
		{"npm reset", "Run npm ci\nnpm error code ECONNRESET\nprivate-log-marker\n", "Install failed", true, "npm", "ci", "network", "ECONNRESET"},
		{"uv unsatisfiable", "Run uv sync\n  × No solution found when resolving dependencies\nprivate-log-marker\n", "Sync failed", true, "uv", "sync", "unsatisfiable", ""},
		{"uv download timeout", "Run uv sync\nerror: Failed to download package\nCaused by: operation timed out\nprivate-log-marker\n", "Sync failed", true, "uv", "sync", "timeout", ""},
		{"NuGet missing", "Run dotnet restore\nerror NU1101: Unable to find package\nprivate-log-marker\n", "Restore failed", true, "nuget", "restore", "package-unavailable", "NU1101"},
		{"NuGet conflict", "Run dotnet restore\nerror NU1107: Version conflict detected\nprivate-log-marker\n", "Restore failed", true, "nuget", "restore", "dependency-resolution", "NU1107"},
		{"NuGet source", "Run dotnet restore\nerror NU1301: Unable to load the service index\nprivate-log-marker\n", "Restore failed", true, "nuget", "restore", "service-index-unavailable", "NU1301"},
		{"conflicting evidence", "Run npm ci\nnpm error code ERESOLVE\nnpm error code ETIMEDOUT\nprivate-log-marker\n", "Install failed", false, "", "", "", ""},
		{"missing diagnostic", "Run npm ci\nProcess completed with exit code 1\nprivate-log-marker\n", "Install failed", false, "", "", "", ""},
		{"unrelated failure", "Run make test\nassertion failed\nprivate-log-marker\n", "Test failed", false, "", "", "", ""},
	}
}

type dependencyEvaluationCounts struct {
	correct, incorrect, justifiedAbstention, unnecessaryAbstention int
}

func (counts *dependencyEvaluationCounts) add(tc dependencyEvaluationCase, diagnostic *workflow.RuntimeDiagnosticClassifier) {
	switch {
	case diagnostic == nil && !tc.recovered:
		counts.justifiedAbstention++
	case diagnostic == nil:
		counts.unnecessaryAbstention++
	case tc.recovered && diagnostic.Tool == tc.tool && diagnostic.Operation == tc.operation &&
		diagnostic.Category == tc.category && diagnostic.NativeCode == tc.code:
		counts.correct++
	default:
		counts.incorrect++
	}
}

func evaluationDiagnostic(result workflow.RuntimeDiagnosticClassification) *workflow.RuntimeDiagnosticClassifier {
	if result.Status != workflow.RuntimeDiagnosticStatusClassified {
		return nil
	}
	return result.Diagnostic
}

func evaluationRunnerLog(log string) string {
	command, rest, ok := strings.Cut(log, "\n")
	if !ok || !strings.HasPrefix(command, "Run ") {
		return log
	}
	return "##[group]" + command + "\nshell: /usr/bin/bash -e {0}\n##[endgroup]\n" + rest
}

// evaluationReread uses an in-memory API fixture, never the network or GitHub.
func evaluationReread(t *testing.T, log string) AuditDependencyObservation {
	t.Helper()
	log = evaluationRunnerLog(log)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("job/1_install.txt")
	require.NoError(t, err)
	_, err = entry.Write([]byte(log))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	const run = `{"id":42,"run_attempt":2,"workflow_id":7,"path":".github/workflows/ci.yml","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","repository":{"full_name":"octo/repo"}}`
	const jobs = `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"}]}]}`
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		switch {
		case strings.HasSuffix(endpoint, "/actions/jobs/11"):
			return []byte(`{"id":11,"run_id":42,"run_attempt":2}`), nil
		case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
			return []byte(run), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		case strings.HasSuffix(endpoint, "/attempts/2/logs"):
			return buffer.Bytes(), nil
		case strings.HasSuffix(endpoint, "/jobs/11/logs"):
			return []byte(log), nil
		default:
			return nil, fmt.Errorf("unexpected offline request: %s", endpoint)
		}
	}
	cfg := AuditDependencyEvidenceConfig{Hostname: "github.com", Owner: "octo", Repo: "repo", RunID: 42, Attempt: 2, JobID: 11, StepNumber: 1}
	observations, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
	require.NoError(t, err)
	require.Len(t, observations, 1)
	return observations[0]
}

func TestDependencyEvidenceOfflineEvaluation(t *testing.T) {
	counts := map[string]*dependencyEvaluationCounts{
		"uninterrupted": {}, "targeted reread": {}, "serialized": {}, "headlines": {},
	}
	for _, tc := range dependencyEvaluationCases() {
		t.Run(tc.name, func(t *testing.T) {
			direct := evaluationDiagnostic(workflow.ClassifyRuntimeDiagnostic(evaluationRunnerLog(tc.log)))
			observation := evaluationReread(t, tc.log)
			encoded, err := json.Marshal(observation)
			require.NoError(t, err)
			for line := range strings.SplitSeq(strings.TrimSpace(tc.log), "\n") {
				require.NotContains(t, string(encoded), line, "saved observations must not contain log lines")
			}
			var saved AuditDependencyObservation
			require.NoError(t, json.Unmarshal(encoded, &saved))
			require.Equal(t, observation, saved)
			require.Equal(t, direct, observation.Diagnostic)

			counts["uninterrupted"].add(tc, direct)
			counts["targeted reread"].add(tc, observation.Diagnostic)
			counts["serialized"].add(tc, saved.Diagnostic)
			headlineCase := tc
			headlineCase.recovered = false
			counts["headlines"].add(headlineCase, evaluationDiagnostic(workflow.ClassifyRuntimeDiagnostic(tc.headline)))
		})
	}
	for name, got := range counts {
		t.Logf("%s: correct=%d incorrect=%d justified-abstention=%d unnecessary-abstention=%d",
			name, got.correct, got.incorrect, got.justifiedAbstention, got.unnecessaryAbstention)
		require.Zero(t, got.incorrect, name)
		if name == "headlines" {
			require.Equal(t, dependencyEvaluationCounts{justifiedAbstention: 12}, *got)
		} else {
			require.Equal(t, dependencyEvaluationCounts{correct: 9, justifiedAbstention: 3}, *got)
		}
	}
}

// This models a local closure decision, not a production tracker API or a write.
func TestDependencyEvidenceSyntheticClosureInventory(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	observation := evaluationReread(t, dependencyEvaluationCases()[0].log)
	require.NotNil(t, observation.Diagnostic)
	type inventorySnapshot struct {
		name       string
		capturedAt time.Time
		repository string
		workflowID int64
		complete   bool
		findings   []workflow.RuntimeDiagnosticClassifier
	}
	other := *observation.Diagnostic
	other.NativeCode = "ETIMEDOUT"
	other.Category = "network"
	inventories := []inventorySnapshot{
		{"fresh absent", now.Add(-time.Minute), "octo/repo", 7, true, []workflow.RuntimeDiagnosticClassifier{other}},
		{"stale absent", now.Add(-2 * time.Hour), "octo/repo", 7, true, nil},
		{"fresh still present", now.Add(-time.Minute), "octo/repo", 7, true, []workflow.RuntimeDiagnosticClassifier{*observation.Diagnostic}},
		{"incomplete", now.Add(-time.Minute), "octo/repo", 7, false, nil},
		{"different repository", now.Add(-time.Minute), "octo/other", 7, true, nil},
		{"different workflow", now.Add(-time.Minute), "octo/repo", 8, true, nil},
		{"future", now.Add(time.Minute), "octo/repo", 7, true, nil},
	}
	var eligible []string
	for _, inventory := range inventories {
		age := now.Sub(inventory.capturedAt)
		if !inventory.complete || age < 0 || age > time.Hour ||
			inventory.repository != observation.Repository || inventory.workflowID != observation.WorkflowID {
			continue
		}
		present := false
		for _, finding := range inventory.findings {
			present = present || finding == *observation.Diagnostic
		}
		if !present {
			eligible = append(eligible, inventory.name)
		}
	}
	require.Equal(t, []string{"fresh absent"}, eligible)
}
