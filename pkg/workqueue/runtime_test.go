package workqueue

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
)

func requireNode(t *testing.T) {
	t.Helper()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is not on PATH")
	}
}

func oneWorkLedger(t *testing.T) []byte {
	t.Helper()
	requireNode(t)
	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "work_queue_one_work_ledger.cjs"))
	cmd.Dir = "../.."
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("failed to generate fixture ledger: %v: %s", err, stderr.String())
	}
	return stdout.Bytes()
}

func TestRuntimeConstantsMatchJavaScript(t *testing.T) {
	requireNode(t)
	got, err := runRuntime(t.Context(), "", callConstants, runtimeConstantsRequest{})
	if err != nil {
		t.Fatalf("runRuntime(constants): %v", err)
	}
	if got.Version != Version {
		t.Errorf("version: got %d, want %d", got.Version, Version)
	}
	if got.DefaultBranch != DefaultBranch {
		t.Errorf("default_branch: got %q, want %q", got.DefaultBranch, DefaultBranch)
	}
	if got.FileName != FileName {
		t.Errorf("file_name: got %q, want %q", got.FileName, FileName)
	}
	if got.OperationsPerCommit != OperationsPerCommit {
		t.Errorf("operations_per_commit: got %d, want %d", got.OperationsPerCommit, OperationsPerCommit)
	}
	if got.LedgerBytes != LedgerBytes {
		t.Errorf("ledger_bytes: got %d, want %d", got.LedgerBytes, LedgerBytes)
	}
	if !slices.Equal(got.WorkCancellationReasons, WorkCancellationReasons) {
		t.Errorf("work_cancellation_reasons: got %v, want %v", got.WorkCancellationReasons, WorkCancellationReasons)
	}
	if !slices.Equal(got.ReleaseReasons, ReleaseReasons) {
		t.Errorf("release_reasons: got %v, want %v", got.ReleaseReasons, ReleaseReasons)
	}
}

func TestReplayLogAndRenderLog(t *testing.T) {
	ledger := oneWorkLedger(t)

	state, err := ReplayLog(t.Context(), ledger)
	if err != nil {
		t.Fatalf("ReplayLog: %v", err)
	}
	if state.Stats.Work != 1 {
		t.Fatalf("Stats.Work: got %d, want 1", state.Stats.Work)
	}
	if len(state.View.Eligible["default"]) != 1 {
		t.Fatalf("View.Eligible[default]: got %v, want 1 entry", state.View.Eligible["default"])
	}
	if len(state.Canonical) == 0 {
		t.Fatal("Canonical projection is empty")
	}

	markdown, err := RenderLog(t.Context(), ledger, "default")
	if err != nil {
		t.Fatalf("RenderLog: %v", err)
	}
	const want = "| Todo (1) | In progress (0) | Done (0) | Not planned (0) |\n| --- | --- | --- | --- |\n| `c26bb3b0` P3 |  |  |  |\n"
	if markdown != want {
		t.Fatalf("RenderLog:\ngot:\n%s\nwant:\n%s", markdown, want)
	}
}

func TestReplaySnapshotResolvesRelativeFinishIntentsPath(t *testing.T) {
	requireNode(t)
	dir := t.TempDir()
	t.Chdir(dir)
	finishFile := "finish.jsonl"
	if err := os.WriteFile(finishFile, []byte(`{"version":6,"claim_handle":"h1","outcome":"completed"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write finish intents: %v", err)
	}
	snapshot := []byte(`{"version":6,"sha":null,"transactionLog":"","origin":{"role":"observer","repository":"owner/repo","workflow":".github/workflows/w.lock.yml","run_id":"1","run_attempt":1},"role":"observer","worker":null}`)
	replayed, err := ReplaySnapshot(t.Context(), snapshot, finishFile, nil)
	if err != nil {
		t.Fatalf("ReplaySnapshot: %v", err)
	}
	if !strings.Contains(string(replayed.FinishIntents), `"h1"`) {
		t.Fatalf("expected finish intent h1 from relative path, got %s", string(replayed.FinishIntents))
	}
}

func TestRuntimeCleansUpSources(t *testing.T) {
	requireNode(t)
	missingLog := filepath.Join(t.TempDir(), "missing.jsonl")
	tempDir := t.TempDir()
	if err := nodejs.Default().Close(); err != nil {
		t.Fatalf("close shared runtime: %v", err)
	}
	t.Cleanup(func() { _ = nodejs.Default().Close() })
	t.Setenv("TMPDIR", tempDir)
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)

	for _, tc := range []struct {
		name    string
		call    func() error
		wantErr bool
	}{
		{name: "success", call: func() error {
			_, err := runRuntime(t.Context(), "", callConstants, runtimeConstantsRequest{})
			return err
		}},
		{name: "failure", wantErr: true, call: func() error {
			_, err := runRuntime(t.Context(), "", callReplay, runtimeReplayRequest{LogPath: missingLog})
			return err
		}},
		{name: "cancelled", wantErr: true, call: func() error {
			_, err := runRuntime(canceledContext(), "", callConstants, runtimeConstantsRequest{})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if (err != nil) != tc.wantErr {
				t.Fatalf("runRuntime error = %v, wantErr %v", err, tc.wantErr)
			}
			if err := nodejs.Default().Close(); err != nil {
				t.Fatalf("close shared runtime: %v", err)
			}
			entries, err := os.ReadDir(tempDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("runtime left temporary files: %v", entries)
			}
		})
	}
}

func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
