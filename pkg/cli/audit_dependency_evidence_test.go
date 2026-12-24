package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func dependencyTestArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		file, err := writer.Create(name)
		require.NoError(t, err)
		_, err = file.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buffer.Bytes()
}

func dependencyTestArchiveEntries(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		file, err := writer.Create(entry[0])
		require.NoError(t, err)
		_, err = file.Write([]byte(entry[1]))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buffer.Bytes()
}

func dependencyTestConfig() AuditDependencyEvidenceConfig {
	return AuditDependencyEvidenceConfig{Hostname: "github.com", Owner: "octo", Repo: "repo", RunID: 42, Attempt: 2}
}

func dependencyTestRun() string {
	return `{"id":42,"run_attempt":2,"workflow_id":7,"path":".github/workflows/ci.yml@refs/heads/main","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","repository":{"full_name":"octo/repo"}}`
}

func dependencyTestJob(id int64, attempt int) string {
	return `{"id":` + strconv.FormatInt(id, 10) + `,"run_id":42,"run_attempt":` + strconv.Itoa(attempt) + `}`
}

func TestDependencyEvidenceVerifiedSteps(t *testing.T) {
	first := "2026-01-01T00:00:00Z ##[group]Run npm ci\n2026-01-01T00:00:00Z shell: /usr/bin/bash -e {0}\n2026-01-01T00:00:00Z ##[endgroup]\n2026-01-01T00:00:01Z npm error code ERESOLVE\n"
	second := "2026-01-01T00:00:02Z ##[group]Run echo hi\n2026-01-01T00:00:02Z shell: /usr/bin/bash -e {0}\n2026-01-01T00:00:02Z ##[endgroup]\n2026-01-01T00:00:03Z hello\n"
	archive := dependencyTestArchive(t, map[string]string{"job/1_install.txt": first, "job/2_other.txt": second})
	jobs := `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"},{"number":2,"status":"completed","conclusion":"failure"}]}]}`
	var calls []string
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		calls = append(calls, endpoint)
		switch {
		case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
			return []byte(dependencyTestRun()), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		case strings.HasSuffix(endpoint, "/attempts/2/logs"):
			return archive, nil
		case strings.HasSuffix(endpoint, "/jobs/11/logs"):
			return []byte(first + second), nil
		default:
			return nil, errors.New("unexpected request")
		}
	}
	result, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
	require.NoError(t, err)
	require.Len(t, result, 2)
	require.Equal(t, "recovered", result[0].Status)
	require.Equal(t, "incomplete", result[1].Status)
	require.Equal(t, int64(7), result[0].WorkflowID)
	require.Equal(t, ".github/workflows/ci.yml", result[0].WorkflowPath)
	require.Equal(t, "refs/heads/main", result[0].WorkflowRef)
	require.Equal(t, 2, result[0].Attempt)
	require.Equal(t, int64(11), result[0].JobID)
	require.Equal(t, 1, result[0].StepNumber)
	require.NotNil(t, result[0].Diagnostic)
	require.Equal(t, "classified", result[0].Reason)
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "npm error")
	require.Len(t, calls, 5, "job log is fetched only once for all failed steps")
}

