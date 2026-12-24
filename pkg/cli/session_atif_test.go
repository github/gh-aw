//go:build !integration

package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/atif"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func assertATIFFile(t *testing.T, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	var trajectory atif.Trajectory
	require.NoError(t, json.Unmarshal(content, &trajectory))
	require.NoError(t, trajectory.Validate())
	require.Equal(t, atif.SchemaVersion, trajectory.SchemaVersion)
	require.True(t, bytes.HasSuffix(content, []byte("\n")))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077)
}

func TestSessionsDownloadATIF(t *testing.T) {
	for _, source := range []string{"123", "https://github.example.com/owner/repo/actions/runs/123"} {
		t.Run(source, func(t *testing.T) {
			installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": sessionTestHeader + sessionTestAgentEvent}})
			output, err := executeSessionTestCommand(t, source, "--repo", "owner/repo", "--atif")
			require.NoError(t, err)
			var trajectory atif.Trajectory
			require.NoError(t, json.Unmarshal([]byte(output), &trajectory))
			require.NoError(t, trajectory.Validate())
			require.Equal(t, "Session download works.\n", trajectory.Steps[0].Message)
			require.NotContains(t, output, `"schema_version": "jsonl"`)
			path := filepath.Join(t.TempDir(), "session.atif")
			output, err = executeSessionTestCommand(t, source, "--repo", "owner/repo", "--atif", "-o", path)
			require.NoError(t, err)
			require.Empty(t, output)
			assertATIFFile(t, path)
		})
	}
}

func TestSessionsDownloadATIFErrorsPreserveDestination(t *testing.T) {
	installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": sessionTestHeader}})
	path := filepath.Join(t.TempDir(), "session.atif")
	require.NoError(t, os.WriteFile(path, []byte("existing"), 0o600))
	output, err := executeSessionTestCommand(t, "123", "--atif", "-o", path)
	require.ErrorContains(t, err, "at least one step")
	require.Empty(t, output)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "existing", string(content))
	_, err = executeSessionTestCommand(t, "123", "--atif", "--format", "markdown")
	require.ErrorContains(t, err, "cannot be combined")
}

func TestExportRunATIFPreservesSession(t *testing.T) {
	t.Parallel()

	for _, relative := range []string{"aw_session.jsonl", "usage/aw_session.jsonl"} {
		t.Run(relative, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			content := sessionTestHeader + sessionTestAgentEvent
			writeSessionTestFile(t, root, relative, content)
			for range 2 {
				require.NoError(t, exportRunATIF(t.Context(), 123, root))
			}
			original, err := os.ReadFile(filepath.Join(root, relative))
			require.NoError(t, err)
			require.Equal(t, content, string(original))
			assertATIFFile(t, filepath.Join(root, strings.TrimSuffix(relative, ".jsonl")+".atif"))
		})
	}
}

func TestExportRunATIFSkipsMissingSession(t *testing.T) {
	content := sessionTestHeader + sessionTestAgentEvent
	calls := installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": content}})
	root := t.TempDir()
	require.NoError(t, exportRunATIF(t.Context(), 123, root))
	require.NoFileExists(t, filepath.Join(root, "usage", "aw_session.jsonl"))
	require.NoFileExists(t, filepath.Join(root, "usage", "aw_session.atif"))
	require.NoFileExists(t, calls)
}

func TestExportRunATIFErrors(t *testing.T) {
	t.Parallel()

	t.Run("bad input", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeSessionTestFile(t, root, "aw_session.jsonl", "not-json\n")
		require.Error(t, exportRunATIF(t.Context(), 123, root))
		require.NoFileExists(t, filepath.Join(root, "aw_session.atif"))
	})
	t.Run("write error", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeSessionTestFile(t, root, "aw_session.jsonl", sessionTestHeader+sessionTestAgentEvent)
		require.NoError(t, os.Mkdir(filepath.Join(root, "aw_session.atif"), 0o700))
		require.ErrorContains(t, exportRunATIF(t.Context(), 123, root), "write ATIF")
		require.FileExists(t, filepath.Join(root, "aw_session.jsonl"))
	})
	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.ErrorIs(t, exportRunATIF(ctx, 123, t.TempDir()), context.Canceled)
	})
}

