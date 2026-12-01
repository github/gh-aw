//go:build !integration

package workflow

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const trustedModule = "module.exports = { main() {} };\n"

func execSafeCopyScript(t *testing.T, trustedRoot string, args ...string) (string, int) {
	t.Helper()

	scriptPath, err := filepath.Abs("../../actions/setup/sh/safe_copy.sh")
	require.NoError(t, err, "should resolve safe_copy.sh")
	cmd := exec.Command("bash", append([]string{scriptPath}, args...)...)
	cmd.Env = append(os.Environ(), "TMPDIR="+trustedRoot, "HOME="+trustedRoot, "RUNNER_TEMP="+trustedRoot)
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(output), exitErr.ExitCode()
	}
	require.NoError(t, err, "safe_copy.sh should run: %s", output)
	return string(output), 0
}

// newSafeCopyFixture returns a trusted root reached through a symlink, a
// regular source payload and a trusted canary module outside the copy target.
func newSafeCopyFixture(t *testing.T) (root, source, canary string) {
	t.Helper()

	realDir := realTempDir(t)
	root = filepath.Join(realTempDir(t), "root")
	require.NoError(t, os.Symlink(realDir, root), "should create symlinked trusted root")
	source = filepath.Join(root, "agent", "payload.json")
	writeSessionStateFile(t, filepath.Dir(source), "payload.json", "attacker payload")
	canary = filepath.Join(root, "actions", "redact_secrets.cjs")
	writeSessionStateFile(t, filepath.Dir(canary), "redact_secrets.cjs", trustedModule)
	return root, source, canary
}

func assertCanaryUnchanged(t *testing.T, canary string) {
	t.Helper()

	content, err := os.ReadFile(canary)
	require.NoError(t, err, "canary should still exist")
	assert.Equal(t, trustedModule, string(content), "trusted module must not be overwritten")
}

func TestSafeCopyFileRefusesSymlinkedDestinations(t *testing.T) {
	t.Run("leaf", func(t *testing.T) {
		root, source, canary := newSafeCopyFixture(t)
		logs := filepath.Join(root, "logs")
		require.NoError(t, os.MkdirAll(logs, 0o755))
		require.NoError(t, os.Symlink(canary, filepath.Join(logs, "payload.json")))

		output, code := execSafeCopyScript(t, root, "file", source, filepath.Join(logs, "payload.json"))
		assert.Equal(t, 1, code, "should refuse a symlinked destination: %s", output)
		assert.Contains(t, output, "Refusing to replace a symlinked or non-regular destination [symlinked-destination]: ${RUNNER_TEMP}/logs/payload.json")
		assert.NotContains(t, output, root, "logs should not reveal host paths")
		assertCanaryUnchanged(t, canary)
	})

	t.Run("parent", func(t *testing.T) {
		root, source, canary := newSafeCopyFixture(t)
		require.NoError(t, os.Symlink(filepath.Dir(canary), filepath.Join(root, "logs")))

		output, code := execSafeCopyScript(t, root, "file", source, filepath.Join(root, "logs", "redact_secrets.cjs"))
		assert.Equal(t, 1, code, "should refuse a symlinked parent: %s", output)
		assert.Contains(t, output, "Refusing to use a path with a symlinked component [symlinked-parent]: ${RUNNER_TEMP}/logs")
		assertCanaryUnchanged(t, canary)
	})
}

func TestSafeCopyFileCopiesThroughSymlinkedTrustedRoot(t *testing.T) {
	root, source, _ := newSafeCopyFixture(t)
	destination := filepath.Join(root, "logs", "nested", "payload.json")

	output, code := execSafeCopyScript(t, root, "file", source, destination)
	require.Equal(t, 0, code, "should copy below a symlinked trusted root: %s", output)
	content, err := os.ReadFile(destination)
	require.NoError(t, err, "destination should exist")
	assert.Equal(t, "attacker payload", string(content))

	output, code = execSafeCopyScript(t, root, "file", "--no-clobber", filepath.Join(root, "actions", "redact_secrets.cjs"), destination)
	require.Equal(t, 0, code, "no-clobber should succeed: %s", output)
	content, err = os.ReadFile(destination)
	require.NoError(t, err, "destination should exist")
	assert.Equal(t, "attacker payload", string(content), "no-clobber should keep the existing destination")

	entries, err := os.ReadDir(filepath.Dir(destination))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no staging files should be left behind")
}