func TestDependencyEvidenceIdentityAndAttempts(t *testing.T) {
	tests := []struct {
		name string
		run  string
		jobs string
	}{
		{"wrong attempt", strings.Replace(dependencyTestRun(), `"run_attempt":2`, `"run_attempt":1`, 1), ""},
		{"wrong workflow", strings.Replace(dependencyTestRun(), `"workflow_id":7`, `"workflow_id":0`, 1), ""},
		{"wrong repository", strings.Replace(dependencyTestRun(), `"octo/repo"`, `"other/repo"`, 1), ""},
		{"wrong run", strings.Replace(dependencyTestRun(), `"id":42`, `"id":43`, 1), ""},
		{"wrong job attempt", dependencyTestRun(), `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":1}]}`},
		{"wrong job run", dependencyTestRun(), `{"total_count":1,"jobs":[{"id":11,"run_id":99,"run_attempt":2}]}`},
		{"missing jobs", dependencyTestRun(), `{"total_count":1,"jobs":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
				if strings.HasSuffix(endpoint, "/runs/42") || strings.HasSuffix(endpoint, "/attempts/2") {
					return []byte(tt.run), nil
				}
				if strings.Contains(endpoint, "/jobs?") {
					return []byte(tt.jobs), nil
				}
				t.Fatal("unverified scope must not fetch logs")
				return nil, nil
			}
			_, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
			require.Error(t, err)
		})
	}
}

func TestDependencyEvidenceStepBinding(t *testing.T) {
	steps := []dependencyStep{{Number: 1, Status: "completed", Conclusion: "failure"}, {Number: 2, Status: "completed", Conclusion: "failure"}}
	archive := dependencyEvidenceArchive{Files: map[string]map[int][]byte{"first": {1: []byte("a"), 2: []byte("b")}}}
	content, ok := dependencyEvidenceStepContent(archive, []byte("ab"), steps, 2)
	require.True(t, ok)
	require.Equal(t, "b", content)
	_, ok = dependencyEvidenceStepContent(archive, []byte("other"), steps, 2)
	require.False(t, ok)
	archive.Files["collision"] = map[int][]byte{1: []byte("a"), 2: []byte("b")}
	_, ok = dependencyEvidenceStepContent(archive, []byte("ab"), steps, 2)
	require.False(t, ok, "identical candidate jobs cannot be attributed by name")
}

func TestDependencyEvidencePartialLogFailure(t *testing.T) {
	content := "##[group]Run npm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n"
	archive := dependencyTestArchive(t, map[string]string{"job/1_install.txt": content, "other/1_install.txt": "different\n"})
	jobs := `{"total_count":2,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"}]},{"id":12,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"}]}]}`
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		switch {
		case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
			return []byte(dependencyTestRun()), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		case strings.HasSuffix(endpoint, "/attempts/2/logs"):
			return archive, nil
		case strings.HasSuffix(endpoint, "/jobs/11/logs"):
			return []byte(content), nil
		default:
			return nil, errors.New("private upstream error")
		}
	}
	result, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private upstream")
	require.Len(t, result, 2)
	require.Equal(t, "recovered", result[0].Status)
	require.Equal(t, "incomplete", result[1].Status)
	require.Equal(t, "log_unavailable", result[1].Reason)
}

func TestDependencyEvidenceArchiveBounds(t *testing.T) {
	archive, err := readDependencyEvidenceArchive(dependencyTestArchive(t, map[string]string{
		"large/1_large.txt": strings.Repeat("x", dependencyEvidenceLogLimit+1),
		"good/1_ok.txt":     "ok",
	}))
	require.NoError(t, err)
	require.NotContains(t, archive.Files, "large")
	require.Equal(t, "ok", string(archive.Files["good"][1]))
	steps := []dependencyStep{{Number: 1, Status: "completed", Conclusion: "failure"}}
	content, ok := dependencyEvidenceStepContent(archive, []byte("ok"), steps, 1)
	require.True(t, ok)
	require.Equal(t, "ok", content)
	duplicate, err := readDependencyEvidenceArchive(dependencyTestArchive(t, map[string]string{
		"job/1_one.txt": "a", "job/1_two.txt": "b",
	}))
	require.NoError(t, err, "duplicate members invalidate only their candidate directory")
	_, ok = dependencyEvidenceStepContent(duplicate, []byte("a"), steps, 1)
	require.False(t, ok, "a duplicate candidate cannot be selected")
	ambiguousCollision, err := readDependencyEvidenceArchive(dependencyTestArchive(t, map[string]string{
		"duplicate/1_one.txt": "a",
		"duplicate/1_two.txt": "b",
		"valid/1_one.txt":     "a",
	}))
	require.NoError(t, err)
	_, ok = dependencyEvidenceStepContent(ambiguousCollision, []byte("a"), steps, 1)
	require.False(t, ok, "an ambiguous candidate with matching step numbers blocks attribution")
	aggregateEntries := [][2]string{
		{"one/1_log.txt", strings.Repeat("x", dependencyEvidenceLogLimit)},
		{"two/1_log.txt", strings.Repeat("x", dependencyEvidenceLogLimit)},
		{"three/1_log.txt", strings.Repeat("x", dependencyEvidenceLogLimit)},
		{"four/1_log.txt", strings.Repeat("x", dependencyEvidenceLogLimit)},
		{"overflow/1_log.txt", "x"},
	}
	aggregate, err := readDependencyEvidenceArchive(dependencyTestArchiveEntries(t, aggregateEntries))
	require.NoError(t, err)
	require.Len(t, aggregate.Files, 4)
	require.True(t, aggregate.Ambiguous["overflow"][1])
	require.False(t, validDependencyEvidenceConfig(AuditDependencyEvidenceConfig{Hostname: "github.com", Owner: "../evil", Repo: "repo", RunID: 1}))
	require.False(t, validDependencyEvidenceConfig(AuditDependencyEvidenceConfig{Hostname: "github.com/path", Owner: "octo", Repo: "repo", RunID: 1}))
	require.False(t, validDependencyEvidenceConfig(AuditDependencyEvidenceConfig{Hostname: "github.com", Owner: "octo", Repo: "repo", RunID: 1, StepNumber: 1}))
}

func TestDependencyEvidenceDuplicateStep(t *testing.T) {
	jobs := `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"},{"number":1,"status":"completed","conclusion":"failure"}]}]}`
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		switch {
		case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
			return []byte(dependencyTestRun()), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		case strings.HasSuffix(endpoint, "/attempts/2/logs"):
			return dependencyTestArchive(t, map[string]string{}), nil
		default:
			return nil, errors.New("unexpected request")
		}
	}
	result, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, "incomplete", result[0].Status)
	require.Equal(t, "ambiguous_step_metadata", result[0].Reason)
}

