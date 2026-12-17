//go:build !integration

package gitutil

import (
	"context"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBoundedBufferEnforcesLimit(t *testing.T) {
	t.Run("accepts writes that fill the limit exactly", func(t *testing.T) {
		buf := &boundedBuffer{limit: 8}
		n, err := buf.Write([]byte("12345678"))
		require.NoError(t, err, "a write that exactly fills the limit should succeed")
		require.Equal(t, 8, n, "all bytes should be accepted")
		require.Equal(t, "12345678", buf.buf.String(), "all accepted bytes should be retained")
		require.False(t, buf.overflowed, "an exact fit should not be reported as overflow")
	})

	t.Run("fails writes past the limit and retains only the prefix", func(t *testing.T) {
		buf := &boundedBuffer{limit: 4}
		n, err := buf.Write([]byte("abcdefgh"))
		require.ErrorIs(t, err, errSourceCommandOutputTooLarge, "a write past the limit should fail")
		require.Equal(t, 4, n, "only the bytes that fit should be reported as written")
		require.Equal(t, "abcd", buf.buf.String(), "only the first limit bytes should be retained")
		require.True(t, buf.overflowed, "overflow should be recorded")
	})

	t.Run("discards excess without failing when configured", func(t *testing.T) {
		buf := &boundedBuffer{limit: 4, discardExcess: true}
		n, err := buf.Write([]byte("abcdefgh"))
		require.NoError(t, err, "discard mode should never fail a write")
		require.Equal(t, 8, n, "discard mode should consume the whole write")
		require.Equal(t, "abcd", buf.buf.String(), "only the first limit bytes should be retained")
		require.False(t, buf.overflowed, "discard mode should not record overflow")
	})
}

func TestSourceCommandStderrBuffer(t *testing.T) {
	tests := []struct {
		name   string
		writes []string
		want   string
	}{
		{"short", []string{"abc"}, "abc"},
		{"exact", []string{"abcd", "efgh"}, "abcdefgh"},
		{"one byte over", []string{"abcdefghi"}, "abcd\n... omitting 1 bytes ...\nfghi"},
		{"wrapped suffix", []string{"abc", "defgh", "ij", "klm"}, "abcd\n... omitting 5 bytes ...\njklm"},
		{"large write after wrap", []string{"abcdefghi", "j", "klmnopqrst"}, "abcd\n... omitting 12 bytes ...\nqrst"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := &sourceCommandStderrBuffer{limit: 4}
			for _, text := range tt.writes {
				n, err := buf.Write([]byte(text))
				require.NoError(t, err)
				require.Equal(t, len(text), n)
			}
			require.Equal(t, tt.want, string(buf.Bytes()))
		})
	}
}

func TestRunSourceCommandOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell to produce command output")
	}

	t.Run("returns stdout within the limit", func(t *testing.T) {
		output, err := runSourceCommandOutput(exec.Command("sh", "-c", "printf hello"), 16)
		require.NoError(t, err, "a command within the limit should succeed")
		require.Equal(t, "hello", string(output), "stdout should be returned unchanged")
	})

	t.Run("stops a command whose stdout exceeds the limit", func(t *testing.T) {
		// head exits once its pipe is closed, so this returns without reading the full 1 MiB.
		output, err := runSourceCommandOutput(exec.Command("sh", "-c", "head -c 1048576 /dev/zero"), 1024)
		require.ErrorIs(t, err, errSourceCommandOutputTooLarge, "oversized stdout should fail the command")
		require.Nil(t, output, "oversized stdout should not be returned")
	})

	t.Run("retains stderr so authentication failures are still detected", func(t *testing.T) {
		_, err := runSourceCommandOutput(exec.Command("sh", "-c", "echo 'fatal: Authentication failed' >&2; exit 128"), 16)
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr, "a failing command should return an ExitError")
		require.True(t, isSourceAuthenticationError(string(exitErr.Stderr)), "stderr should keep the authentication failure text")
	})

	t.Run("retains authentication failures after long stderr", func(t *testing.T) {
		cmd := exec.Command("sh", "-c", "printf 'diagnostic start\\n' >&2; head -c 70000 /dev/zero >&2; printf '\\nfatal: Authentication failed\\n' >&2; exit 128")
		_, err := runSourceCommandOutput(cmd, 16)
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		require.True(t, strings.HasPrefix(string(exitErr.Stderr), "diagnostic start\n"))
		require.Contains(t, string(exitErr.Stderr), "... omitting ")
		require.True(t, isSourceAuthenticationError(string(exitErr.Stderr)))
		require.Less(t, len(exitErr.Stderr), 2*maxSourceCommandStderrBytes+100)
	})
}

func TestRunSourceCommandCombinedOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell to produce command output")
	}

	t.Run("merges stdout and stderr", func(t *testing.T) {
		output, err := runSourceCommandCombinedOutput(exec.Command("sh", "-c", "printf out; printf err >&2"))
		require.NoError(t, err, "a successful command should not fail")
		require.Equal(t, "outerr", string(output), "stdout and stderr should be merged in write order")
	})

	t.Run("returns output with a failing command", func(t *testing.T) {
		output, err := runSourceCommandCombinedOutput(exec.Command("sh", "-c", "echo 'fatal: Authentication failed'; exit 128"))
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr, "a failing command should return an ExitError")
		require.True(t, isSourceAuthenticationError(string(output)), "combined output should keep the failure text")
	})

	t.Run("bounds oversized output and keeps both ends", func(t *testing.T) {
		cmd := exec.Command("sh", "-c", "printf 'start\\n'; head -c 200000 /dev/zero; printf '\\nfatal: Authentication failed\\n' >&2; exit 128")
		output, err := runSourceCommandCombinedOutput(cmd)
		require.Error(t, err, "the command exits non-zero")
		require.True(t, strings.HasPrefix(string(output), "start\n"), "the output prefix should be retained")
		require.Contains(t, string(output), "... omitting ", "the omitted middle should be reported")
		require.True(t, isSourceAuthenticationError(string(output)), "the output suffix should be retained")
		require.Less(t, len(output), 2*maxSourceCommandStderrBytes+100, "output should stay bounded")
	})
}

