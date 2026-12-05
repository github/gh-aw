//go:build linux || darwin

package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func harborTrustedSymlink(path string, info fs.FileInfo) bool {
	if os.Geteuid() == 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return false
	}
	remaining := 40
	if !harborProtectedPath(filepath.Dir(path), &remaining) {
		return false
	}
	target, ok := harborSymlinkTarget(path)
	return ok && harborProtectedPath(target, &remaining)
}

// Inspect parents before children, including the targets of any symlinks.
func harborProtectedPath(path string, remaining *int) bool {
	parent := filepath.Dir(path)
	if parent != path && !harborProtectedPath(parent, remaining) {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if *remaining == 0 {
			return false
		}
		*remaining--
		target, ok := harborSymlinkTarget(path)
		return ok && harborProtectedPath(target, remaining)
	}
	mode := info.Mode()
	return info.IsDir() && (mode.Perm()&0o022 == 0 || mode&os.ModeSticky != 0) &&
		validateMCPLogsDirectoryACL(nil, path, info) == nil
}

func harborSymlinkTarget(path string) (string, bool) {
	target, err := os.Readlink(path)
	if err != nil {
		return "", false
	}
	// Cleaning ".." across a symlink can change where the kernel resolves it.
	for _, component := range strings.Split(target, string(filepath.Separator)) {
		if component == ".." {
			return "", false
		}
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target), true
}