func TestDependencyEvidenceRejectsStaleAndChangedAttempt(t *testing.T) {
	t.Run("historical supplied attempt", func(t *testing.T) {
		cfg := dependencyTestConfig()
		cfg.Attempt = 1
		content := "##[group]Run npm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n"
		archive := dependencyTestArchive(t, map[string]string{"job/1_install.txt": content})
		jobs := `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":1,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"}]}]}`
		var endpoints []string
		fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
			endpoints = append(endpoints, endpoint)
			switch {
			case strings.HasSuffix(endpoint, "/runs/42"):
				return []byte(dependencyTestRun()), nil
			case strings.HasSuffix(endpoint, "/attempts/1"):
				return []byte(strings.Replace(dependencyTestRun(), `"run_attempt":2`, `"run_attempt":1`, 1)), nil
			case strings.Contains(endpoint, "/jobs?"):
				return []byte(jobs), nil
			case strings.HasSuffix(endpoint, "/attempts/1/logs"):
				return archive, nil
			case strings.HasSuffix(endpoint, "/jobs/11/logs"):
				return []byte(content), nil
			default:
				return nil, errors.New("unexpected request")
			}
		}

		result, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
		require.NoError(t, err)
		require.Len(t, result, 1)
		require.Equal(t, 1, result[0].Attempt)
		require.Equal(t, "recovered", result[0].Status)
		require.Contains(t, endpoints, "repos/octo/repo/actions/runs/42/attempts/1/jobs?per_page=100&page=1")
		require.Contains(t, endpoints, "repos/octo/repo/actions/runs/42/attempts/1/logs")
		require.Contains(t, endpoints, "repos/octo/repo/actions/jobs/11/logs")
	})
	t.Run("attempt metadata changed", func(t *testing.T) {
		fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
			if strings.HasSuffix(endpoint, "/runs/42") {
				return []byte(dependencyTestRun()), nil
			}
			require.True(t, strings.HasSuffix(endpoint, "/attempts/2"))
			return []byte(strings.Replace(dependencyTestRun(), "ci.yml", "other.yml", 1)), nil
		}
		_, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
		require.ErrorContains(t, err, "attempt identity mismatch")
	})
}

func TestDependencyEvidenceMultiJobScope(t *testing.T) {
	npm := "##[group]Run npm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n"
	uv := "##[group]Run uv sync\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nerror: No solution found when resolving dependencies\n"
	archive := dependencyTestArchive(t, map[string]string{
		"first/1_install.txt":  npm,
		"second/1_install.txt": uv,
	})
	jobs := `{"total_count":2,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"name":"install","status":"completed","conclusion":"failure"}]},{"id":12,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"name":"install","status":"completed","conclusion":"failure"}]}]}`
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		switch {
		case strings.HasSuffix(endpoint, "/actions/jobs/12"):
			return []byte(dependencyTestJob(12, 2)), nil
		case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
			return []byte(dependencyTestRun()), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		case strings.HasSuffix(endpoint, "/attempts/2/logs"):
			return archive, nil
		case strings.HasSuffix(endpoint, "/jobs/11/logs"):
			return []byte(npm), nil
		case strings.HasSuffix(endpoint, "/jobs/12/logs"):
			return []byte(uv), nil
		default:
			return nil, errors.New("unexpected request")
		}
	}
	cfg := dependencyTestConfig()
	all, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
	require.NoError(t, err)
	require.Len(t, all, 2)
	require.NotNil(t, all[0].Diagnostic)
	require.NotNil(t, all[1].Diagnostic)
	require.Equal(t, "npm", string(all[0].Diagnostic.Tool))
	require.Equal(t, "uv", string(all[1].Diagnostic.Tool))
	cfg.JobID, cfg.StepNumber = 12, 1
	selected, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
	require.NoError(t, err)
	require.Equal(t, all[1:], selected)
}