func TestATIFFlagOnlyForSessionsDownload(t *testing.T) {
	t.Parallel()

	for _, command := range []*cobra.Command{NewLogsCommand(), NewAuditCommand(), NewAuditDiffSubcommand()} {
		require.Nil(t, command.Flags().Lookup("atif"))
		require.ErrorContains(t, command.ParseFlags([]string{"--atif"}), "unknown flag: --atif")
	}
	download, _, err := NewSessionsCommand().Find([]string{"download"})
	require.NoError(t, err)
	require.NotNil(t, download.Flags().Lookup("atif"))
}

func TestExportRunATIFRejectsUnsafeInputFiles(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{"directory", "symlink", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "aw_session.jsonl")
			switch kind {
			case "directory":
				require.NoError(t, os.Mkdir(path, 0o700))
			case "symlink":
				target := filepath.Join(t.TempDir(), "session.jsonl")
				require.NoError(t, os.WriteFile(target, []byte(sessionTestHeader+sessionTestAgentEvent), 0o600))
				require.NoError(t, os.Symlink(target, path))
			case "oversized":
				file, err := os.Create(path)
				require.NoError(t, err)
				require.NoError(t, file.Truncate(atif.MaxSessionBytes+1))
				require.NoError(t, file.Close())
			}
			_, err := readATIFSessionFile(path)
			require.Error(t, err)
		})
	}
}

func TestLogsATIFExportError(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	runDir := filepath.Join(root, "run-123")
	writeSessionTestFile(t, runDir, "usage/aw_session.jsonl", "invalid\n")
	var exportErr error
	collector := newOrderedLogsRunCollector(t.Context(), 0, 1, processWorkflowRunBatchOptions{
		outputDir: root, count: 1, atifError: &exportErr,
	})
	collector.recordResult(0, DownloadResult{CachedRun: &RunData{RunID: 123, LogsPath: runDir}})
	require.ErrorContains(t, exportErr, "ATIF export for run 123")
	require.NoFileExists(t, filepath.Join(runDir, "usage", "aw_session.atif"))
}

func TestLogsATIFCachedRun(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	runDir := filepath.Join(root, "run-123")
	content := sessionTestHeader + sessionTestAgentEvent
	writeSessionTestFile(t, runDir, "usage/aw_session.jsonl", content)
	collector := newOrderedLogsRunCollector(t.Context(), 0, 1, processWorkflowRunBatchOptions{outputDir: root, count: 1})
	collector.recordResult(0, DownloadResult{CachedRun: &RunData{RunID: 123, LogsPath: runDir}})
	require.NoError(t, *collector.opts.atifError)
	assertATIFFile(t, filepath.Join(runDir, "usage", "aw_session.atif"))
	require.Equal(t, 1, collector.acceptedCount)
}

func TestLogsATIFCanonicalCheckpoint(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	runDir := filepath.Join(root, "run-123")
	prefix := sessionTestHeader + sessionTestAgentEvent
	digest := sha256.Sum256([]byte(prefix))
	footer := fmt.Sprintf(
		`{"data":{"algorithm":"sha256","digest":"%x","eventCount":2,"version":1},"provenance":{"component":"collector","index":2,"path":"usage/aw_session.jsonl","phase":"conclusion"},"type":"session.checkpoint"}`+"\n", digest)
	writeSessionTestFile(t, runDir, "usage/aw_session.jsonl", prefix+footer)
	collector := newOrderedLogsRunCollector(t.Context(), 0, 1, processWorkflowRunBatchOptions{outputDir: root, count: 1})
	collector.recordResult(0, DownloadResult{CachedRun: &RunData{RunID: 123, LogsPath: runDir}})
	require.NoError(t, *collector.opts.atifError)
	require.Equal(t, 1, collector.acceptedCount)
	assertATIFFile(t, filepath.Join(runDir, "usage", "aw_session.atif"))
}