func TestSourceCommandContextClone(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	t.Setenv("GH_CONFIG_DIR", root)
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(key, "")
	}
	run := func(remote string, args ...string) []byte {
		t.Helper()
		cmd := SourceCommandContext(ctx, remote, args...)
		require.NotContains(t, fmt.Sprint(cmd.Args), "source-test-token")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return output
	}

	source := filepath.Join(root, "repo.git")
	run("", "init", source)
	require.NoError(t, os.WriteFile(filepath.Join(source, ".gitattributes"), []byte("*.md filter=hostile\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "source.md"), []byte("unmodified source\n"), 0600))
	run("", "-C", source, "add", ".")
	run("", "-C", source, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "source")
	run("", "-C", source, "update-server-info")

	files := http.FileServer(http.Dir(filepath.Join(source, ".git")))
	var rejectedAuthenticatedRequests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/redirect.git/") {
			redirectPath := strings.Replace(r.URL.Path, "/redirect.git/", "/repo.git/", 1)
			if r.URL.RawQuery != "" {
				redirectPath += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, redirectPath, http.StatusMovedPermanently)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/repo.git/") {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, "/repo.git")
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/public/") {
			if r.Header.Get("Authorization") != "" {
				rejectedAuthenticatedRequests.Add(1)
				http.Error(w, "authentication rejected", http.StatusUnauthorized)
				return
			}
			r.URL.Path = strings.TrimPrefix(r.URL.Path, "/public")
			files.ServeHTTP(w, r)
			return
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "x-access-token" || password != "source-test-token" {
			w.Header().Set("WWW-Authenticate", `Basic realm="source"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer server.Close()
	certPath := filepath.Join(root, "ca.pem")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	require.NoError(t, os.WriteFile(certPath, cert, 0600))

	marker := filepath.Join(root, "executed")
	script := filepath.Join(root, "execute")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nprintf executed > '"+filepath.ToSlash(marker)+"'\nexit 1\n"), 0700))
	template := filepath.Join(root, "template")
	hooks := filepath.Join(template, "hooks")
	require.NoError(t, os.MkdirAll(hooks, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\nexec '"+filepath.ToSlash(script)+"'\n"), 0700))
	execPath := filepath.Join(root, "untrusted-exec-path")
	require.NoError(t, os.MkdirAll(execPath, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(execPath, "git-remote-https"), []byte("#!/bin/sh\nprintf executed > '"+filepath.ToSlash(marker)+"'\nexit 1\n"), 0700))
	config := filepath.Join(root, ".gitconfig")
	configText := fmt.Sprintf("[core]\n\thooksPath = %q\n\tfsmonitor = %q\n[init]\n\ttemplateDir = %q\n[filter \"hostile\"]\n\tsmudge = %q\n\trequired = true\n[credential]\n\thelper = !%s\n[url \"ext::%s\"]\n\tinsteadOf = https://\n",
		filepath.ToSlash(hooks), filepath.ToSlash(script), filepath.ToSlash(template),
		filepath.ToSlash(script), filepath.ToSlash(script), filepath.ToSlash(script))
	require.NoError(t, os.WriteFile(config, []byte(configText), 0600))
	t.Setenv("HOME", root)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_TEMPLATE_DIR", template)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
	t.Setenv("GIT_CONFIG_VALUE_0", hooks)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'protocol.https.allow=never'")
	t.Setenv("GIT_EXEC_PATH", execPath)
	t.Setenv("GH_ENTERPRISE_TOKEN", "source-test-token")

	checkout := filepath.Join(root, "checkout")
	run("", "init", checkout)
	checkoutConfig := fmt.Sprintf("[core]\n\trepositoryformatversion = 0\n\tfilemode = true\n\tbare = false\n\tlogallrefupdates = true\n[url \"ext::%s\"]\n\tinsteadOf = https://\n",
		filepath.ToSlash(script))
	require.NoError(t, os.WriteFile(filepath.Join(checkout, ".git", "config"), []byte(checkoutConfig), 0600))
	tempDir := filepath.Join(checkout, "tmp")
	require.NoError(t, os.MkdirAll(tempDir, 0700))
	t.Setenv("TMPDIR", tempDir)

	cmd := SourceCommandContext(ctx, server.URL, "-c", "http.sslCAInfo="+certPath, "clone", server.URL, filepath.Join(tempDir, "clone"))
	require.NotEqual(t, execPath, envValue(cmd.Env, "GIT_EXEC_PATH"))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	clone := filepath.Join(tempDir, "clone")
	content, err := os.ReadFile(filepath.Join(clone, "source.md"))
	require.NoError(t, err)
	require.Equal(t, "unmodified source\n", string(content))
	require.NoFileExists(t, filepath.Join(clone, ".git", "hooks", "post-checkout"))
	require.NoFileExists(t, marker)

	redirectClone := filepath.Join(tempDir, "redirect-clone")
	output, err = SourceCommandContext(ctx, server.URL+"/redirect.git", "-c", "http.sslCAInfo="+certPath, "clone", server.URL+"/redirect.git", redirectClone).CombinedOutput()
	require.NoError(t, err, "%s", output)

	// Follow-up operations must override executable settings even in local config.
	run("", "-C", clone, "config", "core.hooksPath", hooks)
	run("", "-C", clone, "config", "core.fsmonitor", script)
	run("", "-C", clone, "checkout", "--detach", "HEAD")
	run("", "-C", clone, "status", "--porcelain")
	require.NoFileExists(t, marker)

	anonymousClone := filepath.Join(tempDir, "anonymous-clone")
	output, err = SourceCommandCombinedOutputContext(ctx, server.URL+"/public", "-c", "http.sslCAInfo="+certPath, "clone", server.URL+"/public", anonymousClone)
	require.NoError(t, err, "%s", output)
	require.Positive(t, rejectedAuthenticatedRequests.Load())
	anonymousContent, err := os.ReadFile(filepath.Join(anonymousClone, "source.md"))
	require.NoError(t, err)
	require.Equal(t, "unmodified source\n", string(anonymousContent))
}

func TestSourceCommandContextFallsBackWhenGitExecPathIsUnavailable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell executable")
	}

	tests := []struct {
		name     string
		probe    string
		execPath func(*testing.T, string) string
	}{
		{
			name:  "probe fails",
			probe: "exit 1",
		},
		{
			name:     "probe prints valid path then fails",
			probe:    `printf '%s\n' "$GH_AW_TEST_GIT_EXEC_PATH"; exit 1`,
			execPath: func(_ *testing.T, root string) string { return root },
		},
		{
			name:  "probe returns empty path",
			probe: "exit 0",
		},
		{
			name:  "path does not exist",
			probe: `printf '%s\n' "$GH_AW_TEST_GIT_EXEC_PATH"`,
			execPath: func(_ *testing.T, root string) string {
				return filepath.Join(root, "missing")
			},
		},
		{
			name:  "path is not a directory",
			probe: `printf '%s\n' "$GH_AW_TEST_GIT_EXEC_PATH"`,
			execPath: func(t *testing.T, root string) string {
				file := filepath.Join(root, "not-a-directory")
				if err := os.WriteFile(file, []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
				return file
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			gitPath := filepath.Join(root, "git")
			argsPath := filepath.Join(root, "args")
			probePath := filepath.Join(root, "probe")
			script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--exec-path" ]; then
  printf 'invoked\n' > "$GH_AW_TEST_GIT_PROBE"
  %s
  exit 0
fi
printf '%%s\n' "$@" > "$GH_AW_TEST_GIT_ARGS"
`, tt.probe)
			require.NoError(t, os.WriteFile(gitPath, []byte(script), 0700))
			t.Setenv("PATH", root)
			t.Setenv("GH_AW_TEST_GIT_ARGS", argsPath)
			t.Setenv("GH_AW_TEST_GIT_PROBE", probePath)
			if tt.execPath != nil {
				t.Setenv("GH_AW_TEST_GIT_EXEC_PATH", tt.execPath(t, root))
			}

			cmd := SourceCommandContext(context.Background(), "", "status")
			probe, err := os.ReadFile(probePath)
			require.NoError(t, err)
			require.Equal(t, "invoked\n", string(probe))
			require.Empty(t, envValue(cmd.Env, "GIT_EXEC_PATH"))
			require.NoError(t, cmd.Run())

			args, err := os.ReadFile(argsPath)
			require.NoError(t, err)
			require.Contains(t, string(args), "status")
		})
	}
}