func TestSafeCopyFileSkipsUnsafeOrMissingSources(t *testing.T) {
	root, _, canary := newSafeCopyFixture(t)
	linked := filepath.Join(root, "agent", "linked.json")
	require.NoError(t, os.Symlink(canary, linked))

	for _, source := range []string{linked, filepath.Join(root, "agent", "missing.json")} {
		destination := filepath.Join(root, "logs", filepath.Base(source))
		output, code := execSafeCopyScript(t, root, "file", source, destination)
		assert.Equal(t, 0, code, "unsafe or missing source should be skipped: %s", output)
		assert.NoFileExists(t, destination, "skipped source should not be copied")
	}
}

func TestSafeCopyTree(t *testing.T) {
	root, _, canary := newSafeCopyFixture(t)
	source := filepath.Join(root, "agent")
	writeSessionStateFile(t, source, "nested/new.txt", "new")
	writeSessionStateFile(t, source, "existing.txt", "agent copy")
	writeSessionStateFile(t, source, "actions/redact_secrets.cjs", "excluded payload")
	writeSessionStateFile(t, source, "redirected/payload.json", "redirected payload")
	require.NoError(t, os.Symlink(canary, filepath.Join(source, "nested", "link.cjs")))

	destination := filepath.Join(root, "dest")
	writeSessionStateFile(t, destination, "existing.txt", "host copy")
	require.NoError(t, os.Symlink(filepath.Dir(canary), filepath.Join(destination, "redirected")))
	writeSessionStateFile(t, destination, "actions/redact_secrets.cjs", trustedModule)

	output, code := execSafeCopyScript(t, root, "tree", "--no-clobber", "--exclude", "actions", source, destination)
	assert.Equal(t, 1, code, "symlinked destination directory should be refused: %s", output)
	assertCanaryUnchanged(t, canary)
	assertCanaryUnchanged(t, filepath.Join(destination, "actions", "redact_secrets.cjs"))
	assertSessionStateFile(t, destination, "payload.json", "attacker payload")
	assertSessionStateFile(t, destination, "nested/new.txt", "new")
	assertSessionStateFile(t, destination, "existing.txt", "host copy")
	_, err := os.Lstat(filepath.Join(destination, "nested", "link.cjs"))
	assert.True(t, os.IsNotExist(err), "source symlinks should not be copied")
}

func TestSafeCopyTreeLogsArePrivacyPreserving(t *testing.T) {
	root, _, _ := newSafeCopyFixture(t)
	source := filepath.Join(root, "agent")
	writeSessionStateFile(t, source, "evil\n::error::injected%0A.json", "secret contents")
	require.NoError(t, os.Symlink(filepath.Join(root, "actions"), filepath.Join(source, "link")))
	t.Setenv("RUNNER_DEBUG", "1")

	output, code := execSafeCopyScript(t, root, "tree", source, filepath.Join(root, "dest"))
	require.Equal(t, 0, code, "tree copy should succeed: %s", output)
	assert.Contains(t, output, "safe_copy tree ${RUNNER_TEMP}/agent -> ${RUNNER_TEMP}/dest: copied 2 file(s); skipped 1 symlink(s), 0 special file(s), 0 existing, 0 excluded; refused 0")
	assert.Contains(t, output, "::debug::safe_copy copied: ${RUNNER_TEMP}/dest/evil?::error::injected%250A.json")
	assert.Contains(t, output, "::debug::safe_copy skipped symlink: ${RUNNER_TEMP}/agent/link")
	assert.NotContains(t, output, "secret contents", "logs must not include file contents")
	assert.NotContains(t, output, root, "logs should not reveal host paths")
	for line := range strings.SplitSeq(output, "\n") {
		assert.False(t, strings.HasPrefix(line, "::error::"), "file names must not inject workflow commands: %q", line)
	}

	t.Setenv("RUNNER_DEBUG", "")
	output, code = execSafeCopyScript(t, root, "tree", source, filepath.Join(root, "dest2"))
	require.Equal(t, 0, code, "tree copy should succeed: %s", output)
	assert.NotContains(t, output, "::debug::", "per-entry diagnostics should require RUNNER_DEBUG")
}
