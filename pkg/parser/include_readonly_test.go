//go:build !integration && !js && !wasm

package parser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/stretchr/testify/require"
)

func TestReadOnlyRemoteIncludesPreserveTempDirectory(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	const shared = "---\nengine: copilot\ntools:\n  bash: [echo]\nsafe-outputs:\n  create-issue:\n---\nShared instructions\n"
	expanders := map[string]func(*testing.T, string, string, *ImportCache) error{
		"engines": func(t *testing.T, content, baseDir string, cache *ImportCache) error {
			values, err := ExpandIncludesForEngines(content, baseDir, cache)
			if err == nil {
				require.NotEmpty(t, values)
			}
			return err
		},
		"safe-outputs": func(t *testing.T, content, baseDir string, cache *ImportCache) error {
			values, err := ExpandIncludesForSafeOutputs(content, baseDir, cache)
			if err == nil {
				require.NotEmpty(t, values)
			}
			return err
		},
		"tools": func(t *testing.T, content, baseDir string, cache *ImportCache) error {
			value, _, err := ExpandIncludesWithManifest(content, baseDir, true, cache)
			if err == nil {
				require.Contains(t, value, "bash")
			}
			return err
		},
		"markdown": func(t *testing.T, content, baseDir string, cache *ImportCache) error {
			value, _, err := ExpandIncludesWithManifest(content, baseDir, false, cache)
			if err == nil {
				require.Contains(t, value, "Shared instructions")
			}
			return err
		},
	}
	for name, expand := range expanders {
		for _, cached := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "/missing", true: "/cached"}[cached], func(t *testing.T) {
				repoDir := t.TempDir()
				tempDir := t.TempDir()
				t.Setenv("TMPDIR", tempDir)
				require.NoError(t, os.WriteFile(filepath.Join(tempDir, "sentinel"), []byte("unchanged"), 0o600))
				before, err := os.ReadDir(tempDir)
				require.NoError(t, err)
				cache := NewImportCache(repoDir)
				if cached {
					_, err := cache.Set("owner", "repo", "shared.md", sha, []byte(shared))
					require.NoError(t, err)
				}
				cache.SetReadOnly(true)
				err = expand(t, "@include owner/repo/shared.md@"+sha+"\n", repoDir, cache)
				if cached {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, "is not cached")
					require.NoDirExists(t, cache.GetCacheDir())
				}
				after, err := os.ReadDir(tempDir)
				require.NoError(t, err)
				require.Equal(t, before, after, "include expansion must not create files outside the repository")
				sentinel, err := os.ReadFile(filepath.Join(tempDir, "sentinel"))
				require.NoError(t, err)
				require.Equal(t, "unchanged", string(sentinel))
			})
		}
	}
}

func TestReadOnlyNestedRemoteIncludes(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for _, cached := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "cached"}[cached], func(t *testing.T) {
			repoDir := t.TempDir()
			tempDir := t.TempDir()
			t.Setenv("TMPDIR", tempDir)
			cache := NewImportCache(repoDir)
			_, err := cache.Set("owner", "repo", "outer.md", sha, []byte("@include owner/repo/inner.md@"+sha+"\n"))
			require.NoError(t, err)
			if cached {
				_, err = cache.Set("owner", "repo", "inner.md", sha, []byte("Nested instructions\n"))
				require.NoError(t, err)
			}
			cache.SetReadOnly(true)
			content, _, err := ExpandIncludesWithManifest("@include owner/repo/outer.md@"+sha+"\n", repoDir, false, cache)
			if cached {
				require.NoError(t, err)
				require.Contains(t, content, "Nested instructions")
			} else {
				require.ErrorContains(t, err, "inner.md")
				require.ErrorContains(t, err, "is not cached")
			}
			entries, err := os.ReadDir(tempDir)
			require.NoError(t, err)
			require.Empty(t, entries)
		})
	}
}

func TestWritableRemoteIncludeCacheRefreshesBranch(t *testing.T) {
	originalFactory := createRESTClientForHostFunc
	originalResolve := resolveRefToSHAViaGitFunc
	originalDownload := downloadFileViaGitFunc
	t.Cleanup(func() {
		createRESTClientForHostFunc = originalFactory
		resolveRefToSHAViaGitFunc = originalResolve
		downloadFileViaGitFunc = originalDownload
	})
	createRESTClientForHostFunc = func(string) (*api.RESTClient, error) {
		return nil, errors.New("unauthorized: authentication required")
	}
	sha := "0123456789abcdef0123456789abcdef01234567"
	resolutions := 0
	resolveRefToSHAViaGitFunc = func(context.Context, string, string, string, string) (string, error) {
		resolutions++
		return sha, nil
	}
	downloads := 0
	downloadFileViaGitFunc = func(_ context.Context, _, _, _, ref, _ string) ([]byte, error) {
		downloads++
		return []byte("instructions at " + ref), nil
	}
	cache := NewImportCache(t.TempDir())
	_, err := cache.Set("owner", "repo", "shared.md", sha, []byte("instructions at "+sha))
	require.NoError(t, err)
	cache.SetReadOnly(true)
	pinned, err := ResolveIncludePath("owner/repo/shared.md@"+sha, "", cache)
	require.NoError(t, err)
	require.Contains(t, pinned, sha)
	_, err = ResolveIncludePath("owner/repo/shared.md@main", "", cache)
	require.ErrorContains(t, err, "offline imports require a cached pinned import")
	require.Equal(t, 0, resolutions, "read-only imports must not resolve refs")
	require.Equal(t, 0, downloads, "read-only imports must not download files")
	_, err = ResolveIncludePath("owner/repo/uncached.md@"+sha, "", cache)
	require.ErrorContains(t, err, "is not cached")
	require.Equal(t, 0, resolutions)
	require.Equal(t, 0, downloads)

	cache.SetReadOnly(false)
	first, err := ResolveIncludePath("owner/repo/shared.md@main", "", cache)
	require.NoError(t, err)
	require.Contains(t, first, sha)
	require.Equal(t, 1, resolutions)
	require.Zero(t, downloads)
	sha = "abcdef0123456789abcdef0123456789abcdef01"
	second, err := ResolveIncludePath("owner/repo/shared.md@main", "", cache)
	require.NoError(t, err)
	require.Contains(t, second, sha)
	require.NotEqual(t, first, second)
	require.Equal(t, 2, resolutions)
	require.Equal(t, 1, downloads)
	content, err := cache.ReadFile(second)
	require.NoError(t, err)
	require.Equal(t, "instructions at "+sha, string(content))

	t.Run("unresolved tag downloads without caching", func(t *testing.T) {
		resolveRefToSHAViaGitFunc = func(context.Context, string, string, string, string) (string, error) {
			return "", errors.New("ref lookup failed")
		}
		cache := NewImportCache(t.TempDir())
		path, err := ResolveIncludePath("myorg.ghe.com/owner/repo/shared.md@v1", "", cache)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, os.Remove(path)) })
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "instructions at v1", string(content))
		require.NoDirExists(t, cache.GetCacheDir())
	})
}