func TestSourceCommandContextRejectsExecutableTransports(t *testing.T) {
	for _, remote := range []string{"ext::echo unexpected", "ssh://example.com/repo", "file:///nonexistent"} {
		t.Run(remote, func(t *testing.T) {
			output, err := SourceCommandContext(context.Background(), remote, "ls-remote", remote).CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(output), "not allowed")
		})
	}
}

func TestSourceCommandContextRejectsInvalidGitExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell executable")
	}
	root := t.TempDir()
	marker := filepath.Join(root, "called")
	gitDir := filepath.Join(root, "bad\npath")
	require.NoError(t, os.Mkdir(gitDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(gitDir, "git"), []byte("#!/bin/sh\nprintf called > \"$GH_AW_TEST_GIT_MARKER\"\n"), 0700))
	t.Setenv("PATH", gitDir)
	t.Setenv("GH_AW_TEST_GIT_MARKER", marker)

	cmd := SourceCommandContext(context.Background(), "", "status")
	_, err := cmd.CombinedOutput()
	require.ErrorContains(t, err, "resolve git executable")
	require.NoFileExists(t, marker)
}

func TestSourceCommandContextReportsMissingGitExecutable(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	cmd := SourceCommandContext(context.Background(), "", "status")
	_, err := cmd.CombinedOutput()
	require.ErrorContains(t, err, "resolve git executable")
}