func TestDependencyEvidenceJobScopeSelectsFirstFailedStep(t *testing.T) {
	first := "##[group]Run npm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n"
	second := "##[group]Run uv sync\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nerror: No solution found when resolving dependencies\n"
	archive := dependencyTestArchive(t, map[string]string{
		"job/1_first.txt":  first,
		"job/2_second.txt": second,
	})
	jobs := `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":1,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"},{"number":2,"status":"completed","conclusion":"failure"}]}]}`
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		switch {
		case strings.HasSuffix(endpoint, "/actions/jobs/11"):
			return []byte(dependencyTestJob(11, 1)), nil
		case strings.HasSuffix(endpoint, "/runs/42"):
			return []byte(dependencyTestRun()), nil
		case strings.HasSuffix(endpoint, "/attempts/1"):
			return []byte(strings.Replace(dependencyTestRun(), `"run_attempt":2`, `"run_attempt":1`, 1)), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		case strings.HasSuffix(endpoint, "/attempts/1/logs"):
			return archive, nil
		case strings.HasSuffix(endpoint, "/jobs/11/logs"):
			return []byte(first + second), nil
		default:
			return nil, errors.New("unexpected request")
		}
	}
	cfg := dependencyTestConfig()
	cfg.Attempt = 0
	cfg.JobID = 11
	result, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, 1, result[0].StepNumber)
	require.Equal(t, 1, result[0].Attempt)
	require.NotNil(t, result[0].Diagnostic)
	require.Equal(t, "npm", string(result[0].Diagnostic.Tool))
}

func TestDependencyEvidencePassingJobReturnsEmptySuccess(t *testing.T) {
	jobs := `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"success"}]}]}`
	fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
		switch {
		case strings.HasSuffix(endpoint, "/actions/jobs/11"):
			return []byte(dependencyTestJob(11, 2)), nil
		case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
			return []byte(dependencyTestRun()), nil
		case strings.Contains(endpoint, "/jobs?"):
			return []byte(jobs), nil
		default:
			return nil, errors.New("unexpected request: " + endpoint)
		}
	}
	cfg := dependencyTestConfig()
	cfg.JobID = 11
	result, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
	require.NoError(t, err)
	require.Empty(t, result)
}

func TestDependencyEvidenceWorkflowPathAndRef(t *testing.T) {
	path, ref, ok := splitDependencyEvidenceWorkflowPath(".github/workflows/ci.yml@v1")
	require.True(t, ok)
	require.Equal(t, ".github/workflows/ci.yml", path)
	require.Equal(t, "v1", ref)
	path, ref, ok = splitDependencyEvidenceWorkflowPath(".github/workflows/unit tests.yml@refs/heads/fix+build")
	require.True(t, ok)
	require.Equal(t, ".github/workflows/unit tests.yml", path)
	require.Equal(t, "refs/heads/fix+build", ref)
	path, ref, ok = splitDependencyEvidenceWorkflowPath(".github/workflows/ci@local.yml")
	require.True(t, ok)
	require.Equal(t, ".github/workflows/ci@local.yml", path)
	require.Empty(t, ref)
	path, ref, ok = splitDependencyEvidenceWorkflowPath(".github/workflows/build.yml@release.yaml")
	require.False(t, ok)
	require.Empty(t, path)
	require.Empty(t, ref)
	path, ref, ok = splitDependencyEvidenceWorkflowPath(".github/workflows/ci.yml@refs/heads/release.yaml")
	require.True(t, ok)
	require.Equal(t, ".github/workflows/ci.yml", path)
	require.Equal(t, "refs/heads/release.yaml", ref)
	for _, path := range []string{
		".github/workflows/ci.yml",
		".github/workflows/question?#.yml",
		".github/workflows/back\\slash.yaml",
		".github/workflows/ci.yml@main",
		".github/workflows/ci.yaml@v1",
		".github/workflows/ci@local.yml",
		".github/workflows/ci.yaml@refs/heads/topic/branch",
		".github/workflows/ci.yml@refs/pull/123/merge",
	} {
		require.True(t, validDependencyEvidenceWorkflowPath(path), path)
	}
	for _, path := range []string{
		".github/workflows/../ci.yml",
		".github/workflows/ci.yml@refs/heads/../main",
		".github/workflows/ci.yml@refs/heads/topic..name",
		".github/workflows/ci.yml@refs/heads/feature?x",
		".github/workflows/ci.yml@refs/heads/main@refs/heads/other.yaml",
		".github/workflows/ci.yml@bad..ref",
		".github/workflows/ci.yml@refs/heads/" + strings.Repeat("a", dependencyEvidenceWorkflowRefLimit),
		"workflows/ci.yml",
	} {
		require.False(t, validDependencyEvidenceWorkflowPath(path), path)
	}
}