func TestLogsATIFFreshRunBeforeCountCancellation(t *testing.T) {
	originalBuild := buildLogsProcessedRun
	t.Cleanup(func() { buildLogsProcessedRun = originalBuild })
	buildLogsProcessedRun = func(_ context.Context, result DownloadResult, _, _ bool) ProcessedRun {
		return ProcessedRun{Run: result.Run}
	}
	root := t.TempDir()
	runDir := filepath.Join(root, "run-123")
	writeSessionTestFile(t, runDir, "usage/aw_session.jsonl", sessionTestHeader+sessionTestAgentEvent)
	storage := newLogsStorageLimit(root, 1, false)
	require.NoError(t, storage.reserve(runDir))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	limit := newLogsCountLimit(1)
	limit.cancel = cancel
	collector := newOrderedLogsRunCollector(ctx, 0, 1, processWorkflowRunBatchOptions{
		outputDir: root, count: 1, countLimit: limit, storageLimit: storage,
	})
	collector.recordResult(0, DownloadResult{
		RunAnalysis: RunAnalysis{Run: WorkflowRun{
			DatabaseID: 123, LogsPath: runDir, WorkflowPath: ".github/workflows/test.lock.yml",
		}},
		LogsPath: runDir, storageReserved: true,
	})
	require.NoError(t, *collector.opts.atifError)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Equal(t, 1, collector.acceptedCount)
	require.Zero(t, storage.active)
	assertATIFFile(t, filepath.Join(runDir, "usage", "aw_session.atif"))
}

func TestLogsATIFCachedRunWithoutSession(t *testing.T) {
	root := t.TempDir()
	calls := installSessionTestGH(t, map[string]map[string]string{})
	collector := newOrderedLogsRunCollector(t.Context(), 0, 1, processWorkflowRunBatchOptions{outputDir: root, count: 1})
	collector.recordResult(0, DownloadResult{CachedRun: &RunData{RunID: 123}})
	require.NoError(t, *collector.opts.atifError)
	require.Equal(t, 1, collector.acceptedCount)
	require.NoFileExists(t, filepath.Join(root, "run-123", "usage", "aw_session.atif"))
	require.NoFileExists(t, calls)
}

func TestLogsATIFNoSessionDoesNotConsumeStorageBudget(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	limit := newLogsStorageLimit(root, 1, false)
	for _, run := range []WorkflowRun{{DatabaseID: 123}, {DatabaseID: 124}} {
		require.NoError(t, exportLogsATIF(t.Context(), run, root, limit, false))
	}
	require.Zero(t, limit.active)
}

func TestLogsATIFStdinCachedRuns(t *testing.T) {
	root := t.TempDir()
	var script strings.Builder
	script.WriteString("#!/bin/sh\ncase \"$*\" in\n")
	for _, id := range []int64{123, 124} {
		fmt.Fprintf(&script, "  *\"/runs/%d --jq\"*) cat <<'EOF'\n", id)
		fmt.Fprintf(&script, `{"databaseId":%d,"htmlUrl":"https://github.com/owner/repo/actions/runs/%d","status":"completed","conclusion":"success","attempt":1,"updatedAt":"2026-01-01T00:01:00Z","repository":"owner/repo","workflowPath":".github/workflows/test.lock.yml"}`+"\nEOF\n    ;;\n", id, id)
		writeSessionTestFile(t, resolveAuditOutputDir(root, id), "usage/aw_session.jsonl", sessionTestHeader+sessionTestAgentEvent)
	}
	script.WriteString("  *) exit 1 ;;\nesac\n")
	binDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "gh"), []byte(script.String()), 0o700))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeATIFCachedRun(t, root, 123)
	runDir := resolveAuditOutputDir(root, 123)
	writeSessionTestFile(t, runDir, runAPIResponseFileName, `{"id":123,"status":"completed","conclusion":"success","path":".github/workflows/test.lock.yml","repository":{"full_name":"owner/repo"}}`)
	require.NoError(t, markArtifactDownloaded(runDir, constants.UsageArtifactName.String()))
	cachePath := filepath.Join(root, "cached.jsonl")
	writeSessionTestFile(t, root, "cached.jsonl", fmt.Sprintf(`{"schema_version":%d,"kind":"run","run":{"run_id":124,"workflow_path":".github/workflows/test.lock.yml","status":"completed","conclusion":"success","run_attempt":"1","updated_at":"2026-01-01T00:01:00Z","repository":"owner/repo"}}`+"\n", cachedLogsJSONLSchemaVersion))
	_, _ = captureOutput(t, func() error {
		err := DownloadWorkflowLogsFromStdin(t.Context(), StdinLogsOptions{
			RunURLs: []string{"123", "124"}, RepoOverride: "owner/repo", OutputDir: root,
			CachedJSONL: cachePath, ArtifactSets: []string{"usage"},
		})
		require.NoError(t, err)
		return err
	})
	for _, id := range []int64{123, 124} {
		assertATIFFile(t, filepath.Join(resolveAuditOutputDir(root, id), "usage", "aw_session.atif"))
	}
}