func TestRemoteIncludeGitCancellation(t *testing.T) {
	originalFactory, originalResolve, originalDownload := createRESTClientForHostFunc, resolveRefToSHAViaGitFunc, downloadFileViaGitFunc
	t.Cleanup(func() {
		createRESTClientForHostFunc, resolveRefToSHAViaGitFunc, downloadFileViaGitFunc = originalFactory, originalResolve, originalDownload
	})
	createRESTClientForHostFunc = func(string) (*api.RESTClient, error) {
		return nil, errors.New("unauthorized: authentication required")
	}
	cache := NewImportCache(t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cache.SetContext(ctx)
	resolveRefToSHAViaGitFunc = func(request context.Context, _, _, _, _ string) (string, error) {
		cancel()
		require.ErrorIs(t, request.Err(), context.Canceled)
		return "", errors.New("interrupted git lookup")
	}
	downloadFileViaGitFunc = func(context.Context, string, string, string, string, string) ([]byte, error) {
		t.Fatal("canceled lookup must not start an uncached download")
		return nil, nil
	}
	_, err := ExpandIncludesForEngines("@include? myorg.ghe.com/owner/repo/shared.md@main\n", "", cache)
	require.ErrorIs(t, err, context.Canceled)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	cache.SetContext(ctx)
	downloadFileViaGitFunc = func(request context.Context, _, _, _, _, _ string) ([]byte, error) {
		stop()
		require.ErrorIs(t, request.Err(), context.Canceled)
		return nil, errors.New("interrupted git download")
	}
	_, _, err = ExpandIncludesWithManifest("@include? owner/repo/shared.md@0123456789abcdef0123456789abcdef01234567\n", "", false, cache)
	require.ErrorIs(t, err, context.Canceled)
	require.NoDirExists(t, cache.GetCacheDir())
}

func TestRemoteIncludeGitHelperCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake Git transport uses a POSIX shell")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "--exec-path" ]; then exit 0; fi
sleep 8 >&2 &
echo started > "$TEST_HELPER_STARTED"
wait
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	original := createRESTClientForHostFunc
	t.Cleanup(func() { createRESTClientForHostFunc = original })
	createRESTClientForHostFunc = func(string) (*api.RESTClient, error) {
		return nil, errors.New("unauthorized: authentication required")
	}
	for _, ref := range []string{"main", "0123456789abcdef0123456789abcdef01234567"} {
		t.Run(ref, func(t *testing.T) {
			started := filepath.Join(t.TempDir(), "started")
			t.Setenv("TEST_HELPER_STARTED", started)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cache := NewImportCache(t.TempDir())
			cache.SetContext(ctx)
			done := make(chan error, 1)
			go func() {
				_, err := ResolveIncludePath("myorg.ghe.com/owner/repo/shared.md@"+ref, "", cache)
				done <- err
			}()
			require.Eventually(t, func() bool {
				_, err := os.Stat(started)
				return err == nil
			}, 5*time.Second, 10*time.Millisecond)
			cancel()
			select {
			case err := <-done:
				require.ErrorIs(t, err, context.Canceled)
			case <-time.After(3 * time.Second):
				t.Fatal("Git helper kept the import blocked after cancellation")
			}
		})
	}
}

func TestRemoteIncludeLateDownloadPreservesPublishedFile(t *testing.T) {
	originalFactory, originalDownload := createRESTClientForHostFunc, downloadFileViaGitFunc
	t.Cleanup(func() {
		createRESTClientForHostFunc, downloadFileViaGitFunc = originalFactory, originalDownload
	})
	createRESTClientForHostFunc = func(string) (*api.RESTClient, error) {
		return nil, errors.New("unauthorized: authentication required")
	}
	root := t.TempDir()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	content := []byte("shared instructions")
	var published os.FileInfo
	downloadFileViaGitFunc = func(context.Context, string, string, string, string, string) ([]byte, error) {
		// A second worker publishes and a reader stats the file while this download is in flight.
		path, err := NewImportCache(root).Set("owner", "repo", "shared.md", sha, content)
		require.NoError(t, err)
		published, err = os.Stat(path)
		require.NoError(t, err)
		return content, nil
	}
	cache := NewImportCache(root)
	path, err := ResolveIncludePath("owner/repo/shared.md@"+sha, "", cache)
	require.NoError(t, err)
	current, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, os.SameFile(published, current))
	got, err := cache.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, content, got)
}
