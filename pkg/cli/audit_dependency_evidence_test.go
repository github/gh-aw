package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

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

func dependencyTestConfig() AuditDependencyEvidenceConfig {
	return AuditDependencyEvidenceConfig{Hostname: "github.com", Owner: "octo", Repo: "repo", RunID: 42, Attempt: 2}
}

func dependencyTestRun() string {
	return `{"id":42,"run_attempt":2,"workflow_id":7,"path":".github/workflows/ci.yml","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","repository":{"full_name":"octo/repo"}}`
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
	require.Equal(t, 2, result[0].Attempt)
	require.Equal(t, int64(11), result[0].JobID)
	require.Equal(t, 1, result[0].StepNumber)
	require.NotNil(t, result[0].Diagnostic)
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
	archive := map[string]map[int][]byte{"first": {1: []byte("a"), 2: []byte("b")}}
	content, ok := dependencyEvidenceStepContent(archive, []byte("ab"), steps, 2)
	require.True(t, ok)
	require.Equal(t, "b", content)
	_, ok = dependencyEvidenceStepContent(archive, []byte("other"), steps, 2)
	require.False(t, ok)
	archive["collision"] = map[int][]byte{1: []byte("a"), 2: []byte("b")}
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
	_, err := readDependencyEvidenceArchive(dependencyTestArchive(t, map[string]string{
		"job/1_large.txt": strings.Repeat("x", dependencyEvidenceStepLimit+1),
	}))
	require.Error(t, err)
	_, err = readDependencyEvidenceArchive(dependencyTestArchive(t, map[string]string{
		"job/1_one.txt": "a", "job/1_two.txt": "b",
	}))
	require.Error(t, err)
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
			return nil, fmt.Errorf("unexpected request")
		}
	}
	result, err := collectAuditDependencyEvidence(context.Background(), dependencyTestConfig(), fetch)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, "incomplete", result[0].Status)
	require.Equal(t, "ambiguous_step_metadata", result[0].Reason)
}

func TestDependencyEvidenceRejectsStaleAndChangedAttempt(t *testing.T) {
	t.Run("stale supplied attempt", func(t *testing.T) {
		cfg := dependencyTestConfig()
		cfg.Attempt = 1
		calls := 0
		fetch := func(_ context.Context, endpoint string, _ int) ([]byte, error) {
			calls++
			require.True(t, strings.HasSuffix(endpoint, "/runs/42"))
			return []byte(dependencyTestRun()), nil
		}

		_, err := collectAuditDependencyEvidence(context.Background(), cfg, fetch)
		require.ErrorContains(t, err, "not the current attempt")
		require.Equal(t, 1, calls)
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
