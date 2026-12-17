//go:build !integration && !js && !wasm

package parser

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/stretchr/testify/require"
)

func TestCloneAndCheckoutSHAAfterBranchAdvances(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("local Git fixture uses a POSIX shell")
	}
	repo := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := gitutil.SourceCommandCombinedOutputContext(t.Context(), "", append([]string{"-C", repo}, args...)...)
		require.NoError(t, err, "%s", out)
		return strings.TrimSpace(string(out))
	}
	run("init", "--initial-branch=main")
	commit := func(content string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(repo, "shared.md"), []byte(content), 0o600))
		run("add", "shared.md")
		run("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", content)
	}
	commit("resolved")
	sha := run("rev-parse", "HEAD")
	commit("new tip")

	// Use file:// so Git honors --depth, allowing local transport only in this fixture.
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  *" fetch "*" $REJECT_SHA") exit 1 ;;
esac
exec "$TEST_GIT" -c protocol.file.allow=always "$@"
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700))
	t.Setenv("TEST_GIT", git)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	checkout := t.TempDir()
	require.NoError(t, cloneAndCheckoutSHA(t.Context(), "file://"+repo, checkout, sha))
	content, err := os.ReadFile(filepath.Join(checkout, "shared.md"))
	require.NoError(t, err)
	require.Equal(t, "resolved", string(content))
	revisions, err := gitutil.SourceCommandCombinedOutputContext(t.Context(), "", "-C", checkout, "rev-list", "--all")
	require.NoError(t, err, "%s", revisions)
	require.Equal(t, sha, strings.TrimSpace(string(revisions)), "the download should not fetch unrelated branch tips")

	t.Setenv("REJECT_SHA", sha)
	require.Error(t, cloneAndCheckoutSHA(t.Context(), "file://"+repo, t.TempDir(), sha), "never substitute the new tip")
	run("tag", "v1", sha)
	tagCheckout := t.TempDir()
	require.NoError(t, cloneAndCheckoutSHA(t.Context(), "file://"+repo, tagCheckout, sha))
	content, err = os.ReadFile(filepath.Join(tagCheckout, "shared.md"))
	require.NoError(t, err)
	require.Equal(t, "resolved", string(content))
}

func TestResolveAndValidateRemoteSymlinkBase(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		want      string
		wantError bool
	}{
		{name: "parent-like name is local", target: "..foo", want: "..foo"},
		{name: "parent directory escapes root", target: "..", wantError: true},
		{name: "nested parent directory escapes root", target: "../secret", wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveAndValidateRemoteSymlinkBase("", tt.target, "link")
			if tt.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestRemotePathEscapesRepositoryRoot(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: "..foo", want: false},
		{path: "..", want: true},
		{path: "../secret", want: true},
		{path: "/secret", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			require.Equal(t, tt.want, remotePathEscapesRepositoryRoot(tt.path))
		})
	}
}
