package gitutil

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/github/gh-aw/pkg/errorutil"
	"github.com/github/gh-aw/pkg/fileutil"
)

// ConfigureRemoteCancellation bounds waits for pipes inherited by Git transport helpers.
func ConfigureRemoteCancellation(ctx context.Context, cmd *exec.Cmd) {
	if ctx.Done() != nil {
		cmd.WaitDelay = time.Second
		configureGitProcessGroup(cmd)
	}
}

// SourceCommandContext constructs Git commands for disposable source downloads.
// Use it for every operation on those clones, not for development checkouts.
// Only HTTPS transport and host-scoped gh credentials are supported; user Git
// configuration, hooks, filters, credential helpers and interactive prompts are disabled.
func SourceCommandContext(ctx context.Context, remoteURL string, args ...string) *exec.Cmd {
	cmd, _ := sourceCommandContext(ctx, remoteURL, true, args...)
	return cmd
}

// SourceCommandOutputContext runs an isolated source-download Git command and
// retries without credentials if the remote rejects the configured token.
// Stdout is capped at maxSourceCommandOutputBytes; exceeding the cap returns
// errSourceCommandOutputTooLarge so callers can fall back instead of buffering it.
func SourceCommandOutputContext(ctx context.Context, remoteURL string, args ...string) ([]byte, error) {
	cmd, hasCredentials := sourceCommandContext(ctx, remoteURL, true, args...)
	output, err := runSourceCommandOutput(cmd, maxSourceCommandOutputBytes)
	if err != nil {
		var exitErr *exec.ExitError
		if hasCredentials && errors.As(err, &exitErr) && isSourceAuthenticationError(string(exitErr.Stderr)) {
			anonymousCmd, _ := sourceCommandContext(ctx, remoteURL, false, args...)
			return runSourceCommandOutput(anonymousCmd, maxSourceCommandOutputBytes)
		}
	}
	return output, err
}

// SourceCommandCombinedOutputContext runs an isolated source-download Git
// command and retries without credentials if the remote rejects the token.
// Output is bounded to the first and last maxSourceCommandStderrBytes bytes,
// with the middle omitted, because remote servers control sideband text.
func SourceCommandCombinedOutputContext(ctx context.Context, remoteURL string, args ...string) ([]byte, error) {
	cmd, hasCredentials := sourceCommandContext(ctx, remoteURL, true, args...)
	output, err := runSourceCommandCombinedOutput(cmd)
	if err == nil || !hasCredentials || !isSourceAuthenticationError(string(output)) {
		return output, err
	}

	anonymousCmd, _ := sourceCommandContext(ctx, remoteURL, false, args...)
	anonymousOutput, anonymousErr := runSourceCommandCombinedOutput(anonymousCmd)
	if anonymousErr != nil {
		return append(output, anonymousOutput...), anonymousErr
	}
	return anonymousOutput, nil
}

func sourceCommandContext(ctx context.Context, remoteURL string, includeCredentials bool, args ...string) (*exec.Cmd, bool) {
	base := []string{"--no-pager", "--no-replace-objects",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "init.templateDir=",
		"-c", "credential.helper=",
		"-c", "core.askPass=",
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "http.followRedirects=initial",
		"-c", "maintenance.auto=false",
		"-c", "gc.auto=0",
		"-c", "submodule.recurse=false",
	}
	cmdDir := sourceCommandWorkingDirectory()
	gitPath, err := exec.LookPath("git")
	if err == nil && !filepath.IsAbs(gitPath) {
		gitPath, err = filepath.Abs(gitPath)
	}
	if err == nil {
		var validatedGitPath string
		validatedGitPath, err = fileutil.ValidateExecutablePath(gitPath)
		if err == nil {
			_, err = fileutil.ValidateAbsolutePath(validatedGitPath)
		}
	}
	if err != nil {
		cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
		cmd.Err = fmt.Errorf("resolve git executable: %w", err)
		return cmd, false
	}
	cmd := exec.CommandContext(ctx, gitPath, append(base, args...)...)
	ConfigureRemoteCancellation(ctx, cmd)
	cmd.Dir = cmdDir
	cmd.Env = sourceCommandEnvironment(cmdDir)
	if gitExecPath := trustedGitExecPath(ctx, gitPath, cmdDir, cmd.Env); gitExecPath != "" {
		cmd.Env = append(cmd.Env, "GIT_EXEC_PATH="+gitExecPath)
	}
	hasCredentials := false
	if includeCredentials {
		if remote, err := url.Parse(remoteURL); err == nil && remote.Scheme == "https" && remote.Hostname() != "" {
			if token, _ := auth.TokenForHost(remote.Hostname()); token != "" {
				// Keep credentials out of argv, clone URLs and on-disk configuration.
				header := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
				cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1",
					"GIT_CONFIG_KEY_0=http."+remoteURL+".extraheader",
					"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+header)
				hasCredentials = true
			}
		}
	}
	return cmd, hasCredentials
}

