//go:build linux || darwin

package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// harborTrustedSymlink accepts system symlinks such as macOS /var -> private/var:
// a root-owned link whose root-owned parent prevents non-root replacement.
func harborTrustedSymlink(path string, info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return false
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil || !parent.IsDir() {
		return false
	}
	parentStat, ok := parent.Sys().(*syscall.Stat_t)
	mode := parent.Mode()
	return ok && parentStat.Uid == 0 && (mode.Perm()&0o022 == 0 || mode&os.ModeSticky != 0)
}