func TestSourceCommandContextRejectsInvalidSymlinkTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses symlinks and a shell executable")
	}
	root := t.TempDir()
	targetDir := filepath.Join(root, "bad\npath")
	require.NoError(t, os.Mkdir(targetDir, 0700))
	marker := filepath.Join(root, "called")
	require.NoError(t, os.WriteFile(filepath.Join(targetDir, "git"), []byte("#!/bin/sh\nprintf called > \"$GH_AW_TEST_GIT_MARKER\"\n"), 0700))

	pathDir := filepath.Join(root, "safe")
	require.NoError(t, os.Mkdir(pathDir, 0700))
	require.NoError(t, os.Symlink(filepath.Join(targetDir, "git"), filepath.Join(pathDir, "git")))
	t.Setenv("PATH", pathDir)
	t.Setenv("GH_AW_TEST_GIT_MARKER", marker)

	cmd := SourceCommandContext(context.Background(), "", "status")
	_, err := cmd.CombinedOutput()
	require.ErrorContains(t, err, "resolve git executable")
	require.NoFileExists(t, marker)
}

func TestSourceCommandContextPreservesSymlinkExecutableName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses symlinks and a shell executable")
	}
	root := t.TempDir()
	shimPath := filepath.Join(root, "multi-call-shim")
	script := `#!/bin/sh
if [ "${0##*/}" != "git" ]; then
  exit 1
fi
if [ "$1" = "--exec-path" ]; then
  printf '%s\n' "$GH_AW_TEST_GIT_EXEC_PATH"
fi
`
	require.NoError(t, os.WriteFile(shimPath, []byte(script), 0700))
	gitPath := filepath.Join(root, "git")
	require.NoError(t, os.Symlink(shimPath, gitPath))
	t.Setenv("PATH", root)
	t.Setenv("GH_AW_TEST_GIT_EXEC_PATH", root)

	cmd := SourceCommandContext(context.Background(), "", "status")
	require.Equal(t, gitPath, cmd.Path)
	require.Equal(t, root, envValue(cmd.Env, "GIT_EXEC_PATH"))
	require.NoError(t, cmd.Run())
}

func TestSourceCommandContextUsesFixedExecPathProbe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell executable")
	}
	root := t.TempDir()
	logPath := filepath.Join(root, "args")
	gitPath := filepath.Join(root, "git")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$GH_AW_TEST_GIT_ARGS"
if [ "$1" = "--exec-path" ]; then
  printf '%s\n' "$GH_AW_TEST_GIT_EXEC_PATH"
fi
`
	require.NoError(t, os.WriteFile(gitPath, []byte(script), 0700))
	t.Setenv("PATH", root)
	t.Setenv("GH_AW_TEST_GIT_ARGS", logPath)
	t.Setenv("GH_AW_TEST_GIT_EXEC_PATH", root)

	cmd := SourceCommandContext(context.Background(), "", "status", "a;echo unexpected")
	resolvedGitPath, err := filepath.EvalSymlinks(gitPath)
	require.NoError(t, err)
	require.Equal(t, resolvedGitPath, cmd.Path)
	require.Equal(t, root, envValue(cmd.Env, "GIT_EXEC_PATH"))
	require.NoError(t, cmd.Run())
	log, err := os.ReadFile(logPath)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	require.Equal(t, "--exec-path", lines[0])
	require.Equal(t, cmd.Args[1:], lines[1:])
}

func TestCreateSourceTempDirWithRelativeTMPDIR(t *testing.T) {
	workingDir, err := os.Getwd()
	require.NoError(t, err)
	tmpRoot := t.TempDir()
	relativeTmpRoot, err := filepath.Rel(workingDir, tmpRoot)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(relativeTmpRoot, 0700))
	t.Setenv("TMPDIR", relativeTmpRoot)

	tmpDir, err := CreateSourceTempDir("gh-aw-test-*")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, os.RemoveAll(tmpDir))
	})
	require.True(t, filepath.IsAbs(tmpDir), "temporary directory should be absolute: %q", tmpDir)
}

func envValue(env []string, name string) string {
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == name {
			return value
		}
	}
	return ""
}