func sourceCommandEnvironment(cmdDir string) []string {
	env := make([]string, 0, len(os.Environ())+4)
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		upperKey := strings.ToUpper(key)
		if !strings.HasPrefix(upperKey, "GIT_") && !strings.EqualFold(key, "SSH_ASKPASS") {
			env = append(env, value)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CEILING_DIRECTORIES="+cmdDir, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1")
}

func sourceCommandWorkingDirectory() string {
	dir, err := filepath.Abs(os.TempDir())
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		return filepath.Clean(string(filepath.Separator))
	}

	safeDir := dir
	for current := dir; ; current = filepath.Dir(current) {
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			safeDir = filepath.Dir(current)
		} else if !os.IsNotExist(err) {
			return filepath.Clean(string(filepath.Separator))
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	return safeDir
}

func trustedGitExecPath(ctx context.Context, gitPath, cmdDir string, env []string) string {
	// gitPath is the validated absolute PATH entry for the fixed name "git".
	cmd := exec.CommandContext(ctx, gitPath, "--exec-path")
	ConfigureRemoteCancellation(ctx, cmd)
	cmd.Dir = cmdDir
	cmd.Env = env
	output, err := cmd.Output() //nolint:execcommandoutputerrdiscard // A failed optional probe simply omits the override.
	if err != nil {
		return ""
	}
	execPath := string(bytes.TrimSpace(output))
	if execPath == "" {
		return ""
	}
	if !filepath.IsAbs(execPath) {
		execPath = filepath.Join(cmdDir, execPath)
	}
	execPath, err = filepath.Abs(execPath)
	if err != nil {
		return ""
	}
	info, err := os.Stat(execPath)
	if err != nil || !info.IsDir() {
		return ""
	}
	return execPath
}

func isSourceAuthenticationError(output string) bool {
	lowerOutput := strings.ToLower(output)
	return errorutil.IsAuthError(output) ||
		strings.Contains(lowerOutput, "returned error: 401") ||
		strings.Contains(lowerOutput, "returned error: 403") ||
		strings.Contains(lowerOutput, "could not read username") ||
		strings.Contains(lowerOutput, "authentication failed")
}

const (
	// maxSourceCommandOutputBytes caps stdout from source-download Git commands.
	// Archive requests return a single file, so this leaves ample room for workflow
	// and include files while bounding how much memory a remote can make us hold.
	maxSourceCommandOutputBytes = 64 << 20
	// maxSourceCommandStderrBytes is the size of each stderr end retained by
	// exec.Cmd.Output in ExitError.Stderr.
	maxSourceCommandStderrBytes = 32 << 10
)

// errSourceCommandOutputTooLarge reports that a source-download command wrote more
// stdout than allowed. The command is stopped rather than buffered further.
var errSourceCommandOutputTooLarge = errors.New("source command output exceeds size limit")

