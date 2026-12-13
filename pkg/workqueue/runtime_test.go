package workqueue

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func requireNode(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not on PATH")
	}
}

func oneWorkLedger(t *testing.T) []byte {
	t.Helper()
	requireNode(t)
	cmd := exec.Command("node", "-e", `const h=require("./actions/setup/js/work_queue_test_helpers.cjs");process.stdout.write(h.ledgerText(h.submit([],[h.work("a")])))`)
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
	var got struct {
		Version                 int      `json:"version"`
		DefaultBranch           string   `json:"default_branch"`
		FileName                string   `json:"file_name"`
		OperationsPerCommit     int      `json:"operations_per_commit"`
		LedgerBytes             int      `json:"ledger_bytes"`
		WorkCancellationReasons []string `json:"work_cancellation_reasons"`
		ReleaseReasons          []string `json:"release_reasons"`
	}
	if err := runRuntime(t.Context(), "", runtimeConstantsRequest{Op: "constants"}, &got); err != nil {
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

func TestRuntimeReportsMissingNode(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := runRuntime(t.Context(), "", runtimeConstantsRequest{Op: "constants"}, nil)
	if !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("expected ErrRuntimeUnavailable, got %v", err)
	}
}

func TestRuntimeCleansUpSources(t *testing.T) {
	requireNode(t)
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)

	for _, tc := range []struct {
		name    string
		ctx     context.Context
		op      string
		wantErr bool
	}{
		{name: "success", ctx: t.Context(), op: "constants"},
		{name: "failure", ctx: t.Context(), op: "invalid", wantErr: true},
		{name: "cancelled", ctx: canceledContext(), op: "constants", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := runRuntime(tc.ctx, "", runtimeConstantsRequest{Op: tc.op}, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("runRuntime error = %v, wantErr %v", err, tc.wantErr)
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

func TestRuntimeReportsMalformedOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub requires POSIX sh")
	}
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "node")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf 'not-json\\n'\n"), 0o700); err != nil {
		t.Fatalf("write stub node: %v", err)
	}
	t.Setenv("PATH", binDir)
	err := runRuntime(t.Context(), "", runtimeConstantsRequest{Op: "constants"}, nil)
	if err == nil {
		t.Fatal("expected error for malformed Node output, got nil")
	}
	if errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("expected decode error rather than ErrRuntimeUnavailable, got %v", err)
	}
	if !strings.Contains(err.Error(), "failed to decode work queue runtime output") {
		t.Fatalf("unexpected error: %v", err)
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
	if err := os.WriteFile(finishFile, []byte(`{"version":5,"claim_handle":"h1","outcome":"completed"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write finish intents: %v", err)
	}
	snapshot := []byte(`{"version":5,"sha":null,"transactionLog":"","origin":{"role":"observer","repository":"owner/repo","workflow":".github/workflows/w.lock.yml","run_id":"1","run_attempt":1},"role":"observer","worker":null}`)
	replayed, err := ReplaySnapshot(t.Context(), snapshot, finishFile, nil)
	if err != nil {
		t.Fatalf("ReplaySnapshot: %v", err)
	}
	if !strings.Contains(string(replayed.FinishIntents), `"h1"`) {
		t.Fatalf("expected finish intent h1 from relative path, got %s", string(replayed.FinishIntents))
	}
}