func writeATIFCachedRun(t *testing.T, root string, runID int64, attemptScoped ...bool) {
	t.Helper()
	runDir := resolveAuditOutputDir(root, runID)
	attempt := 0
	if len(attemptScoped) > 0 && attemptScoped[0] {
		runDir = filepath.Join(runDir, "attempt-1")
		attempt = 1
	}
	summary := RunSummary{
		SchemaVersion: runSummarySchemaVersion, CLIVersion: GetVersion(), RunID: runID,
		RunAnalysis: RunAnalysis{Run: WorkflowRun{
			DatabaseID: runID, Attempt: attempt, Status: "completed", Conclusion: "success",
			WorkflowPath: ".github/workflows/test.lock.yml", LogsPath: runDir,
		}},
	}
	content, err := json.Marshal(summary)
	require.NoError(t, err)
	writeSessionTestFile(t, runDir, runSummaryFileName, string(content))
	writeSessionTestFile(t, runDir, "usage/aw_session.jsonl", sessionTestHeader+sessionTestAgentEvent)
}

func TestAuditATIFCachedRuns(t *testing.T) {
	for _, mode := range []string{"single", "diff", "group"} {
		for _, available := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/session=%t", mode, available), func(t *testing.T) {
				root := t.TempDir()
				writeATIFCachedRun(t, root, 123, mode == "single")
				writeATIFCachedRun(t, root, 124)
				if !available {
					for _, id := range []int64{123, 124} {
						runDir := resolveAuditOutputDir(root, id)
						if mode == "single" && id == 123 {
							runDir = filepath.Join(runDir, "attempt-1")
						}
						require.NoError(t, os.Remove(filepath.Join(runDir, "usage", "aw_session.jsonl")))
					}
				}
				var calls string
				if mode == "single" {
					calls = installAuditEvidenceFakeGH(t, 123, "owner", "repo")
				} else {
					calls = installSessionTestGH(t, map[string]map[string]string{})
				}
				_, _ = captureOutput(t, func() error {
					switch mode {
					case "single":
						_, err := AuditWorkflowRun(t.Context(), 123, AuditOptions{
							OutputDir: root, Hostname: "github.com", Owner: "owner", Repo: "repo",
							NoBaseline: true, JSONOutput: true, ArtifactSets: []string{"usage"},
						})
						require.NoError(t, err)
					case "diff":
						require.NoError(t, RunAuditDiff(t.Context(), 123, []int64{124}, AuditOptions{
							OutputDir: root, Hostname: "github.com", JSONOutput: true,
						}))
					case "group":
						require.NoError(t, runAuditGrouped(t.Context(), []string{
							"https://github.com/owner/repo/actions/runs/123", "124",
						}, auditCommandOptions{outputDir: root, artifacts: []string{"usage"}, jsonOutput: true}))
					}
					return nil
				})
				commands, err := os.ReadFile(calls)
				if !os.IsNotExist(err) {
					require.NoError(t, err)
					require.NotContains(t, string(commands), "run download")
				}
				for _, id := range []int64{123, 124} {
					if mode == "single" && id == 124 {
						continue
					}
					runDir := resolveAuditOutputDir(root, id)
					if mode == "single" {
						runDir = filepath.Join(runDir, "attempt-1")
					}
					path := filepath.Join(runDir, "usage", "aw_session.atif")
					if available {
						assertATIFFile(t, path)
					} else {
						require.NoFileExists(t, path)
					}
				}
			})
		}
	}
}
