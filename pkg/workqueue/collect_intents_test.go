//go:build unix

package workqueue

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCollectIntents(t *testing.T) {
	run := func(t *testing.T, prepare func(source, output string)) ([]IntentCollection, string, string, error) {
		t.Helper()
		root := t.TempDir()
		source, output := filepath.Join(root, "source"), filepath.Join(root, "output")
		require.NoError(t, os.MkdirAll(source, 0o755))
		prepare(source, output)
		var stderr bytes.Buffer
		results, err := collectIntents(&Runtime{Env: map[string]string{}, Out: &bytes.Buffer{}, Err: &stderr}, source, output)
		return results, output, stderr.String(), err
	}

	t.Run("copies present files byte for byte", func(t *testing.T) {
		results, output, _, err := run(t, func(source, _ string) {
			require.NoError(t, os.WriteFile(filepath.Join(source, "work-queue.intents.jsonl"), []byte("{\"x\":1}\n"), 0o644))
		})
		require.NoError(t, err)
		require.Len(t, results, 1)
		require.Equal(t, "collected", results[0].Status)
		data, err := os.ReadFile(filepath.Join(output, "work-queue.intents.jsonl"))
		require.NoError(t, err)
		require.Equal(t, "{\"x\":1}\n", string(data))
		info, err := os.Stat(filepath.Join(output, "work-queue.intents.jsonl"))
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})

	t.Run("rejects a symlinked source and fails the step", func(t *testing.T) {
		results, output, stderr, err := run(t, func(source, _ string) {
			target := filepath.Join(filepath.Dir(source), "secret")
			require.NoError(t, os.WriteFile(target, []byte("secret"), 0o644))
			require.NoError(t, os.Symlink(target, filepath.Join(source, "work-queue.finish.jsonl")))
		})
		require.ErrorAs(t, err, new(*ExitError))
		require.Equal(t, []IntentCollection{{Filename: "work-queue.finish.jsonl", Status: "rejected"}}, results)
		require.NoFileExists(t, filepath.Join(output, "work-queue.finish.jsonl"))
		require.Contains(t, stderr, "::error::Work queue intent collection rejected work-queue.finish.jsonl")
	})

	t.Run("rejects more than the staged line bound", func(t *testing.T) {
		results, _, _, err := run(t, func(source, _ string) {
			require.NoError(t, os.WriteFile(filepath.Join(source, "work-queue.intents.jsonl"), []byte(strings.Repeat("{}\n", MaxIntents+1)), 0o644))
		})
		require.Error(t, err)
		require.Equal(t, "rejected", results[0].Status)
	})

	t.Run("refuses a symlinked destination file", func(t *testing.T) {
		results, _, _, err := run(t, func(source, output string) {
			require.NoError(t, os.WriteFile(filepath.Join(source, "work-queue.intents.jsonl"), []byte("{}\n"), 0o644))
			require.NoError(t, os.MkdirAll(output, 0o755))
			require.NoError(t, os.Symlink(filepath.Join(filepath.Dir(output), "elsewhere"), filepath.Join(output, "work-queue.intents.jsonl")))
		})
		require.Error(t, err)
		require.Equal(t, "rejected", results[0].Status)
	})
}