// runSourceCommandOutput behaves like cmd.Output but caps stdout at limit bytes.
// Stderr retains the same prefix and suffix as cmd.Output for authentication detection.
func runSourceCommandOutput(cmd *exec.Cmd, limit int) ([]byte, error) {
	stdout := &boundedBuffer{limit: limit}
	stderr := &sourceCommandStderrBuffer{limit: maxSourceCommandStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if stdout.overflowed {
		return nil, errSourceCommandOutputTooLarge
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitErr.Stderr = stderr.Bytes()
	}
	return stdout.buf.Bytes(), err
}

// runSourceCommandCombinedOutput behaves like cmd.CombinedOutput but retains only a
// bounded prefix and suffix of the merged stdout and stderr stream.
func runSourceCommandCombinedOutput(cmd *exec.Cmd) ([]byte, error) {
	combined := &sourceCommandStderrBuffer{limit: maxSourceCommandStderrBytes}
	// Sharing one writer makes exec use a single pipe and serialize writes.
	cmd.Stdout = combined
	cmd.Stderr = combined
	err := cmd.Run()
	return combined.Bytes(), err
}

// sourceCommandStderrBuffer retains a prefix and a circular suffix, discarding the middle.
type sourceCommandStderrBuffer struct {
	limit     int
	prefix    []byte
	suffix    []byte
	suffixOff int
	total     int64
}

func (b *sourceCommandStderrBuffer) Write(p []byte) (int, error) {
	n := len(p)
	b.total += int64(n)
	prefixLen := min(len(p), b.limit-len(b.prefix))
	b.prefix = append(b.prefix, p[:prefixLen]...)
	p = p[prefixLen:]
	if len(p) >= b.limit {
		b.suffix = append(b.suffix[:0], p[len(p)-b.limit:]...)
		b.suffixOff = 0
		return n, nil
	}
	if len(b.suffix) < b.limit {
		count := min(len(p), b.limit-len(b.suffix))
		b.suffix = append(b.suffix, p[:count]...)
		p = p[count:]
	}
	for len(p) > 0 {
		count := copy(b.suffix[b.suffixOff:], p)
		p = p[count:]
		b.suffixOff = (b.suffixOff + count) % b.limit
	}
	return n, nil
}

func (b *sourceCommandStderrBuffer) Bytes() []byte {
	var result bytes.Buffer
	result.Write(b.prefix)
	if omitted := b.total - int64(len(b.prefix)+len(b.suffix)); omitted > 0 {
		fmt.Fprintf(&result, "\n... omitting %d bytes ...\n", omitted)
	}
	result.Write(b.suffix[b.suffixOff:])
	result.Write(b.suffix[:b.suffixOff])
	return result.Bytes()
}

// boundedBuffer retains at most limit bytes. Without discardExcess, a write past the
// limit fails, which makes exec stop copying and the producing process receive SIGPIPE.
// With discardExcess, excess bytes are dropped and the write always succeeds.
type boundedBuffer struct {
	buf           bytes.Buffer
	limit         int
	discardExcess bool
	overflowed    bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	room := b.limit - b.buf.Len()
	if len(p) <= room {
		return b.buf.Write(p)
	}
	b.buf.Write(p[:room])
	if b.discardExcess {
		return len(p), nil
	}
	b.overflowed = true
	return room, errSourceCommandOutputTooLarge
}

// CreateSourceTempDir makes an absolute directory for disposable source downloads.
func CreateSourceTempDir(pattern string) (string, error) {
	tmpDir, err := os.MkdirTemp("", pattern)
	if err != nil {
		return "", err
	}
	absolutePath, err := filepath.Abs(tmpDir)
	if err != nil {
		if cleanupErr := os.RemoveAll(tmpDir); cleanupErr != nil {
			return "", fmt.Errorf(
				"failed to resolve source temp directory: %w (cleanup failed: %w)",
				err,
				cleanupErr,
			)
		}
		return "", err
	}
	return absolutePath, nil
}
