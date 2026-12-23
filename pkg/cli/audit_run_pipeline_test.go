//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func installAuditEvidenceFakeGH(t *testing.T, runID int64, owner, repo string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh is not supported on Windows")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
case "$*" in
  *actions/runs/%d/attempts/1/jobs*) echo '{"total_count":0,"jobs":[]}' ;;
  *"--method GET"*actions/runs/%d*) echo '{"id":%d,"run_attempt":1,"workflow_id":7,"path":".github/workflows/test.lock.yml","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","repository":{"full_name":"%s/%s"}}' ;;
  *actions/runs/%d*) echo '{"databaseId":%d,"attempt":1,"status":"completed","conclusion":"success"}' ;;
  *) exit 1 ;;
esac
`, calls, runID, runID, runID, owner, repo, runID, runID)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func TestNewAuditRunConfig(t *testing.T) {
	t.Parallel()
	t.Run("populates config from options", func(t *testing.T) {
		t.Parallel()
		cfg, err := newAuditRunConfig(42, AuditOptions{
			Owner:      "octo",
			Repo:       "repo",
			Hostname:   "github.example.com",
			OutputDir:  "logs",
			Verbose:    true,
			Parse:      true,
			JSONOutput: true,
			Attempt:    4,
			JobID:      7,
			StepNumber: 3,
			EvalsOnly:  true,
			Group:      true,
			NoBaseline: true,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(42), cfg.runID)
		assert.Equal(t, "octo", cfg.owner)
		assert.Equal(t, "repo", cfg.repo)
		assert.Equal(t, "github.example.com", cfg.hostname)
		assert.True(t, filepath.IsAbs(cfg.outputDir))
		assert.True(t, strings.HasSuffix(cfg.outputDir, filepath.Join("logs", "run-42")))
		assert.True(t, cfg.verbose)
		assert.True(t, cfg.parse)
		assert.True(t, cfg.jsonOutput)
		assert.Equal(t, 4, cfg.attempt)
		assert.Equal(t, int64(7), cfg.jobID)
		assert.Equal(t, 3, cfg.stepNumber)
		assert.True(t, cfg.evalsOnly)
		assert.True(t, cfg.group)
		assert.True(t, cfg.noBaseline)
		assert.True(t, cfg.evalsArtifactRequested)
	})

	t.Run("rejects invalid artifact sets", func(t *testing.T) {
		t.Parallel()
		_, err := newAuditRunConfig(1, AuditOptions{ArtifactSets: []string{"not-an-artifact-set"}})
		require.Error(t, err)
	})

	t.Run("dependency evidence scope", func(t *testing.T) {
		t.Parallel()
		cfg, err := newAuditRunConfig(1, AuditOptions{JobID: 2, StepNumber: 3})
		require.NoError(t, err)
		assert.Equal(t, int64(2), cfg.jobID)
		assert.Equal(t, 3, cfg.stepNumber)
		cfg, err = newAuditRunConfig(1, AuditOptions{Attempt: 3})
		require.NoError(t, err)
		assert.Equal(t, 3, cfg.attempt)
		_, err = newAuditRunConfig(1, AuditOptions{Group: true})
		require.NoError(t, err)
	})
}

func TestResolveAuditOutputDir(t *testing.T) {
	t.Parallel()
	dir := resolveAuditOutputDir("logs", 99)
	assert.True(t, filepath.IsAbs(dir))
	assert.Equal(t, "run-99", filepath.Base(dir))
}

func TestEnsureAuditNotCancelled(t *testing.T) {
	t.Parallel()
	require.NoError(t, ensureAuditNotCancelled(context.Background()))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ensureAuditNotCancelled(ctx)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestAuditRunConfigJobOptions(t *testing.T) {
	t.Parallel()
	cfg := auditRunConfig{
		runID:      5,
		jobID:      6,
		stepNumber: 7,
		owner:      "octo",
		repo:       "repo",
		hostname:   "github.com",
		outputDir:  "/tmp/run-5",
		verbose:    true,
		jsonOutput: true,
	}
	opts := cfg.jobOptions()
	assert.Equal(t, int64(5), opts.runID)
	assert.Equal(t, int64(6), opts.jobID)
	assert.Equal(t, 7, opts.stepNumber)
	assert.Equal(t, "octo", opts.owner)
	assert.Equal(t, "repo", opts.repo)
	assert.Equal(t, "github.com", opts.hostname)
	assert.Equal(t, "/tmp/run-5", opts.outputDir)
	assert.True(t, opts.verbose)
	assert.True(t, opts.jsonOutput)
}

func TestAuditRunConfigAuditOptions(t *testing.T) {
	t.Parallel()
	cfg := auditRunConfig{
		owner:      "octo",
		repo:       "repo",
		hostname:   "github.com",
		outputDir:  "/tmp/run-5",
		verbose:    true,
		parse:      true,
		jsonOutput: true,
		attempt:    4,
		evalsOnly:  true,
	}
	opts := cfg.auditOptions()
	assert.Equal(t, "octo", opts.Owner)
	assert.Equal(t, "repo", opts.Repo)
	assert.Equal(t, "github.com", opts.Hostname)
	assert.Equal(t, "/tmp/run-5", opts.OutputDir)
	assert.True(t, opts.Verbose)
	assert.True(t, opts.Parse)
	assert.True(t, opts.JSONOutput)
	assert.Equal(t, 4, opts.Attempt)
	assert.True(t, opts.EvalsOnly)
}

func TestAuditJobWithDependencyEvidenceCollectsAfterLegacyLogFailure(t *testing.T) {
	jobErr := errors.New("legacy job logs unavailable")
	evidenceErr := errors.New("evidence collection incomplete")
	cfg := auditRunConfig{
		runID: 42, jobID: 11, attempt: 3,
		owner: "octo", repo: "repo", hostname: "github.example.com",
	}
	jobCalled, evidenceCalled := false, false
	observations, err := auditJobWithDependencyEvidence(
		context.Background(),
		cfg,
		func(_ context.Context, options auditJobRunOptions) error {
			jobCalled = true
			assert.Equal(t, int64(11), options.jobID)
			return jobErr
		},
		func(_ context.Context, evidenceCfg AuditDependencyEvidenceConfig) ([]AuditDependencyObservation, error) {
			evidenceCalled = true
			assert.Equal(t, 3, evidenceCfg.Attempt)
			assert.Equal(t, int64(11), evidenceCfg.JobID)
			return []AuditDependencyObservation{{RunID: 42, Attempt: 3, JobID: 11}}, evidenceErr
		},
	)
	require.True(t, jobCalled)
	require.True(t, evidenceCalled)
	require.ErrorIs(t, err, jobErr)
	require.ErrorIs(t, err, evidenceErr)
	require.Len(t, observations, 1)
}

func TestAuditJobWithDependencyEvidenceNormalizesNilObservations(t *testing.T) {
	cfg := auditRunConfig{runID: 42, jobID: 11}
	observations, err := auditJobWithDependencyEvidence(
		context.Background(),
		cfg,
		func(context.Context, auditJobRunOptions) error { return nil },
		func(context.Context, AuditDependencyEvidenceConfig) ([]AuditDependencyObservation, error) {
			return nil, errors.New("no evidence available")
		},
	)
	require.Error(t, err)
	require.NotNil(t, observations)
	assert.Empty(t, observations)
}

func TestPrepareDependencyEvidenceRunAttemptScopesCurrentRunAndRejectsHistorical(t *testing.T) {
	baseDir := filepath.Join("audit-output", "run-42")
	fetch := func(_ context.Context, runID int64, _, _, _ string, _ bool) (WorkflowRun, error) {
		require.Equal(t, int64(42), runID)
		return WorkflowRun{DatabaseID: runID, Attempt: 3}, nil
	}

	t.Run("accepts explicit current attempt", func(t *testing.T) {
		cfg := auditRunConfig{runID: 42, outputDir: baseDir, attempt: 3}
		require.NoError(t, prepareDependencyEvidenceRunAttemptWithMetadata(context.Background(), &cfg, fetch))
		assert.Equal(t, 3, cfg.attempt)
		assert.Equal(t, filepath.Join(baseDir, "attempt-3"), cfg.outputDir)
	})

	t.Run("rejects historical full-run attempt", func(t *testing.T) {
		cfg := auditRunConfig{runID: 42, outputDir: baseDir, attempt: 2}
		err := prepareDependencyEvidenceRunAttemptWithMetadata(context.Background(), &cfg, fetch)
		require.ErrorContains(t, err, "does not support historical full-run attempt 2")
		assert.Equal(t, baseDir, cfg.outputDir)
	})

	t.Run("grouped audit skips metadata", func(t *testing.T) {
		cfg := auditRunConfig{runID: 42, outputDir: baseDir, group: true}
		require.NoError(t, prepareDependencyEvidenceRunAttemptWithMetadata(context.Background(), &cfg,
			func(context.Context, int64, string, string, string, bool) (WorkflowRun, error) {
				t.Fatal("grouped audit must not fetch dependency evidence metadata")
				return WorkflowRun{}, nil
			}))
		assert.Equal(t, baseDir, cfg.outputDir)
	})
}

func TestCachedDependencyEvidenceAttemptRejectsStaleScopedCacheWithoutRemovingData(t *testing.T) {
	runDir := t.TempDir()
	userFile := filepath.Join(runDir, "keep-me.txt")
	require.NoError(t, os.WriteFile(userFile, []byte("user data"), 0o600))
	summary := &RunSummary{RunAnalysis: RunAnalysis{Run: WorkflowRun{DatabaseID: 42, Attempt: 2}}}
	cfg := auditRunConfig{runID: 42, attempt: 3, outputDir: runDir}
	fetch := func(_ context.Context, _ int64, _, _, _ string, _ bool) (WorkflowRun, error) {
		return WorkflowRun{DatabaseID: 42, Attempt: 3}, nil
	}

	current, err := cachedDependencyEvidenceAttemptIsCurrent(context.Background(), &cfg, summary, fetch)
	require.ErrorContains(t, err, "refusing to reuse this attempt-scoped cache")
	assert.False(t, current)
	assert.Equal(t, runDir, cfg.outputDir)
	assert.FileExists(t, userFile, "stale cache bypass must preserve existing output data")
}

func TestCachedDependencyEvidenceAttemptRejectsAttemptRace(t *testing.T) {
	summary := &RunSummary{RunAnalysis: RunAnalysis{Run: WorkflowRun{Attempt: 3}}}
	cfg := auditRunConfig{runID: 42, attempt: 3}
	fetch := func(_ context.Context, _ int64, _, _, _ string, _ bool) (WorkflowRun, error) {
		return WorkflowRun{Attempt: 4}, nil
	}
	current, err := cachedDependencyEvidenceAttemptIsCurrent(context.Background(), &cfg, summary, fetch)
	require.ErrorContains(t, err, "attempt changed from 3 to 4")
	assert.False(t, current)
	require.ErrorContains(t, compareDependencyEvidenceAttempt(3, 4), "attempt changed from 3 to 4")
	require.NoError(t, compareDependencyEvidenceAttempt(3, 3))
}

func TestVerifyDependencyEvidenceAttemptRejectsChangeAfterDownload(t *testing.T) {
	cfg := auditRunConfig{runID: 42, attempt: 3}
	fetch := func(_ context.Context, _ int64, _, _, _ string, _ bool) (WorkflowRun, error) {
		return WorkflowRun{Attempt: 4}, nil
	}
	err := verifyDependencyEvidenceRunAttemptWithMetadata(context.Background(), cfg, fetch)
	require.ErrorContains(t, err, "attempt changed from 3 to 4")
}

func TestIncompleteJobEvidenceTimeoutWritesSingleJSON(t *testing.T) {
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = original })
	timeoutErr := renderIncompleteAuditIfTimedOut(
		auditRunConfig{runID: 42, jsonOutput: true},
		WorkflowRun{},
		auditAnalysisResults{},
		"job_logs",
		context.DeadlineExceeded,
		nil,
	)
	require.ErrorIs(t, timeoutErr, context.DeadlineExceeded)
	require.NoError(t, writer.Close())
	os.Stdout = original
	output, readErr := io.ReadAll(reader)
	require.NoError(t, readErr)
	require.NoError(t, reader.Close())
	assert.Equal(t, 1, strings.Count(string(output), "\n"))
	assert.Contains(t, string(output), `"dependency_evidence":[]`)
	assert.Contains(t, string(output), `"partial":true`)
	var document any
	require.NoError(t, json.Unmarshal(output, &document))
	schemaBytes, err := GenerateNamedOutputSchema("audit")
	require.NoError(t, err)
	var schema jsonschema.Schema
	require.NoError(t, json.Unmarshal(schemaBytes, &schema))
	resolved, err := schema.Resolve(nil)
	require.NoError(t, err)
	require.NoError(t, resolved.Validate(document), "timeout error output must match a registered audit schema shape")
}

func TestNonDeadlineJobEvidenceFailureWritesIncompleteJSON(t *testing.T) {
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = original })
	sentinel := errors.New("job logs failed")
	outputErr := renderIncompleteAuditJobEvidence(
		auditRunConfig{runID: 42, jsonOutput: true},
		nil,
		sentinel,
	)
	require.ErrorIs(t, outputErr, sentinel)
	require.NoError(t, writer.Close())
	os.Stdout = original
	output, readErr := io.ReadAll(reader)
	require.NoError(t, readErr)
	require.NoError(t, reader.Close())
	assert.Equal(t, 1, strings.Count(string(output), "\n"))
	assert.Contains(t, string(output), `"complete":false`)
	assert.Contains(t, string(output), `"dependency_evidence":[]`)
	var document any
	require.NoError(t, json.Unmarshal(output, &document))
	schemaBytes, err := GenerateNamedOutputSchema("audit")
	require.NoError(t, err)
	var schema jsonschema.Schema
	require.NoError(t, json.Unmarshal(schemaBytes, &schema))
	resolved, err := schema.Resolve(nil)
	require.NoError(t, err)
	require.NoError(t, resolved.Validate(document))
}

func TestCacheRecoveryError(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("boom")
	err := cacheRecoveryError("GitHub API access denied.", 1234, "/tmp/run-1234", sentinel)
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "GitHub API access denied.")
	assert.Contains(t, msg, "1234")
	assert.Contains(t, msg, "/tmp/run-1234")
	assert.Contains(t, msg, "boom")
	require.ErrorIs(t, err, sentinel, "cacheRecoveryError must wrap its cause with %%w so errors.Is can match it")
	require.Error(t, errors.Unwrap(err), "cacheRecoveryError result must be unwrappable")
}

func TestPrepareAuditWorkflowRunSkipsCustomGraderRefreshWithLocalCache(t *testing.T) {
	binDir := t.TempDir()
	calls := filepath.Join(binDir, "calls")
	gh := filepath.Join(binDir, "gh")
	require.NoError(t, os.WriteFile(gh, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$GH_TEST_CALLS\"\necho 'permission denied' >&2\nexit 4\n"), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TEST_CALLS", calls)

	outputDir := t.TempDir()
	manifestDir := filepath.Join(outputDir, "usage", "graders")
	require.NoError(t, os.MkdirAll(manifestDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(manifestDir, "grader_manifest.json"), []byte(`{"customGraders":["custom"]}`), 0o600))

	run, err := prepareAuditWorkflowRun(context.Background(), auditRunConfig{
		runID: 123, outputDir: outputDir, owner: "owner", repo: "repo",
	})
	require.NoError(t, err)
	assert.Equal(t, int64(123), run.DatabaseID)
	requests, err := os.ReadFile(calls)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(requests), "api"))
}

func TestPrepareRunForAnalysis(t *testing.T) {
	cfg := auditRunConfig{runID: 77, outputDir: "/tmp/run-77"}

	// Not parallel: this subtest uses testutil.CaptureStderr, which reassigns
	// the process-wide os.Stderr and would race with other stderr-capturing tests.
	t.Run("synthesizes metadata when using local cache without run metadata", func(t *testing.T) {
		var run WorkflowRun
		output := testutil.CaptureStderr(t, func() {
			run = prepareRunForAnalysis(WorkflowRun{}, cfg, true)
		})
		assert.Equal(t, int64(77), run.DatabaseID)
		assert.Equal(t, "Workflow Run 77", run.WorkflowName)
		assert.Equal(t, "unknown", run.Status)
		assert.Equal(t, "/tmp/run-77", run.LogsPath)
		assert.Contains(t, output, "locally cached artifacts")
	})

	t.Run("computes duration from timestamps", func(t *testing.T) {
		t.Parallel()
		started := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
		run := prepareRunForAnalysis(WorkflowRun{
			DatabaseID: 77,
			StartedAt:  started,
			UpdatedAt:  started.Add(90 * time.Second),
		}, cfg, false)
		assert.Equal(t, 90*time.Second, run.Duration)
		assert.Equal(t, "/tmp/run-77", run.LogsPath)
	})

	t.Run("leaves duration unset when timestamps are missing", func(t *testing.T) {
		t.Parallel()
		run := prepareRunForAnalysis(WorkflowRun{DatabaseID: 77}, cfg, false)
		assert.Zero(t, run.Duration)
	})
}

func TestShouldSkipForEvals(t *testing.T) {
	t.Parallel()
	t.Run("no skip when evals filtering is disabled", func(t *testing.T) {
		t.Parallel()
		cfg := auditRunConfig{runID: 1, outputDir: t.TempDir()}
		assert.False(t, shouldSkipForEvals(context.Background(), cfg, WorkflowRun{}))
	})

	t.Run("skips when no evals results are present", func(t *testing.T) {
		t.Parallel()
		cfg := auditRunConfig{runID: 1, outputDir: t.TempDir(), evalsOnly: true}
		assert.True(t, shouldSkipForEvals(context.Background(), cfg, WorkflowRun{}))
	})

	t.Run("does not skip when evals are present locally", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "evals.jsonl"), []byte("{}"), 0o600))

		cfg := auditRunConfig{runID: 1, outputDir: dir, evalsOnly: true}
		assert.False(t, shouldSkipForEvals(context.Background(), cfg, WorkflowRun{}))
	})
}

func TestAnnounceAuditRun(t *testing.T) {
	t.Run("quiet mode prints nothing", func(t *testing.T) {
		output := testutil.CaptureStderr(t, func() {
			announceAuditRun(auditRunConfig{runID: 1})
		})
		assert.Empty(t, output)
	})

	t.Run("verbose run message", func(t *testing.T) {
		output := testutil.CaptureStderr(t, func() {
			announceAuditRun(auditRunConfig{runID: 1, verbose: true})
		})
		assert.Contains(t, output, "Auditing workflow run 1")
	})

	t.Run("verbose job message", func(t *testing.T) {
		output := testutil.CaptureStderr(t, func() {
			announceAuditRun(auditRunConfig{runID: 1, jobID: 2, verbose: true})
		})
		assert.Contains(t, output, "job 2")
	})

	t.Run("verbose job and step message", func(t *testing.T) {
		output := testutil.CaptureStderr(t, func() {
			announceAuditRun(auditRunConfig{runID: 1, jobID: 2, stepNumber: 3, verbose: true})
		})
		assert.Contains(t, output, "step 3")
	})

	t.Run("verbose artifact filter message", func(t *testing.T) {
		output := testutil.CaptureStderr(t, func() {
			announceAuditRun(auditRunConfig{runID: 1, verbose: true, artifactFilter: []string{"agent"}})
		})
		assert.Contains(t, output, "Artifact filter")
	})
}
