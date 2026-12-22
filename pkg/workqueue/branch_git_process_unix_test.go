//go:build unix && !integration

package workqueue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBranchGitCancellationStopsTransportHelper(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// The helper inherits Git's output pipes. If only Git dies, the helper
	// records the late push before closing the pipes and unblocking Run.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(`#!/bin/sh
(
  echo ready > "$queueDir/ready"
  sleep 0.5
  echo pushed > "$queueDir/pushed"
) &
wait
`), 0o700))
	store := gitLedgerStore{dir: dir, networkEnv: append(os.Environ(), "queueDir="+dir)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := store.git(ctx, true, nil, "push")
		done <- err
	}()
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, "ready"))
		return err == nil
	}, 5*time.Second, 10*time.Millisecond)
	cancel()
	require.ErrorContains(t, <-done, "push failed (transport)")
	require.NoFileExists(t, filepath.Join(dir, "pushed"))
}
