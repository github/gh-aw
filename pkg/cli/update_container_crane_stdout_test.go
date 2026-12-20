//go:build !integration

package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveDigestViaCraneReadsStdoutOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test executables use a POSIX shell")
	}
	const image = "ghcr.io/example/agent:v1"
	digest := "sha256:" + strings.Repeat("b", 64)

	t.Run("stderr warning on success", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PATH", dir)
		t.Setenv("EXPECTED_DIGEST", digest)
		const crane = `#!/bin/sh
printf 'warning: registry mirror is slow\n' >&2
printf '%s\n' "$EXPECTED_DIGEST"
exit 0
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "crane"), []byte(crane), 0o755))
		got, err := resolveDigestViaCrane(context.Background(), image)
		require.NoError(t, err)
		require.Equal(t, digest, got, "stderr warnings must not be parsed as the digest")
	})

	t.Run("failure keeps stderr diagnostics", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PATH", dir)
		const crane = `#!/bin/sh
printf 'Error: UNAUTHORIZED: authentication required\n' >&2
exit 1
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "crane"), []byte(crane), 0o755))
		got, err := resolveDigestViaCrane(context.Background(), image)
		require.ErrorContains(t, err, "UNAUTHORIZED")
		require.Empty(t, got)
	})
}
