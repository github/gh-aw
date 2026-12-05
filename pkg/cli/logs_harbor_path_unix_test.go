//go:build linux || darwin

package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHarborSystemSymlink(t *testing.T) {
	path := "/bin"
	if runtime.GOOS == "darwin" {
		path = "/var"
	}
	info, err := os.Lstat(path)
	require.NoError(t, err)
	if info.Mode()&os.ModeSymlink == 0 {
		t.Skip("system path is not a symlink")
	}
	if os.Geteuid() == 0 {
		require.False(t, harborTrustedSymlink(path, info))
	} else {
		require.True(t, harborTrustedSymlink(path, info))
		require.NoError(t, harborCheckPath(filepath.Join(path, "nonexistent-harbor-test")))
	}
}

func TestHarborSymlinkTargetRejectsParentTraversal(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "link")
	require.NoError(t, os.Symlink("nested/../target", link))
	_, ok := harborSymlinkTarget(link)
	require.False(t, ok)
}

func TestHarborTrustedSymlinkFixtures(t *testing.T) {
	if root := os.Getenv("GH_AW_HARBOR_PATH_FIXTURE"); root != "" {
		require.NotZero(t, os.Geteuid())
		good := filepath.Join(root, "good")
		require.NoError(t, harborCheckPath(filepath.Join(good, "run-42")))
		runs, err := loadOfflineGradingRuns(good)
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.Equal(t, filepath.Join(root, "good-dir", "run-42"), runs[0].Run.LogsPath)
		for _, name := range []string{"user-link", "bad-target", "writable/parent/link", "loop"} {
			require.ErrorContains(t, harborCheckPath(filepath.Join(root, name)), "symbolic link", name)
		}
		for _, name := range []string{"export-link", "trial-link", "metadata-link", "native-link"} {
			require.ErrorContains(t, regradeCheckSourcePath(filepath.Join(root, name)), "Harbor", name)
			require.ErrorContains(t, regradeCheckSourcePath(filepath.Join(root, name, "child")), "Harbor", name)
		}
		_, err = loadOfflineGradingRuns(filepath.Join(root, "child-link"))
		require.ErrorContains(t, err, "symbolic link")
		return
	}
	if os.Geteuid() != 0 {
		t.Skip("creating root-owned fixtures requires root")
	}
	root, err := os.MkdirTemp("", "harbor-path-fixture-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	require.NoError(t, os.Chmod(root, 0o755))
	for _, name := range []string{"good-dir/run-42", "user-dir", "writable/parent", "export-dir/child", "trial-dir/gh-aw", "trial-dir/child", "metadata-dir/child", "native-dir/child", "child-dir"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, name), 0o755))
	}
	require.NoError(t, os.Chmod(filepath.Join(root, "writable"), 0o777))
	require.NoError(t, os.Chown(filepath.Join(root, "user-dir"), 65534, 65534))
	for name, target := range map[string]string{
		"good": "good-dir", "user-link": "good-dir", "bad-target": "user-dir/link",
		"user-dir/link": "../good-dir", "writable/parent/link": "../../good-dir",
		"loop": "loop", "export-link": "export-dir", "trial-link": "trial-dir",
		"metadata-link": "metadata-dir", "native-link": "native-dir", "child-link": "child-dir",
		"child-dir/run-77": "../good-dir/run-42",
	} {
		require.NoError(t, os.Symlink(target, filepath.Join(root, name)))
	}
	require.NoError(t, os.Lchown(filepath.Join(root, "user-link"), 65534, 65534))
	require.NoError(t, os.Lchown(filepath.Join(root, "user-dir/link"), 65534, 65534))
	for name, content := range map[string]string{
		"export-dir/gh-aw-export.json":  "{}",
		"trial-dir/gh-aw/metadata.json": "{}",
		"metadata-dir/metadata.json":    `{"format":"gh-aw-harbor"}`,
		"native-dir/config.json":        `{"task":{},"agent":{}}`,
		"native-dir/result.json":        `{"trial_name":"x","task_name":"x"}`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0o644))
	}
	require.ErrorContains(t, harborCheckPath(filepath.Join(root, "good")), "symbolic link")

	executable, err := os.Executable()
	require.NoError(t, err)
	source, err := os.Open(executable)
	require.NoError(t, err)
	defer source.Close()
	copyPath := filepath.Join(root, "test-binary")
	copyFile, err := os.OpenFile(copyPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	require.NoError(t, err)
	_, err = io.Copy(copyFile, source)
	require.NoError(t, err)
	require.NoError(t, copyFile.Close())
	cmd := exec.Command(copyPath, "-test.run=^TestHarborTrustedSymlinkFixtures$")
	cmd.Env = append(os.Environ(), "GH_AW_HARBOR_PATH_FIXTURE="+root)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