func TestDependencyEvidenceLargeSuccessfulStepCanBindFailedStep(t *testing.T) {
	failed := "##[group]Run npm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n"
	successful := strings.Repeat("x", dependencyEvidenceStepLimit+1)
	archive := dependencyTestArchive(t, map[string]string{
		"job/1_failed.txt":     failed,
		"job/2_successful.txt": successful,
	})
	parsed, err := readDependencyEvidenceArchive(archive)
	require.NoError(t, err)
	steps := []dependencyStep{
		{Number: 1, Status: "completed", Conclusion: "failure"},
		{Number: 2, Status: "completed", Conclusion: "success"},
	}
	content, ok := dependencyEvidenceStepContent(parsed, []byte(failed+successful), steps, 1)
	require.True(t, ok)
	require.Equal(t, failed, content)
}

func TestDependencyEvidencePropagatesSanitizedClassification(t *testing.T) {
	tests := []struct {
		name             string
		content          string
		status           string
		reason           string
		unsupportedTool  string
		diagnosticAbsent bool
	}{
		{
			name:             "unsupported tool",
			content:          "##[group]Run npm audit\nshell: /usr/bin/bash -e {0}\n##[endgroup]\n",
			status:           "unsupported",
			reason:           "unsupported_operation",
			unsupportedTool:  "npm",
			diagnosticAbsent: true,
		},
		{
			name:             "conflicting evidence",
			content:          "##[group]Run npm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\nnpm error code ETARGET\n",
			status:           "incomplete",
			reason:           "conflicting_diagnostics",
			diagnosticAbsent: true,
		},
		{
			name:             "ambiguous command",
			content:          "##[group]Run npm ci\nnpm ci\nnpm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n",
			status:           "incomplete",
			reason:           "ambiguous_command",
			diagnosticAbsent: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			archive := dependencyTestArchive(t, map[string]string{"job/1_step.txt": tt.content})
			jobs := `{"total_count":1,"jobs":[{"id":11,"run_id":42,"run_attempt":2,"status":"completed","steps":[{"number":1,"status":"completed","conclusion":"failure"}]}]}`
			fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
				switch {
				case strings.HasSuffix(endpoint, "/runs/42"), strings.HasSuffix(endpoint, "/attempts/2"):
					return []byte(dependencyTestRun()), nil
				case strings.Contains(endpoint, "/jobs?"):
					return []byte(jobs), nil
				case strings.HasSuffix(endpoint, "/attempts/2/logs"):
					return archive, nil
				case strings.HasSuffix(endpoint, "/jobs/11/logs"):
					return []byte(tt.content), nil
				default:
					return nil, errors.New("unexpected request")
				}
			}
			result, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
			require.NoError(t, err)
			require.Len(t, result, 1)
			require.Equal(t, tt.status, result[0].Status)
			require.Equal(t, tt.reason, result[0].Reason)
			require.Equal(t, workflow.RuntimeDiagnosticTool(tt.unsupportedTool), result[0].UnsupportedTool)
			if tt.diagnosticAbsent {
				require.Nil(t, result[0].Diagnostic)
			}
			encoded, err := json.Marshal(result[0])
			require.NoError(t, err)
			require.NotContains(t, string(encoded), tt.content)
		})
	}
}
